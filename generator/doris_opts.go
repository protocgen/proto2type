package generator

import (
	"fmt"
	"math"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	proto2typepb "github.com/protocgen/proto2type/proto/proto2type"
)

const (
	// proto2typeExtensionNumber is the permanent proto2type option extension (1307).
	proto2typeExtensionNumber protowire.Number = 1307
	// legacyColumnMetaExtensionNumber is the wire-compatible legacy column_meta extension on FieldOptions (50200).
	legacyColumnMetaExtensionNumber protowire.Number = 50200
	// legacyTableMetaExtensionNumber is the wire-compatible legacy table_meta extension on MessageOptions (50201).
	legacyTableMetaExtensionNumber protowire.Number = 50201
)

// IndexPartIR holds a single column or expression entry in an ordered index definition.
type IndexPartIR struct {
	Column  string
	Expr    string
	Opclass string
	Desc    bool
}

// IndexDefIR holds a relational index definition from TableOptions.indexes.
type IndexDefIR struct {
	Name        string
	Columns     []string
	Unique      bool
	DescColumns []string
	Where       string
	Expressions []string
	Parts       []IndexPartIR
}

func indexPartsEqual(a, b []IndexPartIR) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ForeignKeyDefIR holds a table-level foreign key definition from TableOptions.foreign_keys.
type ForeignKeyDefIR struct {
	Name       string
	Columns    []string
	RefTable   string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

// CheckDefIR holds a check constraint definition from TableOptions.checks.
type CheckDefIR struct {
	Name string
	Expr string
}

// ForeignKeyIR holds a relational foreign key reference from ColumnOptions / FieldOptions.
type ForeignKeyIR struct {
	RefTable  string
	RefColumn string
	OnDelete  string
	OnUpdate  string
}

// DorisTableMetaIR holds Apache Doris 4.x, Apache Iceberg, and PostgreSQL table-level
// metadata extracted from either (proto2type.message).table (extension 1307)
// or legacy table_meta (extension 50201).
type DorisTableMetaIR struct {
	TableName                              string
	DatabaseScope                          string
	SyncTier                               string
	UniqueKeyColumns                       []string
	PartitionByColumns                     []string
	ColocateGroup                          string
	SequenceCol                            string
	InvertedIndexColumns                   []string
	NgramBfColumns                         []string
	BloomFilterColumns                     []string
	DistributedByColumn                    string
	DistributedByColumns                   []string
	DuplicateKeyColumns                    []string
	FileCacheTTLSeconds                    int32
	StorageVaultName                       string
	IcebergCatalog                         string
	EmbeddingDimension                     int32
	WriterService                          string
	ReaderServices                         []string
	PrimaryKeyFields                       []string
	Indexes                                []IndexDefIR
	Checks                                 []CheckDefIR
	IsSingleton                            bool
	ForeignKeys                            []ForeignKeyDefIR
	SingletonCheckName                     string
	SingletonCheckExpr                     string
	DatabaseName                           string
	Buckets                                int32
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
	Domain                                 string
	Tags                                   []string
	SemanticRelations                      []string
	FromLegacyDorisExt                     bool
}

// isEmpty reports whether m is nil or has all zero-valued fields.
func (m *DorisTableMetaIR) isEmpty() bool {
	if m == nil {
		return true
	}
	return m.TableName == "" &&
		m.DatabaseScope == "" &&
		m.SyncTier == "" &&
		len(m.UniqueKeyColumns) == 0 &&
		len(m.PartitionByColumns) == 0 &&
		m.ColocateGroup == "" &&
		m.SequenceCol == "" &&
		len(m.InvertedIndexColumns) == 0 &&
		len(m.NgramBfColumns) == 0 &&
		len(m.BloomFilterColumns) == 0 &&
		m.DistributedByColumn == "" &&
		len(m.DistributedByColumns) == 0 &&
		len(m.DuplicateKeyColumns) == 0 &&
		m.FileCacheTTLSeconds == 0 &&
		m.StorageVaultName == "" &&
		m.IcebergCatalog == "" &&
		m.EmbeddingDimension == 0 &&
		m.WriterService == "" &&
		len(m.ReaderServices) == 0 &&
		len(m.PrimaryKeyFields) == 0 &&
		len(m.Indexes) == 0 &&
		len(m.Checks) == 0 &&
		!m.IsSingleton &&
		len(m.ForeignKeys) == 0 &&
		m.SingletonCheckName == "" &&
		m.SingletonCheckExpr == "" &&
		m.DatabaseName == "" &&
		m.Buckets == 0 &&
		m.DynamicPartitionTimeUnit == "" &&
		m.DynamicPartitionStart == 0 &&
		m.DynamicPartitionEnd == 0 &&
		m.DynamicPartitionPrefix == "" &&
		m.AutoPartitionTimeUnit == "" &&
		m.GroupCommitIntervalMs == 0 &&
		m.CompactionPolicy == "" &&
		m.LightSchemaChange == nil &&
		!m.StoreRowColumn &&
		len(m.RowStoreColumns) == 0 &&
		len(m.ClusterKey) == 0 &&
		m.BucketTier == "" &&
		m.DynamicPartitionCreateHistoryPartition == nil &&
		m.DynamicPartitionHistoryPartitionNum == 0 &&
		!m.DisableGroupCommit &&
		m.AnnQuantizer == "" &&
		m.NgramBfGramSize == 0 &&
		m.NgramBfBfSize == 0 &&
		m.Domain == "" &&
		len(m.Tags) == 0 &&
		len(m.SemanticRelations) == 0
}

// hasDorisSpecificFields reports whether m has any Doris, StarRocks, or Iceberg
// table-level option set (excluding PostgreSQL-only and service-ownership-only fields).
func (m *DorisTableMetaIR) hasDorisSpecificFields() bool {
	if m == nil {
		return false
	}
	return m.FromLegacyDorisExt ||
		m.DatabaseScope != "" ||
		m.SyncTier != "" ||
		len(m.UniqueKeyColumns) > 0 ||
		len(m.PartitionByColumns) > 0 ||
		m.ColocateGroup != "" ||
		m.SequenceCol != "" ||
		len(m.InvertedIndexColumns) > 0 ||
		len(m.NgramBfColumns) > 0 ||
		len(m.BloomFilterColumns) > 0 ||
		m.DistributedByColumn != "" ||
		len(m.DistributedByColumns) > 0 ||
		len(m.DuplicateKeyColumns) > 0 ||
		m.FileCacheTTLSeconds != 0 ||
		m.StorageVaultName != "" ||
		m.IcebergCatalog != "" ||
		m.EmbeddingDimension != 0 ||
		m.DatabaseName != "" ||
		m.Buckets != 0 ||
		m.DynamicPartitionTimeUnit != "" ||
		m.DynamicPartitionStart != 0 ||
		m.DynamicPartitionEnd != 0 ||
		m.DynamicPartitionPrefix != "" ||
		m.AutoPartitionTimeUnit != "" ||
		m.GroupCommitIntervalMs != 0 ||
		m.CompactionPolicy != "" ||
		m.LightSchemaChange != nil ||
		m.StoreRowColumn ||
		len(m.RowStoreColumns) > 0 ||
		len(m.ClusterKey) > 0 ||
		m.BucketTier != "" ||
		m.DynamicPartitionCreateHistoryPartition != nil ||
		m.DynamicPartitionHistoryPartitionNum != 0 ||
		m.DisableGroupCommit ||
		m.AnnQuantizer != "" ||
		m.NgramBfGramSize != 0 ||
		m.NgramBfBfSize != 0
}

// DorisColumnMetaIR holds Apache Doris 4.x, Apache Iceberg, and PostgreSQL column-level
// metadata extracted from either (proto2type.field).column (extension 1307)
// or legacy column_meta (extension 50200).
type DorisColumnMetaIR struct {
	DorisType       string
	IcebergType     string
	InvertedIndex   bool
	IsUniqueKey     bool
	IsSequenceCol   bool
	InlineNested    bool
	IsPartitionKey  bool
	StripEnumPrefix bool
	ColumnName      string
	DefaultValue    string
	HasDefaultValue bool
	PostgresType    string
	SQLType         string
	JSONB           bool
	Length          int32
	PrimaryKey      bool
	Index           bool
	Unique          bool
	Nullable        *bool
	DorisNullable   *bool
	ForeignKey      *ForeignKeyIR
	Identity        bool
	Classification  string
	RlsDimension    string
	Tags            []string
	SemanticRef     *DorisSemanticRef
}

// hasDorisSpecificFields reports whether m carries any explicit Doris/Iceberg
// column type or Doris-specific column flag.
func (m *DorisColumnMetaIR) hasDorisSpecificFields() bool {
	if m == nil {
		return false
	}
	return m.DorisType != "" ||
		m.IcebergType != "" ||
		m.InvertedIndex ||
		m.IsUniqueKey ||
		m.IsSequenceCol ||
		m.InlineNested ||
		m.IsPartitionKey ||
		m.StripEnumPrefix ||
		m.DorisNullable != nil
}

// isEmpty reports whether m is nil or has no Doris/Iceberg column metadata set.
// PostgreSQL-only fields (PostgresType, SQLType, JSONB, Length, PrimaryKey, Index, Unique,
// Nullable, ForeignKey, Identity) and Postgres-only empty default presence are excluded so
// Postgres-annotated fields do not trigger Doris column filtering or leak into Doris tables.
func (m *DorisColumnMetaIR) isEmpty() bool {
	if m == nil {
		return true
	}
	if m.hasDorisSpecificFields() {
		return false
	}
	if m.PostgresType != "" ||
		m.SQLType != "" ||
		m.JSONB ||
		m.Length != 0 ||
		m.PrimaryKey ||
		m.Index ||
		m.Unique ||
		m.Nullable != nil ||
		m.ForeignKey != nil ||
		m.Identity {
		return true
	}
	return m.ColumnName == "" && m.DefaultValue == ""
}

// isAllEmpty reports whether m is nil or has all zero-valued Doris, Iceberg,
// and PostgreSQL column metadata fields.
func (m *DorisColumnMetaIR) isAllEmpty() bool {
	if m == nil {
		return true
	}
	if !m.isEmpty() {
		return false
	}
	return !m.HasDefaultValue &&
		m.PostgresType == "" &&
		m.SQLType == "" &&
		!m.JSONB &&
		m.Length == 0 &&
		!m.PrimaryKey &&
		!m.Index &&
		!m.Unique &&
		m.Nullable == nil &&
		m.ForeignKey == nil &&
		!m.Identity &&
		m.Classification == "" &&
		m.RlsDimension == "" &&
		len(m.Tags) == 0 &&
		m.SemanticRef == nil
}

// normalizeDatabaseScope normalizes raw scope strings or enum names to canonical
// short scope names ("TENANT", "GLOBAL_TERMINOLOGY", "GLOBAL_TERMINOLOGY_RAG", "GLOBAL_TELEMETRY", "GLOBAL_PLATFORM").
func normalizeDatabaseScope(scope string) string {
	s := strings.TrimSpace(strings.ToUpper(scope))
	s = strings.TrimPrefix(s, "LAKEHOUSE_DATABASE_SCOPE_")
	if s == "UNSPECIFIED" {
		return ""
	}
	return s
}

// databaseScopeFromEnumNumber maps LakehouseDatabaseScope enum numbers.
func databaseScopeFromEnumNumber(n uint64) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "TENANT"
	case 2:
		return "GLOBAL_TERMINOLOGY"
	case 3:
		return "GLOBAL_TERMINOLOGY_RAG"
	case 4:
		return "GLOBAL_TELEMETRY"
	case 5:
		return "GLOBAL_PLATFORM"
	default:
		return fmt.Sprintf("INVALID_DATABASE_SCOPE_%d", n)
	}
}

// normalizeSyncTier normalizes raw sync tier strings or enum names to canonical
// short tier names ("WHOLE_TABLE", "MONTHLY_PARTITIONED", "RELEASE_PARTITIONED", "INTERNAL_ONLY", "ICEBERG_ONLY").
func normalizeSyncTier(tier string) string {
	s := strings.TrimSpace(strings.ToUpper(tier))
	s = strings.TrimPrefix(s, "LAKEHOUSE_SYNC_TIER_")
	if s == "UNSPECIFIED" {
		return ""
	}
	return s
}

// syncTierFromEnumNumber maps LakehouseSyncTier enum numbers.
func syncTierFromEnumNumber(n uint64) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "WHOLE_TABLE"
	case 2:
		return "MONTHLY_PARTITIONED"
	case 3:
		return "RELEASE_PARTITIONED"
	case 4:
		return "INTERNAL_ONLY"
	case 5:
		return "ICEBERG_ONLY"
	default:
		return fmt.Sprintf("INVALID_SYNC_TIER_%d", n)
	}
}

// isValidDatabaseScope reports whether scope is a recognized lakehouse database scope.
func isValidDatabaseScope(scope string) bool {
	switch scope {
	case "", "TENANT", "GLOBAL_TERMINOLOGY", "GLOBAL_TERMINOLOGY_RAG", "GLOBAL_TELEMETRY", "GLOBAL_PLATFORM":
		return true
	default:
		return false
	}
}

// isValidDynamicPartitionTimeUnit reports whether u is empty or a supported Doris dynamic_partition.time_unit.
func isValidDynamicPartitionTimeUnit(u string) bool {
	switch strings.ToUpper(strings.TrimSpace(u)) {
	case "", "HOUR", "DAY", "WEEK", "MONTH", "YEAR":
		return true
	default:
		return false
	}
}

// isValidAutoPartitionTimeUnit reports whether u is empty or a supported Doris 4.x AUTO PARTITION date_trunc time unit.
func isValidAutoPartitionTimeUnit(u string) bool {
	switch strings.ToUpper(strings.TrimSpace(u)) {
	case "", "HOUR", "DAY", "WEEK", "MONTH", "YEAR":
		return true
	default:
		return false
	}
}

// isValidCompactionPolicy reports whether p is empty or a supported Doris compaction_policy value.
func isValidCompactionPolicy(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", "time_series", "size_based":
		return true
	default:
		return false
	}
}

func isValidBucketTier(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "", "TENANT_BUCKETS", "TENANT_SMALL_BUCKETS", "TENANT_CONFIG_BUCKETS":
		return true
	default:
		return false
	}
}

func isValidAnnQuantizer(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "flat", "sq8", "sq4", "pq":
		return true
	default:
		return false
	}
}

func isValidNgramBfGramSize(v int32) bool {
	return v == 0 || (v >= 1 && v <= 255)
}

func isValidNgramBfBfSize(v int32) bool {
	return v == 0 || (v >= 64 && v <= 65535)
}

func resolveNgramBfGramSize(v int32) int32 {
	if v <= 0 {
		return 3
	}
	return v
}

func resolveNgramBfBfSize(v int32) int32 {
	if v <= 0 {
		return 1024
	}
	return v
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// isValidSyncTier reports whether tier is a recognized lakehouse sync tier.
func isValidSyncTier(tier string) bool {
	switch tier {
	case "", "WHOLE_TABLE", "MONTHLY_PARTITIONED", "RELEASE_PARTITIONED", "INTERNAL_ONLY", "ICEBERG_ONLY":
		return true
	default:
		return false
	}
}

// dataClassificationFromEnumNumber maps DataClassification enum numbers.
func dataClassificationFromEnumNumber(n uint64) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "PUBLIC"
	case 2:
		return "INTERNAL"
	case 3:
		return "CONFIDENTIAL"
	case 4:
		return "PII"
	case 5:
		return "PHI"
	case 6:
		return "PART2_PROTECTED"
	default:
		return fmt.Sprintf("INVALID_DATA_CLASSIFICATION_%d", n)
	}
}

// dataClassificationFromProto maps a typed proto2type.DataClassification enum value.
func dataClassificationFromProto(v proto2typepb.DataClassification) string {
	switch v {
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_UNSPECIFIED:
		return ""
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_PUBLIC:
		return "PUBLIC"
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_INTERNAL:
		return "INTERNAL"
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_CONFIDENTIAL:
		return "CONFIDENTIAL"
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_PII:
		return "PII"
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_PHI:
		return "PHI"
	case proto2typepb.DataClassification_DATA_CLASSIFICATION_PART2_PROTECTED:
		return "PART2_PROTECTED"
	default:
		return fmt.Sprintf("INVALID_DATA_CLASSIFICATION_%d", int32(v))
	}
}

// isValidDataClassification reports whether s is empty or a recognized DataClassification.
func isValidDataClassification(s string) bool {
	switch s {
	case "", "PUBLIC", "INTERNAL", "CONFIDENTIAL", "PII", "PHI", "PART2_PROTECTED":
		return true
	default:
		return false
	}
}

// rlsDimensionFromEnumNumber maps RlsDimension enum numbers.
func rlsDimensionFromEnumNumber(n uint64) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "TENANT_ID"
	case 2:
		return "SERVICING_FACILITY"
	case 3:
		return "NAVIGATED_FACILITY"
	case 4:
		return "PROGRAM_KEY"
	default:
		return fmt.Sprintf("INVALID_RLS_DIMENSION_%d", n)
	}
}

// rlsDimensionFromProto maps a typed proto2type.RlsDimension enum value.
func rlsDimensionFromProto(v proto2typepb.RlsDimension) string {
	switch v {
	case proto2typepb.RlsDimension_RLS_DIMENSION_UNSPECIFIED:
		return ""
	case proto2typepb.RlsDimension_RLS_DIMENSION_TENANT_ID:
		return "TENANT_ID"
	case proto2typepb.RlsDimension_RLS_DIMENSION_SERVICING_FACILITY:
		return "SERVICING_FACILITY"
	case proto2typepb.RlsDimension_RLS_DIMENSION_NAVIGATED_FACILITY:
		return "NAVIGATED_FACILITY"
	case proto2typepb.RlsDimension_RLS_DIMENSION_PROGRAM_KEY:
		return "PROGRAM_KEY"
	default:
		return fmt.Sprintf("INVALID_RLS_DIMENSION_%d", int32(v))
	}
}

// isValidRlsDimension reports whether s is empty or a recognized RlsDimension.
func isValidRlsDimension(s string) bool {
	switch s {
	case "", "TENANT_ID", "SERVICING_FACILITY", "NAVIGATED_FACILITY", "PROGRAM_KEY":
		return true
	default:
		return false
	}
}

// isValidSQLIdentifier reports whether s matches ^[a-zA-Z_][a-zA-Z0-9_]*$.
func isValidSQLIdentifier(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

// isValidSQLTypeSyntax reports whether s is a safe SQL column type expression
// matching ^[A-Za-z][A-Za-z0-9_<>,: ()]*$ with balanced parentheses/angle brackets,
// numeric-only parenthesized type parameters, commas only inside (...) or <...>,
// spaces only immediately after commas inside (...) or <...> (preventing injected
// column constraints like "INT NOT NULL" or "ARRAY<INT NOT NULL>"), colons strictly
// inside STRUCT<field:TYPE, ...> separating a valid SQL field identifier
// ([A-Za-z_][A-Za-z0-9_]*) from a valid nested SQL type, and no SQL comments.
func isValidSQLTypeSyntax(s string) bool {
	if len(s) == 0 {
		return false
	}
	pos, ok := parseSQLTypeSyntax(s, 0)
	return ok && pos == len(s)
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isSQLIdentCont(c byte) bool {
	return isASCIIAlpha(c) || (c >= '0' && c <= '9') || c == '_'
}

// parseSQLFieldIdent parses a SQL field identifier matching ^[A-Za-z_][A-Za-z0-9_]*$
// starting at pos and returns the index immediately after the identifier.
func parseSQLFieldIdent(s string, pos int) (int, bool) {
	if pos >= len(s) {
		return 0, false
	}
	c := s[pos]
	if !isASCIIAlpha(c) && c != '_' {
		return 0, false
	}
	pos++
	for pos < len(s) && isSQLIdentCont(s[pos]) {
		pos++
	}
	return pos, true
}

// parseSQLTypeSyntax parses a single SQL type expression starting at pos and
// returns the index immediately after the type expression.
func parseSQLTypeSyntax(s string, pos int) (int, bool) {
	if pos >= len(s) || !isASCIIAlpha(s[pos]) {
		return 0, false
	}
	typeStart := pos
	pos++
	for pos < len(s) && isSQLIdentCont(s[pos]) {
		pos++
	}
	typeName := s[typeStart:pos]
	if pos >= len(s) {
		return pos, true
	}

	switch s[pos] {
	case '(':
		pos++
		for {
			if pos >= len(s) || s[pos] < '0' || s[pos] > '9' {
				return 0, false
			}
			for pos < len(s) && s[pos] >= '0' && s[pos] <= '9' {
				pos++
			}
			if pos >= len(s) {
				return 0, false
			}
			if s[pos] == ')' {
				pos++
				return pos, true
			}
			if s[pos] != ',' {
				return 0, false
			}
			pos++
			if pos < len(s) && s[pos] == ' ' {
				pos++
			}
		}
	case '<':
		pos++
		upperType := strings.ToUpper(typeName)
		isStruct := upperType == "STRUCT"
		isSingleArg := upperType == "ARRAY" || upperType == "LIST"
		isMap := upperType == "MAP"
		argCount := 0
		for {
			var ok bool
			if isStruct {
				pos, ok = parseSQLFieldIdent(s, pos)
				if !ok || pos >= len(s) || s[pos] != ':' {
					return 0, false
				}
				pos++
			}
			pos, ok = parseSQLTypeSyntax(s, pos)
			if !ok || pos >= len(s) {
				return 0, false
			}
			argCount++
			if s[pos] == '>' {
				if isMap && argCount != 2 {
					return 0, false
				}
				pos++
				return pos, true
			}
			if s[pos] != ',' || isSingleArg || (isMap && argCount >= 2) {
				return 0, false
			}
			pos++
			if pos < len(s) && s[pos] == ' ' {
				pos++
			}
		}
	default:
		return pos, true
	}
}

// isValidDorisDefaultValue reports whether s is a safe SQL column default value literal
// containing only printable ASCII characters without quotes, backslashes, or semicolons.
func isValidDorisDefaultValue(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e {
			return false
		}
		switch c {
		case '"', '\'', '`', '\\', ';':
			return false
		}
	}
	return true
}

// isDorisKeyEligibleType reports whether dorisType is permitted by Apache Doris
// in a UNIQUE KEY, DUPLICATE KEY, or DISTRIBUTED BY HASH clause.
// Apache Doris forbids FLOAT, DOUBLE, STRING, TEXT, JSON, JSONB, VARIANT, HLL,
// BITMAP, QUANTILE_STATE, ARRAY<...>, MAP<...>, and STRUCT<...> as key or hash distribution columns.
func isDorisKeyEligibleType(dorisType string) bool {
	dt := strings.ToUpper(strings.TrimSpace(dorisType))
	if dt == "" {
		return false
	}
	switch dt {
	case "FLOAT", "DOUBLE", "STRING", "TEXT", "JSON", "JSONB", "VARIANT", "HLL", "BITMAP", "QUANTILE_STATE":
		return false
	}
	return !strings.HasPrefix(dt, "ARRAY<") &&
		!strings.HasPrefix(dt, "MAP<") &&
		!strings.HasPrefix(dt, "STRUCT<")
}

// isValidServiceIdentifier reports whether s matches ^[a-z][a-z0-9_-]*$.
func isValidServiceIdentifier(s string) bool {
	if len(s) == 0 {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// validateTableServiceMeta validates WriterService and ReaderServices on table metadata.
func validateTableServiceMeta(msgName string, meta *DorisTableMetaIR) error {
	if meta == nil {
		return nil
	}
	if meta.WriterService != "" && !isValidServiceIdentifier(meta.WriterService) {
		return fmt.Errorf("message %s: invalid writer_service %q (must match ^[a-z][a-z0-9_-]*$)", msgName, meta.WriterService)
	}
	for _, rs := range meta.ReaderServices {
		if rs != "*" && !isValidServiceIdentifier(rs) {
			return fmt.Errorf("message %s: invalid reader_services entry %q (must be \"*\" or match ^[a-z][a-z0-9_-]*$)", msgName, rs)
		}
	}
	return nil
}

// PostgresPrefixedTableName resolves a PostgreSQL physical table name from table metadata
// and a default snake_case message name:
//   - If meta.TableName != "" -> meta.TableName (explicit override wins)
//   - If meta.TableName == "" && meta.WriterService != "" -> "<norm_writer>__<defaultName>"
//   - Otherwise -> defaultName
func PostgresPrefixedTableName(meta *DorisTableMetaIR, defaultName string) string {
	if meta != nil {
		if name := strings.TrimSpace(meta.TableName); name != "" {
			return name
		}
		if ws := strings.TrimSpace(meta.WriterService); ws != "" {
			normWriter := strings.ReplaceAll(ws, "-", "_")
			prefix := normWriter + "__"
			if strings.HasPrefix(defaultName, prefix) {
				return defaultName
			}
			return prefix + defaultName
		}
	}
	return defaultName
}

// resolvePostgresTableName resolves the PostgreSQL physical table name for a proto message.
func resolvePostgresTableName(msg *protogen.Message, meta *DorisTableMetaIR) string {
	defaultName := ""
	if msg != nil {
		defaultName = toSnakeCase(msg.GoIdent.GoName)
	}
	return PostgresPrefixedTableName(meta, defaultName)
}

// trimNonEmptyStrings trims whitespace from each element of in and omits empty strings.
func trimNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// mergeUniqueStrings appends elements from src into dst, preserving order and deduplicating.
func mergeUniqueStrings(dst, src []string) []string {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]bool, len(dst)+len(src))
	var out []string
	for _, s := range dst {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range src {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// mergeTableMeta merges non-empty fields from src into dst without duplicating slices.
func mergeTableMeta(dst, src *DorisTableMetaIR) {
	if dst == nil || src == nil {
		return
	}
	if dst.TableName == "" && src.TableName != "" {
		dst.TableName = src.TableName
	}
	if dst.DatabaseScope == "" && src.DatabaseScope != "" {
		dst.DatabaseScope = src.DatabaseScope
	}
	if dst.SyncTier == "" && src.SyncTier != "" {
		dst.SyncTier = src.SyncTier
	}
	dst.UniqueKeyColumns = mergeUniqueStrings(dst.UniqueKeyColumns, src.UniqueKeyColumns)
	dst.PartitionByColumns = mergeUniqueStrings(dst.PartitionByColumns, src.PartitionByColumns)
	if dst.ColocateGroup == "" && src.ColocateGroup != "" {
		dst.ColocateGroup = src.ColocateGroup
	}
	if dst.SequenceCol == "" && src.SequenceCol != "" {
		dst.SequenceCol = src.SequenceCol
	}
	dst.InvertedIndexColumns = mergeUniqueStrings(dst.InvertedIndexColumns, src.InvertedIndexColumns)
	dst.NgramBfColumns = mergeUniqueStrings(dst.NgramBfColumns, src.NgramBfColumns)
	dst.BloomFilterColumns = mergeUniqueStrings(dst.BloomFilterColumns, src.BloomFilterColumns)
	if dst.DistributedByColumn == "" && src.DistributedByColumn != "" {
		dst.DistributedByColumn = src.DistributedByColumn
	}
	dst.DistributedByColumns = mergeUniqueStrings(dst.DistributedByColumns, src.DistributedByColumns)
	dst.DuplicateKeyColumns = mergeUniqueStrings(dst.DuplicateKeyColumns, src.DuplicateKeyColumns)
	if dst.FileCacheTTLSeconds == 0 && src.FileCacheTTLSeconds != 0 {
		dst.FileCacheTTLSeconds = src.FileCacheTTLSeconds
	}
	if dst.StorageVaultName == "" && src.StorageVaultName != "" {
		dst.StorageVaultName = src.StorageVaultName
	}
	if dst.IcebergCatalog == "" && src.IcebergCatalog != "" {
		dst.IcebergCatalog = src.IcebergCatalog
	}
	if dst.EmbeddingDimension == 0 && src.EmbeddingDimension != 0 {
		dst.EmbeddingDimension = src.EmbeddingDimension
	}
	if dst.WriterService == "" && src.WriterService != "" {
		dst.WriterService = src.WriterService
	}
	dst.ReaderServices = mergeUniqueStrings(dst.ReaderServices, src.ReaderServices)
	dst.PrimaryKeyFields = mergeUniqueStrings(dst.PrimaryKeyFields, src.PrimaryKeyFields)
	for _, idx := range src.Indexes {
		exists := false
		for _, existing := range dst.Indexes {
			if existing.Name == idx.Name &&
				strings.Join(existing.Columns, ",") == strings.Join(idx.Columns, ",") &&
				existing.Unique == idx.Unique &&
				strings.Join(existing.DescColumns, ",") == strings.Join(idx.DescColumns, ",") &&
				strings.Join(existing.Expressions, "\x00") == strings.Join(idx.Expressions, "\x00") &&
				existing.Where == idx.Where &&
				indexPartsEqual(existing.Parts, idx.Parts) {
				exists = true
				break
			}
		}
		if !exists {
			dst.Indexes = append(dst.Indexes, idx)
		}
	}
	for _, chk := range src.Checks {
		exists := false
		for _, existing := range dst.Checks {
			if existing.Name == chk.Name && existing.Expr == chk.Expr {
				exists = true
				break
			}
		}
		if !exists {
			dst.Checks = append(dst.Checks, chk)
		}
	}
	if !dst.IsSingleton && src.IsSingleton {
		dst.IsSingleton = true
	}
	if dst.SingletonCheckName == "" && src.SingletonCheckName != "" {
		dst.SingletonCheckName = src.SingletonCheckName
	}
	if dst.SingletonCheckExpr == "" && src.SingletonCheckExpr != "" {
		dst.SingletonCheckExpr = src.SingletonCheckExpr
	}
	if dst.DatabaseName == "" && src.DatabaseName != "" {
		dst.DatabaseName = src.DatabaseName
	}
	if dst.Buckets == 0 && src.Buckets != 0 {
		dst.Buckets = src.Buckets
	}
	if dst.DynamicPartitionTimeUnit == "" && src.DynamicPartitionTimeUnit != "" {
		dst.DynamicPartitionTimeUnit = src.DynamicPartitionTimeUnit
	}
	if dst.DynamicPartitionStart == 0 && src.DynamicPartitionStart != 0 {
		dst.DynamicPartitionStart = src.DynamicPartitionStart
	}
	if dst.DynamicPartitionEnd == 0 && src.DynamicPartitionEnd != 0 {
		dst.DynamicPartitionEnd = src.DynamicPartitionEnd
	}
	if dst.DynamicPartitionPrefix == "" && src.DynamicPartitionPrefix != "" {
		dst.DynamicPartitionPrefix = src.DynamicPartitionPrefix
	}
	if dst.AutoPartitionTimeUnit == "" && src.AutoPartitionTimeUnit != "" {
		dst.AutoPartitionTimeUnit = src.AutoPartitionTimeUnit
	}
	if dst.GroupCommitIntervalMs == 0 && src.GroupCommitIntervalMs != 0 {
		dst.GroupCommitIntervalMs = src.GroupCommitIntervalMs
	}
	if dst.CompactionPolicy == "" && src.CompactionPolicy != "" {
		dst.CompactionPolicy = src.CompactionPolicy
	}
	if dst.LightSchemaChange == nil && src.LightSchemaChange != nil {
		dst.LightSchemaChange = cloneBoolPtr(src.LightSchemaChange)
	}
	if !dst.StoreRowColumn && src.StoreRowColumn {
		dst.StoreRowColumn = true
	}
	dst.RowStoreColumns = mergeUniqueStrings(dst.RowStoreColumns, src.RowStoreColumns)
	dst.ClusterKey = mergeUniqueStrings(dst.ClusterKey, src.ClusterKey)
	if dst.BucketTier == "" && src.BucketTier != "" {
		dst.BucketTier = src.BucketTier
	}
	if dst.DynamicPartitionCreateHistoryPartition == nil && src.DynamicPartitionCreateHistoryPartition != nil {
		dst.DynamicPartitionCreateHistoryPartition = cloneBoolPtr(src.DynamicPartitionCreateHistoryPartition)
	}
	if dst.DynamicPartitionHistoryPartitionNum == 0 && src.DynamicPartitionHistoryPartitionNum != 0 {
		dst.DynamicPartitionHistoryPartitionNum = src.DynamicPartitionHistoryPartitionNum
	}
	if !dst.DisableGroupCommit && src.DisableGroupCommit {
		dst.DisableGroupCommit = true
	}
	if dst.AnnQuantizer == "" && src.AnnQuantizer != "" {
		dst.AnnQuantizer = src.AnnQuantizer
	}
	if dst.NgramBfGramSize == 0 && src.NgramBfGramSize != 0 {
		dst.NgramBfGramSize = src.NgramBfGramSize
	}
	if dst.NgramBfBfSize == 0 && src.NgramBfBfSize != 0 {
		dst.NgramBfBfSize = src.NgramBfBfSize
	}
	if dst.Domain == "" && src.Domain != "" {
		dst.Domain = src.Domain
	}
	dst.Tags = mergeUniqueStrings(dst.Tags, src.Tags)
	dst.SemanticRelations = mergeUniqueStrings(dst.SemanticRelations, src.SemanticRelations)
	for _, fk := range src.ForeignKeys {
		exists := false
		for _, existing := range dst.ForeignKeys {
			if existing.Name == fk.Name &&
				strings.Join(existing.Columns, ",") == strings.Join(fk.Columns, ",") &&
				existing.RefTable == fk.RefTable &&
				strings.Join(existing.RefColumns, ",") == strings.Join(fk.RefColumns, ",") &&
				existing.OnDelete == fk.OnDelete &&
				existing.OnUpdate == fk.OnUpdate {
				exists = true
				break
			}
		}
		if !exists {
			dst.ForeignKeys = append(dst.ForeignKeys, fk)
		}
	}
	if src.FromLegacyDorisExt {
		dst.FromLegacyDorisExt = true
	}
}

// extractTableMeta is an alias for extractDorisTableMeta, returning table-level
// metadata for any relational or lakehouse backend (Postgres, Doris, StarRocks, Iceberg).
func extractTableMeta(msg *protogen.Message) *TableMetaConfig {
	return extractDorisTableMeta(msg)
}

// extractColumnMeta extracts column-level metadata (including PostgreSQL, Doris, StarRocks,
// and Iceberg options) from a field's options.
func extractColumnMeta(field *protogen.Field) *ColumnConfig {
	return extractColumnMetaInternal(field, true)
}

// extractDorisTableMeta extracts Doris/Iceberg/Postgres table metadata from a message's options.
// It inspects both native (proto2type.message).table (extension 1307) and
// wire-level legacy extension 50201 (table_meta). Returns nil if neither is set.
func extractDorisTableMeta(msg *protogen.Message) *DorisTableMetaIR {
	if msg == nil || msg.Desc == nil {
		return nil
	}

	var typedOut *DorisTableMetaIR
	// 1. Check typed (proto2type.message).table extension first.
	if mo := getMessageOptions(msg); mo.GetTable() != nil {
		t := mo.GetTable()
		var indexes []IndexDefIR
		for _, idx := range t.GetIndexes() {
			if idx == nil {
				continue
			}
			cols := trimNonEmptyStrings(idx.GetColumns())
			exprs := trimNonEmptyStrings(idx.GetExpressions())
			var parts []IndexPartIR
			for _, p := range idx.GetParts() {
				if p == nil {
					continue
				}
				col := strings.TrimSpace(p.GetColumn())
				expr := strings.TrimSpace(p.GetExpr())
				opclass := strings.TrimSpace(p.GetOpclass())
				parts = append(parts, IndexPartIR{
					Column:  col,
					Expr:    expr,
					Opclass: opclass,
					Desc:    p.GetDesc(),
				})
			}
			name := strings.TrimSpace(idx.GetName())
			where := strings.TrimSpace(idx.GetWhere())
			if len(cols) > 0 || len(exprs) > 0 || len(parts) > 0 || name != "" || idx.GetUnique() || where != "" {
				indexes = append(indexes, IndexDefIR{
					Name:        name,
					Columns:     cols,
					Unique:      idx.GetUnique(),
					DescColumns: trimNonEmptyStrings(idx.GetDescColumns()),
					Where:       where,
					Expressions: exprs,
					Parts:       parts,
				})
			}
		}
		var checks []CheckDefIR
		for _, chk := range t.GetChecks() {
			if chk == nil {
				continue
			}
			name := strings.TrimSpace(chk.GetName())
			expr := strings.TrimSpace(chk.GetExpr())
			if name != "" || expr != "" {
				checks = append(checks, CheckDefIR{
					Name: name,
					Expr: expr,
				})
			}
		}
		var fks []ForeignKeyDefIR
		for _, fk := range t.GetForeignKeys() {
			if fk == nil {
				continue
			}
			cols := trimNonEmptyStrings(fk.GetColumns())
			refCols := trimNonEmptyStrings(fk.GetRefColumns())
			refTable := strings.TrimSpace(fk.GetRefTable())
			name := strings.TrimSpace(fk.GetName())
			if len(cols) > 0 && refTable != "" {
				fks = append(fks, ForeignKeyDefIR{
					Name:       name,
					Columns:    cols,
					RefTable:   refTable,
					RefColumns: refCols,
					OnDelete:   strings.TrimSpace(fk.GetOnDelete()),
					OnUpdate:   strings.TrimSpace(fk.GetOnUpdate()),
				})
			}
		}
		out := &DorisTableMetaIR{
			TableName:                              t.GetTableName(),
			DatabaseScope:                          normalizeDatabaseScope(t.GetDatabaseScope()),
			SyncTier:                               normalizeSyncTier(t.GetSyncTier()),
			UniqueKeyColumns:                       mergeUniqueStrings(nil, t.GetUniqueKeyColumns()),
			PartitionByColumns:                     mergeUniqueStrings(nil, t.GetPartitionByColumns()),
			ColocateGroup:                          t.GetColocateGroup(),
			SequenceCol:                            t.GetSequenceCol(),
			InvertedIndexColumns:                   mergeUniqueStrings(nil, t.GetInvertedIndexColumns()),
			NgramBfColumns:                         mergeUniqueStrings(nil, t.GetNgramBfColumns()),
			BloomFilterColumns:                     mergeUniqueStrings(nil, t.GetBloomFilterColumns()),
			DistributedByColumn:                    t.GetDistributedByColumn(),
			DistributedByColumns:                   mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetDistributedByColumns())),
			DuplicateKeyColumns:                    mergeUniqueStrings(nil, t.GetDuplicateKeyColumns()),
			FileCacheTTLSeconds:                    t.GetFileCacheTtlSeconds(),
			StorageVaultName:                       t.GetStorageVaultName(),
			IcebergCatalog:                         t.GetIcebergCatalog(),
			EmbeddingDimension:                     t.GetEmbeddingDimension(),
			WriterService:                          strings.TrimSpace(t.GetWriterService()),
			ReaderServices:                         mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetReaderServices())),
			PrimaryKeyFields:                       mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetPrimaryKeyFields())),
			Indexes:                                indexes,
			Checks:                                 checks,
			IsSingleton:                            t.GetIsSingleton(),
			ForeignKeys:                            fks,
			SingletonCheckName:                     strings.TrimSpace(t.GetSingletonCheckName()),
			SingletonCheckExpr:                     strings.TrimSpace(t.GetSingletonCheckExpr()),
			DatabaseName:                           strings.TrimSpace(t.GetDatabaseName()),
			Buckets:                                t.GetBuckets(),
			DynamicPartitionTimeUnit:               strings.TrimSpace(t.GetDynamicPartitionTimeUnit()),
			DynamicPartitionStart:                  t.GetDynamicPartitionStart(),
			DynamicPartitionEnd:                    t.GetDynamicPartitionEnd(),
			DynamicPartitionPrefix:                 strings.TrimSpace(t.GetDynamicPartitionPrefix()),
			AutoPartitionTimeUnit:                  strings.TrimSpace(t.GetAutoPartitionTimeUnit()),
			GroupCommitIntervalMs:                  t.GetGroupCommitIntervalMs(),
			CompactionPolicy:                       strings.TrimSpace(t.GetCompactionPolicy()),
			LightSchemaChange:                      cloneBoolPtr(t.LightSchemaChange),
			StoreRowColumn:                         t.GetStoreRowColumn(),
			RowStoreColumns:                        mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetRowStoreColumns())),
			ClusterKey:                             mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetClusterKey())),
			BucketTier:                             strings.TrimSpace(t.GetBucketTier()),
			DynamicPartitionCreateHistoryPartition: cloneBoolPtr(t.DynamicPartitionCreateHistoryPartition),
			DynamicPartitionHistoryPartitionNum:    t.GetDynamicPartitionHistoryPartitionNum(),
			DisableGroupCommit:                     t.GetDisableGroupCommit(),
			AnnQuantizer:                           strings.TrimSpace(t.GetAnnQuantizer()),
			NgramBfGramSize:                        t.GetNgramBfGramSize(),
			NgramBfBfSize:                          t.GetNgramBfBfSize(),
			Domain:                                 strings.TrimSpace(t.GetDomain()),
			Tags:                                   mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetTags())),
			SemanticRelations:                      mergeUniqueStrings(nil, trimNonEmptyStrings(t.GetSemanticRelations())),
		}
		if !out.isEmpty() {
			typedOut = out
		}
	}

	// 2. Inspect wire bytes on MessageOptions for extension 50201 (or fallback 1307.2).
	opts := msg.Desc.Options()
	if opts == nil {
		return typedOut
	}
	raw, err := proto.Marshal(opts)
	if err != nil || len(raw) == 0 {
		return typedOut
	}
	wireOut := parseDorisTableMetaFromOptionsWire(raw)
	if typedOut != nil {
		if wireOut != nil {
			mergeTableMeta(typedOut, wireOut)
		}
		return typedOut
	}
	if wireOut != nil {
		wireOut.UniqueKeyColumns = mergeUniqueStrings(nil, wireOut.UniqueKeyColumns)
		wireOut.PartitionByColumns = mergeUniqueStrings(nil, wireOut.PartitionByColumns)
		wireOut.InvertedIndexColumns = mergeUniqueStrings(nil, wireOut.InvertedIndexColumns)
		wireOut.NgramBfColumns = mergeUniqueStrings(nil, wireOut.NgramBfColumns)
		wireOut.BloomFilterColumns = mergeUniqueStrings(nil, wireOut.BloomFilterColumns)
		wireOut.DistributedByColumns = mergeUniqueStrings(nil, wireOut.DistributedByColumns)
		wireOut.DuplicateKeyColumns = mergeUniqueStrings(nil, wireOut.DuplicateKeyColumns)
		wireOut.ReaderServices = mergeUniqueStrings(nil, wireOut.ReaderServices)
		wireOut.PrimaryKeyFields = mergeUniqueStrings(nil, wireOut.PrimaryKeyFields)
		wireOut.Tags = mergeUniqueStrings(nil, wireOut.Tags)
		wireOut.SemanticRelations = mergeUniqueStrings(nil, wireOut.SemanticRelations)
	}
	return wireOut
}

// parseDorisTableMetaFromOptionsWire scans marshaled MessageOptions wire bytes
// for tag 50201 (legacy table_meta) or tag 1307 field 2 ((proto2type.message).table).
func parseDorisTableMetaFromOptionsWire(raw []byte) *DorisTableMetaIR {
	var legacyOut *DorisTableMetaIR
	var ext1307Out *DorisTableMetaIR
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]

		if typ == protowire.BytesType && num == legacyTableMetaExtensionNumber {
			val, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if legacyOut == nil {
				legacyOut = &DorisTableMetaIR{}
			}
			parseTableMetaBytesWithVault(val, legacyOut, false)
			if !legacyOut.isEmpty() {
				legacyOut.FromLegacyDorisExt = true
			}
			continue
		}

		if typ == protowire.BytesType && num == proto2typeExtensionNumber {
			val, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			// Check field 2 (TableOptions table = 2) inside MessageOptions
			inner := val
			for len(inner) > 0 {
				inum, ityp, in := protowire.ConsumeTag(inner)
				if in < 0 {
					break
				}
				inner = inner[in:]
				if ityp == protowire.BytesType && inum == 2 {
					tval, tm := protowire.ConsumeBytes(inner)
					if tm < 0 {
						break
					}
					inner = inner[tm:]
					if ext1307Out == nil {
						ext1307Out = &DorisTableMetaIR{}
					}
					parseTableMetaBytesWithVault(tval, ext1307Out, true)
				} else {
					im := protowire.ConsumeFieldValue(inum, ityp, inner)
					if im < 0 {
						break
					}
					inner = inner[im:]
				}
			}
			continue
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}

	var out *DorisTableMetaIR
	switch {
	case ext1307Out != nil && legacyOut != nil:
		mergeTableMeta(ext1307Out, legacyOut)
		out = ext1307Out
	case ext1307Out != nil:
		out = ext1307Out
	default:
		out = legacyOut
	}
	if out.isEmpty() {
		return nil
	}
	return out
}

// parseTableMetaBytes decodes a serialized TableMeta / TableOptions message into dst.
func parseTableMetaBytes(b []byte, dst *DorisTableMetaIR) {
	parseTableMetaBytesWithVault(b, dst, true)
}

// parseIndexPartBytes decodes a serialized IndexDef.IndexPart message into IndexPartIR.
func parseIndexPartBytes(b []byte) IndexPartIR {
	var part IndexPartIR
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string column = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					part.Column = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // string expr = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					part.Expr = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 3: // string opclass = 3
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					part.Opclass = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 4: // bool desc = 4
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					part.Desc = protowire.DecodeBool(v)
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return part
}

// parseIndexDefBytes decodes a serialized IndexDef message into IndexDefIR.
func parseIndexDefBytes(b []byte) IndexDefIR {
	var idx IndexDefIR
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string name = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					idx.Name = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // repeated string columns = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if col := strings.TrimSpace(string(v)); col != "" {
						idx.Columns = append(idx.Columns, col)
					}
					b = b[m:]
					continue
				}
			}
		case 3: // bool unique = 3
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					idx.Unique = v != 0
					b = b[m:]
					continue
				}
			}
		case 4: // repeated string desc_columns = 4
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if col := strings.TrimSpace(string(v)); col != "" {
						idx.DescColumns = append(idx.DescColumns, col)
					}
					b = b[m:]
					continue
				}
			}
		case 5: // string where = 5
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					idx.Where = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 6: // repeated string expressions = 6
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if expr := strings.TrimSpace(string(v)); expr != "" {
						idx.Expressions = append(idx.Expressions, expr)
					}
					b = b[m:]
					continue
				}
			}
		case 7: // repeated IndexPart parts = 7
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					idx.Parts = append(idx.Parts, parseIndexPartBytes(v))
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return idx
}

// parseForeignKeyDefBytes decodes a serialized ForeignKeyDef message into ForeignKeyDefIR.
func parseForeignKeyDefBytes(b []byte) ForeignKeyDefIR {
	var fk ForeignKeyDefIR
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string name = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.Name = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // repeated string columns = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if col := strings.TrimSpace(string(v)); col != "" {
						fk.Columns = append(fk.Columns, col)
					}
					b = b[m:]
					continue
				}
			}
		case 3: // string ref_table = 3
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.RefTable = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 4: // repeated string ref_columns = 4
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if col := strings.TrimSpace(string(v)); col != "" {
						fk.RefColumns = append(fk.RefColumns, col)
					}
					b = b[m:]
					continue
				}
			}
		case 5: // string on_delete = 5
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.OnDelete = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 6: // string on_update = 6
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.OnUpdate = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return fk
}

// parseCheckDefBytes decodes a serialized CheckDef message into CheckDefIR.
func parseCheckDefBytes(b []byte) CheckDefIR {
	var chk CheckDefIR
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string name = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					chk.Name = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // string expr = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					chk.Expr = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return chk
}

// parseSemanticRefBytesInto merges a serialized SemanticRef message into dst, preserving
// protobuf last-value-wins scalar semantics across repeated wire occurrences of a singular
// message field.
func parseSemanticRefBytesInto(dst *DorisSemanticRef, b []byte) *DorisSemanticRef {
	var sr DorisSemanticRef
	if dst != nil {
		sr = *dst
	}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string target_table = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					sr.TargetTable = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // string target_column = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					sr.TargetColumn = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 3: // string cardinality = 3
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					sr.Cardinality = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 4: // string entity = 4
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					sr.Entity = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	if sr.TargetTable == "" && sr.TargetColumn == "" && sr.Cardinality == "" && sr.Entity == "" {
		return nil
	}
	return &sr
}

// semanticRefFromProto converts a protobuf SemanticRef option message into a DorisSemanticRef,
// returning nil if sr is nil or all of its fields are empty.
func semanticRefFromProto(sr *proto2typepb.SemanticRef) *DorisSemanticRef {
	if sr == nil {
		return nil
	}
	out := &DorisSemanticRef{
		TargetTable:  strings.TrimSpace(sr.GetTargetTable()),
		TargetColumn: strings.TrimSpace(sr.GetTargetColumn()),
		Cardinality:  strings.TrimSpace(sr.GetCardinality()),
		Entity:       strings.TrimSpace(sr.GetEntity()),
	}
	if out.TargetTable == "" && out.TargetColumn == "" && out.Cardinality == "" && out.Entity == "" {
		return nil
	}
	return out
}

// parseForeignKeyBytes decodes a serialized ForeignKey message into *ForeignKeyIR.
func parseForeignKeyBytes(b []byte) *ForeignKeyIR {
	fk := &ForeignKeyIR{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch num {
		case 1: // string ref_table = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.RefTable = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 2: // string ref_column = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.RefColumn = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 3: // string on_delete = 3
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.OnDelete = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 4: // string on_update = 4
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					fk.OnUpdate = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	if fk.RefTable == "" && fk.RefColumn == "" && fk.OnDelete == "" && fk.OnUpdate == "" {
		return nil
	}
	return fk
}

// decodeVarintInt32 decodes a proto3 varint-encoded int32 (including two's complement negatives).
func decodeVarintInt32(v uint64) (int32, bool) {
	if v <= math.MaxInt32 {
		return int32(v), true
	}
	if negMag := ^v + 1; negMag <= math.MaxInt32 {
		return -int32(negMag), true // #nosec G115 -- bounded by negMag <= math.MaxInt32
	}
	if ^v+1 == 1<<31 {
		return math.MinInt32, true
	}
	return 0, false
}

// parseTableMetaBytesWithVault decodes a serialized TableMeta / TableOptions message into dst.
// When includeVaultAndCatalog is false (legacy extension 50201), fields 14 and 15
// decode writer_service and reader_services (from candela.types.TableMeta), whereas
// when includeVaultAndCatalog is true (extension 1307 proto2type.TableOptions),
// fields 14 and 15 decode storage_vault_name and iceberg_catalog and fields 17 and 18
// decode writer_service and reader_services.
func parseTableMetaBytesWithVault(b []byte, dst *DorisTableMetaIR, includeVaultAndCatalog bool) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]

		switch num {
		case 1: // string table_name = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.TableName = string(v)
					b = b[m:]
					continue
				}
			}
		case 2: // database_scope = 2 (enum varint in legacy TableMeta, or string in proto2type.TableOptions)
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.DatabaseScope = databaseScopeFromEnumNumber(v)
					b = b[m:]
					continue
				}
			} else if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DatabaseScope = normalizeDatabaseScope(string(v))
					b = b[m:]
					continue
				}
			}
		case 3: // sync_tier = 3 (enum varint in legacy TableMeta, or string in proto2type.TableOptions)
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.SyncTier = syncTierFromEnumNumber(v)
					b = b[m:]
					continue
				}
			} else if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SyncTier = normalizeSyncTier(string(v))
					b = b[m:]
					continue
				}
			}
		case 4: // repeated string unique_key_columns = 4
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.UniqueKeyColumns = append(dst.UniqueKeyColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 5: // repeated string partition_by_columns = 5
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.PartitionByColumns = append(dst.PartitionByColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 6: // string colocate_group = 6
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.ColocateGroup = string(v)
					b = b[m:]
					continue
				}
			}
		case 7: // string sequence_col = 7
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SequenceCol = string(v)
					b = b[m:]
					continue
				}
			}
		case 8: // repeated string inverted_index_columns = 8
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.InvertedIndexColumns = append(dst.InvertedIndexColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 9: // repeated string ngram_bf_columns = 9
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.NgramBfColumns = append(dst.NgramBfColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 10: // repeated string bloom_filter_columns = 10
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.BloomFilterColumns = append(dst.BloomFilterColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 11: // string distributed_by_column = 11
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DistributedByColumn = string(v)
					b = b[m:]
					continue
				}
			}
		case 12: // repeated string duplicate_key_columns = 12
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DuplicateKeyColumns = append(dst.DuplicateKeyColumns, string(v))
					b = b[m:]
					continue
				}
			}
		case 13: // int32 file_cache_ttl_seconds = 13
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.FileCacheTTLSeconds = val
					}
					b = b[m:]
					continue
				}
			}
		case 14: // string storage_vault_name = 14 (1307) OR string writer_service = 14 (50201)
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if includeVaultAndCatalog {
						dst.StorageVaultName = string(v)
					} else {
						dst.WriterService = strings.TrimSpace(string(v))
					}
					b = b[m:]
					continue
				}
			}
		case 15: // string iceberg_catalog = 15 (1307) OR repeated string reader_services = 15 (50201)
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if includeVaultAndCatalog {
						dst.IcebergCatalog = string(v)
					} else if s := strings.TrimSpace(string(v)); s != "" {
						dst.ReaderServices = mergeUniqueStrings(dst.ReaderServices, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 17: // string writer_service = 17 (1307) OR int32 buckets = 17 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.WriterService = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.Buckets = val
					}
					b = b[m:]
					continue
				}
			}
		case 18: // repeated string reader_services = 18 (1307) OR string dynamic_partition_time_unit = 18 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.ReaderServices = mergeUniqueStrings(dst.ReaderServices, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DynamicPartitionTimeUnit = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 19: // repeated string primary_key_fields = 19 (1307) OR int32 dynamic_partition_start = 19 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.PrimaryKeyFields = mergeUniqueStrings(dst.PrimaryKeyFields, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionStart = val
					}
					b = b[m:]
					continue
				}
			}
		case 20: // repeated IndexDef indexes = 20 (1307) OR int32 dynamic_partition_end = 20 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if idx := parseIndexDefBytes(v); len(idx.Columns) > 0 || len(idx.Expressions) > 0 || len(idx.Parts) > 0 || idx.Name != "" || idx.Unique || idx.Where != "" {
						dst.Indexes = append(dst.Indexes, idx)
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionEnd = val
					}
					b = b[m:]
					continue
				}
			}
		case 21: // repeated CheckDef checks = 21 (1307) OR string dynamic_partition_prefix = 21 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if chk := parseCheckDefBytes(v); chk.Name != "" || chk.Expr != "" {
						dst.Checks = append(dst.Checks, chk)
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DynamicPartitionPrefix = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 22: // bool is_singleton = 22 (1307) OR string compaction_policy = 22 (50201)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.IsSingleton = v != 0
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.CompactionPolicy = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 23: // repeated ForeignKeyDef foreign_keys = 23 (1307) OR bool store_row_column = 23 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if fk := parseForeignKeyDefBytes(v); len(fk.Columns) > 0 && fk.RefTable != "" {
						dst.ForeignKeys = append(dst.ForeignKeys, fk)
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.StoreRowColumn = v != 0
					b = b[m:]
					continue
				}
			}
		case 24: // optional string singleton_check_name = 24 (1307) OR repeated string row_store_columns = 24 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SingletonCheckName = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.RowStoreColumns = mergeUniqueStrings(dst.RowStoreColumns, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 25: // optional string singleton_check_expr = 25 (1307) OR repeated string cluster_key = 25 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SingletonCheckExpr = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.ClusterKey = mergeUniqueStrings(dst.ClusterKey, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 16: // int32 embedding_dimension = 16 (1307) OR string database_name = 16 (50201)
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.EmbeddingDimension = val
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DatabaseName = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 26: // string database_name = 26 (1307) OR string bucket_tier = 26 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DatabaseName = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.BucketTier = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 27: // int32 buckets = 27 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.Buckets = val
					}
					b = b[m:]
					continue
				}
			}
		case 28: // string dynamic_partition_time_unit = 28 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DynamicPartitionTimeUnit = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 29: // int32 dynamic_partition_start = 29 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionStart = val
					}
					b = b[m:]
					continue
				}
			}
		case 30: // int32 dynamic_partition_end = 30 (1307) OR string domain = 30 (50201)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionEnd = val
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.Domain = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 31: // string dynamic_partition_prefix = 31 (1307) OR repeated string tags = 31 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DynamicPartitionPrefix = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.Tags = mergeUniqueStrings(dst.Tags, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 32: // string domain = 32 (1307) OR repeated string foreign_keys/semantic_relations = 32 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.Domain = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.SemanticRelations = mergeUniqueStrings(dst.SemanticRelations, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 33: // repeated string tags = 33 (1307) OR repeated string distributed_by_columns = 33 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.Tags = mergeUniqueStrings(dst.Tags, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.DistributedByColumns = mergeUniqueStrings(dst.DistributedByColumns, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 34: // repeated string semantic_relations = 34 (1307) OR string auto_partition_time_unit = 34 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.SemanticRelations = mergeUniqueStrings(dst.SemanticRelations, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.AutoPartitionTimeUnit = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 35: // repeated string distributed_by_columns = 35 (1307) OR int32 group_commit_interval_ms = 35 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.DistributedByColumns = mergeUniqueStrings(dst.DistributedByColumns, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.GroupCommitIntervalMs = val
					}
					b = b[m:]
					continue
				}
			}
		case 36: // string auto_partition_time_unit = 36 (1307) OR optional bool light_schema_change = 36 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.AutoPartitionTimeUnit = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					val := v != 0
					dst.LightSchemaChange = &val
					b = b[m:]
					continue
				}
			}
		case 37: // int32 group_commit_interval_ms = 37 (1307) OR optional bool dynamic_partition_create_history_partition = 37 (50201)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.GroupCommitIntervalMs = val
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					val := v != 0
					dst.DynamicPartitionCreateHistoryPartition = &val
					b = b[m:]
					continue
				}
			}
		case 38: // string compaction_policy = 38 (1307) OR int32 dynamic_partition_history_partition_num = 38 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.CompactionPolicy = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionHistoryPartitionNum = val
					}
					b = b[m:]
					continue
				}
			}
		case 39: // optional bool light_schema_change = 39 (1307) OR bool disable_group_commit = 39 (50201)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					val := v != 0
					dst.LightSchemaChange = &val
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.DisableGroupCommit = v != 0
					b = b[m:]
					continue
				}
			}
		case 40: // bool store_row_column = 40 (1307) OR string ann_quantizer = 40 (50201)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.StoreRowColumn = v != 0
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.AnnQuantizer = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 41: // repeated string row_store_columns = 41 (1307) OR int32 ngram_bf_gram_size = 41 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.RowStoreColumns = mergeUniqueStrings(dst.RowStoreColumns, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.NgramBfGramSize = val
					}
					b = b[m:]
					continue
				}
			}
		case 42: // repeated string cluster_key = 42 (1307) OR int32 ngram_bf_bf_size = 42 (50201)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.ClusterKey = mergeUniqueStrings(dst.ClusterKey, []string{s})
					}
					b = b[m:]
					continue
				}
			} else if !includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.NgramBfBfSize = val
					}
					b = b[m:]
					continue
				}
			}
		case 43: // string bucket_tier = 43 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.BucketTier = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 44: // optional bool dynamic_partition_create_history_partition = 44 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					val := v != 0
					dst.DynamicPartitionCreateHistoryPartition = &val
					b = b[m:]
					continue
				}
			}
		case 45: // int32 dynamic_partition_history_partition_num = 45 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.DynamicPartitionHistoryPartitionNum = val
					}
					b = b[m:]
					continue
				}
			}
		case 46: // bool disable_group_commit = 46 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.DisableGroupCommit = v != 0
					b = b[m:]
					continue
				}
			}
		case 47: // string ann_quantizer = 47 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.AnnQuantizer = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 48: // int32 ngram_bf_gram_size = 48 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.NgramBfGramSize = val
					}
					b = b[m:]
					continue
				}
			}
		case 49: // int32 ngram_bf_bf_size = 49 (TableOptions 1307)
			if includeVaultAndCatalog && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if val, ok := decodeVarintInt32(v); ok {
						dst.NgramBfBfSize = val
					}
					b = b[m:]
					continue
				}
			}
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
}

// foreignKeyIRFromProto converts a protobuf ForeignKey option message into a ForeignKeyIR,
// returning nil if fk is nil or all of its fields are empty.
func foreignKeyIRFromProto(fk *proto2typepb.ForeignKey) *ForeignKeyIR {
	if fk == nil {
		return nil
	}
	out := &ForeignKeyIR{
		RefTable:  strings.TrimSpace(fk.GetRefTable()),
		RefColumn: strings.TrimSpace(fk.GetRefColumn()),
		OnDelete:  strings.TrimSpace(fk.GetOnDelete()),
		OnUpdate:  strings.TrimSpace(fk.GetOnUpdate()),
	}
	if out.RefTable == "" && out.RefColumn == "" && out.OnDelete == "" && out.OnUpdate == "" {
		return nil
	}
	return out
}

// mergeColumnMeta merges non-empty fields from src into dst without overwriting
// fields already set on dst.
func mergeColumnMeta(dst, src *DorisColumnMetaIR) {
	if dst == nil || src == nil {
		return
	}
	if dst.DorisType == "" && src.DorisType != "" {
		dst.DorisType = src.DorisType
	}
	if dst.IcebergType == "" && src.IcebergType != "" {
		dst.IcebergType = src.IcebergType
	}
	if !dst.InvertedIndex && src.InvertedIndex {
		dst.InvertedIndex = true
	}
	if !dst.IsUniqueKey && src.IsUniqueKey {
		dst.IsUniqueKey = true
	}
	if !dst.IsSequenceCol && src.IsSequenceCol {
		dst.IsSequenceCol = true
	}
	if !dst.InlineNested && src.InlineNested {
		dst.InlineNested = true
	}
	if !dst.IsPartitionKey && src.IsPartitionKey {
		dst.IsPartitionKey = true
	}
	if !dst.StripEnumPrefix && src.StripEnumPrefix {
		dst.StripEnumPrefix = true
	}
	if dst.ColumnName == "" && src.ColumnName != "" {
		dst.ColumnName = src.ColumnName
	}
	if !dst.HasDefaultValue && src.HasDefaultValue {
		dst.DefaultValue = src.DefaultValue
		dst.HasDefaultValue = true
	} else if !dst.HasDefaultValue && dst.DefaultValue == "" && src.DefaultValue != "" {
		dst.DefaultValue = src.DefaultValue
		dst.HasDefaultValue = true
	}
	if dst.PostgresType == "" && src.PostgresType != "" {
		dst.PostgresType = src.PostgresType
	}
	if dst.SQLType == "" && src.SQLType != "" {
		dst.SQLType = src.SQLType
	}
	if !dst.JSONB && src.JSONB {
		dst.JSONB = true
	}
	if dst.Length == 0 && src.Length != 0 {
		dst.Length = src.Length
	}
	if !dst.PrimaryKey && src.PrimaryKey {
		dst.PrimaryKey = true
	}
	if !dst.Index && src.Index {
		dst.Index = true
	}
	if !dst.Unique && src.Unique {
		dst.Unique = true
	}
	if dst.Nullable == nil && src.Nullable != nil {
		b := *src.Nullable
		dst.Nullable = &b
	}
	if dst.DorisNullable == nil && src.DorisNullable != nil {
		b := *src.DorisNullable
		dst.DorisNullable = &b
	}
	if dst.ForeignKey == nil && src.ForeignKey != nil {
		fkCopy := *src.ForeignKey
		dst.ForeignKey = &fkCopy
	}
	if !dst.Identity && src.Identity {
		dst.Identity = true
	}
	if dst.Classification == "" && src.Classification != "" {
		dst.Classification = src.Classification
	}
	if dst.RlsDimension == "" && src.RlsDimension != "" {
		dst.RlsDimension = src.RlsDimension
	}
	dst.Tags = mergeUniqueStrings(dst.Tags, src.Tags)
	if dst.SemanticRef == nil && src.SemanticRef != nil {
		srCopy := *src.SemanticRef
		dst.SemanticRef = &srCopy
	}
}

// extractDorisColumnMeta extracts Doris/Iceberg and shared column metadata from a field's
// options. It inspects both native (proto2type.field).column (extension 1307) and
// wire-level legacy extension 50200 (column_meta), returning nil only if no metadata
// fields (Doris, Iceberg, Postgres, or shared ColumnName/DefaultValue) are set so
// dual-annotated inferred Doris tables preserve ColumnName and DefaultValue.
func extractDorisColumnMeta(field *protogen.Field) *DorisColumnMetaIR {
	return extractColumnMetaInternal(field, true)
}

// extractColumnMetaInternal extracts column metadata from both typed (proto2type.field)
// and wire-level legacy extension 50200, merging non-empty fields so top-level FieldOptions
// shorthand does not shadow legacy 50200 metadata. When includePostgres is false,
// returns nil unless at least one Doris/Iceberg column field is non-empty.
func extractColumnMetaInternal(field *protogen.Field, includePostgres bool) *DorisColumnMetaIR {
	if field == nil || field.Desc == nil {
		return nil
	}

	var typedOut *DorisColumnMetaIR
	// 1. Check typed (proto2type.field) extension first.
	if fo := getFieldOptions(field); fo != nil {
		c := fo.GetColumn()
		var nullable *bool
		var dorisNullable *bool
		var hasDefaultValue bool
		if c != nil {
			switch c.GetNullable() {
			case proto2typepb.OptionalBool_OPTIONAL_BOOL_TRUE:
				b := true
				nullable = &b
			case proto2typepb.OptionalBool_OPTIONAL_BOOL_FALSE:
				b := false
				nullable = &b
			}
			if c.DorisNullable != nil {
				b := *c.DorisNullable
				dorisNullable = &b
			}
			hasDefaultValue = c.DefaultValue != nil
		}
		fk := foreignKeyIRFromProto(c.GetForeignKey())
		if fk == nil {
			fk = foreignKeyIRFromProto(fo.GetForeignKey())
		}
		sqlType := strings.TrimSpace(c.GetSqlType())
		pgType := strings.TrimSpace(c.GetPostgresType())
		out := &DorisColumnMetaIR{
			DorisType:       c.GetDorisType(),
			IcebergType:     c.GetIcebergType(),
			InvertedIndex:   c.GetInvertedIndex(),
			IsUniqueKey:     c.GetIsUniqueKey(),
			IsSequenceCol:   c.GetIsSequenceCol(),
			InlineNested:    c.GetInlineNested(),
			IsPartitionKey:  c.GetIsPartitionKey(),
			StripEnumPrefix: c.GetStripEnumPrefix(),
			ColumnName:      c.GetColumnName(),
			DefaultValue:    c.GetDefaultValue(),
			HasDefaultValue: hasDefaultValue,
			PostgresType:    pgType,
			SQLType:         sqlType,
			JSONB:           c.GetJsonb(), //nolint:staticcheck // backward-compatible decoding of deprecated jsonb option
			Length:          c.GetLength(),
			PrimaryKey:      c.GetPrimaryKey() || fo.GetPrimaryKey(),
			Index:           c.GetIndex() || fo.GetIndex(),
			Unique:          c.GetUnique() || fo.GetUnique(),
			Nullable:        nullable,
			DorisNullable:   dorisNullable,
			ForeignKey:      fk,
			Identity:        c.GetIdentity(),
			Classification:  dataClassificationFromProto(c.GetClassification()),
			RlsDimension:    rlsDimensionFromProto(c.GetRlsDimension()),
			Tags:            mergeUniqueStrings(nil, trimNonEmptyStrings(c.GetTags())),
			SemanticRef:     semanticRefFromProto(c.GetSemanticRef()),
		}
		if !out.isAllEmpty() {
			typedOut = out
		}
	}

	// 2. Inspect wire bytes on FieldOptions for extension 50200 (or fallback 1307.10).
	var wireOut *DorisColumnMetaIR
	if opts := field.Desc.Options(); opts != nil {
		if raw, err := proto.Marshal(opts); err == nil && len(raw) > 0 {
			wireOut = parseDorisColumnMetaFromOptionsWire(raw)
		}
	}

	var merged *DorisColumnMetaIR
	switch {
	case typedOut != nil && wireOut != nil:
		mergeColumnMeta(typedOut, wireOut)
		merged = typedOut
	case typedOut != nil:
		merged = typedOut
	default:
		merged = wireOut
	}
	if merged != nil {
		if merged.SQLType == "" && merged.PostgresType != "" {
			merged.SQLType = merged.PostgresType
		}
		if merged.PostgresType == "" && merged.SQLType != "" {
			merged.PostgresType = merged.SQLType
		}
	}

	if includePostgres {
		if merged.isAllEmpty() {
			return nil
		}
		return merged
	}
	if merged.isEmpty() {
		return nil
	}
	return merged
}

// parseDorisColumnMetaFromOptionsWire scans marshaled FieldOptions wire bytes
// for tag 50200 (legacy column_meta) or tag 1307 field 10 ((proto2type.field).column).
func parseDorisColumnMetaFromOptionsWire(raw []byte) *DorisColumnMetaIR {
	var legacyOut *DorisColumnMetaIR
	var ext1307Out *DorisColumnMetaIR
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]

		if typ == protowire.BytesType && num == legacyColumnMetaExtensionNumber {
			val, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if legacyOut == nil {
				legacyOut = &DorisColumnMetaIR{}
			}
			parseColumnMetaBytesWithKind(val, legacyOut, true)
			continue
		}

		if typ == protowire.BytesType && num == proto2typeExtensionNumber {
			val, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			// Check field 10 (ColumnOptions column = 10) and top-level relational fields 11..14 inside FieldOptions
			inner := val
			var topLevelFK *ForeignKeyIR
			for len(inner) > 0 {
				inum, ityp, in := protowire.ConsumeTag(inner)
				if in < 0 {
					break
				}
				inner = inner[in:]
				switch {
				case ityp == protowire.BytesType && inum == 10:
					cval, cm := protowire.ConsumeBytes(inner)
					if cm < 0 {
						inner = nil
						break
					}
					inner = inner[cm:]
					if ext1307Out == nil {
						ext1307Out = &DorisColumnMetaIR{}
					}
					parseColumnMetaBytesWithKind(cval, ext1307Out, false)
				case ityp == protowire.VarintType && inum == 11: // bool primary_key = 11
					v, cm := protowire.ConsumeVarint(inner)
					if cm < 0 {
						inner = nil
						break
					}
					inner = inner[cm:]
					if ext1307Out == nil {
						ext1307Out = &DorisColumnMetaIR{}
					}
					if v != 0 {
						ext1307Out.PrimaryKey = true
					}
				case ityp == protowire.VarintType && inum == 12: // bool index = 12
					v, cm := protowire.ConsumeVarint(inner)
					if cm < 0 {
						inner = nil
						break
					}
					inner = inner[cm:]
					if ext1307Out == nil {
						ext1307Out = &DorisColumnMetaIR{}
					}
					if v != 0 {
						ext1307Out.Index = true
					}
				case ityp == protowire.VarintType && inum == 13: // bool unique = 13
					v, cm := protowire.ConsumeVarint(inner)
					if cm < 0 {
						inner = nil
						break
					}
					inner = inner[cm:]
					if ext1307Out == nil {
						ext1307Out = &DorisColumnMetaIR{}
					}
					if v != 0 {
						ext1307Out.Unique = true
					}
				case ityp == protowire.BytesType && inum == 14: // ForeignKey foreign_key = 14
					fval, cm := protowire.ConsumeBytes(inner)
					if cm < 0 {
						inner = nil
						break
					}
					inner = inner[cm:]
					if fk := parseForeignKeyBytes(fval); fk != nil {
						if ext1307Out == nil {
							ext1307Out = &DorisColumnMetaIR{}
						}
						topLevelFK = fk
					}
				default:
					im := protowire.ConsumeFieldValue(inum, ityp, inner)
					if im < 0 {
						inner = nil
						break
					}
					inner = inner[im:]
				}
			}
			if ext1307Out != nil && ext1307Out.ForeignKey == nil && topLevelFK != nil {
				ext1307Out.ForeignKey = topLevelFK
			}
			continue
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	var out *DorisColumnMetaIR
	switch {
	case ext1307Out != nil && legacyOut != nil:
		mergeColumnMeta(ext1307Out, legacyOut)
		out = ext1307Out
	case ext1307Out != nil:
		out = ext1307Out
	default:
		out = legacyOut
	}
	if out.isAllEmpty() {
		return nil
	}
	return out
}

// parseColumnMetaBytes decodes a serialized ColumnOptions (ext 1307) message into dst.
func parseColumnMetaBytes(b []byte, dst *DorisColumnMetaIR) {
	parseColumnMetaBytesWithKind(b, dst, false)
}

// parseColumnMetaBytesWithKind decodes a serialized ColumnMeta (ext 50200, isLegacy=true)
// or ColumnOptions (ext 1307, isLegacy=false) message into dst.
func parseColumnMetaBytesWithKind(b []byte, dst *DorisColumnMetaIR, isLegacy bool) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]

		switch num {
		case 1: // string doris_type = 1
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DorisType = string(v)
					b = b[m:]
					continue
				}
			}
		case 2: // string iceberg_type = 2
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.IcebergType = string(v)
					b = b[m:]
					continue
				}
			}
		case 3: // bool inverted_index = 3
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.InvertedIndex = v != 0
					b = b[m:]
					continue
				}
			}
		case 4: // bool is_unique_key = 4
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.IsUniqueKey = v != 0
					b = b[m:]
					continue
				}
			}
		case 5: // bool is_sequence_col = 5
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.IsSequenceCol = v != 0
					b = b[m:]
					continue
				}
			}
		case 6: // bool inline_nested = 6
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.InlineNested = v != 0
					b = b[m:]
					continue
				}
			}
		case 7: // bool is_partition_key = 7
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.IsPartitionKey = v != 0
					b = b[m:]
					continue
				}
			}
		case 8: // bool strip_enum_prefix = 8
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.StripEnumPrefix = v != 0
					b = b[m:]
					continue
				}
			}
		case 9: // string column_name = 9
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.ColumnName = string(v)
					b = b[m:]
					continue
				}
			}
		case 10: // optional string default_value = 10
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.DefaultValue = string(v)
					dst.HasDefaultValue = true
					b = b[m:]
					continue
				}
			}
		case 11: // string sql_type = 11 (ext 1307) OR optional bool nullable = 11 (legacy ext 50200)
			if isLegacy && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					bv := v != 0
					dst.DorisNullable = &bv
					b = b[m:]
					continue
				}
			} else if !isLegacy && typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SQLType = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 19: // string postgres_type = 19
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.PostgresType = strings.TrimSpace(string(v))
					b = b[m:]
					continue
				}
			}
		case 12: // bool jsonb = 12
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.JSONB = v != 0
					b = b[m:]
					continue
				}
			}
		case 13: // int32 length = 13
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					if v <= math.MaxInt32 {
						dst.Length = int32(v)
					} else if negMag := ^v + 1; negMag <= math.MaxInt32 {
						dst.Length = -int32(negMag) // #nosec G115 -- bounded by negMag <= math.MaxInt32
					} else if ^v+1 == 1<<31 {
						dst.Length = math.MinInt32
					}
					b = b[m:]
					continue
				}
			}
		case 14: // bool primary_key = 14
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.PrimaryKey = v != 0
					b = b[m:]
					continue
				}
			}
		case 15: // bool index = 15
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.Index = v != 0
					b = b[m:]
					continue
				}
			}
		case 16: // bool unique = 16
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.Unique = v != 0
					b = b[m:]
					continue
				}
			}
		case 17: // OptionalBool nullable = 17
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					switch v {
					case 1:
						bv := true
						dst.Nullable = &bv
					case 2:
						bv := false
						dst.Nullable = &bv
					}
					b = b[m:]
					continue
				}
			}
		case 18: // ForeignKey foreign_key = 18
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if fk := parseForeignKeyBytes(v); fk != nil {
						dst.ForeignKey = fk
					}
					b = b[m:]
					continue
				}
			}
		case 20: // bool identity = 20
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.Identity = v != 0
					b = b[m:]
					continue
				}
			}
		case 21: // optional bool doris_nullable = 21 (ext 1307)
			if !isLegacy && typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					bv := v != 0
					dst.DorisNullable = &bv
					b = b[m:]
					continue
				}
			}
		case 30: // DataClassification classification = 30 (ext 1307 and legacy ext 50200)
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.Classification = dataClassificationFromEnumNumber(v)
					b = b[m:]
					continue
				}
			}
		case 31: // RlsDimension rls_dimension = 31 (ext 1307 and legacy ext 50200)
			if typ == protowire.VarintType {
				if v, m := protowire.ConsumeVarint(b); m >= 0 {
					dst.RlsDimension = rlsDimensionFromEnumNumber(v)
					b = b[m:]
					continue
				}
			}
		case 32: // repeated string tags = 32 (ext 1307 and legacy ext 50200)
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					if s := strings.TrimSpace(string(v)); s != "" {
						dst.Tags = mergeUniqueStrings(dst.Tags, []string{s})
					}
					b = b[m:]
					continue
				}
			}
		case 33: // SemanticRef semantic_ref = 33 (ext 1307 and legacy ext 50200)
			if typ == protowire.BytesType {
				if v, m := protowire.ConsumeBytes(b); m >= 0 {
					dst.SemanticRef = parseSemanticRefBytesInto(dst.SemanticRef, v)
					b = b[m:]
					continue
				}
			}
		}

		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
}
