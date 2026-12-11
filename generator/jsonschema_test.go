package generator

import (
	"encoding/json"
	"strings"
	"testing"

	validate "buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	descriptorpb "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/anypb"

	proto2typepb "github.com/protocgen/proto2type/proto/proto2type"
)

func runJSONSchemaPlugin(t *testing.T, fds *descriptorpb.FileDescriptorSet, files []string, opts *Options) map[string]string {
	t.Helper()
	gen := newPlugin(t, fds, files)
	if opts == nil {
		opts = &Options{}
	}
	opts.Lang = "jsonschema"
	opts.Domain = true

	if err := NewRunner().Generate(gen, opts); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	out := make(map[string]string)
	for _, f := range gen.Response().File {
		out[f.GetName()] = f.GetContent()
	}
	return out
}

func decodeJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, raw)
	}
	return m
}

func TestJSONSchema_Draft2020_UserProtoBundle(t *testing.T) {
	fds := buildFileDescriptorSet(t)
	files := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{})

	raw, ok := files["user.schema.json"]
	if !ok {
		t.Fatalf("expected user.schema.json, got %v", mapKeys(files))
	}
	doc := decodeJSONMap(t, raw)

	if doc["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Errorf("$schema = %v, want Draft 2020-12 URI", doc["$schema"])
	}
	defs := doc["$defs"].(map[string]any)
	for _, expected := range []string{"User", "Address", "Tag", "Category", "UserStatus"} {
		if _, exists := defs[expected]; !exists {
			t.Errorf("missing expected $def %q", expected)
		}
	}

	user := defs["User"].(map[string]any)
	props := user["properties"].(map[string]any)

	email := props["email"].(map[string]any)
	if email["format"] != "email" {
		t.Errorf("email.format = %v, want email", email["format"])
	}
	displayName := props["display_name"].(map[string]any)
	if displayName["minLength"] != float64(1) || displayName["maxLength"] != float64(255) {
		t.Errorf("display_name length constraints = %v", displayName)
	}
	age := props["age"].(map[string]any)
	if age["minimum"] != float64(0) || age["maximum"] != float64(150) {
		t.Errorf("age bounds = %v", age)
	}
	roles := props["roles"].(map[string]any)
	if roles["type"] != "array" || roles["minItems"] != float64(1) || roles["maxItems"] != float64(10) {
		t.Errorf("roles = %v", roles)
	}
	phone := props["phone"].(map[string]any)
	if _, hasPattern := phone["pattern"]; !hasPattern {
		t.Errorf("expected pattern on phone: %v", phone)
	}
	if _, hasReadOnly := props["id"].(map[string]any)["readOnly"]; !hasReadOnly {
		t.Errorf("expected readOnly on OUTPUT_ONLY id: %v", props["id"])
	}
	if _, hasDeprecated := props["old_field"].(map[string]any)["deprecated"]; !hasDeprecated {
		t.Errorf("expected deprecated on old_field: %v", props["old_field"])
	}

	// IgnoreEmpty must preserve value bounds in JSON Schema while remaining optional.
	handle := props["handle"].(map[string]any)
	if handle["pattern"] != "^[a-zA-Z0-9_]+$" || handle["minLength"] != float64(2) || handle["maxLength"] != float64(50) {
		t.Errorf("IgnoreEmpty field handle should preserve value bounds: %v", handle)
	}

	// Computed fields are omitted just like in domain types.
	if _, exists := props["display_name_lower"]; exists {
		t.Error("computed field display_name_lower must be excluded")
	}

	// Well-Known Types.
	if createdAt := props["created_at"].(map[string]any); createdAt["format"] != "date-time" {
		t.Errorf("created_at.format = %v, want date-time", createdAt["format"])
	}
	if sess := props["session_timeout"].(map[string]any); sess["type"] != "string" || sess["pattern"] == nil {
		t.Errorf("session_timeout = %v, want duration string+pattern", sess)
	}
	if nick := props["nickname"].(map[string]any); nick["type"] == nil {
		t.Errorf("nickname wrapper = %v", nick)
	}
	if extra := props["extra_metadata"].(map[string]any); extra["type"] != "object" {
		t.Errorf("extra_metadata Struct = %v", extra)
	}
	if val := props["single_value"].(map[string]any); val["type"] != nil {
		t.Errorf("single_value Value should allow any JSON type, got %v", val)
	}
	if prefs := props["preferences"].(map[string]any); prefs["type"] != "array" {
		t.Errorf("preferences ListValue = %v", prefs)
	}
	if mask := props["update_mask"].(map[string]any); mask["type"] != "string" {
		t.Errorf("update_mask FieldMask = %v", mask)
	}

	// Oneof variants should be present in properties.
	if _, ok := props["contact_email"]; !ok {
		t.Error("expected oneof variant contact_email")
	}
	if _, ok := props["contact_phone"]; !ok {
		t.Error("expected oneof variant contact_phone")
	}

	reqSlice := toStringSlice(t, user["required"])
	if !containsString(reqSlice, "email") || !containsString(reqSlice, "display_name") {
		t.Errorf("User.required = %v, want email and display_name", reqSlice)
	}
	if containsString(reqSlice, "handle") {
		t.Errorf("IgnoreEmpty field handle must not be in User.required: %v", reqSlice)
	}

	// Oneof mutual exclusion rule in draft2020-12.
	allOf, ok := user["allOf"].([]any)
	if !ok || len(allOf) != 1 {
		t.Fatalf("User.allOf = %v, want 1 mutual exclusion entry", user["allOf"])
	}
	notReq := allOf[0].(map[string]any)["not"].(map[string]any)["required"].([]any)
	if len(notReq) != 2 || notReq[0] != "contact_email" || notReq[1] != "contact_phone" {
		t.Errorf("oneof mutual exclusion = %v", notReq)
	}

	// Category self-reference in bundle mode points into #/$defs/Category.
	cat := defs["Category"].(map[string]any)
	catParent := cat["properties"].(map[string]any)["parent"].(map[string]any)
	if catParent["$ref"] != "#/$defs/Category" {
		t.Errorf("Category.parent.$ref = %v, want #/$defs/Category", catParent["$ref"])
	}
}

func TestJSONSchema_OpenAIStrict_RootMessage(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	t.Run("Address root", func(t *testing.T) {
		files := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
			JSONSchemaPreset:      "openai-strict",
			JSONSchemaRootMessage: "Address",
		})
		doc := decodeJSONMap(t, files["user.schema.json"])
		assertOpenAIStrictInvariants(t, doc)
	})

	t.Run("Category recursive root", func(t *testing.T) {
		files := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
			JSONSchemaPreset:      "openai-strict",
			JSONSchemaRootMessage: "Category",
		})
		doc := decodeJSONMap(t, files["user.schema.json"])
		assertOpenAIStrictInvariants(t, doc)

		if _, hasDefs := doc["$defs"]; hasDefs {
			t.Errorf("Category root should have no $defs (only self-ref #), got %v", doc["$defs"])
		}
		props := doc["properties"].(map[string]any)
		parentAnyOf := props["parent"].(map[string]any)["anyOf"].([]any)
		if parentAnyOf[0].(map[string]any)["$ref"] != "#" {
			t.Errorf("Category.parent ref = %v, want #", parentAnyOf[0])
		}
		childrenItems := props["children"].(map[string]any)["items"].(map[string]any)
		if childrenItems["$ref"] != "#" {
			t.Errorf("Category.children.items.$ref = %v, want #", childrenItems["$ref"])
		}
	})

	t.Run("ModelReviewResponse root", func(t *testing.T) {
		contractFile := buildCodeReviewerContractProto(t)
		combined := &descriptorpb.FileDescriptorSet{
			File: append(fds.File, contractFile),
		}
		files := runJSONSchemaPlugin(t, combined, []string{"review_contract.proto"}, &Options{
			JSONSchemaPreset:            "openai-strict",
			JSONSchemaRootMessage:       "ModelReviewResponse",
			JSONSchemaExcludeOutputOnly: true,
		})
		doc := decodeJSONMap(t, files["review_contract.schema.json"])
		assertOpenAIStrictInvariants(t, doc)
	})

	t.Run("rejects ambiguous multi-message bundle", func(t *testing.T) {
		g := newPlugin(t, fds, []string{"user.proto"})
		err := NewRunner().Generate(g, &Options{Lang: "jsonschema", Domain: true, JSONSchemaPreset: "openai-strict"})
		if err == nil {
			t.Fatal("expected error for multi-message bundle without root, got nil")
		}
		if !strings.Contains(err.Error(), "jsonschema_root_message") {
			t.Errorf("error = %q, want mention of jsonschema_root_message", err.Error())
		}
	})

	t.Run("rejects unsupported strict shapes individually", func(t *testing.T) {
		hasAny := false
		for _, f := range fds.File {
			if f.GetName() == "google/protobuf/any.proto" {
				hasAny = true
				break
			}
		}
		extraFiles := []*descriptorpb.FileDescriptorProto{}
		if !hasAny {
			extraFiles = append(extraFiles, protodesc.ToFileDescriptorProto(anypb.File_google_protobuf_any_proto))
		}
		strictProto := &descriptorpb.FileDescriptorProto{
			Name:    proto.String("strict_unsupported.proto"),
			Package: proto.String("strict.v1"),
			Syntax:  proto.String("proto3"),
			Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/strict/v1;strictv1")},
			Dependency: []string{
				"google/protobuf/struct.proto",
				"google/protobuf/any.proto",
			},
			MessageType: []*descriptorpb.DescriptorProto{
				{
					Name: proto.String("MapOnly"),
					Field: []*descriptorpb.FieldDescriptorProto{
						{
							Name:     proto.String("attrs"),
							Number:   proto.Int32(1),
							Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
							Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
							TypeName: proto.String(".strict.v1.MapOnly.AttrsEntry"),
						},
					},
					NestedType: []*descriptorpb.DescriptorProto{
						{
							Name:    proto.String("AttrsEntry"),
							Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
							Field: []*descriptorpb.FieldDescriptorProto{
								{Name: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
								{Name: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
							},
						},
					},
				},
				{
					Name: proto.String("StructOnly"),
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("meta"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Struct")},
					},
				},
				{
					Name: proto.String("AnyOnly"),
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("detail"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Any")},
					},
				},
				{
					Name: proto.String("ListValueOnly"),
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("items_list"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.ListValue")},
					},
				},
				{
					Name:      proto.String("OneofOnly"),
					OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("choice")}},
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("email"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
						{Name: proto.String("phone"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
					},
				},
			},
		}
		combined := &descriptorpb.FileDescriptorSet{
			File: append(append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), extraFiles...), strictProto),
		}
		for _, tc := range []struct {
			root       string
			wantSubstr []string
		}{
			{"MapOnly", []string{"attrs", "map", "not supported under jsonschema_preset=openai-strict"}},
			{"StructOnly", []string{"meta", "Struct", "not supported under jsonschema_preset=openai-strict"}},
			{"AnyOnly", []string{"detail", "Any", "not supported under jsonschema_preset=openai-strict"}},
			{"ListValueOnly", []string{"items_list", "ListValue", "not supported under jsonschema_preset=openai-strict"}},
			{"OneofOnly", []string{"choice", "oneof"}},
		} {
			t.Run(tc.root, func(t *testing.T) {
				g := newPlugin(t, combined, []string{"strict_unsupported.proto"})
				err := NewRunner().Generate(g, &Options{
					Lang:                  "jsonschema",
					Domain:                true,
					JSONSchemaPreset:      "openai-strict",
					JSONSchemaRootMessage: tc.root,
				})
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.root)
				}
				for _, want := range tc.wantSubstr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want substring %q", err.Error(), want)
					}
				}
			})
		}
	})
}

func assertOpenAIStrictInvariants(t *testing.T, doc map[string]any) {
	t.Helper()
	if _, hasSchema := doc["$schema"]; hasSchema {
		t.Error("openai-strict must omit $schema")
	}
	var walk func(path string, node any)
	walk = func(path string, node any) {
		m, ok := node.(map[string]any)
		if !ok {
			if arr, ok := node.([]any); ok {
				for idx, el := range arr {
					walk(path, el)
					_ = idx
				}
			}
			return
		}
		if _, hasRef := m["$ref"]; hasRef && len(m) > 1 {
			t.Errorf("%s: $ref object must not have sibling keywords: %v", path, m)
		}
		if props, hasProps := m["properties"].(map[string]any); hasProps {
			if ap, exists := m["additionalProperties"]; !exists || ap != false {
				t.Errorf("%s: additionalProperties = %v, want false", path, ap)
			}
			req := toStringSlice(t, m["required"])
			for k := range props {
				if !containsString(req, k) {
					t.Errorf("%s: property %q missing from required %v", path, k, req)
				}
			}
		}
		for k, v := range m {
			walk(path+"."+k, v)
		}
	}
	walk("$", doc)
}

func TestJSONSchema_Gemini_CodeReviewerContract(t *testing.T) {
	fds := buildFileDescriptorSet(t)
	contractFile := buildCodeReviewerContractProto(t)
	combined := &descriptorpb.FileDescriptorSet{
		File: append(fds.File, contractFile),
	}

	files := runJSONSchemaPlugin(t, combined, []string{"review_contract.proto"}, &Options{
		JSONSchemaPreset:            "gemini",
		JSONSchemaRootMessage:       "ModelReviewResponse",
		JSONSchemaExcludeOutputOnly: true,
	})

	raw, ok := files["review_contract.schema.json"]
	if !ok {
		t.Fatalf("expected review_contract.schema.json, got %v", mapKeys(files))
	}
	doc := decodeJSONMap(t, raw)

	if _, hasSchema := doc["$schema"]; hasSchema {
		t.Error("gemini preset must omit $schema")
	}
	if doc["additionalProperties"] != false {
		t.Errorf("root additionalProperties = %v, want false", doc["additionalProperties"])
	}
	ordering := toStringSlice(t, doc["propertyOrdering"])
	if len(ordering) != 2 || ordering[0] != "summary" || ordering[1] != "findings" {
		t.Errorf("root propertyOrdering = %v, want [summary findings]", ordering)
	}
	req := toStringSlice(t, doc["required"])
	if len(req) != 1 || req[0] != "findings" {
		t.Errorf("root required = %v, want [findings]", req)
	}

	defs := doc["$defs"].(map[string]any)
	finding := defs["Finding"].(map[string]any)
	if finding["additionalProperties"] != false {
		t.Errorf("Finding.additionalProperties = %v, want false", finding["additionalProperties"])
	}
	findingProps := finding["properties"].(map[string]any)
	for _, hidden := range []string{"fingerprint", "anchor", "rule_source"} {
		if _, exists := findingProps[hidden]; exists {
			t.Errorf("OUTPUT_ONLY/skipped field %q must be excluded from JSON Schema", hidden)
		}
	}
	findingReq := toStringSlice(t, finding["required"])
	wantReq := []string{"file", "line", "old_line", "severity", "category", "title", "body"}
	for _, k := range wantReq {
		if !containsString(findingReq, k) {
			t.Errorf("Finding.required = %v, missing %q", findingReq, k)
		}
	}
	if containsString(findingReq, "suggestion") {
		t.Errorf("optional field suggestion must not be in Gemini required: %v", findingReq)
	}
	lineProp := findingProps["line"].(map[string]any)
	if lineProp["description"] != "1-based new-file line number." {
		t.Errorf("line.description = %v", lineProp["description"])
	}
	if lineProp["minimum"] != float64(1) {
		t.Errorf("line.minimum = %v, want 1", lineProp["minimum"])
	}

	sev := defs["Severity"].(map[string]any)
	sevVals := toStringSlice(t, sev["enum"])
	wantSevs := []string{"critical", "warning", "suggestion", "nitpick"}
	if strings.Join(sevVals, ",") != strings.Join(wantSevs, ",") {
		t.Errorf("Severity enum = %v, want %v (skipping SEVERITY_UNSPECIFIED)", sevVals, wantSevs)
	}

	// Verify the same proto generates Go domain types containing OUTPUT_ONLY fields.
	goGen := newPlugin(t, combined, []string{"review_contract.proto"})
	if err := NewRunner().Generate(goGen, &Options{
		Lang:      "go",
		Domain:    true,
		GoPackage: "github.com/example/reviewer/v1/domain;domain",
	}); err != nil {
		t.Fatalf("Go generation failed: %v", err)
	}
	goContent := goGen.Response().File[0].GetContent()
	if !strings.Contains(goContent, "Fingerprint string") || !strings.Contains(goContent, "Anchor      string") {
		t.Error("expected OUTPUT_ONLY fields (Fingerprint, Anchor) to remain in Go domain struct")
	}
}

func TestJSONSchema_PerMessageAndOptions(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	// Per-message output emits one file per top-level message with pruned $defs.
	perMsg := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
		JSONSchemaPerMessage: true,
	})
	for _, wantFile := range []string{
		"user_user.schema.json",
		"user_address.schema.json",
		"user_tag.schema.json",
		"user_category.schema.json",
	} {
		if _, ok := perMsg[wantFile]; !ok {
			t.Errorf("missing per-message file %q (got %v)", wantFile, mapKeys(perMsg))
		}
	}
	addrDoc := decodeJSONMap(t, perMsg["user_address.schema.json"])
	if _, hasDefs := addrDoc["$defs"]; hasDefs {
		t.Errorf("user_address.schema.json should have no $defs, got %v", addrDoc["$defs"])
	}

	// Option matrix: camelCase, int64=string, enum_style=proto/integer, validate=false, output_file.
	camelFiles := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
		JSONSchemaFieldNames:  "camelCase",
		JSONSchemaInt64:       "string",
		JSONSchemaEnumStyle:   "proto",
		JSONSchemaRootMessage: "User",
		Validate:              "false",
		OutputFile:            "custom/user.json",
	})
	if _, ok := camelFiles["custom/user.json"]; !ok {
		t.Fatalf("expected custom/user.json, got %v", mapKeys(camelFiles))
	}
	camelDoc := decodeJSONMap(t, camelFiles["custom/user.json"])
	camelProps := camelDoc["properties"].(map[string]any)
	if _, ok := camelProps["displayName"]; !ok {
		t.Error("expected camelCase field displayName")
	}
	if camelProps["bigNumber"].(map[string]any)["type"] != "string" {
		t.Errorf("bigNumber type = %v, want string", camelProps["bigNumber"])
	}
	if _, hasMin := camelProps["age"].(map[string]any)["minimum"]; hasMin {
		t.Error("validate=false should suppress minimum constraint")
	}
	statusDef := camelDoc["$defs"].(map[string]any)["UserStatus"].(map[string]any)
	statusVals := toStringSlice(t, statusDef["enum"])
	if statusVals[0] != "USER_STATUS_UNSPECIFIED" {
		t.Errorf("enum_style=proto first value = %v, want USER_STATUS_UNSPECIFIED", statusVals[0])
	}

	intEnumFiles := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
		JSONSchemaEnumStyle:   "integer",
		JSONSchemaRootMessage: "User",
	})
	intEnumDoc := decodeJSONMap(t, intEnumFiles["user.schema.json"])
	intStatus := intEnumDoc["$defs"].(map[string]any)["UserStatus"].(map[string]any)
	if intStatus["type"] != "integer" {
		t.Errorf("enum_style=integer type = %v, want integer", intStatus["type"])
	}

	// Error cases.
	errCases := []struct {
		name string
		opts *Options
	}{
		{"unsupported backend", &Options{Lang: "jsonschema", Domain: true, Backend: "firestore"}},
		{"unknown preset", &Options{Lang: "jsonschema", Domain: true, JSONSchemaPreset: "bogus"}},
		{"unknown field_names", &Options{Lang: "jsonschema", Domain: true, JSONSchemaFieldNames: "PascalCase"}},
		{"unknown additional_properties", &Options{Lang: "jsonschema", Domain: true, JSONSchemaAdditionalProperties: "maybe"}},
		{"unknown int64", &Options{Lang: "jsonschema", Domain: true, JSONSchemaInt64: "bigint"}},
		{"unknown enum_style", &Options{Lang: "jsonschema", Domain: true, JSONSchemaEnumStyle: "camel"}},
		{"unknown infer_required", &Options{Lang: "jsonschema", Domain: true, JSONSchemaInferRequired: "yes"}},
		{"unknown omit_unspecified_enums", &Options{Lang: "jsonschema", Domain: true, JSONSchemaOmitUnspecifiedEnums: "yes"}},
		{"unknown inline_refs", &Options{Lang: "jsonschema", Domain: true, JSONSchemaInlineRefs: "yes"}},
		{"unknown root_message", &Options{Lang: "jsonschema", Domain: true, JSONSchemaRootMessage: "DoesNotExist"}},
		{"per_message + root_message", &Options{Lang: "jsonschema", Domain: true, JSONSchemaPerMessage: true, JSONSchemaRootMessage: "User"}},
		{"per_message + output_file", &Options{Lang: "jsonschema", Domain: true, JSONSchemaPerMessage: true, OutputFile: "out.json"}},
		{"go_embed + per_message", &Options{Lang: "jsonschema", Domain: true, JSONSchemaGoEmbed: true, JSONSchemaPerMessage: true}},
		{"go_embed + root_message", &Options{Lang: "jsonschema", Domain: true, JSONSchemaGoEmbed: true, JSONSchemaRootMessage: "User"}},
		{"go_embed + output_file", &Options{Lang: "jsonschema", Domain: true, JSONSchemaGoEmbed: true, OutputFile: "out.go"}},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			g := newPlugin(t, fds, []string{"user.proto"})
			if err := NewRunner().Generate(g, tc.opts); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	t.Run("openai-strict + additional_properties=true isolated", func(t *testing.T) {
		g := newPlugin(t, fds, []string{"user.proto"})
		err := NewRunner().Generate(g, &Options{
			Lang:                           "jsonschema",
			Domain:                         true,
			JSONSchemaPreset:               "openai-strict",
			JSONSchemaRootMessage:          "Address",
			JSONSchemaAdditionalProperties: "true",
		})
		if err == nil {
			t.Fatal("expected error for openai-strict + additional_properties=true, got nil")
		}
		if !strings.Contains(err.Error(), "jsonschema_additional_properties=true") {
			t.Errorf("error = %q, want mention of jsonschema_additional_properties=true", err.Error())
		}

		okFiles := runJSONSchemaPlugin(t, fds, []string{"user.proto"}, &Options{
			JSONSchemaPreset:               "openai-strict",
			JSONSchemaRootMessage:          "Address",
			JSONSchemaAdditionalProperties: "false",
		})
		if _, ok := okFiles["user.schema.json"]; !ok {
			t.Fatalf("expected user.schema.json when additional_properties=false, got %v", mapKeys(okFiles))
		}
	})
}

func TestJSONSchema_ReviewHardeningEdgeCases(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	outOnly := &descriptorpb.FieldOptions{}
	proto.SetExtension(outOnly, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_OUTPUT_ONLY})

	lenAndMinMax := &descriptorpb.FieldOptions{}
	proto.SetExtension(lenAndMinMax, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_String_{
			String_: &validate.StringRules{
				Len:    proto.Uint64(5),
				MinLen: proto.Uint64(1),
				MaxLen: proto.Uint64(10),
			},
		},
	})

	reversedRange := &descriptorpb.FieldOptions{}
	proto.SetExtension(reversedRange, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int32{
			Int32: &validate.Int32Rules{
				GreaterThan: &validate.Int32Rules_Gte{Gte: 10},
				LessThan:    &validate.Int32Rules_Lt{Lt: 5},
			},
		},
	})

	constStr := &descriptorpb.FieldOptions{}
	proto.SetExtension(constStr, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_String_{
			String_: &validate.StringRules{Const: proto.String("fixed")},
		},
	})

	repeatedEnumIn := &descriptorpb.FieldOptions{}
	proto.SetExtension(repeatedEnumIn, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Enum{
			Enum: &validate.EnumRules{In: []int32{1}},
		},
	})

	commonProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("common_shared.proto"),
		Package: proto.String("common.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/common/v1;commonv1")},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("SharedState"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("SHARED_STATE_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("SHARED_STATE_READY"), Number: proto.Int32(1)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("SharedMeta"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("source"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
		},
	}

	edgeProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("edge_contract.proto"),
		Package: proto.String("edge.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/edge/v1;edgev1")},
		Dependency: []string{
			"common_shared.proto",
			"google/api/field_behavior.proto",
			"buf/validate/validate.proto",
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("EdgeDoc"),
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: proto.String("result")},
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("shared"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".common.v1.SharedMeta")},
					{Name: proto.String("states"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".common.v1.SharedState"), Options: repeatedEnumIn},
					{Name: proto.String("exact_code"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: lenAndMinMax},
					{Name: proto.String("outside"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: reversedRange},
					{Name: proto.String("kind_tag"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: constStr},
					{Name: proto.String("server_id"), Number: proto.Int32(6), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0), Options: outOnly},
					{Name: proto.String("client_text"), Number: proto.Int32(7), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
				},
			},
		},
	}

	combined := &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), commonProto, edgeProto),
	}

	// 1. Cross-file refs, repeated enum $defs retention, len precedence, reversed range, and oneof OUTPUT_ONLY exclusion.
	files := runJSONSchemaPlugin(t, combined, []string{"edge_contract.proto"}, &Options{
		JSONSchemaRootMessage:       "EdgeDoc",
		JSONSchemaExcludeOutputOnly: true,
	})
	doc := decodeJSONMap(t, files["edge_contract.schema.json"])
	defs := doc["$defs"].(map[string]any)
	if _, ok := defs["SharedMeta"]; !ok {
		t.Error("expected cross-file imported SharedMeta in $defs")
	}
	if _, ok := defs["SharedState"]; !ok {
		t.Error("expected repeated enum SharedState in $defs when repeated items keep $ref")
	}

	props := doc["properties"].(map[string]any)
	exact := props["exact_code"].(map[string]any)
	if exact["minLength"] != float64(5) || exact["maxLength"] != float64(5) {
		t.Errorf("exact_code lengths = %v, want minLength=5 maxLength=5", exact)
	}
	outside := props["outside"].(map[string]any)
	branches, ok := outside["anyOf"].([]any)
	if !ok || len(branches) != 2 {
		t.Fatalf("reversed range outside = %v, want 2-branch anyOf", outside)
	}
	if _, hasServerID := props["server_id"]; hasServerID {
		t.Error("OUTPUT_ONLY oneof variant server_id should be excluded when jsonschema_exclude_output_only=true")
	}
	if _, hasAllOf := doc["allOf"]; hasAllOf {
		t.Errorf("single remaining oneof variant should not emit allOf mutual exclusion: %v", doc["allOf"])
	}

	// 2. openai-strict with optional const/enum and excluded OUTPUT_ONLY oneof variant.
	strictFiles := runJSONSchemaPlugin(t, combined, []string{"edge_contract.proto"}, &Options{
		JSONSchemaPreset:            "openai-strict",
		JSONSchemaRootMessage:       "EdgeDoc",
		JSONSchemaExcludeOutputOnly: true,
	})
	strictDoc := decodeJSONMap(t, strictFiles["edge_contract.schema.json"])
	strictProps := strictDoc["properties"].(map[string]any)
	kindTag := strictProps["kind_tag"].(map[string]any)
	kindAnyOf, ok := kindTag["anyOf"].([]any)
	if !ok || len(kindAnyOf) != 2 || kindAnyOf[1].(map[string]any)["type"] != "null" {
		t.Errorf("optional const in openai-strict = %v, want anyOf with null branch", kindTag)
	}
}

func TestJSONSchema_FullyQualifiedAndStrictEdgeCases(t *testing.T) {
	fds := buildFileDescriptorSet(t)

	// 1. Two imported messages sharing short name Payload, plus imported Item sharing root short name.
	pkgAProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("pkg_a.proto"),
		Package: proto.String("a.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/a/v1;av1")},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Payload"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("a_val"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
			{
				Name: proto.String("Item"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("ext_id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
		},
	}
	pkgBProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("pkg_b.proto"),
		Package: proto.String("b.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/b/v1;bv1")},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Payload"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("b_val"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()},
				},
			},
		},
	}
	enumStrOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(enumStrOpts, proto2typepb.E_Field, &proto2typepb.FieldOptions{EnumAsString: proto2typepb.OptionalBool_OPTIONAL_BOOL_TRUE})

	explicitReqOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(explicitReqOpts, validate.E_Field, &validate.FieldRules{Required: proto.Bool(true)})

	int64RevOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(int64RevOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int64{
			Int64: &validate.Int64Rules{
				GreaterThan: &validate.Int64Rules_Gte{Gte: 9007199254740993},
				LessThan:    &validate.Int64Rules_Lt{Lt: 9007199254740992},
			},
		},
	})
	int64FwdOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(int64FwdOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int64{
			Int64: &validate.Int64Rules{
				GreaterThan: &validate.Int64Rules_Gte{Gte: 9007199254740992},
				LessThan:    &validate.Int64Rules_Lt{Lt: 9007199254740993},
			},
		},
	})

	mainProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("main_item.proto"),
		Package: proto.String("main.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/main/v1;mainv1")},
		Dependency: []string{
			"pkg_a.proto",
			"pkg_b.proto",
			"buf/validate/validate.proto",
			"proto2type/options.proto",
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("Kind"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("KIND_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("KIND_ONE"), Number: proto.Int32(1)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:      proto.String("Item"),
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("mode")}},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("first"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".a.v1.Payload")},
					{Name: proto.String("second"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".b.v1.Payload")},
					{Name: proto.String("ext_item"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".a.v1.Item")},
					{Name: proto.String("self"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".main.v1.Item")},
					{Name: proto.String("label"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Proto3Optional: proto.Bool(true), Options: explicitReqOpts},
					{Name: proto.String("note"), Number: proto.Int32(6), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Proto3Optional: proto.Bool(true)},
					{Name: proto.String("big_rev"), Number: proto.Int32(7), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: int64RevOpts},
					{Name: proto.String("big_fwd"), Number: proto.Int32(8), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: int64FwdOpts},
					{Name: proto.String("kind_choice"), Number: proto.Int32(9), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".main.v1.Kind"), OneofIndex: proto.Int32(0), Options: enumStrOpts},
				},
				Options: nil,
			},
		},
	}

	// Proto3 optional creates synthetic oneofs at the end of OneofDecl; wire them cleanly.
	itemMsg := mainProto.MessageType[0]
	itemMsg.OneofDecl = append(itemMsg.OneofDecl,
		&descriptorpb.OneofDescriptorProto{Name: proto.String("_label")},
		&descriptorpb.OneofDescriptorProto{Name: proto.String("_note")},
	)
	itemMsg.Field[4].OneofIndex = proto.Int32(1)
	itemMsg.Field[5].OneofIndex = proto.Int32(2)

	combined := &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), pkgAProto, pkgBProto, mainProto),
	}

	// Test draft2020-12: collision resolution, enum_as_string oneof, 64-bit bounds.
	files := runJSONSchemaPlugin(t, combined, []string{"main_item.proto"}, &Options{
		JSONSchemaRootMessage: "Item",
	})
	doc := decodeJSONMap(t, files["main_item.schema.json"])
	props := doc["properties"].(map[string]any)

	firstRef := props["first"].(map[string]any)["$ref"].(string)
	secondRef := props["second"].(map[string]any)["$ref"].(string)
	if firstRef == secondRef || firstRef != "#/$defs/a.v1.Payload" || secondRef != "#/$defs/b.v1.Payload" {
		t.Errorf("Payload refs = (%q, %q), want (#/$defs/a.v1.Payload, #/$defs/b.v1.Payload)", firstRef, secondRef)
	}
	if extRef := props["ext_item"].(map[string]any)["$ref"]; extRef != "#/$defs/a.v1.Item" {
		t.Errorf("ext_item.$ref = %v, want #/$defs/a.v1.Item", extRef)
	}
	if selfRef := props["self"].(map[string]any)["$ref"]; selfRef != "#" {
		t.Errorf("self.$ref = %v, want #", selfRef)
	}
	defs := doc["$defs"].(map[string]any)
	if _, ok := defs["a.v1.Payload"].(map[string]any)["properties"].(map[string]any)["a_val"]; !ok {
		t.Errorf("missing a_val in $defs/a.v1.Payload: %v", defs["a.v1.Payload"])
	}
	if _, ok := defs["b.v1.Payload"].(map[string]any)["properties"].(map[string]any)["b_val"]; !ok {
		t.Errorf("missing b_val in $defs/b.v1.Payload: %v", defs["b.v1.Payload"])
	}
	if _, ok := defs["a.v1.Item"].(map[string]any)["properties"].(map[string]any)["ext_id"]; !ok {
		t.Errorf("missing ext_id in $defs/a.v1.Item: %v", defs["a.v1.Item"])
	}
	if kindRef := props["kind_choice"].(map[string]any)["$ref"]; kindRef != "#/$defs/Kind" {
		t.Errorf("kind_choice.$ref = %v, want #/$defs/Kind", kindRef)
	}
	if _, ok := defs["Kind"]; !ok {
		t.Errorf("expected Kind enum definition in $defs, got %v", defs)
	}

	bigRev := props["big_rev"].(map[string]any)
	if branches, ok := bigRev["anyOf"].([]any); !ok || len(branches) != 2 {
		t.Errorf("big_rev = %v, want 2-branch anyOf for reversed int64 bounds", bigRev)
	}
	bigFwd := props["big_fwd"].(map[string]any)
	if _, hasAnyOf := bigFwd["anyOf"]; hasAnyOf {
		t.Errorf("big_fwd = %v, want no anyOf for forward int64 bounds", bigFwd)
	}
	if bigFwd["minimum"] == nil || bigFwd["exclusiveMaximum"] == nil {
		t.Errorf("big_fwd = %v, want minimum and exclusiveMaximum", bigFwd)
	}

	// Test openai-strict: explicitly required optional stays non-nullable; unannotated optional is nullable.
	strictFiles := runJSONSchemaPlugin(t, combined, []string{"main_item.proto"}, &Options{
		JSONSchemaPreset:      "openai-strict",
		JSONSchemaRootMessage: "Item",
	})
	strictDoc := decodeJSONMap(t, strictFiles["main_item.schema.json"])
	strictProps := strictDoc["properties"].(map[string]any)
	if strictProps["label"].(map[string]any)["type"] != "string" {
		t.Errorf("explicitly required optional label = %v, want non-nullable type string", strictProps["label"])
	}
	noteTypes := toStringSlice(t, strictProps["note"].(map[string]any)["type"])
	if len(noteTypes) != 2 || noteTypes[0] != "string" || noteTypes[1] != "null" {
		t.Errorf("unannotated optional note type = %v, want [string null]", noteTypes)
	}

	// Duplicate JSON property name override on oneof variants must fail cleanly.
	dupName := func() *descriptorpb.FieldOptions {
		o := &descriptorpb.FieldOptions{}
		proto.SetExtension(o, proto2typepb.E_Field, &proto2typepb.FieldOptions{Name: "value"})
		return o
	}
	dupProto := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("dup_oneof.proto"),
		Package:    proto.String("dup.v1"),
		Syntax:     proto.String("proto3"),
		Options:    &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/dup/v1;dupv1")},
		Dependency: []string{"proto2type/options.proto"},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:      proto.String("DupMsg"),
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("val")}},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("str_val"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0), Options: dupName()},
					{Name: proto.String("int_val"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), OneofIndex: proto.Int32(0), Options: dupName()},
				},
			},
		},
	}
	dupFDS := &descriptorpb.FileDescriptorSet{File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), dupProto)}
	dupGen := newPlugin(t, dupFDS, []string{"dup_oneof.proto"})
	err := NewRunner().Generate(dupGen, &Options{Lang: "jsonschema", Domain: true})
	if err == nil {
		t.Fatal("expected error for duplicate JSON property name across oneof variants, got nil")
	}
	for _, want := range []string{"value", "str_val", "int_val"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want substring %q", err.Error(), want)
		}
	}

	// Package-less imported Payload colliding with local a.Payload must get distinct $defs keys.
	noPkgProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("nopkg.proto"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/nopkg;nopkg")},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Payload"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("nopkg_val"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum()},
				},
			},
		},
	}
	reqBehavior := &descriptorpb.FieldOptions{}
	proto.SetExtension(reqBehavior, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_REQUIRED})
	revAndInInt64 := &descriptorpb.FieldOptions{}
	proto.SetExtension(revAndInInt64, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int64{
			Int64: &validate.Int64Rules{
				GreaterThan: &validate.Int64Rules_Gte{Gte: 20},
				LessThan:    &validate.Int64Rules_Lt{Lt: 10},
				In:          []int64{5, 25},
			},
		},
	})
	openEnumIn := &descriptorpb.FieldOptions{}
	proto.SetExtension(openEnumIn, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Enum{
			Enum: &validate.EnumRules{In: []int32{7}},
		},
	})

	pkgCollisionProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("pkg_collision.proto"),
		Package: proto.String("a"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/a;av1")},
		Dependency: []string{
			"nopkg.proto",
			"google/protobuf/wrappers.proto",
			"google/api/field_behavior.proto",
			"buf/validate/validate.proto",
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("OpenStatus"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("OPEN_STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("OPEN_STATUS_OK"), Number: proto.Int32(1)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Payload"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("local_val"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
			{
				Name: proto.String("Holder"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("local_p"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".a.Payload")},
					{Name: proto.String("ext_p"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".Payload")},
					{Name: proto.String("req_wrap"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.StringValue"), Options: reqBehavior},
					{Name: proto.String("opt_wrap"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.StringValue")},
					{Name: proto.String("num_choice"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: revAndInInt64},
				},
			},
			{
				Name: proto.String("EnumHolder"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("status"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".a.OpenStatus"), Options: openEnumIn},
				},
			},
		},
	}
	colFDS := &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), noPkgProto, pkgCollisionProto),
	}

	colStrict := runJSONSchemaPlugin(t, colFDS, []string{"pkg_collision.proto"}, &Options{
		JSONSchemaPreset:      "openai-strict",
		JSONSchemaRootMessage: "Holder",
	})
	colDoc := decodeJSONMap(t, colStrict["pkg_collision.schema.json"])
	colProps := colDoc["properties"].(map[string]any)
	localRef := colProps["local_p"].(map[string]any)["anyOf"].([]any)[0].(map[string]any)["$ref"].(string)
	extRef := colProps["ext_p"].(map[string]any)["anyOf"].([]any)[0].(map[string]any)["$ref"].(string)
	if localRef == extRef || localRef != "#/$defs/Payload" || extRef != "#/$defs/Payload_2" {
		t.Errorf("package-less collision refs = (%q, %q), want (#/$defs/Payload, #/$defs/Payload_2)", localRef, extRef)
	}
	colDefs := colDoc["$defs"].(map[string]any)
	if _, ok := colDefs["Payload"].(map[string]any)["properties"].(map[string]any)["local_val"]; !ok {
		t.Errorf("expected local_val in $defs/Payload: %v", colDefs["Payload"])
	}
	if _, ok := colDefs["Payload_2"].(map[string]any)["properties"].(map[string]any)["nopkg_val"]; !ok {
		t.Errorf("expected nopkg_val in $defs/Payload_2: %v", colDefs["Payload_2"])
	}

	if reqWrapType := colProps["req_wrap"].(map[string]any)["type"]; reqWrapType != "string" {
		t.Errorf("required StringValue type = %v, want non-nullable \"string\"", reqWrapType)
	}
	optWrapTypes := toStringSlice(t, colProps["opt_wrap"].(map[string]any)["type"])
	if len(optWrapTypes) != 2 || optWrapTypes[0] != "string" || optWrapTypes[1] != "null" {
		t.Errorf("optional StringValue type = %v, want [string null]", optWrapTypes)
	}

	numChoice := colProps["num_choice"].(map[string]any)
	outerAnyOf, ok := numChoice["anyOf"].([]any)
	if !ok || len(outerAnyOf) != 2 {
		t.Fatalf("num_choice = %v, want outer 2-branch anyOf", numChoice)
	}
	if outerAnyOf[1].(map[string]any)["type"] != "null" {
		t.Errorf("num_choice anyOf[1] = %v, want type null", outerAnyOf[1])
	}
	if _, hasEnumSibling := numChoice["enum"]; hasEnumSibling {
		t.Errorf("num_choice must not keep enum sibling outside null-branch wrapper: %v", numChoice)
	}
	innerConstrained := outerAnyOf[0].(map[string]any)
	if _, ok := innerConstrained["anyOf"].([]any); !ok || innerConstrained["enum"] == nil {
		t.Errorf("num_choice inner branch = %v, want reversed anyOf + enum inside non-null branch", innerConstrained)
	}

	// Open enum.in=[7]: integer style emits {type: integer, enum: [7]}; short style fails explicitly.
	intEnumOnly := runJSONSchemaPlugin(t, colFDS, []string{"pkg_collision.proto"}, &Options{
		JSONSchemaEnumStyle:   "integer",
		JSONSchemaRootMessage: "EnumHolder",
	})
	enumDoc := decodeJSONMap(t, intEnumOnly["pkg_collision.schema.json"])
	statusSchema := enumDoc["properties"].(map[string]any)["status"].(map[string]any)
	if statusSchema["type"] != "integer" {
		t.Errorf("open enum in=[7] integer mode type = %v, want integer", statusSchema["type"])
	}
	if _, hasRef := statusSchema["$ref"]; hasRef {
		t.Errorf("open enum in=[7] should drop $ref, got %v", statusSchema)
	}
	allowedNums := statusSchema["enum"].([]any)
	if len(allowedNums) != 1 || allowedNums[0] != float64(7) {
		t.Errorf("open enum in=[7] enum = %v, want [7]", allowedNums)
	}

	shortEnumGen := newPlugin(t, colFDS, []string{"pkg_collision.proto"})
	if err := NewRunner().Generate(shortEnumGen, &Options{
		Lang:                  "jsonschema",
		Domain:                true,
		JSONSchemaEnumStyle:   "short",
		JSONSchemaRootMessage: "EnumHolder",
	}); err == nil {
		t.Fatal("expected error for open enum in=[7] under jsonschema_enum_style=short, got nil")
	}

	// google.protobuf.NullValue with enum.in=[0] preserves {"type": "null"}; non-zero in fails.
	nullIn0 := &descriptorpb.FieldOptions{}
	proto.SetExtension(nullIn0, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Enum{Enum: &validate.EnumRules{In: []int32{0}}},
	})
	nullIn1 := &descriptorpb.FieldOptions{}
	proto.SetExtension(nullIn1, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Enum{Enum: &validate.EnumRules{In: []int32{1}}},
	})
	nullProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("null_enum.proto"),
		Package: proto.String("nullv.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("github.com/example/nullv/v1;nullvv1")},
		Dependency: []string{
			"google/protobuf/struct.proto",
			"buf/validate/validate.proto",
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("NullOk"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("n"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".google.protobuf.NullValue"), Options: nullIn0},
				},
			},
			{
				Name: proto.String("NullBad"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("n"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".google.protobuf.NullValue"), Options: nullIn1},
				},
			},
		},
	}
	nullFDS := &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), nullProto),
	}
	nullFiles := runJSONSchemaPlugin(t, nullFDS, []string{"null_enum.proto"}, &Options{
		JSONSchemaRootMessage: "NullOk",
	})
	nullDoc := decodeJSONMap(t, nullFiles["null_enum.schema.json"])
	if gotType := nullDoc["properties"].(map[string]any)["n"].(map[string]any)["type"]; gotType != "null" {
		t.Errorf("NullValue with enum.in=[0] type = %v, want \"null\"", gotType)
	}
	nullBadGen := newPlugin(t, nullFDS, []string{"null_enum.proto"})
	if err := NewRunner().Generate(nullBadGen, &Options{
		Lang:                  "jsonschema",
		Domain:                true,
		JSONSchemaRootMessage: "NullBad",
	}); err == nil {
		t.Fatal("expected error for NullValue with enum.in=[1], got nil")
	}
}

func buildCodeReviewerContractProto(t *testing.T) *descriptorpb.FileDescriptorProto {
	t.Helper()

	reqBehavior := &descriptorpb.FieldOptions{}
	proto.SetExtension(reqBehavior, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_REQUIRED})

	lineOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(lineOpts, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_REQUIRED})
	proto.SetExtension(lineOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int32{
			Int32: &validate.Int32Rules{
				GreaterThan: &validate.Int32Rules_Gte{Gte: 1},
			},
		},
	})

	outOnly := &descriptorpb.FieldOptions{}
	proto.SetExtension(outOnly, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_OUTPUT_ONLY})

	skipField := &descriptorpb.FieldOptions{}
	proto.SetExtension(skipField, proto2typepb.E_Field, &proto2typepb.FieldOptions{Skip: true})

	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String("review_contract.proto"),
		Package: proto.String("reviewer.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("github.com/example/reviewer/v1;reviewerv1"),
		},
		Dependency: []string{
			"google/api/field_behavior.proto",
			"buf/validate/validate.proto",
			"proto2type/options.proto",
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("Severity"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("SEVERITY_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("SEVERITY_CRITICAL"), Number: proto.Int32(1)},
					{Name: proto.String("SEVERITY_WARNING"), Number: proto.Int32(2)},
					{Name: proto.String("SEVERITY_SUGGESTION"), Number: proto.Int32(3)},
					{Name: proto.String("SEVERITY_NITPICK"), Number: proto.Int32(4)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Finding"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("file"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: reqBehavior},
					{Name: proto.String("line"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: lineOpts},
					{Name: proto.String("old_line"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: reqBehavior},
					{Name: proto.String("severity"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".reviewer.v1.Severity"), Options: reqBehavior},
					{Name: proto.String("category"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: reqBehavior},
					{Name: proto.String("title"), Number: proto.Int32(6), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: reqBehavior},
					{Name: proto.String("body"), Number: proto.Int32(7), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: reqBehavior},
					{Name: proto.String("suggestion"), Number: proto.Int32(8), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: proto.String("fingerprint"), Number: proto.Int32(9), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: outOnly},
					{Name: proto.String("anchor"), Number: proto.Int32(10), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: outOnly},
					{Name: proto.String("rule_source"), Number: proto.Int32(11), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: skipField},
				},
			},
			{
				Name: proto.String("ModelReviewResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("summary"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: proto.String("findings"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".reviewer.v1.Finding"), Options: reqBehavior},
				},
			},
		},
		SourceCodeInfo: &descriptorpb.SourceCodeInfo{
			Location: []*descriptorpb.SourceCodeInfo_Location{
				{
					// Message 0 ("Finding"), Field 1 ("line") leading comment.
					Path:            []int32{4, 0, 2, 1},
					Span:            []int32{10, 0, 10, 30},
					LeadingComments: proto.String(" 1-based new-file line number.\n"),
				},
			},
		},
	}
}

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func toStringSlice(t *testing.T, v any) []string {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		t.Fatalf("expected []any, got %T (%v)", v, v)
	}
	out := make([]string, len(arr))
	for i, item := range arr {
		out[i] = item.(string)
	}
	return out
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
