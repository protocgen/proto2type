package generator

import (
	"reflect"
	"strings"
	"testing"

	proto2typepb "github.com/protocgen/proto2type/proto/proto2type"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func TestDorisWave2_WireDecoding_Ext1307AndLegacy50201(t *testing.T) {
	// Encode native TableOptions (ext 1307, tags 40-47).
	var b1307 []byte
	b1307 = protowire.AppendTag(b1307, 40, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 1)
	b1307 = protowire.AppendTag(b1307, 41, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "patient_id")
	b1307 = protowire.AppendTag(b1307, 42, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "status")
	b1307 = protowire.AppendTag(b1307, 43, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "TENANT_SMALL_BUCKETS")
	b1307 = protowire.AppendTag(b1307, 44, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 1)
	b1307 = protowire.AppendTag(b1307, 45, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 6)
	b1307 = protowire.AppendTag(b1307, 46, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 1)
	b1307 = protowire.AppendTag(b1307, 47, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "sq8")

	var got1307 DorisTableMetaIR
	parseTableMetaBytesWithVault(b1307, &got1307, true)
	assertWave2Meta(t, "ext1307", &got1307)

	// Encode legacy TableMeta (ext 50201, tags 23-26 & 37-40).
	var b50201 []byte
	b50201 = protowire.AppendTag(b50201, 23, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 1)
	b50201 = protowire.AppendTag(b50201, 24, protowire.BytesType)
	b50201 = protowire.AppendString(b50201, "patient_id")
	b50201 = protowire.AppendTag(b50201, 25, protowire.BytesType)
	b50201 = protowire.AppendString(b50201, "status")
	b50201 = protowire.AppendTag(b50201, 26, protowire.BytesType)
	b50201 = protowire.AppendString(b50201, "TENANT_SMALL_BUCKETS")
	b50201 = protowire.AppendTag(b50201, 37, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 1)
	b50201 = protowire.AppendTag(b50201, 38, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 6)
	b50201 = protowire.AppendTag(b50201, 39, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 1)
	b50201 = protowire.AppendTag(b50201, 40, protowire.BytesType)
	b50201 = protowire.AppendString(b50201, "sq8")

	var got50201 DorisTableMetaIR
	parseTableMetaBytesWithVault(b50201, &got50201, false)
	assertWave2Meta(t, "ext50201", &got50201)
}

func assertWave2Meta(t *testing.T, label string, m *DorisTableMetaIR) {
	t.Helper()
	if !m.StoreRowColumn {
		t.Errorf("%s: expected StoreRowColumn=true", label)
	}
	if len(m.RowStoreColumns) != 1 || m.RowStoreColumns[0] != "patient_id" {
		t.Errorf("%s: RowStoreColumns = %v, want [patient_id]", label, m.RowStoreColumns)
	}
	if len(m.ClusterKey) != 1 || m.ClusterKey[0] != "status" {
		t.Errorf("%s: ClusterKey = %v, want [status]", label, m.ClusterKey)
	}
	if m.BucketTier != "TENANT_SMALL_BUCKETS" {
		t.Errorf("%s: BucketTier = %q, want TENANT_SMALL_BUCKETS", label, m.BucketTier)
	}
	if m.DynamicPartitionCreateHistoryPartition == nil || !*m.DynamicPartitionCreateHistoryPartition {
		t.Errorf("%s: expected DynamicPartitionCreateHistoryPartition=true", label)
	}
	if m.DynamicPartitionHistoryPartitionNum != 6 {
		t.Errorf("%s: DynamicPartitionHistoryPartitionNum = %d, want 6", label, m.DynamicPartitionHistoryPartitionNum)
	}
	if !m.DisableGroupCommit {
		t.Errorf("%s: expected DisableGroupCommit=true", label)
	}
	if m.AnnQuantizer != "sq8" {
		t.Errorf("%s: AnnQuantizer = %q, want sq8", label, m.AnnQuantizer)
	}
}

func TestDorisWave2_DDL_StarRocksGuard_And_HCLRoundTrip(t *testing.T) {
	createHist := true
	uniqueDesc := DorisTableDescriptor{
		TableName:          "nav_items",
		DatabaseScope:      "TENANT",
		SyncTier:           "WHOLE_TABLE",
		UniqueKeyColumns:   []string{"patient_id", "item_id"},
		BucketTier:         "TENANT_SMALL_BUCKETS",
		StoreRowColumn:     true,
		RowStoreColumns:    []string{"patient_id", "status"},
		ClusterKey:         []string{"status"},
		DisableGroupCommit: true,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "patient_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "item_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "status", DorisType: "VARCHAR(32)", Nullable: false},
		},
	}

	dorisSQL := uniqueDesc.BuildDorisCreateTableSQL("", 0)
	for _, want := range []string{
		"CLUSTER BY(status)",
		"BUCKETS ${TENANT_SMALL_BUCKETS}",
		`"store_row_column" = "true"`,
		`"row_store_columns" = "patient_id,status"`,
	} {
		if !strings.Contains(dorisSQL, want) {
			t.Errorf("Doris SQL missing %q:\n%s", want, dorisSQL)
		}
	}
	if strings.Contains(dorisSQL, "group_commit_interval_ms") {
		t.Errorf("DisableGroupCommit should omit group_commit_interval_ms:\n%s", dorisSQL)
	}

	// StarRocks must NOT emit Doris-only properties.
	srSQL := uniqueDesc.BuildStarRocksCreateTableSQL("", 0)
	for _, forbidden := range []string{"CLUSTER BY", "store_row_column", "row_store_columns", "group_commit_interval_ms"} {
		if strings.Contains(srSQL, forbidden) {
			t.Errorf("StarRocks SQL must not contain %q:\n%s", forbidden, srSQL)
		}
	}
	if !strings.Contains(srSQL, "BUCKETS ${TENANT_SMALL_BUCKETS}") {
		t.Errorf("StarRocks SQL missing ${TENANT_SMALL_BUCKETS}:\n%s", srSQL)
	}

	srHCL := uniqueDesc.BuildStarRocksAtlasHCL("", 0)
	for _, forbidden := range []string{"cluster_key", "store_row_column", "row_store_columns"} {
		if strings.Contains(srHCL, forbidden) {
			t.Errorf("StarRocks HCL must not contain %q:\n%s", forbidden, srHCL)
		}
	}

	// HCL round-trip for Doris uniqueDesc.
	hcl := uniqueDesc.BuildDorisAtlasHCL("", 0)
	parsed, err := ParseDorisAtlasHCL(hcl)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL failed: %v\n%s", err, hcl)
	}
	if len(parsed) != 1 {
		t.Fatalf("expected 1 parsed table, got %d", len(parsed))
	}
	p := parsed[0]
	if p.BucketTier != "TENANT_SMALL_BUCKETS" || !p.StoreRowColumn || len(p.RowStoreColumns) != 2 || len(p.ClusterKey) != 1 || p.ClusterKey[0] != "status" {
		t.Errorf("unexpected HCL round-trip descriptor: %+v", p)
	}

	// Dynamic partition history props + omitted dynamic_partition.buckets + ANN quantizer.
	vecDesc := DorisTableDescriptor{
		TableName:                              "patient_note_chunk_vectors",
		DatabaseScope:                          "TENANT",
		SyncTier:                               "INTERNAL_ONLY",
		DuplicateKeyColumns:                    []string{"patient_id", "event_month"},
		PartitionByColumns:                     []string{"event_month"},
		BucketTier:                             "TENANT_CONFIG_BUCKETS",
		EmbeddingDimension:                     768,
		AnnQuantizer:                           "sq8",
		DynamicPartitionTimeUnit:               "MONTH",
		DynamicPartitionStart:                  -24,
		DynamicPartitionEnd:                    3,
		DynamicPartitionCreateHistoryPartition: &createHist,
		DynamicPartitionHistoryPartitionNum:    6,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "patient_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "event_month", DorisType: "DATEV2", Nullable: false},
			{ColumnName: "embedding", DorisType: "ARRAY<FLOAT>", Nullable: false},
		},
	}
	vecSQL := vecDesc.BuildDorisCreateTableSQL("", 0)
	for _, want := range []string{
		`BUCKETS ${TENANT_CONFIG_BUCKETS}`,
		`"quantizer" = "sq8"`,
		`"dynamic_partition.create_history_partition" = "true"`,
		`"dynamic_partition.history_partition_num" = "6"`,
	} {
		if !strings.Contains(vecSQL, want) {
			t.Errorf("vector Doris SQL missing %q:\n%s", want, vecSQL)
		}
	}
	if strings.Contains(vecSQL, "dynamic_partition.buckets") {
		t.Errorf("vector Doris SQL must omit dynamic_partition.buckets:\n%s", vecSQL)
	}
	if srVec := vecDesc.BuildStarRocksCreateTableSQL("", 0); strings.Contains(srVec, "quantizer") {
		t.Errorf("StarRocks vector SQL must omit Doris quantizer:\n%s", srVec)
	}
	if srVecHCL := vecDesc.BuildStarRocksAtlasHCL("", 0); strings.Contains(srVecHCL, "quantizer") {
		t.Errorf("StarRocks vector HCL must omit Doris quantizer:\n%s", srVecHCL)
	}

	vecHCL := vecDesc.BuildDorisAtlasHCL("", 0)
	parsedVec, err := ParseDorisAtlasHCL(vecHCL)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(vec) failed: %v\n%s", err, vecHCL)
	}
	pv := parsedVec[0]
	if pv.BucketTier != "TENANT_CONFIG_BUCKETS" || pv.AnnQuantizer != "sq8" ||
		pv.DynamicPartitionCreateHistoryPartition == nil || !*pv.DynamicPartitionCreateHistoryPartition ||
		pv.DynamicPartitionHistoryPartitionNum != 6 {
		t.Errorf("unexpected vector HCL round-trip descriptor: %+v", pv)
	}

	// GLOBAL_TERMINOLOGY must NOT force file_cache_ttl_seconds = "604800".
	termDesc := DorisTableDescriptor{
		TableName:        "snomed_concepts",
		DatabaseScope:    "GLOBAL_TERMINOLOGY",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"concept_id"},
		Columns:          []DorisColumnDescriptor{{ColumnName: "concept_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true}},
	}
	if termSQL := termDesc.BuildDorisCreateTableSQL("", 0); strings.Contains(termSQL, "file_cache_ttl_seconds") {
		t.Errorf("GLOBAL_TERMINOLOGY should omit default file_cache_ttl_seconds:\n%s", termSQL)
	}
}

func TestDorisWave2_ValidationRejections(t *testing.T) {
	base := func() DorisTableDescriptor {
		return DorisTableDescriptor{
			TableName:        "t",
			DatabaseScope:    "TENANT",
			SyncTier:         "WHOLE_TABLE",
			UniqueKeyColumns: []string{"id"},
			Columns:          []DorisColumnDescriptor{{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true}},
		}
	}
	cases := []struct {
		name string
		mod  func(*DorisTableDescriptor)
	}{
		{"invalid_bucket_tier", func(d *DorisTableDescriptor) { d.BucketTier = "TINY" }},
		{"invalid_ann_quantizer", func(d *DorisTableDescriptor) { d.AnnQuantizer = "fp16" }},
		{"disable_gc_plus_value", func(d *DorisTableDescriptor) { d.DisableGroupCommit = true; d.GroupCommitIntervalMs = 500 }},
		{"hist_num_without_create_hist", func(d *DorisTableDescriptor) { d.DynamicPartitionHistoryPartitionNum = 1 }},
		{"row_store_cols_without_flag", func(d *DorisTableDescriptor) { d.RowStoreColumns = []string{"id"} }},
		{"unknown_row_store_col", func(d *DorisTableDescriptor) { d.StoreRowColumn = true; d.RowStoreColumns = []string{"missing"} }},
		{"unknown_cluster_key_col", func(d *DorisTableDescriptor) { d.ClusterKey = []string{"missing"} }},
		{"cluster_key_without_unique", func(d *DorisTableDescriptor) {
			d.UniqueKeyColumns = nil
			d.DuplicateKeyColumns = []string{"id"}
			d.Columns[0].IsUniqueKey = false
			d.ClusterKey = []string{"id"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := base()
			tc.mod(&d)
			if validateDescriptorIdentifiers(d) {
				t.Fatalf("expected validateDescriptorIdentifiers to reject %s", tc.name)
			}
			if got := d.BuildDorisCreateTableSQL("", 0); got != "" {
				t.Fatalf("expected BuildDorisCreateTableSQL to return empty string for %s, got:\n%s", tc.name, got)
			}
		})
	}
}

func TestDorisWave2_ReviewFixes_PluginValidation(t *testing.T) {
	makePlugin := func(tblOpts *proto2typepb.TableOptions, fields []*descriptorpb.FieldDescriptorProto, nested []*descriptorpb.DescriptorProto) *protogen.Plugin {
		t.Helper()
		mo := &descriptorpb.MessageOptions{}
		proto.SetExtension(mo, proto2typepb.E_Message, &proto2typepb.MessageOptions{Table: tblOpts})
		fdp := &descriptorpb.FileDescriptorProto{
			Name:    proto.String("wave2_review.proto"),
			Package: proto.String("wave2.v1"),
			Syntax:  proto.String("proto3"),
			Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.com/wave2;wave2v1")},
			MessageType: append(nested, &descriptorpb.DescriptorProto{
				Name:    proto.String("Record"),
				Options: mo,
				Field:   fields,
			}),
		}
		req := &pluginpb.CodeGeneratorRequest{
			FileToGenerate: []string{"wave2_review.proto"},
			ProtoFile:      []*descriptorpb.FileDescriptorProto{fdp},
		}
		plugin, err := protogen.Options{}.New(req)
		if err != nil {
			t.Fatalf("protogen.New failed: %v", err)
		}
		return plugin
	}
	makeFO := func(col *proto2typepb.ColumnOptions) *descriptorpb.FieldOptions {
		fo := &descriptorpb.FieldOptions{}
		proto.SetExtension(fo, proto2typepb.E_Field, &proto2typepb.FieldOptions{Column: col})
		return fo
	}

	// Finding #1: buildDorisSchema rejects unknown RowStoreColumns and ClusterKey columns.
	idField := &descriptorpb.FieldDescriptorProto{
		Name:     proto.String("id"),
		Number:   proto.Int32(1),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		JsonName: proto.String("id"),
		Options:  makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}),
	}
	statusField := &descriptorpb.FieldDescriptorProto{
		Name:     proto.String("status"),
		Number:   proto.Int32(2),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		JsonName: proto.String("status"),
		Options:  makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(32)"}),
	}

	badRS := makePlugin(&proto2typepb.TableOptions{
		TableName:       "bad_rs",
		DatabaseScope:   "TENANT",
		SyncTier:        "WHOLE_TABLE",
		StoreRowColumn:  true,
		RowStoreColumns: []string{"missing"},
	}, []*descriptorpb.FieldDescriptorProto{idField, statusField}, nil)
	if _, err := buildDorisTableIR(badRS.Files[0].Messages[0], extractDorisTableMeta(badRS.Files[0].Messages[0]), &Options{}); err == nil || !strings.Contains(err.Error(), "row_store_columns") {
		t.Fatalf("expected row_store_columns unknown-column error, got %v", err)
	}

	badCK := makePlugin(&proto2typepb.TableOptions{
		TableName:     "bad_ck",
		DatabaseScope: "TENANT",
		SyncTier:      "WHOLE_TABLE",
		ClusterKey:    []string{"missing"},
	}, []*descriptorpb.FieldDescriptorProto{idField, statusField}, nil)
	if _, err := buildDorisTableIR(badCK.Files[0].Messages[0], extractDorisTableMeta(badCK.Files[0].Messages[0]), &Options{}); err == nil || !strings.Contains(err.Error(), "cluster_key") {
		t.Fatalf("expected cluster_key unknown-column error, got %v", err)
	}

	// Finding #2: ClusterKey with IsUniqueKey only on an inline_nested child succeeds.
	nestedKey := &descriptorpb.DescriptorProto{
		Name: proto.String("KeyPart"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{
				Name:     proto.String("id"),
				Number:   proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				JsonName: proto.String("id"),
				Options:  makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true}),
			},
		},
	}
	nestedField := &descriptorpb.FieldDescriptorProto{
		Name:     proto.String("key_part"),
		Number:   proto.Int32(1),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
		TypeName: proto.String(".wave2.v1.KeyPart"),
		JsonName: proto.String("keyPart"),
		Options:  makeFO(&proto2typepb.ColumnOptions{InlineNested: true}),
	}
	okNested := makePlugin(&proto2typepb.TableOptions{
		TableName:     "nested_ck",
		DatabaseScope: "TENANT",
		SyncTier:      "WHOLE_TABLE",
		ClusterKey:    []string{"status"},
	}, []*descriptorpb.FieldDescriptorProto{nestedField, statusField}, []*descriptorpb.DescriptorProto{nestedKey})
	meta := extractDorisTableMeta(okNested.Files[0].Messages[1])
	if err := validateDorisTableMeta(okNested.Files[0].Messages[1], meta); err != nil {
		t.Fatalf("validateDorisTableMeta failed for inline_nested unique key: %v", err)
	}
	if _, err := buildDorisTableIR(okNested.Files[0].Messages[1], meta, &Options{}); err != nil {
		t.Fatalf("expected buildDorisTableIR to accept cluster_key with inline_nested unique key, got %v", err)
	}
}

func TestDorisWave2_ReviewFixes_HCLRoundTrip(t *testing.T) {
	// Finding #3: DisableGroupCommit=true survives TENANT HCL round-trip idempotently.
	gcDisabled := DorisTableDescriptor{
		TableName:          "nav_items",
		DatabaseScope:      "TENANT",
		SyncTier:           "WHOLE_TABLE",
		UniqueKeyColumns:   []string{"patient_id", "item_id"},
		DisableGroupCommit: true,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "patient_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "item_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "status", DorisType: "VARCHAR(32)", Nullable: false},
		},
	}
	hcl1 := gcDisabled.BuildDorisAtlasHCL("", 0)
	if strings.Contains(hcl1, "group_commit_interval_ms") {
		t.Fatalf("initial HCL should omit group_commit_interval_ms:\n%s", hcl1)
	}
	parsedGC, err := ParseDorisAtlasHCL(hcl1)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(gcDisabled) failed: %v\n%s", err, hcl1)
	}
	if !parsedGC[0].DisableGroupCommit {
		t.Fatalf("expected DisableGroupCommit=true after HCL parse, got %+v", parsedGC[0])
	}
	hcl2 := parsedGC[0].BuildDorisAtlasHCL("", 0)
	if hcl2 != hcl1 {
		t.Fatalf("DisableGroupCommit HCL round-trip mismatch:\nfirst:\n%s\nsecond:\n%s", hcl1, hcl2)
	}

	// Finding #4: Custom ANN index with quantizer="flat" must not overwrite idx_embedding_hnsw's "sq8".
	multiANN := DorisTableDescriptor{
		TableName:           "doc_vectors",
		DatabaseScope:       "TENANT",
		SyncTier:            "INTERNAL_ONLY",
		DuplicateKeyColumns: []string{"doc_id"},
		EmbeddingDimension:  768,
		AnnQuantizer:        "sq8",
		Columns: []DorisColumnDescriptor{
			{ColumnName: "doc_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "embedding", DorisType: "ARRAY<FLOAT>", Nullable: false},
			{ColumnName: "alt_embedding", DorisType: "ARRAY<FLOAT>", Nullable: false},
		},
		Indexes: []DorisIndexDescriptor{
			{
				Name:    "idx_alt_embedding_hnsw",
				Columns: []string{"alt_embedding"},
				Using:   "ANN",
				Properties: map[string]string{
					"index_type":  "hnsw",
					"metric_type": "l2_distance",
					"dim":         "256",
					"quantizer":   "flat",
				},
			},
		},
	}
	annHCL1 := multiANN.BuildDorisAtlasHCL("", 0)
	parsedANN, err := ParseDorisAtlasHCL(annHCL1)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(multiANN) failed: %v\n%s", err, annHCL1)
	}
	if parsedANN[0].AnnQuantizer != "sq8" || parsedANN[0].EmbeddingDimension != 768 {
		t.Fatalf("custom ANN index clobbered embedding shorthand: quantizer=%q dim=%d", parsedANN[0].AnnQuantizer, parsedANN[0].EmbeddingDimension)
	}
	annHCL2 := parsedANN[0].BuildDorisAtlasHCL("", 0)
	if annHCL2 != annHCL1 {
		t.Fatalf("multi-ANN HCL round-trip mismatch:\nfirst:\n%s\nsecond:\n%s", annHCL1, annHCL2)
	}
}

func TestDorisWave2_ReviewFixes_EvolutionAndAlter(t *testing.T) {
	base := DorisTableDescriptor{
		TableName:        "events",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"patient_id"},
		Columns: []DorisColumnDescriptor{
			{ColumnName: "patient_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "event_month", DorisType: "DATEV2", Nullable: false, IsUniqueKey: true},
			{ColumnName: "status", DorisType: "VARCHAR(32)", Nullable: false},
		},
	}

	// Finding #5a: Immutable ClusterKey, StoreRowColumn, and RowStoreColumns rejected by evolution linter.
	ckAfter := base
	ckAfter.ClusterKey = []string{"status"}
	if vs := LintDorisTableEvolution(base, ckAfter); len(vs) != 1 || vs[0].Rule != DORIS001_IMMUTABLE_KEY {
		t.Fatalf("expected DORIS001_IMMUTABLE_KEY for cluster_key change, got %+v", vs)
	}

	rsFlagAfter := base
	rsFlagAfter.StoreRowColumn = true
	if vs := LintDorisTableEvolution(base, rsFlagAfter); len(vs) != 1 || vs[0].Rule != DORIS003_IMMUTABLE_DISTRIBUTION {
		t.Fatalf("expected DORIS003_IMMUTABLE_DISTRIBUTION for store_row_column change, got %+v", vs)
	}

	rsColsBefore := rsFlagAfter
	rsColsBefore.RowStoreColumns = []string{"patient_id"}
	rsColsAfter := rsFlagAfter
	rsColsAfter.RowStoreColumns = []string{"patient_id", "status"}
	if vs := LintDorisTableEvolution(rsColsBefore, rsColsAfter); len(vs) != 1 || vs[0].Rule != DORIS003_IMMUTABLE_DISTRIBUTION {
		t.Fatalf("expected DORIS003_IMMUTABLE_DISTRIBUTION for row_store_columns change, got %+v", vs)
	}

	// Finding #5b: Dynamic partition ALTER emits history partition settings when enabling and updating.
	createHist := true
	dynBefore := base
	dynBefore.UniqueKeyColumns = []string{"patient_id", "event_month"}
	dynBefore.PartitionByColumns = []string{"event_month"}
	dynEnable := dynBefore
	dynEnable.DynamicPartitionTimeUnit = "MONTH"
	dynEnable.DynamicPartitionStart = -12
	dynEnable.DynamicPartitionEnd = 3
	dynEnable.DynamicPartitionCreateHistoryPartition = &createHist
	dynEnable.DynamicPartitionHistoryPartitionNum = 6
	stmts, err := dynBefore.BuildDorisAlterTableSQL(dynEnable, "acme")
	if err != nil {
		t.Fatalf("BuildDorisAlterTableSQL(enable) failed: %v", err)
	}
	wantEnable := []string{
		`ALTER TABLE internal.tenant_acme.events SET ("dynamic_partition.enable" = "true", "dynamic_partition.time_unit" = "MONTH", "dynamic_partition.start" = "-12", "dynamic_partition.end" = "3", "dynamic_partition.prefix" = "p", "dynamic_partition.create_history_partition" = "true", "dynamic_partition.history_partition_num" = "6");`,
	}
	if !reflect.DeepEqual(stmts, wantEnable) {
		t.Fatalf("enable dynamic partition ALTER mismatch:\ngot:  %v\nwant: %v", stmts, wantEnable)
	}

	dynUpdate := dynEnable
	dynUpdate.DynamicPartitionHistoryPartitionNum = 12
	stmts, err = dynEnable.BuildDorisAlterTableSQL(dynUpdate, "acme")
	if err != nil {
		t.Fatalf("BuildDorisAlterTableSQL(update num) failed: %v", err)
	}
	wantUpdate := []string{
		`ALTER TABLE internal.tenant_acme.events SET ("dynamic_partition.history_partition_num" = "12");`,
	}
	if !reflect.DeepEqual(stmts, wantUpdate) {
		t.Fatalf("update history_partition_num ALTER mismatch:\ngot:  %v\nwant: %v", stmts, wantUpdate)
	}

	dynReset := dynUpdate
	dynReset.DynamicPartitionHistoryPartitionNum = 0
	stmts, err = dynUpdate.BuildDorisAlterTableSQL(dynReset, "acme")
	if err != nil {
		t.Fatalf("BuildDorisAlterTableSQL(reset num) failed: %v", err)
	}
	wantReset := []string{
		`ALTER TABLE internal.tenant_acme.events SET ("dynamic_partition.history_partition_num" = "-1");`,
	}
	if !reflect.DeepEqual(stmts, wantReset) {
		t.Fatalf("reset history_partition_num ALTER mismatch:\ngot:  %v\nwant: %v", stmts, wantReset)
	}
}
