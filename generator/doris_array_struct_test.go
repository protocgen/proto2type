package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	proto2typepb "github.com/protocgen/proto2type/proto/proto2type"
)

func TestDorisArrayStruct_SQLTypeSyntax(t *testing.T) {
	validTypes := []string{
		"STRUCT<a:INT>",
		"STRUCT<_a_1:VARCHAR(64), b:BOOLEAN>",
		"ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>>",
		"LIST<STRUCT<pattern_id:STRING,pattern_kind:STRING,match_expression:STRING,is_regex:BOOLEAN,is_active:BOOLEAN>>",
		"ARRAY<STRUCT<name_id:VARCHAR(64),first_nickname_keys:ARRAY<VARCHAR(64)>,effective_at:DATETIMEV2(6)>>",
		"LIST<STRUCT<name_id:STRING,first_nickname_keys:LIST<STRING>,effective_at:TIMESTAMPTZ>>",
		"ARRAY<STRUCT<amount:DECIMALV3(18, 4), nested:STRUCT<flag:BOOLEAN, tags:ARRAY<INT>>>>",
		"array<struct<a:varchar(64), b:int>>",
	}
	for _, vt := range validTypes {
		if !isValidSQLTypeSyntax(vt) {
			t.Errorf("expected isValidSQLTypeSyntax(%q) = true, got false", vt)
		}
	}

	invalidTypes := []string{
		"INT:VARCHAR",
		"VARCHAR(:64)",
		"ARRAY<a:INT>",
		"MAP<a:INT, STRING>",
		"STRUCT<:INT>",
		"STRUCT<a:>",
		"STRUCT<a::INT>",
		"STRUCT<a:INT:STRING>",
		"STRUCT<1a:INT>",
		"STRUCT<a:INT NOT NULL>",
		"ARRAY<STRUCT<a:INT NOT NULL>>",
		"ARRAY<STRUCT<a:INT>; DROP TABLE x>",
		"ARRAY<STRUCT<a:INT> -- comment>",
		"ARRAY<STRUCT<a:INT/*c*/>>",
		"ARRAY<STRUCT<'a':INT>>",
		"ARRAY<STRUCT<a: INT>>",
		"ARRAY<STRUCT<a :INT>>",
		"ARRAY<STRUCT<a:INT,>>",
		"ARRAY<STRUCT<a:INT, >>",
		"ARRAY<STRUCT<a:INT,  b:INT>>",
		"ARRAY<STRUCT<>>",
		"ARRAY<STRUCT<a:INT>(1)>",
		"ARRAY<STRUCT<a:VARCHAR(64) DEFAULT 'x'>>",
		"ARRAY<STRUCT<id:INT>,INT>",
		"LIST<INT,INT>",
		"MAP<INT>",
		"MAP<INT,INT,INT>",
	}
	for _, it := range invalidTypes {
		if isValidSQLTypeSyntax(it) {
			t.Errorf("expected isValidSQLTypeSyntax(%q) = false, got true", it)
		}
	}
}

func TestDorisArrayStruct_IcebergAndStarRocksTypeMapping(t *testing.T) {
	iceCases := []struct {
		doris   string
		iceberg string
		want    string
	}{
		{
			doris:   "ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>>",
			iceberg: "LIST<STRUCT<pattern_id:STRING,pattern_kind:STRING,match_expression:STRING,is_regex:BOOLEAN,is_active:BOOLEAN>>",
			want:    "ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>>",
		},
		{
			doris:   "ARRAY<STRUCT<name_id:VARCHAR(64),first_nickname_keys:ARRAY<VARCHAR(64)>,effective_at:DATETIMEV2(6)>>",
			iceberg: "LIST<STRUCT<name_id:STRING,first_nickname_keys:LIST<STRING>,effective_at:TIMESTAMPTZ>>",
			want:    "ARRAY<STRUCT<name_id:VARCHAR(64),first_nickname_keys:ARRAY<VARCHAR(64)>,effective_at:DATETIME>>",
		},
		{
			doris:   "ARRAY<STRUCT<field_name:VARCHAR(64),field_value:VARCHAR(512),previous_value:VARCHAR(512),origin_kind:VARCHAR(32),actor_id:VARCHAR(128),effective_at:DATETIMEV2(6)>>",
			iceberg: "LIST<STRUCT<field_name:STRING,field_value:STRING,previous_value:STRING,origin_kind:STRING,actor_id:STRING,effective_at:TIMESTAMPTZ>>",
			want:    "ARRAY<STRUCT<field_name:VARCHAR(64),field_value:VARCHAR(512),previous_value:VARCHAR(512),origin_kind:VARCHAR(32),actor_id:VARCHAR(128),effective_at:DATETIME>>",
		},
		{
			doris:   "",
			iceberg: "LIST<STRUCT<name_id:STRING,count:LONG,first_nickname_keys:LIST<STRING>,nested:LIST<LONG>,effective_at:TIMESTAMPTZ>>",
			want:    "ARRAY<STRUCT<name_id:STRING,count:BIGINT,first_nickname_keys:ARRAY<STRING>,nested:ARRAY<BIGINT>,effective_at:DATETIME>>",
		},
		{
			doris:   "ARRAY<STRUCT<a:DATEV2,b:LARGEINT,c:DECIMALV3(10, 2),d:SMALLINT,e:TEXT>>",
			iceberg: "",
			want:    "ARRAY<STRUCT<a:DATE,b:DECIMAL(38, 0),c:DECIMAL(10, 2),d:INT,e:STRING>>",
		},
	}
	for _, tc := range iceCases {
		if got := dorisColumnIcebergDDLType(tc.doris, tc.iceberg); got != tc.want {
			t.Errorf("dorisColumnIcebergDDLType(%q, %q) = %q, want %q", tc.doris, tc.iceberg, got, tc.want)
		}
	}

	if got := (DorisColumnDescriptor{
		DorisType: "ARRAY<STRUCT<name_id:VARCHAR(64),count:LARGEINT,effective_at:DATETIMEV2(6)>>",
	}).CanonicalIcebergSpecType(); got != "LIST<STRUCT<name_id:STRING,count:LONG,effective_at:TIMESTAMPTZ>>" {
		t.Errorf("CanonicalIcebergSpecType() = %q", got)
	}

	if got := dorisColumnStarRocksDDLType("ARRAY<STRUCT<effective_at:DATETIMEV2(6),note:TEXT>>", ""); got != "ARRAY<STRUCT<effective_at DATETIME,note STRING>>" {
		t.Errorf("dorisColumnStarRocksDDLType() = %q", got)
	}
	if got := dorisColumnStarRocksDDLType("ARRAY<STRUCT<dates:MAP<INT,DATEV2>>>", ""); got != "ARRAY<STRUCT<dates MAP<INT, DATE>>>" {
		t.Errorf("dorisColumnStarRocksDDLType(nested MAP) = %q", got)
	}

	if !IsSafeDorisTypeEvolution("ARRAY<STRUCT<a:VARCHAR(64),b:INT>>", "ARRAY<STRUCT<a:VARCHAR(128),b:INT>>") {
		t.Error("expected IsSafeDorisTypeEvolution to accept VARCHAR-widened ARRAY<STRUCT<...>>")
	}
	if IsSafeDorisTypeEvolution("ARRAY<STRUCT<a:VARCHAR(64),b:INT>>", "ARRAY<STRUCT<a:VARCHAR(128),b:BIGINT>>") {
		t.Error("expected IsSafeDorisTypeEvolution to reject INT->BIGINT inside ARRAY<STRUCT<...>> for Doris 4.x")
	}
	if IsSafeDorisTypeEvolution("ARRAY<STRUCT<a:VARCHAR(128),b:INT>>", "ARRAY<STRUCT<a:VARCHAR(64),b:INT>>") {
		t.Error("expected IsSafeDorisTypeEvolution to reject narrowed ARRAY<STRUCT<...>>")
	}
	if !IsSafeIcebergTypeEvolution("LIST<STRUCT<a:VARCHAR(64),b:INT>>", "LIST<STRUCT<a:VARCHAR(128),b:BIGINT>>") {
		t.Error("expected IsSafeIcebergTypeEvolution to accept widened LIST<STRUCT<...>>")
	}
	if !IsSafeIcebergTypeEvolution("LIST<INT>", "LIST<LONG>") {
		t.Error("expected IsSafeIcebergTypeEvolution to accept LIST<INT> -> LIST<LONG>")
	}
}

func buildDorisArrayStructTestFDS() *descriptorpb.FileDescriptorSet {
	tsFDP := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("google/protobuf/timestamp.proto"),
		Package: proto.String("google.protobuf"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("google.golang.org/protobuf/types/known/timestamppb"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Timestamp"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("seconds"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), JsonName: proto.String("seconds")},
					{Name: proto.String("nanos"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), JsonName: proto.String("nanos")},
				},
			},
		},
	}

	optField := func(name string, num int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name:           proto.String(name),
			Number:         proto.Int32(num),
			Label:          descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:           typ.Enum(),
			JsonName:       proto.String(name),
			Proto3Optional: proto.Bool(true),
			OneofIndex:     proto.Int32(0),
		}
	}

	identFDP := &descriptorpb.FileDescriptorProto{
		Syntax:     proto.String("proto3"),
		Name:       proto.String("identity_struct_tables.proto"),
		Package:    proto.String("identity.v1"),
		Dependency: []string{"google/protobuf/timestamp.proto"},
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/identity/v1;identityv1"),
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("EvidenceMatchResult"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("EVIDENCE_MATCH_RESULT_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("EVIDENCE_MATCH_RESULT_AGREE"), Number: proto.Int32(1)},
					{Name: proto.String("EVIDENCE_MATCH_RESULT_CONFLICT"), Number: proto.Int32(2)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("PlaceholderPatternEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("pattern_id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("pattern_kind", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("match_expression", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("is_regex", 4, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
					stage1aScalarField("is_active", 5, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
				},
			},
			{
				Name: proto.String("SourceIdentifierEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("identifier_kind", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					optField("mrn_domain_id", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING),
					stage1aScalarField("assigning_authority", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("raw_value", 4, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("norm_value", 5, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("type_code", 6, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("match_eligible", 7, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
					stage1aScalarField("is_trusted_empi", 8, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
					stage1aScalarField("is_primary", 9, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
				},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("_mrn_domain_id")}},
			},
			{
				Name: proto.String("SourceNameEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("name_id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("first_raw", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("first_nickname_keys", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING, true, nil),
					stage1aScalarField("is_prior", 4, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
					{
						Name:     proto.String("effective_at"),
						Number:   proto.Int32(5),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Timestamp"),
						JsonName: proto.String("effectiveAt"),
					},
				},
			},
			{
				Name: proto.String("CandidateEvidenceItem"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("element_name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					{
						Name:     proto.String("match_result"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
						TypeName: proto.String(".identity.v1.EvidenceMatchResult"),
						JsonName: proto.String("matchResult"),
					},
					stage1aScalarField("points_awarded", 3, descriptorpb.FieldDescriptorProto_TYPE_INT32, false, nil),
					stage1aScalarField("matched_via_previous_a", 4, descriptorpb.FieldDescriptorProto_TYPE_BOOL, false, nil),
				},
			},
			{
				Name: proto.String("GoldenOverrideEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("field_name", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("field_value", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					optField("previous_value", 3, descriptorpb.FieldDescriptorProto_TYPE_STRING),
					stage1aScalarField("origin_kind", 4, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					stage1aScalarField("actor_id", 5, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					{
						Name:     proto.String("effective_at"),
						Number:   proto.Int32(6),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Timestamp"),
						JsonName: proto.String("effectiveAt"),
					},
				},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("_previous_value")}},
			},
			{
				Name: proto.String("ApidTenantIdentityConfigRecord"),
				Options: stage1aMsgOpts(&proto2typepb.TableOptions{
					TableName:           "apid_tenant_identity_config",
					DatabaseScope:       "TENANT",
					SyncTier:            "WHOLE_TABLE",
					UniqueKeyColumns:    []string{"rule_version"},
					DistributedByColumn: "rule_version",
					SequenceCol:         "publication_generation",
				}),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("rule_version", 1, descriptorpb.FieldDescriptorProto_TYPE_INT32, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "INT", IcebergType: "INT", IsUniqueKey: true}, nil)),
					stage1aScalarField("active_creating_feeds", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, true, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "ARRAY<VARCHAR(32)>", IcebergType: "LIST<STRING>"}, nil)),
					{
						Name:     proto.String("placeholder_patterns"),
						Number:   proto.Int32(3),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".identity.v1.PlaceholderPatternEntry"),
						JsonName: proto.String("placeholderPatterns"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>>",
							IcebergType: "LIST<STRUCT<pattern_id:STRING,pattern_kind:STRING,match_expression:STRING,is_regex:BOOLEAN,is_active:BOOLEAN>>",
						}, nil),
					},
					stage1aScalarField("publication_generation", 4, descriptorpb.FieldDescriptorProto_TYPE_INT64, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "BIGINT", IcebergType: "LONG", IsSequenceCol: true, DefaultValue: proto.String("0")}, nil)),
				},
			},
			{
				Name: proto.String("ApidSourceRecord"),
				Options: stage1aMsgOpts(&proto2typepb.TableOptions{
					TableName:           "apid_source_records",
					DatabaseScope:       "TENANT",
					SyncTier:            "WHOLE_TABLE",
					UniqueKeyColumns:    []string{"source_record_id"},
					DistributedByColumn: "source_record_id",
					SequenceCol:         "publication_generation",
				}),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("source_record_id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IcebergType: "STRING", IsUniqueKey: true}, nil)),
					{
						Name:     proto.String("identifiers"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".identity.v1.SourceIdentifierEntry"),
						JsonName: proto.String("identifiers"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<identifier_kind:VARCHAR(16),mrn_domain_id:VARCHAR(64),assigning_authority:VARCHAR(256),raw_value:VARCHAR(128),norm_value:VARCHAR(128),type_code:VARCHAR(16),match_eligible:BOOLEAN,is_trusted_empi:BOOLEAN,is_primary:BOOLEAN>>",
							IcebergType: "LIST<STRUCT<identifier_kind:STRING,mrn_domain_id:STRING,assigning_authority:STRING,raw_value:STRING,norm_value:STRING,type_code:STRING,match_eligible:BOOLEAN,is_trusted_empi:BOOLEAN,is_primary:BOOLEAN>>",
						}, nil),
					},
					{
						Name:     proto.String("names"),
						Number:   proto.Int32(3),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".identity.v1.SourceNameEntry"),
						JsonName: proto.String("names"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<name_id:VARCHAR(64),first_raw:VARCHAR(128),first_nickname_keys:ARRAY<VARCHAR(64)>,is_prior:BOOLEAN,effective_at:DATETIMEV2(6)>>",
							IcebergType: "LIST<STRUCT<name_id:STRING,first_raw:STRING,first_nickname_keys:LIST<STRING>,is_prior:BOOLEAN,effective_at:TIMESTAMPTZ>>",
						}, nil),
					},
					{
						Name:     proto.String("evidence_items"),
						Number:   proto.Int32(4),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".identity.v1.CandidateEvidenceItem"),
						JsonName: proto.String("evidenceItems"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<element_name:VARCHAR(32),match_result:VARCHAR(16),points_awarded:INT,matched_via_previous_a:BOOLEAN>>",
							IcebergType: "LIST<STRUCT<element_name:STRING,match_result:STRING,points_awarded:INT,matched_via_previous_a:BOOLEAN>>",
						}, nil),
					},
					stage1aScalarField("publication_generation", 5, descriptorpb.FieldDescriptorProto_TYPE_INT64, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "BIGINT", IcebergType: "LONG", IsSequenceCol: true, DefaultValue: proto.String("0")}, nil)),
				},
			},
			{
				Name: proto.String("PatientProfileRecord"),
				Options: stage1aMsgOpts(&proto2typepb.TableOptions{
					TableName:        "patients",
					DatabaseScope:    "TENANT",
					SyncTier:         "WHOLE_TABLE",
					UniqueKeyColumns: []string{"patient_id"},
				}),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("patient_id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IcebergType: "STRING", IsUniqueKey: true}, nil)),
					{
						Name:     proto.String("golden_overrides"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".identity.v1.GoldenOverrideEntry"),
						JsonName: proto.String("goldenOverrides"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<field_name:VARCHAR(64),field_value:VARCHAR(512),previous_value:VARCHAR(512),origin_kind:VARCHAR(32),actor_id:VARCHAR(128),effective_at:DATETIMEV2(6)>>",
							IcebergType: "LIST<STRUCT<field_name:STRING,field_value:STRING,previous_value:STRING,origin_kind:STRING,actor_id:STRING,effective_at:TIMESTAMPTZ>>",
						}, nil),
					},
				},
			},
		},
	}

	return &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{tsFDP, identFDP},
	}
}

func TestDorisArrayStruct_DDLAndHCLGeneration(t *testing.T) {
	fds := buildDorisArrayStructTestFDS()
	gen := newPlugin(t, fds, []string{"identity_struct_tables.proto"})
	runner := NewRunner()
	if err := runner.Generate(gen, &Options{
		Lang:              "go",
		Backend:           "doris",
		DorisMode:         "all",
		DorisStorageVault: "azra_lakehouse_vault",
		IcebergCatalog:    "azra_lake",
	}); err != nil {
		t.Fatalf("Generate(doris_mode=all) failed: %v", err)
	}

	files := stage1aGeneratedFiles(t, gen)
	dorisSQL := stage1aFindBySuffix(t, files, "_doris.sql")
	icebergSQL := stage1aFindBySuffix(t, files, "_iceberg.sql")
	dorisHCL := stage1aFindBySuffix(t, files, "_doris.hcl")
	icebergHCL := stage1aFindBySuffix(t, files, "_iceberg.hcl")
	goCode := stage1aFindBySuffix(t, files, "_doris.type.go")

	// 1. Doris DDL: ARRAY<STRUCT<...>> NOT NULL must NOT emit DEFAULT "[]", while ARRAY<VARCHAR(32)> still emits DEFAULT "[]".
	wantDorisSnippets := []string{
		"active_creating_feeds ARRAY<VARCHAR(32)> NOT NULL DEFAULT \"[]\"",
		"placeholder_patterns ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>> NOT NULL,",
		"identifiers ARRAY<STRUCT<identifier_kind:VARCHAR(16),mrn_domain_id:VARCHAR(64),assigning_authority:VARCHAR(256),raw_value:VARCHAR(128),norm_value:VARCHAR(128),type_code:VARCHAR(16),match_eligible:BOOLEAN,is_trusted_empi:BOOLEAN,is_primary:BOOLEAN>> NOT NULL,",
		"names ARRAY<STRUCT<name_id:VARCHAR(64),first_raw:VARCHAR(128),first_nickname_keys:ARRAY<VARCHAR(64)>,is_prior:BOOLEAN,effective_at:DATETIMEV2(6)>> NOT NULL,",
		"golden_overrides ARRAY<STRUCT<field_name:VARCHAR(64),field_value:VARCHAR(512),previous_value:VARCHAR(512),origin_kind:VARCHAR(32),actor_id:VARCHAR(128),effective_at:DATETIMEV2(6)>> NOT NULL",
	}
	for _, s := range wantDorisSnippets {
		if !strings.Contains(dorisSQL, s) {
			t.Errorf("_doris.sql missing %q:\n%s", s, dorisSQL)
		}
	}
	for _, line := range strings.Split(dorisSQL, "\n") {
		if strings.Contains(line, "ARRAY<STRUCT<") && strings.Contains(line, "DEFAULT") {
			t.Errorf("ARRAY<STRUCT<...>> line must not contain DEFAULT clause: %s", line)
		}
	}

	// 2. Iceberg DDL: DATETIMEV2(6) -> DATETIME inside STRUCT<...>, preserving field names and nested ARRAY<VARCHAR(64)>.
	wantIcebergSnippets := []string{
		"placeholder_patterns ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>> NOT NULL,",
		"names ARRAY<STRUCT<name_id:VARCHAR(64),first_raw:VARCHAR(128),first_nickname_keys:ARRAY<VARCHAR(64)>,is_prior:BOOLEAN,effective_at:DATETIME>> NOT NULL,",
		"golden_overrides ARRAY<STRUCT<field_name:VARCHAR(64),field_value:VARCHAR(512),previous_value:VARCHAR(512),origin_kind:VARCHAR(32),actor_id:VARCHAR(128),effective_at:DATETIME>> NOT NULL",
	}
	for _, s := range wantIcebergSnippets {
		if !strings.Contains(icebergSQL, s) {
			t.Errorf("_iceberg.sql missing %q:\n%s", s, icebergSQL)
		}
	}

	// 3. HCL: no default = "[]" on ARRAY<STRUCT<...>>, and ParseDorisAtlasHCL parses cleanly.
	parsedHCL, err := ParseDorisAtlasHCL(dorisHCL)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL failed: %v\nHCL:\n%s", err, dorisHCL)
	}
	if len(parsedHCL) != 3 {
		t.Fatalf("ParseDorisAtlasHCL returned %d tables, want 3", len(parsedHCL))
	}
	var foundPlaceholderPatterns, foundActiveFeeds *DorisColumnDescriptor
	for i := range parsedHCL {
		if parsedHCL[i].TableName != "apid_tenant_identity_config" {
			continue
		}
		for j := range parsedHCL[i].Columns {
			col := &parsedHCL[i].Columns[j]
			switch col.ColumnName {
			case "placeholder_patterns":
				foundPlaceholderPatterns = col
			case "active_creating_feeds":
				foundActiveFeeds = col
			}
		}
	}
	if foundPlaceholderPatterns == nil {
		t.Fatalf("placeholder_patterns column missing from parsed Doris HCL:\n%s", dorisHCL)
	}
	wantPlaceholderType := "ARRAY<STRUCT<pattern_id:VARCHAR(64),pattern_kind:VARCHAR(32),match_expression:VARCHAR(256),is_regex:BOOLEAN,is_active:BOOLEAN>>"
	if foundPlaceholderPatterns.DorisType != wantPlaceholderType {
		t.Errorf("placeholder_patterns parsed DorisType = %q, want %q", foundPlaceholderPatterns.DorisType, wantPlaceholderType)
	}
	if foundPlaceholderPatterns.DefaultValue != "" {
		t.Errorf("placeholder_patterns DefaultValue = %q, want empty", foundPlaceholderPatterns.DefaultValue)
	}
	if foundActiveFeeds == nil {
		t.Fatalf("active_creating_feeds column missing from parsed Doris HCL:\n%s", dorisHCL)
	}
	if foundActiveFeeds.DefaultValue != "[]" {
		t.Errorf("active_creating_feeds DefaultValue = %q, want \"[]\"", foundActiveFeeds.DefaultValue)
	}
	if !strings.Contains(icebergHCL, "array<struct<name_id:varchar(64), first_raw:varchar(128), first_nickname_keys:array<varchar(64)>, is_prior:boolean, effective_at:datetime>>") {
		t.Errorf("_iceberg.hcl missing expected names column type:\n%s", icebergHCL)
	}

	// Unchanged ARRAY<STRUCT<...>> column parsed back from Doris or StarRocks HCL must emit 0 ALTER statements.
	afterCfg := DorisTableDescriptor{
		TableName:           "apid_tenant_identity_config",
		DatabaseScope:       "TENANT",
		SyncTier:            "WHOLE_TABLE",
		UniqueKeyColumns:    []string{"rule_version"},
		DistributedByColumn: "rule_version",
		Columns:             parsedHCL[0].Columns,
	}
	if parsedHCL[0].TableName != "apid_tenant_identity_config" {
		for _, pt := range parsedHCL {
			if pt.TableName == "apid_tenant_identity_config" {
				afterCfg.Columns = pt.Columns
				break
			}
		}
	}
	_ = afterCfg
	for _, beforeTbl := range parsedHCL {
		if beforeTbl.TableName != "apid_tenant_identity_config" {
			continue
		}
		if alts, err := BuildDorisAlterTableSQL(beforeTbl, beforeTbl, "acme"); err != nil || len(alts) != 0 {
			t.Errorf("BuildDorisAlterTableSQL on parsed Doris HCL emitted unexpected statements: alts=%v err=%v", alts, err)
		}
		if srAlts, err := BuildStarRocksAlterTableSQL(beforeTbl, beforeTbl, "acme"); err != nil || len(srAlts) != 0 {
			t.Errorf("BuildStarRocksAlterTableSQL on parsed Doris HCL emitted unexpected statements: alts=%v err=%v", srAlts, err)
		}
	}

	// Non-nullable record_status ARRAY<STRUCT<...>> column must not inherit DEFAULT "ACTIVE".
	rsDesc := DorisTableDescriptor{
		TableName:        "t_rs_struct",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"id"},
		Columns: []DorisColumnDescriptor{
			{ColumnName: "id", DorisType: "VARCHAR(64)", IsUniqueKey: true},
			{ColumnName: "record_status", DorisType: "ARRAY<STRUCT<code:VARCHAR(16)>>"},
		},
	}
	if rsDDL := rsDesc.BuildDorisCreateTableSQL("acme", 4); strings.Contains(rsDDL, `DEFAULT "ACTIVE"`) {
		t.Errorf("record_status ARRAY<STRUCT<...>> must not emit DEFAULT \"ACTIVE\":\n%s", rsDDL)
	}
	if rsSR := rsDesc.BuildStarRocksCreateTableSQL("acme", 4); strings.Contains(rsSR, `DEFAULT "ACTIVE"`) {
		t.Errorf("record_status StarRocks ARRAY<STRUCT<...>> must not emit DEFAULT \"ACTIVE\":\n%s", rsSR)
	}
	if rsHCL := rsDesc.BuildDorisAtlasHCL("acme", 4); strings.Contains(rsHCL, `ACTIVE`) {
		t.Errorf("record_status HCL ARRAY<STRUCT<...>> must not emit default ACTIVE:\n%s", rsHCL)
	}
	if def, ok := resolveDorisColumnDefaultValue(rsDesc.Columns[1]); ok {
		t.Errorf("resolveDorisColumnDefaultValue(record_status ARRAY<STRUCT<...>>) = (%q, true), want false", def)
	}

	// 4. Go struct codegen check
	normGo := strings.Join(strings.Fields(goCode), " ")
	if !strings.Contains(normGo, "GoldenOverrides []*GoldenOverrideEntry") {
		t.Errorf("_doris.type.go missing GoldenOverrides []*GoldenOverrideEntry")
	}
	if !strings.Contains(normGo, "Names []*SourceNameEntry") {
		t.Errorf("_doris.type.go missing Names []*SourceNameEntry")
	}
}

func TestDorisArrayStruct_Rejections(t *testing.T) {
	runner := NewRunner()
	opts := &Options{Lang: "go", Backend: "doris", DorisMode: "all"}

	elemMsg := &descriptorpb.DescriptorProto{
		Name: proto.String("NestedEntry"),
		Field: []*descriptorpb.FieldDescriptorProto{
			stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
		},
	}

	makeFDP := func(tableOpts *proto2typepb.TableOptions, fields []*descriptorpb.FieldDescriptorProto, nestedMsgs ...*descriptorpb.DescriptorProto) *descriptorpb.FileDescriptorProto {
		tblMsg := &descriptorpb.DescriptorProto{
			Name:       proto.String("TestRec"),
			Options:    stage1aMsgOpts(tableOpts),
			Field:      fields,
			NestedType: nestedMsgs,
		}
		return &descriptorpb.FileDescriptorProto{
			Syntax:  proto.String("proto3"),
			Name:    proto.String("reject.proto"),
			Package: proto.String("reject.v1"),
			Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.com/reject/v1;rejectv1")},
			MessageType: []*descriptorpb.DescriptorProto{
				elemMsg,
				tblMsg,
			},
		}
	}

	mapEntry := &descriptorpb.DescriptorProto{
		Name:    proto.String("AttrsEntry"),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			stage1aScalarField("key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
			stage1aScalarField("value", 2, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
		},
	}

	arrStructColOpts := stage1aColOpts(&proto2typepb.ColumnOptions{
		DorisType:   "ARRAY<STRUCT<id:VARCHAR(64)>>",
		IcebergType: "LIST<STRUCT<id:STRING>>",
	}, nil)

	cases := []struct {
		name    string
		fdp     *descriptorpb.FileDescriptorProto
		wantErr string
	}{
		{
			name:    "singular message field with ARRAY<STRUCT<...>> without inline_nested",
			wantErr: "without inline_nested",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_singular"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entry"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entry"),
					Options:  arrStructColOpts,
				},
			}),
		},
		{
			name:    "map field with ARRAY<STRUCT<...>>",
			wantErr: "without inline_nested",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_map"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("attrs"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.TestRec.AttrsEntry"),
					JsonName: proto.String("attrs"),
					Options:  arrStructColOpts,
				},
			}, mapEntry),
		},
		{
			name:    "repeated message field with non-ARRAY<STRUCT<...>> doris_type",
			wantErr: "without inline_nested",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_non_struct"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options:  stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(256)"}, nil),
				},
			}),
		},
		{
			name:    "repeated message field with only iceberg_type (missing ARRAY<STRUCT<...>> doris_type)",
			wantErr: "without inline_nested",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_ice_only_type"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options:  stage1aColOpts(&proto2typepb.ColumnOptions{IcebergType: "LIST<STRUCT<id:STRING>>"}, nil),
				},
			}),
		},
		{
			name:    "ARRAY<STRUCT<...>> as UNIQUE KEY",
			wantErr: "disallowed Doris key type",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_uk", UniqueKeyColumns: []string{"entries"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)"}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options:  arrStructColOpts,
				},
			}),
		},
		{
			name:    "ARRAY<STRUCT<...>> as field-level is_unique_key",
			wantErr: "disallowed Doris key type",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_field_uk"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)"}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options: stage1aColOpts(&proto2typepb.ColumnOptions{
						DorisType:   "ARRAY<STRUCT<id:VARCHAR(64)>>",
						IsUniqueKey: true,
					}, nil),
				},
			}),
		},
		{
			name:    "ARRAY<STRUCT<...>> as DUPLICATE KEY",
			wantErr: "disallowed Doris key type",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_dk", DuplicateKeyColumns: []string{"entries"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)"}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options:  arrStructColOpts,
				},
			}),
		},
		{
			name:    "ARRAY<STRUCT<...>> as DISTRIBUTED BY HASH",
			wantErr: "disallowed Doris hash distribution type",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_dist", UniqueKeyColumns: []string{"id"}, DistributedByColumn: "entries"}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options:  arrStructColOpts,
				},
			}),
		},
		{
			name:    "ARRAY<STRUCT<...>> with default_value rejected",
			wantErr: "default_value is forbidden",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_default", UniqueKeyColumns: []string{"id"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options: stage1aColOpts(&proto2typepb.ColumnOptions{
						DorisType:    "ARRAY<STRUCT<id:VARCHAR(64)>>",
						DefaultValue: proto.String("[]"),
					}, nil),
				},
			}),
		},
		{
			name:    "SQL STRUCT field name not present in proto rejected",
			wantErr: "does not match any protobuf field",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_mismatch", UniqueKeyColumns: []string{"id"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.NestedEntry"),
					JsonName: proto.String("entries"),
					Options: stage1aColOpts(&proto2typepb.ColumnOptions{
						DorisType: "ARRAY<STRUCT<wrong_name:VARCHAR(64)>>",
					}, nil),
				},
			}),
		},
		{
			name:    "map<string, Message> inside STRUCT rejected",
			wantErr: "unsupported map value kind",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_map_msg", UniqueKeyColumns: []string{"id"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.TestRec.MapMsgEntry"),
					JsonName: proto.String("entries"),
					Options:  arrStructColOpts,
				},
			}, &descriptorpb.DescriptorProto{
				Name: proto.String("MapMsgEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					{
						Name:     proto.String("attrs"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".reject.v1.TestRec.MapMsgEntry.AttrsEntry"),
						JsonName: proto.String("attrs"),
					},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name:    proto.String("AttrsEntry"),
						Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
						Field: []*descriptorpb.FieldDescriptorProto{
							stage1aScalarField("key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
							{
								Name:     proto.String("value"),
								Number:   proto.Int32(2),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
								TypeName: proto.String(".reject.v1.NestedEntry"),
							},
						},
					},
				},
			}),
		},
		{
			name:    "recursive message inside STRUCT rejected",
			wantErr: "recursive message reference",
			fdp: makeFDP(&proto2typepb.TableOptions{TableName: "t_rec", UniqueKeyColumns: []string{"id"}}, []*descriptorpb.FieldDescriptorProto{
				stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
				{
					Name:     proto.String("entries"),
					Number:   proto.Int32(2),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".reject.v1.TestRec.RecEntry"),
					JsonName: proto.String("entries"),
					Options:  arrStructColOpts,
				},
			}, &descriptorpb.DescriptorProto{
				Name: proto.String("RecEntry"),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, nil),
					{
						Name:     proto.String("children"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".reject.v1.TestRec.RecEntry"),
						JsonName: proto.String("children"),
					},
				},
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{tc.fdp}}, []string{"reject.proto"})
			err := runner.Generate(gen, opts)
			if err == nil {
				t.Fatalf("expected Generate to fail for %s, but it succeeded", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain expected %q", err.Error(), tc.wantErr)
			}
		})
	}

	// Descriptor-level rejection for DefaultValue on ARRAY<STRUCT<...>>
	badDefDesc := DorisTableDescriptor{
		TableName:        "t_bad_def",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"id"},
		Columns: []DorisColumnDescriptor{
			{ColumnName: "id", DorisType: "VARCHAR(64)", IsUniqueKey: true},
			{ColumnName: "entries", DorisType: "ARRAY<STRUCT<id:VARCHAR(64)>>", DefaultValue: "[]"},
		},
	}
	if got := badDefDesc.BuildDorisCreateTableSQL("acme", 4); got != "" {
		t.Errorf("expected BuildDorisCreateTableSQL to reject DefaultValue on ARRAY<STRUCT<...>>, got:\n%s", got)
	}
}

func TestDorisArrayStruct_CompileAndRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("protoc"); err != nil {
		t.Skip("protoc not installed in PATH")
	}
	if _, err := exec.LookPath("protoc-gen-go"); err != nil {
		t.Skip("protoc-gen-go not installed in PATH")
	}

	fds := buildDorisArrayStructTestFDS()
	gen := newPlugin(t, fds, []string{"identity_struct_tables.proto"})
	runner := NewRunner()
	if err := runner.Generate(gen, &Options{Lang: "go", Backend: "doris", DorisMode: "all"}); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	files := stage1aGeneratedFiles(t, gen)
	dorisGoCode := stage1aFindBySuffix(t, files, "_doris.type.go")

	tmpPkgDir, err := os.MkdirTemp(".", "doris_array_struct_rt_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpPkgDir)
	}()

	protoSrc := `syntax = "proto3";
package identity.v1;
option go_package = "example.com/identity/v1;identityv1";
import "google/protobuf/timestamp.proto";

enum EvidenceMatchResult {
  EVIDENCE_MATCH_RESULT_UNSPECIFIED = 0;
  EVIDENCE_MATCH_RESULT_AGREE = 1;
  EVIDENCE_MATCH_RESULT_CONFLICT = 2;
}

message PlaceholderPatternEntry {
  string pattern_id = 1;
  string pattern_kind = 2;
  string match_expression = 3;
  bool is_regex = 4;
  bool is_active = 5;
}

message SourceIdentifierEntry {
  string identifier_kind = 1;
  optional string mrn_domain_id = 2;
  string assigning_authority = 3;
  string raw_value = 4;
  string norm_value = 5;
  string type_code = 6;
  bool match_eligible = 7;
  bool is_trusted_empi = 8;
  bool is_primary = 9;
}

message SourceNameEntry {
  string name_id = 1;
  string first_raw = 2;
  repeated string first_nickname_keys = 3;
  bool is_prior = 4;
  google.protobuf.Timestamp effective_at = 5;
}

message CandidateEvidenceItem {
  string element_name = 1;
  EvidenceMatchResult match_result = 2;
  int32 points_awarded = 3;
  bool matched_via_previous_a = 4;
}

message GoldenOverrideEntry {
  string field_name = 1;
  string field_value = 2;
  optional string previous_value = 3;
  string origin_kind = 4;
  string actor_id = 5;
  google.protobuf.Timestamp effective_at = 6;
}

message ApidTenantIdentityConfigRecord {
  int32 rule_version = 1;
  repeated string active_creating_feeds = 2;
  repeated PlaceholderPatternEntry placeholder_patterns = 3;
  int64 publication_generation = 4;
}

message ApidSourceRecord {
  string source_record_id = 1;
  repeated SourceIdentifierEntry identifiers = 2;
  repeated SourceNameEntry names = 3;
  repeated CandidateEvidenceItem evidence_items = 4;
  int64 publication_generation = 5;
}

message PatientProfileRecord {
  string patient_id = 1;
  repeated GoldenOverrideEntry golden_overrides = 2;
}
`
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "identity_struct_tables.proto"), []byte(protoSrc), 0o644); err != nil {
		t.Fatalf("write proto: %v", err)
	}

	cmd := exec.Command("protoc",
		"-I", tmpPkgDir,
		"--go_out="+tmpPkgDir,
		"--go_opt=paths=source_relative",
		"identity_struct_tables.proto",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("protoc failed: %v\n%s", err, out)
	}

	if err := os.WriteFile(filepath.Join(tmpPkgDir, "identity_struct_tables_doris.type.go"), []byte(dorisGoCode), 0o644); err != nil {
		t.Fatalf("write _doris.type.go: %v", err)
	}

	testSrc := `package identityv1

import (
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func resolveValuerString(t *testing.T, v any) string {
	t.Helper()
	if s, ok := v.(string); ok {
		return s
	}
	val, ok := v.(driver.Valuer)
	if !ok {
		t.Fatalf("expected string or driver.Valuer, got %T", v)
	}
	dv, err := val.Value()
	if err != nil {
		t.Fatalf("driver.Valuer.Value() failed: %v", err)
	}
	s, ok := dv.(string)
	if !ok {
		t.Fatalf("expected string from driver.Valuer, got %T", dv)
	}
	return s
}

func TestArrayStructRuntimeAndRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 4, 5, 30, 15, 123456000, time.UTC)
	domainID := "dom-1"
	emptyPrev := ""

	cfg := &ApidTenantIdentityConfigRecord{
		RuleVersion:         1,
		ActiveCreatingFeeds: []string{"HL7_ORU", "MANUAL_ENTRY"},
		PlaceholderPatterns: []*PlaceholderPatternEntry{
			{PatternId: "p1", PatternKind: "PLACEHOLDER_NAME", MatchExpression: "UNKNOWN", IsRegex: false, IsActive: true},
		},
		PublicationGeneration: 7,
	}
	cfgVals := ApidTenantIdentityConfigRecordProtoValues(cfg)
	gotCfg, err := ScanApidTenantIdentityConfigRecordProto(NewDorisValueScanner(cfgVals))
	if err != nil {
		t.Fatalf("ScanApidTenantIdentityConfigRecordProto failed: %v", err)
	}
	if !proto.Equal(cfg, gotCfg) {
		t.Fatalf("cfg round-trip mismatch:\norig: %+v\ngot:  %+v", cfg, gotCfg)
	}

	srcRec := &ApidSourceRecord{
		SourceRecordId: "src-1",
		Identifiers: []*SourceIdentifierEntry{
			{IdentifierKind: "MRN", MrnDomainId: &domainID, AssigningAuthority: "HOSP", RawValue: "123", NormValue: "123", TypeCode: "MR", MatchEligible: true, IsPrimary: true},
			{IdentifierKind: "EMPI", MrnDomainId: nil, AssigningAuthority: "SYS", RawValue: "999", NormValue: "999", TypeCode: "PI", MatchEligible: false, IsTrustedEmpi: true},
		},
		Names: []*SourceNameEntry{
			{NameId: "n1", FirstRaw: "Robert", FirstNicknameKeys: []string{"bob", "rob"}, IsPrior: false, EffectiveAt: timestamppb.New(ts)},
			{NameId: "n2", FirstRaw: "Robbie", FirstNicknameKeys: nil, IsPrior: true},
		},
		EvidenceItems: []*CandidateEvidenceItem{
			{ElementName: "DOB", MatchResult: EvidenceMatchResult_EVIDENCE_MATCH_RESULT_AGREE, PointsAwarded: 20, MatchedViaPreviousA: true},
		},
		PublicationGeneration: 42,
	}
	srcVals := ApidSourceRecordProtoValues(srcRec)
	// Verify JSON wire format contains stripped enum and Doris datetime string, not protojson numeric enum or seconds struct.
	namesJSON := resolveValuerString(t, srcVals[2])
	if !strings.Contains(namesJSON, "2026-12-04 05:30:15.123456") {
		t.Fatalf("expected formatted timestamp in names JSON, got: %s", namesJSON)
	}
	evJSON := resolveValuerString(t, srcVals[3])
	if !strings.Contains(evJSON, "\"AGREE\"") {
		t.Fatalf("expected stripped enum \"AGREE\" in evidence JSON, got: %s", evJSON)
	}

	gotSrc, err := ScanApidSourceRecordProto(NewDorisValueScanner(srcVals))
	if err != nil {
		t.Fatalf("ScanApidSourceRecordProto failed: %v", err)
	}
	if !proto.Equal(srcRec, gotSrc) {
		t.Fatalf("ApidSourceRecord round-trip mismatch:\norig: %+v\ngot:  %+v", srcRec, gotSrc)
	}

	pat := &PatientProfileRecord{
		PatientId: "pat-1",
		GoldenOverrides: []*GoldenOverrideEntry{
			{FieldName: "first_name", FieldValue: "Alice", PreviousValue: nil, OriginKind: "MANUAL_OVERRIDE", ActorId: "u1", EffectiveAt: timestamppb.New(ts)},
			{FieldName: "last_name", FieldValue: "Smith", PreviousValue: &emptyPrev, OriginKind: "SOR_EMR", ActorId: "u2"},
		},
	}
	patVals := PatientProfileRecordProtoValues(pat)
	gotPat, err := ScanPatientProfileRecordProto(NewDorisValueScanner(patVals))
	if err != nil {
		t.Fatalf("ScanPatientProfileRecordProto failed: %v", err)
	}
	if !proto.Equal(pat, gotPat) {
		t.Fatalf("PatientProfileRecord round-trip mismatch:\norig: %+v\ngot:  %+v", pat, gotPat)
	}

	// Empty ARRAY<STRUCT<...>> round-trip
	emptyPat := &PatientProfileRecord{PatientId: "pat-empty"}
	emptyVals := PatientProfileRecordProtoValues(emptyPat)
	if emptyVals[1] != "[]" {
		t.Fatalf("expected empty ARRAY<STRUCT<...>> to serialize as \"[]\", got %#v", emptyVals[1])
	}
	gotEmptyPat, err := ScanPatientProfileRecordProto(NewDorisValueScanner(emptyVals))
	if err != nil {
		t.Fatalf("Scan empty PatientProfileRecord failed: %v", err)
	}
	if !proto.Equal(emptyPat, gotEmptyPat) {
		t.Fatalf("empty PatientProfileRecord mismatch:\norig: %+v\ngot:  %+v", emptyPat, gotEmptyPat)
	}

	// Runtime validator & Iceberg/DDL parity checks
	if !isValidDorisSQLTypeSyntax("ARRAY<STRUCT<name_id:VARCHAR(64),first_nickname_keys:ARRAY<VARCHAR(64)>,effective_at:DATETIMEV2(6)>>") {
		t.Fatal("runtime isValidDorisSQLTypeSyntax rejected valid ARRAY<STRUCT<...>>")
	}
	if isValidDorisSQLTypeSyntax("ARRAY<STRUCT<a:INT NOT NULL>>") {
		t.Fatal("runtime isValidDorisSQLTypeSyntax accepted injected NOT NULL")
	}
	gotIce := dorisColumnIcebergDDLType("", "LIST<STRUCT<name_id:STRING,count:LONG,keys:LIST<STRING>,ts:TIMESTAMPTZ>>")
	wantIce := "ARRAY<STRUCT<name_id:STRING,count:BIGINT,keys:ARRAY<STRING>,ts:DATETIME>>"
	if gotIce != wantIce {
		t.Fatalf("runtime dorisColumnIcebergDDLType = %q, want %q", gotIce, wantIce)
	}
	ddl := ApidSourceRecordDorisTable().BuildDorisCreateTableSQL("acme", 4)
	if ddl == "" || strings.Contains(ddl, "DEFAULT \"[]\"") {
		t.Fatalf("unexpected runtime BuildDorisCreateTableSQL:\n%s", ddl)
	}
	if isValidDorisSQLTypeSyntax("ARRAY<STRUCT<id:INT>,INT>") {
		t.Fatal("runtime isValidDorisSQLTypeSyntax accepted multi-arg ARRAY")
	}
	if gotSR := dorisColumnStarRocksDDLType("ARRAY<STRUCT<dates:MAP<INT,DATEV2>>>", ""); gotSR != "ARRAY<STRUCT<dates MAP<INT, DATE>>>" {
		t.Fatalf("runtime dorisColumnStarRocksDDLType(MAP inside STRUCT) = %q", gotSR)
	}
	if !IsSafeDorisTypeEvolution("ARRAY<STRUCT<a:VARCHAR(64),b:INT>>", "ARRAY<STRUCT<a:VARCHAR(128),b:INT>>") {
		t.Fatal("runtime IsSafeDorisTypeEvolution rejected VARCHAR widening")
	}
	if IsSafeDorisTypeEvolution("ARRAY<STRUCT<a:VARCHAR(64),b:INT>>", "ARRAY<STRUCT<a:VARCHAR(128),b:BIGINT>>") {
		t.Fatal("runtime IsSafeDorisTypeEvolution accepted INT->BIGINT inside STRUCT")
	}
	if !IsSafeIcebergTypeEvolution("LIST<STRUCT<a:VARCHAR(64),b:INT>>", "LIST<STRUCT<a:VARCHAR(128),b:BIGINT>>") {
		t.Fatal("runtime IsSafeIcebergTypeEvolution rejected widened LIST<STRUCT<...>>")
	}

	origCfgTbl := ApidTenantIdentityConfigRecordDorisTable()
	for _, hclSrc := range []string{
		origCfgTbl.BuildDorisAtlasHCL("acme", 4),
		origCfgTbl.BuildStarRocksAtlasHCL("acme", 4),
	} {
		parsedTbls, err := ParseDorisAtlasHCL(hclSrc)
		if err != nil || len(parsedTbls) != 1 {
			t.Fatalf("ParseDorisAtlasHCL failed: err=%v len=%d", err, len(parsedTbls))
		}
		if alts, err := BuildDorisAlterTableSQL(parsedTbls[0], origCfgTbl, "acme"); err != nil || len(alts) != 0 {
			t.Fatalf("BuildDorisAlterTableSQL on parsed HCL vs orig emitted: alts=%v err=%v", alts, err)
		}
		if srAlts, err := BuildStarRocksAlterTableSQL(parsedTbls[0], origCfgTbl, "acme"); err != nil || len(srAlts) != 0 {
			t.Fatalf("BuildStarRocksAlterTableSQL on parsed HCL vs orig emitted: alts=%v err=%v", srAlts, err)
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "array_struct_rt_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write test: %v", err)
	}

	testCmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpPkgDir))
	testCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("compiled ARRAY<STRUCT<...>> round-trip test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

func TestDorisArrayStruct_EdgeCaseCodecRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("protoc"); err != nil {
		t.Skip("protoc not installed in PATH")
	}
	if _, err := exec.LookPath("protoc-gen-go"); err != nil {
		t.Skip("protoc-gen-go not installed in PATH")
	}

	fdp := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("edge_struct_cases.proto"),
		Package: proto.String("edge.v1"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/edge/v1;edgev1"),
		},
		EnumType: []*descriptorpb.EnumDescriptorProto{
			{
				Name: proto.String("ItemStatus"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("ITEM_STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("ITEM_STATUS_ACTIVE"), Number: proto.Int32(1)},
				},
			},
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("EdgeItem"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:           proto.String("status"),
						Number:         proto.Int32(1),
						Label:          descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:           descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
						TypeName:       proto.String(".edge.v1.ItemStatus"),
						JsonName:       proto.String("status"),
						Proto3Optional: proto.Bool(true),
						OneofIndex:     proto.Int32(0),
					},
					{
						Name:           proto.String("payload"),
						Number:         proto.Int32(2),
						Label:          descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:           descriptorpb.FieldDescriptorProto_TYPE_BYTES.Enum(),
						JsonName:       proto.String("payload"),
						Proto3Optional: proto.Bool(true),
						OneofIndex:     proto.Int32(1),
					},
					stage1aScalarField("score", 3, descriptorpb.FieldDescriptorProto_TYPE_DOUBLE, false, nil),
				},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: proto.String("_status")},
					{Name: proto.String("_payload")},
				},
			},
			{
				Name: proto.String("EdgeTable"),
				Options: stage1aMsgOpts(&proto2typepb.TableOptions{
					TableName:        "edge_items_tbl",
					DatabaseScope:    "TENANT",
					SyncTier:         "WHOLE_TABLE",
					UniqueKeyColumns: []string{"id"},
				}),
				Field: []*descriptorpb.FieldDescriptorProto{
					stage1aScalarField("id", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, false, stage1aColOpts(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}, nil)),
					{
						Name:     proto.String("items"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".edge.v1.EdgeItem"),
						JsonName: proto.String("items"),
						Options: stage1aColOpts(&proto2typepb.ColumnOptions{
							DorisType:   "ARRAY<STRUCT<status:VARCHAR(32),payload:VARCHAR(256),score:DOUBLE>>",
							IcebergType: "LIST<STRUCT<status:STRING,payload:STRING,score:DOUBLE>>",
						}, nil),
					},
				},
			},
		},
	}

	gen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}, []string{"edge_struct_cases.proto"})
	if err := NewRunner().Generate(gen, &Options{Lang: "go", Backend: "doris", DorisMode: "all"}); err != nil {
		t.Fatalf("Generate(edge_struct_cases) failed: %v", err)
	}
	files := stage1aGeneratedFiles(t, gen)
	dorisGoCode := stage1aFindBySuffix(t, files, "_doris.type.go")

	tmpPkgDir, err := os.MkdirTemp(".", "doris_edge_struct_rt_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpPkgDir)
	}()

	protoSrc := `syntax = "proto3";
package edge.v1;
option go_package = "example.com/edge/v1;edgev1";

enum ItemStatus {
  ITEM_STATUS_UNSPECIFIED = 0;
  ITEM_STATUS_ACTIVE = 1;
}

message EdgeItem {
  optional ItemStatus status = 1;
  optional bytes payload = 2;
  double score = 3;
}

message EdgeTable {
  string id = 1;
  repeated EdgeItem items = 2;
}
`
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "edge_struct_cases.proto"), []byte(protoSrc), 0o644); err != nil {
		t.Fatalf("write proto: %v", err)
	}
	cmd := exec.Command("protoc",
		"-I", tmpPkgDir,
		"--go_out="+tmpPkgDir,
		"--go_opt=paths=source_relative",
		"edge_struct_cases.proto",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("protoc failed: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "edge_struct_cases_doris.type.go"), []byte(dorisGoCode), 0o644); err != nil {
		t.Fatalf("write _doris.type.go: %v", err)
	}

	testSrc := `package edgev1

import (
	"bytes"
	"database/sql/driver"
	"math"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestEdgeStructCodec(t *testing.T) {
	unspec := ItemStatus_ITEM_STATUS_UNSPECIFIED
	active := ItemStatus_ITEM_STATUS_ACTIVE

	rec := &EdgeTable{
		Id: "edge-1",
		Items: []*EdgeItem{
			{Status: &unspec, Payload: []byte("abc"), Score: 1.5},
			{Status: nil, Payload: []byte{}, Score: 2.5},
			{Status: &active, Payload: nil, Score: 3.5},
		},
	}
	vals := EdgeTableProtoValues(rec)
	got, err := ScanEdgeTableProto(NewDorisValueScanner(vals))
	if err != nil {
		t.Fatalf("ScanEdgeTableProto failed: %v", err)
	}
	if !proto.Equal(rec, got) {
		t.Fatalf("round-trip mismatch:\nwant: %+v\ngot:  %+v", rec, got)
	}
	if got.Items[0].Status == nil || *got.Items[0].Status != unspec {
		t.Fatalf("expected item[0].Status to be present zero enum, got %v", got.Items[0].Status)
	}
	if got.Items[1].Status != nil {
		t.Fatalf("expected item[1].Status to remain nil, got %v", *got.Items[1].Status)
	}
	if !bytes.Equal(got.Items[0].Payload, []byte("abc")) || got.Items[1].Payload == nil || len(got.Items[1].Payload) != 0 || got.Items[2].Payload != nil {
		t.Fatalf("unexpected payload round-trip: %#v / %#v / %#v", got.Items[0].Payload, got.Items[1].Payload, got.Items[2].Payload)
	}

	// NaN marshal failure must propagate through driver.Valuer instead of returning "[]".
	badRec := &EdgeTable{
		Id:    "edge-nan",
		Items: []*EdgeItem{{Score: math.NaN()}},
	}
	badVals := EdgeTableProtoValues(badRec)
	valuer, ok := badVals[1].(driver.Valuer)
	if !ok {
		t.Fatalf("expected driver.Valuer for ARRAY<STRUCT<...>>, got %T", badVals[1])
	}
	if _, err := valuer.Value(); err == nil {
		t.Fatal("expected driver.Valuer.Value() to fail on NaN field")
	}
	if _, err := ScanEdgeTableProto(NewDorisValueScanner(badVals)); err == nil {
		t.Fatal("expected ScanEdgeTableProto to fail on NaN marshal error")
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "edge_struct_rt_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write test: %v", err)
	}
	testCmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpPkgDir))
	testCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("compiled EdgeStructCodec test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}
