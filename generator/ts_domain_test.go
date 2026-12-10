package generator

import (
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestTSFieldType_Integration(t *testing.T) {
	opts := &Options{
		Domain:       true,
		Lang:         "typescript",
		TSZodImport:  "zod",
		TSInt64Style: "string",
	}

	ir := buildIRForProto(t, "user.proto", opts)

	if len(ir.Messages) == 0 {
		t.Fatalf("expected messages")
	}
}

func TestTSEnumGeneration_Integration(t *testing.T) {
	opts := &Options{
		Domain:      true,
		Lang:        "typescript",
		TSEnumStyle: "native",
	}

	ir := buildIRForProto(t, "user.proto", opts)

	if len(ir.Enums) == 0 {
		t.Fatalf("expected enums")
	}
}

func TestTSOneofDetection_Integration(t *testing.T) {
	opts := &Options{
		Domain: true,
		Lang:   "typescript",
	}

	buildIRForProto(t, "user.proto", opts)
}

func TestTSValidateConstraints_Integration(t *testing.T) {
	opts := &Options{
		Domain:   true,
		Lang:     "typescript",
		Validate: "true",
	}

	buildIRForProto(t, "user.proto", opts)
}

func TestIsRecursive(t *testing.T) {
	tests := []struct {
		name string
		msg  *DomainMessage
		want bool
	}{
		{
			name: "false for a message with no message-typed fields",
			msg: &DomainMessage{
				Name: "Foo",
				Fields: []*DomainField{
					{Kind: FieldKindScalar},
				},
			},
			want: false,
		},
		{
			name: "false for a message referencing a different message",
			msg: &DomainMessage{
				Name: "Foo",
				Fields: []*DomainField{
					{Kind: FieldKindMessage, MessageTypeName: "Bar"},
				},
			},
			want: false,
		},
		{
			name: "true for a message with a field whose MessageTypeName == the message's Name",
			msg: &DomainMessage{
				Name: "Foo",
				Fields: []*DomainField{
					{Kind: FieldKindMessage, MessageTypeName: "Foo", NeedsBox: true},
				},
			},
			want: true,
		},
		{
			name: "true for a message with an oneof variant whose TypeName == the message's Name",
			msg: &DomainMessage{
				Name: "Foo",
				Oneofs: []*DomainOneof{
					{
						Variants: []*OneofVariant{
							{Kind: FieldKindMessage, TypeName: "Foo", NeedsBox: true},
						},
					},
				},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isRecursive(tt.msg)
			if got != tt.want {
				t.Errorf("isRecursive() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTsFieldNeedsOptional_Enum(t *testing.T) {
	opts := &Options{}
	f := &DomainField{Kind: FieldKindEnum, EnumTypeName: "Status", EnumDefaultName: "STATUS_UNSPECIFIED"}
	if tsFieldNeedsOptional(f, opts) {
		t.Error("non-optional enum field should not be optional")
	}
	f2 := &DomainField{Kind: FieldKindEnum, EnumTypeName: "Status", Optional: true}
	if !tsFieldNeedsOptional(f2, opts) {
		t.Error("optional enum field should be optional")
	}
}

func TestTsFieldZodExpr_EnumDefault(t *testing.T) {
	f := &DomainField{
		Kind:            FieldKindEnum,
		EnumTypeName:    "Status",
		EnumDefaultName: "STATUS_UNSPECIFIED",
		CamelName:       "status",
	}
	opts := &Options{}
	got := tsFieldZodExpr(f, opts)
	if !strings.Contains(got, `.default("STATUS_UNSPECIFIED")`) {
		t.Errorf("expected .default(\"STATUS_UNSPECIFIED\"), got %s", got)
	}
}

func TestCollectTSImports(t *testing.T) {
	tests := []struct {
		name string
		ir   *DomainFile
		want []tsImportEntry
	}{
		{
			name: "No cross-file references",
			ir: &DomainFile{
				SourcePath: "user.proto",
				Messages: []*DomainMessage{
					{
						Fields: []*DomainField{
							{Kind: FieldKindScalar},
						},
					},
				},
			},
			want: nil,
		},
		{
			name: "Field referencing external message",
			ir: &DomainFile{
				SourcePath: "a/user.proto",
				Messages: []*DomainMessage{
					{
						Fields: []*DomainField{
							{
								Kind:              FieldKindMessage,
								MessageTypeName:   "Address",
								MessageSourcePath: "b/address.proto",
							},
						},
					},
				},
			},
			want: []tsImportEntry{
				{
					path:  "../b/address.type.js",
					names: []string{"Address", "AddressSchema"},
				},
			},
		},
		{
			name: "Map referencing external types",
			ir: &DomainFile{
				SourcePath: "a/b/user.proto",
				Messages: []*DomainMessage{
					{
						Fields: []*DomainField{
							{
								IsMap: true,
								MapValue: &MapTypeInfo{
									Kind:            FieldKindMessage,
									MessageTypeName: "Role",
									SourcePath:      "a/role.proto",
								},
							},
						},
					},
				},
			},
			want: []tsImportEntry{
				{
					path:  "../role.type.js",
					names: []string{"Role", "RoleSchema"},
				},
			},
		},
		{
			name: "Deduplication of multiple refs",
			ir: &DomainFile{
				SourcePath: "user.proto",
				Messages: []*DomainMessage{
					{
						Fields: []*DomainField{
							{
								Kind:              FieldKindMessage,
								MessageTypeName:   "Address",
								MessageSourcePath: "common/common.proto",
							},
							{
								Kind:              FieldKindMessage,
								MessageTypeName:   "Address",
								MessageSourcePath: "common/common.proto",
							},
							{
								Kind:           FieldKindEnum,
								EnumTypeName:   "Status",
								EnumSourcePath: "common/common.proto",
							},
						},
					},
				},
			},
			want: []tsImportEntry{
				{
					path:  "./common/common.type.js",
					names: []string{"Address", "AddressSchema", "Status", "StatusSchema"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := collectTSImports(tt.ir, &Options{}, nil)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d imports, want %d", len(got), len(tt.want))
			}
			for i, w := range tt.want {
				if got[i].path != w.path {
					t.Errorf("[%d] got path %q, want %q", i, got[i].path, w.path)
				}
				if len(got[i].names) != len(w.names) {
					t.Fatalf("[%d] got names %v, want %v", i, got[i].names, w.names)
				}
				for j, n := range w.names {
					if got[i].names[j] != n {
						t.Errorf("[%d] got name[%d] = %q, want %q", i, j, got[i].names[j], n)
					}
				}
			}
		})
	}

	// F5: Test generatedPaths filtering — non-generated files should be excluded
	t.Run("Filtered by generatedPaths", func(t *testing.T) {
		ir := &DomainFile{
			SourcePath: "a/user.proto",
			Messages: []*DomainMessage{
				{
					Fields: []*DomainField{
						{
							Kind:              FieldKindMessage,
							MessageTypeName:   "Address",
							MessageSourcePath: "b/address.proto",
						},
						{
							Kind:              FieldKindMessage,
							MessageTypeName:   "Role",
							MessageSourcePath: "c/role.proto",
						},
					},
				},
			},
		}
		// Only b/address.proto is being generated
		generatedPaths := map[string]bool{
			"a/user.proto":    true,
			"b/address.proto": true,
		}
		got := collectTSImports(ir, &Options{}, generatedPaths)
		if len(got) != 1 {
			t.Fatalf("expected 1 import (address only), got %d: %v", len(got), got)
		}
		if got[0].path != "../b/address.type.js" {
			t.Errorf("expected address import, got %q", got[0].path)
		}
	})
}

func TestTsFieldIsRequired(t *testing.T) {
	opts := &Options{Validate: "true"} // Ensure opts.ValidateEnabled() is true

	fRequired := &DomainField{
		ValidateConstraints: &ValidateConstraints{Required: true},
	}
	if !tsFieldIsRequired(fRequired, opts) {
		t.Error("expected required field to be true")
	}

	fOptional := &DomainField{
		ValidateConstraints: &ValidateConstraints{Required: false},
	}
	if tsFieldIsRequired(fOptional, opts) {
		t.Error("expected optional field to be false")
	}

	fNoConstraints := &DomainField{}
	if tsFieldIsRequired(fNoConstraints, opts) {
		t.Error("expected field without constraints to be false")
	}

	// Disabled validate options
	optsDisabled := &Options{}
	if tsFieldIsRequired(fRequired, optsDisabled) {
		t.Error("expected field to be false when validation disabled")
	}
}

func TestOneofSuperRefineOutput(t *testing.T) {
	golden, err := os.ReadFile("../testdata/golden/ts/gen/user.type.ts")
	if err != nil {
		t.Fatalf("failed to read golden file: %v", err)
	}
	content := string(golden)

	if !strings.Contains(content, ".superRefine((data, ctx) => {") {
		t.Error("expected superRefine for oneof exclusivity")
	}
	if !strings.Contains(content, "contactMethodKeys.find") {
		t.Error("expected contactMethodKeys.find in path generation")
	}
}

func TestTsPlainType(t *testing.T) {
	opts := &Options{}
	optsBigInt := &Options{TSInt64Style: "bigint"}

	tests := []struct {
		name string
		f    *DomainField
		opts *Options
		want string
	}{
		{"Scalar string", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.StringKind}, opts, "string"},
		{"Scalar int32", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.Int32Kind}, opts, "number"},
		{"Scalar bool", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.BoolKind}, opts, "boolean"},
		{"Scalar int64 default", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.Int64Kind}, opts, "string"},
		{"Scalar int64 bigint", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.Int64Kind}, optsBigInt, "bigint"},
		{"Message", &DomainField{Kind: FieldKindMessage, MessageTypeName: "MyMessage"}, opts, "MyMessage"},
		{"Enum", &DomainField{Kind: FieldKindEnum, EnumTypeName: "MyEnum"}, opts, "MyEnum"},
		{"Repeated", &DomainField{Kind: FieldKindScalar, ScalarKind: protoreflect.StringKind, Repeated: true}, opts, "string[]"},
		{"Map", &DomainField{IsMap: true, MapValue: &MapTypeInfo{Kind: FieldKindScalar, ScalarKind: protoreflect.Int32Kind}}, opts, "Record<string, number>"},
		{"WKT Timestamp", &DomainField{Kind: FieldKindTimestamp}, opts, "string"},
		{"WKT Struct", &DomainField{Kind: FieldKindStruct}, opts, "Record<string, unknown>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tsPlainType(tt.f, tt.opts)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGenerateTypeScript_Negative(t *testing.T) {
	t.Run("ts_types_only with validate", func(t *testing.T) {
		opts := &Options{
			TSTypesOnly: true,
			Validate:    "true",
		}
		err := generateTypeScript(nil, nil, opts)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "cannot be used with ts_types_only") {
			t.Errorf("unexpected error message: %v", err)
		}
	})

	t.Run("unsupported backend", func(t *testing.T) {
		opts := &Options{
			Backend: "firestore",
		}
		err := generateTypeScript(nil, nil, opts)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "does not support backend") {
			t.Errorf("unexpected error message: %v", err)
		}
	})

	t.Run("invalid ts_zod_version", func(t *testing.T) {
		opts := &Options{
			TSZodVersion: "v99",
		}
		err := generateTypeScript(nil, nil, opts)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "invalid ts_zod_version") {
			t.Errorf("unexpected error message: %v", err)
		}
	})
}

func TestGenerateTypeScript_ZodV4(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	t.Run("native enum style uses z.enum", func(t *testing.T) {
		gen := newPlugin(t, fds, []string{"user.proto"})
		opts := &Options{
			Lang:         "typescript",
			Domain:       true,
			TSEnumStyle:  "native",
			TSZodVersion: "v4",
		}
		for _, f := range gen.Files {
			if f.Generate {
				if err := generateTypeScript(gen, f, opts); err != nil {
					t.Fatalf("generateTypeScript: %v", err)
				}
			}
		}
		content := extractTSOutput(t, gen)
		if !strings.Contains(content, "z.enum(UserStatus)") {
			t.Errorf("expected z.enum(UserStatus) in v4 native enum mode")
		}
		if strings.Contains(content, "z.nativeEnum(") {
			t.Errorf("unexpected z.nativeEnum( in v4 mode")
		}
	})

	t.Run("strict mode uses z.strictObject and v4 oneof issue code", func(t *testing.T) {
		gen := newPlugin(t, fds, []string{"user.proto"})
		opts := &Options{
			Lang:            "typescript",
			Domain:          true,
			TSExplicitTypes: true,
			TSStrict:        true,
			TSZodVersion:    "v4",
		}
		for _, f := range gen.Files {
			if f.Generate {
				if err := generateTypeScript(gen, f, opts); err != nil {
					t.Fatalf("generateTypeScript: %v", err)
				}
			}
		}
		content := extractTSOutput(t, gen)
		if !strings.Contains(content, "z.strictObject({") {
			t.Errorf("expected z.strictObject({ in v4 strict mode")
		}
		if !strings.Contains(content, "z.lazy(() => z.strictObject({") {
			t.Errorf("expected recursive z.lazy(() => z.strictObject({ in v4 strict mode")
		}
		if strings.Contains(content, ".strict()") {
			t.Errorf("unexpected .strict() in v4 strict mode")
		}
		if !strings.Contains(content, `code: "custom",`) {
			t.Errorf(`expected code: "custom" in v4 oneof superRefine`)
		}
		if strings.Contains(content, "z.ZodIssueCode.") {
			t.Errorf("unexpected z.ZodIssueCode. in v4 mode")
		}
	})

	t.Run("oneof variants in v4 mode", func(t *testing.T) {
		opts := &Options{TSEnumStyle: "native", TSZodVersion: "v4"}
		if got := tsOneofVariantZodType(&OneofVariant{Kind: FieldKindEnum, TypeName: "MyEnum"}, opts); got != "z.enum(MyEnum)" {
			t.Errorf("enum oneof variant = %q, want z.enum(MyEnum)", got)
		}
		if got := tsOneofVariantZodType(&OneofVariant{Kind: FieldKindTimestamp}, opts); got != "z.iso.datetime({ offset: true })" {
			t.Errorf("timestamp oneof variant = %q, want z.iso.datetime({ offset: true })", got)
		}
		if got := tsOneofVariantZodType(&OneofVariant{Kind: FieldKindAny}, opts); got != `z.looseObject({ "@type": z.string() })` {
			t.Errorf("any oneof variant = %q, want z.looseObject(...)", got)
		}
	})
}

func TestTsImportPath_CrossPackageAndTraversal(t *testing.T) {
	opts := &Options{}

	if got := tsImportPath("azra/acrlcsrworker/v1/a.proto", "azra/common/v1/audit.proto", opts); got != "../../common/v1/audit.type.js" {
		t.Errorf("multi-level cross-package path = %q, want %q", got, "../../common/v1/audit.type.js")
	}
	if got := tsImportPath("azra/a/v1/a.proto", "../../etc/passwd.proto", opts); got != "./passwd.type.js" {
		t.Errorf("traversal path = %q, want %q", got, "./passwd.type.js")
	}
	if got := tsImportPath("azra/a/v1/a.proto", "/etc/passwd.proto", opts); got != "./passwd.type.js" {
		t.Errorf("absolute path = %q, want %q", got, "./passwd.type.js")
	}
}

func TestCollectTSImports_ServicesAndGoogleCommon(t *testing.T) {
	ir := &DomainFile{
		SourcePath: "azra/patients/v1/patient_lifecycle.proto",
		Messages: []*DomainMessage{
			{
				Fields: []*DomainField{
					{
						Kind:              FieldKindMessage,
						MessageTypeName:   "Date",
						MessageFullName:   "google.type.Date",
						MessageSourcePath: "google/type/date.proto",
					},
					{
						Kind:              FieldKindMessage,
						MessageTypeName:   "TimeOfDay",
						MessageFullName:   "google.type.TimeOfDay",
						MessageSourcePath: "google/type/timeofday.proto",
					},
				},
			},
		},
		Services: []*DomainService{
			{
				Name: "PatientService",
				Methods: []*DomainMethod{
					{
						Name:             "ListPatients",
						InputType:        "ListPatientsRequest",
						InputSourcePath:  "azra/patients/v1/patient_worklist.proto",
						OutputType:       "ListPatientsResponse",
						OutputSourcePath: "azra/patients/v1/patient_worklist.proto",
					},
				},
			},
		},
	}

	got := collectTSImports(ir, &Options{}, nil)
	if len(got) != 1 {
		t.Fatalf("got %d imports, want 1 (%+v)", len(got), got)
	}
	if got[0].path != "./patient_worklist.type.js" {
		t.Errorf("import path = %q, want %q", got[0].path, "./patient_worklist.type.js")
	}
	wantNames := []string{"ListPatientsRequest", "ListPatientsResponse"}
	if len(got[0].names) != len(wantNames) || got[0].names[0] != wantNames[0] || got[0].names[1] != wantNames[1] {
		t.Errorf("import names = %v, want %v (must be type-only, no *Schema)", got[0].names, wantNames)
	}
}

func TestGenerateTsFieldMask_RequiredVsOptionalMessage(t *testing.T) {
	fds := buildFileDescriptorSet(t)
	gen := newPlugin(t, fds, []string{"user.proto"})
	g := gen.NewGeneratedFile("fieldmask_test.type.ts", "")

	dm := &DomainMessage{
		Name: "Example",
		Fields: []*DomainField{
			{
				Name:            "req_addr",
				CamelName:       "reqAddr",
				Kind:            FieldKindMessage,
				MessageTypeName: "Address",
				ValidateConstraints: &ValidateConstraints{
					Required: true,
				},
			},
			{
				Name:            "opt_addr",
				CamelName:       "optAddr",
				Kind:            FieldKindMessage,
				MessageTypeName: "Address",
			},
		},
	}

	generateTsFieldMask(g, dm, &Options{Validate: "true"})
	out, err := g.Content()
	if err != nil {
		t.Fatalf("g.Content(): %v", err)
	}
	content := string(out)
	if !strings.Contains(content, "if (src.reqAddr !== undefined) {") {
		t.Errorf("expected required message field guard in FieldMask, got:\n%s", content)
	}
	if strings.Contains(content, "dst.reqAddr = src.reqAddr ? structuredClone(src.reqAddr) : undefined;") {
		t.Errorf("required message field must not assign undefined, got:\n%s", content)
	}
	if !strings.Contains(content, "dst.optAddr = src.optAddr ? structuredClone(src.optAddr) : undefined;") {
		t.Errorf("expected optional message field to preserve undefined fallback, got:\n%s", content)
	}
}

func TestGenerateTypeScript_PureIIFEWrapping(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	for _, tc := range []struct {
		name  string
		proto string
		opts  *Options
		wants []string
		bans  []string
	}{
		{
			name:  "zod v4 strict non-native enum wraps _safeKey, enum, and strictObject in pure IIFEs",
			proto: "user.proto",
			opts: &Options{
				Lang:            "typescript",
				Domain:          true,
				TSExplicitTypes: true,
				TSStrict:        true,
				Validate:        "true",
				TSZodImport:     "zod",
				TSZodVersion:    "v4",
			},
			wants: []string{
				"const _safeKey = /* @__PURE__ */ (() => z.string().refine(",
				"{ message: 'reserved key name' }))();",
				`export const UserStatusSchema = /* @__PURE__ */ (() => z.enum(["USER_STATUS_UNSPECIFIED",`,
				`).or(z.string()))();`,
				"export const AddressSchema = /* @__PURE__ */ (() => z.strictObject({",
				"  country: z.string().default(\"\"),\n}))();",
				"export const UserSchema = /* @__PURE__ */ (() => z.strictObject({",
				"export const CategorySchema: z.ZodType<Category> = /* @__PURE__ */ z.lazy(() => z.strictObject({",
			},
			bans: []string{
				"const _safeKey = z.string()",
				"export const UserStatusSchema = /* @__PURE__ */ z.enum([",
				"export const AddressSchema = /* @__PURE__ */ z.strictObject({",
				"export const UserSchema = /* @__PURE__ */ z.strictObject({",
			},
		},
		{
			name:  "zod v3 non-strict wraps object schemas in pure IIFEs and native enum keeps single pure call",
			proto: "complex.proto",
			opts: &Options{
				Lang:         "typescript",
				Domain:       true,
				TSEnumStyle:  "native",
				TSZodImport:  "zod",
				TSZodVersion: "v3",
			},
			wants: []string{
				"export const PrioritySchema = /* @__PURE__ */ z.nativeEnum(Priority);",
				"export const SettingsSchema = /* @__PURE__ */ (() => z.object({",
				"export const NotificationSchema = /* @__PURE__ */ (() => z.object({",
			},
			bans: []string{
				"export const SettingsSchema = /* @__PURE__ */ z.object({",
				"export const NotificationSchema = /* @__PURE__ */ z.object({",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gen := newPlugin(t, fds, []string{tc.proto})
			for _, f := range gen.Files {
				if f.Generate {
					if err := generateTypeScript(gen, f, tc.opts); err != nil {
						t.Fatalf("generateTypeScript: %v", err)
					}
				}
			}
			content := extractTSOutput(t, gen)
			for _, want := range tc.wants {
				if !strings.Contains(content, want) {
					t.Errorf("expected output to contain %q", want)
				}
			}
			for _, ban := range tc.bans {
				if strings.Contains(content, ban) {
					t.Errorf("expected output NOT to contain unwrapped %q", ban)
				}
			}
		})
	}
}

func TestIrNeedsSafeKey_OneofStruct(t *testing.T) {
	ir := &DomainFile{
		Messages: []*DomainMessage{
			{
				Name: "OneofStructHolder",
				Oneofs: []*DomainOneof{
					{
						FieldName: "payload",
						Variants: []*OneofVariant{
							{Kind: FieldKindStruct, ProtoName: "struct_val"},
						},
					},
				},
			},
		},
	}
	if !irNeedsSafeKey(ir) {
		t.Fatal("expected irNeedsSafeKey to return true when FieldKindStruct is inside a oneof variant")
	}
}
