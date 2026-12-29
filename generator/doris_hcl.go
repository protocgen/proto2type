package generator

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
)

// dorisTypeToAtlasHCLType converts an Apache Doris SQL column type (e.g.
// "VARCHAR(64)", "DATETIMEV2(6)", "ARRAY<FLOAT>", "DECIMALV3(18, 4)") into its
// canonical lowercase Atlas HCL type expression.
func dorisTypeToAtlasHCLType(dorisType string) string {
	dt := strings.TrimSpace(dorisType)
	if dt == "" {
		return "varchar(256)"
	}
	lower := strings.ToLower(dt)
	lower = strings.ReplaceAll(lower, ", ", ",")
	lower = strings.ReplaceAll(lower, ",", ", ")
	return lower
}

// dorisColumnIcebergHCLType maps a column's Doris/Iceberg type metadata to the
// canonical Atlas HCL column type for an Apache Iceberg table, preserving the
// JSON/JSONB/VARIANT -> string type mapping.
func dorisColumnIcebergHCLType(dorisType, icebergType string) string {
	upperIT := strings.ToUpper(strings.TrimSpace(icebergType))
	if upperIT == "" || isAbstractIcebergSpecType(upperIT) {
		dt := strings.ToUpper(strings.TrimSpace(dorisType))
		switch dt {
		case "JSON", "JSONB", "VARIANT", "STRING", "TEXT":
			return "string"
		}
	}
	ddlType := dorisColumnIcebergDDLType(dorisType, icebergType)
	lower := strings.ToLower(strings.TrimSpace(ddlType))
	lower = strings.ReplaceAll(lower, ", ", ",")
	lower = strings.ReplaceAll(lower, ",", ", ")
	return lower
}

// dorisColumnStarRocksHCLType maps a column's Doris/Iceberg type metadata to the
// canonical Atlas HCL column type for a StarRocks 4.x table.
func dorisColumnStarRocksHCLType(dorisType, icebergType string) string {
	ddlType := dorisColumnStarRocksDDLType(dorisType, icebergType)
	if ddlType == "" {
		return "varchar(256)"
	}
	lower := strings.ToLower(strings.TrimSpace(ddlType))
	lower = strings.ReplaceAll(lower, ", ", ",")
	lower = strings.ReplaceAll(lower, ",", ", ")
	return lower
}

// normalizeSQLTypeExprCase uppercases SQL type keywords/names and parameters
// while preserving STRUCT member identifier spelling.
func normalizeSQLTypeExprCase(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	upper := strings.ToUpper(t)
	if strings.HasPrefix(upper, "ARRAY<") && strings.HasSuffix(upper, ">") {
		return "ARRAY<" + normalizeSQLTypeExprCase(t[len("ARRAY<"):len(t)-1]) + ">"
	}
	if strings.HasPrefix(upper, "LIST<") && strings.HasSuffix(upper, ">") {
		return "LIST<" + normalizeSQLTypeExprCase(t[len("LIST<"):len(t)-1]) + ">"
	}
	if strings.HasPrefix(upper, "MAP<") && strings.HasSuffix(upper, ">") {
		inner := t[len("MAP<") : len(t)-1]
		if k, v, ok := splitIcebergTopLevelComma(inner); ok {
			return "MAP<" + normalizeSQLTypeExprCase(k) + ", " + normalizeSQLTypeExprCase(v) + ">"
		}
	}
	if strings.HasPrefix(upper, "STRUCT<") && strings.HasSuffix(upper, ">") {
		inner := t[len("STRUCT<") : len(t)-1]
		if converted, ok := convertDorisStructFieldsWithSep(inner, ":", normalizeSQLTypeExprCase); ok {
			return converted
		}
	}
	upper = strings.ReplaceAll(upper, ", ", ",")
	upper = strings.ReplaceAll(upper, ",", ", ")
	return upper
}

// hclAttrTypeToDorisType normalizes an Atlas HCL type expression (Doris or
// StarRocks dialect) into canonical uppercase SQL type syntax while preserving
// STRUCT field identifier casing.
func hclAttrTypeToDorisType(rawType string) string {
	t := strings.TrimSpace(rawType)
	if len(t) >= 2 && t[0] == '"' && t[len(t)-1] == '"' {
		t = strings.TrimSpace(t[1 : len(t)-1])
	}
	return normalizeSQLTypeExprCase(t)
}

// normalizeParsedDorisHCLType converts a parsed Atlas HCL column type expression
// back into canonical uppercase Apache Doris / StarRocks SQL type syntax.
func normalizeParsedDorisHCLType(rawType string) string {
	return hclAttrTypeToDorisType(rawType)
}

// resolveDorisColumnDefaultValue determines the effective SQL/HCL default value
// for column c, matching BuildDorisCreateTableSQL default inference rules.
func resolveDorisColumnDefaultValue(c DorisColumnDescriptor) (string, bool) {
	if !c.Nullable {
		upperType := strings.ToUpper(strings.TrimSpace(c.DorisType))
		if c.DefaultValue != "" {
			return c.DefaultValue, true
		}
		if isDorisArrayStructType(upperType) {
			return "", false
		}
		if strings.HasPrefix(upperType, "ARRAY<") && c.ColumnName != "embedding" {
			return "[]", true
		}
		if c.ColumnName == "record_status" {
			return "ACTIVE", true
		}
		if c.IsSequenceCol {
			return "0", true
		}
		if upperType == "BOOLEAN" && !c.IsUniqueKey {
			return "false", true
		}
		if (upperType == "SMALLINT" || upperType == "INT") && !c.IsUniqueKey && (strings.HasSuffix(c.ColumnName, "_count") || c.ColumnName == "display_order") {
			return "0", true
		}
		if upperType == "DOUBLE" && !c.IsUniqueKey && c.ColumnName == "additive_offset" {
			return "0.0", true
		}
		return "", false
	}
	if c.DefaultValue != "" {
		return c.DefaultValue, true
	}
	return "", false
}

// formatAtlasHCLColRefList formats a list of column names as Atlas HCL column
// references (e.g. "[column.tenant_id, column.patient_id]").
func formatAtlasHCLColRefList(cols []string) string {
	refs := make([]string, len(cols))
	for i, c := range cols {
		refs[i] = "column." + c
	}
	return "[" + strings.Join(refs, ", ") + "]"
}

// formatAtlasHCLPropKey formats a property key for an Atlas HCL properties map,
// quoting keys that contain dots or hyphens.
func formatAtlasHCLPropKey(k string) string {
	if isValidSQLIdentifier(k) {
		return k
	}
	return fmt.Sprintf("%q", k)
}

// BuildDorisAtlasHCL renders a deterministic Atlas HCL table block for this
// Apache Doris 4.x table descriptor.
//
// If tenantSlug is empty, "${TENANT_SLUG}" is interpolated for TENANT-scoped
// tables. If buckets <= 0, the descriptor's Buckets/AutoBuckets or scope-appropriate
// default ("${TENANT_BUCKETS}" for TENANT, 1 for GLOBAL_TERMINOLOGY, 8 for RAG/TELEMETRY) is used.
// Returns an empty string if SyncTier == "ICEBERG_ONLY" or identifier validation fails.
func (t DorisTableDescriptor) BuildDorisAtlasHCL(tenantSlug string, buckets int) string {
	if !validateDescriptorIdentifiers(t) || t.SyncTier == "ICEBERG_ONLY" {
		return ""
	}
	var uks []string
	if len(t.UniqueKeyColumns) > 0 {
		uks = dedupDorisColumnList(t.UniqueKeyColumns)
	} else {
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				uks = append(uks, c.ColumnName)
			}
		}
		uks = dedupDorisColumnList(uks)
	}
	dupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)
	ngramCols := dedupDorisColumnList(t.NgramBfColumns)
	bloomCols := dedupDorisColumnList(t.BloomFilterColumns)

	if t.DatabaseScope == "GLOBAL_TERMINOLOGY" && t.SyncTier == "RELEASE_PARTITIONED" && len(uks) == 0 && len(dupKeys) == 0 {
		return ""
	}

	orderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, true)
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {
		cp := make([]DorisColumnDescriptor, len(orderedCols))
		copy(cp, orderedCols)
		cp[0].Nullable = false
		orderedCols = cp
	}

	colTypes := make(map[string]string, len(orderedCols))
	for _, c := range orderedCols {
		colTypes[c.ColumnName] = strings.ToUpper(strings.TrimSpace(c.DorisType))
	}
	for _, uk := range uks {
		if !isDorisKeyEligibleType(colTypes[uk]) {
			return ""
		}
	}
	for _, dk := range dupKeys {
		if !isDorisKeyEligibleType(colTypes[dk]) {
			return ""
		}
	}
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {
		if !isDorisKeyEligibleType(orderedCols[0].DorisType) {
			return ""
		}
	}

	var distCols []string
	if len(t.DistributionColumns) > 0 {
		distCols = dedupDorisColumnList(t.DistributionColumns)
	} else if t.DistributedByColumn != "" {
		distCols = []string{t.DistributedByColumn}
	} else if len(uks) > 0 {
		if len(uks) > 1 && uks[0] == "tenant_id" {
			distCols = []string{uks[1]}
		} else {
			distCols = []string{uks[0]}
		}
	} else if len(dupKeys) > 0 {
		distCols = []string{dupKeys[0]}
	} else if len(orderedCols) > 0 {
		distCols = []string{orderedCols[0].ColumnName}
	}
	for _, dc := range distCols {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}

	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return ""
	}

	var schemaRef string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		schemaRef = "schema.terminology"
	case "GLOBAL_TERMINOLOGY_RAG":
		schemaRef = "schema.terminology_rag"
	case "GLOBAL_TELEMETRY":
		schemaRef = "schema.telemetry"
	case "GLOBAL_PLATFORM":
		schemaRef = "schema." + strings.TrimSpace(t.DatabaseName)
	default:
		if slug == "${TENANT_SLUG}" {
			schemaRef = `"schema.tenant_` + slug + `"`
		} else {
			schemaRef = "schema.tenant_" + slug
		}
	}

	var bucketsExpr string
	if buckets > 0 {
		bucketsExpr = strconv.Itoa(buckets)
	} else if t.Buckets > 0 {
		bucketsExpr = strconv.Itoa(t.Buckets)
	} else if t.AutoBuckets {
		bucketsExpr = `"auto"`
	} else {
		switch t.DatabaseScope {
		case "GLOBAL_TERMINOLOGY":
			bucketsExpr = "1"
		case "GLOBAL_TERMINOLOGY_RAG", "GLOBAL_TELEMETRY":
			bucketsExpr = "8"
		case "GLOBAL_PLATFORM":
			bucketsExpr = `"auto"`
		default:
			bucketsExpr = fmt.Sprintf("%q", tenantBucketPlaceholder(t.BucketTier))
		}
	}

	partCols := effectiveDorisPhysicalPartitionCols(t)
	dynUnit := strings.ToUpper(strings.TrimSpace(t.DynamicPartitionTimeUnit))
	if dynUnit != "" && (len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]])) {
		return ""
	}
	autoUnit := strings.ToUpper(strings.TrimSpace(t.AutoPartitionTimeUnit))
	if autoUnit != "" {
		if dynUnit != "" || len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]]) {
			return ""
		}
		for _, c := range orderedCols {
			if c.ColumnName == partCols[0] && c.Nullable {
				return ""
			}
		}
	}

	seqCol := strings.TrimSpace(t.SequenceCol)
	if seqCol == "" {
		seqCol = strings.TrimSpace(t.SequenceColumn)
	}
	if seqCol == "" {
		for _, c := range orderedCols {
			if c.IsSequenceCol {
				seqCol = c.ColumnName
				break
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "table %q {\n", t.TableName)
	fmt.Fprintf(&b, "  schema = %s\n", schemaRef)
	if t.Comment != "" {
		fmt.Fprintf(&b, "  comment = %s\n", quoteHCLString(t.Comment))
	}

	for _, c := range orderedCols {
		fmt.Fprintf(&b, "  column %q {\n", c.ColumnName)
		fmt.Fprintf(&b, "    type = %s\n", dorisTypeToAtlasHCLType(c.DorisType))
		fmt.Fprintf(&b, "    null = %t\n", c.Nullable)
		if defVal, hasDef := resolveDorisColumnDefaultValue(c); hasDef {
			fmt.Fprintf(&b, "    default = %s\n", quoteHCLString(defVal))
		}
		if c.Comment != "" {
			fmt.Fprintf(&b, "    comment = %s\n", quoteHCLString(c.Comment))
		}
		b.WriteString("  }\n")
	}

	if len(uks) > 0 {
		mow := true
		b.WriteString("  unique_key {\n")
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(uks))
		fmt.Fprintf(&b, "    merge_on_write = %t\n", mow)
		if seqCol != "" {
			fmt.Fprintf(&b, "    sequence_col = column.%s\n", seqCol)
		}
		if len(t.ClusterKey) > 0 {
			fmt.Fprintf(&b, "    cluster_key = %s\n", formatAtlasHCLColRefList(dedupDorisColumnList(t.ClusterKey)))
		}
		b.WriteString("  }\n")
	} else {
		dkCols := dupKeys
		if len(dkCols) == 0 && len(orderedCols) > 0 {
			dkCols = []string{orderedCols[0].ColumnName}
		}
		if len(dkCols) > 0 {
			b.WriteString("  duplicate_key {\n")
			fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(dkCols))
			b.WriteString("  }\n")
		}
	}

	if len(distCols) > 0 {
		b.WriteString("  distributed_by_hash {\n")
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(distCols))
		fmt.Fprintf(&b, "    buckets = %s\n", bucketsExpr)
		b.WriteString("  }\n")
	}

	if len(partCols) > 0 {
		if autoUnit != "" {
			b.WriteString("  partition_by_range {\n")
			b.WriteString("    auto = true\n")
			fmt.Fprintf(&b, "    spec = \"date_trunc(`%s`, '%s')\"\n", partCols[0], strings.ToLower(autoUnit))
			b.WriteString("  }\n")
		} else {
			partBlock := "partition_by_list"
			if strings.HasPrefix(colTypes[partCols[0]], "DATE") || dynUnit != "" {
				partBlock = "partition_by_range"
			}
			fmt.Fprintf(&b, "  %s {\n", partBlock)
			fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(partCols))
			b.WriteString("  }\n")
		}
	}

	emittedIdx := make(map[string]bool)
	seenInv := make(map[string]bool)
	var invCols []string
	for _, c := range orderedCols {
		if c.InvertedIndex && !seenInv[c.ColumnName] {
			seenInv[c.ColumnName] = true
			invCols = append(invCols, c.ColumnName)
		}
	}
	for _, colName := range t.InvertedIndexColumns {
		if colName != "" && !seenInv[colName] {
			seenInv[colName] = true
			invCols = append(invCols, colName)
		}
	}
	for _, idxCol := range invCols {
		if colTypes[idxCol] == "TEXT" {
			idxName := fmt.Sprintf("idx_%s_bm25", idxCol)
			emittedIdx[idxName] = true
			fmt.Fprintf(&b, "  index %q {\n", idxName)
			fmt.Fprintf(&b, "    columns = [column.%s]\n", idxCol)
			b.WriteString("    using = \"INVERTED\"\n")
			b.WriteString("    properties = {\n")
			b.WriteString("      parser = \"english\"\n")
			b.WriteString("      support_phrase = \"true\"\n")
			b.WriteString("      lower_case = \"true\"\n")
			b.WriteString("    }\n")
			b.WriteString("  }\n")
		} else {
			idxName := fmt.Sprintf("idx_%s_%s", t.TableName, idxCol)
			emittedIdx[idxName] = true
			fmt.Fprintf(&b, "  index %q {\n", idxName)
			fmt.Fprintf(&b, "    columns = [column.%s]\n", idxCol)
			b.WriteString("    using = \"INVERTED\"\n")
			b.WriteString("  }\n")
		}
	}
	for _, ngCol := range ngramCols {
		idxName := fmt.Sprintf("idx_ngram_%s_%s", t.TableName, ngCol)
		emittedIdx[idxName] = true
		fmt.Fprintf(&b, "  index %q {\n", idxName)
		fmt.Fprintf(&b, "    columns = [column.%s]\n", ngCol)
		b.WriteString("    using = \"NGRAM_BF\"\n")
		b.WriteString("    properties = {\n")
		fmt.Fprintf(&b, "      gram_size = \"%d\"\n", resolveNgramBfGramSize(t.NgramBfGramSize))
		fmt.Fprintf(&b, "      bf_size = \"%d\"\n", resolveNgramBfBfSize(t.NgramBfBfSize))
		b.WriteString("    }\n")
		b.WriteString("  }\n")
	}
	if len(uks) == 0 {
		if embDim, hasEmb := resolveDorisEmbeddingDimension(t); hasEmb {
			for _, c := range orderedCols {
				if c.ColumnName == "embedding" && !c.Nullable && colTypes[c.ColumnName] == "ARRAY<FLOAT>" {
					idxName := fmt.Sprintf("idx_%s_hnsw", c.ColumnName)
					emittedIdx[idxName] = true
					fmt.Fprintf(&b, "  index %q {\n", idxName)
					fmt.Fprintf(&b, "    columns = [column.%s]\n", c.ColumnName)
					b.WriteString("    using = \"ANN\"\n")
					b.WriteString("    properties = {\n")
					b.WriteString("      index_type = \"hnsw\"\n")
					b.WriteString("      metric_type = \"l2_distance\"\n")
					fmt.Fprintf(&b, "      dim = \"%d\"\n", embDim)
					if q := strings.ToLower(strings.TrimSpace(t.AnnQuantizer)); q != "" {
						fmt.Fprintf(&b, "      quantizer = %q\n", q)
					}
					b.WriteString("    }\n")
					b.WriteString("  }\n")
				}
			}
		}
	}
	for _, idx := range t.Indexes {
		if idx.Name == "" || emittedIdx[idx.Name] || len(idx.Columns) == 0 {
			continue
		}
		emittedIdx[idx.Name] = true
		using := idx.Using
		if using == "" {
			using = "INVERTED"
		}
		fmt.Fprintf(&b, "  index %q {\n", idx.Name)
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(idx.Columns))
		fmt.Fprintf(&b, "    using = %q\n", using)
		if len(idx.Properties) > 0 {
			keys := make([]string, 0, len(idx.Properties))
			for k := range idx.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString("    properties = {\n")
			for _, k := range keys {
				fmt.Fprintf(&b, "      %s = %q\n", formatAtlasHCLPropKey(k), idx.Properties[k])
			}
			b.WriteString("    }\n")
		}
		b.WriteString("  }\n")
	}

	b.WriteString("  properties = {\n")
	if t.StorageVaultName != "" {
		fmt.Fprintf(&b, "    storage_vault_name = %q\n", t.StorageVaultName)
	}
	b.WriteString("    compression = \"zstd\"\n")
	if len(uks) > 0 || t.EnableMoW {
		b.WriteString("    enable_unique_key_merge_on_write = \"true\"\n")
	}
	if seqCol != "" {
		fmt.Fprintf(&b, "    \"function_column.sequence_col\" = %q\n", seqCol)
	}
	if t.ColocateGroup != "" {
		fmt.Fprintf(&b, "    colocate_with = %q\n", t.ColocateGroup)
	}
	if t.FileCacheTTLSeconds > 0 {
		fmt.Fprintf(&b, "    file_cache_ttl_seconds = \"%d\"\n", t.FileCacheTTLSeconds)
	}
	if !t.DisableGroupCommit {
		if t.GroupCommitIntervalMs > 0 {
			fmt.Fprintf(&b, "    group_commit_interval_ms = \"%d\"\n", t.GroupCommitIntervalMs)
		} else if t.DatabaseScope == "TENANT" || t.DatabaseScope == "" {
			b.WriteString("    group_commit_interval_ms = \"2000\"\n")
		}
	}
	if t.StoreRowColumn {
		b.WriteString("    store_row_column = \"true\"\n")
		if rsCols := dedupDorisColumnList(t.RowStoreColumns); len(rsCols) > 0 {
			fmt.Fprintf(&b, "    row_store_columns = %q\n", strings.Join(rsCols, ","))
		}
	}
	if cp := strings.ToLower(strings.TrimSpace(t.CompactionPolicy)); cp != "" {
		fmt.Fprintf(&b, "    compaction_policy = %q\n", cp)
	}
	if t.LightSchemaChange != nil {
		fmt.Fprintf(&b, "    light_schema_change = \"%t\"\n", *t.LightSchemaChange)
	}
	if len(bloomCols) > 0 {
		fmt.Fprintf(&b, "    bloom_filter_columns = %q\n", strings.Join(bloomCols, ", "))
	}
	appendDorisHCLDynamicPartitionProperties(&b, t, bucketsExpr)
	if t.SyncTier == "INTERNAL_ONLY" {
		b.WriteString("    sync_tier = \"INTERNAL_ONLY\"\n")
	}
	b.WriteString("  }\n")
	b.WriteString("}")
	return b.String()
}

func appendDorisHCLDynamicPartitionProperties(b *strings.Builder, t DorisTableDescriptor, _ string) {
	dynUnit := strings.ToUpper(strings.TrimSpace(t.DynamicPartitionTimeUnit))
	if dynUnit == "" {
		return
	}
	dynPrefix := strings.TrimSpace(t.DynamicPartitionPrefix)
	if dynPrefix == "" {
		dynPrefix = "p"
	}
	enableVal := "true"
	if t.DynamicPartitionDisabled {
		enableVal = "false"
	}
	fmt.Fprintf(b, "    \"dynamic_partition.enable\" = %q\n", enableVal)
	fmt.Fprintf(b, "    \"dynamic_partition.time_unit\" = %q\n", dynUnit)
	if t.DynamicPartitionStart < 0 {
		fmt.Fprintf(b, "    \"dynamic_partition.start\" = \"%d\"\n", t.DynamicPartitionStart)
	}
	fmt.Fprintf(b, "    \"dynamic_partition.end\" = \"%d\"\n", t.DynamicPartitionEnd)
	fmt.Fprintf(b, "    \"dynamic_partition.prefix\" = %q\n", dynPrefix)
	if t.DynamicPartitionCreateHistoryPartition != nil {
		fmt.Fprintf(b, "    \"dynamic_partition.create_history_partition\" = \"%t\"\n", *t.DynamicPartitionCreateHistoryPartition)
	}
	if t.DynamicPartitionHistoryPartitionNum > 0 {
		fmt.Fprintf(b, "    \"dynamic_partition.history_partition_num\" = \"%d\"\n", t.DynamicPartitionHistoryPartitionNum)
	}
}

// BuildStarRocksAtlasHCL renders a deterministic Atlas HCL table block for this
// StarRocks 4.x table descriptor.
//
// If tenantSlug is empty, "${TENANT_SLUG}" is interpolated for TENANT-scoped
// tables. If buckets <= 0, the descriptor's Buckets/AutoBuckets or scope-appropriate
// default ("${TENANT_BUCKETS}" for TENANT, 1 for GLOBAL_TERMINOLOGY, 8 for RAG/TELEMETRY) is used.
// Returns an empty string if SyncTier == "ICEBERG_ONLY" or identifier validation fails.
func (t DorisTableDescriptor) BuildStarRocksAtlasHCL(tenantSlug string, buckets int) string {
	if !validateDescriptorIdentifiers(t) || t.SyncTier == "ICEBERG_ONLY" {
		return ""
	}
	var uks []string
	if len(t.UniqueKeyColumns) > 0 {
		uks = dedupDorisColumnList(t.UniqueKeyColumns)
	} else {
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				uks = append(uks, c.ColumnName)
			}
		}
		uks = dedupDorisColumnList(uks)
	}
	dupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)
	ngramCols := dedupDorisColumnList(t.NgramBfColumns)
	bloomCols := dedupDorisColumnList(t.BloomFilterColumns)

	if t.DatabaseScope == "GLOBAL_TERMINOLOGY" && t.SyncTier == "RELEASE_PARTITIONED" && len(uks) == 0 && len(dupKeys) == 0 {
		return ""
	}

	orderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, true)
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {
		cp := make([]DorisColumnDescriptor, len(orderedCols))
		copy(cp, orderedCols)
		cp[0].Nullable = false
		orderedCols = cp
	}

	colTypes := make(map[string]string, len(orderedCols))
	for _, c := range orderedCols {
		colTypes[c.ColumnName] = dorisColumnStarRocksDDLType(c.DorisType, c.IcebergType)
	}
	for _, uk := range uks {
		if !isDorisKeyEligibleType(colTypes[uk]) {
			return ""
		}
	}
	for _, dk := range dupKeys {
		if !isDorisKeyEligibleType(colTypes[dk]) {
			return ""
		}
	}
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {
		if !isDorisKeyEligibleType(colTypes[orderedCols[0].ColumnName]) {
			return ""
		}
	}

	var distCols []string
	if len(t.DistributionColumns) > 0 {
		distCols = dedupDorisColumnList(t.DistributionColumns)
	} else if t.DistributedByColumn != "" {
		distCols = []string{t.DistributedByColumn}
	} else if len(uks) > 0 {
		if len(uks) > 1 && uks[0] == "tenant_id" {
			distCols = []string{uks[1]}
		} else {
			distCols = []string{uks[0]}
		}
	} else if len(dupKeys) > 0 {
		distCols = []string{dupKeys[0]}
	} else if len(orderedCols) > 0 {
		distCols = []string{orderedCols[0].ColumnName}
	}
	for _, dc := range distCols {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}

	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return ""
	}

	var schemaRef string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		schemaRef = "schema.terminology"
	case "GLOBAL_TERMINOLOGY_RAG":
		schemaRef = "schema.terminology_rag"
	case "GLOBAL_TELEMETRY":
		schemaRef = "schema.telemetry"
	case "GLOBAL_PLATFORM":
		schemaRef = "schema." + strings.TrimSpace(t.DatabaseName)
	default:
		if slug == "${TENANT_SLUG}" {
			schemaRef = `"schema.tenant_` + slug + `"`
		} else {
			schemaRef = "schema.tenant_" + slug
		}
	}

	var bucketsExpr string
	if buckets > 0 {
		bucketsExpr = strconv.Itoa(buckets)
	} else if t.Buckets > 0 {
		bucketsExpr = strconv.Itoa(t.Buckets)
	} else if t.AutoBuckets {
		bucketsExpr = `"auto"`
	} else {
		switch t.DatabaseScope {
		case "GLOBAL_TERMINOLOGY":
			bucketsExpr = "1"
		case "GLOBAL_TERMINOLOGY_RAG", "GLOBAL_TELEMETRY":
			bucketsExpr = "8"
		case "GLOBAL_PLATFORM":
			bucketsExpr = `"auto"`
		default:
			bucketsExpr = fmt.Sprintf("%q", tenantBucketPlaceholder(t.BucketTier))
		}
	}

	partCols := effectiveDorisPhysicalPartitionCols(t)
	dynUnit := strings.ToUpper(strings.TrimSpace(t.DynamicPartitionTimeUnit))
	if dynUnit != "" && (len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]])) {
		return ""
	}
	autoUnit := strings.ToUpper(strings.TrimSpace(t.AutoPartitionTimeUnit))
	if autoUnit != "" {
		if dynUnit != "" || len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]]) {
			return ""
		}
		for _, c := range orderedCols {
			if c.ColumnName == partCols[0] && c.Nullable {
				return ""
			}
		}
	}

	seqCol := strings.TrimSpace(t.SequenceCol)
	if seqCol == "" {
		seqCol = strings.TrimSpace(t.SequenceColumn)
	}
	if seqCol == "" {
		for _, c := range orderedCols {
			if c.IsSequenceCol {
				seqCol = c.ColumnName
				break
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "table %q {\n", t.TableName)
	fmt.Fprintf(&b, "  schema = %s\n", schemaRef)
	if t.Comment != "" {
		fmt.Fprintf(&b, "  comment = %s\n", quoteHCLString(t.Comment))
	}

	for _, c := range orderedCols {
		fmt.Fprintf(&b, "  column %q {\n", c.ColumnName)
		fmt.Fprintf(&b, "    type = %s\n", dorisColumnStarRocksHCLType(c.DorisType, c.IcebergType))
		fmt.Fprintf(&b, "    null = %t\n", c.Nullable)
		if defVal, hasDef := resolveDorisColumnDefaultValue(c); hasDef {
			fmt.Fprintf(&b, "    default = %s\n", quoteHCLString(defVal))
		}
		if c.Comment != "" {
			fmt.Fprintf(&b, "    comment = %s\n", quoteHCLString(c.Comment))
		}
		b.WriteString("  }\n")
	}

	if len(uks) > 0 {
		b.WriteString("  primary_key {\n")
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(uks))
		if seqCol != "" {
			fmt.Fprintf(&b, "    sequence_col = column.%s\n", seqCol)
		}
		b.WriteString("  }\n")
	} else {
		dkCols := dupKeys
		if len(dkCols) == 0 && len(orderedCols) > 0 {
			dkCols = []string{orderedCols[0].ColumnName}
		}
		if len(dkCols) > 0 {
			b.WriteString("  duplicate_key {\n")
			fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(dkCols))
			b.WriteString("  }\n")
		}
	}

	if len(distCols) > 0 {
		b.WriteString("  distributed_by_hash {\n")
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(distCols))
		fmt.Fprintf(&b, "    buckets = %s\n", bucketsExpr)
		b.WriteString("  }\n")
	}

	if len(partCols) > 0 {
		partBlock := "partition_by_list"
		if strings.HasPrefix(colTypes[partCols[0]], "DATE") || dynUnit != "" || autoUnit != "" {
			partBlock = "partition_by_range"
		}
		fmt.Fprintf(&b, "  %s {\n", partBlock)
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(partCols))
		b.WriteString("  }\n")
	}

	emittedIdx := make(map[string]bool)
	seenInv := make(map[string]bool)
	var invCols []string
	for _, c := range orderedCols {
		if c.InvertedIndex && !seenInv[c.ColumnName] {
			seenInv[c.ColumnName] = true
			invCols = append(invCols, c.ColumnName)
		}
	}
	for _, colName := range t.InvertedIndexColumns {
		if colName != "" && !seenInv[colName] {
			seenInv[colName] = true
			invCols = append(invCols, colName)
		}
	}
	for _, idxCol := range invCols {
		if colTypes[idxCol] == "TEXT" || colTypes[idxCol] == "STRING" {
			idxName := fmt.Sprintf("idx_%s_bm25", idxCol)
			emittedIdx[idxName] = true
			fmt.Fprintf(&b, "  index %q {\n", idxName)
			fmt.Fprintf(&b, "    columns = [column.%s]\n", idxCol)
			b.WriteString("    using = \"GIN\"\n")
			b.WriteString("    properties = {\n")
			b.WriteString("      parser = \"english\"\n")
			b.WriteString("    }\n")
			b.WriteString("  }\n")
		} else if !strings.HasPrefix(colTypes[idxCol], "ARRAY<") {
			idxName := fmt.Sprintf("idx_%s_%s", t.TableName, idxCol)
			emittedIdx[idxName] = true
			fmt.Fprintf(&b, "  index %q {\n", idxName)
			fmt.Fprintf(&b, "    columns = [column.%s]\n", idxCol)
			b.WriteString("    using = \"BITMAP\"\n")
			b.WriteString("  }\n")
		}
	}
	for _, ngCol := range ngramCols {
		idxName := fmt.Sprintf("idx_ngram_%s_%s", t.TableName, ngCol)
		emittedIdx[idxName] = true
		fmt.Fprintf(&b, "  index %q {\n", idxName)
		fmt.Fprintf(&b, "    columns = [column.%s]\n", ngCol)
		b.WriteString("    using = \"NGRAMBF\"\n")
		b.WriteString("    properties = {\n")
		fmt.Fprintf(&b, "      gram_num = \"%d\"\n", resolveNgramBfGramSize(t.NgramBfGramSize))
		b.WriteString("      bloom_filter_fpp = \"0.05\"\n")
		b.WriteString("    }\n")
		b.WriteString("  }\n")
	}
	if len(uks) == 0 {
		if embDim, hasEmb := resolveDorisEmbeddingDimension(t); hasEmb {
			for _, c := range orderedCols {
				if c.ColumnName == "embedding" && !c.Nullable && colTypes[c.ColumnName] == "ARRAY<FLOAT>" {
					idxName := fmt.Sprintf("idx_%s_hnsw", c.ColumnName)
					emittedIdx[idxName] = true
					fmt.Fprintf(&b, "  index %q {\n", idxName)
					fmt.Fprintf(&b, "    columns = [column.%s]\n", c.ColumnName)
					b.WriteString("    using = \"VECTOR\"\n")
					b.WriteString("    properties = {\n")
					b.WriteString("      index_type = \"hnsw\"\n")
					b.WriteString("      metric_type = \"l2_distance\"\n")
					fmt.Fprintf(&b, "      dim = \"%d\"\n", embDim)
					b.WriteString("    }\n")
					b.WriteString("  }\n")
				}
			}
		}
	}
	for _, idx := range t.Indexes {
		if idx.Name == "" || emittedIdx[idx.Name] || len(idx.Columns) == 0 {
			continue
		}
		using := strings.ToUpper(strings.TrimSpace(idx.Using))
		switch using {
		case "", "INVERTED":
			if (len(idx.Columns) == 1 && (colTypes[idx.Columns[0]] == "TEXT" || colTypes[idx.Columns[0]] == "STRING")) || idx.Properties["parser"] != "" {
				using = "GIN"
			} else if len(idx.Columns) == 1 && strings.HasPrefix(colTypes[idx.Columns[0]], "ARRAY<") {
				continue
			} else {
				using = "BITMAP"
			}
		case "NGRAM_BF":
			using = "NGRAMBF"
		case "ANN":
			using = "VECTOR"
		}
		emittedIdx[idx.Name] = true
		fmt.Fprintf(&b, "  index %q {\n", idx.Name)
		fmt.Fprintf(&b, "    columns = %s\n", formatAtlasHCLColRefList(idx.Columns))
		fmt.Fprintf(&b, "    using = %q\n", using)
		if using == "GIN" {
			parser := idx.Properties["parser"]
			if parser == "" {
				parser = "english"
			}
			b.WriteString("    properties = {\n")
			fmt.Fprintf(&b, "      parser = %q\n", parser)
			b.WriteString("    }\n")
		} else if using != "BITMAP" && len(idx.Properties) > 0 {
			keys := make([]string, 0, len(idx.Properties))
			for k := range idx.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString("    properties = {\n")
			for _, k := range keys {
				fmt.Fprintf(&b, "      %s = %q\n", formatAtlasHCLPropKey(k), idx.Properties[k])
			}
			b.WriteString("    }\n")
		}
		b.WriteString("  }\n")
	}

	b.WriteString("  properties = {\n")
	if t.StorageVaultName != "" {
		fmt.Fprintf(&b, "    storage_volume = %q\n", t.StorageVaultName)
		b.WriteString("    \"datacache.enable\" = \"true\"\n")
	}
	b.WriteString("    compression = \"zstd\"\n")
	if len(uks) > 0 || t.EnableMoW {
		b.WriteString("    enable_persistent_index = \"true\"\n")
	}
	if seqCol != "" {
		fmt.Fprintf(&b, "    \"function_column.sequence_col\" = %q\n", seqCol)
	}
	if t.ColocateGroup != "" {
		fmt.Fprintf(&b, "    colocate_with = %q\n", t.ColocateGroup)
	}
	if len(bloomCols) > 0 {
		fmt.Fprintf(&b, "    bloom_filter_columns = %q\n", strings.Join(bloomCols, ", "))
	}
	appendDorisHCLDynamicPartitionProperties(&b, t, bucketsExpr)
	if t.SyncTier == "INTERNAL_ONLY" {
		b.WriteString("    sync_tier = \"INTERNAL_ONLY\"\n")
	}
	b.WriteString("  }\n")
	b.WriteString("}")
	return b.String()
}

// BuildIcebergAtlasHCL renders a deterministic Atlas HCL table block for this
// Apache Iceberg table descriptor.
//
// Returns an empty string if SyncTier == "INTERNAL_ONLY" or identifier validation fails.
func (t DorisTableDescriptor) BuildIcebergAtlasHCL(tenantSlug string) string {
	if !validateDescriptorIdentifiers(t) || t.SyncTier == "INTERNAL_ONLY" {
		return ""
	}
	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return ""
	}
	var uks []string
	if len(t.UniqueKeyColumns) > 0 {
		uks = dedupDorisColumnList(t.UniqueKeyColumns)
	} else {
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				uks = append(uks, c.ColumnName)
			}
		}
		uks = dedupDorisColumnList(uks)
	}
	dupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)
	orderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, t.SyncTier != "ICEBERG_ONLY")
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 && t.SyncTier != "ICEBERG_ONLY" && (t.DatabaseScope != "GLOBAL_TERMINOLOGY" || t.SyncTier != "RELEASE_PARTITIONED") {
		cp := make([]DorisColumnDescriptor, len(orderedCols))
		copy(cp, orderedCols)
		cp[0].Nullable = false
		orderedCols = cp
	}
	bloomCols := dedupDorisColumnList(t.BloomFilterColumns)

	catalog := t.IcebergCatalog
	if catalog == "" {
		catalog = "iceberg"
	}
	if !isValidSQLIdentifier(catalog) {
		return ""
	}

	var schemaRef string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		schemaRef = "schema.terminology"
	case "GLOBAL_TELEMETRY":
		schemaRef = "schema.telemetry"
	case "GLOBAL_TERMINOLOGY_RAG":
		schemaRef = "schema.terminology_rag"
	case "GLOBAL_PLATFORM":
		schemaRef = "schema." + strings.TrimSpace(t.DatabaseName)
	default:
		if slug == "${TENANT_SLUG}" {
			schemaRef = `"schema.tenant_` + slug + `"`
		} else {
			schemaRef = "schema.tenant_" + slug
		}
	}

	partCols := effectiveDorisPartitionCols(t)
	partSpec := strings.TrimSpace(t.IcebergPartitionSpec)
	if partSpec == "" && len(partCols) > 0 {
		partSpec = strings.Join(partCols, ", ")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "table %q {\n", t.TableName)
	fmt.Fprintf(&b, "  catalog = %q\n", catalog)
	fmt.Fprintf(&b, "  schema = %s\n", schemaRef)
	if t.Comment != "" {
		fmt.Fprintf(&b, "  comment = %s\n", quoteHCLString(t.Comment))
	}

	for _, c := range orderedCols {
		fmt.Fprintf(&b, "  column %q {\n", c.ColumnName)
		fmt.Fprintf(&b, "    type = %s\n", dorisColumnIcebergHCLType(c.DorisType, c.IcebergType))
		fmt.Fprintf(&b, "    null = %t\n", c.Nullable)
		if c.Comment != "" {
			fmt.Fprintf(&b, "    comment = %s\n", quoteHCLString(c.Comment))
		}
		b.WriteString("  }\n")
	}

	if partSpec != "" {
		b.WriteString("  partition_by {\n")
		fmt.Fprintf(&b, "    spec = %q\n", partSpec)
		b.WriteString("  }\n")
	}

	b.WriteString("  properties = {\n")
	b.WriteString("    engine = \"iceberg\"\n")
	b.WriteString("    \"write.format.default\" = \"parquet\"\n")
	b.WriteString("    \"write.parquet.compression-codec\" = \"zstd\"\n")
	if len(bloomCols) > 0 {
		for _, bf := range bloomCols {
			fmt.Fprintf(&b, "    \"write.parquet.bloom-filter-enabled.column.%s\" = \"true\"\n", bf)
		}
	} else if (t.DatabaseScope == "TENANT" || t.DatabaseScope == "") && ((len(t.Columns) > 0 && t.Columns[0].ColumnName == "patient_id") || (len(orderedCols) > 0 && orderedCols[0].ColumnName == "patient_id")) {
		b.WriteString("    \"write.parquet.bloom-filter-enabled.column.patient_id\" = \"true\"\n")
	}
	b.WriteString("  }\n")
	b.WriteString("}")
	return b.String()
}

// stripAtlasHCLComments removes #, //, and /* ... */ comments outside of double-quoted strings.
func stripAtlasHCLComments(src string) (string, error) {
	var b strings.Builder
	b.Grow(len(src))
	inQuotes := false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inQuotes {
			b.WriteByte(ch)
			if ch == '\\' && i+1 < len(src) {
				i++
				b.WriteByte(src[i])
				continue
			}
			if ch == '"' {
				inQuotes = false
			}
			continue
		}
		if ch == '"' {
			inQuotes = true
			b.WriteByte(ch)
			continue
		}
		if ch == '#' || (ch == '/' && i+1 < len(src) && src[i+1] == '/') {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				b.WriteByte('\n')
			}
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			closed := false
			for i+1 < len(src) {
				if src[i] == '*' && src[i+1] == '/' {
					i++
					closed = true
					break
				}
				if src[i] == '\n' {
					b.WriteByte('\n')
				}
				i++
			}
			if !closed {
				return "", fmt.Errorf("unterminated block comment in Atlas HCL")
			}
			continue
		}
		b.WriteByte(ch)
	}
	if inQuotes {
		return "", fmt.Errorf("unterminated string literal in Atlas HCL")
	}
	return b.String(), nil
}

// indexUnquotedHCLBrace returns the byte index of the first '{' in s that is
// outside double-quoted string literals, or -1 if none exists.
func indexUnquotedHCLBrace(s string) int {
	inQuotes := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuotes {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				inQuotes = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuotes = true
		case '{':
			return i
		}
	}
	return -1
}

// findMatchingHCLBrace returns the index of the closing '}' matching the opening '{' at openIdx.
func findMatchingHCLBrace(s string, openIdx int) (int, error) {
	depth := 0
	inQuotes := false
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if inQuotes {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				inQuotes = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuotes = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return -1, fmt.Errorf("unbalanced '{' in Atlas HCL")
}

// unquoteHCLString unquotes a double-quoted HCL string literal (unescaping
// raw HCL template sequences $${ -> ${ and %%{ -> %{ before character unquoting)
// or trims whitespace.
func unquoteHCLString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		decoded := strings.NewReplacer("$${", "${", "%%{", "%{").Replace(s[1 : len(s)-1])
		if unq, err := strconv.Unquote(`"` + decoded + `"`); err == nil {
			return unq
		}
		return decoded
	}
	return s
}

// parseHCLColumnRefList parses "[column.a, column.b]" or `["a", "b"]` into ["a", "b"].
func parseHCLColumnRefList(raw string) ([]string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("expected bracketed column list, got %q", raw)
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil, nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		item := unquoteHCLString(p)
		item = strings.TrimPrefix(item, "column.")
		item = strings.TrimSpace(item)
		if item == "" || !isValidSQLIdentifier(item) {
			return nil, fmt.Errorf("invalid column reference %q in %q", p, raw)
		}
		out = append(out, item)
	}
	return out, nil
}

// parseDorisAutoPartitionSpec parses "date_trunc(`<col>`, '<unit>')" or "date_trunc(<col>, '<unit>')"
// into (column, UPPER_UNIT, nil).
func parseDorisAutoPartitionSpec(spec string) (string, string, error) {
	s := strings.TrimSpace(spec)
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "date_trunc(") || !strings.HasSuffix(s, ")") {
		return "", "", fmt.Errorf("invalid AUTO PARTITION spec %q (expected date_trunc(`<col>`, '<unit>'))", spec)
	}
	inner := s[len("date_trunc(") : len(s)-1]
	parts := strings.Split(inner, ",")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid AUTO PARTITION spec %q (expected 2 arguments to date_trunc)", spec)
	}
	col := strings.TrimSpace(parts[0])
	if len(col) >= 2 && col[0] == '`' && col[len(col)-1] == '`' {
		col = strings.TrimSpace(col[1 : len(col)-1])
	}
	if !isValidSQLIdentifier(col) {
		return "", "", fmt.Errorf("invalid AUTO PARTITION column %q in spec %q", col, spec)
	}
	unit := strings.TrimSpace(parts[1])
	if len(unit) >= 2 && ((unit[0] == '\'' && unit[len(unit)-1] == '\'') || (unit[0] == '"' && unit[len(unit)-1] == '"')) {
		unit = strings.TrimSpace(unit[1 : len(unit)-1])
	}
	upperUnit := strings.ToUpper(unit)
	if upperUnit == "" || !isValidAutoPartitionTimeUnit(upperUnit) {
		return "", "", fmt.Errorf("unsupported AUTO PARTITION time unit %q in spec %q", unit, spec)
	}
	return col, upperUnit, nil
}

// parseHCLKeyValueAssignments parses top-level key = value lines inside a flat HCL block body.
func parseHCLKeyValueAssignments(body string) (map[string]string, error) {
	res := make(map[string]string)
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			return nil, fmt.Errorf("expected key = value assignment, got %q", line)
		}
		k := unquoteHCLString(line[:eqIdx])
		v := strings.TrimSpace(line[eqIdx+1:])
		if k == "" || v == "" {
			return nil, fmt.Errorf("invalid assignment %q", line)
		}
		res[k] = v
	}
	return res, nil
}

// ParseDorisAtlasHCL parses one or more Atlas HCL `table "<name>"` blocks into
// []DorisTableDescriptor values ready for schema inspection and evolution linting
// via LintDorisEvolution / LintDorisSchemaEvolution.
func ParseDorisAtlasHCL(hclContent string) ([]DorisTableDescriptor, error) {
	cleaned, err := stripAtlasHCLComments(hclContent)
	if err != nil {
		return nil, err
	}

	var tables []DorisTableDescriptor
	pos := 0
	for pos < len(cleaned) {
		for pos < len(cleaned) && (cleaned[pos] == ' ' || cleaned[pos] == '\t' || cleaned[pos] == '\n' || cleaned[pos] == '\r') {
			pos++
		}
		if pos >= len(cleaned) {
			break
		}

		openIdx := indexUnquotedHCLBrace(cleaned[pos:])
		if openIdx < 0 {
			return nil, fmt.Errorf("unexpected trailing content in Atlas HCL: %q", strings.TrimSpace(cleaned[pos:]))
		}
		openAbs := pos + openIdx
		header := strings.TrimSpace(cleaned[pos:openAbs])
		closeAbs, err := findMatchingHCLBrace(cleaned, openAbs)
		if err != nil {
			return nil, err
		}
		body := cleaned[openAbs+1 : closeAbs]
		pos = closeAbs + 1

		// Ignore top-level `schema "<name>" { ... }` declarations if present.
		if strings.HasPrefix(header, "schema ") || header == "schema" {
			continue
		}
		if !strings.HasPrefix(header, "table ") {
			return nil, fmt.Errorf("unexpected top-level HCL block %q (expected table \"<name>\")", header)
		}
		tableName := unquoteHCLString(strings.TrimSpace(strings.TrimPrefix(header, "table")))
		if !isValidSQLIdentifier(tableName) {
			return nil, fmt.Errorf("invalid table name %q in Atlas HCL", tableName)
		}

		desc, err := parseDorisAtlasTableBlock(tableName, body)
		if err != nil {
			return nil, fmt.Errorf("table %q: %w", tableName, err)
		}
		tables = append(tables, desc)
	}

	if len(tables) == 0 {
		return nil, fmt.Errorf("no table blocks found in Atlas HCL")
	}
	return tables, nil
}

// parseDorisAtlasTableBlock parses the body of a single `table "<name>" { ... }` block.
func parseDorisAtlasTableBlock(tableName, body string) (DorisTableDescriptor, error) {
	desc := DorisTableDescriptor{
		TableName: tableName,
	}

	colOrder := make([]string, 0)
	colMap := make(map[string]DorisColumnDescriptor)
	var hasPropertiesBlock, hasGroupCommitProp, isStarRocksDialect bool

	i := 0
	for i < len(body) {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		if i >= len(body) {
			break
		}

		// Determine whether the next item is a single-line assignment (key = val)
		// or a block / map assignment containing '{'.
		lineEnd := strings.IndexByte(body[i:], '\n')
		var line string
		if lineEnd < 0 {
			line = body[i:]
		} else {
			line = body[i : i+lineEnd]
		}
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" {
			if lineEnd < 0 {
				break
			}
			i += lineEnd + 1
			continue
		}

		if indexUnquotedHCLBrace(trimmedLine) < 0 {
			eqIdx := strings.IndexByte(trimmedLine, '=')
			if eqIdx <= 0 {
				return desc, fmt.Errorf("unexpected statement %q", trimmedLine)
			}
			k := unquoteHCLString(trimmedLine[:eqIdx])
			v := strings.TrimSpace(trimmedLine[eqIdx+1:])
			switch k {
			case "schema":
				rawSchema := unquoteHCLString(v)
				rawSchema = strings.TrimPrefix(rawSchema, "schema.")
				switch {
				case rawSchema == "terminology":
					desc.DatabaseScope = "GLOBAL_TERMINOLOGY"
				case rawSchema == "terminology_rag":
					desc.DatabaseScope = "GLOBAL_TERMINOLOGY_RAG"
				case rawSchema == "telemetry":
					desc.DatabaseScope = "GLOBAL_TELEMETRY"
				case strings.HasPrefix(rawSchema, "tenant_"):
					desc.DatabaseScope = "TENANT"
				case rawSchema != "" && !strings.Contains(rawSchema, "${"):
					if isReservedGlobalPlatformDatabaseName(rawSchema) {
						return desc, fmt.Errorf("reserved database_name %q cannot be used with GLOBAL_PLATFORM scope", rawSchema)
					}
					desc.DatabaseScope = "GLOBAL_PLATFORM"
					desc.DatabaseName = rawSchema
				default:
					desc.DatabaseScope = "TENANT"
				}
			case "catalog":
				desc.IcebergCatalog = unquoteHCLString(v)
			case "comment":
				desc.Comment = unquoteHCLString(v)
			}
			if lineEnd < 0 {
				break
			}
			i += lineEnd + 1
			continue
		}

		openRel := indexUnquotedHCLBrace(body[i:])
		openAbs := i + openRel
		blockHeader := strings.TrimSpace(body[i:openAbs])
		closeAbs, err := findMatchingHCLBrace(body, openAbs)
		if err != nil {
			return desc, err
		}
		blockBody := body[openAbs+1 : closeAbs]
		i = closeAbs + 1

		if err := applyDorisAtlasSubBlock(&desc, blockHeader, blockBody, &colOrder, colMap, &hasPropertiesBlock, &hasGroupCommitProp, &isStarRocksDialect); err != nil {
			return desc, err
		}
	}

	ukSet := make(map[string]bool, len(desc.UniqueKeyColumns))
	for _, uk := range desc.UniqueKeyColumns {
		ukSet[uk] = true
	}
	partSet := make(map[string]bool, len(desc.PartitionByColumns))
	for _, pk := range desc.PartitionByColumns {
		partSet[pk] = true
	}
	invSet := make(map[string]bool, len(desc.InvertedIndexColumns))
	for _, ic := range desc.InvertedIndexColumns {
		invSet[ic] = true
	}

	cols := make([]DorisColumnDescriptor, 0, len(colOrder))
	for _, name := range colOrder {
		c := colMap[name]
		if ukSet[name] {
			c.IsUniqueKey = true
		}
		if desc.SequenceCol != "" && name == desc.SequenceCol {
			c.IsSequenceCol = true
		}
		if partSet[name] {
			c.IsPartitionKey = true
		}
		if invSet[name] {
			c.InvertedIndex = true
		}
		cols = append(cols, c)
	}
	desc.Columns = cols
	if strings.TrimSpace(desc.AutoPartitionTimeUnit) != "" && len(desc.PartitionByColumns) == 1 {
		if pc, ok := colMap[desc.PartitionByColumns[0]]; ok && pc.Nullable {
			return desc, fmt.Errorf("AUTO PARTITION BY RANGE column %q must be NOT NULL (null = false)", desc.PartitionByColumns[0])
		}
	}

	if desc.SyncTier == "" {
		switch {
		case len(desc.PartitionByColumns) == 1 && desc.PartitionByColumns[0] == "event_month":
			desc.SyncTier = "MONTHLY_PARTITIONED"
		case len(desc.PartitionByColumns) == 1 && desc.PartitionByColumns[0] == "release_id":
			desc.SyncTier = "RELEASE_PARTITIONED"
		case desc.IcebergCatalog != "" && len(desc.UniqueKeyColumns) == 0 && len(desc.DuplicateKeyColumns) == 0:
			desc.SyncTier = "ICEBERG_ONLY"
		default:
			desc.SyncTier = "WHOLE_TABLE"
		}
	}
	if hasPropertiesBlock && !hasGroupCommitProp && !isStarRocksDialect &&
		desc.SyncTier != "ICEBERG_ONLY" &&
		(desc.DatabaseScope == "TENANT" || desc.DatabaseScope == "") {
		desc.DisableGroupCommit = true
	}

	return desc, nil
}

// applyDorisAtlasSubBlock parses a nested block inside `table "<name>" { ... }`
// and updates desc and the column map accordingly.
func applyDorisAtlasSubBlock(
	desc *DorisTableDescriptor,
	blockHeader string,
	blockBody string,
	colOrder *[]string,
	colMap map[string]DorisColumnDescriptor,
	hasPropertiesBlock *bool,
	hasGroupCommitProp *bool,
	isStarRocksDialect *bool,
) error {
	header := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(blockHeader), "="))
	switch {
	case strings.HasPrefix(header, "column "):
		colName := unquoteHCLString(strings.TrimSpace(strings.TrimPrefix(header, "column")))
		if !isValidSQLIdentifier(colName) {
			return fmt.Errorf("invalid column name %q", colName)
		}
		if _, exists := colMap[colName]; exists {
			return fmt.Errorf("duplicate column %q", colName)
		}
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("column %q: %w", colName, err)
		}
		rawType, ok := kv["type"]
		if !ok || rawType == "" {
			return fmt.Errorf("column %q missing type attribute", colName)
		}
		dorisType := normalizeParsedDorisHCLType(rawType)
		nullable := false
		if nullStr, hasNull := kv["null"]; hasNull {
			parsedNull, bErr := strconv.ParseBool(unquoteHCLString(nullStr))
			if bErr != nil {
				return fmt.Errorf("column %q invalid null attribute %q", colName, nullStr)
			}
			nullable = parsedNull
		}
		defVal := ""
		if rawDef, hasDef := kv["default"]; hasDef {
			defVal = unquoteHCLString(rawDef)
		}
		comment := ""
		if rawComment, hasComment := kv["comment"]; hasComment {
			comment = unquoteHCLString(rawComment)
		}
		colDesc := DorisColumnDescriptor{
			ColumnName:     colName,
			ProtoFieldName: colName,
			DorisType:      dorisType,
			Nullable:       nullable,
			DefaultValue:   defVal,
			Comment:        comment,
		}
		if strings.HasPrefix(dorisType, "MAP<") {
			colDesc.IcebergType = dorisColumnIcebergDDLType(dorisType, "")
		} else {
			colDesc.IcebergType = colDesc.CanonicalIcebergSpecType()
		}
		*colOrder = append(*colOrder, colName)
		colMap[colName] = colDesc
		return nil

	case header == "unique_key" || header == "primary_key":
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("%s: %w", header, err)
		}
		colsRaw, ok := kv["columns"]
		if !ok {
			return fmt.Errorf("%s missing columns attribute", header)
		}
		uks, err := parseHCLColumnRefList(colsRaw)
		if err != nil {
			return fmt.Errorf("%s: %w", header, err)
		}
		desc.UniqueKeyColumns = uks
		if header == "primary_key" {
			desc.EnableMoW = true
			*isStarRocksDialect = true
		}
		if mowStr, hasMoW := kv["merge_on_write"]; hasMoW {
			mow, bErr := strconv.ParseBool(unquoteHCLString(mowStr))
			if bErr != nil {
				return fmt.Errorf("%s invalid merge_on_write %q", header, mowStr)
			}
			desc.EnableMoW = mow
		}
		if seqRaw, hasSeq := kv["sequence_col"]; hasSeq {
			seqCol := strings.TrimPrefix(unquoteHCLString(seqRaw), "column.")
			if !isValidSQLIdentifier(seqCol) {
				return fmt.Errorf("%s invalid sequence_col %q", header, seqRaw)
			}
			desc.SequenceCol = seqCol
			desc.SequenceColumn = seqCol
		}
		if ckRaw, hasCK := kv["cluster_key"]; hasCK {
			ckCols, ckErr := parseHCLColumnRefList(ckRaw)
			if ckErr != nil {
				return fmt.Errorf("%s cluster_key: %w", header, ckErr)
			}
			desc.ClusterKey = ckCols
		}
		return nil

	case header == "duplicate_key" || header == "aggregate_key":
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("%s: %w", header, err)
		}
		colsRaw, ok := kv["columns"]
		if !ok {
			return fmt.Errorf("%s missing columns attribute", header)
		}
		dks, err := parseHCLColumnRefList(colsRaw)
		if err != nil {
			return fmt.Errorf("%s: %w", header, err)
		}
		desc.DuplicateKeyColumns = dks
		return nil

	case strings.HasPrefix(header, "key "):
		keyType := strings.ToUpper(unquoteHCLString(strings.TrimSpace(strings.TrimPrefix(header, "key"))))
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("key %q: %w", keyType, err)
		}
		colsRaw, ok := kv["columns"]
		if !ok {
			return fmt.Errorf("key %q missing columns attribute", keyType)
		}
		cols, err := parseHCLColumnRefList(colsRaw)
		if err != nil {
			return fmt.Errorf("key %q: %w", keyType, err)
		}
		switch keyType {
		case "PRIMARY":
			desc.UniqueKeyColumns = cols
			desc.EnableMoW = true
			*isStarRocksDialect = true
		case "UNIQUE":
			desc.UniqueKeyColumns = cols
		case "DUPLICATE", "AGGREGATE":
			desc.DuplicateKeyColumns = cols
		default:
			return fmt.Errorf("unsupported key type %q", keyType)
		}
		if mowStr, hasMoW := kv["merge_on_write"]; hasMoW {
			mow, bErr := strconv.ParseBool(unquoteHCLString(mowStr))
			if bErr != nil {
				return fmt.Errorf("key %q invalid merge_on_write %q", keyType, mowStr)
			}
			desc.EnableMoW = mow
		}
		if seqRaw, hasSeq := kv["sequence_col"]; hasSeq {
			seqCol := strings.TrimPrefix(unquoteHCLString(seqRaw), "column.")
			if !isValidSQLIdentifier(seqCol) {
				return fmt.Errorf("key %q invalid sequence_col %q", keyType, seqRaw)
			}
			desc.SequenceCol = seqCol
			desc.SequenceColumn = seqCol
		}
		if ckRaw, hasCK := kv["cluster_key"]; hasCK {
			ckCols, ckErr := parseHCLColumnRefList(ckRaw)
			if ckErr != nil {
				return fmt.Errorf("key %q cluster_key: %w", keyType, ckErr)
			}
			desc.ClusterKey = ckCols
		}
		return nil

	case header == "distributed_by_hash":
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("distributed_by_hash: %w", err)
		}
		if colsRaw, ok := kv["columns"]; ok {
			dCols, cErr := parseHCLColumnRefList(colsRaw)
			if cErr != nil {
				return fmt.Errorf("distributed_by_hash: %w", cErr)
			}
			desc.DistributionColumns = dCols
			if len(dCols) == 1 {
				desc.DistributedByColumn = dCols[0]
			} else {
				desc.DistributedByColumn = ""
			}
		}
		if bRaw, ok := kv["buckets"]; ok {
			bVal := unquoteHCLString(bRaw)
			if strings.EqualFold(bVal, "auto") {
				desc.AutoBuckets = true
				desc.Buckets = 0
			} else if bVal == "${TENANT_BUCKETS}" {
				desc.AutoBuckets = false
				desc.Buckets = 0
				desc.BucketTier = ""
			} else if bVal == "${TENANT_SMALL_BUCKETS}" {
				desc.AutoBuckets = false
				desc.Buckets = 0
				desc.BucketTier = "TENANT_SMALL_BUCKETS"
			} else if bVal == "${TENANT_CONFIG_BUCKETS}" {
				desc.AutoBuckets = false
				desc.Buckets = 0
				desc.BucketTier = "TENANT_CONFIG_BUCKETS"
			} else {
				n, nErr := strconv.Atoi(bVal)
				if nErr != nil || n <= 0 {
					return fmt.Errorf("distributed_by_hash invalid buckets %q", bRaw)
				}
				desc.Buckets = n
				desc.AutoBuckets = false
			}
		}
		return nil

	case header == "partition_by_range" || header == "partition_by_list":
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("%s: %w", header, err)
		}
		var isAuto bool
		if autoRaw, ok := kv["auto"]; ok {
			parsedAuto, bErr := strconv.ParseBool(strings.ToLower(strings.TrimSpace(unquoteHCLString(autoRaw))))
			if bErr != nil {
				return fmt.Errorf("%s invalid auto attribute %q", header, autoRaw)
			}
			isAuto = parsedAuto
		}
		if colsRaw, ok := kv["columns"]; ok {
			pCols, cErr := parseHCLColumnRefList(colsRaw)
			if cErr != nil {
				return fmt.Errorf("%s: %w", header, cErr)
			}
			desc.PartitionByColumns = pCols
		}
		if specRaw, ok := kv["spec"]; ok {
			spec := strings.TrimSpace(unquoteHCLString(specRaw))
			if isAuto {
				col, unit, sErr := parseDorisAutoPartitionSpec(spec)
				if sErr != nil {
					return fmt.Errorf("%s: %w", header, sErr)
				}
				desc.PartitionByColumns = []string{col}
				desc.AutoPartitionTimeUnit = unit
			} else if len(desc.PartitionByColumns) == 0 && spec != "" {
				if col, unit, sErr := parseDorisAutoPartitionSpec(spec); sErr == nil {
					desc.PartitionByColumns = []string{col}
					desc.AutoPartitionTimeUnit = unit
				} else {
					return fmt.Errorf("%s: unsupported spec %q", header, spec)
				}
			}
		} else if isAuto {
			return fmt.Errorf("%s: auto = true requires spec = \"date_trunc(`<col>`, '<unit>')\"", header)
		}
		return nil

	case header == "partition_by":
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("partition_by: %w", err)
		}
		if specRaw, ok := kv["spec"]; ok {
			desc.IcebergPartitionSpec = unquoteHCLString(specRaw)
		}
		return nil

	case strings.HasPrefix(header, "index "):
		idxName := unquoteHCLString(strings.TrimSpace(strings.TrimPrefix(header, "index")))
		if !isValidSQLIdentifier(idxName) {
			return fmt.Errorf("invalid index name %q", idxName)
		}
		idxDesc, err := parseDorisAtlasIndexBlock(idxName, blockBody)
		if err != nil {
			return err
		}
		desc.Indexes = append(desc.Indexes, idxDesc)
		switch strings.ToUpper(idxDesc.Using) {
		case "INVERTED", "GIN", "BITMAP":
			if u := strings.ToUpper(idxDesc.Using); u == "GIN" || u == "BITMAP" {
				*isStarRocksDialect = true
			}
			desc.InvertedIndexColumns = dedupDorisColumnList(append(desc.InvertedIndexColumns, idxDesc.Columns...))
		case "NGRAM_BF", "NGRAMBF":
			if strings.ToUpper(idxDesc.Using) == "NGRAMBF" {
				*isStarRocksDialect = true
			}
			if gStr, hasG := idxDesc.Properties["gram_size"]; hasG {
				g64, gErr := strconv.ParseInt(strings.TrimSpace(gStr), 10, 32)
				if gErr != nil || g64 < 1 || g64 > 255 {
					return fmt.Errorf("index %q: invalid gram_size %q (must be 1..255)", idxName, gStr)
				}
				if g64 != 3 {
					desc.NgramBfGramSize = int32(g64)
				}
			} else if gStr, hasG := idxDesc.Properties["gram_num"]; hasG {
				g64, gErr := strconv.ParseInt(strings.TrimSpace(gStr), 10, 32)
				if gErr != nil || g64 < 1 || g64 > 255 {
					return fmt.Errorf("index %q: invalid gram_num %q (must be 1..255)", idxName, gStr)
				}
				if g64 != 3 {
					desc.NgramBfGramSize = int32(g64)
				}
			}
			if bfStr, hasBF := idxDesc.Properties["bf_size"]; hasBF {
				bf64, bfErr := strconv.ParseInt(strings.TrimSpace(bfStr), 10, 32)
				if bfErr != nil || bf64 < 64 || bf64 > 65535 {
					return fmt.Errorf("index %q: invalid bf_size %q (must be 64..65535)", idxName, bfStr)
				}
				if bf64 != 1024 {
					desc.NgramBfBfSize = int32(bf64)
				}
			}
			desc.NgramBfColumns = dedupDorisColumnList(append(desc.NgramBfColumns, idxDesc.Columns...))
		case "ANN", "VECTOR":
			if strings.ToUpper(idxDesc.Using) == "VECTOR" {
				*isStarRocksDialect = true
			}
			isGeneratedEmbeddingIdx := idxName == "idx_embedding_hnsw" && len(idxDesc.Columns) == 1 && idxDesc.Columns[0] == "embedding"
			if dimStr, hasDim := idxDesc.Properties["dim"]; hasDim && isGeneratedEmbeddingIdx {
				dim64, dErr := strconv.ParseInt(dimStr, 10, 32)
				if dErr == nil && dim64 > 0 && dim64 <= math.MaxInt32 {
					desc.EmbeddingDimension = int32(dim64)
				}
			}
			if qStr, hasQ := idxDesc.Properties["quantizer"]; hasQ {
				q := strings.ToLower(strings.TrimSpace(qStr))
				if !isValidAnnQuantizer(q) {
					return fmt.Errorf("index %q: invalid quantizer %q", idxName, qStr)
				}
				if isGeneratedEmbeddingIdx {
					desc.AnnQuantizer = q
				}
			}
		}
		return nil

	case header == "properties":
		*hasPropertiesBlock = true
		kv, err := parseHCLKeyValueAssignments(blockBody)
		if err != nil {
			return fmt.Errorf("properties: %w", err)
		}
		var hasDynEnable bool
		var dynEnableRaw string
		for k, rawV := range kv {
			v := unquoteHCLString(rawV)
			switch k {
			case "storage_vault_name", "storage_volume":
				if k == "storage_volume" {
					*isStarRocksDialect = true
				}
				desc.StorageVaultName = v
			case "datacache.enable":
				*isStarRocksDialect = true
			case "colocate_with":
				desc.ColocateGroup = v
			case "enable_unique_key_merge_on_write", "enable_persistent_index":
				if k == "enable_persistent_index" {
					*isStarRocksDialect = true
				}
				if strings.EqualFold(v, "true") {
					desc.EnableMoW = true
				}
			case "function_column.sequence_col":
				if desc.SequenceCol == "" {
					desc.SequenceCol = v
					desc.SequenceColumn = v
				}
			case "file_cache_ttl_seconds":
				if ttl64, tErr := strconv.ParseInt(v, 10, 32); tErr == nil && ttl64 > 0 && ttl64 <= math.MaxInt32 {
					desc.FileCacheTTLSeconds = int32(ttl64)
				}
			case "bloom_filter_columns":
				var bfs []string
				for _, part := range strings.Split(v, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						bfs = append(bfs, trimmed)
					}
				}
				desc.BloomFilterColumns = dedupDorisColumnList(bfs)
			case "sync_tier":
				desc.SyncTier = normalizeSyncTier(v)
			case "dynamic_partition.enable":
				hasDynEnable = true
				dynEnableRaw = strings.TrimSpace(v)
			case "dynamic_partition.time_unit":
				desc.DynamicPartitionTimeUnit = strings.ToUpper(strings.TrimSpace(v))
			case "dynamic_partition.start":
				if start64, sErr := strconv.ParseInt(v, 10, 32); sErr == nil {
					desc.DynamicPartitionStart = int32(start64)
				}
			case "dynamic_partition.end":
				if end64, eErr := strconv.ParseInt(v, 10, 32); eErr == nil {
					desc.DynamicPartitionEnd = int32(end64)
				}
			case "dynamic_partition.prefix":
				desc.DynamicPartitionPrefix = strings.TrimSpace(v)
			case "dynamic_partition.create_history_partition":
				chp, bErr := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v)))
				if bErr != nil {
					return fmt.Errorf("properties: invalid dynamic_partition.create_history_partition %q", v)
				}
				desc.DynamicPartitionCreateHistoryPartition = &chp
			case "dynamic_partition.history_partition_num":
				hpn64, hErr := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
				if hErr != nil || hpn64 <= 0 || hpn64 > math.MaxInt32 {
					return fmt.Errorf("properties: invalid dynamic_partition.history_partition_num %q", v)
				}
				desc.DynamicPartitionHistoryPartitionNum = int32(hpn64)
			case "store_row_column":
				src, bErr := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v)))
				if bErr != nil {
					return fmt.Errorf("properties: invalid store_row_column %q", v)
				}
				desc.StoreRowColumn = src
			case "row_store_columns":
				var rsc []string
				for _, part := range strings.Split(v, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						rsc = append(rsc, trimmed)
					}
				}
				desc.RowStoreColumns = dedupDorisColumnList(rsc)
			case "group_commit_interval_ms":
				*hasGroupCommitProp = true
				ms64, mErr := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
				if mErr != nil || ms64 <= 0 || ms64 > math.MaxInt32 {
					return fmt.Errorf("properties: invalid group_commit_interval_ms %q", v)
				}
				desc.GroupCommitIntervalMs = int32(ms64)
			case "compaction_policy":
				cp := strings.ToLower(strings.TrimSpace(v))
				if !isValidCompactionPolicy(cp) {
					return fmt.Errorf("properties: invalid compaction_policy %q", v)
				}
				desc.CompactionPolicy = cp
			case "light_schema_change":
				lsc, bErr := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v)))
				if bErr != nil {
					return fmt.Errorf("properties: invalid light_schema_change %q", v)
				}
				desc.LightSchemaChange = &lsc
			}
		}
		if hasDynEnable {
			if strings.EqualFold(dynEnableRaw, "false") {
				if desc.DynamicPartitionTimeUnit != "" {
					desc.DynamicPartitionDisabled = true
				}
			} else if strings.EqualFold(dynEnableRaw, "true") {
				desc.DynamicPartitionDisabled = false
			} else {
				return fmt.Errorf("properties: invalid dynamic_partition.enable %q (expected \"true\" or \"false\")", dynEnableRaw)
			}
		}
		return nil

	default:
		return fmt.Errorf("unsupported HCL block %q", blockHeader)
	}
}

// parseDorisAtlasIndexBlock parses an `index "<name>" { ... }` block body.
func parseDorisAtlasIndexBlock(idxName, body string) (DorisIndexDescriptor, error) {
	idx := DorisIndexDescriptor{
		Name:       idxName,
		Properties: make(map[string]string),
	}
	var outerLines []string
	i := 0
	for i < len(body) {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r') {
			i++
		}
		if i >= len(body) {
			break
		}
		lineEnd := strings.IndexByte(body[i:], '\n')
		var line string
		if lineEnd < 0 {
			line = body[i:]
		} else {
			line = body[i : i+lineEnd]
		}
		trimmed := strings.TrimSpace(line)
		if indexUnquotedHCLBrace(trimmed) >= 0 {
			openRel := indexUnquotedHCLBrace(body[i:])
			openAbs := i + openRel
			subHeader := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body[i:openAbs]), "="))
			closeAbs, err := findMatchingHCLBrace(body, openAbs)
			if err != nil {
				return idx, fmt.Errorf("index %q: %w", idxName, err)
			}
			subBody := body[openAbs+1 : closeAbs]
			i = closeAbs + 1
			if subHeader != "properties" {
				return idx, fmt.Errorf("index %q: unsupported sub-block %q", idxName, subHeader)
			}
			propsKV, err := parseHCLKeyValueAssignments(subBody)
			if err != nil {
				return idx, fmt.Errorf("index %q properties: %w", idxName, err)
			}
			for k, v := range propsKV {
				idx.Properties[k] = unquoteHCLString(v)
			}
			continue
		}
		outerLines = append(outerLines, trimmed)
		if lineEnd < 0 {
			break
		}
		i += lineEnd + 1
	}

	kv, err := parseHCLKeyValueAssignments(strings.Join(outerLines, "\n"))
	if err != nil {
		return idx, fmt.Errorf("index %q: %w", idxName, err)
	}
	for k, rawV := range kv {
		switch k {
		case "columns":
			cols, cErr := parseHCLColumnRefList(rawV)
			if cErr != nil {
				return idx, fmt.Errorf("index %q: %w", idxName, cErr)
			}
			idx.Columns = cols
		case "using":
			idx.Using = strings.ToUpper(unquoteHCLString(rawV))
		default:
			idx.Properties[k] = unquoteHCLString(rawV)
		}
	}
	return idx, nil
}

// generateDorisHCLFiles emits <prefix>_doris.hcl and <prefix>_iceberg.hcl
// for all Doris/Iceberg tables in the proto file (or consolidates to opts.OutputFile if valid).
func generateDorisHCLFiles(gen *protogen.Plugin, file *protogen.File, opts *Options, tables []*dorisTableIR) error {
	outOverride := ""
	if opts != nil {
		outOverride = opts.OutputFile
	}
	return generateConsolidatedDorisHCLFiles(gen, []*protogen.File{file}, tables, outOverride)
}

func generateConsolidatedDorisHCLFiles(gen *protogen.Plugin, files []*protogen.File, tables []*dorisTableIR, outputFile string) error {
	if len(files) == 0 || len(tables) == 0 {
		return nil
	}
	var dorisBlocks []ddlBlock
	var icebergBlocks []ddlBlock

	for _, tbl := range tables {
		if hcl := tbl.Descriptor.BuildDorisAtlasHCL("", 0); hcl != "" {
			dorisBlocks = append(dorisBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            hcl,
			})
		}
		if hcl := tbl.Descriptor.BuildIcebergAtlasHCL(""); hcl != "" {
			icebergBlocks = append(icebergBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            hcl,
			})
		}
	}

	if outputFile != "" && len(dorisBlocks) > 0 && len(icebergBlocks) > 0 {
		return fmt.Errorf("output_file %q cannot consolidate both Doris and Iceberg HCL outputs", outputFile)
	}

	sources := make([]string, 0, len(files))
	for _, f := range files {
		sources = append(sources, f.Desc.Path())
	}
	sourceDesc := strings.Join(sources, ", ")

	writeHCL := func(defaultSuffix, backendLabel string, blocks []ddlBlock) error {
		filename, err := resolveOutputFilename(files[0].GeneratedFilenamePrefix, defaultSuffix, outputFile)
		if err != nil {
			return err
		}
		g := gen.NewGeneratedFile(filename, "")
		g.P("# Code generated by proto2type. DO NOT EDIT.")
		g.P("# source: ", sourceDesc)
		g.P("# backend: ", backendLabel, " (hcl)")
		g.P()
		for i, blk := range blocks {
			if i > 0 {
				g.P()
			}
			g.P("# ", blk.goName, " (", blk.tableName, ")")
			if blk.writerService != "" {
				g.P("# writer_service: ", blk.writerService)
			}
			if len(blk.readerServices) > 0 {
				g.P("# reader_services: ", strings.Join(blk.readerServices, ", "))
			}
			g.P(blk.sql)
		}
		return nil
	}

	if len(dorisBlocks) > 0 {
		if err := writeHCL("_doris.hcl", "doris", dorisBlocks); err != nil {
			return err
		}
	}
	if len(icebergBlocks) > 0 {
		if err := writeHCL("_iceberg.hcl", "iceberg", icebergBlocks); err != nil {
			return err
		}
	}
	return nil
}

// generateStarRocksHCLFile emits <prefix>_starrocks.hcl for all StarRocks tables in the proto file.
func generateStarRocksHCLFile(gen *protogen.Plugin, file *protogen.File, opts *Options, tables []*dorisTableIR) error {
	outOverride := ""
	if opts != nil {
		outOverride = opts.OutputFile
	}
	return generateConsolidatedStarRocksHCLFile(gen, []*protogen.File{file}, tables, outOverride)
}

func generateConsolidatedStarRocksHCLFile(gen *protogen.Plugin, files []*protogen.File, tables []*dorisTableIR, outputFile string) error {
	if len(files) == 0 {
		return nil
	}
	var srBlocks []ddlBlock
	for _, tbl := range tables {
		if hcl := tbl.Descriptor.BuildStarRocksAtlasHCL("", 0); hcl != "" {
			srBlocks = append(srBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            hcl,
			})
		}
	}
	if len(srBlocks) == 0 {
		return nil
	}
	srFilename, err := resolveOutputFilename(files[0].GeneratedFilenamePrefix, "_starrocks.hcl", outputFile)
	if err != nil {
		return err
	}
	sources := make([]string, 0, len(files))
	for _, f := range files {
		sources = append(sources, f.Desc.Path())
	}
	sg := gen.NewGeneratedFile(srFilename, "")
	sg.P("# Code generated by proto2type. DO NOT EDIT.")
	sg.P("# source: ", strings.Join(sources, ", "))
	sg.P("# backend: starrocks (hcl)")
	sg.P()

	for i, blk := range srBlocks {
		if i > 0 {
			sg.P()
		}
		sg.P("# ", blk.goName, " (", blk.tableName, ")")
		if blk.writerService != "" {
			sg.P("# writer_service: ", blk.writerService)
		}
		if len(blk.readerServices) > 0 {
			sg.P("# reader_services: ", strings.Join(blk.readerServices, ", "))
		}
		sg.P(blk.sql)
	}
	return nil
}

// emitDorisAtlasHCLRuntimeHelpers emits BuildDorisAtlasHCL, BuildIcebergAtlasHCL,
// and ParseDorisAtlasHCL into a generated *_doris.type.go file.
func emitDorisAtlasHCLRuntimeHelpers(g *protogen.GeneratedFile) {
	fmtErrorf := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "fmt", GoName: "Errorf"})
	fmtSprintf := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "fmt", GoName: "Sprintf"})
	mathMaxInt32 := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "math", GoName: "MaxInt32"})
	sortStrings := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "sort", GoName: "Strings"})
	strconvAtoi := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "Atoi"})
	strconvItoa := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "Itoa"})
	strconvParseBool := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "ParseBool"})
	strconvParseInt := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "ParseInt"})
	strconvQuote := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "Quote"})
	strconvUnquote := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strconv", GoName: "Unquote"})
	stringsBuilder := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "Builder"})
	stringsContains := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "Contains"})
	stringsEqualFold := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "EqualFold"})
	stringsHasPrefix := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "HasPrefix"})
	stringsHasSuffix := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "HasSuffix"})
	stringsIndexByte := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "IndexByte"})
	stringsJoin := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "Join"})
	stringsNewReplacer := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "NewReplacer"})
	stringsReplaceAll := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "ReplaceAll"})
	stringsSplit := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "Split"})
	stringsToLower := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "ToLower"})
	stringsToUpper := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "ToUpper"})
	stringsTrimPrefix := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "TrimPrefix"})
	stringsTrimSpace := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "TrimSpace"})
	stringsTrimSuffix := g.QualifiedGoIdent(protogen.GoIdent{GoImportPath: "strings", GoName: "TrimSuffix"})

	g.P("func quoteDorisHCLString(s string) string {")
	g.P("\treturn ", strconvQuote, "(", stringsNewReplacer, "(\"${\", \"$${\", \"%{\", \"%%{\").Replace(s))")
	g.P("}")
	g.P()

	g.P("func dorisTypeToAtlasHCLType(dorisType string) string {")
	g.P("\tdt := ", stringsTrimSpace, "(dorisType)")
	g.P("\tif dt == \"\" {")
	g.P("\t\treturn \"varchar(256)\"")
	g.P("\t}")
	g.P("\tlower := ", stringsToLower, "(dt)")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \", \", \",\")")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \",\", \", \")")
	g.P("\treturn lower")
	g.P("}")
	g.P()

	g.P("func dorisColumnIcebergHCLType(dorisType, icebergType string) string {")
	g.P("\tupperIT := ", stringsToUpper, "(", stringsTrimSpace, "(icebergType))")
	g.P("\tif upperIT == \"\" || isDorisAbstractIcebergSpecType(upperIT) {")
	g.P("\t\tdt := ", stringsToUpper, "(", stringsTrimSpace, "(dorisType))")
	g.P("\t\tswitch dt {")
	g.P("\t\tcase \"JSON\", \"JSONB\", \"VARIANT\", \"STRING\", \"TEXT\":")
	g.P("\t\t\treturn \"string\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tddlType := dorisColumnIcebergDDLType(dorisType, icebergType)")
	g.P("\tlower := ", stringsToLower, "(", stringsTrimSpace, "(ddlType))")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \", \", \",\")")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \",\", \", \")")
	g.P("\treturn lower")
	g.P("}")
	g.P()

	g.P("func dorisColumnStarRocksHCLType(dorisType, icebergType string) string {")
	g.P("\tddlType := dorisColumnStarRocksDDLType(dorisType, icebergType)")
	g.P("\tif ddlType == \"\" {")
	g.P("\t\treturn \"varchar(256)\"")
	g.P("\t}")
	g.P("\tlower := ", stringsToLower, "(", stringsTrimSpace, "(ddlType))")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \", \", \",\")")
	g.P("\tlower = ", stringsReplaceAll, "(lower, \",\", \", \")")
	g.P("\treturn lower")
	g.P("}")
	g.P()

	g.P("func resolveDorisColumnDefaultValue(c DorisColumnDescriptor) (string, bool) {")
	g.P("\tif !c.Nullable {")
	g.P("\t\tupperType := ", stringsToUpper, "(", stringsTrimSpace, "(c.DorisType))")
	g.P("\t\tif c.DefaultValue != \"\" {")
	g.P("\t\t\treturn c.DefaultValue, true")
	g.P("\t\t}")
	g.P("\t\tif isDorisArrayStructType(upperType) {")
	g.P("\t\t\treturn \"\", false")
	g.P("\t\t}")
	g.P("\t\tif ", stringsHasPrefix, "(upperType, \"ARRAY<\") && c.ColumnName != \"embedding\" {")
	g.P("\t\t\treturn \"[]\", true")
	g.P("\t\t}")
	g.P("\t\tif c.ColumnName == \"record_status\" {")
	g.P("\t\t\treturn \"ACTIVE\", true")
	g.P("\t\t}")
	g.P("\t\tif c.IsSequenceCol {")
	g.P("\t\t\treturn \"0\", true")
	g.P("\t\t}")
	g.P("\t\tif upperType == \"BOOLEAN\" && !c.IsUniqueKey {")
	g.P("\t\t\treturn \"false\", true")
	g.P("\t\t}")
	g.P("\t\tif (upperType == \"SMALLINT\" || upperType == \"INT\") && !c.IsUniqueKey && (", stringsHasSuffix, "(c.ColumnName, \"_count\") || c.ColumnName == \"display_order\") {")
	g.P("\t\t\treturn \"0\", true")
	g.P("\t\t}")
	g.P("\t\tif upperType == \"DOUBLE\" && !c.IsUniqueKey && c.ColumnName == \"additive_offset\" {")
	g.P("\t\t\treturn \"0.0\", true")
	g.P("\t\t}")
	g.P("\t\treturn \"\", false")
	g.P("\t}")
	g.P("\tif c.DefaultValue != \"\" {")
	g.P("\t\treturn c.DefaultValue, true")
	g.P("\t}")
	g.P("\treturn \"\", false")
	g.P("}")
	g.P()

	g.P("func formatAtlasHCLColRefList(cols []string) string {")
	g.P("\trefs := make([]string, len(cols))")
	g.P("\tfor i, c := range cols {")
	g.P("\t\trefs[i] = \"column.\" + c")
	g.P("\t}")
	g.P("\treturn \"[\" + ", stringsJoin, "(refs, \", \") + \"]\"")
	g.P("}")
	g.P()

	g.P("func formatAtlasHCLPropKey(k string) string {")
	g.P("\tif isValidDorisSQLIdentifier(k) {")
	g.P("\t\treturn k")
	g.P("\t}")
	g.P("\treturn ", fmtSprintf, "(\"%q\", k)")
	g.P("}")
	g.P()

	g.P("// BuildDorisAtlasHCL renders a deterministic Atlas HCL table block for this")
	g.P("// Apache Doris 4.x table descriptor.")
	g.P("func (t DorisTableDescriptor) BuildDorisAtlasHCL(tenantSlug string, buckets int) string {")
	g.P("\tif !validateDorisDescriptor(t) || t.SyncTier == \"ICEBERG_ONLY\" {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar uks []string")
	g.P("\tif len(t.UniqueKeyColumns) > 0 {")
	g.P("\t\tuks = dedupDorisColumnList(t.UniqueKeyColumns)")
	g.P("\t} else {")
	g.P("\t\tfor _, c := range t.Columns {")
	g.P("\t\t\tif c.IsUniqueKey {")
	g.P("\t\t\t\tuks = append(uks, c.ColumnName)")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\tuks = dedupDorisColumnList(uks)")
	g.P("\t}")
	g.P("\tdupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)")
	g.P("\tngramCols := dedupDorisColumnList(t.NgramBfColumns)")
	g.P("\tbloomCols := dedupDorisColumnList(t.BloomFilterColumns)")
	g.P("\tif t.DatabaseScope == \"GLOBAL_TERMINOLOGY\" && t.SyncTier == \"RELEASE_PARTITIONED\" && len(uks) == 0 && len(dupKeys) == 0 {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\torderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, true)")
	g.P("\tif len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {")
	g.P("\t\tcp := make([]DorisColumnDescriptor, len(orderedCols))")
	g.P("\t\tcopy(cp, orderedCols)")
	g.P("\t\tcp[0].Nullable = false")
	g.P("\t\torderedCols = cp")
	g.P("\t}")
	g.P("\tcolTypes := make(map[string]string, len(orderedCols))")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tcolTypes[c.ColumnName] = ", stringsToUpper, "(", stringsTrimSpace, "(c.DorisType))")
	g.P("\t}")
	g.P("\tfor _, uk := range uks {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[uk]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, dk := range dupKeys {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[dk]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {")
	g.P("\t\tif !isDorisKeyEligibleType(orderedCols[0].DorisType) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar distCols []string")
	g.P("\tif len(t.DistributionColumns) > 0 {")
	g.P("\t\tdistCols = dedupDorisColumnList(t.DistributionColumns)")
	g.P("\t} else if t.DistributedByColumn != \"\" {")
	g.P("\t\tdistCols = []string{t.DistributedByColumn}")
	g.P("\t} else if len(uks) > 0 {")
	g.P("\t\tif len(uks) > 1 && uks[0] == \"tenant_id\" {")
	g.P("\t\t\tdistCols = []string{uks[1]}")
	g.P("\t\t} else {")
	g.P("\t\t\tdistCols = []string{uks[0]}")
	g.P("\t\t}")
	g.P("\t} else if len(dupKeys) > 0 {")
	g.P("\t\tdistCols = []string{dupKeys[0]}")
	g.P("\t} else if len(orderedCols) > 0 {")
	g.P("\t\tdistCols = []string{orderedCols[0].ColumnName}")
	g.P("\t}")
	g.P("\tfor _, dc := range distCols {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[dc]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tslug, ok := sanitizeDorisTenantSlug(tenantSlug)")
	g.P("\tif !ok {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar schemaRef string")
	g.P("\tswitch t.DatabaseScope {")
	g.P("\tcase \"GLOBAL_TERMINOLOGY\":")
	g.P("\t\tschemaRef = \"schema.terminology\"")
	g.P("\tcase \"GLOBAL_TERMINOLOGY_RAG\":")
	g.P("\t\tschemaRef = \"schema.terminology_rag\"")
	g.P("\tcase \"GLOBAL_TELEMETRY\":")
	g.P("\t\tschemaRef = \"schema.telemetry\"")
	g.P("\tcase \"GLOBAL_PLATFORM\":")
	g.P("\t\tschemaRef = \"schema.\" + ", stringsTrimSpace, "(t.DatabaseName)")
	g.P("\tdefault:")
	g.P("\t\tif slug == \"${TENANT_SLUG}\" {")
	g.P("\t\t\tschemaRef = `\"schema.tenant_` + slug + `\"`")
	g.P("\t\t} else {")
	g.P("\t\t\tschemaRef = \"schema.tenant_\" + slug")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar bucketsExpr string")
	g.P("\tif buckets > 0 {")
	g.P("\t\tbucketsExpr = ", strconvItoa, "(buckets)")
	g.P("\t} else if t.Buckets > 0 {")
	g.P("\t\tbucketsExpr = ", strconvItoa, "(t.Buckets)")
	g.P("\t} else if t.AutoBuckets {")
	g.P("\t\tbucketsExpr = `\"auto\"`")
	g.P("\t} else {")
	g.P("\t\tswitch t.DatabaseScope {")
	g.P("\t\tcase \"GLOBAL_TERMINOLOGY\":")
	g.P("\t\t\tbucketsExpr = \"1\"")
	g.P("\t\tcase \"GLOBAL_TERMINOLOGY_RAG\", \"GLOBAL_TELEMETRY\":")
	g.P("\t\t\tbucketsExpr = \"8\"")
	g.P("\t\tcase \"GLOBAL_PLATFORM\":")
	g.P("\t\t\tbucketsExpr = `\"auto\"`")
	g.P("\t\tdefault:")
	g.P("\t\t\tbucketsExpr = ", fmtSprintf, "(\"%q\", tenantDorisBucketPlaceholder(t.BucketTier))")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tpartCols := effectiveDorisPhysicalPartitionCols(t)")
	g.P("\tdynUnit := ", stringsToUpper, "(", stringsTrimSpace, "(t.DynamicPartitionTimeUnit))")
	g.P("\tif dynUnit != \"\" && (len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]])) {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tautoUnit := ", stringsToUpper, "(", stringsTrimSpace, "(t.AutoPartitionTimeUnit))")
	g.P("\tif autoUnit != \"\" {")
	g.P("\t\tif dynUnit != \"\" || len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t\tfor _, c := range orderedCols {")
	g.P("\t\t\tif c.ColumnName == partCols[0] && c.Nullable {")
	g.P("\t\t\t\treturn \"\"")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tseqCol := ", stringsTrimSpace, "(t.SequenceCol)")
	g.P("\tif seqCol == \"\" {")
	g.P("\t\tseqCol = ", stringsTrimSpace, "(t.SequenceColumn)")
	g.P("\t}")
	g.P("\tif seqCol == \"\" {")
	g.P("\t\tfor _, c := range orderedCols {")
	g.P("\t\t\tif c.IsSequenceCol {")
	g.P("\t\t\t\tseqCol = c.ColumnName")
	g.P("\t\t\t\tbreak")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar b ", stringsBuilder)
	g.P("\tb.WriteString(", fmtSprintf, "(\"table %q {\\n\", t.TableName))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"  schema = %s\\n\", schemaRef))")
	g.P("\tif t.Comment != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  comment = %s\\n\", quoteDorisHCLString(t.Comment)))")
	g.P("\t}")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  column %q {\\n\", c.ColumnName))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    type = %s\\n\", dorisTypeToAtlasHCLType(c.DorisType)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    null = %t\\n\", c.Nullable))")
	g.P("\t\tif defVal, hasDef := resolveDorisColumnDefaultValue(c); hasDef {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    default = %s\\n\", quoteDorisHCLString(defVal)))")
	g.P("\t\t}")
	g.P("\t\tif c.Comment != \"\" {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    comment = %s\\n\", quoteDorisHCLString(c.Comment)))")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(uks) > 0 {")
	g.P("\t\tb.WriteString(\"  unique_key {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(uks)))")
	g.P("\t\tb.WriteString(\"    merge_on_write = true\\n\")")
	g.P("\t\tif seqCol != \"\" {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    sequence_col = column.%s\\n\", seqCol))")
	g.P("\t\t}")
	g.P("\t\tif len(t.ClusterKey) > 0 {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    cluster_key = %s\\n\", formatAtlasHCLColRefList(dedupDorisColumnList(t.ClusterKey))))")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t} else {")
	g.P("\t\tdkCols := dupKeys")
	g.P("\t\tif len(dkCols) == 0 && len(orderedCols) > 0 {")
	g.P("\t\t\tdkCols = []string{orderedCols[0].ColumnName}")
	g.P("\t\t}")
	g.P("\t\tif len(dkCols) > 0 {")
	g.P("\t\t\tb.WriteString(\"  duplicate_key {\\n\")")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(dkCols)))")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif len(distCols) > 0 {")
	g.P("\t\tb.WriteString(\"  distributed_by_hash {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(distCols)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    buckets = %s\\n\", bucketsExpr))")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(partCols) > 0 {")
	g.P("\t\tif autoUnit != \"\" {")
	g.P("\t\t\tb.WriteString(\"  partition_by_range {\\n\")")
	g.P("\t\t\tb.WriteString(\"    auto = true\\n\")")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    spec = \\\"date_trunc(`%s`, '%s')\\\"\\n\", partCols[0], ", stringsToLower, "(autoUnit)))")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t} else {")
	g.P("\t\t\tpartBlock := \"partition_by_list\"")
	g.P("\t\t\tif ", stringsHasPrefix, "(colTypes[partCols[0]], \"DATE\") || dynUnit != \"\" {")
	g.P("\t\t\t\tpartBlock = \"partition_by_range\"")
	g.P("\t\t\t}")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"  %s {\\n\", partBlock))")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(partCols)))")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\temittedIdx := make(map[string]bool)")
	g.P("\tseenInv := make(map[string]bool)")
	g.P("\tvar invCols []string")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tif c.InvertedIndex && !seenInv[c.ColumnName] {")
	g.P("\t\t\tseenInv[c.ColumnName] = true")
	g.P("\t\t\tinvCols = append(invCols, c.ColumnName)")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, colName := range t.InvertedIndexColumns {")
	g.P("\t\tif colName != \"\" && !seenInv[colName] {")
	g.P("\t\t\tseenInv[colName] = true")
	g.P("\t\t\tinvCols = append(invCols, colName)")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, idxCol := range invCols {")
	g.P("\t\tif colTypes[idxCol] == \"TEXT\" {")
	g.P("\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_bm25\", idxCol)")
	g.P("\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", idxCol))")
	g.P("\t\t\tb.WriteString(\"    using = \\\"INVERTED\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\tb.WriteString(\"      parser = \\\"english\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"      support_phrase = \\\"true\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"      lower_case = \\\"true\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t} else {")
	g.P("\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_%s\", t.TableName, idxCol)")
	g.P("\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", idxCol))")
	g.P("\t\t\tb.WriteString(\"    using = \\\"INVERTED\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, ngCol := range ngramCols {")
	g.P("\t\tidxName := ", fmtSprintf, "(\"idx_ngram_%s_%s\", t.TableName, ngCol)")
	g.P("\t\temittedIdx[idxName] = true")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", ngCol))")
	g.P("\t\tb.WriteString(\"    using = \\\"NGRAM_BF\\\"\\n\")")
	g.P("\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"      gram_size = \\\"%d\\\"\\n\", resolveDorisNgramBfGramSize(t.NgramBfGramSize)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"      bf_size = \\\"%d\\\"\\n\", resolveDorisNgramBfBfSize(t.NgramBfBfSize)))")
	g.P("\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(uks) == 0 {")
	g.P("\t\tif embDim, hasEmb := resolveDorisEmbeddingDimension(t); hasEmb {")
	g.P("\t\t\tfor _, c := range orderedCols {")
	g.P("\t\t\t\tif c.ColumnName == \"embedding\" && !c.Nullable && colTypes[c.ColumnName] == \"ARRAY<FLOAT>\" {")
	g.P("\t\t\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_hnsw\", c.ColumnName)")
	g.P("\t\t\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", c.ColumnName))")
	g.P("\t\t\t\t\tb.WriteString(\"    using = \\\"ANN\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"      index_type = \\\"hnsw\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"      metric_type = \\\"l2_distance\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"      dim = \\\"%d\\\"\\n\", embDim))")
	g.P("\t\t\t\t\tif q := ", stringsToLower, "(", stringsTrimSpace, "(t.AnnQuantizer)); q != \"\" {")
	g.P("\t\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"      quantizer = %q\\n\", q))")
	g.P("\t\t\t\t\t}")
	g.P("\t\t\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, idx := range t.Indexes {")
	g.P("\t\tif idx.Name == \"\" || emittedIdx[idx.Name] || len(idx.Columns) == 0 {")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\temittedIdx[idx.Name] = true")
	g.P("\t\tusing := idx.Using")
	g.P("\t\tif using == \"\" {")
	g.P("\t\t\tusing = \"INVERTED\"")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idx.Name))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(idx.Columns)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    using = %q\\n\", using))")
	g.P("\t\tif len(idx.Properties) > 0 {")
	g.P("\t\t\tkeys := make([]string, 0, len(idx.Properties))")
	g.P("\t\t\tfor k := range idx.Properties {")
	g.P("\t\t\t\tkeys = append(keys, k)")
	g.P("\t\t\t}")
	g.P("\t\t\t", sortStrings, "(keys)")
	g.P("\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\tfor _, k := range keys {")
	g.P("\t\t\t\tb.WriteString(", fmtSprintf, "(\"      %s = %q\\n\", formatAtlasHCLPropKey(k), idx.Properties[k]))")
	g.P("\t\t\t}")
	g.P("\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  properties = {\\n\")")
	g.P("\tif t.StorageVaultName != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    storage_vault_name = %q\\n\", t.StorageVaultName))")
	g.P("\t}")
	g.P("\tb.WriteString(\"    compression = \\\"zstd\\\"\\n\")")
	g.P("\tif len(uks) > 0 || t.EnableMoW {")
	g.P("\t\tb.WriteString(\"    enable_unique_key_merge_on_write = \\\"true\\\"\\n\")")
	g.P("\t}")
	g.P("\tif seqCol != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    \\\"function_column.sequence_col\\\" = %q\\n\", seqCol))")
	g.P("\t}")
	g.P("\tif t.ColocateGroup != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    colocate_with = %q\\n\", t.ColocateGroup))")
	g.P("\t}")
	g.P("\tif t.FileCacheTTLSeconds > 0 {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    file_cache_ttl_seconds = \\\"%d\\\"\\n\", t.FileCacheTTLSeconds))")
	g.P("\t}")
	g.P("\tif !t.DisableGroupCommit {")
	g.P("\t\tif t.GroupCommitIntervalMs > 0 {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    group_commit_interval_ms = \\\"%d\\\"\\n\", t.GroupCommitIntervalMs))")
	g.P("\t\t} else if t.DatabaseScope == \"TENANT\" || t.DatabaseScope == \"\" {")
	g.P("\t\t\tb.WriteString(\"    group_commit_interval_ms = \\\"2000\\\"\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif t.StoreRowColumn {")
	g.P("\t\tb.WriteString(\"    store_row_column = \\\"true\\\"\\n\")")
	g.P("\t\tif rsCols := dedupDorisColumnList(t.RowStoreColumns); len(rsCols) > 0 {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    row_store_columns = %q\\n\", ", stringsJoin, "(rsCols, \",\")))")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif cp := ", stringsToLower, "(", stringsTrimSpace, "(t.CompactionPolicy)); cp != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    compaction_policy = %q\\n\", cp))")
	g.P("\t}")
	g.P("\tif t.LightSchemaChange != nil {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    light_schema_change = \\\"%t\\\"\\n\", *t.LightSchemaChange))")
	g.P("\t}")
	g.P("\tif len(bloomCols) > 0 {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    bloom_filter_columns = %q\\n\", ", stringsJoin, "(bloomCols, \", \")))")
	g.P("\t}")
	g.P("\tappendDorisHCLDynamicPartitionProperties(&b, t, bucketsExpr)")
	g.P("\tif t.SyncTier == \"INTERNAL_ONLY\" {")
	g.P("\t\tb.WriteString(\"    sync_tier = \\\"INTERNAL_ONLY\\\"\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  }\\n\")")
	g.P("\tb.WriteString(\"}\")")
	g.P("\treturn b.String()")
	g.P("}")
	g.P()
	g.P("func appendDorisHCLDynamicPartitionProperties(b *", stringsBuilder, ", t DorisTableDescriptor, _ string) {")
	g.P("\tdynUnit := ", stringsToUpper, "(", stringsTrimSpace, "(t.DynamicPartitionTimeUnit))")
	g.P("\tif dynUnit == \"\" {")
	g.P("\t\treturn")
	g.P("\t}")
	g.P("\tdynPrefix := ", stringsTrimSpace, "(t.DynamicPartitionPrefix)")
	g.P("\tif dynPrefix == \"\" {")
	g.P("\t\tdynPrefix = \"p\"")
	g.P("\t}")
	g.P("\tenableVal := \"true\"")
	g.P("\tif t.DynamicPartitionDisabled {")
	g.P("\t\tenableVal = \"false\"")
	g.P("\t}")
	g.P("\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.enable\\\" = %q\\n\", enableVal))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.time_unit\\\" = %q\\n\", dynUnit))")
	g.P("\tif t.DynamicPartitionStart < 0 {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.start\\\" = \\\"%d\\\"\\n\", t.DynamicPartitionStart))")
	g.P("\t}")
	g.P("\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.end\\\" = \\\"%d\\\"\\n\", t.DynamicPartitionEnd))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.prefix\\\" = %q\\n\", dynPrefix))")
	g.P("\tif t.DynamicPartitionCreateHistoryPartition != nil {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.create_history_partition\\\" = \\\"%t\\\"\\n\", *t.DynamicPartitionCreateHistoryPartition))")
	g.P("\t}")
	g.P("\tif t.DynamicPartitionHistoryPartitionNum > 0 {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    \\\"dynamic_partition.history_partition_num\\\" = \\\"%d\\\"\\n\", t.DynamicPartitionHistoryPartitionNum))")
	g.P("\t}")
	g.P("}")
	g.P()

	g.P("// BuildStarRocksAtlasHCL renders a deterministic Atlas HCL table block for this")
	g.P("// StarRocks 4.x table descriptor.")
	g.P("func (t DorisTableDescriptor) BuildStarRocksAtlasHCL(tenantSlug string, buckets int) string {")
	g.P("\tif !validateDorisDescriptor(t) || t.SyncTier == \"ICEBERG_ONLY\" {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar uks []string")
	g.P("\tif len(t.UniqueKeyColumns) > 0 {")
	g.P("\t\tuks = dedupDorisColumnList(t.UniqueKeyColumns)")
	g.P("\t} else {")
	g.P("\t\tfor _, c := range t.Columns {")
	g.P("\t\t\tif c.IsUniqueKey {")
	g.P("\t\t\t\tuks = append(uks, c.ColumnName)")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\tuks = dedupDorisColumnList(uks)")
	g.P("\t}")
	g.P("\tdupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)")
	g.P("\tngramCols := dedupDorisColumnList(t.NgramBfColumns)")
	g.P("\tbloomCols := dedupDorisColumnList(t.BloomFilterColumns)")
	g.P("\tif t.DatabaseScope == \"GLOBAL_TERMINOLOGY\" && t.SyncTier == \"RELEASE_PARTITIONED\" && len(uks) == 0 && len(dupKeys) == 0 {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\torderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, true)")
	g.P("\tif len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {")
	g.P("\t\tcp := make([]DorisColumnDescriptor, len(orderedCols))")
	g.P("\t\tcopy(cp, orderedCols)")
	g.P("\t\tcp[0].Nullable = false")
	g.P("\t\torderedCols = cp")
	g.P("\t}")
	g.P("\tcolTypes := make(map[string]string, len(orderedCols))")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tcolTypes[c.ColumnName] = dorisColumnStarRocksDDLType(c.DorisType, c.IcebergType)")
	g.P("\t}")
	g.P("\tfor _, uk := range uks {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[uk]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, dk := range dupKeys {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[dk]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[orderedCols[0].ColumnName]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar distCols []string")
	g.P("\tif len(t.DistributionColumns) > 0 {")
	g.P("\t\tdistCols = dedupDorisColumnList(t.DistributionColumns)")
	g.P("\t} else if t.DistributedByColumn != \"\" {")
	g.P("\t\tdistCols = []string{t.DistributedByColumn}")
	g.P("\t} else if len(uks) > 0 {")
	g.P("\t\tif len(uks) > 1 && uks[0] == \"tenant_id\" {")
	g.P("\t\t\tdistCols = []string{uks[1]}")
	g.P("\t\t} else {")
	g.P("\t\t\tdistCols = []string{uks[0]}")
	g.P("\t\t}")
	g.P("\t} else if len(dupKeys) > 0 {")
	g.P("\t\tdistCols = []string{dupKeys[0]}")
	g.P("\t} else if len(orderedCols) > 0 {")
	g.P("\t\tdistCols = []string{orderedCols[0].ColumnName}")
	g.P("\t}")
	g.P("\tfor _, dc := range distCols {")
	g.P("\t\tif !isDorisKeyEligibleType(colTypes[dc]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tslug, ok := sanitizeDorisTenantSlug(tenantSlug)")
	g.P("\tif !ok {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar schemaRef string")
	g.P("\tswitch t.DatabaseScope {")
	g.P("\tcase \"GLOBAL_TERMINOLOGY\":")
	g.P("\t\tschemaRef = \"schema.terminology\"")
	g.P("\tcase \"GLOBAL_TERMINOLOGY_RAG\":")
	g.P("\t\tschemaRef = \"schema.terminology_rag\"")
	g.P("\tcase \"GLOBAL_TELEMETRY\":")
	g.P("\t\tschemaRef = \"schema.telemetry\"")
	g.P("\tcase \"GLOBAL_PLATFORM\":")
	g.P("\t\tschemaRef = \"schema.\" + ", stringsTrimSpace, "(t.DatabaseName)")
	g.P("\tdefault:")
	g.P("\t\tif slug == \"${TENANT_SLUG}\" {")
	g.P("\t\t\tschemaRef = `\"schema.tenant_` + slug + `\"`")
	g.P("\t\t} else {")
	g.P("\t\t\tschemaRef = \"schema.tenant_\" + slug")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar bucketsExpr string")
	g.P("\tif buckets > 0 {")
	g.P("\t\tbucketsExpr = ", strconvItoa, "(buckets)")
	g.P("\t} else if t.Buckets > 0 {")
	g.P("\t\tbucketsExpr = ", strconvItoa, "(t.Buckets)")
	g.P("\t} else if t.AutoBuckets {")
	g.P("\t\tbucketsExpr = `\"auto\"`")
	g.P("\t} else {")
	g.P("\t\tswitch t.DatabaseScope {")
	g.P("\t\tcase \"GLOBAL_TERMINOLOGY\":")
	g.P("\t\t\tbucketsExpr = \"1\"")
	g.P("\t\tcase \"GLOBAL_TERMINOLOGY_RAG\", \"GLOBAL_TELEMETRY\":")
	g.P("\t\t\tbucketsExpr = \"8\"")
	g.P("\t\tcase \"GLOBAL_PLATFORM\":")
	g.P("\t\t\tbucketsExpr = `\"auto\"`")
	g.P("\t\tdefault:")
	g.P("\t\t\tbucketsExpr = ", fmtSprintf, "(\"%q\", tenantDorisBucketPlaceholder(t.BucketTier))")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tpartCols := effectiveDorisPhysicalPartitionCols(t)")
	g.P("\tdynUnit := ", stringsToUpper, "(", stringsTrimSpace, "(t.DynamicPartitionTimeUnit))")
	g.P("\tif dynUnit != \"\" && (len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]])) {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tautoUnit := ", stringsToUpper, "(", stringsTrimSpace, "(t.AutoPartitionTimeUnit))")
	g.P("\tif autoUnit != \"\" {")
	g.P("\t\tif dynUnit != \"\" || len(partCols) != 1 || !isDorisDynamicPartitionColumnType(colTypes[partCols[0]]) {")
	g.P("\t\t\treturn \"\"")
	g.P("\t\t}")
	g.P("\t\tfor _, c := range orderedCols {")
	g.P("\t\t\tif c.ColumnName == partCols[0] && c.Nullable {")
	g.P("\t\t\t\treturn \"\"")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tseqCol := ", stringsTrimSpace, "(t.SequenceCol)")
	g.P("\tif seqCol == \"\" {")
	g.P("\t\tseqCol = ", stringsTrimSpace, "(t.SequenceColumn)")
	g.P("\t}")
	g.P("\tif seqCol == \"\" {")
	g.P("\t\tfor _, c := range orderedCols {")
	g.P("\t\t\tif c.IsSequenceCol {")
	g.P("\t\t\t\tseqCol = c.ColumnName")
	g.P("\t\t\t\tbreak")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tvar b ", stringsBuilder)
	g.P("\tb.WriteString(", fmtSprintf, "(\"table %q {\\n\", t.TableName))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"  schema = %s\\n\", schemaRef))")
	g.P("\tif t.Comment != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  comment = %s\\n\", quoteDorisHCLString(t.Comment)))")
	g.P("\t}")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  column %q {\\n\", c.ColumnName))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    type = %s\\n\", dorisColumnStarRocksHCLType(c.DorisType, c.IcebergType)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    null = %t\\n\", c.Nullable))")
	g.P("\t\tif defVal, hasDef := resolveDorisColumnDefaultValue(c); hasDef {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    default = %s\\n\", quoteDorisHCLString(defVal)))")
	g.P("\t\t}")
	g.P("\t\tif c.Comment != \"\" {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    comment = %s\\n\", quoteDorisHCLString(c.Comment)))")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(uks) > 0 {")
	g.P("\t\tb.WriteString(\"  primary_key {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(uks)))")
	g.P("\t\tif seqCol != \"\" {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    sequence_col = column.%s\\n\", seqCol))")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t} else {")
	g.P("\t\tdkCols := dupKeys")
	g.P("\t\tif len(dkCols) == 0 && len(orderedCols) > 0 {")
	g.P("\t\t\tdkCols = []string{orderedCols[0].ColumnName}")
	g.P("\t\t}")
	g.P("\t\tif len(dkCols) > 0 {")
	g.P("\t\t\tb.WriteString(\"  duplicate_key {\\n\")")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(dkCols)))")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif len(distCols) > 0 {")
	g.P("\t\tb.WriteString(\"  distributed_by_hash {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(distCols)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    buckets = %s\\n\", bucketsExpr))")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(partCols) > 0 {")
	g.P("\t\tpartBlock := \"partition_by_list\"")
	g.P("\t\tif ", stringsHasPrefix, "(colTypes[partCols[0]], \"DATE\") || dynUnit != \"\" || autoUnit != \"\" {")
	g.P("\t\t\tpartBlock = \"partition_by_range\"")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  %s {\\n\", partBlock))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(partCols)))")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\temittedIdx := make(map[string]bool)")
	g.P("\tseenInv := make(map[string]bool)")
	g.P("\tvar invCols []string")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tif c.InvertedIndex && !seenInv[c.ColumnName] {")
	g.P("\t\t\tseenInv[c.ColumnName] = true")
	g.P("\t\t\tinvCols = append(invCols, c.ColumnName)")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, colName := range t.InvertedIndexColumns {")
	g.P("\t\tif colName != \"\" && !seenInv[colName] {")
	g.P("\t\t\tseenInv[colName] = true")
	g.P("\t\t\tinvCols = append(invCols, colName)")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, idxCol := range invCols {")
	g.P("\t\tif colTypes[idxCol] == \"TEXT\" || colTypes[idxCol] == \"STRING\" {")
	g.P("\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_bm25\", idxCol)")
	g.P("\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", idxCol))")
	g.P("\t\t\tb.WriteString(\"    using = \\\"GIN\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\tb.WriteString(\"      parser = \\\"english\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t} else if !", stringsHasPrefix, "(colTypes[idxCol], \"ARRAY<\") {")
	g.P("\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_%s\", t.TableName, idxCol)")
	g.P("\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", idxCol))")
	g.P("\t\t\tb.WriteString(\"    using = \\\"BITMAP\\\"\\n\")")
	g.P("\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, ngCol := range ngramCols {")
	g.P("\t\tidxName := ", fmtSprintf, "(\"idx_ngram_%s_%s\", t.TableName, ngCol)")
	g.P("\t\temittedIdx[idxName] = true")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", ngCol))")
	g.P("\t\tb.WriteString(\"    using = \\\"NGRAMBF\\\"\\n\")")
	g.P("\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"      gram_num = \\\"%d\\\"\\n\", resolveDorisNgramBfGramSize(t.NgramBfGramSize)))")
	g.P("\t\tb.WriteString(\"      bloom_filter_fpp = \\\"0.05\\\"\\n\")")
	g.P("\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif len(uks) == 0 {")
	g.P("\t\tif embDim, hasEmb := resolveDorisEmbeddingDimension(t); hasEmb {")
	g.P("\t\t\tfor _, c := range orderedCols {")
	g.P("\t\t\t\tif c.ColumnName == \"embedding\" && !c.Nullable && colTypes[c.ColumnName] == \"ARRAY<FLOAT>\" {")
	g.P("\t\t\t\t\tidxName := ", fmtSprintf, "(\"idx_%s_hnsw\", c.ColumnName)")
	g.P("\t\t\t\t\temittedIdx[idxName] = true")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idxName))")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"    columns = [column.%s]\\n\", c.ColumnName))")
	g.P("\t\t\t\t\tb.WriteString(\"    using = \\\"VECTOR\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"      index_type = \\\"hnsw\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"      metric_type = \\\"l2_distance\\\"\\n\")")
	g.P("\t\t\t\t\tb.WriteString(", fmtSprintf, "(\"      dim = \\\"%d\\\"\\n\", embDim))")
	g.P("\t\t\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t\t\t\tb.WriteString(\"  }\\n\")")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tfor _, idx := range t.Indexes {")
	g.P("\t\tif idx.Name == \"\" || emittedIdx[idx.Name] || len(idx.Columns) == 0 {")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tusing := ", stringsToUpper, "(", stringsTrimSpace, "(idx.Using))")
	g.P("\t\tswitch using {")
	g.P("\t\tcase \"\", \"INVERTED\":")
	g.P("\t\t\tif (len(idx.Columns) == 1 && (colTypes[idx.Columns[0]] == \"TEXT\" || colTypes[idx.Columns[0]] == \"STRING\")) || idx.Properties[\"parser\"] != \"\" {")
	g.P("\t\t\t\tusing = \"GIN\"")
	g.P("\t\t\t} else if len(idx.Columns) == 1 && ", stringsHasPrefix, "(colTypes[idx.Columns[0]], \"ARRAY<\") {")
	g.P("\t\t\t\tcontinue")
	g.P("\t\t\t} else {")
	g.P("\t\t\t\tusing = \"BITMAP\"")
	g.P("\t\t\t}")
	g.P("\t\tcase \"NGRAM_BF\":")
	g.P("\t\t\tusing = \"NGRAMBF\"")
	g.P("\t\tcase \"ANN\":")
	g.P("\t\t\tusing = \"VECTOR\"")
	g.P("\t\t}")
	g.P("\t\temittedIdx[idx.Name] = true")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  index %q {\\n\", idx.Name))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    columns = %s\\n\", formatAtlasHCLColRefList(idx.Columns)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    using = %q\\n\", using))")
	g.P("\t\tif using == \"GIN\" {")
	g.P("\t\t\tparser := idx.Properties[\"parser\"]")
	g.P("\t\t\tif parser == \"\" {")
	g.P("\t\t\t\tparser = \"english\"")
	g.P("\t\t\t}")
	g.P("\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"      parser = %q\\n\", parser))")
	g.P("\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t} else if using != \"BITMAP\" && len(idx.Properties) > 0 {")
	g.P("\t\t\tkeys := make([]string, 0, len(idx.Properties))")
	g.P("\t\t\tfor k := range idx.Properties {")
	g.P("\t\t\t\tkeys = append(keys, k)")
	g.P("\t\t\t}")
	g.P("\t\t\t", sortStrings, "(keys)")
	g.P("\t\t\tb.WriteString(\"    properties = {\\n\")")
	g.P("\t\t\tfor _, k := range keys {")
	g.P("\t\t\t\tb.WriteString(", fmtSprintf, "(\"      %s = %q\\n\", formatAtlasHCLPropKey(k), idx.Properties[k]))")
	g.P("\t\t\t}")
	g.P("\t\t\tb.WriteString(\"    }\\n\")")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  properties = {\\n\")")
	g.P("\tif t.StorageVaultName != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    storage_volume = %q\\n\", t.StorageVaultName))")
	g.P("\t\tb.WriteString(\"    \\\"datacache.enable\\\" = \\\"true\\\"\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"    compression = \\\"zstd\\\"\\n\")")
	g.P("\tif len(uks) > 0 || t.EnableMoW {")
	g.P("\t\tb.WriteString(\"    enable_persistent_index = \\\"true\\\"\\n\")")
	g.P("\t}")
	g.P("\tif seqCol != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    \\\"function_column.sequence_col\\\" = %q\\n\", seqCol))")
	g.P("\t}")
	g.P("\tif t.ColocateGroup != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    colocate_with = %q\\n\", t.ColocateGroup))")
	g.P("\t}")
	g.P("\tif len(bloomCols) > 0 {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    bloom_filter_columns = %q\\n\", ", stringsJoin, "(bloomCols, \", \")))")
	g.P("\t}")
	g.P("\tappendDorisHCLDynamicPartitionProperties(&b, t, bucketsExpr)")
	g.P("\tif t.SyncTier == \"INTERNAL_ONLY\" {")
	g.P("\t\tb.WriteString(\"    sync_tier = \\\"INTERNAL_ONLY\\\"\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  }\\n\")")
	g.P("\tb.WriteString(\"}\")")
	g.P("\treturn b.String()")
	g.P("}")
	g.P()

	g.P("// BuildIcebergAtlasHCL renders a deterministic Atlas HCL table block for this")
	g.P("// Apache Iceberg table descriptor.")
	g.P("func (t DorisTableDescriptor) BuildIcebergAtlasHCL(tenantSlug string) string {")
	g.P("\tif !validateDorisDescriptor(t) || t.SyncTier == \"INTERNAL_ONLY\" {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tslug, ok := sanitizeDorisTenantSlug(tenantSlug)")
	g.P("\tif !ok {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar uks []string")
	g.P("\tif len(t.UniqueKeyColumns) > 0 {")
	g.P("\t\tuks = dedupDorisColumnList(t.UniqueKeyColumns)")
	g.P("\t} else {")
	g.P("\t\tfor _, c := range t.Columns {")
	g.P("\t\t\tif c.IsUniqueKey {")
	g.P("\t\t\t\tuks = append(uks, c.ColumnName)")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\tuks = dedupDorisColumnList(uks)")
	g.P("\t}")
	g.P("\tdupKeys := dedupDorisColumnList(t.DuplicateKeyColumns)")
	g.P("\torderedCols := reorderDorisDescriptorColumns(t.Columns, uks, dupKeys, t.SyncTier != \"ICEBERG_ONLY\")")
	g.P("\tif len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 && t.SyncTier != \"ICEBERG_ONLY\" && (t.DatabaseScope != \"GLOBAL_TERMINOLOGY\" || t.SyncTier != \"RELEASE_PARTITIONED\") {")
	g.P("\t\tcp := make([]DorisColumnDescriptor, len(orderedCols))")
	g.P("\t\tcopy(cp, orderedCols)")
	g.P("\t\tcp[0].Nullable = false")
	g.P("\t\torderedCols = cp")
	g.P("\t}")
	g.P("\tbloomCols := dedupDorisColumnList(t.BloomFilterColumns)")
	g.P("\tcatalog := t.IcebergCatalog")
	g.P("\tif catalog == \"\" {")
	g.P("\t\tcatalog = \"iceberg\"")
	g.P("\t}")
	g.P("\tif !isValidDorisSQLIdentifier(catalog) {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tvar schemaRef string")
	g.P("\tswitch t.DatabaseScope {")
	g.P("\tcase \"GLOBAL_TERMINOLOGY\":")
	g.P("\t\tschemaRef = \"schema.terminology\"")
	g.P("\tcase \"GLOBAL_TELEMETRY\":")
	g.P("\t\tschemaRef = \"schema.telemetry\"")
	g.P("\tcase \"GLOBAL_TERMINOLOGY_RAG\":")
	g.P("\t\tschemaRef = \"schema.terminology_rag\"")
	g.P("\tcase \"GLOBAL_PLATFORM\":")
	g.P("\t\tschemaRef = \"schema.\" + ", stringsTrimSpace, "(t.DatabaseName)")
	g.P("\tdefault:")
	g.P("\t\tif slug == \"${TENANT_SLUG}\" {")
	g.P("\t\t\tschemaRef = `\"schema.tenant_` + slug + `\"`")
	g.P("\t\t} else {")
	g.P("\t\t\tschemaRef = \"schema.tenant_\" + slug")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tpartCols := effectiveDorisPartitionCols(t)")
	g.P("\tpartSpec := ", stringsTrimSpace, "(t.IcebergPartitionSpec)")
	g.P("\tif partSpec == \"\" && len(partCols) > 0 {")
	g.P("\t\tpartSpec = ", stringsJoin, "(partCols, \", \")")
	g.P("\t}")
	g.P("\tvar b ", stringsBuilder)
	g.P("\tb.WriteString(", fmtSprintf, "(\"table %q {\\n\", t.TableName))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"  catalog = %q\\n\", catalog))")
	g.P("\tb.WriteString(", fmtSprintf, "(\"  schema = %s\\n\", schemaRef))")
	g.P("\tif t.Comment != \"\" {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  comment = %s\\n\", quoteDorisHCLString(t.Comment)))")
	g.P("\t}")
	g.P("\tfor _, c := range orderedCols {")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"  column %q {\\n\", c.ColumnName))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    type = %s\\n\", dorisColumnIcebergHCLType(c.DorisType, c.IcebergType)))")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    null = %t\\n\", c.Nullable))")
	g.P("\t\tif c.Comment != \"\" {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    comment = %s\\n\", quoteDorisHCLString(c.Comment)))")
	g.P("\t\t}")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tif partSpec != \"\" {")
	g.P("\t\tb.WriteString(\"  partition_by {\\n\")")
	g.P("\t\tb.WriteString(", fmtSprintf, "(\"    spec = %q\\n\", partSpec))")
	g.P("\t\tb.WriteString(\"  }\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  properties = {\\n\")")
	g.P("\tb.WriteString(\"    engine = \\\"iceberg\\\"\\n\")")
	g.P("\tb.WriteString(\"    \\\"write.format.default\\\" = \\\"parquet\\\"\\n\")")
	g.P("\tb.WriteString(\"    \\\"write.parquet.compression-codec\\\" = \\\"zstd\\\"\\n\")")
	g.P("\tif len(bloomCols) > 0 {")
	g.P("\t\tfor _, bf := range bloomCols {")
	g.P("\t\t\tb.WriteString(", fmtSprintf, "(\"    \\\"write.parquet.bloom-filter-enabled.column.%s\\\" = \\\"true\\\"\\n\", bf))")
	g.P("\t\t}")
	g.P("\t} else if (t.DatabaseScope == \"TENANT\" || t.DatabaseScope == \"\") && ((len(t.Columns) > 0 && t.Columns[0].ColumnName == \"patient_id\") || (len(orderedCols) > 0 && orderedCols[0].ColumnName == \"patient_id\")) {")
	g.P("\t\tb.WriteString(\"    \\\"write.parquet.bloom-filter-enabled.column.patient_id\\\" = \\\"true\\\"\\n\")")
	g.P("\t}")
	g.P("\tb.WriteString(\"  }\\n\")")
	g.P("\tb.WriteString(\"}\")")
	g.P("\treturn b.String()")
	g.P("}")
	g.P()

	g.P("func dorisNormalizeSQLTypeExprCase(raw string) string {")
	g.P("\tt := ", stringsTrimSpace, "(raw)")
	g.P("\tif t == \"\" {")
	g.P("\t\treturn \"\"")
	g.P("\t}")
	g.P("\tupper := ", stringsToUpper, "(t)")
	g.P("\tif ", stringsHasPrefix, "(upper, \"ARRAY<\") && ", stringsHasSuffix, "(upper, \">\") {")
	g.P("\t\treturn \"ARRAY<\" + dorisNormalizeSQLTypeExprCase(t[len(\"ARRAY<\"):len(t)-1]) + \">\"")
	g.P("\t}")
	g.P("\tif ", stringsHasPrefix, "(upper, \"LIST<\") && ", stringsHasSuffix, "(upper, \">\") {")
	g.P("\t\treturn \"LIST<\" + dorisNormalizeSQLTypeExprCase(t[len(\"LIST<\"):len(t)-1]) + \">\"")
	g.P("\t}")
	g.P("\tif ", stringsHasPrefix, "(upper, \"MAP<\") && ", stringsHasSuffix, "(upper, \">\") {")
	g.P("\t\tinner := t[len(\"MAP<\") : len(t)-1]")
	g.P("\t\tif k, v, ok := dorisSplitIcebergTopLevelComma(inner); ok {")
	g.P("\t\t\treturn \"MAP<\" + dorisNormalizeSQLTypeExprCase(k) + \", \" + dorisNormalizeSQLTypeExprCase(v) + \">\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif ", stringsHasPrefix, "(upper, \"STRUCT<\") && ", stringsHasSuffix, "(upper, \">\") {")
	g.P("\t\tinner := t[len(\"STRUCT<\") : len(t)-1]")
	g.P("\t\tif converted, ok := dorisConvertStructFieldsWithSep(inner, \":\", dorisNormalizeSQLTypeExprCase); ok {")
	g.P("\t\t\treturn converted")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tupper = ", stringsReplaceAll, "(upper, \", \", \",\")")
	g.P("\tupper = ", stringsReplaceAll, "(upper, \",\", \", \")")
	g.P("\treturn upper")
	g.P("}")
	g.P()

	g.P("func hclAttrTypeToDorisType(rawType string) string {")
	g.P("\tt := ", stringsTrimSpace, "(rawType)")
	g.P("\tif len(t) >= 2 && t[0] == '\"' && t[len(t)-1] == '\"' {")
	g.P("\t\tt = ", stringsTrimSpace, "(t[1 : len(t)-1])")
	g.P("\t}")
	g.P("\treturn dorisNormalizeSQLTypeExprCase(t)")
	g.P("}")
	g.P()

	g.P("func normalizeParsedDorisHCLType(rawType string) string {")
	g.P("\treturn hclAttrTypeToDorisType(rawType)")
	g.P("}")
	g.P()

	g.P("func stripAtlasHCLComments(src string) (string, error) {")
	g.P("\tvar b ", stringsBuilder)
	g.P("\tb.Grow(len(src))")
	g.P("\tinQuotes := false")
	g.P("\tfor i := 0; i < len(src); i++ {")
	g.P("\t\tch := src[i]")
	g.P("\t\tif inQuotes {")
	g.P("\t\t\tb.WriteByte(ch)")
	g.P("\t\t\tif ch == '\\\\' && i+1 < len(src) {")
	g.P("\t\t\t\ti++")
	g.P("\t\t\t\tb.WriteByte(src[i])")
	g.P("\t\t\t\tcontinue")
	g.P("\t\t\t}")
	g.P("\t\t\tif ch == '\"' {")
	g.P("\t\t\t\tinQuotes = false")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tif ch == '\"' {")
	g.P("\t\t\tinQuotes = true")
	g.P("\t\t\tb.WriteByte(ch)")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tif ch == '#' || (ch == '/' && i+1 < len(src) && src[i+1] == '/') {")
	g.P("\t\t\tfor i < len(src) && src[i] != '\\n' {")
	g.P("\t\t\t\ti++")
	g.P("\t\t\t}")
	g.P("\t\t\tif i < len(src) {")
	g.P("\t\t\t\tb.WriteByte('\\n')")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tif ch == '/' && i+1 < len(src) && src[i+1] == '*' {")
	g.P("\t\t\ti += 2")
	g.P("\t\t\tclosed := false")
	g.P("\t\t\tfor i+1 < len(src) {")
	g.P("\t\t\t\tif src[i] == '*' && src[i+1] == '/' {")
	g.P("\t\t\t\t\ti++")
	g.P("\t\t\t\t\tclosed = true")
	g.P("\t\t\t\t\tbreak")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif src[i] == '\\n' {")
	g.P("\t\t\t\t\tb.WriteByte('\\n')")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\ti++")
	g.P("\t\t\t}")
	g.P("\t\t\tif !closed {")
	g.P("\t\t\t\treturn \"\", ", fmtErrorf, "(\"unterminated block comment in Atlas HCL\")")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tb.WriteByte(ch)")
	g.P("\t}")
	g.P("\tif inQuotes {")
	g.P("\t\treturn \"\", ", fmtErrorf, "(\"unterminated string literal in Atlas HCL\")")
	g.P("\t}")
	g.P("\treturn b.String(), nil")
	g.P("}")
	g.P()

	g.P("func indexUnquotedHCLBrace(s string) int {")
	g.P("\tinQuotes := false")
	g.P("\tfor i := 0; i < len(s); i++ {")
	g.P("\t\tch := s[i]")
	g.P("\t\tif inQuotes {")
	g.P("\t\t\tif ch == '\\\\' && i+1 < len(s) {")
	g.P("\t\t\t\ti++")
	g.P("\t\t\t\tcontinue")
	g.P("\t\t\t}")
	g.P("\t\t\tif ch == '\"' {")
	g.P("\t\t\t\tinQuotes = false")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tswitch ch {")
	g.P("\t\tcase '\"':")
	g.P("\t\t\tinQuotes = true")
	g.P("\t\tcase '{':")
	g.P("\t\t\treturn i")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\treturn -1")
	g.P("}")
	g.P()

	g.P("func findMatchingHCLBrace(s string, openIdx int) (int, error) {")
	g.P("\tdepth := 0")
	g.P("\tinQuotes := false")
	g.P("\tfor i := openIdx; i < len(s); i++ {")
	g.P("\t\tch := s[i]")
	g.P("\t\tif inQuotes {")
	g.P("\t\t\tif ch == '\\\\' && i+1 < len(s) {")
	g.P("\t\t\t\ti++")
	g.P("\t\t\t\tcontinue")
	g.P("\t\t\t}")
	g.P("\t\t\tif ch == '\"' {")
	g.P("\t\t\t\tinQuotes = false")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tswitch ch {")
	g.P("\t\tcase '\"':")
	g.P("\t\t\tinQuotes = true")
	g.P("\t\tcase '{':")
	g.P("\t\t\tdepth++")
	g.P("\t\tcase '}':")
	g.P("\t\t\tdepth--")
	g.P("\t\t\tif depth == 0 {")
	g.P("\t\t\t\treturn i, nil")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\treturn -1, ", fmtErrorf, "(\"unbalanced '{' in Atlas HCL\")")
	g.P("}")
	g.P()

	g.P("func unquoteHCLString(s string) string {")
	g.P("\ts = ", stringsTrimSpace, "(s)")
	g.P("\tif len(s) >= 2 && s[0] == '\"' && s[len(s)-1] == '\"' {")
	g.P("\t\tdecoded := ", stringsNewReplacer, "(\"$${\", \"${\", \"%%{\", \"%{\").Replace(s[1 : len(s)-1])")
	g.P("\t\tif unq, err := ", strconvUnquote, "(`\"` + decoded + `\"`); err == nil {")
	g.P("\t\t\treturn unq")
	g.P("\t\t}")
	g.P("\t\treturn decoded")
	g.P("\t}")
	g.P("\treturn s")
	g.P("}")
	g.P()

	g.P("func parseHCLColumnRefList(raw string) ([]string, error) {")
	g.P("\ts := ", stringsTrimSpace, "(raw)")
	g.P("\tif !", stringsHasPrefix, "(s, \"[\") || !", stringsHasSuffix, "(s, \"]\") {")
	g.P("\t\treturn nil, ", fmtErrorf, "(\"expected bracketed column list, got %q\", raw)")
	g.P("\t}")
	g.P("\tinner := ", stringsTrimSpace, "(s[1 : len(s)-1])")
	g.P("\tif inner == \"\" {")
	g.P("\t\treturn nil, nil")
	g.P("\t}")
	g.P("\tparts := ", stringsSplit, "(inner, \",\")")
	g.P("\tout := make([]string, 0, len(parts))")
	g.P("\tfor _, p := range parts {")
	g.P("\t\titem := unquoteHCLString(p)")
	g.P("\t\titem = ", stringsTrimPrefix, "(item, \"column.\")")
	g.P("\t\titem = ", stringsTrimSpace, "(item)")
	g.P("\t\tif item == \"\" || !isValidDorisSQLIdentifier(item) {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"invalid column reference %q in %q\", p, raw)")
	g.P("\t\t}")
	g.P("\t\tout = append(out, item)")
	g.P("\t}")
	g.P("\treturn out, nil")
	g.P("}")
	g.P()

	g.P("func parseDorisAutoPartitionSpec(spec string) (string, string, error) {")
	g.P("\ts := ", stringsTrimSpace, "(spec)")
	g.P("\tlower := ", stringsToLower, "(s)")
	g.P("\tif !", stringsHasPrefix, "(lower, \"date_trunc(\") || !", stringsHasSuffix, "(s, \")\") {")
	g.P("\t\treturn \"\", \"\", ", fmtErrorf, "(\"invalid AUTO PARTITION spec %q (expected date_trunc(`<col>`, '<unit>'))\", spec)")
	g.P("\t}")
	g.P("\tinner := s[len(\"date_trunc(\") : len(s)-1]")
	g.P("\tparts := ", stringsSplit, "(inner, \",\")")
	g.P("\tif len(parts) != 2 {")
	g.P("\t\treturn \"\", \"\", ", fmtErrorf, "(\"invalid AUTO PARTITION spec %q (expected 2 arguments to date_trunc)\", spec)")
	g.P("\t}")
	g.P("\tcol := ", stringsTrimSpace, "(parts[0])")
	g.P("\tif len(col) >= 2 && col[0] == '`' && col[len(col)-1] == '`' {")
	g.P("\t\tcol = ", stringsTrimSpace, "(col[1 : len(col)-1])")
	g.P("\t}")
	g.P("\tif !isValidDorisSQLIdentifier(col) {")
	g.P("\t\treturn \"\", \"\", ", fmtErrorf, "(\"invalid AUTO PARTITION column %q in spec %q\", col, spec)")
	g.P("\t}")
	g.P("\tunit := ", stringsTrimSpace, "(parts[1])")
	g.P("\tif len(unit) >= 2 && ((unit[0] == '\\'' && unit[len(unit)-1] == '\\'') || (unit[0] == '\"' && unit[len(unit)-1] == '\"')) {")
	g.P("\t\tunit = ", stringsTrimSpace, "(unit[1 : len(unit)-1])")
	g.P("\t}")
	g.P("\tupperUnit := ", stringsToUpper, "(unit)")
	g.P("\tif upperUnit == \"\" || !isValidDorisAutoPartitionTimeUnit(upperUnit) {")
	g.P("\t\treturn \"\", \"\", ", fmtErrorf, "(\"unsupported AUTO PARTITION time unit %q in spec %q\", unit, spec)")
	g.P("\t}")
	g.P("\treturn col, upperUnit, nil")
	g.P("}")
	g.P()
	g.P("func parseHCLKeyValueAssignments(body string) (map[string]string, error) {")
	g.P("\tres := make(map[string]string)")
	g.P("\tfor _, rawLine := range ", stringsSplit, "(body, \"\\n\") {")
	g.P("\t\tline := ", stringsTrimSpace, "(rawLine)")
	g.P("\t\tif line == \"\" {")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\teqIdx := ", stringsIndexByte, "(line, '=')")
	g.P("\t\tif eqIdx <= 0 {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"expected key = value assignment, got %q\", line)")
	g.P("\t\t}")
	g.P("\t\tk := unquoteHCLString(line[:eqIdx])")
	g.P("\t\tv := ", stringsTrimSpace, "(line[eqIdx+1:])")
	g.P("\t\tif k == \"\" || v == \"\" {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"invalid assignment %q\", line)")
	g.P("\t\t}")
	g.P("\t\tres[k] = v")
	g.P("\t}")
	g.P("\treturn res, nil")
	g.P("}")
	g.P()

	g.P("// ParseDorisAtlasHCL parses one or more Atlas HCL table blocks into")
	g.P("// []DorisTableDescriptor values.")
	g.P("func ParseDorisAtlasHCL(hclContent string) ([]DorisTableDescriptor, error) {")
	g.P("\tcleaned, err := stripAtlasHCLComments(hclContent)")
	g.P("\tif err != nil {")
	g.P("\t\treturn nil, err")
	g.P("\t}")
	g.P("\tvar tables []DorisTableDescriptor")
	g.P("\tpos := 0")
	g.P("\tfor pos < len(cleaned) {")
	g.P("\t\tfor pos < len(cleaned) && (cleaned[pos] == ' ' || cleaned[pos] == '\\t' || cleaned[pos] == '\\n' || cleaned[pos] == '\\r') {")
	g.P("\t\t\tpos++")
	g.P("\t\t}")
	g.P("\t\tif pos >= len(cleaned) {")
	g.P("\t\t\tbreak")
	g.P("\t\t}")
	g.P("\t\topenIdx := indexUnquotedHCLBrace(cleaned[pos:])")
	g.P("\t\tif openIdx < 0 {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"unexpected trailing content in Atlas HCL: %q\", ", stringsTrimSpace, "(cleaned[pos:]))")
	g.P("\t\t}")
	g.P("\t\topenAbs := pos + openIdx")
	g.P("\t\theader := ", stringsTrimSpace, "(cleaned[pos:openAbs])")
	g.P("\t\tcloseAbs, err := findMatchingHCLBrace(cleaned, openAbs)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn nil, err")
	g.P("\t\t}")
	g.P("\t\tbody := cleaned[openAbs+1 : closeAbs]")
	g.P("\t\tpos = closeAbs + 1")
	g.P("\t\tif ", stringsHasPrefix, "(header, \"schema \") || header == \"schema\" {")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tif !", stringsHasPrefix, "(header, \"table \") {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"unexpected top-level HCL block %q (expected table \\\"<name>\\\")\", header)")
	g.P("\t\t}")
	g.P("\t\ttableName := unquoteHCLString(", stringsTrimSpace, "(", stringsTrimPrefix, "(header, \"table\")))")
	g.P("\t\tif !isValidDorisSQLIdentifier(tableName) {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"invalid table name %q in Atlas HCL\", tableName)")
	g.P("\t\t}")
	g.P("\t\tdesc, err := parseDorisAtlasTableBlock(tableName, body)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn nil, ", fmtErrorf, "(\"table %q: %w\", tableName, err)")
	g.P("\t\t}")
	g.P("\t\ttables = append(tables, desc)")
	g.P("\t}")
	g.P("\tif len(tables) == 0 {")
	g.P("\t\treturn nil, ", fmtErrorf, "(\"no table blocks found in Atlas HCL\")")
	g.P("\t}")
	g.P("\treturn tables, nil")
	g.P("}")
	g.P()

	g.P("func parseDorisAtlasTableBlock(tableName, body string) (DorisTableDescriptor, error) {")
	g.P("\tdesc := DorisTableDescriptor{TableName: tableName}")
	g.P("\tcolOrder := make([]string, 0)")
	g.P("\tcolMap := make(map[string]DorisColumnDescriptor)")
	g.P("\tvar hasPropertiesBlock, hasGroupCommitProp, isStarRocksDialect bool")
	g.P("\ti := 0")
	g.P("\tfor i < len(body) {")
	g.P("\t\tfor i < len(body) && (body[i] == ' ' || body[i] == '\\t' || body[i] == '\\n' || body[i] == '\\r') {")
	g.P("\t\t\ti++")
	g.P("\t\t}")
	g.P("\t\tif i >= len(body) {")
	g.P("\t\t\tbreak")
	g.P("\t\t}")
	g.P("\t\tlineEnd := ", stringsIndexByte, "(body[i:], '\\n')")
	g.P("\t\tvar line string")
	g.P("\t\tif lineEnd < 0 {")
	g.P("\t\t\tline = body[i:]")
	g.P("\t\t} else {")
	g.P("\t\t\tline = body[i : i+lineEnd]")
	g.P("\t\t}")
	g.P("\t\ttrimmedLine := ", stringsTrimSpace, "(line)")
	g.P("\t\tif trimmedLine == \"\" {")
	g.P("\t\t\tif lineEnd < 0 {")
	g.P("\t\t\t\tbreak")
	g.P("\t\t\t}")
	g.P("\t\t\ti += lineEnd + 1")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\tif indexUnquotedHCLBrace(trimmedLine) < 0 {")
	g.P("\t\t\teqIdx := ", stringsIndexByte, "(trimmedLine, '=')")
	g.P("\t\t\tif eqIdx <= 0 {")
	g.P("\t\t\t\treturn desc, ", fmtErrorf, "(\"unexpected statement %q\", trimmedLine)")
	g.P("\t\t\t}")
	g.P("\t\t\tk := unquoteHCLString(trimmedLine[:eqIdx])")
	g.P("\t\t\tv := ", stringsTrimSpace, "(trimmedLine[eqIdx+1:])")
	g.P("\t\t\tswitch k {")
	g.P("\t\t\tcase \"schema\":")
	g.P("\t\t\t\trawSchema := unquoteHCLString(v)")
	g.P("\t\t\t\trawSchema = ", stringsTrimPrefix, "(rawSchema, \"schema.\")")
	g.P("\t\t\t\tswitch {")
	g.P("\t\t\t\tcase rawSchema == \"terminology\":")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"GLOBAL_TERMINOLOGY\"")
	g.P("\t\t\t\tcase rawSchema == \"terminology_rag\":")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"GLOBAL_TERMINOLOGY_RAG\"")
	g.P("\t\t\t\tcase rawSchema == \"telemetry\":")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"GLOBAL_TELEMETRY\"")
	g.P("\t\t\t\tcase ", stringsHasPrefix, "(rawSchema, \"tenant_\"):")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"TENANT\"")
	g.P("\t\t\t\tcase rawSchema != \"\" && !", stringsContains, "(rawSchema, \"${\"):")
	g.P("\t\t\t\t\tif isReservedDorisGlobalPlatformDatabaseName(rawSchema) {")
	g.P("\t\t\t\t\t\treturn desc, ", fmtErrorf, "(\"reserved database_name %q cannot be used with GLOBAL_PLATFORM scope\", rawSchema)")
	g.P("\t\t\t\t\t}")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"GLOBAL_PLATFORM\"")
	g.P("\t\t\t\t\tdesc.DatabaseName = rawSchema")
	g.P("\t\t\t\tdefault:")
	g.P("\t\t\t\t\tdesc.DatabaseScope = \"TENANT\"")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"catalog\":")
	g.P("\t\t\t\tdesc.IcebergCatalog = unquoteHCLString(v)")
	g.P("\t\t\tcase \"comment\":")
	g.P("\t\t\t\tdesc.Comment = unquoteHCLString(v)")
	g.P("\t\t\t}")
	g.P("\t\t\tif lineEnd < 0 {")
	g.P("\t\t\t\tbreak")
	g.P("\t\t\t}")
	g.P("\t\t\ti += lineEnd + 1")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\topenRel := indexUnquotedHCLBrace(body[i:])")
	g.P("\t\topenAbs := i + openRel")
	g.P("\t\tblockHeader := ", stringsTrimSpace, "(body[i:openAbs])")
	g.P("\t\tcloseAbs, err := findMatchingHCLBrace(body, openAbs)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn desc, err")
	g.P("\t\t}")
	g.P("\t\tblockBody := body[openAbs+1 : closeAbs]")
	g.P("\t\ti = closeAbs + 1")
	g.P("\t\tif err := applyDorisAtlasSubBlock(&desc, blockHeader, blockBody, &colOrder, colMap, &hasPropertiesBlock, &hasGroupCommitProp, &isStarRocksDialect); err != nil {")
	g.P("\t\t\treturn desc, err")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tukSet := make(map[string]bool, len(desc.UniqueKeyColumns))")
	g.P("\tfor _, uk := range desc.UniqueKeyColumns {")
	g.P("\t\tukSet[uk] = true")
	g.P("\t}")
	g.P("\tpartSet := make(map[string]bool, len(desc.PartitionByColumns))")
	g.P("\tfor _, pk := range desc.PartitionByColumns {")
	g.P("\t\tpartSet[pk] = true")
	g.P("\t}")
	g.P("\tinvSet := make(map[string]bool, len(desc.InvertedIndexColumns))")
	g.P("\tfor _, ic := range desc.InvertedIndexColumns {")
	g.P("\t\tinvSet[ic] = true")
	g.P("\t}")
	g.P("\tcols := make([]DorisColumnDescriptor, 0, len(colOrder))")
	g.P("\tfor _, name := range colOrder {")
	g.P("\t\tc := colMap[name]")
	g.P("\t\tif ukSet[name] {")
	g.P("\t\t\tc.IsUniqueKey = true")
	g.P("\t\t}")
	g.P("\t\tif desc.SequenceCol != \"\" && name == desc.SequenceCol {")
	g.P("\t\t\tc.IsSequenceCol = true")
	g.P("\t\t}")
	g.P("\t\tif partSet[name] {")
	g.P("\t\t\tc.IsPartitionKey = true")
	g.P("\t\t}")
	g.P("\t\tif invSet[name] {")
	g.P("\t\t\tc.InvertedIndex = true")
	g.P("\t\t}")
	g.P("\t\tcols = append(cols, c)")
	g.P("\t}")
	g.P("\tdesc.Columns = cols")
	g.P("\tif ", stringsTrimSpace, "(desc.AutoPartitionTimeUnit) != \"\" && len(desc.PartitionByColumns) == 1 {")
	g.P("\t\tif pc, ok := colMap[desc.PartitionByColumns[0]]; ok && pc.Nullable {")
	g.P("\t\t\treturn desc, ", fmtErrorf, "(\"AUTO PARTITION BY RANGE column %q must be NOT NULL (null = false)\", desc.PartitionByColumns[0])")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif desc.SyncTier == \"\" {")
	g.P("\t\tswitch {")
	g.P("\t\tcase len(desc.PartitionByColumns) == 1 && desc.PartitionByColumns[0] == \"event_month\":")
	g.P("\t\t\tdesc.SyncTier = \"MONTHLY_PARTITIONED\"")
	g.P("\t\tcase len(desc.PartitionByColumns) == 1 && desc.PartitionByColumns[0] == \"release_id\":")
	g.P("\t\t\tdesc.SyncTier = \"RELEASE_PARTITIONED\"")
	g.P("\t\tcase desc.IcebergCatalog != \"\" && len(desc.UniqueKeyColumns) == 0 && len(desc.DuplicateKeyColumns) == 0:")
	g.P("\t\t\tdesc.SyncTier = \"ICEBERG_ONLY\"")
	g.P("\t\tdefault:")
	g.P("\t\t\tdesc.SyncTier = \"WHOLE_TABLE\"")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\tif hasPropertiesBlock && !hasGroupCommitProp && !isStarRocksDialect && desc.SyncTier != \"ICEBERG_ONLY\" && (desc.DatabaseScope == \"TENANT\" || desc.DatabaseScope == \"\") {")
	g.P("\t\tdesc.DisableGroupCommit = true")
	g.P("\t}")
	g.P("\treturn desc, nil")
	g.P("}")
	g.P()

	g.P("func applyDorisAtlasSubBlock(desc *DorisTableDescriptor, blockHeader, blockBody string, colOrder *[]string, colMap map[string]DorisColumnDescriptor, hasPropertiesBlock, hasGroupCommitProp, isStarRocksDialect *bool) error {")
	g.P("\theader := ", stringsTrimSpace, "(", stringsTrimSuffix, "(", stringsTrimSpace, "(blockHeader), \"=\"))")
	g.P("\tswitch {")
	g.P("\tcase ", stringsHasPrefix, "(header, \"column \"):")
	g.P("\t\tcolName := unquoteHCLString(", stringsTrimSpace, "(", stringsTrimPrefix, "(header, \"column\")))")
	g.P("\t\tif !isValidDorisSQLIdentifier(colName) {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"invalid column name %q\", colName)")
	g.P("\t\t}")
	g.P("\t\tif _, exists := colMap[colName]; exists {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"duplicate column %q\", colName)")
	g.P("\t\t}")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"column %q: %w\", colName, err)")
	g.P("\t\t}")
	g.P("\t\trawType, ok := kv[\"type\"]")
	g.P("\t\tif !ok || rawType == \"\" {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"column %q missing type attribute\", colName)")
	g.P("\t\t}")
	g.P("\t\tdorisType := normalizeParsedDorisHCLType(rawType)")
	g.P("\t\tnullable := false")
	g.P("\t\tif nullStr, hasNull := kv[\"null\"]; hasNull {")
	g.P("\t\t\tparsedNull, bErr := ", strconvParseBool, "(unquoteHCLString(nullStr))")
	g.P("\t\t\tif bErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"column %q invalid null attribute %q\", colName, nullStr)")
	g.P("\t\t\t}")
	g.P("\t\t\tnullable = parsedNull")
	g.P("\t\t}")
	g.P("\t\tdefVal := \"\"")
	g.P("\t\tif rawDef, hasDef := kv[\"default\"]; hasDef {")
	g.P("\t\t\tdefVal = unquoteHCLString(rawDef)")
	g.P("\t\t}")
	g.P("\t\tcomment := \"\"")
	g.P("\t\tif rawComment, hasComment := kv[\"comment\"]; hasComment {")
	g.P("\t\t\tcomment = unquoteHCLString(rawComment)")
	g.P("\t\t}")
	g.P("\t\tcolDesc := DorisColumnDescriptor{ColumnName: colName, ProtoFieldName: colName, DorisType: dorisType, Nullable: nullable, DefaultValue: defVal, Comment: comment}")
	g.P("\t\tif ", stringsHasPrefix, "(dorisType, \"MAP<\") {")
	g.P("\t\t\tcolDesc.IcebergType = dorisColumnIcebergDDLType(dorisType, \"\")")
	g.P("\t\t} else {")
	g.P("\t\t\tcolDesc.IcebergType = colDesc.CanonicalIcebergSpecType()")
	g.P("\t\t}")
	g.P("\t\t*colOrder = append(*colOrder, colName)")
	g.P("\t\tcolMap[colName] = colDesc")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"unique_key\" || header == \"primary_key\":")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, err)")
	g.P("\t\t}")
	g.P("\t\tcolsRaw, ok := kv[\"columns\"]")
	g.P("\t\tif !ok {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s missing columns attribute\", header)")
	g.P("\t\t}")
	g.P("\t\tuks, err := parseHCLColumnRefList(colsRaw)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, err)")
	g.P("\t\t}")
	g.P("\t\tdesc.UniqueKeyColumns = uks")
	g.P("\t\tif header == \"primary_key\" {")
	g.P("\t\t\tdesc.EnableMoW = true")
	g.P("\t\t\t*isStarRocksDialect = true")
	g.P("\t\t}")
	g.P("\t\tif mowStr, hasMoW := kv[\"merge_on_write\"]; hasMoW {")
	g.P("\t\t\tmow, bErr := ", strconvParseBool, "(unquoteHCLString(mowStr))")
	g.P("\t\t\tif bErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"%s invalid merge_on_write %q\", header, mowStr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.EnableMoW = mow")
	g.P("\t\t}")
	g.P("\t\tif seqRaw, hasSeq := kv[\"sequence_col\"]; hasSeq {")
	g.P("\t\t\tseqCol := ", stringsTrimPrefix, "(unquoteHCLString(seqRaw), \"column.\")")
	g.P("\t\t\tif !isValidDorisSQLIdentifier(seqCol) {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"%s invalid sequence_col %q\", header, seqRaw)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.SequenceCol = seqCol")
	g.P("\t\t\tdesc.SequenceColumn = seqCol")
	g.P("\t\t}")
	g.P("\t\tif ckRaw, hasCK := kv[\"cluster_key\"]; hasCK {")
	g.P("\t\t\tckCols, ckErr := parseHCLColumnRefList(ckRaw)")
	g.P("\t\t\tif ckErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"%s cluster_key: %w\", header, ckErr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.ClusterKey = ckCols")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"duplicate_key\" || header == \"aggregate_key\":")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, err)")
	g.P("\t\t}")
	g.P("\t\tcolsRaw, ok := kv[\"columns\"]")
	g.P("\t\tif !ok {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s missing columns attribute\", header)")
	g.P("\t\t}")
	g.P("\t\tdks, err := parseHCLColumnRefList(colsRaw)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, err)")
	g.P("\t\t}")
	g.P("\t\tdesc.DuplicateKeyColumns = dks")
	g.P("\t\treturn nil")
	g.P("\tcase ", stringsHasPrefix, "(header, \"key \"):")
	g.P("\t\tkeyType := ", stringsToUpper, "(unquoteHCLString(", stringsTrimSpace, "(", stringsTrimPrefix, "(header, \"key\"))))")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"key %q: %w\", keyType, err)")
	g.P("\t\t}")
	g.P("\t\tcolsRaw, ok := kv[\"columns\"]")
	g.P("\t\tif !ok {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"key %q missing columns attribute\", keyType)")
	g.P("\t\t}")
	g.P("\t\tcols, err := parseHCLColumnRefList(colsRaw)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"key %q: %w\", keyType, err)")
	g.P("\t\t}")
	g.P("\t\tswitch keyType {")
	g.P("\t\tcase \"PRIMARY\":")
	g.P("\t\t\tdesc.UniqueKeyColumns = cols")
	g.P("\t\t\tdesc.EnableMoW = true")
	g.P("\t\t\t*isStarRocksDialect = true")
	g.P("\t\tcase \"UNIQUE\":")
	g.P("\t\t\tdesc.UniqueKeyColumns = cols")
	g.P("\t\tcase \"DUPLICATE\", \"AGGREGATE\":")
	g.P("\t\t\tdesc.DuplicateKeyColumns = cols")
	g.P("\t\tdefault:")
	g.P("\t\t\treturn ", fmtErrorf, "(\"unsupported key type %q\", keyType)")
	g.P("\t\t}")
	g.P("\t\tif mowStr, hasMoW := kv[\"merge_on_write\"]; hasMoW {")
	g.P("\t\t\tmow, bErr := ", strconvParseBool, "(unquoteHCLString(mowStr))")
	g.P("\t\t\tif bErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"key %q invalid merge_on_write %q\", keyType, mowStr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.EnableMoW = mow")
	g.P("\t\t}")
	g.P("\t\tif seqRaw, hasSeq := kv[\"sequence_col\"]; hasSeq {")
	g.P("\t\t\tseqCol := ", stringsTrimPrefix, "(unquoteHCLString(seqRaw), \"column.\")")
	g.P("\t\t\tif !isValidDorisSQLIdentifier(seqCol) {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"key %q invalid sequence_col %q\", keyType, seqRaw)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.SequenceCol = seqCol")
	g.P("\t\t\tdesc.SequenceColumn = seqCol")
	g.P("\t\t}")
	g.P("\t\tif ckRaw, hasCK := kv[\"cluster_key\"]; hasCK {")
	g.P("\t\t\tckCols, ckErr := parseHCLColumnRefList(ckRaw)")
	g.P("\t\t\tif ckErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"key %q cluster_key: %w\", keyType, ckErr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.ClusterKey = ckCols")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"distributed_by_hash\":")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"distributed_by_hash: %w\", err)")
	g.P("\t\t}")
	g.P("\t\tif colsRaw, ok := kv[\"columns\"]; ok {")
	g.P("\t\t\tdCols, cErr := parseHCLColumnRefList(colsRaw)")
	g.P("\t\t\tif cErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"distributed_by_hash: %w\", cErr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.DistributionColumns = dCols")
	g.P("\t\t\tif len(dCols) == 1 {")
	g.P("\t\t\t\tdesc.DistributedByColumn = dCols[0]")
	g.P("\t\t\t} else {")
	g.P("\t\t\t\tdesc.DistributedByColumn = \"\"")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\tif bRaw, ok := kv[\"buckets\"]; ok {")
	g.P("\t\t\tbVal := unquoteHCLString(bRaw)")
	g.P("\t\t\tif ", stringsEqualFold, "(bVal, \"auto\") {")
	g.P("\t\t\t\tdesc.AutoBuckets = true")
	g.P("\t\t\t\tdesc.Buckets = 0")
	g.P("\t\t\t} else if bVal == \"${TENANT_BUCKETS}\" {")
	g.P("\t\t\t\tdesc.AutoBuckets = false")
	g.P("\t\t\t\tdesc.Buckets = 0")
	g.P("\t\t\t\tdesc.BucketTier = \"\"")
	g.P("\t\t\t} else if bVal == \"${TENANT_SMALL_BUCKETS}\" {")
	g.P("\t\t\t\tdesc.AutoBuckets = false")
	g.P("\t\t\t\tdesc.Buckets = 0")
	g.P("\t\t\t\tdesc.BucketTier = \"TENANT_SMALL_BUCKETS\"")
	g.P("\t\t\t} else if bVal == \"${TENANT_CONFIG_BUCKETS}\" {")
	g.P("\t\t\t\tdesc.AutoBuckets = false")
	g.P("\t\t\t\tdesc.Buckets = 0")
	g.P("\t\t\t\tdesc.BucketTier = \"TENANT_CONFIG_BUCKETS\"")
	g.P("\t\t\t} else {")
	g.P("\t\t\t\tn, nErr := ", strconvAtoi, "(bVal)")
	g.P("\t\t\t\tif nErr != nil || n <= 0 {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"distributed_by_hash invalid buckets %q\", bRaw)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.Buckets = n")
	g.P("\t\t\t\tdesc.AutoBuckets = false")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"partition_by_range\" || header == \"partition_by_list\":")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, err)")
	g.P("\t\t}")
	g.P("\t\tvar isAuto bool")
	g.P("\t\tif autoRaw, ok := kv[\"auto\"]; ok {")
	g.P("\t\t\tparsedAuto, bErr := ", strconvParseBool, "(", stringsToLower, "(", stringsTrimSpace, "(unquoteHCLString(autoRaw))))")
	g.P("\t\t\tif bErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"%s invalid auto attribute %q\", header, autoRaw)")
	g.P("\t\t\t}")
	g.P("\t\t\tisAuto = parsedAuto")
	g.P("\t\t}")
	g.P("\t\tif colsRaw, ok := kv[\"columns\"]; ok {")
	g.P("\t\t\tpCols, cErr := parseHCLColumnRefList(colsRaw)")
	g.P("\t\t\tif cErr != nil {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, cErr)")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.PartitionByColumns = pCols")
	g.P("\t\t}")
	g.P("\t\tif specRaw, ok := kv[\"spec\"]; ok {")
	g.P("\t\t\tspec := ", stringsTrimSpace, "(unquoteHCLString(specRaw))")
	g.P("\t\t\tif isAuto {")
	g.P("\t\t\t\tcol, unit, sErr := parseDorisAutoPartitionSpec(spec)")
	g.P("\t\t\t\tif sErr != nil {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"%s: %w\", header, sErr)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.PartitionByColumns = []string{col}")
	g.P("\t\t\t\tdesc.AutoPartitionTimeUnit = unit")
	g.P("\t\t\t} else if len(desc.PartitionByColumns) == 0 && spec != \"\" {")
	g.P("\t\t\t\tif col, unit, sErr := parseDorisAutoPartitionSpec(spec); sErr == nil {")
	g.P("\t\t\t\t\tdesc.PartitionByColumns = []string{col}")
	g.P("\t\t\t\t\tdesc.AutoPartitionTimeUnit = unit")
	g.P("\t\t\t\t} else {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"%s: unsupported spec %q\", header, spec)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t} else if isAuto {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"%s: auto = true requires spec = \\\"date_trunc(`<col>`, '<unit>')\\\"\", header)")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"partition_by\":")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"partition_by: %w\", err)")
	g.P("\t\t}")
	g.P("\t\tif specRaw, ok := kv[\"spec\"]; ok {")
	g.P("\t\t\tspec := unquoteHCLString(specRaw)")
	g.P("\t\t\tdesc.IcebergPartitionSpec = spec")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase ", stringsHasPrefix, "(header, \"index \"):")
	g.P("\t\tidxName := unquoteHCLString(", stringsTrimSpace, "(", stringsTrimPrefix, "(header, \"index\")))")
	g.P("\t\tif !isValidDorisSQLIdentifier(idxName) {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"invalid index name %q\", idxName)")
	g.P("\t\t}")
	g.P("\t\tidxDesc, err := parseDorisAtlasIndexBlock(idxName, blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn err")
	g.P("\t\t}")
	g.P("\t\tdesc.Indexes = append(desc.Indexes, idxDesc)")
	g.P("\t\tswitch ", stringsToUpper, "(idxDesc.Using) {")
	g.P("\t\tcase \"INVERTED\", \"GIN\", \"BITMAP\":")
	g.P("\t\t\tif u := ", stringsToUpper, "(idxDesc.Using); u == \"GIN\" || u == \"BITMAP\" {")
	g.P("\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.InvertedIndexColumns = dedupDorisColumnList(append(desc.InvertedIndexColumns, idxDesc.Columns...))")
	g.P("\t\tcase \"NGRAM_BF\", \"NGRAMBF\":")
	g.P("\t\t\tif ", stringsToUpper, "(idxDesc.Using) == \"NGRAMBF\" {")
	g.P("\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\t}")
	g.P("\t\t\tif gStr, hasG := idxDesc.Properties[\"gram_size\"]; hasG {")
	g.P("\t\t\t\tg64, gErr := ", strconvParseInt, "(", stringsTrimSpace, "(gStr), 10, 32)")
	g.P("\t\t\t\tif gErr != nil || g64 < 1 || g64 > 255 {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"index %q: invalid gram_size %q (must be 1..255)\", idxName, gStr)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif g64 != 3 {")
	g.P("\t\t\t\t\tdesc.NgramBfGramSize = int32(g64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t} else if gStr, hasG := idxDesc.Properties[\"gram_num\"]; hasG {")
	g.P("\t\t\t\tg64, gErr := ", strconvParseInt, "(", stringsTrimSpace, "(gStr), 10, 32)")
	g.P("\t\t\t\tif gErr != nil || g64 < 1 || g64 > 255 {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"index %q: invalid gram_num %q (must be 1..255)\", idxName, gStr)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif g64 != 3 {")
	g.P("\t\t\t\t\tdesc.NgramBfGramSize = int32(g64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t\tif bfStr, hasBF := idxDesc.Properties[\"bf_size\"]; hasBF {")
	g.P("\t\t\t\tbf64, bfErr := ", strconvParseInt, "(", stringsTrimSpace, "(bfStr), 10, 32)")
	g.P("\t\t\t\tif bfErr != nil || bf64 < 64 || bf64 > 65535 {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"index %q: invalid bf_size %q (must be 64..65535)\", idxName, bfStr)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif bf64 != 1024 {")
	g.P("\t\t\t\t\tdesc.NgramBfBfSize = int32(bf64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t\tdesc.NgramBfColumns = dedupDorisColumnList(append(desc.NgramBfColumns, idxDesc.Columns...))")
	g.P("\t\tcase \"ANN\", \"VECTOR\":")
	g.P("\t\t\tif ", stringsToUpper, "(idxDesc.Using) == \"VECTOR\" {")
	g.P("\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\t}")
	g.P("\t\t\tisGeneratedEmbeddingIdx := idxName == \"idx_embedding_hnsw\" && len(idxDesc.Columns) == 1 && idxDesc.Columns[0] == \"embedding\"")
	g.P("\t\t\tif dimStr, hasDim := idxDesc.Properties[\"dim\"]; hasDim && isGeneratedEmbeddingIdx {")
	g.P("\t\t\t\tdim64, dErr := ", strconvParseInt, "(dimStr, 10, 32)")
	g.P("\t\t\t\tif dErr == nil && dim64 > 0 && dim64 <= ", mathMaxInt32, " {")
	g.P("\t\t\t\t\tdesc.EmbeddingDimension = int32(dim64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t\tif qStr, hasQ := idxDesc.Properties[\"quantizer\"]; hasQ {")
	g.P("\t\t\t\tq := ", stringsToLower, "(", stringsTrimSpace, "(qStr))")
	g.P("\t\t\t\tif !isValidDorisAnnQuantizer(q) {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"index %q: invalid quantizer %q\", idxName, qStr)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif isGeneratedEmbeddingIdx {")
	g.P("\t\t\t\t\tdesc.AnnQuantizer = q")
	g.P("\t\t\t\t}")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tcase header == \"properties\":")
	g.P("\t\t*hasPropertiesBlock = true")
	g.P("\t\tkv, err := parseHCLKeyValueAssignments(blockBody)")
	g.P("\t\tif err != nil {")
	g.P("\t\t\treturn ", fmtErrorf, "(\"properties: %w\", err)")
	g.P("\t\t}")
	g.P("\t\tvar hasDynEnable bool")
	g.P("\t\tvar dynEnableRaw string")
	g.P("\t\tfor k, rawV := range kv {")
	g.P("\t\t\tv := unquoteHCLString(rawV)")
	g.P("\t\t\tswitch k {")
	g.P("\t\t\tcase \"storage_vault_name\", \"storage_volume\":")
	g.P("\t\t\t\tif k == \"storage_volume\" {")
	g.P("\t\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.StorageVaultName = v")
	g.P("\t\t\tcase \"datacache.enable\":")
	g.P("\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\tcase \"colocate_with\":")
	g.P("\t\t\t\tdesc.ColocateGroup = v")
	g.P("\t\t\tcase \"enable_unique_key_merge_on_write\", \"enable_persistent_index\":")
	g.P("\t\t\t\tif k == \"enable_persistent_index\" {")
	g.P("\t\t\t\t\t*isStarRocksDialect = true")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tif ", stringsEqualFold, "(v, \"true\") {")
	g.P("\t\t\t\t\tdesc.EnableMoW = true")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"function_column.sequence_col\":")
	g.P("\t\t\t\tif desc.SequenceCol == \"\" {")
	g.P("\t\t\t\t\tdesc.SequenceCol = v")
	g.P("\t\t\t\t\tdesc.SequenceColumn = v")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"file_cache_ttl_seconds\":")
	g.P("\t\t\t\tif ttl64, tErr := ", strconvParseInt, "(v, 10, 32); tErr == nil && ttl64 > 0 && ttl64 <= ", mathMaxInt32, " {")
	g.P("\t\t\t\t\tdesc.FileCacheTTLSeconds = int32(ttl64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"bloom_filter_columns\":")
	g.P("\t\t\t\tvar bfs []string")
	g.P("\t\t\t\tfor _, part := range ", stringsSplit, "(v, \",\") {")
	g.P("\t\t\t\t\tif trimmed := ", stringsTrimSpace, "(part); trimmed != \"\" {")
	g.P("\t\t\t\t\t\tbfs = append(bfs, trimmed)")
	g.P("\t\t\t\t\t}")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.BloomFilterColumns = dedupDorisColumnList(bfs)")
	g.P("\t\t\tcase \"sync_tier\":")
	g.P("\t\t\t\ts := ", stringsTrimSpace, "(", stringsToUpper, "(v))")
	g.P("\t\t\t\ts = ", stringsTrimPrefix, "(s, \"LAKEHOUSE_SYNC_TIER_\")")
	g.P("\t\t\t\tif s == \"UNSPECIFIED\" {")
	g.P("\t\t\t\t\ts = \"\"")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.SyncTier = s")
	g.P("\t\t\tcase \"dynamic_partition.enable\":")
	g.P("\t\t\t\thasDynEnable = true")
	g.P("\t\t\t\tdynEnableRaw = ", stringsTrimSpace, "(v)")
	g.P("\t\t\tcase \"dynamic_partition.time_unit\":")
	g.P("\t\t\t\tdesc.DynamicPartitionTimeUnit = ", stringsToUpper, "(", stringsTrimSpace, "(v))")
	g.P("\t\t\tcase \"dynamic_partition.start\":")
	g.P("\t\t\t\tif start64, sErr := ", strconvParseInt, "(v, 10, 32); sErr == nil {")
	g.P("\t\t\t\t\tdesc.DynamicPartitionStart = int32(start64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"dynamic_partition.end\":")
	g.P("\t\t\t\tif end64, eErr := ", strconvParseInt, "(v, 10, 32); eErr == nil {")
	g.P("\t\t\t\t\tdesc.DynamicPartitionEnd = int32(end64)")
	g.P("\t\t\t\t}")
	g.P("\t\t\tcase \"dynamic_partition.prefix\":")
	g.P("\t\t\t\tdesc.DynamicPartitionPrefix = ", stringsTrimSpace, "(v)")
	g.P("\t\t\tcase \"dynamic_partition.create_history_partition\":")
	g.P("\t\t\t\tchp, bErr := ", strconvParseBool, "(", stringsToLower, "(", stringsTrimSpace, "(v)))")
	g.P("\t\t\t\tif bErr != nil {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid dynamic_partition.create_history_partition %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.DynamicPartitionCreateHistoryPartition = &chp")
	g.P("\t\t\tcase \"dynamic_partition.history_partition_num\":")
	g.P("\t\t\t\thpn64, hErr := ", strconvParseInt, "(", stringsTrimSpace, "(v), 10, 32)")
	g.P("\t\t\t\tif hErr != nil || hpn64 <= 0 || hpn64 > ", mathMaxInt32, " {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid dynamic_partition.history_partition_num %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.DynamicPartitionHistoryPartitionNum = int32(hpn64)")
	g.P("\t\t\tcase \"store_row_column\":")
	g.P("\t\t\t\tsrc, bErr := ", strconvParseBool, "(", stringsToLower, "(", stringsTrimSpace, "(v)))")
	g.P("\t\t\t\tif bErr != nil {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid store_row_column %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.StoreRowColumn = src")
	g.P("\t\t\tcase \"row_store_columns\":")
	g.P("\t\t\t\tvar rsc []string")
	g.P("\t\t\t\tfor _, part := range ", stringsSplit, "(v, \",\") {")
	g.P("\t\t\t\t\tif trimmed := ", stringsTrimSpace, "(part); trimmed != \"\" {")
	g.P("\t\t\t\t\t\trsc = append(rsc, trimmed)")
	g.P("\t\t\t\t\t}")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.RowStoreColumns = dedupDorisColumnList(rsc)")
	g.P("\t\t\tcase \"group_commit_interval_ms\":")
	g.P("\t\t\t\t*hasGroupCommitProp = true")
	g.P("\t\t\t\tms64, mErr := ", strconvParseInt, "(", stringsTrimSpace, "(v), 10, 32)")
	g.P("\t\t\t\tif mErr != nil || ms64 <= 0 || ms64 > ", mathMaxInt32, " {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid group_commit_interval_ms %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.GroupCommitIntervalMs = int32(ms64)")
	g.P("\t\t\tcase \"compaction_policy\":")
	g.P("\t\t\t\tcp := ", stringsToLower, "(", stringsTrimSpace, "(v))")
	g.P("\t\t\t\tif !isValidDorisCompactionPolicy(cp) {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid compaction_policy %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.CompactionPolicy = cp")
	g.P("\t\t\tcase \"light_schema_change\":")
	g.P("\t\t\t\tlsc, bErr := ", strconvParseBool, "(", stringsToLower, "(", stringsTrimSpace, "(v)))")
	g.P("\t\t\t\tif bErr != nil {")
	g.P("\t\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid light_schema_change %q\", v)")
	g.P("\t\t\t\t}")
	g.P("\t\t\t\tdesc.LightSchemaChange = &lsc")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\tif hasDynEnable {")
	g.P("\t\t\tif ", stringsEqualFold, "(dynEnableRaw, \"false\") {")
	g.P("\t\t\t\tif desc.DynamicPartitionTimeUnit != \"\" {")
	g.P("\t\t\t\t\tdesc.DynamicPartitionDisabled = true")
	g.P("\t\t\t\t}")
	g.P("\t\t\t} else if ", stringsEqualFold, "(dynEnableRaw, \"true\") {")
	g.P("\t\t\t\tdesc.DynamicPartitionDisabled = false")
	g.P("\t\t\t} else {")
	g.P("\t\t\t\treturn ", fmtErrorf, "(\"properties: invalid dynamic_partition.enable %q (expected \\\"true\\\" or \\\"false\\\")\", dynEnableRaw)")
	g.P("\t\t\t}")
	g.P("\t\t}")
	g.P("\t\treturn nil")
	g.P("\tdefault:")
	g.P("\t\treturn ", fmtErrorf, "(\"unsupported HCL block %q\", blockHeader)")
	g.P("\t}")
	g.P("}")
	g.P()

	g.P("func parseDorisAtlasIndexBlock(idxName, body string) (DorisIndexDescriptor, error) {")
	g.P("\tidx := DorisIndexDescriptor{Name: idxName, Properties: make(map[string]string)}")
	g.P("\tvar outerLines []string")
	g.P("\ti := 0")
	g.P("\tfor i < len(body) {")
	g.P("\t\tfor i < len(body) && (body[i] == ' ' || body[i] == '\\t' || body[i] == '\\n' || body[i] == '\\r') {")
	g.P("\t\t\ti++")
	g.P("\t\t}")
	g.P("\t\tif i >= len(body) {")
	g.P("\t\t\tbreak")
	g.P("\t\t}")
	g.P("\t\tlineEnd := ", stringsIndexByte, "(body[i:], '\\n')")
	g.P("\t\tvar line string")
	g.P("\t\tif lineEnd < 0 {")
	g.P("\t\t\tline = body[i:]")
	g.P("\t\t} else {")
	g.P("\t\t\tline = body[i : i+lineEnd]")
	g.P("\t\t}")
	g.P("\t\ttrimmed := ", stringsTrimSpace, "(line)")
	g.P("\t\tif indexUnquotedHCLBrace(trimmed) >= 0 {")
	g.P("\t\t\topenRel := indexUnquotedHCLBrace(body[i:])")
	g.P("\t\t\topenAbs := i + openRel")
	g.P("\t\t\tsubHeader := ", stringsTrimSpace, "(", stringsTrimSuffix, "(", stringsTrimSpace, "(body[i:openAbs]), \"=\"))")
	g.P("\t\t\tcloseAbs, err := findMatchingHCLBrace(body, openAbs)")
	g.P("\t\t\tif err != nil {")
	g.P("\t\t\t\treturn idx, ", fmtErrorf, "(\"index %q: %w\", idxName, err)")
	g.P("\t\t\t}")
	g.P("\t\t\tsubBody := body[openAbs+1 : closeAbs]")
	g.P("\t\t\ti = closeAbs + 1")
	g.P("\t\t\tif subHeader != \"properties\" {")
	g.P("\t\t\t\treturn idx, ", fmtErrorf, "(\"index %q: unsupported sub-block %q\", idxName, subHeader)")
	g.P("\t\t\t}")
	g.P("\t\t\tpropsKV, err := parseHCLKeyValueAssignments(subBody)")
	g.P("\t\t\tif err != nil {")
	g.P("\t\t\t\treturn idx, ", fmtErrorf, "(\"index %q properties: %w\", idxName, err)")
	g.P("\t\t\t}")
	g.P("\t\t\tfor k, v := range propsKV {")
	g.P("\t\t\t\tidx.Properties[k] = unquoteHCLString(v)")
	g.P("\t\t\t}")
	g.P("\t\t\tcontinue")
	g.P("\t\t}")
	g.P("\t\touterLines = append(outerLines, trimmed)")
	g.P("\t\tif lineEnd < 0 {")
	g.P("\t\t\tbreak")
	g.P("\t\t}")
	g.P("\t\ti += lineEnd + 1")
	g.P("\t}")
	g.P("\tkv, err := parseHCLKeyValueAssignments(", stringsJoin, "(outerLines, \"\\n\"))")
	g.P("\tif err != nil {")
	g.P("\t\treturn idx, ", fmtErrorf, "(\"index %q: %w\", idxName, err)")
	g.P("\t}")
	g.P("\tfor k, rawV := range kv {")
	g.P("\t\tswitch k {")
	g.P("\t\tcase \"columns\":")
	g.P("\t\t\tcols, cErr := parseHCLColumnRefList(rawV)")
	g.P("\t\t\tif cErr != nil {")
	g.P("\t\t\t\treturn idx, ", fmtErrorf, "(\"index %q: %w\", idxName, cErr)")
	g.P("\t\t\t}")
	g.P("\t\t\tidx.Columns = cols")
	g.P("\t\tcase \"using\":")
	g.P("\t\t\tidx.Using = ", stringsToUpper, "(unquoteHCLString(rawV))")
	g.P("\t\tdefault:")
	g.P("\t\t\tidx.Properties[k] = unquoteHCLString(rawV)")
	g.P("\t\t}")
	g.P("\t}")
	g.P("\treturn idx, nil")
	g.P("}")
	g.P()
}
