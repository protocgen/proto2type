package generator

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestDorisNgramBf_WireDecoding_Ext1307AndLegacy50201(t *testing.T) {
	// Native TableOptions (ext 1307): tags 41/42 remain row_store_columns/cluster_key,
	// while tags 48/49 decode ngram_bf_gram_size and ngram_bf_bf_size.
	var b1307 []byte
	b1307 = protowire.AppendTag(b1307, 41, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "patient_id")
	b1307 = protowire.AppendTag(b1307, 42, protowire.BytesType)
	b1307 = protowire.AppendString(b1307, "status")
	b1307 = protowire.AppendTag(b1307, 48, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 4)
	b1307 = protowire.AppendTag(b1307, 49, protowire.VarintType)
	b1307 = protowire.AppendVarint(b1307, 256)

	var got1307 DorisTableMetaIR
	parseTableMetaBytesWithVault(b1307, &got1307, true)
	if len(got1307.RowStoreColumns) != 1 || got1307.RowStoreColumns[0] != "patient_id" {
		t.Errorf("ext1307 RowStoreColumns = %v, want [patient_id]", got1307.RowStoreColumns)
	}
	if len(got1307.ClusterKey) != 1 || got1307.ClusterKey[0] != "status" {
		t.Errorf("ext1307 ClusterKey = %v, want [status]", got1307.ClusterKey)
	}
	if got1307.NgramBfGramSize != 4 || got1307.NgramBfBfSize != 256 {
		t.Errorf("ext1307 ngram = (%d, %d), want (4, 256)", got1307.NgramBfGramSize, got1307.NgramBfBfSize)
	}

	// Legacy TableMeta (ext 50201): tags 41/42 decode ngram_bf_gram_size and ngram_bf_bf_size.
	var b50201 []byte
	b50201 = protowire.AppendTag(b50201, 41, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 4)
	b50201 = protowire.AppendTag(b50201, 42, protowire.VarintType)
	b50201 = protowire.AppendVarint(b50201, 256)

	var got50201 DorisTableMetaIR
	parseTableMetaBytesWithVault(b50201, &got50201, false)
	if got50201.NgramBfGramSize != 4 || got50201.NgramBfBfSize != 256 {
		t.Errorf("ext50201 ngram = (%d, %d), want (4, 256)", got50201.NgramBfGramSize, got50201.NgramBfBfSize)
	}
	if len(got50201.RowStoreColumns) != 0 || len(got50201.ClusterKey) != 0 {
		t.Errorf("ext50201 must not populate RowStoreColumns/ClusterKey, got %v / %v", got50201.RowStoreColumns, got50201.ClusterKey)
	}
}

func TestDorisNgramBf_DefaultCustomAndStarRocks(t *testing.T) {
	base := func(gramSize, bfSize int32) DorisTableDescriptor {
		return DorisTableDescriptor{
			TableName:        "worklist_rows",
			DatabaseScope:    "TENANT",
			SyncTier:         "INTERNAL_ONLY",
			UniqueKeyColumns: []string{"patient_id"},
			NgramBfColumns:   []string{"last_name"},
			NgramBfGramSize:  gramSize,
			NgramBfBfSize:    bfSize,
			Columns: []DorisColumnDescriptor{
				{ColumnName: "patient_id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true},
				{ColumnName: "last_name", DorisType: "VARCHAR(128)", Nullable: false},
			},
		}
	}

	// Default (0, 0) emits gram_size=3, bf_size=1024 and round-trips back to (0, 0).
	defDesc := base(0, 0)
	defSQL := defDesc.BuildDorisCreateTableSQL("", 0)
	if !strings.Contains(defSQL, `PROPERTIES ("gram_size" = "3", "bf_size" = "1024")`) {
		t.Errorf("default Doris SQL unexpected:\n%s", defSQL)
	}
	defHCL := defDesc.BuildDorisAtlasHCL("", 0)
	if !strings.Contains(defHCL, `gram_size = "3"`) || !strings.Contains(defHCL, `bf_size = "1024"`) {
		t.Errorf("default Doris HCL unexpected:\n%s", defHCL)
	}
	parsedDef, err := ParseDorisAtlasHCL(defHCL)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(default) failed: %v", err)
	}
	if parsedDef[0].NgramBfGramSize != 0 || parsedDef[0].NgramBfBfSize != 0 {
		t.Errorf("default HCL round-trip got (%d, %d), want (0, 0)", parsedDef[0].NgramBfGramSize, parsedDef[0].NgramBfBfSize)
	}

	// Custom (4, 256) emits cleanly and round-trips back to (4, 256).
	custDesc := base(4, 256)
	custSQL := custDesc.BuildDorisCreateTableSQL("", 0)
	if !strings.Contains(custSQL, `PROPERTIES ("gram_size" = "4", "bf_size" = "256")`) {
		t.Errorf("custom Doris SQL unexpected:\n%s", custSQL)
	}
	custHCL := custDesc.BuildDorisAtlasHCL("", 0)
	if !strings.Contains(custHCL, `gram_size = "4"`) || !strings.Contains(custHCL, `bf_size = "256"`) {
		t.Errorf("custom Doris HCL unexpected:\n%s", custHCL)
	}
	parsedCust, err := ParseDorisAtlasHCL(custHCL)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(custom) failed: %v", err)
	}
	if parsedCust[0].NgramBfGramSize != 4 || parsedCust[0].NgramBfBfSize != 256 {
		t.Errorf("custom HCL round-trip got (%d, %d), want (4, 256)", parsedCust[0].NgramBfGramSize, parsedCust[0].NgramBfBfSize)
	}

	// StarRocks NGRAMBF uses gram_num and omits Doris-only bf_size.
	srSQL := custDesc.BuildStarRocksCreateTableSQL("", 0)
	if !strings.Contains(srSQL, `USING NGRAMBF ("gram_num" = "4", "bloom_filter_fpp" = "0.05")`) || strings.Contains(srSQL, "bf_size") {
		t.Errorf("StarRocks SQL unexpected:\n%s", srSQL)
	}
	srHCL := custDesc.BuildStarRocksAtlasHCL("", 0)
	if !strings.Contains(srHCL, `gram_num = "4"`) || strings.Contains(srHCL, "bf_size") {
		t.Errorf("StarRocks HCL unexpected:\n%s", srHCL)
	}
	parsedSR, err := ParseDorisAtlasHCL(srHCL)
	if err != nil {
		t.Fatalf("ParseDorisAtlasHCL(starrocks) failed: %v", err)
	}
	if parsedSR[0].NgramBfGramSize != 4 || parsedSR[0].NgramBfBfSize != 0 {
		t.Errorf("StarRocks HCL round-trip got (%d, %d), want (4, 0)", parsedSR[0].NgramBfGramSize, parsedSR[0].NgramBfBfSize)
	}
}

func TestDorisNgramBf_ValidationRejections(t *testing.T) {
	base := func() DorisTableDescriptor {
		return DorisTableDescriptor{
			TableName:        "t",
			DatabaseScope:    "TENANT",
			SyncTier:         "WHOLE_TABLE",
			UniqueKeyColumns: []string{"id"},
			NgramBfColumns:   []string{"id"},
			Columns:          []DorisColumnDescriptor{{ColumnName: "id", DorisType: "VARCHAR(64)", Nullable: false, IsUniqueKey: true}},
		}
	}
	for _, tc := range []struct {
		name     string
		gramSize int32
		bfSize   int32
	}{
		{"gram_negative", -1, 0},
		{"gram_too_large", 256, 0},
		{"bf_negative", 0, -1},
		{"bf_too_small", 0, 63},
		{"bf_too_large", 0, 65536},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := base()
			d.NgramBfGramSize = tc.gramSize
			d.NgramBfBfSize = tc.bfSize
			if validateDescriptorIdentifiers(d) {
				t.Fatalf("expected validateDescriptorIdentifiers to reject (%d, %d)", tc.gramSize, tc.bfSize)
			}
			if got := d.BuildDorisCreateTableSQL("", 0); got != "" {
				t.Fatalf("expected empty DDL for invalid ngram_bf params, got:\n%s", got)
			}
		})
	}

	// HCL parser rejections.
	for _, tc := range []struct {
		name  string
		props string
	}{
		{"hcl_gram_zero", `gram_size = "0"`},
		{"hcl_gram_256", `gram_size = "256"`},
		{"hcl_gram_num_256", `gram_num = "256"`},
		{"hcl_bf_63", `bf_size = "63"`},
		{"hcl_bf_65536", `bf_size = "65536"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hcl := `table "t" {
  schema = schema.tenant_x
  column "id" {
    type = varchar(64)
    null = false
  }
  primary_key {
    columns = [column.id]
  }
  index "idx_ngram_t_id" {
    columns = [column.id]
    using = "NGRAM_BF"
    properties = {
      ` + tc.props + `
    }
  }
}
`
			if _, err := ParseDorisAtlasHCL(hcl); err == nil {
				t.Fatalf("expected ParseDorisAtlasHCL to reject %s", tc.name)
			}
		})
	}
}
