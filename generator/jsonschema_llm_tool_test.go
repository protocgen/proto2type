package generator

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	validate "buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	"buf.build/go/protovalidate"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

func buildGoogleTypeDateProto() *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String("google/type/date.proto"),
		Package: proto.String("google.type"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("google.golang.org/genproto/googleapis/type/date;date"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Date"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("year"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()},
					{Name: proto.String("month"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()},
					{Name: proto.String("day"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()},
				},
			},
		},
	}
}

func buildCommonAuditProto() *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String("azra/common/v1/audit.proto"),
		Package: proto.String("azra.common.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/azra/common/v1;commonv1"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("AuditContext"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("actor_id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
			},
		},
	}
}

func buildLLMToolTestFDS(t *testing.T) *descriptorpb.FileDescriptorSet {
	t.Helper()
	base := buildFileDescriptorSet(t)

	// Field options helpers.
	reqBehavior := &descriptorpb.FieldOptions{}
	proto.SetExtension(reqBehavior, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_REQUIRED})

	outOnlyBehavior := &descriptorpb.FieldOptions{}
	proto.SetExtension(outOnlyBehavior, annotations.E_FieldBehavior, []annotations.FieldBehavior{annotations.FieldBehavior_OUTPUT_ONLY})

	reqValidate := &descriptorpb.FieldOptions{}
	proto.SetExtension(reqValidate, validate.E_Field, &validate.FieldRules{Required: proto.Bool(true)})

	patientIDOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(patientIDOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_String_{
			String_: &validate.StringRules{MinLen: proto.Uint64(1), MaxLen: proto.Uint64(64)},
		},
	})

	ageGtOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(ageGtOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int32{
			Int32: &validate.Int32Rules{
				GreaterThan: &validate.Int32Rules_Gt{Gt: 0},
				LessThan:    &validate.Int32Rules_Lte{Lte: 120},
			},
		},
	})

	pageSizeIgnoreEmptyOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(pageSizeIgnoreEmptyOpts, validate.E_Field, &validate.FieldRules{
		Ignore: validate.Ignore_IGNORE_IF_ZERO_VALUE.Enum(),
		Type: &validate.FieldRules_Int32{
			Int32: &validate.Int32Rules{
				GreaterThan: &validate.Int32Rules_Gte{Gte: 1},
				LessThan:    &validate.Int32Rules_Lte{Lte: 200},
			},
		},
	})

	modeIgnoreEmptyOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(modeIgnoreEmptyOpts, validate.E_Field, &validate.FieldRules{
		Ignore: validate.Ignore_IGNORE_IF_ZERO_VALUE.Enum(),
		Type: &validate.FieldRules_String_{
			String_: &validate.StringRules{
				In: []string{"", "fast", "thorough"},
			},
		},
	})

	tagsOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(tagsOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Repeated{
			Repeated: &validate.RepeatedRules{
				MinItems: proto.Uint64(1),
				MaxItems: proto.Uint64(5),
				Items: &validate.FieldRules{
					Type: &validate.FieldRules_String_{
						String_: &validate.StringRules{
							MinLen:  proto.Uint64(2),
							MaxLen:  proto.Uint64(16),
							Pattern: proto.String("^[a-z0-9_]+$"),
						},
					},
				},
			},
		},
	})

	scoresOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(scoresOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Repeated{
			Repeated: &validate.RepeatedRules{
				Items: &validate.FieldRules{
					Type: &validate.FieldRules_Int32{
						Int32: &validate.Int32Rules{
							GreaterThan: &validate.Int32Rules_Gte{Gte: 0},
							LessThan:    &validate.Int32Rules_Lte{Lte: 100},
						},
					},
				},
			},
		},
	})

	reasonsOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(reasonsOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Repeated{
			Repeated: &validate.RepeatedRules{
				Items: &validate.FieldRules{
					Type: &validate.FieldRules_Enum{
						Enum: &validate.EnumRules{
							DefinedOnly: proto.Bool(true),
							NotIn:       []int32{0, 3},
						},
					},
				},
			},
		},
	})

	statusNotZeroOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(statusNotZeroOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Enum{
			Enum: &validate.EnumRules{
				DefinedOnly: proto.Bool(true),
				NotIn:       []int32{0},
			},
		},
	})

	celFieldOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(celFieldOpts, validate.E_Field, &validate.FieldRules{
		Cel: []*validate.Rule{
			{
				Id:         proto.String("non_blank_note"),
				Message:    proto.String("note must be non-blank"),
				Expression: proto.String("this.trim().size() > 0"),
			},
		},
	})

	genOpts := &descriptorpb.FieldOptions{}
	proto.SetExtension(genOpts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int64{
			Int64: &validate.Int64Rules{
				GreaterThan: &validate.Int64Rules_Gt{Gt: 0},
			},
		},
	})

	msgOpts := &descriptorpb.MessageOptions{}
	proto.SetExtension(msgOpts, validate.E_Message, &validate.MessageRules{
		Cel: []*validate.Rule{
			{
				Id:         proto.String("date_window"),
				Message:    proto.String("end_date must be on or after start_date"),
				Expression: proto.String("!has(this.start_date) || !has(this.end_date) || this.end_date.year >= this.start_date.year"),
			},
		},
	})

	oneofReqOpts := &descriptorpb.OneofOptions{}
	proto.SetExtension(oneofReqOpts, validate.E_Oneof, &validate.OneofRules{Required: proto.Bool(true)})

	primaryProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("azra/tools/v1/triage.proto"),
		Package: proto.String("azra.tools.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/azra/tools/v1;toolsv1"),
		},
		Dependency: []string{
			"buf/validate/validate.proto",
			"google/api/field_behavior.proto",
			"google/type/date.proto",
			"azra/common/v1/audit.proto",
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("TriageAction"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("TRIAGE_ACTION_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("TRIAGE_ACTION_ACCEPT"), Number: proto.Int32(1)},
					{Name: proto.String("TRIAGE_ACTION_DISMISS"), Number: proto.Int32(2)},
					{Name: proto.String("TRIAGE_ACTION_INTERNAL_ONLY"), Number: proto.Int32(3)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("RangeSpec"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("label"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: patientIDOpts},
				},
			},
			{
				Name: proto.String("CycleNode"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("name"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
					{Name: proto.String("next"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.CycleNode")},
					{Name: proto.String("other"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.MutualB")},
				},
			},
			{
				Name: proto.String("MutualB"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("back"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.CycleNode")},
				},
			},
			{
				Name:    proto.String("TriageMutationRequest"),
				Options: msgOpts,
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: proto.String("target"), Options: oneofReqOpts},
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("audit"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.common.v1.AuditContext"), Options: reqValidate},
					{Name: proto.String("patient_id"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: patientIDOpts},
					{Name: proto.String("age_years"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: ageGtOpts},
					{Name: proto.String("page_size"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: pageSizeIgnoreEmptyOpts},
					{Name: proto.String("mode"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: modeIgnoreEmptyOpts},
					{Name: proto.String("tags"), Number: proto.Int32(6), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: tagsOpts},
					{Name: proto.String("scores"), Number: proto.Int32(7), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: scoresOpts},
					{Name: proto.String("reasons"), Number: proto.Int32(8), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".azra.tools.v1.TriageAction"), Options: reasonsOpts},
					{Name: proto.String("action"), Number: proto.Int32(9), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".azra.tools.v1.TriageAction"), Options: statusNotZeroOpts},
					{Name: proto.String("note"), Number: proto.Int32(10), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: celFieldOpts},
					{Name: proto.String("generation"), Number: proto.Int32(11), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: genOpts},
					{Name: proto.String("start_date"), Number: proto.Int32(12), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.type.Date")},
					{Name: proto.String("end_date"), Number: proto.Int32(13), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.type.Date")},
					{Name: proto.String("range_spec"), Number: proto.Int32(14), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.RangeSpec")},
					{Name: proto.String("tree"), Number: proto.Int32(15), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.CycleNode")},
					{Name: proto.String("server_token"), Number: proto.Int32(16), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: outOnlyBehavior},
					{Name: proto.String("report_id"), Number: proto.Int32(17), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
					{Name: proto.String("external_ref"), Number: proto.Int32(18), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
					{Name: proto.String("explicit_req_opt"), Number: proto.Int32(19), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Proto3Optional: proto.Bool(true), Options: reqBehavior},
				},
			},
		},
		SourceCodeInfo: &descriptorpb.SourceCodeInfo{
			Location: []*descriptorpb.SourceCodeInfo_Location{
				{
					Path:            []int32{4, 3},
					Span:            []int32{1, 0, 1, 20},
					LeadingComments: proto.String(" Triage a report finding.\n"),
				},
				{
					Path:            []int32{4, 3, 2, 1},
					Span:            []int32{2, 0, 2, 20},
					LeadingComments: proto.String(" Unique patient identifier.\n"),
				},
				{
					Path:            []int32{4, 3, 2, 16},
					Span:            []int32{3, 0, 3, 20},
					LeadingComments: proto.String(" Internal report UUID.\n"),
				},
			},
		},
	}
	primaryProto.MessageType[3].OneofDecl = append(primaryProto.MessageType[3].OneofDecl, &descriptorpb.OneofDescriptorProto{Name: proto.String("_explicit_req_opt")})
	primaryProto.MessageType[3].Field[18].OneofIndex = proto.Int32(1)

	secondaryProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("azra/tools/v1/lookup.proto"),
		Package: proto.String("azra.tools.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/azra/tools/v1;toolsv1"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("LookupReportRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("report_id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name: proto.String("Filter"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{Name: proto.String("include_archived"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum()},
						},
					},
				},
			},
		},
	}

	extraFiles := []*descriptorpb.FileDescriptorProto{}
	hasDate := false
	for _, f := range base.File {
		if f.GetName() == "google/type/date.proto" {
			hasDate = true
			break
		}
	}
	if !hasDate {
		extraFiles = append(extraFiles, buildGoogleTypeDateProto())
	}
	extraFiles = append(extraFiles, buildCommonAuditProto(), primaryProto, secondaryProto)

	return &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, base.File...), extraFiles...),
	}
}

func TestJSONSchema_LLMToolPreset_AllCIP1026Cases(t *testing.T) {
	fds := buildLLMToolTestFDS(t)
	files := runJSONSchemaPlugin(t, fds, []string{"azra/tools/v1/triage.proto"}, &Options{
		JSONSchemaPreset:       "llm-tool",
		JSONSchemaRootMessage:  "TriageMutationRequest",
		JSONSchemaExcludeTypes: "azra.common.v1.AuditContext",
	})

	raw, ok := files["azra/tools/v1/triage.schema.json"]
	if !ok {
		t.Fatalf("expected triage.schema.json, got %v", mapKeys(files))
	}
	doc := decodeJSONMap(t, raw)

	// 1. No $schema, no $defs, no dangling $ref anywhere.
	if _, hasSchema := doc["$schema"]; hasSchema {
		t.Error("llm-tool must omit $schema")
	}
	if _, hasDefs := doc["$defs"]; hasDefs {
		t.Errorf("llm-tool must inline schemas and omit $defs: %v", doc["$defs"])
	}
	if strings.Contains(raw, `"$ref"`) {
		t.Errorf("llm-tool schema must contain zero $ref pointers:\n%s", raw)
	}
	if doc["additionalProperties"] != false {
		t.Errorf("additionalProperties = %v, want false", doc["additionalProperties"])
	}

	// 2. Object description includes message comment, message-level CEL rule, and required oneof hint.
	desc, _ := doc["description"].(string)
	for _, want := range []string{
		"Triage a report finding.",
		"end_date must be on or after start_date",
		"Set exactly one of: report_id, external_ref.",
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("root description %q missing %q", desc, want)
		}
	}
	if _, hasAllOf := doc["allOf"]; hasAllOf {
		t.Errorf("llm-tool should not emit allOf/not for oneofs: %v", doc["allOf"])
	}

	props := doc["properties"].(map[string]any)

	// 3. Excluded types and OUTPUT_ONLY fields omitted.
	if _, hasAudit := props["audit"]; hasAudit {
		t.Error("excluded type AuditContext field 'audit' must be omitted")
	}
	if _, hasServerTok := props["server_token"]; hasServerTok {
		t.Error("OUTPUT_ONLY field 'server_token' must be omitted")
	}

	// 4. Inferred + explicit required fields, while IgnoreEmpty & optional stay non-required.
	req := toStringSlice(t, doc["required"])
	for _, wantReq := range []string{"patient_id", "age_years", "tags", "action", "note", "generation", "explicit_req_opt"} {
		if !containsString(req, wantReq) {
			t.Errorf("expected %q in required %v", wantReq, req)
		}
	}
	for _, notReq := range []string{"page_size", "mode", "scores", "reasons", "start_date", "range_spec", "report_id", "external_ref", "audit"} {
		if containsString(req, notReq) {
			t.Errorf("did not expect %q in required %v", notReq, req)
		}
	}

	// 5. IgnoreEmpty keeps bounds and strips "" from string enum.
	pageSize := props["page_size"].(map[string]any)
	if pageSize["minimum"] != float64(1) || pageSize["maximum"] != float64(200) {
		t.Errorf("page_size bounds = %v, want minimum=1 maximum=200", pageSize)
	}
	mode := props["mode"].(map[string]any)
	modeEnum := toStringSlice(t, mode["enum"])
	if !slices.Equal(modeEnum, []string{"fast", "thorough"}) {
		t.Errorf("mode.enum = %v, want [fast thorough]", modeEnum)
	}

	// 6. repeated.items string, numeric, and enum constraints.
	tags := props["tags"].(map[string]any)
	tagItems := tags["items"].(map[string]any)
	if tagItems["minLength"] != float64(2) || tagItems["maxLength"] != float64(16) || tagItems["pattern"] != "^[a-z0-9_]+$" {
		t.Errorf("tags.items = %v", tagItems)
	}
	scoresItems := props["scores"].(map[string]any)["items"].(map[string]any)
	if scoresItems["minimum"] != float64(0) || scoresItems["maximum"] != float64(100) {
		t.Errorf("scores.items = %v", scoresItems)
	}
	reasonItems := props["reasons"].(map[string]any)["items"].(map[string]any)
	reasonEnum := toStringSlice(t, reasonItems["enum"])
	if !slices.Equal(reasonEnum, []string{"TRIAGE_ACTION_ACCEPT", "TRIAGE_ACTION_DISMISS"}) {
		t.Errorf("reasons.items.enum = %v, want [TRIAGE_ACTION_ACCEPT TRIAGE_ACTION_DISMISS]", reasonEnum)
	}

	// 7. Proto enum style without *_UNSPECIFIED.
	action := props["action"].(map[string]any)
	actionEnum := toStringSlice(t, action["enum"])
	if containsString(actionEnum, "TRIAGE_ACTION_UNSPECIFIED") {
		t.Errorf("action.enum must omit TRIAGE_ACTION_UNSPECIFIED: %v", actionEnum)
	}
	if !slices.Equal(actionEnum, []string{"TRIAGE_ACTION_ACCEPT", "TRIAGE_ACTION_DISMISS", "TRIAGE_ACTION_INTERNAL_ONLY"}) {
		t.Errorf("action.enum = %v", actionEnum)
	}

	// 8. Comments + field CEL messages + oneof variant comment.
	if pidDesc := props["patient_id"].(map[string]any)["description"]; pidDesc != "Unique patient identifier." {
		t.Errorf("patient_id.description = %v", pidDesc)
	}
	if noteDesc, _ := props["note"].(map[string]any)["description"].(string); !strings.Contains(noteDesc, "note must be non-blank") {
		t.Errorf("note.description = %q, want field CEL message", noteDesc)
	}
	if rptDesc := props["report_id"].(map[string]any)["description"]; rptDesc != "Internal report UUID." {
		t.Errorf("oneof variant report_id.description = %v", rptDesc)
	}

	// 9. int64 as numeric string with pattern + bounds hint.
	genProp := props["generation"].(map[string]any)
	if genProp["type"] != "string" || genProp["pattern"] != "^-?[0-9]+$" {
		t.Errorf("generation = %v, want string + integer pattern", genProp)
	}
	if genDesc, _ := genProp["description"].(string); !strings.Contains(genDesc, "> 0") {
		t.Errorf("generation.description = %q, want int64 bounds hint", genDesc)
	}

	// 10. Honest google.type.Date object.
	startDate := props["start_date"].(map[string]any)
	if startDate["type"] != "object" || startDate["additionalProperties"] != false {
		t.Errorf("start_date = %v, want object with additionalProperties=false", startDate)
	}
	dateProps := startDate["properties"].(map[string]any)
	for _, k := range []string{"year", "month", "day"} {
		if dateProps[k].(map[string]any)["type"] != "integer" {
			t.Errorf("start_date.%s = %v, want integer", k, dateProps[k])
		}
	}

	// 11. Inlined nested non-cyclic message preserves nested required fields.
	rangeSpec := props["range_spec"].(map[string]any)
	if rangeSpec["type"] != "object" {
		t.Errorf("range_spec = %v, want inlined object", rangeSpec)
	}
	rangeReq := toStringSlice(t, rangeSpec["required"])
	if !slices.Equal(rangeReq, []string{"label"}) {
		t.Errorf("inlined range_spec.required = %v, want [label]", rangeReq)
	}

	// 12. Cyclic messages break without $ref and stay open (no additionalProperties: false).
	tree := props["tree"].(map[string]any)
	treeProps := tree["properties"].(map[string]any)
	nextNode := treeProps["next"].(map[string]any)
	if nextNode["type"] != "object" || !strings.Contains(nextNode["description"].(string), "CycleNode") {
		t.Errorf("self-cycle node.next = %v, want recursive object fallback", nextNode)
	}
	if _, hasAP := nextNode["additionalProperties"]; hasAP {
		t.Errorf("recursive fallback must stay open (omit additionalProperties): %v", nextNode)
	}
	mutualBack := treeProps["other"].(map[string]any)["properties"].(map[string]any)["back"].(map[string]any)
	if mutualBack["type"] != "object" || !strings.Contains(mutualBack["description"].(string), "CycleNode") {
		t.Errorf("mutual-cycle back = %v, want recursive object fallback", mutualBack)
	}
	if _, hasAP := mutualBack["additionalProperties"]; hasAP {
		t.Errorf("mutual-cycle fallback must stay open (omit additionalProperties): %v", mutualBack)
	}
}

func TestJSONSchema_LLMTool_EdgeReviewCases(t *testing.T) {
	fds := buildLLMToolTestFDS(t)

	// Reversed int64 bounds hint uses "or", single-variant required oneof is required,
	// map with excluded message value type is omitted, and '+'-separated exclude_types works.
	revInt64Opts := &descriptorpb.FieldOptions{}
	proto.SetExtension(revInt64Opts, validate.E_Field, &validate.FieldRules{
		Type: &validate.FieldRules_Int64{
			Int64: &validate.Int64Rules{
				GreaterThan: &validate.Int64Rules_Gt{Gt: 20},
				LessThan:    &validate.Int64Rules_Lt{Lt: 10},
			},
		},
	})
	oneofReqOpts := &descriptorpb.OneofOptions{}
	proto.SetExtension(oneofReqOpts, validate.E_Oneof, &validate.OneofRules{Required: proto.Bool(true)})

	edgeProto := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("azra/tools/v1/edge_review.proto"),
		Package: proto.String("azra.tools.v1"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/azra/tools/v1;toolsv1"),
		},
		Dependency: []string{
			"buf/validate/validate.proto",
			"azra/common/v1/audit.proto",
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("EdgeReviewRequest"),
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: proto.String("choice"), Options: oneofReqOpts},
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("rev_num"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: revInt64Opts},
					{Name: proto.String("sole_choice"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), OneofIndex: proto.Int32(0)},
					{Name: proto.String("hidden_choice"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.common.v1.AuditContext"), OneofIndex: proto.Int32(0)},
					{Name: proto.String("audit_map"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.tools.v1.EdgeReviewRequest.AuditMapEntry")},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name:    proto.String("AuditMapEntry"),
						Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
						Field: []*descriptorpb.FieldDescriptorProto{
							{Name: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
							{Name: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".azra.common.v1.AuditContext")},
						},
					},
				},
			},
		},
	}

	combined := &descriptorpb.FileDescriptorSet{
		File: append(append([]*descriptorpb.FileDescriptorProto{}, fds.File...), edgeProto),
	}

	files := runJSONSchemaPlugin(t, combined, []string{"azra/tools/v1/edge_review.proto"}, &Options{
		JSONSchemaPreset:       "llm-tool",
		JSONSchemaRootMessage:  "EdgeReviewRequest",
		JSONSchemaExcludeTypes: "azra.common.v1.AuditContext+azra.tools.v1.RangeSpec",
	})
	doc := decodeJSONMap(t, files["azra/tools/v1/edge_review.schema.json"])
	props := doc["properties"].(map[string]any)
	if _, hasMap := props["audit_map"]; hasMap {
		t.Error("map with excluded value type AuditContext must be omitted")
	}
	if _, hasHidden := props["hidden_choice"]; hasHidden {
		t.Error("oneof variant with excluded type AuditContext must be omitted")
	}
	revDesc, _ := props["rev_num"].(map[string]any)["description"].(string)
	if !strings.Contains(revDesc, "> 20 or < 10") {
		t.Errorf("rev_num.description = %q, want '> 20 or < 10'", revDesc)
	}
	req := toStringSlice(t, doc["required"])
	if !containsString(req, "sole_choice") {
		t.Errorf("single visible variant of required oneof must be in required: %v", req)
	}
}

func TestJSONSchema_LLMTool_ProtojsonAndProtovalidateRoundTrip(t *testing.T) {
	fds := buildLLMToolTestFDS(t)
	files := runJSONSchemaPlugin(t, fds, []string{"azra/tools/v1/triage.proto"}, &Options{
		JSONSchemaPreset:       "llm-tool",
		JSONSchemaRootMessage:  "TriageMutationRequest",
		JSONSchemaExcludeTypes: "azra.common.v1.AuditContext",
	})
	doc := decodeJSONMap(t, files["azra/tools/v1/triage.schema.json"])
	if doc["type"] != "object" {
		t.Fatalf("unexpected root schema: %v", doc)
	}

	reg, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	desc, err := reg.FindDescriptorByName("azra.tools.v1.TriageMutationRequest")
	if err != nil {
		t.Fatalf("FindDescriptorByName: %v", err)
	}
	msgDesc := desc.(protoreflect.MessageDescriptor)
	validator, err := protovalidate.New()
	if err != nil {
		t.Fatalf("protovalidate.New: %v", err)
	}

	unmarshalAndInjectAudit := func(jsonPayload string) *dynamicpb.Message {
		msg := dynamicpb.NewMessage(msgDesc)
		if err := protojson.Unmarshal([]byte(jsonPayload), msg); err != nil {
			t.Fatalf("protojson.Unmarshal failed for %s: %v", jsonPayload, err)
		}
		// Simulate server-side AuditContext injection (excluded from LLM schema).
		auditField := msgDesc.Fields().ByName("audit")
		auditMsg := dynamicpb.NewMessage(auditField.Message())
		auditMsg.Set(auditField.Message().Fields().ByName("actor_id"), protoreflect.ValueOfString("clinician_1"))
		msg.Set(auditField, protoreflect.ValueOfMessage(auditMsg))
		return msg
	}

	validJSON := `{
		"patient_id": "pat_123",
		"age_years": 62,
		"tags": ["nodule_1"],
		"action": "TRIAGE_ACTION_ACCEPT",
		"note": "Follow up in 6 months",
		"generation": "42",
		"start_date": {"year": 2026, "month": 12, "day": 10},
		"end_date": {"year": 2026, "month": 12, "day": 15},
		"report_id": "rpt_999",
		"explicit_req_opt": "ok"
	}`
	validMsg := unmarshalAndInjectAudit(validJSON)
	if err := validator.Validate(validMsg); err != nil {
		t.Fatalf("expected valid payload to pass protovalidate, got: %v", err)
	}

	invalidCases := []struct {
		name string
		json string
	}{
		{
			name: "missing inferred required patient_id",
			json: `{"age_years":62,"tags":["nodule_1"],"action":"TRIAGE_ACTION_ACCEPT","note":"ok","generation":"42","report_id":"r","explicit_req_opt":"ok"}`,
		},
		{
			name: "out of range IGNORE_IF_ZERO_VALUE page_size",
			json: `{"patient_id":"pat_1","age_years":62,"page_size":999,"tags":["nodule_1"],"action":"TRIAGE_ACTION_ACCEPT","note":"ok","generation":"42","report_id":"r","explicit_req_opt":"ok"}`,
		},
		{
			name: "invalid repeated.items pattern",
			json: `{"patient_id":"pat_1","age_years":62,"tags":["BAD!"],"action":"TRIAGE_ACTION_ACCEPT","note":"ok","generation":"42","report_id":"r","explicit_req_opt":"ok"}`,
		},
		{
			name: "unspecified enum value",
			json: `{"patient_id":"pat_1","age_years":62,"tags":["nodule_1"],"action":"TRIAGE_ACTION_UNSPECIFIED","note":"ok","generation":"42","report_id":"r","explicit_req_opt":"ok"}`,
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			msg := unmarshalAndInjectAudit(tc.json)
			if err := validator.Validate(msg); err == nil {
				t.Fatalf("expected protovalidate error for %s, got nil", tc.name)
			}
		})
	}
}

func TestJSONSchema_GoEmbed_EmitterAndCompilation(t *testing.T) {
	fds := buildLLMToolTestFDS(t)
	targets := []string{
		"azra/tools/v1/triage.proto",
		"azra/tools/v1/lookup.proto",
	}

	run := func() map[string]string {
		return runJSONSchemaPlugin(t, fds, targets, &Options{
			JSONSchemaPreset:       "llm-tool",
			JSONSchemaGoEmbed:      true,
			JSONSchemaExcludeTypes: "azra.common.v1.AuditContext",
		})
	}

	files1 := run()
	files2 := run()

	expectedFiles := []string{
		"example.com/azra/tools/v1/triage_toolschema.pb.go",
		"example.com/azra/tools/v1/lookup_toolschema.pb.go",
		"example.com/azra/tools/v1/toolschema_catalog.pb.go",
	}
	if len(files1) != len(expectedFiles) {
		t.Fatalf("generated files = %v, want %v", mapKeys(files1), expectedFiles)
	}

	fset := token.NewFileSet()
	for _, name := range expectedFiles {
		src, ok := files1[name]
		if !ok {
			t.Fatalf("missing generated file %q", name)
		}
		if files2[name] != src {
			t.Fatalf("non-deterministic output in %s", name)
		}
		formatted, err := format.Source([]byte(src))
		if err != nil {
			t.Fatalf("format.Source(%s): %v\n%s", name, err, src)
		}
		if string(formatted) != src {
			t.Errorf("%s is not gofmt-clean", name)
		}
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			t.Fatalf("parser.ParseFile(%s): %v", name, err)
		}
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "init" {
				t.Errorf("%s must not contain init() functions", name)
			}
		}
	}

	// Compile and run the generated Go package in a temp module, excluding azra.tools.v1.MutualB from catalog.
	embedFiles := runJSONSchemaPlugin(t, fds, targets, &Options{
		JSONSchemaPreset:       "llm-tool",
		JSONSchemaGoEmbed:      true,
		JSONSchemaExcludeTypes: "azra.common.v1.AuditContext+azra.tools.v1.MutualB",
	})
	if len(embedFiles) != 3 {
		t.Fatalf("filtered embed files = %v, want 3 files", mapKeys(embedFiles))
	}
	if strings.Contains(embedFiles["example.com/azra/tools/v1/toolschema_catalog.pb.go"], "azra.tools.v1.MutualB") {
		t.Error("excluded message azra.tools.v1.MutualB must not appear in toolschema_catalog.pb.go")
	}

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/azra/tools/v1\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	for _, name := range expectedFiles {
		base := filepath.Base(name)
		if err := os.WriteFile(filepath.Join(tmpDir, base), []byte(files1[name]), 0o644); err != nil {
			t.Fatalf("write %s: %v", base, err)
		}
	}

	unitTest := `package toolsv1

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestGeneratedToolSchemas(t *testing.T) {
	raw := ToolSchema_TriageMutationRequest()
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed["type"] != "object" {
		t.Fatalf("type = %v, want object", parsed["type"])
	}

	// Mutating returned slice must not affect subsequent calls.
	raw[0] = 'X'
	if ToolSchema_TriageMutationRequest()[0] != '{' {
		t.Fatal("ToolSchema_TriageMutationRequest returned aliased slice")
	}

	checks := []struct {
		fullName string
		want     json.RawMessage
	}{
		{"azra.tools.v1.TriageMutationRequest", ToolSchema_TriageMutationRequest()},
		{"azra.tools.v1.LookupReportRequest", ToolSchema_LookupReportRequest()},
		{"azra.tools.v1.LookupReportRequest.Filter", ToolSchema_LookupReportRequest_Filter()},
	}
	for _, tc := range checks {
		got, ok := LookupToolSchema(tc.fullName)
		if !ok || !bytes.Equal(got, tc.want) {
			t.Fatalf("LookupToolSchema(%q) mismatch: ok=%v got=%s want=%s", tc.fullName, ok, string(got), string(tc.want))
		}
	}
	if _, ok := LookupToolSchema("azra.tools.v1.DoesNotExist"); ok {
		t.Fatal("expected false for unknown message")
	}
	if all := ToolSchemas(); len(all) != 6 {
		t.Fatalf("len(ToolSchemas()) = %d, want 6", len(all))
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "toolschema_verify_test.go"), []byte(unitTest), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	cmd := exec.Command("go", "test", "-v", "-run=^TestGeneratedToolSchemas$", ".")
	cmd.Dir = tmpDir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("compiled generated package test failed: %v\n%s", err, string(out))
	}
}
