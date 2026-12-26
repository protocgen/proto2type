package generator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	proto2typepb "github.com/protocgen/proto2type/proto/proto2type"
)

// TestBuildStarRocksCreateTableSQL_RuntimeVsPluginParity verifies parity between plugin-side
// and emitted runtime-side Doris/StarRocks DDL and HCL builders.
func TestBuildStarRocksCreateTableSQL_RuntimeVsPluginParity(t *testing.T) {
	fdp := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("runtime_parity.proto"),
		Package: proto.String("parity.v1"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/parity/v1;parityv1"),
		},
	}
	gen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}, []string{"runtime_parity.proto"})
	g := gen.NewGeneratedFile("runtime_helpers.go", "example.com/parity/v1")
	g.P("package parityv1")
	g.P()
	emitDorisSharedRuntimeTypes(g)

	var runtimeCode string
	for _, gf := range gen.Response().File {
		if gf.GetName() == "runtime_helpers.go" {
			runtimeCode = gf.GetContent()
			break
		}
	}
	if runtimeCode == "" {
		t.Fatal("failed to emit runtime_helpers.go")
	}

	tmpPkgDir, err := os.MkdirTemp(".", "doris_sr_parity_test_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpPkgDir)
	}()

	if err := os.WriteFile(filepath.Join(tmpPkgDir, "runtime_helpers.go"), []byte(runtimeCode), 0o644); err != nil {
		t.Fatalf("write runtime_helpers.go: %v", err)
	}

	parityTestSrc := `package parityv1

import (
	"reflect"
	"strings"
	"testing"

	genpkg "github.com/protocgen/proto2type/generator"
)

func toRuntimeDesc(p genpkg.DorisTableDescriptor) DorisTableDescriptor {
	cols := make([]DorisColumnDescriptor, len(p.Columns))
	for i, c := range p.Columns {
		var sr *DorisSemanticRef
		if c.SemanticRef != nil {
			sr = &DorisSemanticRef{
				TargetTable:  c.SemanticRef.TargetTable,
				TargetColumn: c.SemanticRef.TargetColumn,
				Cardinality:  c.SemanticRef.Cardinality,
				Entity:       c.SemanticRef.Entity,
			}
		}
		cols[i] = DorisColumnDescriptor{
			ColumnName:      c.ColumnName,
			ProtoFieldName:  c.ProtoFieldName,
			DorisType:       c.DorisType,
			IcebergType:     c.IcebergType,
			Nullable:        c.Nullable,
			InvertedIndex:   c.InvertedIndex,
			IsUniqueKey:     c.IsUniqueKey,
			IsSequenceCol:   c.IsSequenceCol,
			IsPartitionKey:  c.IsPartitionKey,
			StripEnumPrefix: c.StripEnumPrefix,
			DefaultValue:    c.DefaultValue,
			Comment:         c.Comment,
			Classification:  c.Classification,
			RlsDimension:    c.RlsDimension,
			Tags:            append([]string(nil), c.Tags...),
			SemanticRef:     sr,
		}
	}
	idxs := make([]DorisIndexDescriptor, len(p.Indexes))
	for i, idx := range p.Indexes {
		var props map[string]string
		if idx.Properties != nil {
			props = make(map[string]string, len(idx.Properties))
			for k, v := range idx.Properties {
				props[k] = v
			}
		}
		idxs[i] = DorisIndexDescriptor{
			Name:       idx.Name,
			Columns:    append([]string(nil), idx.Columns...),
			Using:      idx.Using,
			Properties: props,
		}
	}
	return DorisTableDescriptor{
		TableName:                p.TableName,
		MessageName:              p.MessageName,
		DatabaseScope:            p.DatabaseScope,
		DatabaseName:             p.DatabaseName,
		SyncTier:                 p.SyncTier,
		UniqueKeyColumns:         append([]string(nil), p.UniqueKeyColumns...),
		PartitionByColumns:       append([]string(nil), p.PartitionByColumns...),
		ColocateGroup:            p.ColocateGroup,
		SequenceCol:              p.SequenceCol,
		SequenceColumn:           p.SequenceColumn,
		InvertedIndexColumns:     append([]string(nil), p.InvertedIndexColumns...),
		NgramBfColumns:           append([]string(nil), p.NgramBfColumns...),
		BloomFilterColumns:       append([]string(nil), p.BloomFilterColumns...),
		DistributedByColumn:      p.DistributedByColumn,
		DistributionColumns:      append([]string(nil), p.DistributionColumns...),
		DuplicateKeyColumns:      append([]string(nil), p.DuplicateKeyColumns...),
		FileCacheTTLSeconds:      p.FileCacheTTLSeconds,
		EmbeddingDimension:       p.EmbeddingDimension,
		StorageVaultName:         p.StorageVaultName,
		IcebergCatalog:           p.IcebergCatalog,
		IcebergPartitionSpec:     p.IcebergPartitionSpec,
		WriterService:            p.WriterService,
		ReaderServices:           append([]string(nil), p.ReaderServices...),
		Buckets:                  p.Buckets,
		AutoBuckets:              p.AutoBuckets,
		DynamicPartitionDisabled: p.DynamicPartitionDisabled,
		DynamicPartitionTimeUnit: p.DynamicPartitionTimeUnit,
		DynamicPartitionStart:    p.DynamicPartitionStart,
		DynamicPartitionEnd:      p.DynamicPartitionEnd,
		DynamicPartitionPrefix:   p.DynamicPartitionPrefix,
		EnableMoW:                p.EnableMoW,
		Comment:                  p.Comment,
		Domain:                   p.Domain,
		Tags:                     append([]string(nil), p.Tags...),
		SemanticRelations:        append([]string(nil), p.SemanticRelations...),
		Indexes:                  idxs,
		Columns:                  cols,
	}
}

func TestRuntimeVsPlugin_StarRocksAndDorisParity(t *testing.T) {
	cases := []struct {
		name      string
		desc      genpkg.DorisTableDescriptor
		slug      string
		buckets   int
		wantEmpty bool
		wantInSR  []string
	}{
		{
			name: "DATETIMEV2(6) primary key with NgramBfColumns, InvertedIndexColumns, DistributionColumns",
			desc: genpkg.DorisTableDescriptor{
				TableName:            "clinical_events",
				DatabaseScope:        "TENANT",
				SyncTier:             "WHOLE_TABLE",
				UniqueKeyColumns:     []string{"tenant_id", "event_ts"},
				DistributionColumns:  []string{"event_ts"},
				NgramBfColumns:       []string{"summary_text"},
				InvertedIndexColumns: []string{"status_code", "raw_tag", "clinical_note"},
				BloomFilterColumns:   []string{"status_code"},
				StorageVaultName:     "s3_shared_vol",
				ColocateGroup:        "cg_events",
				SequenceCol:          "seq_num",
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
					{ColumnName: "event_ts", DorisType: "DATETIMEV2(6)", Nullable: false, IsUniqueKey: true},
					{ColumnName: "status_code", DorisType: "VARCHAR(32)", Nullable: false, InvertedIndex: true},
					{ColumnName: "raw_tag", DorisType: "STRING", Nullable: false, InvertedIndex: true},
					{ColumnName: "clinical_note", DorisType: "TEXT", Nullable: false, InvertedIndex: true},
					{ColumnName: "summary_text", DorisType: "VARCHAR(256)", Nullable: false},
					{ColumnName: "tags", DorisType: "ARRAY<TEXT>", Nullable: false},
					{ColumnName: "seq_num", DorisType: "BIGINT", Nullable: false, IsSequenceCol: true},
				},
			},
			slug:    "acme",
			buckets: 8,
			wantInSR: []string{
				"event_ts DATETIME NOT NULL",
				"tags ARRAY<STRING> NOT NULL DEFAULT \"[]\"",
				"INDEX idx_clinical_events_status_code (status_code) USING BITMAP",
				"INDEX idx_raw_tag_bm25 (raw_tag) USING GIN(\"parser\" = \"english\")",
				"INDEX idx_clinical_note_bm25 (clinical_note) USING GIN(\"parser\" = \"english\")",
				"INDEX idx_ngram_clinical_events_summary_text (summary_text) USING NGRAMBF (\"gram_num\" = \"3\", \"bloom_filter_fpp\" = \"0.05\")",
				"PRIMARY KEY(tenant_id, event_ts)",
				"DISTRIBUTED BY HASH(event_ts) BUCKETS 8",
			},
		},
		{
			name: "DATETIMEV2(6) fallback key (no explicit UK/DK) with DistributionColumns fallback",
			desc: genpkg.DorisTableDescriptor{
				TableName:           "fallback_dt_table",
				DatabaseScope:       "TENANT",
				SyncTier:            "WHOLE_TABLE",
				DistributionColumns: []string{"shard_id"},
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "created_at", DorisType: "DATETIMEV2(6)", Nullable: true},
					{ColumnName: "shard_id", DorisType: "VARCHAR(64)", Nullable: false},
				},
			},
			slug:    "acme",
			buckets: 4,
			wantInSR: []string{
				"created_at DATETIME NOT NULL",
				"DUPLICATE KEY(created_at)",
				"DISTRIBUTED BY HASH(shard_id) BUCKETS 4",
			},
		},
		{
			name: "TEXT primary key is rejected in both plugin and runtime",
			desc: genpkg.DorisTableDescriptor{
				TableName:        "bad_text_pk",
				DatabaseScope:    "TENANT",
				SyncTier:         "WHOLE_TABLE",
				UniqueKeyColumns: []string{"bad_key"},
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "bad_key", DorisType: "TEXT", Nullable: false, IsUniqueKey: true},
				},
			},
			slug:      "acme",
			buckets:   4,
			wantEmpty: true,
		},
		{
			name: "TEXT fallback key (no explicit UK/DK) is rejected in both plugin and runtime",
			desc: genpkg.DorisTableDescriptor{
				TableName:     "bad_text_fallback",
				DatabaseScope: "TENANT",
				SyncTier:      "WHOLE_TABLE",
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "note", DorisType: "TEXT", Nullable: false},
					{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false},
				},
			},
			slug:      "acme",
			buckets:   4,
			wantEmpty: true,
		},
		{
			name: "Ineligible DistributionColumns (TEXT) is rejected in both plugin and runtime",
			desc: genpkg.DorisTableDescriptor{
				TableName:           "bad_dist_col",
				DatabaseScope:       "TENANT",
				SyncTier:            "WHOLE_TABLE",
				UniqueKeyColumns:    []string{"id"},
				DistributionColumns: []string{"note"},
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
					{ColumnName: "note", DorisType: "TEXT", Nullable: false},
				},
			},
			slug:      "acme",
			buckets:   4,
			wantEmpty: true,
		},
		{
			name: "DUPLICATE KEY with vector index and DistributionColumns fallback",
			desc: genpkg.DorisTableDescriptor{
				TableName:           "rag_embeddings",
				DatabaseScope:       "GLOBAL_TERMINOLOGY_RAG",
				SyncTier:            "WHOLE_TABLE",
				DuplicateKeyColumns: []string{"doc_id", "chunk_id"},
				DistributionColumns: []string{"chunk_id"},
				EmbeddingDimension:  768,
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "doc_id", DorisType: "VARCHAR(64)", Nullable: false},
					{ColumnName: "chunk_id", DorisType: "INT", Nullable: false},
					{ColumnName: "embedding", DorisType: "ARRAY<FLOAT>", Nullable: false},
				},
			},
			slug:    "",
			buckets: 0,
			wantInSR: []string{
				"INDEX idx_embedding_hnsw (embedding) USING VECTOR (\"index_type\" = \"hnsw\", \"metric_type\" = \"l2_distance\", \"dim\" = \"768\")",
				"DUPLICATE KEY(doc_id, chunk_id)",
				"DISTRIBUTED BY HASH(chunk_id) BUCKETS 8",
			},
		},
		{
			name: "with_writer_and_reader_services",
			desc: genpkg.DorisTableDescriptor{
				TableName:        "patient_events",
				DatabaseScope:    "TENANT",
				SyncTier:         "WHOLE_TABLE",
				UniqueKeyColumns: []string{"tenant_id", "id"},
				WriterService:    "patient-service",
				ReaderServices:   []string{"analytics-service", "*"},
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false},
					{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false},
				},
			},
			slug:    "acme",
			buckets: 4,
			wantInSR: []string{
				"PRIMARY KEY(tenant_id, id)",
			},
		},
		{
			name: "global_platform_daily_dynamic_partition_with_map_and_explicit_buckets",
			desc: genpkg.DorisTableDescriptor{
				TableName:                "llm_spans",
				DatabaseScope:            "GLOBAL_PLATFORM",
				DatabaseName:             "candela",
				SyncTier:                 "INTERNAL_ONLY",
				UniqueKeyColumns:         []string{"span_date", "trace_id", "span_id"},
				PartitionByColumns:       []string{"span_date"},
				InvertedIndexColumns:     []string{"model_name", "tenant_slug"},
				DistributedByColumn:      "trace_id",
				Buckets:                  3,
				DynamicPartitionTimeUnit: "DAY",
				DynamicPartitionStart:    -365,
				DynamicPartitionEnd:      7,
				DynamicPartitionPrefix:   "p",
				Columns: []genpkg.DorisColumnDescriptor{
					{ColumnName: "span_date", DorisType: "DATEV2", Nullable: false, IsUniqueKey: true, IsPartitionKey: true},
					{ColumnName: "trace_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
					{ColumnName: "span_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
					{ColumnName: "tenant_slug", DorisType: "VARCHAR(64)", Nullable: false, InvertedIndex: true},
					{ColumnName: "model_name", DorisType: "VARCHAR(128)", Nullable: false, InvertedIndex: true},
					{ColumnName: "attributes", DorisType: "MAP<VARCHAR(64), VARCHAR(256)>", Nullable: false},
				},
			},
			slug:    "",
			buckets: 0,
			wantInSR: []string{
				"CREATE TABLE IF NOT EXISTS internal.candela.llm_spans (",
				"attributes MAP<VARCHAR(64), VARCHAR(256)> NOT NULL",
				"PARTITION BY RANGE(span_date) ()",
				"DISTRIBUTED BY HASH(trace_id) BUCKETS 3",
				"\"dynamic_partition.enable\" = \"true\"",
				"\"dynamic_partition.time_unit\" = \"DAY\"",
				"\"dynamic_partition.start\" = \"-365\"",
				"\"dynamic_partition.end\" = \"7\"",
				"\"dynamic_partition.prefix\" = \"p\"",
				"\"dynamic_partition.buckets\" = \"3\"",
			},
		},
		{
			name: "catalog_metadata_and_special_comments",
			desc: genpkg.DorisTableDescriptor{
				TableName:         "patient_records",
				DatabaseScope:     "TENANT",
				SyncTier:          "WHOLE_TABLE",
				UniqueKeyColumns:  []string{"tenant_id", "patient_id"},
				Domain:            "clinical",
				Tags:              []string{"compliance:hipaa", "tier:gold"},
				SemanticRelations: []string{"tenant_id -> tenants.tenant_id [N:1] [entity=tenant]"},
				Comment:           "Patient \"core\" table — path C:\\data ${var} %{dir}",
				Columns: []genpkg.DorisColumnDescriptor{
					{
						ColumnName:     "tenant_id",
						DorisType:      "VARCHAR(64)",
						Nullable:       false,
						IsUniqueKey:    true,
						Classification: "INTERNAL",
						RlsDimension:   "TENANT_ID",
						Comment:        "Owning tenant \"slug\" — ${env}",
					},
					{
						ColumnName:     "patient_id",
						DorisType:      "VARCHAR(64)",
						Nullable:       false,
						IsUniqueKey:    true,
						Classification: "PHI",
						Tags:           []string{"identifier:mrn"},
						SemanticRef: &genpkg.DorisSemanticRef{
							TargetTable:  "patients",
							TargetColumn: "patient_id",
							Cardinality:  "N:1",
							Entity:       "patient",
						},
						Comment: "Canonical patient ID (escaped \\ and %{fmt})",
					},
				},
			},
			slug:    "acme",
			buckets: 4,
			wantInSR: []string{
				"COMMENT \"Patient \\\"core\\\" table — path C:\\\\data ${var} %{dir}\"",
				"tenant_id VARCHAR(64) NOT NULL COMMENT \"Owning tenant \\\"slug\\\" — ${env}\"",
				"patient_id VARCHAR(64) NOT NULL COMMENT \"Canonical patient ID (escaped \\\\ and %{fmt})\"",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rtDesc := toRuntimeDesc(tc.desc)

			pluginSRSQL := tc.desc.BuildStarRocksCreateTableSQL(tc.slug, tc.buckets)
			rtSRSQL := rtDesc.BuildStarRocksCreateTableSQL(tc.slug, tc.buckets)
			if pluginSRSQL != rtSRSQL {
				t.Errorf("BuildStarRocksCreateTableSQL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginSRSQL, rtSRSQL)
			}
			if tc.wantEmpty && pluginSRSQL != "" {
				t.Errorf("expected empty StarRocks SQL, got:\n%s", pluginSRSQL)
			}
			for _, want := range tc.wantInSR {
				if !strings.Contains(rtSRSQL, want) {
					t.Errorf("runtime StarRocks SQL missing %q in:\n%s", want, rtSRSQL)
				}
			}

			pluginSRHCL := tc.desc.BuildStarRocksAtlasHCL(tc.slug, tc.buckets)
			rtSRHCL := rtDesc.BuildStarRocksAtlasHCL(tc.slug, tc.buckets)
			if pluginSRHCL != rtSRHCL {
				t.Errorf("BuildStarRocksAtlasHCL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginSRHCL, rtSRHCL)
			}
			if tc.wantEmpty && pluginSRHCL != "" {
				t.Errorf("expected empty StarRocks HCL, got:\n%s", pluginSRHCL)
			}

			pluginDorisSQL := tc.desc.BuildDorisCreateTableSQL(tc.slug, tc.buckets)
			rtDorisSQL := rtDesc.BuildDorisCreateTableSQL(tc.slug, tc.buckets)
			if pluginDorisSQL != rtDorisSQL {
				t.Errorf("BuildDorisCreateTableSQL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginDorisSQL, rtDorisSQL)
			}

			pluginDorisHCL := tc.desc.BuildDorisAtlasHCL(tc.slug, tc.buckets)
			rtDorisHCL := rtDesc.BuildDorisAtlasHCL(tc.slug, tc.buckets)
			if pluginDorisHCL != rtDorisHCL {
				t.Errorf("BuildDorisAtlasHCL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginDorisHCL, rtDorisHCL)
			}

			if !tc.wantEmpty && rtSRHCL != "" {
				parsedRT, err := ParseDorisAtlasHCL(rtSRHCL)
				if err != nil || len(parsedRT) != 1 {
					t.Fatalf("runtime ParseDorisAtlasHCL failed: err=%v, len=%d", err, len(parsedRT))
				}
				if !reflect.DeepEqual(parsedRT[0].NgramBfColumns, tc.desc.NgramBfColumns) {
					t.Errorf("parsedRT[0].NgramBfColumns = %v, want %v", parsedRT[0].NgramBfColumns, tc.desc.NgramBfColumns)
				}
				if parsedRT[0].DatabaseScope != tc.desc.DatabaseScope || parsedRT[0].DatabaseName != tc.desc.DatabaseName {
					t.Errorf("parsedRT[0] scope/db = (%q, %q), want (%q, %q)", parsedRT[0].DatabaseScope, parsedRT[0].DatabaseName, tc.desc.DatabaseScope, tc.desc.DatabaseName)
				}
				if parsedRT[0].DynamicPartitionTimeUnit != tc.desc.DynamicPartitionTimeUnit ||
					parsedRT[0].DynamicPartitionStart != tc.desc.DynamicPartitionStart ||
					parsedRT[0].DynamicPartitionEnd != tc.desc.DynamicPartitionEnd ||
					parsedRT[0].DynamicPartitionPrefix != tc.desc.DynamicPartitionPrefix {
					t.Errorf("parsedRT[0] dynamic partition mismatch: got (%q,%d,%d,%q), want (%q,%d,%d,%q)",
						parsedRT[0].DynamicPartitionTimeUnit, parsedRT[0].DynamicPartitionStart, parsedRT[0].DynamicPartitionEnd, parsedRT[0].DynamicPartitionPrefix,
						tc.desc.DynamicPartitionTimeUnit, tc.desc.DynamicPartitionStart, tc.desc.DynamicPartitionEnd, tc.desc.DynamicPartitionPrefix)
				}
			}

			pluginIceSQL := tc.desc.BuildIcebergCreateTableSQL(tc.slug)
			rtIceSQL := rtDesc.BuildIcebergCreateTableSQL(tc.slug)
			if pluginIceSQL != rtIceSQL {
				t.Errorf("BuildIcebergCreateTableSQL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginIceSQL, rtIceSQL)
			}

			pluginIceHCL := tc.desc.BuildIcebergAtlasHCL(tc.slug)
			rtIceHCL := rtDesc.BuildIcebergAtlasHCL(tc.slug)
			if pluginIceHCL != rtIceHCL {
				t.Errorf("BuildIcebergAtlasHCL mismatch:\n--- plugin ---\n%s\n--- runtime ---\n%s", pluginIceHCL, rtIceHCL)
			}

			if !tc.wantEmpty && tc.desc.Comment != "" {
				for _, pair := range []struct {
					label string
					hcl   string
				}{
					{"doris", rtDorisHCL},
					{"starrocks", rtSRHCL},
					{"iceberg", rtIceHCL},
				} {
					if pair.hcl == "" {
						continue
					}
					parsed, pErr := ParseDorisAtlasHCL(pair.hcl)
					if pErr != nil || len(parsed) != 1 {
						t.Fatalf("%s ParseDorisAtlasHCL failed: err=%v, len=%d\n%s", pair.label, pErr, len(parsed), pair.hcl)
					}
					if parsed[0].Comment != tc.desc.Comment {
						t.Errorf("%s HCL table comment round-trip = %q, want %q", pair.label, parsed[0].Comment, tc.desc.Comment)
					}
					for i, wantCol := range tc.desc.Columns {
						if parsed[0].Columns[i].Comment != wantCol.Comment {
							t.Errorf("%s HCL col[%d] (%s) comment round-trip = %q, want %q", pair.label, i, wantCol.ColumnName, parsed[0].Columns[i].Comment, wantCol.Comment)
						}
					}
				}
			}
		})
	}

	// AlterTableSQL comment add / update / clear / new-column parity across Doris, StarRocks, and Iceberg.
	baseAlter := genpkg.DorisTableDescriptor{
		TableName:        "patient_notes",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"tenant_id", "note_id"},
		Columns: []genpkg.DorisColumnDescriptor{
			{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "note_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true, Comment: "Old note"},
			{ColumnName: "author", DorisType: "VARCHAR(64)", Nullable: true, Comment: "Remove me"},
			{ColumnName: "body", DorisType: "VARCHAR(256)", Nullable: true},
			{ColumnName: "category", DorisType: "VARCHAR(32)", Nullable: true, Comment: "Old cat"},
		},
	}
	nextAlter := genpkg.DorisTableDescriptor{
		TableName:        "patient_notes",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"tenant_id", "note_id"},
		Columns: []genpkg.DorisColumnDescriptor{
			{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
			{ColumnName: "note_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true, Comment: "Updated \"doc\" — v2"},
			{ColumnName: "author", DorisType: "VARCHAR(64)", Nullable: true},
			{ColumnName: "body", DorisType: "VARCHAR(256)", Nullable: true, Comment: "Added doc"},
			{ColumnName: "category", DorisType: "VARCHAR(64)", Nullable: true, Comment: "Widened cat"},
			{ColumnName: "summary", DorisType: "VARCHAR(128)", Nullable: true, Comment: "Short summary"},
		},
	}
	rtBaseAlter := toRuntimeDesc(baseAlter)
	rtNextAlter := toRuntimeDesc(nextAlter)
	for _, eng := range []struct {
		name string
		plug func(genpkg.DorisTableDescriptor, genpkg.DorisTableDescriptor, string) ([]string, error)
		rt   func(DorisTableDescriptor, DorisTableDescriptor, string) ([]string, error)
	}{
		{"doris", genpkg.BuildDorisAlterTableSQL, BuildDorisAlterTableSQL},
		{"starrocks", genpkg.BuildStarRocksAlterTableSQL, BuildStarRocksAlterTableSQL},
		{"iceberg", genpkg.BuildIcebergAlterTableSQL, BuildIcebergAlterTableSQL},
	} {
		pStmts, pErr := eng.plug(baseAlter, nextAlter, "acme")
		rStmts, rErr := eng.rt(rtBaseAlter, rtNextAlter, "acme")
		if pErr != nil || rErr != nil {
			t.Fatalf("%s AlterTableSQL unexpected error: plugin=%v runtime=%v", eng.name, pErr, rErr)
		}
		if !reflect.DeepEqual(pStmts, rStmts) {
			t.Errorf("%s AlterTableSQL mismatch:\nplugin=%v\nruntime=%v", eng.name, pStmts, rStmts)
		}
		joined := strings.Join(pStmts, "\n")
		var wants []string
		if eng.name == "starrocks" {
			wants = []string{
				"MODIFY COLUMN note_id COMMENT \"Updated \\\"doc\\\" — v2\";",
				"MODIFY COLUMN author COMMENT \"\";",
				"MODIFY COLUMN body COMMENT \"Added doc\";",
				"MODIFY COLUMN category VARCHAR(64) COMMENT \"Widened cat\";",
				"ADD COLUMN summary VARCHAR(128) COMMENT \"Short summary\";",
			}
		} else {
			wants = []string{
				"MODIFY COLUMN note_id VARCHAR(64) NOT NULL COMMENT \"Updated \\\"doc\\\" — v2\";",
				"MODIFY COLUMN author VARCHAR(64) COMMENT \"\";",
				"MODIFY COLUMN body VARCHAR(256) COMMENT \"Added doc\";",
				"MODIFY COLUMN category VARCHAR(64) COMMENT \"Widened cat\";",
				"ADD COLUMN summary VARCHAR(128) COMMENT \"Short summary\";",
			}
		}
		for _, want := range wants {
			if !strings.Contains(joined, want) {
				t.Errorf("%s AlterTableSQL missing %q in:\n%s", eng.name, want, joined)
			}
		}
	}

	// Table-level comment add / update / clear parity across AlterTableSQL and SchemaMigrationSQL.
	tblCommentCases := []struct {
		name          string
		beforeComment string
		afterComment  string
		wantDoris     string
		wantSR        string
		wantIce       string
	}{
		{
			name:          "add",
			beforeComment: "",
			afterComment:  "Table \"desc\"",
			wantDoris:     "ALTER TABLE internal.tenant_acme.patient_notes MODIFY COMMENT \"Table \\\"desc\\\"\";",
			wantSR:        "ALTER TABLE internal.tenant_acme.patient_notes COMMENT = \"Table \\\"desc\\\"\";",
			wantIce:       "ALTER TABLE iceberg.tenant_acme.patient_notes SET (\"comment\" = \"Table \\\"desc\\\"\");",
		},
		{
			name:          "update",
			beforeComment: "Old",
			afterComment:  "New",
			wantDoris:     "ALTER TABLE internal.tenant_acme.patient_notes MODIFY COMMENT \"New\";",
			wantSR:        "ALTER TABLE internal.tenant_acme.patient_notes COMMENT = \"New\";",
			wantIce:       "ALTER TABLE iceberg.tenant_acme.patient_notes SET (\"comment\" = \"New\");",
		},
		{
			name:          "clear",
			beforeComment: "Old",
			afterComment:  "",
			wantDoris:     "ALTER TABLE internal.tenant_acme.patient_notes MODIFY COMMENT \"\";",
			wantSR:        "ALTER TABLE internal.tenant_acme.patient_notes COMMENT = \"\";",
			wantIce:       "ALTER TABLE iceberg.tenant_acme.patient_notes SET (\"comment\" = \"\");",
		},
	}
	for _, tc := range tblCommentCases {
		b := baseAlter
		a := baseAlter
		b.Comment = tc.beforeComment
		a.Comment = tc.afterComment
		rb := toRuntimeDesc(b)
		ra := toRuntimeDesc(a)

		for _, eng := range []struct {
			name     string
			want     string
			plugAlt  func(genpkg.DorisTableDescriptor, genpkg.DorisTableDescriptor, string) ([]string, error)
			rtAlt    func(DorisTableDescriptor, DorisTableDescriptor, string) ([]string, error)
			plugMigr func([]genpkg.DorisTableDescriptor, []genpkg.DorisTableDescriptor, string) ([]string, error)
			rtMigr   func([]DorisTableDescriptor, []DorisTableDescriptor, string) ([]string, error)
		}{
			{
				name:    "doris",
				want:    tc.wantDoris,
				plugAlt: genpkg.BuildDorisAlterTableSQL,
				rtAlt:   BuildDorisAlterTableSQL,
				plugMigr: func(before, after []genpkg.DorisTableDescriptor, slug string) ([]string, error) {
					return genpkg.BuildDorisSchemaMigrationSQL(before, after, slug, 4)
				},
				rtMigr: func(before, after []DorisTableDescriptor, slug string) ([]string, error) {
					return BuildDorisSchemaMigrationSQL(before, after, slug, 4)
				},
			},
			{
				name:    "starrocks",
				want:    tc.wantSR,
				plugAlt: genpkg.BuildStarRocksAlterTableSQL,
				rtAlt:   BuildStarRocksAlterTableSQL,
				plugMigr: func(before, after []genpkg.DorisTableDescriptor, slug string) ([]string, error) {
					return genpkg.BuildStarRocksSchemaMigrationSQL(before, after, slug, 4)
				},
				rtMigr: func(before, after []DorisTableDescriptor, slug string) ([]string, error) {
					return BuildStarRocksSchemaMigrationSQL(before, after, slug, 4)
				},
			},
			{
				name:     "iceberg",
				want:     tc.wantIce,
				plugAlt:  genpkg.BuildIcebergAlterTableSQL,
				rtAlt:    BuildIcebergAlterTableSQL,
				plugMigr: genpkg.BuildIcebergSchemaMigrationSQL,
				rtMigr:   BuildIcebergSchemaMigrationSQL,
			},
		} {
			pAlt, pAltErr := eng.plugAlt(b, a, "acme")
			rAlt, rAltErr := eng.rtAlt(rb, ra, "acme")
			if pAltErr != nil || rAltErr != nil {
				t.Fatalf("%s/%s AlterTableSQL unexpected error: plugin=%v runtime=%v", eng.name, tc.name, pAltErr, rAltErr)
			}
			if !reflect.DeepEqual(pAlt, rAlt) {
				t.Errorf("%s/%s AlterTableSQL parity mismatch:\nplugin=%v\nruntime=%v", eng.name, tc.name, pAlt, rAlt)
			}
			if wantSlice := []string{eng.want}; !reflect.DeepEqual(pAlt, wantSlice) {
				t.Errorf("%s/%s AlterTableSQL = %v, want %v", eng.name, tc.name, pAlt, wantSlice)
			}

			pMigr, pMigrErr := eng.plugMigr([]genpkg.DorisTableDescriptor{b}, []genpkg.DorisTableDescriptor{a}, "acme")
			rMigr, rMigrErr := eng.rtMigr([]DorisTableDescriptor{rb}, []DorisTableDescriptor{ra}, "acme")
			if pMigrErr != nil || rMigrErr != nil {
				t.Fatalf("%s/%s SchemaMigrationSQL unexpected error: plugin=%v runtime=%v", eng.name, tc.name, pMigrErr, rMigrErr)
			}
			if !reflect.DeepEqual(pMigr, rMigr) {
				t.Errorf("%s/%s SchemaMigrationSQL parity mismatch:\nplugin=%v\nruntime=%v", eng.name, tc.name, pMigr, rMigr)
			}
			if wantSlice := []string{eng.want}; !reflect.DeepEqual(pMigr, wantSlice) {
				t.Errorf("%s/%s SchemaMigrationSQL = %v, want %v", eng.name, tc.name, pMigr, wantSlice)
			}
		}
	}

	evolutionCases := []struct {
		before string
		after  string
		want   bool
	}{
		{"VARCHAR(32)", "VARCHAR(64)", true},
		{"VARCHAR(64)", "STRING", true},
		{"VARCHAR(64)", "TEXT", true},
		{"ARRAY<VARCHAR(64)>", "ARRAY<STRING>", true},
		{"TINYINT", "LARGEINT", true},
		{"SMALLINT", "LARGEINT", true},
		{"INT", "LARGEINT", true},
		{"BIGINT", "LARGEINT", true},
		{"LARGEINT", "BIGINT", false},
		{"DATE", "DATETIME", true},
		{"DATEV2", "DATETIMEV2(6)", true},
		{"DATETIME", "DATE", false},
		{"DATETIMEV2(6)", "DATEV2", false},
		{"DATETIME", "DATETIMEV2(6)", true},
		{"DATETIMEV2(6)", "DATETIME", false},
		{"DATETIMEV2(6)", "DATETIMEV2(3)", false},
		{"ARRAY<DATETIMEV2(6)>", "ARRAY<DATETIME>", false},
		{"DECIMALV3(10, 2)", "DECIMAL(18, 2)", true},
		{"DECIMALV3(10, 2)", "DECIMAL(8, 2)", false},
	}
	for _, ec := range evolutionCases {
		gotRT := IsSafeDorisTypeEvolution(ec.before, ec.after)
		gotPlugin := genpkg.IsSafeDorisTypeEvolution(ec.before, ec.after)
		if gotRT != gotPlugin {
			t.Errorf("IsSafeDorisTypeEvolution(%q, %q) runtime=%v != plugin=%v", ec.before, ec.after, gotRT, gotPlugin)
		}
		if gotRT != ec.want {
			t.Errorf("IsSafeDorisTypeEvolution(%q, %q) = %v, want %v", ec.before, ec.after, gotRT, ec.want)
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpPkgDir, "parity_test.go"), []byte(parityTestSrc), 0o644); err != nil {
		t.Fatalf("write parity_test.go: %v", err)
	}

	testCmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpPkgDir))
	testCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("compiled runtime parity go test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

func buildCandelaLLMSpansWire50201MsgOpts() *descriptorpb.MessageOptions {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, "llm_spans")
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, 5) // LAKEHOUSE_DATABASE_SCOPE_GLOBAL_PLATFORM
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, 4) // LAKEHOUSE_SYNC_TIER_INTERNAL_ONLY
	for _, uk := range []string{"span_date", "trace_id", "span_id"} {
		b = protowire.AppendTag(b, 4, protowire.BytesType)
		b = protowire.AppendString(b, uk)
	}
	b = protowire.AppendTag(b, 5, protowire.BytesType)
	b = protowire.AppendString(b, "span_date")
	b = protowire.AppendTag(b, 11, protowire.BytesType)
	b = protowire.AppendString(b, "trace_id")
	b = protowire.AppendTag(b, 16, protowire.BytesType)
	b = protowire.AppendString(b, "candela") // database_name = 16
	b = protowire.AppendTag(b, 17, protowire.VarintType)
	b = protowire.AppendVarint(b, 3) // buckets = 17
	b = protowire.AppendTag(b, 18, protowire.BytesType)
	b = protowire.AppendString(b, "DAY") // dynamic_partition_time_unit = 18
	negStart := int64(-365)
	b = protowire.AppendTag(b, 19, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(negStart)) // dynamic_partition_start = 19
	b = protowire.AppendTag(b, 20, protowire.VarintType)
	b = protowire.AppendVarint(b, 7) // dynamic_partition_end = 20
	b = protowire.AppendTag(b, 21, protowire.BytesType)
	b = protowire.AppendString(b, "p") // dynamic_partition_prefix = 21

	mo := &descriptorpb.MessageOptions{}
	mo.ProtoReflect().SetUnknown(buildWireExtension(legacyTableMetaExtensionNumber, b))
	return mo
}

func buildCandelaLLMSpansNative1307MsgOpts() *descriptorpb.MessageOptions {
	mo := &descriptorpb.MessageOptions{}
	proto.SetExtension(mo, proto2typepb.E_Message, &proto2typepb.MessageOptions{
		Table: &proto2typepb.TableOptions{
			TableName:                "llm_spans",
			DatabaseScope:            "LAKEHOUSE_DATABASE_SCOPE_GLOBAL_PLATFORM",
			SyncTier:                 "LAKEHOUSE_SYNC_TIER_INTERNAL_ONLY",
			UniqueKeyColumns:         []string{"span_date", "trace_id", "span_id"},
			PartitionByColumns:       []string{"span_date"},
			DistributedByColumn:      "trace_id",
			DatabaseName:             "candela",
			Buckets:                  3,
			DynamicPartitionTimeUnit: "DAY",
			DynamicPartitionStart:    -365,
			DynamicPartitionEnd:      7,
			DynamicPartitionPrefix:   "p",
		},
	})
	return mo
}

func buildCandelaLLMSpansFDP(useWire bool) *descriptorpb.FileDescriptorProto {
	colOpts := func(c DorisColumnMetaIR) *descriptorpb.FieldOptions {
		if useWire {
			fo := &descriptorpb.FieldOptions{}
			fo.ProtoReflect().SetUnknown(buildAzraColumnMetaWire(c))
			return fo
		}
		fo := &descriptorpb.FieldOptions{}
		col := &proto2typepb.ColumnOptions{
			DorisType:      c.DorisType,
			IcebergType:    c.IcebergType,
			InvertedIndex:  c.InvertedIndex,
			IsUniqueKey:    c.IsUniqueKey,
			IsPartitionKey: c.IsPartitionKey,
			ColumnName:     c.ColumnName,
		}
		if c.HasDefaultValue {
			col.DefaultValue = proto.String(c.DefaultValue)
		}
		proto.SetExtension(fo, proto2typepb.E_Field, &proto2typepb.FieldOptions{Column: col})
		return fo
	}

	var msgOpts *descriptorpb.MessageOptions
	if useWire {
		msgOpts = buildCandelaLLMSpansWire50201MsgOpts()
	} else {
		msgOpts = buildCandelaLLMSpansNative1307MsgOpts()
	}

	attrsMapEntry := &descriptorpb.DescriptorProto{
		Name:    proto.String("AttributesEntry"),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("key")},
			{Name: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("value")},
		},
	}

	return &descriptorpb.FileDescriptorProto{
		Syntax:     proto.String("proto3"),
		Name:       proto.String("llm_spans.proto"),
		Package:    proto.String("candela.telemetry.v1"),
		Dependency: []string{"google/type/date.proto", "google/protobuf/timestamp.proto"},
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/candela/telemetry/v1;telemetryv1"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:       proto.String("LlmSpanRecord"),
				Options:    msgOpts,
				NestedType: []*descriptorpb.DescriptorProto{attrsMapEntry},
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("started_date"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.type.Date"),
						JsonName: proto.String("startedDate"),
						Options: colOpts(DorisColumnMetaIR{
							ColumnName:     "span_date",
							DorisType:      "DATEV2",
							IsUniqueKey:    true,
							IsPartitionKey: true,
						}),
					},
					{
						Name:     proto.String("trace_id"),
						Number:   proto.Int32(2),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("traceId"),
						Options: colOpts(DorisColumnMetaIR{
							DorisType:   "VARCHAR(64)",
							IsUniqueKey: true,
						}),
					},
					{
						Name:     proto.String("span_id"),
						Number:   proto.Int32(3),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("spanId"),
						Options: colOpts(DorisColumnMetaIR{
							DorisType:   "VARCHAR(64)",
							IsUniqueKey: true,
						}),
					},
					{
						Name:     proto.String("org_slug"),
						Number:   proto.Int32(4),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("orgSlug"),
						Options: colOpts(DorisColumnMetaIR{
							ColumnName:    "tenant_slug",
							DorisType:     "VARCHAR(64)",
							InvertedIndex: true,
						}),
					},
					{
						Name:     proto.String("model_name"),
						Number:   proto.Int32(5),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("modelName"),
						Options: colOpts(DorisColumnMetaIR{
							DorisType:     "VARCHAR(128)",
							InvertedIndex: true,
						}),
					},
					{
						Name:     proto.String("attributes"),
						Number:   proto.Int32(6),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".candela.telemetry.v1.LlmSpanRecord.AttributesEntry"),
						JsonName: proto.String("attributes"),
						Options: colOpts(DorisColumnMetaIR{
							ColumnName: "span_attributes",
							DorisType:  "MAP<VARCHAR(64), VARCHAR(256)>",
						}),
					},
					{
						Name:     proto.String("started_at"),
						Number:   proto.Int32(7),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".google.protobuf.Timestamp"),
						JsonName: proto.String("startedAt"),
						Options: colOpts(DorisColumnMetaIR{
							DorisType: "DATETIMEV2(6)",
						}),
					},
				},
			},
		},
	}
}

func googleDateAndTimestampFDPs() []*descriptorpb.FileDescriptorProto {
	dateFDP := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("google/type/date.proto"),
		Package: proto.String("google.type"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("google.golang.org/genproto/googleapis/type/date;date"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Date"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("year"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), JsonName: proto.String("year")},
					{Name: proto.String("month"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), JsonName: proto.String("month")},
					{Name: proto.String("day"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), JsonName: proto.String("day")},
				},
			},
		},
	}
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
	return []*descriptorpb.FileDescriptorProto{dateFDP, tsFDP}
}

// TestGlobalPlatformDorisDDL_CandelaLLMSpans verifies end-to-end GLOBAL_PLATFORM + INTERNAL_ONLY
// DDL, HCL, and Go code generation for candela.llm_spans across both wire extension 50201/50200
// and native extension 1307, including daily dynamic partitioning, MAP<VARCHAR(64), VARCHAR(256)>,
// UNIQUE KEY, explicit buckets: 3, column_name overrides, and inverted indexes.
func TestGlobalPlatformDorisDDL_CandelaLLMSpans(t *testing.T) {
	deps := googleDateAndTimestampFDPs()
	var wireDorisSQL string
	for _, tc := range []struct {
		name    string
		useWire bool
	}{
		{name: "wire_50201_50200", useWire: true},
		{name: "native_1307", useWire: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fdp := buildCandelaLLMSpansFDP(tc.useWire)
			fds := &descriptorpb.FileDescriptorSet{File: append(append([]*descriptorpb.FileDescriptorProto{}, deps...), fdp)}
			gen := newPlugin(t, fds, []string{"llm_spans.proto"})
			if err := NewRunner().GenerateFile(gen, gen.Files[len(deps)], &Options{Lang: "go", Backend: "doris", DorisMode: "all"}); err != nil {
				t.Fatalf("GenerateFile failed: %v", err)
			}

			files := make(map[string]string)
			for _, gf := range gen.Response().File {
				files[filepath.Base(gf.GetName())] = gf.GetContent()
			}

			dorisSQL, ok := files["llm_spans_doris.sql"]
			if !ok {
				t.Fatalf("missing llm_spans_doris.sql; got %v", files)
			}
			if _, hasIceSQL := files["llm_spans_iceberg.sql"]; hasIceSQL {
				t.Errorf("INTERNAL_ONLY table must not emit llm_spans_iceberg.sql")
			}
			if _, hasIceHCL := files["llm_spans_iceberg.hcl"]; hasIceHCL {
				t.Errorf("INTERNAL_ONLY table must not emit llm_spans_iceberg.hcl")
			}

			if tc.useWire {
				wireDorisSQL = dorisSQL
			} else if wireDorisSQL != "" && dorisSQL != wireDorisSQL {
				t.Errorf("native 1307 vs wire 50201 DDL mismatch:\n--- wire ---\n%s\n--- native ---\n%s", wireDorisSQL, dorisSQL)
			}

			wantSnippets := []string{
				"CREATE TABLE IF NOT EXISTS internal.candela.llm_spans (",
				"span_date DATEV2 NOT NULL,",
				"trace_id VARCHAR(64) NOT NULL,",
				"span_id VARCHAR(64) NOT NULL,",
				"tenant_slug VARCHAR(64) NOT NULL,",
				"model_name VARCHAR(128) NOT NULL,",
				"span_attributes MAP<VARCHAR(64), VARCHAR(256)> NOT NULL,",
				"started_at DATETIMEV2(6),",
				"INDEX idx_llm_spans_tenant_slug (tenant_slug) USING INVERTED,",
				"INDEX idx_llm_spans_model_name (model_name) USING INVERTED",
				"UNIQUE KEY(span_date, trace_id, span_id)",
				"PARTITION BY RANGE(span_date) ()",
				"DISTRIBUTED BY HASH(trace_id) BUCKETS 3",
				`"compression" = "zstd"`,
				`"enable_unique_key_merge_on_write" = "true"`,
				`"dynamic_partition.enable" = "true"`,
				`"dynamic_partition.time_unit" = "DAY"`,
				`"dynamic_partition.start" = "-365"`,
				`"dynamic_partition.end" = "7"`,
				`"dynamic_partition.prefix" = "p"`,
				`"dynamic_partition.buckets" = "3"`,
			}
			for _, want := range wantSnippets {
				if !strings.Contains(dorisSQL, want) {
					t.Errorf("llm_spans_doris.sql missing %q:\n%s", want, dorisSQL)
				}
			}
			for _, forbidden := range []string{"tenant_${TENANT_SLUG}", "VARIANT", "JSONB", "BUCKETS AUTO"} {
				if strings.Contains(dorisSQL, forbidden) {
					t.Errorf("llm_spans_doris.sql unexpectedly contains %q:\n%s", forbidden, dorisSQL)
				}
			}

			dorisHCL := files["llm_spans_doris.hcl"]
			for _, wantHCL := range []string{
				"schema = schema.candela",
				`type = map<varchar(64), varchar(256)>`,
				"buckets = 3",
				"partition_by_range {",
				`"dynamic_partition.enable" = "true"`,
				`"dynamic_partition.time_unit" = "DAY"`,
				`"dynamic_partition.start" = "-365"`,
				`"dynamic_partition.end" = "7"`,
				`"dynamic_partition.prefix" = "p"`,
				`"dynamic_partition.buckets" = "3"`,
				`sync_tier = "INTERNAL_ONLY"`,
			} {
				if !strings.Contains(dorisHCL, wantHCL) {
					t.Errorf("llm_spans_doris.hcl missing %q:\n%s", wantHCL, dorisHCL)
				}
			}

			dorisGo := files["llm_spans_doris.type.go"]
			for _, wantGo := range []string{
				`DatabaseScope:            "GLOBAL_PLATFORM",`,
				`DatabaseName:             "candela",`,
				`Buckets:                  3,`,
				`DynamicPartitionTimeUnit: "DAY",`,
				`DynamicPartitionStart:    -365,`,
				`DynamicPartitionEnd:      7,`,
				`DynamicPartitionPrefix:   "p",`,
				`Attributes  DorisMap[string, string]`,
			} {
				if !strings.Contains(dorisGo, wantGo) {
					t.Errorf("llm_spans_doris.type.go missing %q", wantGo)
				}
			}
			t.Logf("Generated %s Doris DDL:\n%s", tc.name, dorisSQL)
		})
	}
}

// TestGlobalPlatformDorisDDL_ValidationAndEdgeCases verifies GLOBAL_PLATFORM defaults,
// Iceberg type mapping for MAP<VARCHAR(64), VARCHAR(256)>, multi-database isolation,
// and validation rejections for malformed options.
func TestGlobalPlatformDorisDDL_ValidationAndEdgeCases(t *testing.T) {
	// 1. CanonicalIcebergSpecType maps MAP<VARCHAR(64), VARCHAR(256)> -> MAP<STRING, STRING> (never VARIANT/JSONB).
	mapCol := DorisColumnDescriptor{ColumnName: "span_attributes", DorisType: "MAP<VARCHAR(64), VARCHAR(256)>"}
	if got := mapCol.CanonicalIcebergSpecType(); got != "MAP<STRING, STRING>" {
		t.Errorf("CanonicalIcebergSpecType = %q, want MAP<STRING, STRING>", got)
	}
	if got := dorisColumnIcebergDDLType("MAP<VARCHAR(64), VARCHAR(256)>", ""); got != "MAP<VARCHAR(64), VARCHAR(256)>" {
		t.Errorf("dorisColumnIcebergDDLType = %q, want MAP<VARCHAR(64), VARCHAR(256)>", got)
	}

	// 2. GLOBAL_PLATFORM with Buckets == 0 defaults to BUCKETS AUTO (and omits dynamic_partition.buckets = "AUTO").
	autoDesc := DorisTableDescriptor{
		TableName:                "llm_spans",
		DatabaseScope:            "GLOBAL_PLATFORM",
		DatabaseName:             "candela",
		SyncTier:                 "INTERNAL_ONLY",
		UniqueKeyColumns:         []string{"span_date", "span_id"},
		PartitionByColumns:       []string{"span_date"},
		DistributedByColumn:      "span_id",
		DynamicPartitionTimeUnit: "DAY",
		DynamicPartitionStart:    -30,
		DynamicPartitionEnd:      3,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "span_date", DorisType: "DATEV2", Nullable: false, IsUniqueKey: true, IsPartitionKey: true},
			{ColumnName: "span_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
		},
	}
	autoSQL := autoDesc.BuildDorisCreateTableSQL("", 0)
	if !strings.Contains(autoSQL, "DISTRIBUTED BY HASH(span_id) BUCKETS AUTO") {
		t.Errorf("expected BUCKETS AUTO when Buckets==0 on GLOBAL_PLATFORM:\n%s", autoSQL)
	}
	if !strings.Contains(autoSQL, `"dynamic_partition.prefix" = "p"`) {
		t.Errorf("expected default dynamic_partition.prefix = \"p\":\n%s", autoSQL)
	}
	if strings.Contains(autoSQL, `"dynamic_partition.buckets"`) {
		t.Errorf("expected dynamic_partition.buckets to be omitted when BUCKETS AUTO:\n%s", autoSQL)
	}

	// 3. GLOBAL_PLATFORM non-INTERNAL_ONLY emits Iceberg DDL under <catalog>.<database_name>.<table>.
	iceDesc := autoDesc
	iceDesc.SyncTier = "WHOLE_TABLE"
	iceDesc.IcebergCatalog = "azra_lake"
	iceDesc.Buckets = 3
	iceDesc.Columns = append(iceDesc.Columns, DorisColumnDescriptor{
		ColumnName: "attributes", DorisType: "MAP<VARCHAR(64), VARCHAR(256)>", Nullable: false,
	})
	iceSQL := iceDesc.BuildIcebergCreateTableSQL("")
	if !strings.Contains(iceSQL, "CREATE TABLE IF NOT EXISTS azra_lake.candela.llm_spans (") {
		t.Errorf("expected Iceberg DDL targeting azra_lake.candela.llm_spans:\n%s", iceSQL)
	}
	if !strings.Contains(iceSQL, "attributes MAP<VARCHAR(64), VARCHAR(256)> NOT NULL") {
		t.Errorf("expected Iceberg DDL to preserve MAP<VARCHAR(64), VARCHAR(256)>:\n%s", iceSQL)
	}

	// 4. Validation rejections.
	badCases := []struct {
		name string
		mod  func(*DorisTableDescriptor)
	}{
		{"empty_database_name_on_global_platform", func(d *DorisTableDescriptor) { d.DatabaseName = "" }},
		{"reserved_telemetry_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "telemetry" }},
		{"reserved_telemetry_upper_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "TELEMETRY" }},
		{"reserved_audit_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "audit" }},
		{"reserved_terminology_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "terminology" }},
		{"reserved_terminology_rag_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "terminology_rag" }},
		{"reserved_tenant_prefix_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "tenant_metrics" }},
		{"reserved_tenant_prefix_mixed_case_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "Tenant_Metrics" }},
		{"sql_injection_database_name", func(d *DorisTableDescriptor) { d.DatabaseName = "candela; DROP TABLE x" }},
		{"negative_buckets", func(d *DorisTableDescriptor) { d.Buckets = -1 }},
		{"invalid_dynamic_partition_time_unit", func(d *DorisTableDescriptor) { d.DynamicPartitionTimeUnit = "SECOND" }},
		{"invalid_dynamic_partition_prefix", func(d *DorisTableDescriptor) { d.DynamicPartitionPrefix = `p"; DROP` }},
		{"dynamic_partition_missing_partition_col", func(d *DorisTableDescriptor) {
			d.PartitionByColumns = nil
			d.Columns[0].IsPartitionKey = false
		}},
		{"dynamic_partition_col_not_in_unique_key", func(d *DorisTableDescriptor) {
			d.UniqueKeyColumns = []string{"span_id"}
			d.Columns[0].IsUniqueKey = false
		}},
	}
	for _, bc := range badCases {
		t.Run(bc.name, func(t *testing.T) {
			d := autoDesc
			d.Columns = append([]DorisColumnDescriptor(nil), autoDesc.Columns...)
			bc.mod(&d)
			if got := d.BuildDorisCreateTableSQL("", 0); got != "" {
				t.Errorf("expected empty DDL for %s, got:\n%s", bc.name, got)
			}
			if got := d.BuildDorisAtlasHCL("", 0); got != "" {
				t.Errorf("expected empty HCL for %s, got:\n%s", bc.name, got)
			}
		})
	}

	// 4b. ParseDorisAtlasHCL rejects reserved GLOBAL_PLATFORM schema like schema.audit.
	if _, err := ParseDorisAtlasHCL(`table "llm_spans" {
  schema = schema.audit
  column "span_id" {
    type = varchar(64)
    null = false
  }
}`); err == nil {
		t.Errorf("expected ParseDorisAtlasHCL to reject schema.audit on GLOBAL_PLATFORM")
	}

	// 5. Two GLOBAL_PLATFORM tables sharing table_name in different database_names do not collide
	// and round-trip cleanly through HCL while staying distinct.
	d1 := autoDesc
	d1.DatabaseName = "candela"
	d2 := autoDesc
	d2.DatabaseName = "billing"
	if dorisScopeTableIdentity(d1) == dorisScopeTableIdentity(d2) {
		t.Errorf("expected distinct dorisScopeTableIdentity across different GLOBAL_PLATFORM database_names")
	}
	if dorisTableEvolutionIdentity(d1) == dorisTableEvolutionIdentity(d2) {
		t.Errorf("expected distinct dorisTableEvolutionIdentity across different GLOBAL_PLATFORM database_names")
	}
	hcl1 := d1.BuildDorisAtlasHCL("", 0)
	hcl2 := d2.BuildDorisAtlasHCL("", 0)
	parsed1, err := ParseDorisAtlasHCL(hcl1)
	if err != nil || len(parsed1) != 1 {
		t.Fatalf("ParseDorisAtlasHCL(candela) failed: err=%v len=%d", err, len(parsed1))
	}
	parsed2, err := ParseDorisAtlasHCL(hcl2)
	if err != nil || len(parsed2) != 1 {
		t.Fatalf("ParseDorisAtlasHCL(billing) failed: err=%v len=%d", err, len(parsed2))
	}
	if parsed1[0].DatabaseScope != "GLOBAL_PLATFORM" || parsed1[0].DatabaseName != "candela" {
		t.Errorf("candela HCL round-trip lost scope/db: %+v", parsed1[0])
	}
	if parsed2[0].DatabaseScope != "GLOBAL_PLATFORM" || parsed2[0].DatabaseName != "billing" {
		t.Errorf("billing HCL round-trip lost scope/db: %+v", parsed2[0])
	}
	if dorisScopeTableIdentity(parsed1[0]) == dorisScopeTableIdentity(parsed2[0]) {
		t.Errorf("expected distinct dorisScopeTableIdentity after HCL round-trip")
	}
	if dorisTableEvolutionIdentity(parsed1[0]) == dorisTableEvolutionIdentity(parsed2[0]) {
		t.Errorf("expected distinct dorisTableEvolutionIdentity after HCL round-trip")
	}

	// 6. Explicit dynamic_partition.enable = "false" is preserved across HCL parse -> render and DDL.
	disabledHCL := `table "llm_spans" {
  schema = schema.candela
  column "span_date" {
    type = datev2
    null = false
  }
  column "span_id" {
    type = varchar(64)
    null = false
  }
  unique_key {
    columns = [column.span_date, column.span_id]
  }
  distributed_by_hash {
    columns = [column.span_id]
    buckets = "auto"
  }
  partition_by_range {
    columns = [column.span_date]
  }
  properties {
    compression = "zstd"
    enable_unique_key_merge_on_write = "true"
    "dynamic_partition.enable" = "false"
    "dynamic_partition.time_unit" = "DAY"
    "dynamic_partition.start" = "-30"
    "dynamic_partition.end" = "3"
    "dynamic_partition.prefix" = "p"
    sync_tier = "INTERNAL_ONLY"
  }
}`
	parsedDisabled, err := ParseDorisAtlasHCL(disabledHCL)
	if err != nil || len(parsedDisabled) != 1 {
		t.Fatalf("ParseDorisAtlasHCL(disabled) failed: err=%v len=%d", err, len(parsedDisabled))
	}
	if !parsedDisabled[0].DynamicPartitionDisabled {
		t.Fatalf("expected DynamicPartitionDisabled=true when dynamic_partition.enable=\"false\" with non-empty time_unit")
	}
	reRenderedHCL := parsedDisabled[0].BuildDorisAtlasHCL("", 0)
	if !strings.Contains(reRenderedHCL, `"dynamic_partition.enable" = "false"`) {
		t.Errorf("expected re-rendered HCL to preserve dynamic_partition.enable = \"false\":\n%s", reRenderedHCL)
	}
	if strings.Contains(reRenderedHCL, `"dynamic_partition.enable" = "true"`) {
		t.Errorf("unexpected dynamic_partition.enable = \"true\" in re-rendered HCL:\n%s", reRenderedHCL)
	}
	reRenderedDDL := parsedDisabled[0].BuildDorisCreateTableSQL("", 0)
	if !strings.Contains(reRenderedDDL, `"dynamic_partition.enable" = "false"`) {
		t.Errorf("expected re-rendered DDL to preserve dynamic_partition.enable = \"false\":\n%s", reRenderedDDL)
	}
	reRenderedSRHCL := parsedDisabled[0].BuildStarRocksAtlasHCL("", 0)
	if !strings.Contains(reRenderedSRHCL, `"dynamic_partition.enable" = "false"`) {
		t.Errorf("expected re-rendered StarRocks HCL to preserve dynamic_partition.enable = \"false\":\n%s", reRenderedSRHCL)
	}
}

// TestDorisMap_GeneratedCodeCompilesAndRoundTrips verifies that generated _doris.type.go code
// with DorisMap[string, string] compiles cleanly and round-trips Values/ScanRow/FromProto/ToProto.
func TestDorisMap_GeneratedCodeCompilesAndRoundTrips(t *testing.T) {
	deps := googleDateAndTimestampFDPs()
	fdp := buildCandelaLLMSpansFDP(false)
	fds := &descriptorpb.FileDescriptorSet{File: append(append([]*descriptorpb.FileDescriptorProto{}, deps...), fdp)}
	gen := newPlugin(t, fds, []string{"llm_spans.proto"})
	if err := NewRunner().GenerateFile(gen, gen.Files[len(deps)], &Options{Lang: "go", Backend: "doris", DorisMode: "go"}); err != nil {
		t.Fatalf("GenerateFile failed: %v", err)
	}

	var dorisGo string
	for _, gf := range gen.Response().File {
		if filepath.Base(gf.GetName()) == "llm_spans_doris.type.go" {
			dorisGo = gf.GetContent()
			break
		}
	}
	if dorisGo == "" {
		t.Fatal("missing llm_spans_doris.type.go")
	}
	// Strip external proto package import and qualify references locally for compilation test.
	dorisGo = strings.ReplaceAll(dorisGo, `telemetryv1 "example.com/candela/telemetry/v1"`, "")
	dorisGo = strings.ReplaceAll(dorisGo, `"example.com/candela/telemetry/v1"`, "")
	dorisGo = strings.ReplaceAll(dorisGo, "telemetryv1.", "")

	tmpDir, err := os.MkdirTemp(".", "doris_map_compile_test_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if err := os.WriteFile(filepath.Join(tmpDir, "llm_spans_doris.type.go"), []byte(dorisGo), 0o644); err != nil {
		t.Fatalf("write generated go: %v", err)
	}

	mockProtoAndTest := `package telemetryv1

import (
	"reflect"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type LlmSpanRecord struct {
	StartedDate *date.Date
	TraceId     string
	SpanId      string
	OrgSlug     string
	ModelName   string
	Attributes  map[string]string
	StartedAt   *timestamppb.Timestamp
}

func (m *LlmSpanRecord) GetStartedDate() *date.Date          { if m == nil { return nil }; return m.StartedDate }
func (m *LlmSpanRecord) GetTraceId() string                  { if m == nil { return "" }; return m.TraceId }
func (m *LlmSpanRecord) GetSpanId() string                   { if m == nil { return "" }; return m.SpanId }
func (m *LlmSpanRecord) GetOrgSlug() string                  { if m == nil { return "" }; return m.OrgSlug }
func (m *LlmSpanRecord) GetModelName() string                { if m == nil { return "" }; return m.ModelName }
func (m *LlmSpanRecord) GetAttributes() map[string]string    { if m == nil { return nil }; return m.Attributes }
func (m *LlmSpanRecord) GetStartedAt() *timestamppb.Timestamp { if m == nil { return nil }; return m.StartedAt }

func TestDorisMapRoundTrip(t *testing.T) {
	in := &LlmSpanRecord{
		StartedDate: &date.Date{Year: 2026, Month: 12, Day: 12},
		TraceId:     "tr-1",
		SpanId:      "sp-1",
		OrgSlug:     "acme",
		ModelName:   "gemini-2.5-pro",
		Attributes:  map[string]string{"provider": "google", "env": "prod"},
	}
	vals := LlmSpanRecordProtoValues(in)
	if len(vals) != 7 {
		t.Fatalf("expected 7 values, got %d", len(vals))
	}
	// Simulate driver returning JSON string for MAP column.
	dv, err := vals[5].(DorisMap[string, string]).Value()
	if err != nil {
		t.Fatalf("DorisMap.Value failed: %v", err)
	}
	vals[5] = dv

	out, err := ScanLlmSpanRecordProto(NewDorisValueScanner(vals))
	if err != nil {
		t.Fatalf("ScanLlmSpanRecordProto failed: %v", err)
	}
	if !reflect.DeepEqual(out.Attributes, in.Attributes) {
		t.Fatalf("Attributes mismatch: got %v, want %v", out.Attributes, in.Attributes)
	}
	if out.OrgSlug != in.OrgSlug || out.TraceId != in.TraceId || out.SpanId != in.SpanId {
		t.Fatalf("scalar round-trip mismatch: got %+v", out)
	}
}

func TestDorisMapScanEdgeCasesAndRuntimeHelpers(t *testing.T) {
	// 1. Doris server unquoted non-string keys: {1:"a", 2:"b"}
	var intMap DorisMap[int32, string]
	if err := intMap.Scan([]byte(` + "`" + `{1:"a", 2:"b"}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[int32, string].Scan unquoted keys failed: %v", err)
	}
	wantInt := DorisMap[int32, string]{1: "a", 2: "b"}
	if !reflect.DeepEqual(intMap, wantInt) {
		t.Fatalf("DorisMap[int32, string] mismatch: got %v, want %v", intMap, wantInt)
	}

	// 2. Unquoted bool keys & negative int64 keys & colons/commas/escaped quotes in values
	var boolMap DorisMap[bool, string]
	if err := boolMap.Scan([]byte(` + "`" + `{true:"x:1", false:"y,2"}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[bool, string].Scan failed: %v", err)
	}
	if !reflect.DeepEqual(boolMap, DorisMap[bool, string]{true: "x:1", false: "y,2"}) {
		t.Fatalf("DorisMap[bool, string] mismatch: got %v", boolMap)
	}

	var i64KeyMap DorisMap[int64, int64]
	if err := i64KeyMap.Scan([]byte(` + "`" + `{-5:100, 10:20}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[int64, int64].Scan failed: %v", err)
	}
	if !reflect.DeepEqual(i64KeyMap, DorisMap[int64, int64]{-5: 100, 10: 20}) {
		t.Fatalf("DorisMap[int64, int64] mismatch: got %v", i64KeyMap)
	}

	// 3. Reject JSON null values instead of coercing to zero values
	var strMap DorisMap[string, string]
	if err := strMap.Scan([]byte(` + "`" + `{"k":null}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[string, string].Scan({\"k\":null}) to return error")
	}
	var int64ValMap DorisMap[string, int64]
	if err := int64ValMap.Scan([]byte(` + "`" + `{"k":null}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[string, int64].Scan({\"k\":null}) to return error")
	}
	if err := intMap.Scan([]byte(` + "`" + `{1:null}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[int32, string].Scan({1:null}) to return error")
	}

	// 4. Preserve explicit empty string and explicit zero values
	if err := strMap.Scan([]byte(` + "`" + `{"k":""}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[string, string].Scan({\"k\":\"\"}) failed: %v", err)
	}
	if !reflect.DeepEqual(strMap, DorisMap[string, string]{"k": ""}) {
		t.Fatalf("DorisMap[string, string] empty value mismatch: got %v", strMap)
	}
	if err := int64ValMap.Scan([]byte(` + "`" + `{"k":0}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[string, int64].Scan({\"k\":0}) failed: %v", err)
	}
	if !reflect.DeepEqual(int64ValMap, DorisMap[string, int64]{"k": 0}) {
		t.Fatalf("DorisMap[string, int64] zero value mismatch: got %v", int64ValMap)
	}

	// 5. Generated runtime checks: reserved GLOBAL_PLATFORM name rejection, HCL dynamic_partition.enable=false,
	//    and dynamic_partition ALTER TABLE SET (...).
	badDesc := LlmSpanRecordDorisTable()
	badDesc.DatabaseName = "telemetry"
	if badDesc.BuildDorisCreateTableSQL("", 0) != "" {
		t.Fatal("expected generated runtime to reject GLOBAL_PLATFORM database_name=telemetry")
	}
	badDesc.DatabaseName = "tenant_metrics"
	if badDesc.BuildDorisCreateTableSQL("", 0) != "" {
		t.Fatal("expected generated runtime to reject GLOBAL_PLATFORM database_name=tenant_metrics")
	}

	before := LlmSpanRecordDorisTable()
	before.DynamicPartitionEnd = 3
	after := LlmSpanRecordDorisTable()
	after.DynamicPartitionEnd = 7
	stmts, err := before.BuildDorisAlterTableSQL(after, "")
	if err != nil {
		t.Fatalf("runtime BuildDorisAlterTableSQL failed: %v", err)
	}
	wantAlter := ` + "`" + `ALTER TABLE internal.candela.llm_spans SET ("dynamic_partition.end" = "7");` + "`" + `
	if len(stmts) != 1 || stmts[0] != wantAlter {
		t.Fatalf("runtime dynamic_partition alter mismatch: got %v, want [%s]", stmts, wantAlter)
	}

	hclDisabled := strings.ReplaceAll(before.BuildDorisAtlasHCL("", 0), ` + "`" + `"dynamic_partition.enable" = "true"` + "`" + `, ` + "`" + `"dynamic_partition.enable" = "false"` + "`" + `)
	parsedDisabled, err := ParseDorisAtlasHCL(hclDisabled)
	if err != nil || len(parsedDisabled) != 1 {
		t.Fatalf("runtime ParseDorisAtlasHCL(disabled) failed: err=%v len=%d", err, len(parsedDisabled))
	}
	if !parsedDisabled[0].DynamicPartitionDisabled {
		t.Fatal("expected runtime ParseDorisAtlasHCL to set DynamicPartitionDisabled=true")
	}
	if !strings.Contains(parsedDisabled[0].BuildDorisAtlasHCL("", 0), ` + "`" + `"dynamic_partition.enable" = "false"` + "`" + `) {
		t.Fatal("expected runtime BuildDorisAtlasHCL to preserve dynamic_partition.enable=false")
	}

	// 6. Duplicate map key rejection (both string keys and numeric keys).
	if err := strMap.Scan([]byte(` + "`" + `{"k":"first","k":"second"}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[string, string].Scan to reject duplicate string keys")
	}
	if err := intMap.Scan([]byte(` + "`" + `{1:"first", 1:"second"}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[int32, string].Scan to reject duplicate numeric keys")
	}
	if err := intMap.Scan([]byte(` + "`" + `{"01":"first","1":"second"}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[int32, string].Scan to reject duplicate canonical int32 keys")
	}

	// 7. Boolean map values accept 0/1 (Doris 4.0 MySQL text protocol) as well as true/false.
	var strBoolMap DorisMap[string, bool]
	if err := strBoolMap.Scan([]byte(` + "`" + `{"k":1,"m":0}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[string, bool].Scan({\"k\":1,\"m\":0}) failed: %v", err)
	}
	if !reflect.DeepEqual(strBoolMap, DorisMap[string, bool]{"k": true, "m": false}) {
		t.Fatalf("DorisMap[string, bool] numeric bool mismatch: got %v", strBoolMap)
	}
	if err := strBoolMap.Scan([]byte(` + "`" + `{"k":true,"m":false}` + "`" + `)); err != nil {
		t.Fatalf("DorisMap[string, bool].Scan({\"k\":true,\"m\":false}) failed: %v", err)
	}
	if !reflect.DeepEqual(strBoolMap, DorisMap[string, bool]{"k": true, "m": false}) {
		t.Fatalf("DorisMap[string, bool] bool literal mismatch: got %v", strBoolMap)
	}
	if err := strBoolMap.Scan([]byte(` + "`" + `{"k":2}` + "`" + `)); err == nil {
		t.Fatal("expected DorisMap[string, bool].Scan({\"k\":2}) to fail")
	}

	// 8. Control characters (e.g. \x01) in single-quoted Doris keys/values normalize to valid JSON.
	if err := strMap.Scan([]byte("{'k':'a\x01b'}")); err != nil {
		t.Fatalf("DorisMap[string, string].Scan single-quoted \\x01 value failed: %v", err)
	}
	if !reflect.DeepEqual(strMap, DorisMap[string, string]{"k": "a\x01b"}) {
		t.Fatalf("DorisMap[string, string] \\x01 value mismatch: got %v", strMap)
	}
	if err := strMap.Scan([]byte("{'k\x01':'v'}")); err != nil {
		t.Fatalf("DorisMap[string, string].Scan single-quoted \\x01 key failed: %v", err)
	}
	if !reflect.DeepEqual(strMap, DorisMap[string, string]{"k\x01": "v"}) {
		t.Fatalf("DorisMap[string, string] \\x01 key mismatch: got %v", strMap)
	}

	// 9. Runtime DynamicPartitionStart == 0 omitted, > 0 rejected, invalid enable rejected, reserved DB backtick-quoted.
	omittedStart := LlmSpanRecordDorisTable()
	omittedStart.DynamicPartitionStart = 0
	omittedSQL := omittedStart.BuildDorisCreateTableSQL("", 0)
	if strings.Contains(omittedSQL, "dynamic_partition.start") {
		t.Fatalf("expected runtime BuildDorisCreateTableSQL to omit dynamic_partition.start when 0:\n%s", omittedSQL)
	}
	omittedHCL := omittedStart.BuildDorisAtlasHCL("", 0)
	if strings.Contains(omittedHCL, "dynamic_partition.start") {
		t.Fatalf("expected runtime BuildDorisAtlasHCL to omit dynamic_partition.start when 0:\n%s", omittedHCL)
	}
	posStart := omittedStart
	posStart.DynamicPartitionStart = 5
	if posStart.BuildDorisCreateTableSQL("", 0) != "" {
		t.Fatal("expected runtime BuildDorisCreateTableSQL to reject DynamicPartitionStart > 0")
	}
	hclBadEnable := strings.ReplaceAll(before.BuildDorisAtlasHCL("", 0), ` + "`" + `"dynamic_partition.enable" = "true"` + "`" + `, ` + "`" + `"dynamic_partition.enable" = "flase"` + "`" + `)
	if _, err := ParseDorisAtlasHCL(hclBadEnable); err == nil {
		t.Fatal("expected runtime ParseDorisAtlasHCL to reject dynamic_partition.enable = \"flase\"")
	}
	reservedOrder := omittedStart
	reservedOrder.DatabaseName = "order"
	if got := reservedOrder.BuildDorisCreateTableSQL("", 0); !strings.Contains(got, "CREATE TABLE IF NOT EXISTS internal.` + "`order`" + `.llm_spans (") {
		t.Fatalf("expected runtime BuildDorisCreateTableSQL to backtick-quote reserved DB name:\n%s", got)
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "roundtrip_test.go"), []byte(mockProtoAndTest), 0o644); err != nil {
		t.Fatalf("write roundtrip_test.go: %v", err)
	}

	testCmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpDir))
	testCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("compiled DorisMap roundtrip test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}

func TestRound2CodeRabbitFixes_DorisDDLAndHCLAndCodegen(t *testing.T) {
	// 1. Omitted DynamicPartitionStart == 0 in DDL and HCL; rejected when > 0.
	base := DorisTableDescriptor{
		TableName:                "llm_spans",
		DatabaseScope:            "GLOBAL_PLATFORM",
		DatabaseName:             "candela",
		SyncTier:                 "INTERNAL_ONLY",
		UniqueKeyColumns:         []string{"span_date", "span_id"},
		PartitionByColumns:       []string{"span_date"},
		DistributedByColumn:      "span_id",
		DynamicPartitionTimeUnit: "DAY",
		DynamicPartitionStart:    0,
		DynamicPartitionEnd:      3,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "span_date", DorisType: "DATEV2", Nullable: false, IsUniqueKey: true, IsPartitionKey: true},
			{ColumnName: "span_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
		},
	}
	for label, rendered := range map[string]string{
		"DorisSQL":     base.BuildDorisCreateTableSQL("", 0),
		"StarRocksSQL": base.BuildStarRocksCreateTableSQL("", 0),
		"DorisHCL":     base.BuildDorisAtlasHCL("", 0),
		"StarRocksHCL": base.BuildStarRocksAtlasHCL("", 0),
	} {
		if rendered == "" {
			t.Fatalf("%s unexpectedly returned empty string", label)
		}
		if strings.Contains(rendered, "dynamic_partition.start") {
			t.Errorf("%s should omit dynamic_partition.start when DynamicPartitionStart == 0:\n%s", label, rendered)
		}
	}
	posStart := base
	posStart.DynamicPartitionStart = 1
	if posStart.BuildDorisCreateTableSQL("", 0) != "" || posStart.BuildStarRocksCreateTableSQL("", 0) != "" ||
		posStart.BuildDorisAtlasHCL("", 0) != "" || posStart.BuildStarRocksAtlasHCL("", 0) != "" {
		t.Errorf("expected positive DynamicPartitionStart to be rejected by DDL and HCL builders")
	}

	// 2. Non-date dynamic partition column (VARCHAR) is rejected in DDL and HCL.
	nonDateDyn := base
	nonDateDyn.Columns = []DorisColumnDescriptor{
		{ColumnName: "span_date", DorisType: "VARCHAR(32)", Nullable: false, IsUniqueKey: true, IsPartitionKey: true},
		{ColumnName: "span_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
	}
	if nonDateDyn.BuildDorisCreateTableSQL("", 0) != "" || nonDateDyn.BuildStarRocksCreateTableSQL("", 0) != "" ||
		nonDateDyn.BuildDorisAtlasHCL("", 0) != "" || nonDateDyn.BuildStarRocksAtlasHCL("", 0) != "" {
		t.Errorf("expected non-DATE/DATETIME dynamic partition column to be rejected")
	}

	// 3. Invalid dynamic_partition.enable = "flase" returns a parse error in ParseDorisAtlasHCL.
	badEnableHCL := strings.ReplaceAll(base.BuildDorisAtlasHCL("", 0), `"dynamic_partition.enable" = "true"`, `"dynamic_partition.enable" = "flase"`)
	if _, err := ParseDorisAtlasHCL(badEnableHCL); err == nil {
		t.Errorf("expected ParseDorisAtlasHCL to reject dynamic_partition.enable = \"flase\"")
	}

	// 4. Backtick-quote GLOBAL_PLATFORM reserved SQL keyword database names in DDL.
	reservedDB := base
	reservedDB.DatabaseName = "order"
	reservedDB.SyncTier = "WHOLE_TABLE"
	reservedDB.IcebergCatalog = "azra_lake"
	if got := reservedDB.BuildDorisCreateTableSQL("", 0); !strings.Contains(got, "CREATE TABLE IF NOT EXISTS internal.`order`.llm_spans (") {
		t.Errorf("expected Doris DDL to backtick-quote reserved DB name:\n%s", got)
	}
	if got := reservedDB.BuildStarRocksCreateTableSQL("", 0); !strings.Contains(got, "CREATE TABLE IF NOT EXISTS internal.`order`.llm_spans (") {
		t.Errorf("expected StarRocks DDL to backtick-quote reserved DB name:\n%s", got)
	}
	if got := reservedDB.BuildIcebergCreateTableSQL(""); !strings.Contains(got, "CREATE TABLE IF NOT EXISTS azra_lake.`order`.llm_spans (") {
		t.Errorf("expected Iceberg DDL to backtick-quote reserved DB name:\n%s", got)
	}

	// 5. Physical MAP<VARCHAR(64), VARCHAR(256)> preserved across Iceberg HCL import & migration.
	mapTbl := DorisTableDescriptor{
		TableName:        "llm_spans",
		DatabaseScope:    "GLOBAL_PLATFORM",
		DatabaseName:     "candela",
		SyncTier:         "WHOLE_TABLE",
		IcebergCatalog:   "azra_lake",
		UniqueKeyColumns: []string{"span_id"},
		Columns: []DorisColumnDescriptor{
			{ColumnName: "span_id", DorisType: "VARCHAR(64)", IcebergType: "STRING", Nullable: false, IsUniqueKey: true},
			{ColumnName: "attributes", DorisType: "MAP<VARCHAR(64), VARCHAR(256)>", IcebergType: "MAP<VARCHAR(64), VARCHAR(256)>", Nullable: false},
		},
	}
	iceHCL := mapTbl.BuildIcebergAtlasHCL("")
	parsedIce, err := ParseDorisAtlasHCL(iceHCL)
	if err != nil || len(parsedIce) != 1 {
		t.Fatalf("ParseDorisAtlasHCL(iceHCL) failed: err=%v len=%d", err, len(parsedIce))
	}
	if got := parsedIce[0].Columns[1].IcebergType; got != "MAP<VARCHAR(64), VARCHAR(256)>" {
		t.Errorf("parsed IcebergType for MAP column = %q, want MAP<VARCHAR(64), VARCHAR(256)>", got)
	}
	if reIceHCL := parsedIce[0].BuildIcebergAtlasHCL(""); reIceHCL != iceHCL {
		t.Errorf("BuildIcebergAtlasHCL not idempotent for MAP column:\n--- first ---\n%s\n--- second ---\n%s", iceHCL, reIceHCL)
	}
	if stmts, err := BuildIcebergAlterTableSQL(parsedIce[0], mapTbl, ""); err != nil || len(stmts) != 0 {
		t.Errorf("expected no-op Iceberg ALTER after HCL round-trip, got stmts=%v err=%v", stmts, err)
	}

	// 6. Proto codegen validations: SQL MAP vs proto map mismatch, non-date dynamic partition, positive start, and DorisMap gating.
	deps := googleDateAndTimestampFDPs()

	// 6a. DorisMap emission gated: lakehouse.proto (no map columns) must NOT emit DorisMap.
	lakeFDS := buildFileDescriptorSet(t)
	lakeGen := newPlugin(t, lakeFDS, []string{"lakehouse.proto"})
	for _, f := range lakeGen.Files {
		if f.Generate {
			if err := NewRunner().GenerateFile(lakeGen, f, &Options{Lang: "go", Backend: "doris", DorisMode: "go"}); err != nil {
				t.Fatalf("lakehouse GenerateFile failed: %v", err)
			}
		}
	}
	for _, gf := range lakeGen.Response().File {
		if strings.Contains(gf.GetContent(), "type DorisMap[") {
			t.Errorf("expected %s (no map columns) not to emit DorisMap", gf.GetName())
		}
	}

	// 6b. SQL MAP<VARCHAR(64), VARCHAR(256)> on map<string, int32> must fail codegen.
	makeMapMismatchFDP := func(valType descriptorpb.FieldDescriptorProto_Type, keyType descriptorpb.FieldDescriptorProto_Type, dorisType, iceType string) *descriptorpb.FileDescriptorProto {
		entry := &descriptorpb.DescriptorProto{
			Name:    proto.String("AttrsEntry"),
			Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
			Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: keyType.Enum(), JsonName: proto.String("key")},
				{Name: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: valType.Enum(), JsonName: proto.String("value")},
			},
		}
		fo := &descriptorpb.FieldOptions{}
		proto.SetExtension(fo, proto2typepb.E_Field, &proto2typepb.FieldOptions{
			Column: &proto2typepb.ColumnOptions{DorisType: dorisType, IcebergType: iceType},
		})
		mo := &descriptorpb.MessageOptions{}
		proto.SetExtension(mo, proto2typepb.E_Message, &proto2typepb.MessageOptions{
			Table: &proto2typepb.TableOptions{
				TableName:        "map_test",
				DatabaseScope:    "GLOBAL_PLATFORM",
				DatabaseName:     "candela",
				SyncTier:         "INTERNAL_ONLY",
				UniqueKeyColumns: []string{"id"},
			},
		})
		idFO := &descriptorpb.FieldOptions{}
		proto.SetExtension(idFO, proto2typepb.E_Field, &proto2typepb.FieldOptions{
			Column: &proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IsUniqueKey: true},
		})
		return &descriptorpb.FileDescriptorProto{
			Syntax:  proto.String("proto3"),
			Name:    proto.String("map_mismatch.proto"),
			Package: proto.String("test.mapmismatch.v1"),
			Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.com/mm/v1;mmv1")},
			MessageType: []*descriptorpb.DescriptorProto{
				{
					Name:       proto.String("MapMismatch"),
					Options:    mo,
					NestedType: []*descriptorpb.DescriptorProto{entry},
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("id"), Options: idFO},
						{Name: proto.String("attrs"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.mapmismatch.v1.MapMismatch.AttrsEntry"), JsonName: proto.String("attrs"), Options: fo},
					},
				},
			},
		}
	}

	mismatchCases := []struct {
		name      string
		keyType   descriptorpb.FieldDescriptorProto_Type
		valType   descriptorpb.FieldDescriptorProto_Type
		dorisType string
		iceType   string
		wantErr   bool
	}{
		{"string_int32_annotated_varchar_varchar", descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_INT32, "MAP<VARCHAR(64), VARCHAR(256)>", "", true},
		{"int32_string_annotated_varchar_varchar", descriptorpb.FieldDescriptorProto_TYPE_INT32, descriptorpb.FieldDescriptorProto_TYPE_STRING, "MAP<VARCHAR(64), VARCHAR(256)>", "", true},
		{"string_int32_iceberg_string_string", descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_INT32, "", "MAP<STRING, STRING>", true},
		{"string_int32_annotated_varchar_int", descriptorpb.FieldDescriptorProto_TYPE_STRING, descriptorpb.FieldDescriptorProto_TYPE_INT32, "MAP<VARCHAR(64), INT>", "", false},
	}
	for _, mc := range mismatchCases {
		t.Run(mc.name, func(t *testing.T) {
			fdp := makeMapMismatchFDP(mc.valType, mc.keyType, mc.dorisType, mc.iceType)
			g := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}, []string{"map_mismatch.proto"})
			err := NewRunner().GenerateFile(g, g.Files[0], &Options{Lang: "go", Backend: "doris", DorisMode: "go"})
			if mc.wantErr && err == nil {
				t.Fatalf("expected error for %s, got nil", mc.name)
			}
			if !mc.wantErr && err != nil {
				t.Fatalf("expected nil error for %s, got %v", mc.name, err)
			}
		})
	}

	// 6c. Proto codegen rejects non-date dynamic partition column and positive dynamic_partition_start.
	badDynFDP := buildCandelaLLMSpansFDP(false)
	badDynFDP.MessageType[0].Field[0].Type = descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()
	badDynFDP.MessageType[0].Field[0].TypeName = nil
	foStr := &descriptorpb.FieldOptions{}
	proto.SetExtension(foStr, proto2typepb.E_Field, &proto2typepb.FieldOptions{
		Column: &proto2typepb.ColumnOptions{ColumnName: "span_date", DorisType: "VARCHAR(32)", IsUniqueKey: true, IsPartitionKey: true},
	})
	badDynFDP.MessageType[0].Field[0].Options = foStr
	badDynGen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: append(append([]*descriptorpb.FileDescriptorProto{}, deps...), badDynFDP)}, []string{"llm_spans.proto"})
	if err := NewRunner().GenerateFile(badDynGen, badDynGen.Files[len(deps)], &Options{Lang: "go", Backend: "doris", DorisMode: "go"}); err == nil {
		t.Errorf("expected codegen error for dynamic_partition_time_unit on VARCHAR(32) partition column")
	}

	posStartFDP := buildCandelaLLMSpansFDP(false)
	moPos := &descriptorpb.MessageOptions{}
	proto.SetExtension(moPos, proto2typepb.E_Message, &proto2typepb.MessageOptions{
		Table: &proto2typepb.TableOptions{
			TableName:                "llm_spans",
			DatabaseScope:            "GLOBAL_PLATFORM",
			DatabaseName:             "candela",
			SyncTier:                 "INTERNAL_ONLY",
			UniqueKeyColumns:         []string{"span_date", "trace_id", "span_id"},
			PartitionByColumns:       []string{"span_date"},
			DynamicPartitionTimeUnit: "DAY",
			DynamicPartitionStart:    5,
		},
	})
	posStartFDP.MessageType[0].Options = moPos
	posStartGen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: append(append([]*descriptorpb.FileDescriptorProto{}, deps...), posStartFDP)}, []string{"llm_spans.proto"})
	if err := NewRunner().GenerateFile(posStartGen, posStartGen.Files[len(deps)], &Options{Lang: "go", Backend: "doris", DorisMode: "go"}); err == nil {
		t.Errorf("expected codegen error for positive dynamic_partition_start")
	}
}

func buildCatalogMetadataWire50201MsgOpts() *descriptorpb.MessageOptions {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, "clinical_encounters")
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, 5) // GLOBAL_PLATFORM
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, 1) // WHOLE_TABLE
	for _, uk := range []string{"tenant_id", "encounter_id"} {
		b = protowire.AppendTag(b, 4, protowire.BytesType)
		b = protowire.AppendString(b, uk)
	}
	b = protowire.AppendTag(b, 16, protowire.BytesType)
	b = protowire.AppendString(b, "analytics")
	b = protowire.AppendTag(b, 17, protowire.VarintType)
	b = protowire.AppendVarint(b, 6)
	b = protowire.AppendTag(b, 30, protowire.BytesType)
	b = protowire.AppendString(b, "clinical")
	for _, tag := range []string{"compliance:hipaa", "tier:silver"} {
		b = protowire.AppendTag(b, 31, protowire.BytesType)
		b = protowire.AppendString(b, tag)
	}
	b = protowire.AppendTag(b, 32, protowire.BytesType)
	b = protowire.AppendString(b, "patient_id -> patients.patient_id [N:1] [entity=patient]")

	mo := &descriptorpb.MessageOptions{}
	mo.ProtoReflect().SetUnknown(buildWireExtension(legacyTableMetaExtensionNumber, b))
	return mo
}

func buildCatalogMetadataWire50200ColOpts(dorisType, iceType string, isUK bool, classNum, rlsNum uint64, tags []string, sr *DorisSemanticRef) *descriptorpb.FieldOptions {
	var b []byte
	if dorisType != "" {
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, dorisType)
	}
	if iceType != "" {
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendString(b, iceType)
	}
	if isUK {
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	if classNum != 0 {
		b = protowire.AppendTag(b, 30, protowire.VarintType)
		b = protowire.AppendVarint(b, classNum)
	}
	if rlsNum != 0 {
		b = protowire.AppendTag(b, 31, protowire.VarintType)
		b = protowire.AppendVarint(b, rlsNum)
	}
	for _, tag := range tags {
		b = protowire.AppendTag(b, 32, protowire.BytesType)
		b = protowire.AppendString(b, tag)
	}
	if sr != nil {
		var sb []byte
		if sr.TargetTable != "" {
			sb = protowire.AppendTag(sb, 1, protowire.BytesType)
			sb = protowire.AppendString(sb, sr.TargetTable)
		}
		if sr.TargetColumn != "" {
			sb = protowire.AppendTag(sb, 2, protowire.BytesType)
			sb = protowire.AppendString(sb, sr.TargetColumn)
		}
		if sr.Cardinality != "" {
			sb = protowire.AppendTag(sb, 3, protowire.BytesType)
			sb = protowire.AppendString(sb, sr.Cardinality)
		}
		if sr.Entity != "" {
			sb = protowire.AppendTag(sb, 4, protowire.BytesType)
			sb = protowire.AppendString(sb, sr.Entity)
		}
		b = protowire.AppendTag(b, 33, protowire.BytesType)
		b = protowire.AppendBytes(b, sb)
	}
	fo := &descriptorpb.FieldOptions{}
	fo.ProtoReflect().SetUnknown(buildWireExtension(legacyColumnMetaExtensionNumber, b))
	return fo
}

func buildCatalogMetadataFDP(useWire bool) *descriptorpb.FileDescriptorProto {
	var msgOpts *descriptorpb.MessageOptions
	var tenantFO, encFO, patFO, hydratedFO, inlineFO, nestedFO *descriptorpb.FieldOptions
	sr := &DorisSemanticRef{TargetTable: "patients", TargetColumn: "patient_id", Cardinality: "N:1", Entity: "patient"}
	if useWire {
		msgOpts = buildCatalogMetadataWire50201MsgOpts()
		tenantFO = buildCatalogMetadataWire50200ColOpts("VARCHAR(64)", "STRING", true, 2, 1, nil, nil)
		encFO = buildCatalogMetadataWire50200ColOpts("VARCHAR(64)", "STRING", true, 3, 0, nil, nil)
		patFO = buildCatalogMetadataWire50200ColOpts("VARCHAR(64)", "STRING", false, 5, 0, []string{"phi:mrn"}, sr)
		hydratedFO = buildCatalogMetadataWire50200ColOpts("", "", false, 4, 0, []string{"derived"}, nil)
		var ib []byte
		ib = protowire.AppendTag(ib, 6, protowire.VarintType)
		ib = protowire.AppendVarint(ib, 1) // inline_nested = true
		inlineFO = &descriptorpb.FieldOptions{}
		inlineFO.ProtoReflect().SetUnknown(buildWireExtension(legacyColumnMetaExtensionNumber, ib))
		nestedFO = buildCatalogMetadataWire50200ColOpts("VARCHAR(32)", "STRING", false, 1, 0, nil, nil)
	} else {
		msgOpts = &descriptorpb.MessageOptions{}
		proto.SetExtension(msgOpts, proto2typepb.E_Message, &proto2typepb.MessageOptions{
			Table: &proto2typepb.TableOptions{
				TableName:         "clinical_encounters",
				DatabaseScope:     "GLOBAL_PLATFORM",
				DatabaseName:      "analytics",
				SyncTier:          "WHOLE_TABLE",
				UniqueKeyColumns:  []string{"tenant_id", "encounter_id"},
				Buckets:           6,
				Domain:            "clinical",
				Tags:              []string{"compliance:hipaa", "tier:silver"},
				SemanticRelations: []string{"patient_id -> patients.patient_id [N:1] [entity=patient]"},
			},
		})
		makeFO := func(col *proto2typepb.ColumnOptions) *descriptorpb.FieldOptions {
			fo := &descriptorpb.FieldOptions{}
			proto.SetExtension(fo, proto2typepb.E_Field, &proto2typepb.FieldOptions{Column: col})
			return fo
		}
		tenantFO = makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IcebergType: "STRING", IsUniqueKey: true, Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_INTERNAL, RlsDimension: proto2typepb.RlsDimension_RLS_DIMENSION_TENANT_ID})
		encFO = makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(64)", IcebergType: "STRING", IsUniqueKey: true, Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_CONFIDENTIAL})
		patFO = makeFO(&proto2typepb.ColumnOptions{
			DorisType:      "VARCHAR(64)",
			IcebergType:    "STRING",
			Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_PHI,
			Tags:           []string{"phi:mrn"},
			SemanticRef:    &proto2typepb.SemanticRef{TargetTable: "patients", TargetColumn: "patient_id", Cardinality: "N:1", Entity: "patient"},
		})
		hydratedFO = makeFO(&proto2typepb.ColumnOptions{Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_PII, Tags: []string{"derived"}})
		inlineFO = makeFO(&proto2typepb.ColumnOptions{InlineNested: true})
		nestedFO = makeFO(&proto2typepb.ColumnOptions{DorisType: "VARCHAR(32)", IcebergType: "STRING", Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_PUBLIC})
	}

	pgOnlyMO := &descriptorpb.MessageOptions{}
	proto.SetExtension(pgOnlyMO, proto2typepb.E_Message, &proto2typepb.MessageOptions{
		Table: &proto2typepb.TableOptions{
			Domain:            "billing",
			Tags:              []string{"pg-only"},
			SemanticRelations: []string{"account_id -> accounts.id [N:1]"},
		},
	})
	pgOnlyFO := &descriptorpb.FieldOptions{}
	proto.SetExtension(pgOnlyFO, proto2typepb.E_Field, &proto2typepb.FieldOptions{
		Column: &proto2typepb.ColumnOptions{
			Classification: proto2typepb.DataClassification_DATA_CLASSIFICATION_INTERNAL,
			RlsDimension:   proto2typepb.RlsDimension_RLS_DIMENSION_TENANT_ID,
			Tags:           []string{"pg-col"},
			SemanticRef:    &proto2typepb.SemanticRef{TargetTable: "accounts", TargetColumn: "id"},
		},
	})

	return &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("clinical_encounters.proto"),
		Package: proto.String("test.catalog.v1"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/catalog/v1;catalogv1"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("EncounterSource"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("source_code"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("sourceCode"), Options: nestedFO},
				},
			},
			{
				Name:    proto.String("ClinicalEncounter"),
				Options: msgOpts,
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("tenant_id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("tenantId"), Options: tenantFO},
					{Name: proto.String("encounter_id"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("encounterId"), Options: encFO},
					{Name: proto.String("patient_id"), Number: proto.Int32(3), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("patientId"), Options: patFO},
					{Name: proto.String("display_summary"), Number: proto.Int32(4), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("displaySummary"), Options: hydratedFO},
					{Name: proto.String("source"), Number: proto.Int32(5), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.catalog.v1.EncounterSource"), JsonName: proto.String("source"), Options: inlineFO},
				},
			},
			{
				Name:    proto.String("PostgresOnlyRecord"),
				Options: pgOnlyMO,
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("account_id"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), JsonName: proto.String("accountId"), Options: pgOnlyFO},
				},
			},
		},
		SourceCodeInfo: &descriptorpb.SourceCodeInfo{
			Location: []*descriptorpb.SourceCodeInfo_Location{
				{Path: []int32{4, 0, 2, 0}, Span: []int32{1, 0, 1}, LeadingComments: proto.String(" Originating \"EHR\" source code.\n")},
				{Path: []int32{4, 1}, Span: []int32{2, 0, 1}, LeadingComments: proto.String(" Clinical encounter fact table.\n Includes */ guard.\n")},
				{Path: []int32{4, 1, 2, 0}, Span: []int32{3, 0, 1}, LeadingComments: proto.String(" Owning tenant identifier.\n")},
				{Path: []int32{4, 1, 2, 2}, Span: []int32{4, 0, 1}, LeadingComments: proto.String(" Canonical \"patient\" key — PHI.\n")},
			},
		},
	}
}

func TestCatalogMetadataAndProtoComments_Native1307AndWire50200_50201(t *testing.T) {
	nativeFDP := buildCatalogMetadataFDP(false)
	wireFDP := buildCatalogMetadataFDP(true)

	nativeGen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{nativeFDP}}, []string{"clinical_encounters.proto"})
	wireGen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{wireFDP}}, []string{"clinical_encounters.proto"})

	nativeTables, err := buildDorisTablesForFile(nativeGen.Files[0], &Options{Lang: "go", Backend: "doris"})
	if err != nil {
		t.Fatalf("native buildDorisTablesForFile: %v", err)
	}
	wireTables, err := buildDorisTablesForFile(wireGen.Files[0], &Options{Lang: "go", Backend: "doris"})
	if err != nil {
		t.Fatalf("wire buildDorisTablesForFile: %v", err)
	}

	// Isolation: PostgresOnlyRecord must NOT be treated as a Doris table.
	if len(nativeTables) != 1 || len(wireTables) != 1 {
		t.Fatalf("expected exactly 1 Doris table (excluding PostgresOnlyRecord), got native=%d wire=%d", len(nativeTables), len(wireTables))
	}
	nt := nativeTables[0].Descriptor
	wt := wireTables[0].Descriptor

	// Isolation: display_summary (only classification + tags, no doris_type/iceberg_type) must be skipped.
	if len(nt.Columns) != 4 || len(wt.Columns) != 4 {
		t.Fatalf("expected 4 physical columns (skipping hydrated display_summary), got native=%d wire=%d", len(nt.Columns), len(wt.Columns))
	}

	if nt.Comment != "Clinical encounter fact table. Includes * / guard." {
		t.Errorf("unexpected table Comment: %q", nt.Comment)
	}
	if nt.Domain != "clinical" || wt.Domain != "clinical" {
		t.Errorf("domain mismatch: native=%q wire=%q", nt.Domain, wt.Domain)
	}
	if strings.Join(nt.Tags, ",") != "compliance:hipaa,tier:silver" || strings.Join(wt.Tags, ",") != "compliance:hipaa,tier:silver" {
		t.Errorf("table tags mismatch: native=%v wire=%v", nt.Tags, wt.Tags)
	}
	if strings.Join(nt.SemanticRelations, ",") != strings.Join(wt.SemanticRelations, ",") {
		t.Errorf("semantic_relations mismatch: native=%v wire=%v", nt.SemanticRelations, wt.SemanticRelations)
	}

	// Check inline_nested leaf comment propagated.
	if nt.Columns[3].ColumnName != "source_code" || nt.Columns[3].Comment != `Originating "EHR" source code.` {
		t.Errorf("inline_nested leaf comment mismatch: %+v", nt.Columns[3])
	}

	// Check DDL and HCL parity between native 1307 and wire 50200/50201.
	for _, pair := range []struct {
		name string
		n, w string
	}{
		{"doris_sql", nt.BuildDorisCreateTableSQL("", 0), wt.BuildDorisCreateTableSQL("", 0)},
		{"starrocks_sql", nt.BuildStarRocksCreateTableSQL("", 0), wt.BuildStarRocksCreateTableSQL("", 0)},
		{"iceberg_sql", nt.BuildIcebergCreateTableSQL(""), wt.BuildIcebergCreateTableSQL("")},
		{"doris_hcl", nt.BuildDorisAtlasHCL("", 0), wt.BuildDorisAtlasHCL("", 0)},
		{"starrocks_hcl", nt.BuildStarRocksAtlasHCL("", 0), wt.BuildStarRocksAtlasHCL("", 0)},
		{"iceberg_hcl", nt.BuildIcebergAtlasHCL(""), wt.BuildIcebergAtlasHCL("")},
	} {
		if pair.n == "" || pair.n != pair.w {
			t.Errorf("%s mismatch or empty:\n--- native ---\n%s\n--- wire ---\n%s", pair.name, pair.n, pair.w)
		}
		if strings.HasSuffix(pair.name, "_sql") && !strings.Contains(pair.n, `COMMENT "Clinical encounter fact table. Includes * / guard."`) {
			t.Errorf("%s missing table COMMENT:\n%s", pair.name, pair.n)
		}
		if strings.HasSuffix(pair.name, "_hcl") {
			if !strings.Contains(pair.n, `  comment = "Clinical encounter fact table. Includes * / guard."`) {
				t.Errorf("%s missing table comment:\n%s", pair.name, pair.n)
			}
			for _, forbidden := range []string{"domain =", "classification =", "rls_dimension =", "semantic_ref =", "semantic_relations ="} {
				if strings.Contains(pair.n, forbidden) {
					t.Errorf("%s must not emit unsupported Atlas HCL attribute %q:\n%s", pair.name, forbidden, pair.n)
				}
			}
		}
	}

	// Codegen + compile + execute generated *_doris.type.go descriptor.
	if err := NewRunner().GenerateFile(nativeGen, nativeGen.Files[0], &Options{Lang: "go", Backend: "doris", DorisMode: "go"}); err != nil {
		t.Fatalf("GenerateFile: %v", err)
	}
	var genSrc string
	for _, gf := range nativeGen.Response().File {
		if strings.HasSuffix(gf.GetName(), "_doris.type.go") {
			genSrc = gf.GetContent()
			break
		}
	}
	if genSrc == "" {
		t.Fatal("expected generated _doris.type.go")
	}
	tmpDir, err := os.MkdirTemp(".", "catalog_meta_test_*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	if err := os.WriteFile(filepath.Join(tmpDir, "clinical_encounters_doris.type.go"), []byte(genSrc), 0o644); err != nil {
		t.Fatalf("write generated go: %v", err)
	}
	rtTest := `package catalogv1

import (
	"reflect"
	"testing"
)

type EncounterSource struct {
	SourceCode string
}

func (s *EncounterSource) GetSourceCode() string {
	if s == nil {
		return ""
	}
	return s.SourceCode
}

type ClinicalEncounter struct {
	TenantId    string
	EncounterId string
	PatientId   string
	Source      *EncounterSource
}

func (m *ClinicalEncounter) GetTenantId() string {
	if m == nil {
		return ""
	}
	return m.TenantId
}

func (m *ClinicalEncounter) GetEncounterId() string {
	if m == nil {
		return ""
	}
	return m.EncounterId
}

func (m *ClinicalEncounter) GetPatientId() string {
	if m == nil {
		return ""
	}
	return m.PatientId
}

func (m *ClinicalEncounter) GetSource() *EncounterSource {
	if m == nil {
		return nil
	}
	return m.Source
}

func TestGeneratedCatalogDescriptor(t *testing.T) {
	d := ClinicalEncounterDorisTable()
	if d.Comment != "Clinical encounter fact table. Includes * / guard." {
		t.Fatalf("Comment = %q", d.Comment)
	}
	if d.Domain != "clinical" {
		t.Fatalf("Domain = %q", d.Domain)
	}
	if !reflect.DeepEqual(d.Tags, []string{"compliance:hipaa", "tier:silver"}) {
		t.Fatalf("Tags = %v", d.Tags)
	}
	if !reflect.DeepEqual(d.SemanticRelations, []string{"patient_id -> patients.patient_id [N:1] [entity=patient]"}) {
		t.Fatalf("SemanticRelations = %v", d.SemanticRelations)
	}
	if d.Columns[0].RlsDimension != "TENANT_ID" || d.Columns[0].Classification != "INTERNAL" || d.Columns[0].SemanticRef != nil {
		t.Fatalf("unexpected col[0]: %+v", d.Columns[0])
	}
	if d.Columns[1].Comment != "" || d.Columns[1].RlsDimension != "" || len(d.Columns[1].Tags) != 0 {
		t.Fatalf("expected zero optional metadata on col[1], got %+v", d.Columns[1])
	}
	pat := d.Columns[2]
	if pat.Classification != "PHI" || !reflect.DeepEqual(pat.Tags, []string{"phi:mrn"}) || pat.SemanticRef == nil ||
		pat.SemanticRef.TargetTable != "patients" || pat.SemanticRef.TargetColumn != "patient_id" ||
		pat.SemanticRef.Cardinality != "N:1" || pat.SemanticRef.Entity != "patient" {
		t.Fatalf("unexpected patient_id metadata: %+v", pat)
	}
	if d.Columns[3].ColumnName != "source_code" || d.Columns[3].Comment != "Originating \"EHR\" source code." {
		t.Fatalf("unexpected inline_nested col[3]: %+v", d.Columns[3])
	}
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "catalog_test.go"), []byte(rtTest), 0o644); err != nil {
		t.Fatalf("write catalog_test.go: %v", err)
	}
	cmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpDir))
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated catalog descriptor test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}

	// Validation rejections: Classification, RlsDimension, SemanticRef.TargetTable, and control chars.
	invalidDescs := []struct {
		name string
		mod  func(*DorisTableDescriptor)
	}{
		{"invalid_classification", func(d *DorisTableDescriptor) { d.Columns[2].Classification = "SECRET" }},
		{"invalid_rls_dimension", func(d *DorisTableDescriptor) { d.Columns[0].RlsDimension = "ORG_ID" }},
		{"invalid_semantic_ref_table", func(d *DorisTableDescriptor) {
			d.Columns[2].SemanticRef = &DorisSemanticRef{TargetTable: "patients; DROP TABLE x"}
		}},
		{"nul_in_comment", func(d *DorisTableDescriptor) { d.Comment = "bad\x00comment" }},
		{"nul_in_domain", func(d *DorisTableDescriptor) { d.Domain = "bad\x00domain" }},
	}
	for _, tc := range invalidDescs {
		t.Run(tc.name, func(t *testing.T) {
			cp := nt
			cp.Columns = append([]DorisColumnDescriptor(nil), nt.Columns...)
			tc.mod(&cp)
			if validateDescriptorIdentifiers(cp) {
				t.Errorf("%s: expected validateDescriptorIdentifiers=false", tc.name)
			}
			if got := cp.BuildDorisCreateTableSQL("", 0); got != "" {
				t.Errorf("%s: expected empty Doris SQL, got %q", tc.name, got)
			}
			if got := cp.BuildStarRocksCreateTableSQL("", 0); got != "" {
				t.Errorf("%s: expected empty StarRocks SQL, got %q", tc.name, got)
			}
			if got := cp.BuildIcebergCreateTableSQL(""); got != "" {
				t.Errorf("%s: expected empty Iceberg SQL, got %q", tc.name, got)
			}
			if got := cp.BuildDorisAtlasHCL("", 0); got != "" {
				t.Errorf("%s: expected empty Doris HCL, got %q", tc.name, got)
			}
		})
	}

	// Regression: repeated wire tag-33 (semantic_ref) occurrences must merge with last-value-wins scalar semantics.
	var sr1, sr2, colBuf []byte
	sr1 = protowire.AppendTag(sr1, 1, protowire.BytesType)
	sr1 = protowire.AppendString(sr1, "patients")
	sr1 = protowire.AppendTag(sr1, 3, protowire.BytesType)
	sr1 = protowire.AppendString(sr1, "1:1")
	sr1 = protowire.AppendTag(sr1, 4, protowire.BytesType)
	sr1 = protowire.AppendString(sr1, "patient")

	sr2 = protowire.AppendTag(sr2, 2, protowire.BytesType)
	sr2 = protowire.AppendString(sr2, "patient_id")
	sr2 = protowire.AppendTag(sr2, 3, protowire.BytesType)
	sr2 = protowire.AppendString(sr2, "N:1")

	colBuf = protowire.AppendTag(colBuf, 1, protowire.BytesType)
	colBuf = protowire.AppendString(colBuf, "VARCHAR(64)")
	colBuf = protowire.AppendTag(colBuf, 33, protowire.BytesType)
	colBuf = protowire.AppendBytes(colBuf, sr1)
	colBuf = protowire.AppendTag(colBuf, 33, protowire.BytesType)
	colBuf = protowire.AppendBytes(colBuf, sr2)

	mergedFO := &descriptorpb.FieldOptions{}
	mergedFO.ProtoReflect().SetUnknown(buildWireExtension(legacyColumnMetaExtensionNumber, colBuf))
	mergedFDP := &descriptorpb.FileDescriptorProto{
		Syntax:  proto.String("proto3"),
		Name:    proto.String("merged_semantic_ref.proto"),
		Package: proto.String("test.catalog.v1"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("example.com/catalog/v1;catalogv1"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("MergedRefMsg"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("patient_id"),
						Number:   proto.Int32(1),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						JsonName: proto.String("patientId"),
						Options:  mergedFO,
					},
				},
			},
		},
	}
	mergedGen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{mergedFDP}}, []string{"merged_semantic_ref.proto"})
	meta := extractDorisColumnMeta(mergedGen.Files[0].Messages[0].Fields[0])
	if meta == nil || meta.SemanticRef == nil {
		t.Fatalf("expected non-nil merged SemanticRef, got %+v", meta)
	}
	wantSR := DorisSemanticRef{
		TargetTable:  "patients",
		TargetColumn: "patient_id",
		Cardinality:  "N:1",
		Entity:       "patient",
	}
	if *meta.SemanticRef != wantSR {
		t.Errorf("merged SemanticRef = %+v, want %+v", *meta.SemanticRef, wantSR)
	}
}

func TestDorisAutoPartitionAndTableProps_Native1307AndWire50201(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	i32Ptr := func(i int32) *int32 { return &i }
	bPtr := func(b bool) *bool { return &b }
	lblOpt := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
	strType := descriptorpb.FieldDescriptorProto_TYPE_STRING
	i64Type := descriptorpb.FieldDescriptorProto_TYPE_INT64
	dblType := descriptorpb.FieldDescriptorProto_TYPE_DOUBLE
	boolType := descriptorpb.FieldDescriptorProto_TYPE_BOOL

	colOpt := func(dorisType string, isPart bool, def string) *descriptorpb.FieldOptions {
		fo := &descriptorpb.FieldOptions{}
		c := &proto2typepb.ColumnOptions{
			DorisType:      dorisType,
			IsPartitionKey: isPart,
		}
		if def != "" {
			c.DefaultValue = strPtr(def)
		}
		proto.SetExtension(fo, proto2typepb.E_Field, &proto2typepb.FieldOptions{Column: c})
		return fo
	}

	buildModelEvalFields := func() []*descriptorpb.FieldDescriptorProto {
		return []*descriptorpb.FieldDescriptorProto{
			{Name: strPtr("evaluated_at"), Number: i32Ptr(1), Label: &lblOpt, Type: &strType, Options: colOpt("DATETIMEV2(6)", true, "")},
			{Name: strPtr("eval_id"), Number: i32Ptr(2), Label: &lblOpt, Type: &strType, Options: colOpt("VARCHAR(64)", false, "")},
			{Name: strPtr("tenant_id"), Number: i32Ptr(3), Label: &lblOpt, Type: &strType, Options: colOpt("VARCHAR(64)", false, "")},
			{Name: strPtr("report_id_hash"), Number: i32Ptr(4), Label: &lblOpt, Type: &strType, Options: colOpt("VARCHAR(64)", false, "")},
			{Name: strPtr("model_id"), Number: i32Ptr(5), Label: &lblOpt, Type: &strType, Options: colOpt("VARCHAR(64)", false, "")},
			{Name: strPtr("confidence_score"), Number: i32Ptr(6), Label: &lblOpt, Type: &dblType, Proto3Optional: bPtr(true), Options: colOpt("DOUBLE", false, "")},
			{Name: strPtr("is_shadow"), Number: i32Ptr(7), Label: &lblOpt, Type: &boolType, Options: colOpt("BOOLEAN", false, "false")},
			{Name: strPtr("llm_latency_ms"), Number: i32Ptr(8), Label: &lblOpt, Type: &i64Type, Options: colOpt("BIGINT", false, "0")},
		}
	}

	// 1. Native extension 1307 (proto2type.TableOptions).
	nativeMO := &descriptorpb.MessageOptions{}
	proto.SetExtension(nativeMO, proto2typepb.E_Message, &proto2typepb.MessageOptions{
		Table: &proto2typepb.TableOptions{
			TableName:             "model_eval_telemetry",
			DatabaseScope:         "GLOBAL_TELEMETRY",
			SyncTier:              "WHOLE_TABLE",
			DuplicateKeyColumns:   []string{"evaluated_at", "eval_id", "tenant_id", "report_id_hash"},
			PartitionByColumns:    []string{"evaluated_at"},
			InvertedIndexColumns:  []string{"tenant_id", "report_id_hash", "model_id"},
			DistributedByColumns:  []string{" tenant_id ", "report_id_hash", "tenant_id"},
			AutoPartitionTimeUnit: "day",
			GroupCommitIntervalMs: 1000,
			CompactionPolicy:      "TIME_SERIES",
			LightSchemaChange:     bPtr(true),
			StorageVaultName:      "azra_lakehouse_vault",
			FileCacheTtlSeconds:   604800,
			Buckets:               3,
			Tags:                  []string{"tier:telemetry"},
			SemanticRelations:     []string{"model_id -> models.model_id [N:1]"},
			IsSingleton:           false,
		},
	})

	// 2. Legacy wire extension 50201 (azra.common.v1.TableMeta).
	var legacyBytes []byte
	legacyBytes = protowire.AppendTag(legacyBytes, 1, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "model_eval_telemetry")
	legacyBytes = protowire.AppendTag(legacyBytes, 2, protowire.VarintType)
	legacyBytes = protowire.AppendVarint(legacyBytes, 4) // GLOBAL_TELEMETRY
	legacyBytes = protowire.AppendTag(legacyBytes, 3, protowire.VarintType)
	legacyBytes = protowire.AppendVarint(legacyBytes, 1) // WHOLE_TABLE
	for _, k := range []string{"evaluated_at", "eval_id", "tenant_id", "report_id_hash"} {
		legacyBytes = protowire.AppendTag(legacyBytes, 12, protowire.BytesType)
		legacyBytes = protowire.AppendString(legacyBytes, k)
	}
	legacyBytes = protowire.AppendTag(legacyBytes, 5, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "evaluated_at")
	legacyBytes = protowire.AppendTag(legacyBytes, 17, protowire.VarintType)
	legacyBytes = protowire.AppendVarint(legacyBytes, 3) // buckets = 3
	// Tag 22 bytes = compaction_policy (must NOT collide with ext 1307 tag 22 varint is_singleton).
	legacyBytes = protowire.AppendTag(legacyBytes, 22, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "time_series")
	// Tag 33 bytes repeated = distributed_by_columns (must NOT collide with ext 1307 tag 33 tags).
	legacyBytes = protowire.AppendTag(legacyBytes, 33, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "tenant_id")
	legacyBytes = protowire.AppendTag(legacyBytes, 33, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "report_id_hash")
	// Tag 34 bytes = auto_partition_time_unit (must NOT collide with ext 1307 tag 34 semantic_relations).
	legacyBytes = protowire.AppendTag(legacyBytes, 34, protowire.BytesType)
	legacyBytes = protowire.AppendString(legacyBytes, "DAY")
	// Tag 35 varint = group_commit_interval_ms
	legacyBytes = protowire.AppendTag(legacyBytes, 35, protowire.VarintType)
	legacyBytes = protowire.AppendVarint(legacyBytes, 1000)
	// Tag 36 varint = light_schema_change (explicit false test on separate message below; true here)
	legacyBytes = protowire.AppendTag(legacyBytes, 36, protowire.VarintType)
	legacyBytes = protowire.AppendVarint(legacyBytes, 1)

	var legacyOptRaw []byte
	legacyOptRaw = protowire.AppendTag(legacyOptRaw, 50201, protowire.BytesType)
	legacyOptRaw = protowire.AppendBytes(legacyOptRaw, legacyBytes)
	legacyMO := &descriptorpb.MessageOptions{}
	if err := proto.Unmarshal(legacyOptRaw, legacyMO); err != nil {
		t.Fatalf("unmarshal legacyMO: %v", err)
	}

	fdp := &descriptorpb.FileDescriptorProto{
		Syntax:  strPtr("proto3"),
		Name:    strPtr("model_eval_telemetry.proto"),
		Package: strPtr("telemetry.v1"),
		Options: &descriptorpb.FileOptions{GoPackage: strPtr("example.com/telemetry/v1;telemetryv1")},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: strPtr("ModelEvalTelemetryNative"), Field: buildModelEvalFields(), Options: nativeMO},
			{Name: strPtr("ModelEvalTelemetryLegacy"), Field: buildModelEvalFields(), Options: legacyMO},
		},
	}
	gen := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}, []string{"model_eval_telemetry.proto"})
	file := gen.Files[0]

	nativeMeta := extractDorisTableMeta(file.Messages[0])
	legacyMeta := extractDorisTableMeta(file.Messages[1])
	if nativeMeta == nil || legacyMeta == nil {
		t.Fatalf("expected non-nil table metas: native=%v legacy=%v", nativeMeta, legacyMeta)
	}

	// Verify ext 1307 non-collision with legacy tags 22, 33, 34.
	if nativeMeta.IsSingleton || len(nativeMeta.Tags) != 1 || nativeMeta.Tags[0] != "tier:telemetry" ||
		len(nativeMeta.SemanticRelations) != 1 || nativeMeta.SemanticRelations[0] != "model_id -> models.model_id [N:1]" {
		t.Fatalf("ext 1307 tags 22/33/34 collided: %+v", nativeMeta)
	}
	// Verify legacy 50201 non-collision with ext 1307 tags 22, 33, 34.
	if legacyMeta.IsSingleton || len(legacyMeta.Tags) != 0 || len(legacyMeta.SemanticRelations) != 0 {
		t.Fatalf("legacy 50201 tags 22/33/34 leaked into ext 1307 fields: %+v", legacyMeta)
	}
	for label, m := range map[string]*DorisTableMetaIR{"native": nativeMeta, "legacy": legacyMeta} {
		if strings.Join(m.DistributedByColumns, ",") != "tenant_id,report_id_hash" {
			t.Errorf("%s DistributedByColumns = %v", label, m.DistributedByColumns)
		}
		if !strings.EqualFold(m.AutoPartitionTimeUnit, "DAY") {
			t.Errorf("%s AutoPartitionTimeUnit = %q", label, m.AutoPartitionTimeUnit)
		}
		if m.GroupCommitIntervalMs != 1000 {
			t.Errorf("%s GroupCommitIntervalMs = %d", label, m.GroupCommitIntervalMs)
		}
		if !strings.EqualFold(m.CompactionPolicy, "time_series") {
			t.Errorf("%s CompactionPolicy = %q", label, m.CompactionPolicy)
		}
		if m.LightSchemaChange == nil || !*m.LightSchemaChange {
			t.Errorf("%s LightSchemaChange = %v", label, m.LightSchemaChange)
		}
	}

	// Verify isEmpty() and hasDorisSpecificFields() for each new field individually.
	for _, tc := range []struct {
		name string
		m    DorisTableMetaIR
	}{
		{"dist_cols", DorisTableMetaIR{DistributedByColumns: []string{"a"}}},
		{"auto_part", DorisTableMetaIR{AutoPartitionTimeUnit: "DAY"}},
		{"group_commit", DorisTableMetaIR{GroupCommitIntervalMs: 500}},
		{"compaction", DorisTableMetaIR{CompactionPolicy: "size_based"}},
		{"lsc", DorisTableMetaIR{LightSchemaChange: bPtr(false)}},
	} {
		if tc.m.isEmpty() {
			t.Errorf("%s: isEmpty() should be false", tc.name)
		}
		if !tc.m.hasDorisSpecificFields() {
			t.Errorf("%s: hasDorisSpecificFields() should be true", tc.name)
		}
	}

	// Verify mergeTableMeta merges all 5 fields cleanly without overwriting existing values.
	dst := &DorisTableMetaIR{}
	mergeTableMeta(dst, nativeMeta)
	if dst.GroupCommitIntervalMs != 1000 || dst.CompactionPolicy == "" || dst.AutoPartitionTimeUnit == "" ||
		len(dst.DistributedByColumns) != 2 || dst.LightSchemaChange == nil || !*dst.LightSchemaChange {
		t.Fatalf("mergeTableMeta did not merge all 5 fields: %+v", dst)
	}

	// Build IR and full DDL for internal.telemetry.model_eval_telemetry.
	tblIR, err := buildDorisTableIR(file.Messages[0], nativeMeta, &Options{})
	if err != nil {
		t.Fatalf("buildDorisTableIR failed: %v", err)
	}
	dorisSQL := tblIR.Descriptor.BuildDorisCreateTableSQL("", 0)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS internal.telemetry.model_eval_telemetry (",
		"DUPLICATE KEY(evaluated_at, eval_id, tenant_id, report_id_hash)",
		"AUTO PARTITION BY RANGE (date_trunc(`evaluated_at`, 'day')) ()",
		"DISTRIBUTED BY HASH(tenant_id, report_id_hash) BUCKETS 3",
		`"group_commit_interval_ms" = "1000"`,
		`"compaction_policy" = "time_series"`,
		`"light_schema_change" = "true"`,
	} {
		if !strings.Contains(dorisSQL, want) {
			t.Errorf("Doris SQL missing %q:\n%s", want, dorisSQL)
		}
	}

	// StarRocks SQL keeps multi-column hash distribution and skips Doris-only props & AUTO keyword.
	srSQL := tblIR.Descriptor.BuildStarRocksCreateTableSQL("", 0)
	if !strings.Contains(srSQL, "DISTRIBUTED BY HASH(tenant_id, report_id_hash) BUCKETS 3") {
		t.Errorf("StarRocks SQL missing multi-column hash distribution:\n%s", srSQL)
	}
	for _, forbidden := range []string{"AUTO PARTITION", "group_commit_interval_ms", "compaction_policy", "light_schema_change"} {
		if strings.Contains(srSQL, forbidden) {
			t.Errorf("StarRocks SQL should not contain %q:\n%s", forbidden, srSQL)
		}
	}

	// TENANT default group_commit_interval_ms = 200 and explicit override.
	tenantDesc := DorisTableDescriptor{
		TableName:        "tenant_events",
		DatabaseScope:    "TENANT",
		SyncTier:         "WHOLE_TABLE",
		UniqueKeyColumns: []string{"id"},
		Columns:          []DorisColumnDescriptor{{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true}},
	}
	if got := tenantDesc.BuildDorisCreateTableSQL("acme", 4); !strings.Contains(got, `"group_commit_interval_ms" = "200"`) {
		t.Errorf("expected TENANT default group_commit_interval_ms=200:\n%s", got)
	}
	tenantDesc.GroupCommitIntervalMs = 500
	if got := tenantDesc.BuildDorisCreateTableSQL("acme", 4); !strings.Contains(got, `"group_commit_interval_ms" = "500"`) || strings.Contains(got, `"200"`) {
		t.Errorf("expected TENANT override group_commit_interval_ms=500:\n%s", got)
	}

	// Invalid combinations rejected cleanly by BuildDorisCreateTableSQL / BuildDorisAtlasHCL / validateDescriptorIdentifiers.
	invalidCases := []struct {
		name string
		mod  func(*DorisTableDescriptor)
	}{
		{"auto_plus_dynamic", func(d *DorisTableDescriptor) { d.DynamicPartitionTimeUnit = "DAY" }},
		{"bad_auto_unit", func(d *DorisTableDescriptor) { d.AutoPartitionTimeUnit = "QUARTER" }},
		{"auto_non_date_col", func(d *DorisTableDescriptor) {
			d.PartitionByColumns = []string{"eval_id"}
			d.Columns[0].IsPartitionKey = false
		}},
		{"auto_two_part_cols", func(d *DorisTableDescriptor) { d.PartitionByColumns = []string{"evaluated_at", "eval_id"} }},
		{"time_series_on_uk", func(d *DorisTableDescriptor) {
			d.DuplicateKeyColumns = nil
			d.UniqueKeyColumns = []string{"evaluated_at", "eval_id"}
		}},
		{"time_series_on_col_uk", func(d *DorisTableDescriptor) {
			d.DuplicateKeyColumns = nil
			d.Columns[0].IsUniqueKey = true
		}},
		{"bad_compaction_policy", func(d *DorisTableDescriptor) { d.CompactionPolicy = "cumulative" }},
		{"negative_group_commit", func(d *DorisTableDescriptor) { d.GroupCommitIntervalMs = -10 }},
		{"conflicting_dist_cols", func(d *DorisTableDescriptor) { d.DistributedByColumn = "tenant_id" }},
		{"ineligible_dist_col_type", func(d *DorisTableDescriptor) {
			d.Columns = append(append([]DorisColumnDescriptor(nil), d.Columns...), DorisColumnDescriptor{ColumnName: "payload", DorisType: "STRING"})
			d.DistributionColumns = []string{"tenant_id", "payload"}
		}},
		{"unknown_dist_col", func(d *DorisTableDescriptor) { d.DistributionColumns = []string{"tenant_id", "missing"} }},
		{"uk_non_key_dist_col", func(d *DorisTableDescriptor) {
			d.DuplicateKeyColumns = nil
			d.CompactionPolicy = ""
			d.UniqueKeyColumns = []string{"evaluated_at", "eval_id"}
			d.DistributionColumns = []string{"eval_id", "tenant_id"}
		}},
		{"uk_non_key_single_dist_col", func(d *DorisTableDescriptor) {
			d.DuplicateKeyColumns = nil
			d.CompactionPolicy = ""
			d.UniqueKeyColumns = []string{"evaluated_at", "eval_id"}
			d.DistributionColumns = nil
			d.DistributedByColumn = "tenant_id"
		}},
		{"auto_nullable_part_col", func(d *DorisTableDescriptor) {
			d.Columns[0].Nullable = true
		}},
	}
	for _, tc := range invalidCases {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			cp := tblIR.Descriptor
			cp.Columns = append([]DorisColumnDescriptor(nil), tblIR.Descriptor.Columns...)
			tc.mod(&cp)
			if got := cp.BuildDorisCreateTableSQL("", 0); got != "" {
				t.Errorf("%s: expected empty Doris SQL, got:\n%s", tc.name, got)
			}
			if got := cp.BuildDorisAtlasHCL("", 0); got != "" {
				t.Errorf("%s: expected empty Doris HCL, got:\n%s", tc.name, got)
			}
		})
	}

	// DUPLICATE KEY tables may still distribute by non-key value columns.
	dkValueDist := tblIR.Descriptor
	dkValueDist.DuplicateKeyColumns = []string{"evaluated_at", "eval_id"}
	dkValueDist.DistributionColumns = []string{"model_id"}
	if got := dkValueDist.BuildDorisCreateTableSQL("", 0); !strings.Contains(got, "DISTRIBUTED BY HASH(model_id) BUCKETS 3") {
		t.Errorf("expected DUPLICATE KEY table with value distribution column to succeed, got:\n%s", got)
	}

	// buildDorisTableIR rejects UNIQUE KEY tables distributed by a non-key column.
	ukBadDistMeta := *nativeMeta
	ukBadDistMeta.DuplicateKeyColumns = nil
	ukBadDistMeta.CompactionPolicy = ""
	ukBadDistMeta.UniqueKeyColumns = []string{"evaluated_at", "eval_id"}
	ukBadDistMeta.DistributedByColumns = []string{"eval_id", "tenant_id"}
	if _, err := buildDorisTableIR(file.Messages[0], &ukBadDistMeta, &Options{}); err == nil {
		t.Errorf("expected buildDorisTableIR to reject non-UK distribution column on UNIQUE KEY table")
	}

	// Verify plugin-vs-runtime parity for generated Go code.
	genParity := newPlugin(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{fdp}}, []string{"model_eval_telemetry.proto"})
	gp := genParity.NewGeneratedFile("parity_runtime.go", "example.com/telemetry/v1")
	gp.P("package telemetryv1")
	emitDorisSharedRuntimeTypes(gp)
	code, err := gp.Content()
	if err != nil {
		t.Fatalf("gp.Content(): %v", err)
	}
	tmpDir, err := os.MkdirTemp(".", "tmp_doris_auto_part_*")
	if err != nil {
		t.Fatalf("os.MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	if err := os.WriteFile(filepath.Join(tmpDir, "parity_runtime.go"), []byte(code), 0o644); err != nil {
		t.Fatalf("write parity_runtime.go: %v", err)
	}
	wantParitySQL := (&DorisTableDescriptor{
		TableName:             "model_eval_telemetry",
		DatabaseScope:         "GLOBAL_TELEMETRY",
		SyncTier:              "WHOLE_TABLE",
		DuplicateKeyColumns:   []string{"evaluated_at", "eval_id", "tenant_id", "report_id_hash"},
		PartitionByColumns:    []string{"evaluated_at"},
		AutoPartitionTimeUnit: "DAY",
		DistributionColumns:   []string{"tenant_id", "report_id_hash"},
		Buckets:               3,
		StorageVaultName:      "azra_lakehouse_vault",
		FileCacheTTLSeconds:   604800,
		GroupCommitIntervalMs: 1000,
		CompactionPolicy:      "time_series",
		LightSchemaChange:     bPtr(true),
		Columns: []DorisColumnDescriptor{
			{ColumnName: "evaluated_at", DorisType: "DATETIMEV2(6)", Nullable: false, IsPartitionKey: true},
			{ColumnName: "eval_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "report_id_hash", DorisType: "VARCHAR(64)", Nullable: false},
		},
	}).BuildDorisCreateTableSQL("", 0)
	rtTest := fmt.Sprintf(`package telemetryv1

import (
	"reflect"
	"testing"
)

func TestRuntimeAutoPartitionParity(t *testing.T) {
	lscTrue := true
	lscFalse := false
	d := DorisTableDescriptor{
		TableName:             "model_eval_telemetry",
		DatabaseScope:         "GLOBAL_TELEMETRY",
		SyncTier:              "WHOLE_TABLE",
		DuplicateKeyColumns:   []string{"evaluated_at", "eval_id", "tenant_id", "report_id_hash"},
		PartitionByColumns:    []string{"evaluated_at"},
		AutoPartitionTimeUnit: "DAY",
		DistributionColumns:   []string{"tenant_id", "report_id_hash"},
		Buckets:               3,
		StorageVaultName:      "azra_lakehouse_vault",
		FileCacheTTLSeconds:   604800,
		GroupCommitIntervalMs: 1000,
		CompactionPolicy:      "time_series",
		LightSchemaChange:     &lscTrue,
		Columns: []DorisColumnDescriptor{
			{ColumnName: "evaluated_at", DorisType: "DATETIMEV2(6)", Nullable: false, IsPartitionKey: true},
			{ColumnName: "eval_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "tenant_id", DorisType: "VARCHAR(64)", Nullable: false},
			{ColumnName: "report_id_hash", DorisType: "VARCHAR(64)", Nullable: false},
		},
	}
	wantSQL := %q
	if gotSQL := d.BuildDorisCreateTableSQL("", 0); gotSQL != wantSQL {
		t.Fatalf("runtime Doris SQL mismatch:\ngot:\n%%s\nwant:\n%%s", gotSQL, wantSQL)
	}
	hcl := d.BuildDorisAtlasHCL("", 0)
	parsed, err := ParseDorisAtlasHCL(hcl)
	if err != nil || len(parsed) != 1 {
		t.Fatalf("ParseDorisAtlasHCL failed: err=%%v len=%%d", err, len(parsed))
	}
	if parsed[0].AutoPartitionTimeUnit != "DAY" ||
		!reflect.DeepEqual(parsed[0].DistributionColumns, []string{"tenant_id", "report_id_hash"}) ||
		parsed[0].GroupCommitIntervalMs != 1000 ||
		parsed[0].CompactionPolicy != "time_series" ||
		parsed[0].LightSchemaChange == nil || !*parsed[0].LightSchemaChange {
		t.Fatalf("runtime HCL round-trip mismatch: %%+v", parsed[0])
	}
	before := d
	before.LightSchemaChange = &lscFalse
	after := d
	after.GroupCommitIntervalMs = 2000
	stmts, err := before.BuildDorisAlterTableSQL(after, "")
	wantAlter := []string{"ALTER TABLE internal.telemetry.model_eval_telemetry SET (\"group_commit_interval_ms\" = \"2000\", \"light_schema_change\" = \"true\");"}
	if err != nil || !reflect.DeepEqual(stmts, wantAlter) {
		t.Fatalf("runtime ALTER mismatch: got (%%v, %%v), want %%v", stmts, err, wantAlter)
	}
	mutAuto := d
	mutAuto.AutoPartitionTimeUnit = "MONTH"
	if vs := LintDorisTableEvolution(d, mutAuto); len(vs) != 1 || vs[0].Rule != DORIS003_IMMUTABLE_DISTRIBUTION {
		t.Fatalf("runtime lint mismatch: %%v", vs)
	}
}
`, wantParitySQL)
	if err := os.WriteFile(filepath.Join(tmpDir, "parity_test.go"), []byte(rtTest), 0o644); err != nil {
		t.Fatalf("write parity_test.go: %v", err)
	}
	cmd := exec.Command("go", "test", "-v", "./"+filepath.Base(tmpDir))
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runtime parity test failed: %v\n%s", err, strings.TrimSpace(string(out)))
	}
}
