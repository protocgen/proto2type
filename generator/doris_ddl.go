package generator

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/compiler/protogen"
)

// DorisSemanticRef describes a semantic foreign-key relationship from a column
// to another table/column in the lakehouse catalog.
type DorisSemanticRef struct {
	TargetTable  string
	TargetColumn string
	Cardinality  string
	Entity       string
}

// DorisColumnDescriptor describes a single physical column in an Apache Doris
// and Apache Iceberg lakehouse table.
type DorisColumnDescriptor struct {
	ColumnName      string
	ProtoFieldName  string
	DorisType       string
	IcebergType     string
	Nullable        bool
	InvertedIndex   bool
	IsUniqueKey     bool
	IsSequenceCol   bool
	IsPartitionKey  bool
	StripEnumPrefix bool
	DefaultValue    string
	Comment         string
	Classification  string
	RlsDimension    string
	Tags            []string
	SemanticRef     *DorisSemanticRef
}

// DorisIndexDescriptor describes a physical index on an Apache Doris table
// (INVERTED, NGRAM_BF, or ANN).
type DorisIndexDescriptor struct {
	Name       string
	Columns    []string
	Using      string
	Properties map[string]string
}

// CanonicalIcebergSpecType returns the canonical Apache Iceberg specification
// type (e.g. "STRING", "LONG", "INT", "TIMESTAMPTZ", "DATE", "LIST<STRING>")
// for this column descriptor.
func (c DorisColumnDescriptor) CanonicalIcebergSpecType() string {
	it := strings.TrimSpace(c.IcebergType)
	if it != "" {
		return it
	}
	rawDT := strings.TrimSpace(c.DorisType)
	dt := strings.ToUpper(rawDT)
	switch dt {
	case "DATEV2", "DATE":
		return "DATE"
	case "DATETIMEV2", "DATETIME":
		return "TIMESTAMPTZ"
	case "BIGINT", "LARGEINT":
		return "LONG"
	case "SMALLINT", "TINYINT", "INT":
		return "INT"
	case "BOOLEAN":
		return "BOOLEAN"
	case "FLOAT":
		return "FLOAT"
	case "DOUBLE":
		return "DOUBLE"
	}
	if (strings.HasPrefix(dt, "DATETIMEV2(") || strings.HasPrefix(dt, "DATETIME(")) && strings.HasSuffix(dt, ")") {
		return "TIMESTAMPTZ"
	}
	if strings.HasPrefix(dt, "VARCHAR") || dt == "TEXT" || dt == "STRING" || dt == "JSON" || dt == "JSONB" || dt == "VARIANT" {
		return "STRING"
	}
	if strings.HasPrefix(dt, "DECIMALV3(") {
		return "DECIMAL(" + strings.TrimPrefix(dt, "DECIMALV3(")
	}
	if strings.HasPrefix(dt, "ARRAY<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("ARRAY<") : len(rawDT)-1]
		return "LIST<" + (DorisColumnDescriptor{DorisType: rawInner}).CanonicalIcebergSpecType() + ">"
	}
	if strings.HasPrefix(dt, "MAP<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("MAP<") : len(rawDT)-1]
		if k, v, ok := splitIcebergTopLevelComma(rawInner); ok {
			return "MAP<" + (DorisColumnDescriptor{DorisType: k}).CanonicalIcebergSpecType() + ", " + (DorisColumnDescriptor{DorisType: v}).CanonicalIcebergSpecType() + ">"
		}
	}
	if strings.HasPrefix(dt, "STRUCT<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("STRUCT<") : len(rawDT)-1]
		if converted, ok := convertDorisStructFields(rawInner, func(ft string) string {
			return (DorisColumnDescriptor{DorisType: ft}).CanonicalIcebergSpecType()
		}); ok {
			return converted
		}
	}
	return dt
}

// DorisTableDescriptor describes an Apache Doris and Apache Iceberg table
// generated from a protobuf message annotated with table_meta.
type DorisTableDescriptor struct {
	TableName                              string
	MessageName                            string
	DatabaseScope                          string
	DatabaseName                           string
	SyncTier                               string
	UniqueKeyColumns                       []string
	PartitionByColumns                     []string
	ColocateGroup                          string
	SequenceCol                            string
	SequenceColumn                         string
	InvertedIndexColumns                   []string
	NgramBfColumns                         []string
	BloomFilterColumns                     []string
	DistributedByColumn                    string
	DistributionColumns                    []string
	DuplicateKeyColumns                    []string
	FileCacheTTLSeconds                    int32
	EmbeddingDimension                     int32
	StorageVaultName                       string
	IcebergCatalog                         string
	IcebergPartitionSpec                   string
	WriterService                          string
	ReaderServices                         []string
	Buckets                                int
	AutoBuckets                            bool
	DynamicPartitionDisabled               bool
	DynamicPartitionTimeUnit               string
	DynamicPartitionStart                  int32
	DynamicPartitionEnd                    int32
	DynamicPartitionPrefix                 string
	AutoPartitionTimeUnit                  string
	GroupCommitIntervalMs                  int32
	CompactionPolicy                       string
	LightSchemaChange                      *bool
	StoreRowColumn                         bool
	RowStoreColumns                        []string
	ClusterKey                             []string
	BucketTier                             string
	DynamicPartitionCreateHistoryPartition *bool
	DynamicPartitionHistoryPartitionNum    int32
	DisableGroupCommit                     bool
	AnnQuantizer                           string
	NgramBfGramSize                        int32
	NgramBfBfSize                          int32
	EnableMoW                              bool
	Comment                                string
	Domain                                 string
	Tags                                   []string
	SemanticRelations                      []string
	Indexes                                []DorisIndexDescriptor
	Columns                                []DorisColumnDescriptor
}

func isDorisArrayStructType(t string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(t)), "ARRAY<STRUCT<")
}

func splitTopLevelCommaList(s string) []string {
	var parts []string
	rest := strings.TrimSpace(s)
	for rest != "" {
		head, tail, ok := splitIcebergTopLevelComma(rest)
		if !ok {
			parts = append(parts, rest)
			break
		}
		parts = append(parts, head)
		rest = tail
	}
	return parts
}

func splitDorisStructFieldEntry(part string) (string, string, string, bool) {
	trimmed := strings.TrimSpace(part)
	if trimmed == "" {
		return "", "", "", false
	}
	if colonIdx := strings.IndexByte(trimmed, ':'); colonIdx > 0 {
		prefix := strings.TrimSpace(trimmed[:colonIdx])
		suffix := strings.TrimSpace(trimmed[colonIdx+1:])
		if prefix != "" && suffix != "" && !strings.ContainsAny(prefix, " \t<(") {
			return prefix, ":", suffix, true
		}
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ' ' || trimmed[i] == '\t' {
			prefix := strings.TrimSpace(trimmed[:i])
			suffix := strings.TrimSpace(trimmed[i+1:])
			if prefix != "" && suffix != "" && !strings.ContainsAny(prefix, "<(:") {
				return prefix, " ", suffix, true
			}
			break
		}
	}
	return "", "", "", false
}

func convertDorisStructFieldsWithSep(rawInner, sep string, conv func(string) string) (string, bool) {
	parts := splitTopLevelCommaList(rawInner)
	if len(parts) == 0 {
		return "", false
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		fieldName, origSep, fieldType, ok := splitDorisStructFieldEntry(part)
		if !ok {
			return "", false
		}
		useSep := sep
		if useSep == "" {
			useSep = origSep
		}
		out = append(out, fieldName+useSep+conv(fieldType))
	}
	return "STRUCT<" + strings.Join(out, ",") + ">", true
}

func convertDorisStructFields(rawInner string, conv func(string) string) (string, bool) {
	return convertDorisStructFieldsWithSep(rawInner, ":", conv)
}

// dorisColumnStarRocksDDLType maps a column's Doris/Iceberg type metadata to the
// SQL column type used in StarRocks 4.x CREATE TABLE DDL:
//   - DATEV2 -> DATE
//   - DATETIMEV2 / DATETIMEV2(p) -> DATETIME
//   - DECIMALV3(p, s) -> DECIMAL(p, s)
//   - TEXT -> STRING (and recursively inside ARRAY<T> / MAP<K, V> / STRUCT<...>)
func dorisColumnStarRocksDDLType(dorisType, icebergType string) string {
	rawDT := strings.TrimSpace(dorisType)
	dt := strings.ToUpper(rawDT)
	switch dt {
	case "DATEV2", "DATE":
		return "DATE"
	case "DATETIMEV2", "DATETIME":
		return "DATETIME"
	case "TEXT", "STRING":
		return "STRING"
	}
	if (strings.HasPrefix(dt, "DATETIMEV2(") || strings.HasPrefix(dt, "DATETIME(")) && strings.HasSuffix(dt, ")") {
		return "DATETIME"
	}
	if strings.HasPrefix(dt, "DECIMALV3(") && strings.HasSuffix(dt, ")") {
		rest := strings.TrimPrefix(dt, "DECIMALV3(")
		rest = strings.ReplaceAll(rest, ", ", ",")
		rest = strings.ReplaceAll(rest, ",", ", ")
		return "DECIMAL(" + rest
	}
	if strings.HasPrefix(dt, "DECIMAL(") && strings.HasSuffix(dt, ")") {
		rest := strings.TrimPrefix(dt, "DECIMAL(")
		rest = strings.ReplaceAll(rest, ", ", ",")
		rest = strings.ReplaceAll(rest, ",", ", ")
		return "DECIMAL(" + rest
	}
	if strings.HasPrefix(dt, "ARRAY<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("ARRAY<") : len(rawDT)-1]
		return "ARRAY<" + dorisColumnStarRocksDDLType(rawInner, "") + ">"
	}
	if strings.HasPrefix(dt, "MAP<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("MAP<") : len(rawDT)-1]
		if k, v, ok := splitIcebergTopLevelComma(rawInner); ok {
			return "MAP<" + dorisColumnStarRocksDDLType(k, "") + ", " + dorisColumnStarRocksDDLType(v, "") + ">"
		}
	}
	if strings.HasPrefix(dt, "STRUCT<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("STRUCT<") : len(rawDT)-1]
		if converted, ok := convertDorisStructFieldsWithSep(rawInner, " ", func(ft string) string {
			return dorisColumnStarRocksDDLType(ft, "")
		}); ok {
			return converted
		}
	}
	if dt != "" {
		return dt
	}
	it := strings.TrimSpace(icebergType)
	upperIT := strings.ToUpper(it)
	switch upperIT {
	case "STRING":
		return "VARCHAR(256)"
	case "LONG":
		return "BIGINT"
	case "TIMESTAMPTZ", "TIMESTAMP":
		return "DATETIME"
	case "LIST<STRING>":
		return "ARRAY<VARCHAR(64)>"
	case "LIST<FLOAT>":
		return "ARRAY<FLOAT>"
	case "LIST<DOUBLE>":
		return "ARRAY<DOUBLE>"
	case "LIST<INT>":
		return "ARRAY<INT>"
	case "LIST<LONG>":
		return "ARRAY<BIGINT>"
	}
	if strings.HasPrefix(upperIT, "LIST<") && strings.HasSuffix(upperIT, ">") {
		rawInner := it[len("LIST<") : len(it)-1]
		return "ARRAY<" + dorisColumnStarRocksDDLType("", rawInner) + ">"
	}
	if strings.HasPrefix(upperIT, "ARRAY<") && strings.HasSuffix(upperIT, ">") {
		rawInner := it[len("ARRAY<") : len(it)-1]
		return "ARRAY<" + dorisColumnStarRocksDDLType("", rawInner) + ">"
	}
	if strings.HasPrefix(upperIT, "MAP<") && strings.HasSuffix(upperIT, ">") {
		rawInner := it[len("MAP<") : len(it)-1]
		if k, v, ok := splitIcebergTopLevelComma(rawInner); ok {
			return "MAP<" + dorisColumnStarRocksDDLType("", k) + ", " + dorisColumnStarRocksDDLType("", v) + ">"
		}
	}
	if strings.HasPrefix(upperIT, "STRUCT<") && strings.HasSuffix(upperIT, ">") {
		rawInner := it[len("STRUCT<") : len(it)-1]
		if converted, ok := convertDorisStructFieldsWithSep(rawInner, " ", func(ft string) string {
			return dorisColumnStarRocksDDLType("", ft)
		}); ok {
			return converted
		}
	}
	return upperIT
}

func splitIcebergTopLevelComma(s string) (string, string, bool) {
	angleDepth := 0
	parenDepth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			angleDepth++
		case '>':
			if angleDepth > 0 {
				angleDepth--
			}
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ',':
			if angleDepth == 0 && parenDepth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func isAbstractIcebergSpecType(upperIT string) bool {
	switch upperIT {
	case "STRING", "LONG", "TIMESTAMPTZ", "TIMESTAMP", "BINARY",
		"LIST<STRING>", "LIST<FLOAT>", "LIST<DOUBLE>", "LIST<INT>", "LIST<LONG>", "LIST<BOOLEAN>":
		return true
	}
	return strings.HasPrefix(upperIT, "LIST<STRUCT<") && strings.HasSuffix(upperIT, ">")
}

// dorisColumnIcebergElementDDLType normalizes a nested element type inside an
// Iceberg ARRAY<...>, MAP<k, v>, or STRUCT<...> definition without re-converting
// concrete "STRING" element types into VARCHAR(256) and preserving STRUCT field names.
func dorisColumnIcebergElementDDLType(elem string) string {
	trimmed := strings.TrimSpace(elem)
	upper := strings.ToUpper(trimmed)
	if upper == "STRING" {
		return "STRING"
	}
	if strings.HasPrefix(upper, "LIST<") && strings.HasSuffix(upper, ">") {
		rawInner := trimmed[len("LIST<") : len(trimmed)-1]
		return "ARRAY<" + dorisColumnIcebergElementDDLType(rawInner) + ">"
	}
	return dorisColumnIcebergDDLType("", trimmed)
}

// dorisColumnIcebergDDLType maps a column's Doris/Iceberg type metadata to the
// SQL column type used in Doris's Iceberg catalog CREATE TABLE DDL.
func dorisColumnIcebergDDLType(dorisType, icebergType string) string {
	rawDT := strings.TrimSpace(dorisType)
	dt := strings.ToUpper(rawDT)
	it := strings.TrimSpace(icebergType)
	upperIT := strings.ToUpper(it)
	if upperIT != "" && (dt == "" || !isAbstractIcebergSpecType(upperIT)) {
		switch upperIT {
		case "STRING":
			return "VARCHAR(256)"
		case "LONG":
			return "BIGINT"
		case "TINYINT", "SMALLINT":
			return "INT"
		case "TIMESTAMPTZ", "TIMESTAMP":
			return "DATETIME"
		case "DATEV2", "DATE":
			return "DATE"
		case "DATETIMEV2", "DATETIME":
			return "DATETIME"
		case "LARGEINT":
			return "DECIMAL(38, 0)"
		case "JSON", "JSONB", "VARIANT", "TEXT":
			return "STRING"
		case "LIST<STRING>":
			return "ARRAY<VARCHAR(64)>"
		case "LIST<FLOAT>":
			return "ARRAY<FLOAT>"
		case "LIST<DOUBLE>":
			return "ARRAY<DOUBLE>"
		case "LIST<INT>":
			return "ARRAY<INT>"
		case "LIST<LONG>":
			return "ARRAY<BIGINT>"
		}
		if (strings.HasPrefix(upperIT, "DATETIMEV2(") || strings.HasPrefix(upperIT, "DATETIME(")) && strings.HasSuffix(upperIT, ")") {
			return "DATETIME"
		}
		if strings.HasPrefix(upperIT, "DECIMALV3(") && strings.HasSuffix(upperIT, ")") {
			rest := strings.TrimPrefix(upperIT, "DECIMALV3(")
			rest = strings.ReplaceAll(rest, ", ", ",")
			rest = strings.ReplaceAll(rest, ",", ", ")
			return "DECIMAL(" + rest
		}
		if strings.HasPrefix(upperIT, "DECIMAL(") && strings.HasSuffix(upperIT, ")") {
			rest := strings.TrimPrefix(upperIT, "DECIMAL(")
			rest = strings.ReplaceAll(rest, ", ", ",")
			rest = strings.ReplaceAll(rest, ",", ", ")
			return "DECIMAL(" + rest
		}
		if strings.HasPrefix(upperIT, "ARRAY<") && strings.HasSuffix(upperIT, ">") {
			rawInner := it[len("ARRAY<") : len(it)-1]
			return "ARRAY<" + dorisColumnIcebergElementDDLType(rawInner) + ">"
		}
		if strings.HasPrefix(upperIT, "LIST<") && strings.HasSuffix(upperIT, ">") {
			rawInner := it[len("LIST<") : len(it)-1]
			return "ARRAY<" + dorisColumnIcebergElementDDLType(rawInner) + ">"
		}
		if strings.HasPrefix(upperIT, "MAP<") && strings.HasSuffix(upperIT, ">") {
			rawInner := it[len("MAP<") : len(it)-1]
			if k, v, ok := splitIcebergTopLevelComma(rawInner); ok {
				return "MAP<" + dorisColumnIcebergElementDDLType(k) + ", " + dorisColumnIcebergElementDDLType(v) + ">"
			}
		}
		if strings.HasPrefix(upperIT, "STRUCT<") && strings.HasSuffix(upperIT, ">") {
			rawInner := it[len("STRUCT<") : len(it)-1]
			if converted, ok := convertDorisStructFields(rawInner, dorisColumnIcebergElementDDLType); ok {
				return converted
			}
		}
		return upperIT
	}
	switch dt {
	case "DATEV2":
		return "DATE"
	case "DATETIMEV2", "DATETIME":
		return "DATETIME"
	case "TINYINT", "SMALLINT":
		return "INT"
	case "LARGEINT":
		return "DECIMAL(38, 0)"
	case "JSON", "JSONB", "VARIANT", "TEXT":
		return "STRING"
	}
	if (strings.HasPrefix(dt, "DATETIMEV2(") || strings.HasPrefix(dt, "DATETIME(")) && strings.HasSuffix(dt, ")") {
		return "DATETIME"
	}
	if strings.HasPrefix(dt, "DECIMALV3(") && strings.HasSuffix(dt, ")") {
		rest := strings.TrimPrefix(dt, "DECIMALV3(")
		rest = strings.ReplaceAll(rest, ", ", ",")
		rest = strings.ReplaceAll(rest, ",", ", ")
		return "DECIMAL(" + rest
	}
	if strings.HasPrefix(dt, "DECIMAL(") && strings.HasSuffix(dt, ")") {
		rest := strings.TrimPrefix(dt, "DECIMAL(")
		rest = strings.ReplaceAll(rest, ", ", ",")
		rest = strings.ReplaceAll(rest, ",", ", ")
		return "DECIMAL(" + rest
	}
	if strings.HasPrefix(dt, "ARRAY<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("ARRAY<") : len(rawDT)-1]
		return "ARRAY<" + dorisColumnIcebergDDLType(rawInner, "") + ">"
	}
	if strings.HasPrefix(dt, "LIST<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("LIST<") : len(rawDT)-1]
		return "ARRAY<" + dorisColumnIcebergDDLType(rawInner, "") + ">"
	}
	if strings.HasPrefix(dt, "MAP<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("MAP<") : len(rawDT)-1]
		if k, v, ok := splitIcebergTopLevelComma(rawInner); ok {
			return "MAP<" + dorisColumnIcebergDDLType(k, "") + ", " + dorisColumnIcebergDDLType(v, "") + ">"
		}
	}
	if strings.HasPrefix(dt, "STRUCT<") && strings.HasSuffix(dt, ">") {
		rawInner := rawDT[len("STRUCT<") : len(rawDT)-1]
		if converted, ok := convertDorisStructFields(rawInner, func(ft string) string {
			return dorisColumnIcebergDDLType(ft, "")
		}); ok {
			return converted
		}
	}
	return dt
}

// shouldEmitDorisPartitionBy reports whether Doris CREATE TABLE / Atlas HCL should emit
// a PARTITION BY clause. On Doris UNIQUE KEY tables, partition columns must be a subset
// of unique_key_columns; when they are not, PARTITION BY is omitted for Doris (while
// still emitted for Iceberg).
func shouldEmitDorisPartitionBy(uks, partCols []string) bool {
	if len(partCols) == 0 {
		return false
	}
	if len(uks) == 0 {
		return true
	}
	ukSet := make(map[string]bool, len(uks))
	for _, uk := range uks {
		ukSet[uk] = true
	}
	for _, pc := range partCols {
		if !ukSet[pc] {
			return false
		}
	}
	return true
}

// sanitizeDorisTenantSlug normalizes and validates a tenant slug for SQL DDL interpolation.
// Hyphens are normalized to underscores. Returns ("", false) if the slug contains
// any characters outside [a-zA-Z0-9_-].
func sanitizeDorisTenantSlug(tenantSlug string) (string, bool) {
	slug := strings.TrimSpace(tenantSlug)
	if slug == "" || slug == "${TENANT_SLUG}" {
		return "${TENANT_SLUG}", true
	}
	slug = strings.ReplaceAll(slug, "-", "_")
	if !isValidSQLIdentifier(slug) {
		return "", false
	}
	return slug, true
}

// isReservedGlobalPlatformDatabaseName reports whether dbName collides with a
// fixed scope schema or tenant_<slug> pattern during HCL/DDL round-trips.
func isReservedGlobalPlatformDatabaseName(dbName string) bool {
	lower := strings.ToLower(strings.TrimSpace(dbName))
	switch lower {
	case "telemetry", "audit", "terminology", "terminology_rag":
		return true
	}
	return strings.HasPrefix(lower, "tenant_")
}

func isDorisDynamicPartitionColumnType(colType string) bool {
	dt := strings.ToUpper(strings.TrimSpace(colType))
	if dt == "DATE" || dt == "DATEV2" || dt == "DATETIME" || dt == "DATETIMEV2" {
		return true
	}
	return (strings.HasPrefix(dt, "DATETIME(") || strings.HasPrefix(dt, "DATETIMEV2(")) && strings.HasSuffix(dt, ")")
}

// isValidDorisComment reports whether s is safe to emit inside a SQL COMMENT string
// literal (valid UTF-8, no DEL, and no ASCII control bytes other than \t, \n, \r).
func isValidDorisComment(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b < 0x20 && b != '\t' && b != '\n' && b != '\r') || b == 0x7f {
			return false
		}
	}
	return true
}

// quoteDorisSQLComment renders s as a double-quoted SQL COMMENT literal,
// escaping backslashes, double quotes, and whitespace control chars while
// preserving valid UTF-8 runes.
func quoteDorisSQLComment(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// validateDescriptorIdentifiers verifies that all table, column, index, default value,
// comment, governance, and type strings in t are safe for SQL DDL emission and that all
// referenced columns exist.
func validateDescriptorIdentifiers(t DorisTableDescriptor) bool {
	if !isValidSQLIdentifier(t.TableName) || !isValidDatabaseScope(t.DatabaseScope) || !isValidSyncTier(t.SyncTier) {
		return false
	}
	if !isValidDorisComment(t.Comment) || !isValidDorisComment(t.Domain) {
		return false
	}
	for _, tag := range t.Tags {
		if !isValidDorisComment(tag) {
			return false
		}
	}
	for _, rel := range t.SemanticRelations {
		if !isValidDorisComment(rel) {
			return false
		}
	}
	dbName := strings.TrimSpace(t.DatabaseName)
	if t.DatabaseScope == "GLOBAL_PLATFORM" && (dbName == "" || isReservedGlobalPlatformDatabaseName(dbName)) {
		return false
	}
	if dbName != "" && !isValidSQLIdentifier(dbName) {
		return false
	}
	if t.Buckets < 0 {
		return false
	}
	if !isValidDynamicPartitionTimeUnit(t.DynamicPartitionTimeUnit) {
		return false
	}
	if !isValidAutoPartitionTimeUnit(t.AutoPartitionTimeUnit) {
		return false
	}
	if strings.TrimSpace(t.AutoPartitionTimeUnit) != "" && strings.TrimSpace(t.DynamicPartitionTimeUnit) != "" {
		return false
	}
	if t.DynamicPartitionStart > 0 {
		return false
	}
	if prefix := strings.TrimSpace(t.DynamicPartitionPrefix); prefix != "" && !isValidSQLIdentifier(prefix) {
		return false
	}
	if t.GroupCommitIntervalMs < 0 {
		return false
	}
	if t.DisableGroupCommit && t.GroupCommitIntervalMs > 0 {
		return false
	}
	if t.DynamicPartitionHistoryPartitionNum < 0 {
		return false
	}
	if !isValidBucketTier(t.BucketTier) {
		return false
	}
	if !isValidAnnQuantizer(t.AnnQuantizer) {
		return false
	}
	if !isValidNgramBfGramSize(t.NgramBfGramSize) {
		return false
	}
	if !isValidNgramBfBfSize(t.NgramBfBfSize) {
		return false
	}
	if t.DynamicPartitionHistoryPartitionNum > 0 && (t.DynamicPartitionCreateHistoryPartition == nil || !*t.DynamicPartitionCreateHistoryPartition) {
		return false
	}
	if len(t.RowStoreColumns) > 0 && !t.StoreRowColumn {
		return false
	}
	if len(t.ClusterKey) > 0 && len(t.UniqueKeyColumns) == 0 {
		hasUK := false
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				hasUK = true
				break
			}
		}
		if !hasUK {
			return false
		}
	}
	if !isValidCompactionPolicy(t.CompactionPolicy) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(t.CompactionPolicy), "time_series") {
		if len(t.UniqueKeyColumns) > 0 {
			return false
		}
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				return false
			}
		}
	}
	if t.ColocateGroup != "" && !isValidSQLIdentifier(t.ColocateGroup) {
		return false
	}
	if t.StorageVaultName != "" && !isValidSQLIdentifier(t.StorageVaultName) {
		return false
	}
	if t.IcebergCatalog != "" && !isValidSQLIdentifier(t.IcebergCatalog) {
		return false
	}
	if t.WriterService != "" && !isValidServiceIdentifier(t.WriterService) {
		return false
	}
	for _, rs := range t.ReaderServices {
		if rs != "*" && !isValidServiceIdentifier(rs) {
			return false
		}
	}
	if t.EmbeddingDimension < 0 {
		return false
	}
	colSet := make(map[string]bool, len(t.Columns))
	for _, c := range t.Columns {
		if !isValidSQLIdentifier(c.ColumnName) || colSet[c.ColumnName] {
			return false
		}
		if c.DorisType != "" && !isValidSQLTypeSyntax(c.DorisType) {
			return false
		}
		if c.IcebergType != "" && !isValidSQLTypeSyntax(c.IcebergType) {
			return false
		}
		if c.DefaultValue != "" && (!isValidDorisDefaultValue(c.DefaultValue) || isDorisArrayStructType(c.DorisType)) {
			return false
		}
		if !isValidDorisComment(c.Comment) {
			return false
		}
		if !isValidDataClassification(c.Classification) || !isValidRlsDimension(c.RlsDimension) {
			return false
		}
		for _, tag := range c.Tags {
			if !isValidDorisComment(tag) {
				return false
			}
		}
		if c.SemanticRef != nil {
			if c.SemanticRef.TargetTable != "" && !isValidSQLIdentifier(c.SemanticRef.TargetTable) {
				return false
			}
			if c.SemanticRef.TargetColumn != "" && !isValidSQLIdentifier(c.SemanticRef.TargetColumn) {
				return false
			}
			if !isValidDorisComment(c.SemanticRef.Cardinality) || !isValidDorisComment(c.SemanticRef.Entity) {
				return false
			}
		}
		colSet[c.ColumnName] = true
	}
	if t.SequenceCol != "" && (!isValidSQLIdentifier(t.SequenceCol) || !colSet[t.SequenceCol]) {
		return false
	}
	if t.SequenceColumn != "" && (!isValidSQLIdentifier(t.SequenceColumn) || !colSet[t.SequenceColumn]) {
		return false
	}
	if t.DistributedByColumn != "" && (!isValidSQLIdentifier(t.DistributedByColumn) || !colSet[t.DistributedByColumn]) {
		return false
	}
	if t.DistributedByColumn != "" && len(t.DistributionColumns) > 0 {
		dedupDist := dedupDorisColumnList(t.DistributionColumns)
		if len(dedupDist) != 1 || dedupDist[0] != t.DistributedByColumn {
			return false
		}
	}
	for _, list := range [][]string{
		t.UniqueKeyColumns,
		t.PartitionByColumns,
		t.InvertedIndexColumns,
		t.NgramBfColumns,
		t.BloomFilterColumns,
		t.DuplicateKeyColumns,
		t.DistributionColumns,
		t.RowStoreColumns,
		t.ClusterKey,
	} {
		for _, id := range list {
			if !isValidSQLIdentifier(id) || !colSet[id] {
				return false
			}
		}
	}
	for _, idx := range t.Indexes {
		if idx.Name != "" && !isValidSQLIdentifier(idx.Name) {
			return false
		}
		for _, id := range idx.Columns {
			if !isValidSQLIdentifier(id) || !colSet[id] {
				return false
			}
		}
	}
	var ukCols []string
	if len(t.UniqueKeyColumns) > 0 {
		ukCols = dedupDorisColumnList(t.UniqueKeyColumns)
	} else {
		for _, c := range t.Columns {
			if c.IsUniqueKey {
				ukCols = append(ukCols, c.ColumnName)
			}
		}
		ukCols = dedupDorisColumnList(ukCols)
	}
	if len(ukCols) > 0 {
		ukSet := make(map[string]bool, len(ukCols))
		for _, uk := range ukCols {
			ukSet[uk] = true
		}
		if t.DistributedByColumn != "" && !ukSet[t.DistributedByColumn] {
			return false
		}
		for _, dc := range t.DistributionColumns {
			if !ukSet[dc] {
				return false
			}
		}
	}
	if strings.TrimSpace(t.AutoPartitionTimeUnit) != "" {
		partCols := effectiveDorisPhysicalPartitionCols(t)
		if len(partCols) == 1 {
			for _, c := range t.Columns {
				if c.ColumnName == partCols[0] && c.Nullable {
					return false
				}
			}
		}
	}
	return true
}

// dedupDorisColumnList returns a copy of cols with empty strings and duplicate
// column names removed while preserving first-seen order.
func dedupDorisColumnList(cols []string) []string {
	if len(cols) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(cols))
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// reorderDorisDescriptorColumns moves UNIQUE KEY or DUPLICATE KEY columns to the
// front of cols in key order and, when forceKeyNonNull is true, marks them
// non-nullable, preserving the relative order of all remaining columns.
func reorderDorisDescriptorColumns(cols []DorisColumnDescriptor, uks, dupKeys []string, forceKeyNonNull bool) []DorisColumnDescriptor {
	keyCols := uks
	if len(keyCols) == 0 && len(dupKeys) > 0 {
		keyCols = dupKeys
	}
	if len(keyCols) == 0 {
		return cols
	}
	colByName := make(map[string]DorisColumnDescriptor, len(cols))
	for _, c := range cols {
		colByName[c.ColumnName] = c
	}
	placed := make(map[string]bool, len(keyCols))
	reordered := make([]DorisColumnDescriptor, 0, len(cols))
	for _, k := range keyCols {
		if c, ok := colByName[k]; ok && !placed[k] {
			placed[k] = true
			if forceKeyNonNull {
				c.Nullable = false
			}
			reordered = append(reordered, c)
		}
	}
	for _, c := range cols {
		if !placed[c.ColumnName] {
			reordered = append(reordered, c)
		}
	}
	return reordered
}

// isDorisReservedKeyword reports whether colName is a reserved SQL keyword in
// Apache Doris 4.x that must be backtick-quoted in DDL statements.
func isDorisReservedKeyword(colName string) bool {
	switch strings.ToLower(colName) {
	case "system", "key", "keys", "order", "range", "values", "index", "rank",
		"group", "table", "tables", "database", "databases", "schema", "schemas",
		"partition", "partitions", "buckets", "desc", "describe", "asc", "default",
		"primary", "unique", "duplicate", "aggregate", "check", "references",
		"foreign", "constraint", "select", "from", "where", "join", "inner",
		"left", "right", "full", "outer", "cross", "on", "using", "in", "is",
		"null", "not", "and", "or", "xor", "as", "by", "limit", "offset",
		"having", "union", "intersect", "except", "all", "distinct", "case",
		"when", "then", "else", "end", "exists", "between", "like", "ilike",
		"regexp", "rlike", "div", "mod", "interval", "function", "procedure",
		"trigger", "view", "grant", "revoke", "show", "explain", "use", "set",
		"kill", "load", "export", "backup", "restore", "alter", "create", "drop",
		"truncate", "rename", "replace", "insert", "update", "delete", "merge",
		"into", "over", "window", "rows", "preceding", "following", "current",
		"true", "false", "properties", "inverted", "ngram_bf":
		return true
	default:
		return false
	}
}

// formatDorisDDLColumnIdent formats a column identifier for Doris/Iceberg DDL,
// quoting it with backticks when it collides with a Doris reserved keyword.
func formatDorisDDLColumnIdent(colName string) string {
	if isDorisReservedKeyword(colName) {
		return "`" + colName + "`"
	}
	return colName
}

// formatDorisDDLColumnIdentList formats a comma-separated list of column identifiers
// for Doris/Iceberg DDL, backtick-quoting any reserved keywords.
func formatDorisDDLColumnIdentList(cols []string) string {
	formatted := make([]string, len(cols))
	for i, c := range cols {
		formatted[i] = formatDorisDDLColumnIdent(c)
	}
	return strings.Join(formatted, ", ")
}

// resolveDorisEmbeddingDimension returns the validated HNSW vector dimension for t.
// When t.EmbeddingDimension > 0, that explicit dimension is returned; when unset (0),
// only clinical_concept_search (guaranteed to use 768-element vectors) defaults to 768.
func resolveDorisEmbeddingDimension(t DorisTableDescriptor) (int32, bool) {
	if t.EmbeddingDimension > 0 {
		return t.EmbeddingDimension, true
	}
	if t.EmbeddingDimension == 0 && t.TableName == "clinical_concept_search" {
		return 768, true
	}
	return 0, false
}

// BuildDorisCreateTableSQL renders a deterministic Apache Doris 4.x
// CREATE TABLE IF NOT EXISTS statement for this table descriptor.
// Returns an empty string if the table is Iceberg-only or fails identifier validation.
func (t DorisTableDescriptor) BuildDorisCreateTableSQL(tenantSlug string, buckets int) string {
	if !validateDescriptorIdentifiers(t) {
		return ""
	}
	if t.SyncTier == "ICEBERG_ONLY" {
		return ""
	}

	// Determine UNIQUE KEY and DUPLICATE KEY columns (deduplicated in first-seen order).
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

	// Global terminology release-partitioned tables without Doris unique/duplicate keys
	// live exclusively in the Apache Iceberg catalog (<catalog>.terminology.*).
	if t.DatabaseScope == "GLOBAL_TERMINOLOGY" && t.SyncTier == "RELEASE_PARTITIONED" &&
		len(uks) == 0 && len(dupKeys) == 0 {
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
	if t.DistributedByColumn != "" && !isDorisKeyEligibleType(colTypes[t.DistributedByColumn]) {
		return ""
	}
	for _, dc := range dedupDorisColumnList(t.DistributionColumns) {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}

	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return ""
	}
	bucketStr := tenantBucketPlaceholder(t.BucketTier)
	if buckets > 0 {
		bucketStr = strconv.Itoa(buckets)
	} else if t.Buckets > 0 {
		bucketStr = strconv.Itoa(t.Buckets)
	} else if t.AutoBuckets {
		bucketStr = "AUTO"
	}

	var fullTableName string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		fullTableName = "internal.terminology." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "1"
		}
	case "GLOBAL_TERMINOLOGY_RAG":
		fullTableName = "internal.terminology_rag." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "8"
		}
	case "GLOBAL_TELEMETRY":
		fullTableName = "internal.telemetry." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "8"
		}
	case "GLOBAL_PLATFORM":
		fullTableName = "internal." + formatDorisDDLColumnIdent(strings.TrimSpace(t.DatabaseName)) + "." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "AUTO"
		}
	default:
		fullTableName = "internal.tenant_" + slug + "." + t.TableName
	}

	var bodyLines []string
	for _, c := range orderedCols {
		colIdent := formatDorisDDLColumnIdent(c.ColumnName)
		line := fmt.Sprintf("    %s %s", colIdent, c.DorisType)
		if !c.Nullable {
			line += " NOT NULL"
			upperType := strings.ToUpper(strings.TrimSpace(c.DorisType))
			if c.DefaultValue != "" {
				line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
			} else if isDorisArrayStructType(upperType) {
			} else if strings.HasPrefix(upperType, "ARRAY<") && c.ColumnName != "embedding" {
				line += ` DEFAULT "[]"`
			} else if c.ColumnName == "record_status" {
				line += ` DEFAULT "ACTIVE"`
			} else if c.IsSequenceCol {
				line += ` DEFAULT "0"`
			} else if upperType == "BOOLEAN" && !c.IsUniqueKey {
				line += ` DEFAULT "false"`
			} else if (upperType == "SMALLINT" || upperType == "INT") && !c.IsUniqueKey &&
				(strings.HasSuffix(c.ColumnName, "_count") || c.ColumnName == "display_order") {
				line += ` DEFAULT "0"`
			} else if upperType == "DOUBLE" && !c.IsUniqueKey && c.ColumnName == "additive_offset" {
				line += ` DEFAULT "0.0"`
			}
		} else if c.DefaultValue != "" {
			line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
		}
		if c.Comment != "" {
			line += " COMMENT " + quoteDorisSQLComment(c.Comment)
		}
		bodyLines = append(bodyLines, line)
	}

	// Collect inverted index columns in deterministic order without duplicates.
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
			bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_%s_bm25 (%s) USING INVERTED PROPERTIES ("parser" = "english", "support_phrase" = "true", "lower_case" = "true")`, idxCol, formatDorisDDLColumnIdent(idxCol)))
		} else {
			bodyLines = append(bodyLines, fmt.Sprintf("    INDEX idx_%s_%s (%s) USING INVERTED", t.TableName, idxCol, formatDorisDDLColumnIdent(idxCol)))
		}
	}
	for _, ngCol := range ngramCols {
		bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_ngram_%s_%s (%s) USING NGRAM_BF PROPERTIES ("gram_size" = "%d", "bf_size" = "%d")`, t.TableName, ngCol, formatDorisDDLColumnIdent(ngCol), resolveNgramBfGramSize(t.NgramBfGramSize), resolveNgramBfBfSize(t.NgramBfBfSize)))
	}
	if len(uks) == 0 {
		if embDim, ok := resolveDorisEmbeddingDimension(t); ok {
			annProps := fmt.Sprintf(`"index_type" = "hnsw", "metric_type" = "l2_distance", "dim" = "%d"`, embDim)
			if q := strings.ToLower(strings.TrimSpace(t.AnnQuantizer)); q != "" {
				annProps += fmt.Sprintf(`, "quantizer" = %q`, q)
			}
			for _, c := range orderedCols {
				if c.ColumnName == "embedding" && !c.Nullable && colTypes[c.ColumnName] == "ARRAY<FLOAT>" {
					bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_%s_hnsw (%s) USING ANN PROPERTIES (%s)`, c.ColumnName, formatDorisDDLColumnIdent(c.ColumnName), annProps))
				}
			}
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

	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(fullTableName)
	b.WriteString(" (\n")
	b.WriteString(strings.Join(bodyLines, ",\n"))
	b.WriteString("\n)\n")

	var distCols []string
	if len(t.DistributionColumns) > 0 {
		distCols = dedupDorisColumnList(t.DistributionColumns)
	} else if t.DistributedByColumn != "" {
		distCols = []string{t.DistributedByColumn}
	}
	if len(uks) > 0 {
		b.WriteString("UNIQUE KEY(")
		b.WriteString(formatDorisDDLColumnIdentList(uks))
		b.WriteString(")\n")
		if len(t.ClusterKey) > 0 {
			b.WriteString("CLUSTER BY(")
			b.WriteString(formatDorisDDLColumnIdentList(dedupDorisColumnList(t.ClusterKey)))
			b.WriteString(")\n")
		}
		if len(distCols) == 0 {
			if len(uks) > 1 && uks[0] == "tenant_id" {
				distCols = []string{uks[1]}
			} else {
				distCols = []string{uks[0]}
			}
		}
	} else if len(dupKeys) > 0 {
		b.WriteString("DUPLICATE KEY(")
		b.WriteString(formatDorisDDLColumnIdentList(dupKeys))
		b.WriteString(")\n")
		if len(distCols) == 0 {
			distCols = []string{dupKeys[0]}
		}
	} else if len(orderedCols) > 0 {
		b.WriteString("DUPLICATE KEY(")
		b.WriteString(formatDorisDDLColumnIdent(orderedCols[0].ColumnName))
		b.WriteString(")\n")
		if len(distCols) == 0 {
			distCols = []string{orderedCols[0].ColumnName}
		}
	}
	for _, dc := range distCols {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}
	if t.Comment != "" {
		b.WriteString("COMMENT ")
		b.WriteString(quoteDorisSQLComment(t.Comment))
		b.WriteString("\n")
	}
	if len(partCols) > 0 {
		if autoUnit != "" {
			b.WriteString("AUTO PARTITION BY RANGE (date_trunc(`")
			b.WriteString(partCols[0])
			b.WriteString("`, '")
			b.WriteString(strings.ToLower(autoUnit))
			b.WriteString("')) ()\n")
		} else {
			partKind := "LIST"
			if strings.HasPrefix(colTypes[partCols[0]], "DATE") || dynUnit != "" {
				partKind = "RANGE"
			}
			b.WriteString("PARTITION BY ")
			b.WriteString(partKind)
			b.WriteString("(")
			b.WriteString(formatDorisDDLColumnIdentList(partCols))
			b.WriteString(") ()\n")
		}
	}
	if len(distCols) > 0 {
		b.WriteString("DISTRIBUTED BY HASH(")
		b.WriteString(formatDorisDDLColumnIdentList(distCols))
		b.WriteString(") BUCKETS ")
		b.WriteString(bucketStr)
		b.WriteString("\n")
	}

	var props []string
	if t.StorageVaultName != "" {
		props = append(props, fmt.Sprintf(`    "storage_vault_name" = %q`, t.StorageVaultName))
	}
	props = append(props, `    "compression" = "zstd"`)
	if len(uks) > 0 {
		props = append(props, `    "enable_unique_key_merge_on_write" = "true"`)
	}

	seqCol := t.SequenceCol
	if seqCol == "" {
		for _, c := range t.Columns {
			if c.IsSequenceCol {
				seqCol = c.ColumnName
				break
			}
		}
	}
	if seqCol != "" {
		props = append(props, fmt.Sprintf(`    "function_column.sequence_col" = %q`, seqCol))
	}
	if t.ColocateGroup != "" {
		props = append(props, fmt.Sprintf(`    "colocate_with" = %q`, t.ColocateGroup))
	}
	if t.FileCacheTTLSeconds > 0 {
		props = append(props, fmt.Sprintf(`    "file_cache_ttl_seconds" = "%d"`, t.FileCacheTTLSeconds))
	}
	if !t.DisableGroupCommit {
		if t.GroupCommitIntervalMs > 0 {
			props = append(props, fmt.Sprintf(`    "group_commit_interval_ms" = "%d"`, t.GroupCommitIntervalMs))
		} else if t.DatabaseScope == "TENANT" || t.DatabaseScope == "" {
			props = append(props, `    "group_commit_interval_ms" = "2000"`)
		}
	}
	if t.StoreRowColumn {
		props = append(props, `    "store_row_column" = "true"`)
		if rsCols := dedupDorisColumnList(t.RowStoreColumns); len(rsCols) > 0 {
			props = append(props, fmt.Sprintf(`    "row_store_columns" = %q`, strings.Join(rsCols, ",")))
		}
	}
	if cp := strings.ToLower(strings.TrimSpace(t.CompactionPolicy)); cp != "" {
		props = append(props, fmt.Sprintf(`    "compaction_policy" = %q`, cp))
	}
	if t.LightSchemaChange != nil {
		props = append(props, fmt.Sprintf(`    "light_schema_change" = "%t"`, *t.LightSchemaChange))
	}
	if len(bloomCols) > 0 {
		props = append(props, fmt.Sprintf(`    "bloom_filter_columns" = %q`, strings.Join(bloomCols, ", ")))
	}
	props = appendDorisDynamicPartitionProperties(props, t, bucketStr)

	b.WriteString("PROPERTIES (\n")
	b.WriteString(strings.Join(props, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// tenantBucketPlaceholder maps a BucketTier name to its Doris/HCL template variable.
func tenantBucketPlaceholder(tier string) string {
	switch strings.ToUpper(strings.TrimSpace(tier)) {
	case "TENANT_SMALL_BUCKETS":
		return "${TENANT_SMALL_BUCKETS}"
	case "TENANT_CONFIG_BUCKETS":
		return "${TENANT_CONFIG_BUCKETS}"
	default:
		return "${TENANT_BUCKETS}"
	}
}

// appendDorisDynamicPartitionProperties appends dynamic_partition.* table properties
// when t.DynamicPartitionTimeUnit is non-empty.
// dynamic_partition.buckets is intentionally omitted so Doris 4.2 inherits BUCKETS.
func appendDorisDynamicPartitionProperties(props []string, t DorisTableDescriptor, _ string) []string {
	dynUnit := strings.ToUpper(strings.TrimSpace(t.DynamicPartitionTimeUnit))
	if dynUnit == "" {
		return props
	}
	dynPrefix := strings.TrimSpace(t.DynamicPartitionPrefix)
	if dynPrefix == "" {
		dynPrefix = "p"
	}
	enableVal := "true"
	if t.DynamicPartitionDisabled {
		enableVal = "false"
	}
	props = append(props,
		fmt.Sprintf(`    "dynamic_partition.enable" = %q`, enableVal),
		fmt.Sprintf(`    "dynamic_partition.time_unit" = %q`, dynUnit),
	)
	if t.DynamicPartitionStart < 0 {
		props = append(props, fmt.Sprintf(`    "dynamic_partition.start" = "%d"`, t.DynamicPartitionStart))
	}
	props = append(props,
		fmt.Sprintf(`    "dynamic_partition.end" = "%d"`, t.DynamicPartitionEnd),
		fmt.Sprintf(`    "dynamic_partition.prefix" = %q`, dynPrefix),
	)
	if t.DynamicPartitionCreateHistoryPartition != nil {
		props = append(props, fmt.Sprintf(`    "dynamic_partition.create_history_partition" = "%t"`, *t.DynamicPartitionCreateHistoryPartition))
	}
	if t.DynamicPartitionHistoryPartitionNum > 0 {
		props = append(props, fmt.Sprintf(`    "dynamic_partition.history_partition_num" = "%d"`, t.DynamicPartitionHistoryPartitionNum))
	}
	return props
}

// BuildStarRocksCreateTableSQL renders a deterministic StarRocks 4.x
// CREATE TABLE IF NOT EXISTS statement for this table descriptor.
// Returns an empty string if the table is Iceberg-only or fails identifier validation.
func (t DorisTableDescriptor) BuildStarRocksCreateTableSQL(tenantSlug string, buckets int) string {
	if !validateDescriptorIdentifiers(t) {
		return ""
	}
	if t.SyncTier == "ICEBERG_ONLY" {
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

	if t.DatabaseScope == "GLOBAL_TERMINOLOGY" && t.SyncTier == "RELEASE_PARTITIONED" &&
		len(uks) == 0 && len(dupKeys) == 0 {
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
	if t.DistributedByColumn != "" && !isDorisKeyEligibleType(colTypes[t.DistributedByColumn]) {
		return ""
	}
	for _, dc := range dedupDorisColumnList(t.DistributionColumns) {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}
	for _, dc := range dedupDorisColumnList(t.DistributionColumns) {
		if !isDorisKeyEligibleType(colTypes[dc]) {
			return ""
		}
	}

	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return ""
	}
	bucketStr := tenantBucketPlaceholder(t.BucketTier)
	if buckets > 0 {
		bucketStr = strconv.Itoa(buckets)
	} else if t.Buckets > 0 {
		bucketStr = strconv.Itoa(t.Buckets)
	} else if t.AutoBuckets {
		// StarRocks 4.0 selects buckets automatically when the BUCKETS clause is omitted.
		bucketStr = ""
	}

	var fullTableName string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		fullTableName = "internal.terminology." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "1"
		}
	case "GLOBAL_TERMINOLOGY_RAG":
		fullTableName = "internal.terminology_rag." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "8"
		}
	case "GLOBAL_TELEMETRY":
		fullTableName = "internal.telemetry." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = "8"
		}
	case "GLOBAL_PLATFORM":
		fullTableName = "internal." + formatDorisDDLColumnIdent(strings.TrimSpace(t.DatabaseName)) + "." + t.TableName
		if buckets <= 0 && t.Buckets <= 0 && !t.AutoBuckets {
			bucketStr = ""
		}
	default:
		fullTableName = "internal.tenant_" + slug + "." + t.TableName
	}

	var bodyLines []string
	for _, c := range orderedCols {
		colIdent := formatDorisDDLColumnIdent(c.ColumnName)
		srType := colTypes[c.ColumnName]
		line := fmt.Sprintf("    %s %s", colIdent, srType)
		if !c.Nullable {
			line += " NOT NULL"
			if c.DefaultValue != "" {
				line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
			} else if isDorisArrayStructType(srType) {
			} else if strings.HasPrefix(srType, "ARRAY<") && c.ColumnName != "embedding" {
				line += ` DEFAULT "[]"`
			} else if c.ColumnName == "record_status" {
				line += ` DEFAULT "ACTIVE"`
			} else if c.IsSequenceCol {
				line += ` DEFAULT "0"`
			} else if srType == "BOOLEAN" && !c.IsUniqueKey {
				line += ` DEFAULT "false"`
			} else if (srType == "SMALLINT" || srType == "INT") && !c.IsUniqueKey &&
				(strings.HasSuffix(c.ColumnName, "_count") || c.ColumnName == "display_order") {
				line += ` DEFAULT "0"`
			} else if srType == "DOUBLE" && !c.IsUniqueKey && c.ColumnName == "additive_offset" {
				line += ` DEFAULT "0.0"`
			}
		} else if c.DefaultValue != "" {
			line += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
		}
		if c.Comment != "" {
			line += " COMMENT " + quoteDorisSQLComment(c.Comment)
		}
		bodyLines = append(bodyLines, line)
	}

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
		if colTypes[idxCol] == "STRING" || colTypes[idxCol] == "TEXT" {
			bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_%s_bm25 (%s) USING GIN("parser" = "english")`, idxCol, formatDorisDDLColumnIdent(idxCol)))
		} else if !strings.HasPrefix(colTypes[idxCol], "ARRAY<") {
			bodyLines = append(bodyLines, fmt.Sprintf("    INDEX idx_%s_%s (%s) USING BITMAP", t.TableName, idxCol, formatDorisDDLColumnIdent(idxCol)))
		}
	}
	for _, ngCol := range ngramCols {
		bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_ngram_%s_%s (%s) USING NGRAMBF ("gram_num" = "%d", "bloom_filter_fpp" = "0.05")`, t.TableName, ngCol, formatDorisDDLColumnIdent(ngCol), resolveNgramBfGramSize(t.NgramBfGramSize)))
	}
	if len(uks) == 0 {
		if embDim, ok := resolveDorisEmbeddingDimension(t); ok {
			for _, c := range orderedCols {
				if c.ColumnName == "embedding" && !c.Nullable && colTypes[c.ColumnName] == "ARRAY<FLOAT>" {
					bodyLines = append(bodyLines, fmt.Sprintf(`    INDEX idx_%s_hnsw (%s) USING VECTOR ("index_type" = "hnsw", "metric_type" = "l2_distance", "dim" = "%d")`, c.ColumnName, formatDorisDDLColumnIdent(c.ColumnName), embDim))
				}
			}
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

	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(fullTableName)
	b.WriteString(" (\n")
	b.WriteString(strings.Join(bodyLines, ",\n"))
	b.WriteString("\n)\n")

	var distCols []string
	if len(t.DistributionColumns) > 0 {
		distCols = dedupDorisColumnList(t.DistributionColumns)
	} else if t.DistributedByColumn != "" {
		distCols = []string{t.DistributedByColumn}
	}
	if len(uks) > 0 {
		b.WriteString("PRIMARY KEY(")
		b.WriteString(formatDorisDDLColumnIdentList(uks))
		b.WriteString(")\n")
		if len(distCols) == 0 {
			if len(uks) > 1 && uks[0] == "tenant_id" {
				distCols = []string{uks[1]}
			} else {
				distCols = []string{uks[0]}
			}
		}
	} else if len(dupKeys) > 0 {
		b.WriteString("DUPLICATE KEY(")
		b.WriteString(formatDorisDDLColumnIdentList(dupKeys))
		b.WriteString(")\n")
		if len(distCols) == 0 {
			distCols = []string{dupKeys[0]}
		}
	} else if len(orderedCols) > 0 {
		b.WriteString("DUPLICATE KEY(")
		b.WriteString(formatDorisDDLColumnIdent(orderedCols[0].ColumnName))
		b.WriteString(")\n")
		if len(distCols) == 0 {
			distCols = []string{orderedCols[0].ColumnName}
		}
	}
	if t.Comment != "" {
		b.WriteString("COMMENT ")
		b.WriteString(quoteDorisSQLComment(t.Comment))
		b.WriteString("\n")
	}
	if len(partCols) > 0 {
		partKind := "LIST"
		if strings.HasPrefix(colTypes[partCols[0]], "DATE") || dynUnit != "" || autoUnit != "" {
			partKind = "RANGE"
		}
		b.WriteString("PARTITION BY ")
		b.WriteString(partKind)
		b.WriteString("(")
		b.WriteString(formatDorisDDLColumnIdentList(partCols))
		b.WriteString(") ()\n")
	}
	if len(distCols) > 0 {
		b.WriteString("DISTRIBUTED BY HASH(")
		b.WriteString(formatDorisDDLColumnIdentList(distCols))
		if bucketStr != "" {
			b.WriteString(") BUCKETS ")
			b.WriteString(bucketStr)
		} else {
			b.WriteString(")")
		}
		b.WriteString("\n")
	}

	var props []string
	if t.StorageVaultName != "" {
		props = append(props, fmt.Sprintf(`    "storage_volume" = %q`, t.StorageVaultName))
		props = append(props, `    "datacache.enable" = "true"`)
	}
	props = append(props, `    "compression" = "zstd"`)
	if len(uks) > 0 || t.EnableMoW {
		props = append(props, `    "enable_persistent_index" = "true"`)
	}

	seqCol := strings.TrimSpace(t.SequenceCol)
	if seqCol == "" {
		seqCol = strings.TrimSpace(t.SequenceColumn)
	}
	if seqCol == "" {
		for _, c := range t.Columns {
			if c.IsSequenceCol {
				seqCol = c.ColumnName
				break
			}
		}
	}
	if seqCol != "" {
		props = append(props, fmt.Sprintf(`    "function_column.sequence_col" = %q`, seqCol))
	}
	if t.ColocateGroup != "" {
		props = append(props, fmt.Sprintf(`    "colocate_with" = %q`, t.ColocateGroup))
	}
	if len(bloomCols) > 0 {
		props = append(props, fmt.Sprintf(`    "bloom_filter_columns" = %q`, strings.Join(bloomCols, ", ")))
	}
	props = appendDorisDynamicPartitionProperties(props, t, bucketStr)

	b.WriteString("PROPERTIES (\n")
	b.WriteString(strings.Join(props, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// BuildIcebergCreateTableSQL renders a deterministic Apache Iceberg
// CREATE TABLE IF NOT EXISTS statement for this table descriptor.
// Returns an empty string if SyncTier == "INTERNAL_ONLY" or identifier validation fails.
func (t DorisTableDescriptor) BuildIcebergCreateTableSQL(tenantSlug string) string {
	if !validateDescriptorIdentifiers(t) {
		return ""
	}
	if t.SyncTier == "INTERNAL_ONLY" {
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
	if len(uks) == 0 && len(dupKeys) == 0 && len(orderedCols) > 0 &&
		t.SyncTier != "ICEBERG_ONLY" &&
		(t.DatabaseScope != "GLOBAL_TERMINOLOGY" || t.SyncTier != "RELEASE_PARTITIONED") {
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

	var fullTableName string
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		fullTableName = catalog + ".terminology." + t.TableName
	case "GLOBAL_TELEMETRY":
		fullTableName = catalog + ".telemetry." + t.TableName
	case "GLOBAL_TERMINOLOGY_RAG":
		fullTableName = catalog + ".terminology_rag." + t.TableName
	case "GLOBAL_PLATFORM":
		fullTableName = catalog + "." + formatDorisDDLColumnIdent(strings.TrimSpace(t.DatabaseName)) + "." + t.TableName
	default:
		fullTableName = catalog + ".tenant_" + slug + "." + t.TableName
	}

	var bodyLines []string
	for _, c := range orderedCols {
		colIdent := formatDorisDDLColumnIdent(c.ColumnName)
		iceType := dorisColumnIcebergDDLType(c.DorisType, c.IcebergType)
		line := fmt.Sprintf("    %s %s", colIdent, iceType)
		if !c.Nullable {
			line += " NOT NULL"
		}
		if c.Comment != "" {
			line += " COMMENT " + quoteDorisSQLComment(c.Comment)
		}
		bodyLines = append(bodyLines, line)
	}

	partCols := effectiveDorisPartitionCols(t)

	var b strings.Builder
	b.WriteString("CREATE TABLE IF NOT EXISTS ")
	b.WriteString(fullTableName)
	b.WriteString(" (\n")
	b.WriteString(strings.Join(bodyLines, ",\n"))
	b.WriteString("\n)\n")
	if t.Comment != "" {
		b.WriteString("COMMENT ")
		b.WriteString(quoteDorisSQLComment(t.Comment))
		b.WriteString("\n")
	}

	if len(partCols) > 0 {
		b.WriteString("PARTITION BY LIST (")
		b.WriteString(formatDorisDDLColumnIdentList(partCols))
		b.WriteString(") ()\n")
	}

	var props []string
	props = append(props, `    "compression_codec" = "zstd"`)
	if len(bloomCols) > 0 {
		for _, bf := range bloomCols {
			props = append(props, fmt.Sprintf(`    "write.parquet.bloom-filter-enabled.column.%s" = "true"`, bf))
		}
	} else if (t.DatabaseScope == "TENANT" || t.DatabaseScope == "") && ((len(t.Columns) > 0 && t.Columns[0].ColumnName == "patient_id") || (len(orderedCols) > 0 && orderedCols[0].ColumnName == "patient_id")) {
		props = append(props, `    "write.parquet.bloom-filter-enabled.column.patient_id" = "true"`)
	}

	b.WriteString("PROPERTIES (\n")
	b.WriteString(strings.Join(props, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

type ddlBlock struct {
	goName         string
	tableName      string
	writerService  string
	readerServices []string
	sql            string
}

// generateDorisDDLFiles emits <prefix>_doris.sql and <prefix>_iceberg.sql
// for all Doris/Iceberg tables in the proto file (or consolidates to opts.OutputFile if valid).
func generateDorisDDLFiles(gen *protogen.Plugin, file *protogen.File, opts *Options, tables []*dorisTableIR) error {
	outOverride := ""
	if opts != nil {
		outOverride = opts.OutputFile
	}
	return generateConsolidatedDorisDDLFiles(gen, []*protogen.File{file}, tables, outOverride)
}

func generateConsolidatedDorisDDLFiles(gen *protogen.Plugin, files []*protogen.File, tables []*dorisTableIR, outputFile string) error {
	if len(files) == 0 || len(tables) == 0 {
		return nil
	}
	var dorisBlocks []ddlBlock
	var icebergBlocks []ddlBlock

	for _, tbl := range tables {
		if sql := tbl.Descriptor.BuildDorisCreateTableSQL("", 0); sql != "" {
			dorisBlocks = append(dorisBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            sql,
			})
		}
		if sql := tbl.Descriptor.BuildIcebergCreateTableSQL(""); sql != "" {
			icebergBlocks = append(icebergBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            sql,
			})
		}
	}

	if outputFile != "" && len(dorisBlocks) > 0 && len(icebergBlocks) > 0 {
		return fmt.Errorf("output_file %q cannot consolidate both Doris and Iceberg DDL outputs", outputFile)
	}

	sources := make([]string, 0, len(files))
	for _, f := range files {
		sources = append(sources, f.Desc.Path())
	}
	sourceDesc := strings.Join(sources, ", ")

	writeDDL := func(defaultSuffix, backendLabel string, blocks []ddlBlock) error {
		filename, err := resolveOutputFilename(files[0].GeneratedFilenamePrefix, defaultSuffix, outputFile)
		if err != nil {
			return err
		}
		g := gen.NewGeneratedFile(filename, "")
		g.P("-- Code generated by proto2type. DO NOT EDIT.")
		g.P("-- source: ", sourceDesc)
		g.P("-- backend: ", backendLabel, " (ddl)")
		g.P()
		for i, blk := range blocks {
			if i > 0 {
				g.P()
			}
			g.P("-- ", blk.goName, " (", blk.tableName, ")")
			if blk.writerService != "" {
				g.P("-- writer_service: ", blk.writerService)
			}
			if len(blk.readerServices) > 0 {
				g.P("-- reader_services: ", strings.Join(blk.readerServices, ", "))
			}
			g.P(blk.sql)
		}
		return nil
	}

	if len(dorisBlocks) > 0 {
		if err := writeDDL("_doris.sql", "doris", dorisBlocks); err != nil {
			return err
		}
	}
	if len(icebergBlocks) > 0 {
		if err := writeDDL("_iceberg.sql", "iceberg", icebergBlocks); err != nil {
			return err
		}
	}
	return nil
}

// generateStarRocksDDLFile emits <prefix>_starrocks.sql for all StarRocks tables in the proto file.
func generateStarRocksDDLFile(gen *protogen.Plugin, file *protogen.File, opts *Options, tables []*dorisTableIR) error {
	outOverride := ""
	if opts != nil {
		outOverride = opts.OutputFile
	}
	return generateConsolidatedStarRocksDDLFile(gen, []*protogen.File{file}, tables, outOverride)
}

func generateConsolidatedStarRocksDDLFile(gen *protogen.Plugin, files []*protogen.File, tables []*dorisTableIR, outputFile string) error {
	if len(files) == 0 {
		return nil
	}
	var srBlocks []ddlBlock
	for _, tbl := range tables {
		if sql := tbl.Descriptor.BuildStarRocksCreateTableSQL("", 0); sql != "" {
			srBlocks = append(srBlocks, ddlBlock{
				goName:         tbl.GoName,
				tableName:      tbl.Descriptor.TableName,
				writerService:  tbl.Descriptor.WriterService,
				readerServices: tbl.Descriptor.ReaderServices,
				sql:            sql,
			})
		}
	}
	if len(srBlocks) == 0 {
		return nil
	}
	srFilename, err := resolveOutputFilename(files[0].GeneratedFilenamePrefix, "_starrocks.sql", outputFile)
	if err != nil {
		return err
	}
	sources := make([]string, 0, len(files))
	for _, f := range files {
		sources = append(sources, f.Desc.Path())
	}
	sg := gen.NewGeneratedFile(srFilename, "")
	sg.P("-- Code generated by proto2type. DO NOT EDIT.")
	sg.P("-- source: ", strings.Join(sources, ", "))
	sg.P("-- backend: starrocks (ddl)")
	sg.P()

	for i, blk := range srBlocks {
		if i > 0 {
			sg.P()
		}
		sg.P("-- ", blk.goName, " (", blk.tableName, ")")
		if blk.writerService != "" {
			sg.P("-- writer_service: ", blk.writerService)
		}
		if len(blk.readerServices) > 0 {
			sg.P("-- reader_services: ", strings.Join(blk.readerServices, ", "))
		}
		sg.P(blk.sql)
	}
	return nil
}
