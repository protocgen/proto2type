package generator

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// DorisLintRule identifies a compile-time Apache Doris / Apache Iceberg
// schema evolution safety rule.
type DorisLintRule string

const (
	// DORIS001_IMMUTABLE_KEY blocks mutations to UniqueKeyColumns or DuplicateKeyColumns on an existing table.
	DORIS001_IMMUTABLE_KEY DorisLintRule = "DORIS001_IMMUTABLE_KEY"
	// DORIS002_IMMUTABLE_SEQUENCE blocks mutations to SequenceCol on an existing table.
	DORIS002_IMMUTABLE_SEQUENCE DorisLintRule = "DORIS002_IMMUTABLE_SEQUENCE"
	// DORIS003_IMMUTABLE_DISTRIBUTION blocks mutations to DistributedByColumn or ColocateGroup on an existing table.
	DORIS003_IMMUTABLE_DISTRIBUTION DorisLintRule = "DORIS003_IMMUTABLE_DISTRIBUTION"
	// DORIS004_NO_COLUMN_DROP blocks dropping existing columns from an existing table.
	DORIS004_NO_COLUMN_DROP DorisLintRule = "DORIS004_NO_COLUMN_DROP"
	// DORIS005_NON_NULL_SCALAR_DEFAULT requires an explicit DefaultValue on newly added NOT NULL scalar columns.
	DORIS005_NON_NULL_SCALAR_DEFAULT DorisLintRule = "DORIS005_NON_NULL_SCALAR_DEFAULT"
	// DORIS006_SAFE_TYPE_EVOLUTION allows only safe widening type evolutions supported by both Doris 4.x LSC and Iceberg v2.
	DORIS006_SAFE_TYPE_EVOLUTION DorisLintRule = "DORIS006_SAFE_TYPE_EVOLUTION"

	DorisRuleImmutableKey          = DORIS001_IMMUTABLE_KEY
	DorisRuleImmutableSequence     = DORIS002_IMMUTABLE_SEQUENCE
	DorisRuleImmutableDistribution = DORIS003_IMMUTABLE_DISTRIBUTION
	DorisRuleNoColumnDrop          = DORIS004_NO_COLUMN_DROP
	DorisRuleNonNullScalarDefault  = DORIS005_NON_NULL_SCALAR_DEFAULT
	DorisRuleSafeTypeEvolution     = DORIS006_SAFE_TYPE_EVOLUTION
)

// DorisEvolutionViolation describes a single schema evolution rule violation
// detected between a before and after DorisTableDescriptor.
type DorisEvolutionViolation struct {
	Rule       DorisLintRule
	TableName  string
	ColumnName string
	Message    string
}

// String formats the violation as a deterministic human-readable diagnostic.
func (v DorisEvolutionViolation) String() string {
	if v.ColumnName != "" {
		return fmt.Sprintf("[%s] table %s column %s: %s", v.Rule, v.TableName, v.ColumnName, v.Message)
	}
	return fmt.Sprintf("[%s] table %s: %s", v.Rule, v.TableName, v.Message)
}

// Error implements the error interface.
func (v DorisEvolutionViolation) Error() string {
	return v.String()
}

// LintEvolution validates evolving this table descriptor (before) into after.
func (t DorisTableDescriptor) LintEvolution(after DorisTableDescriptor) []DorisEvolutionViolation {
	return LintDorisTableEvolution(t, after)
}

// LintDorisTableEvolution validates evolving an existing table descriptor from
// before to after and returns all detected violations in deterministic rule order
// (DORIS001 through DORIS006).
func LintDorisTableEvolution(before, after DorisTableDescriptor) []DorisEvolutionViolation {
	return lintDorisTableEvolutionWithOptions(before, after, true)
}

func effectiveDorisLightSchemaChange(t DorisTableDescriptor) bool {
	if t.LightSchemaChange != nil {
		return *t.LightSchemaChange
	}
	return true
}

func lintDorisTableEvolutionWithOptions(before, after DorisTableDescriptor, includeDorisOnlyProps bool) []DorisEvolutionViolation {
	tableName := strings.TrimSpace(after.TableName)
	if tableName == "" {
		tableName = strings.TrimSpace(before.TableName)
	}

	var violations []DorisEvolutionViolation

	pureIceberg := isPureIcebergDescriptor(before) && isPureIcebergDescriptor(after)
	if !pureIceberg {
		// DORIS001_IMMUTABLE_KEY: Block changes to UniqueKeyColumns or DuplicateKeyColumns.
		beforeUKs := effectiveDorisUniqueKeys(before)
		afterUKs := effectiveDorisUniqueKeys(after)
		if !dorisStringSlicesEqual(beforeUKs, afterUKs) {
			violations = append(violations, DorisEvolutionViolation{
				Rule:      DORIS001_IMMUTABLE_KEY,
				TableName: tableName,
				Message:   fmt.Sprintf("UNIQUE KEY columns cannot be mutated on existing table (before=%v, after=%v)", beforeUKs, afterUKs),
			})
		}
		beforeDKs := effectiveDorisDuplicateKeys(before)
		afterDKs := effectiveDorisDuplicateKeys(after)
		if !dorisStringSlicesEqual(beforeDKs, afterDKs) {
			violations = append(violations, DorisEvolutionViolation{
				Rule:      DORIS001_IMMUTABLE_KEY,
				TableName: tableName,
				Message:   fmt.Sprintf("DUPLICATE KEY columns cannot be mutated on existing table (before=%v, after=%v)", beforeDKs, afterDKs),
			})
		}

		// DORIS002_IMMUTABLE_SEQUENCE: Block changes to SequenceCol (e.g. publication_generation).
		beforeSeq := effectiveDorisSequenceCol(before)
		afterSeq := effectiveDorisSequenceCol(after)
		if beforeSeq != afterSeq {
			seqCol := afterSeq
			if seqCol == "" {
				seqCol = beforeSeq
			}
			violations = append(violations, DorisEvolutionViolation{
				Rule:       DORIS002_IMMUTABLE_SEQUENCE,
				TableName:  tableName,
				ColumnName: seqCol,
				Message:    fmt.Sprintf("sequence_col cannot be mutated on existing table (before=%q, after=%q)", beforeSeq, afterSeq),
			})
		}

		// DORIS003_IMMUTABLE_DISTRIBUTION: Block changes to DistributedByColumn/DistributionColumns or ColocateGroup.
		beforeDist := effectiveDorisDistributionCols(before)
		afterDist := effectiveDorisDistributionCols(after)
		if !dorisStringSlicesEqual(beforeDist, afterDist) {
			beforeDistStr := strings.Join(beforeDist, ", ")
			afterDistStr := strings.Join(afterDist, ", ")
			distCol := afterDistStr
			if distCol == "" {
				distCol = beforeDistStr
			}
			violations = append(violations, DorisEvolutionViolation{
				Rule:       DORIS003_IMMUTABLE_DISTRIBUTION,
				TableName:  tableName,
				ColumnName: distCol,
				Message:    fmt.Sprintf("distributed_by_column cannot be mutated on existing table (before=%q, after=%q)", beforeDistStr, afterDistStr),
			})
		}
		beforeColocate := strings.TrimSpace(before.ColocateGroup)
		afterColocate := strings.TrimSpace(after.ColocateGroup)
		if beforeColocate != afterColocate {
			violations = append(violations, DorisEvolutionViolation{
				Rule:      DORIS003_IMMUTABLE_DISTRIBUTION,
				TableName: tableName,
				Message:   fmt.Sprintf("colocate_with group cannot be mutated on existing table (before=%q, after=%q)", beforeColocate, afterColocate),
			})
		}
		if includeDorisOnlyProps {
			beforeAutoUnit := strings.ToUpper(strings.TrimSpace(before.AutoPartitionTimeUnit))
			afterAutoUnit := strings.ToUpper(strings.TrimSpace(after.AutoPartitionTimeUnit))
			if beforeAutoUnit != afterAutoUnit {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS003_IMMUTABLE_DISTRIBUTION,
					TableName: tableName,
					Message:   fmt.Sprintf("auto_partition_time_unit cannot be mutated on existing table (before=%q, after=%q)", beforeAutoUnit, afterAutoUnit),
				})
			}
			beforeCP := strings.ToLower(strings.TrimSpace(before.CompactionPolicy))
			afterCP := strings.ToLower(strings.TrimSpace(after.CompactionPolicy))
			if beforeCP != afterCP {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS003_IMMUTABLE_DISTRIBUTION,
					TableName: tableName,
					Message:   fmt.Sprintf("compaction_policy cannot be mutated on existing table (before=%q, after=%q)", beforeCP, afterCP),
				})
			}
			if afterCP == "time_series" && len(afterUKs) > 0 {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS001_IMMUTABLE_KEY,
					TableName: tableName,
					Message:   "compaction_policy \"time_series\" is only supported on DUPLICATE KEY tables and cannot be used with UNIQUE KEY",
				})
			}
			if effectiveDorisLightSchemaChange(before) && !effectiveDorisLightSchemaChange(after) {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS003_IMMUTABLE_DISTRIBUTION,
					TableName: tableName,
					Message:   "light_schema_change cannot be disabled on an existing table",
				})
			}
			beforeCK := dedupDorisColumnList(before.ClusterKey)
			afterCK := dedupDorisColumnList(after.ClusterKey)
			if !dorisStringSlicesEqual(beforeCK, afterCK) {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS001_IMMUTABLE_KEY,
					TableName: tableName,
					Message:   fmt.Sprintf("cluster_key cannot be mutated on existing table (before=%v, after=%v)", beforeCK, afterCK),
				})
			}
			beforeRS := dedupDorisColumnList(before.RowStoreColumns)
			afterRS := dedupDorisColumnList(after.RowStoreColumns)
			if before.StoreRowColumn != after.StoreRowColumn || !dorisStringSlicesEqual(beforeRS, afterRS) {
				violations = append(violations, DorisEvolutionViolation{
					Rule:      DORIS003_IMMUTABLE_DISTRIBUTION,
					TableName: tableName,
					Message:   fmt.Sprintf("store_row_column/row_store_columns cannot be mutated on existing table (before=%t/%v, after=%t/%v)", before.StoreRowColumn, beforeRS, after.StoreRowColumn, afterRS),
				})
			}
		}
	}

	beforeColByName := make(map[string]DorisColumnDescriptor, len(before.Columns))
	for _, c := range before.Columns {
		beforeColByName[c.ColumnName] = c
	}
	afterColByName := make(map[string]DorisColumnDescriptor, len(after.Columns))
	for _, c := range after.Columns {
		afterColByName[c.ColumnName] = c
	}

	// DORIS004_NO_COLUMN_DROP: Block removing existing DorisColumnDescriptor entries.
	for _, bc := range before.Columns {
		if _, ok := afterColByName[bc.ColumnName]; !ok {
			violations = append(violations, DorisEvolutionViolation{
				Rule:       DORIS004_NO_COLUMN_DROP,
				TableName:  tableName,
				ColumnName: bc.ColumnName,
				Message:    fmt.Sprintf("dropping existing column %q is forbidden", bc.ColumnName),
			})
		}
	}

	// DORIS005_NON_NULL_SCALAR_DEFAULT: Newly added NOT NULL scalar columns require an explicit DefaultValue.
	for _, ac := range after.Columns {
		if _, existed := beforeColByName[ac.ColumnName]; existed {
			continue
		}
		if !ac.Nullable && !isDorisNonScalarColumnType(ac.DorisType) && strings.TrimSpace(ac.DefaultValue) == "" {
			violations = append(violations, DorisEvolutionViolation{
				Rule:       DORIS005_NON_NULL_SCALAR_DEFAULT,
				TableName:  tableName,
				ColumnName: ac.ColumnName,
				Message:    fmt.Sprintf("newly added NOT NULL scalar column %q (%s) requires an explicit DefaultValue", ac.ColumnName, ac.DorisType),
			})
		}
	}

	// DORIS006_SAFE_TYPE_EVOLUTION: Existing columns may only undergo safe widening type evolutions.
	for _, ac := range after.Columns {
		bc, existed := beforeColByName[ac.ColumnName]
		if !existed {
			continue
		}
		beforeType := strings.TrimSpace(bc.DorisType)
		afterType := strings.TrimSpace(ac.DorisType)
		useIceberg := false
		if beforeType == "" && afterType == "" {
			beforeType = strings.TrimSpace(bc.IcebergType)
			afterType = strings.TrimSpace(ac.IcebergType)
			useIceberg = true
		} else if strings.EqualFold(strings.TrimSpace(after.SyncTier), "ICEBERG_ONLY") {
			useIceberg = true
		}
		safeEvolution := false
		if useIceberg {
			safeEvolution = IsSafeIcebergTypeEvolution(beforeType, afterType)
		} else {
			safeEvolution = IsSafeDorisTypeEvolution(beforeType, afterType)
		}
		if !safeEvolution {
			violations = append(violations, DorisEvolutionViolation{
				Rule:       DORIS006_SAFE_TYPE_EVOLUTION,
				TableName:  tableName,
				ColumnName: ac.ColumnName,
				Message:    fmt.Sprintf("unsafe type evolution on column %q from %q to %q", ac.ColumnName, beforeType, afterType),
			})
		}
	}

	return violations
}

// ValidateDorisTableEvolution returns an error joining all violations if evolving
// before into after violates any Doris schema evolution rule, or nil if safe.
func ValidateDorisTableEvolution(before, after DorisTableDescriptor) error {
	return validateDorisTableEvolutionWithOptions(before, after, true)
}

func validateDorisTableEvolutionWithOptions(before, after DorisTableDescriptor, includeDorisOnlyProps bool) error {
	violations := lintDorisTableEvolutionWithOptions(before, after, includeDorisOnlyProps)
	if len(violations) == 0 {
		return nil
	}
	errs := make([]error, len(violations))
	for i, v := range violations {
		errs[i] = v
	}
	return errors.Join(errs...)
}

// dorisScopeTableIdentity computes the (DatabaseScope, TableName) identity of t.
func dorisScopeTableIdentity(t DorisTableDescriptor) string {
	tableName := strings.TrimSpace(t.TableName)
	if tableName == "" {
		return ""
	}
	scope := strings.TrimSpace(t.DatabaseScope)
	if scope == "" || scope == "UNSPECIFIED" {
		scope = "TENANT"
	}
	if scope == "GLOBAL_PLATFORM" {
		if db := strings.TrimSpace(t.DatabaseName); db != "" {
			return scope + ":" + db + "\x00" + tableName
		}
	}
	return scope + "\x00" + tableName
}

// dorisSameDorisPhysicalTable reports whether before and after refer to the same
// physical Doris/StarRocks table (matching DatabaseScope and TableName, and matching
// IcebergCatalog when explicitly set on both descriptors).
func dorisSameDorisPhysicalTable(before, after DorisTableDescriptor) bool {
	sBefore := dorisScopeTableIdentity(before)
	sAfter := dorisScopeTableIdentity(after)
	if sBefore == "" || sBefore != sAfter {
		return false
	}
	cBefore := strings.TrimSpace(before.IcebergCatalog)
	cAfter := strings.TrimSpace(after.IcebergCatalog)
	if cBefore != "" && cAfter != "" && cBefore != cAfter {
		return false
	}
	return true
}

// dorisTableEvolutionIdentity computes the canonical physical table identity
// (DatabaseScope, IcebergCatalog, TableName) used to pair before and after
// table descriptors in LintDorisSchemaEvolution.
func dorisTableEvolutionIdentity(t DorisTableDescriptor) string {
	tableName := strings.TrimSpace(t.TableName)
	if tableName == "" {
		return ""
	}
	scope := strings.TrimSpace(t.DatabaseScope)
	if scope == "" || scope == "UNSPECIFIED" {
		scope = "TENANT"
	}
	if scope == "GLOBAL_PLATFORM" {
		if db := strings.TrimSpace(t.DatabaseName); db != "" {
			scope = scope + ":" + db
		}
	}
	catalog := strings.TrimSpace(t.IcebergCatalog)
	if catalog == "" {
		catalog = "iceberg"
	}
	return scope + "\x00" + catalog + "\x00" + tableName
}

func matchBeforeDorisTable(
	afterTbl DorisTableDescriptor,
	beforeByKey map[string]DorisTableDescriptor,
	beforeByScope map[string]DorisTableDescriptor,
	beforeScopeCount map[string]int,
	afterScopeCount map[string]int,
) (DorisTableDescriptor, string, bool) {
	key := dorisTableEvolutionIdentity(afterTbl)
	if beforeTbl, ok := beforeByKey[key]; ok {
		return beforeTbl, key, true
	}
	scopeKey := dorisScopeTableIdentity(afterTbl)
	if scopeKey != "" && beforeScopeCount[scopeKey] == 1 && afterScopeCount[scopeKey] == 1 {
		if beforeTbl, ok := beforeByScope[scopeKey]; ok && dorisSameDorisPhysicalTable(beforeTbl, afterTbl) {
			return beforeTbl, dorisTableEvolutionIdentity(beforeTbl), true
		}
	}
	return DorisTableDescriptor{}, "", false
}

// LintDorisSchemaEvolution validates evolving a slice of before table descriptors
// into after table descriptors. Tables present in both slices (matched by physical
// table identity: DatabaseScope, IcebergCatalog, and TableName) are validated in
// deterministic order.
func LintDorisSchemaEvolution(before, after []DorisTableDescriptor) []DorisEvolutionViolation {
	return lintDorisSchemaEvolutionWithOptions(before, after, true)
}

func lintDorisSchemaEvolutionWithOptions(before, after []DorisTableDescriptor, includeDorisOnlyProps bool) []DorisEvolutionViolation {
	beforeByKey := make(map[string]DorisTableDescriptor, len(before))
	beforeByScope := make(map[string]DorisTableDescriptor, len(before))
	beforeScopeCount := make(map[string]int, len(before))
	for _, t := range before {
		if key := dorisTableEvolutionIdentity(t); key != "" {
			beforeByKey[key] = t
		}
		if scopeKey := dorisScopeTableIdentity(t); scopeKey != "" {
			beforeByScope[scopeKey] = t
			beforeScopeCount[scopeKey]++
		}
	}
	afterScopeCount := make(map[string]int, len(after))
	for _, t := range after {
		if scopeKey := dorisScopeTableIdentity(t); scopeKey != "" {
			afterScopeCount[scopeKey]++
		}
	}
	var violations []DorisEvolutionViolation
	seen := make(map[string]bool, len(after))
	for _, afterTbl := range after {
		key := dorisTableEvolutionIdentity(afterTbl)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if beforeTbl, _, ok := matchBeforeDorisTable(afterTbl, beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount); ok {
			violations = append(violations, lintDorisTableEvolutionWithOptions(beforeTbl, afterTbl, includeDorisOnlyProps)...)
		}
	}
	return violations
}

// ValidateDorisSchemaEvolution returns an error joining all violations across
// the schema evolution from before to after, or nil if safe.
func ValidateDorisSchemaEvolution(before, after []DorisTableDescriptor) error {
	return validateDorisSchemaEvolutionWithOptions(before, after, true)
}

func validateDorisSchemaEvolutionWithOptions(before, after []DorisTableDescriptor, includeDorisOnlyProps bool) error {
	violations := lintDorisSchemaEvolutionWithOptions(before, after, includeDorisOnlyProps)
	if len(violations) == 0 {
		return nil
	}
	errs := make([]error, len(violations))
	for i, v := range violations {
		errs[i] = v
	}
	return errors.Join(errs...)
}

// LintDorisEvolution is an alias for LintDorisSchemaEvolution that validates
// evolving a slice of before table descriptors into after table descriptors.
func LintDorisEvolution(before, after []DorisTableDescriptor) []DorisEvolutionViolation {
	return LintDorisSchemaEvolution(before, after)
}

// ValidateDorisEvolution is an alias for ValidateDorisSchemaEvolution that returns
// an error joining all schema evolution violations, or nil if safe.
func ValidateDorisEvolution(before, after []DorisTableDescriptor) error {
	return ValidateDorisSchemaEvolution(before, after)
}

// IsSafeDorisTypeEvolution reports whether evolving a column from beforeType to
// afterType is either a no-op (including Doris <-> StarRocks type aliases such as
// DATEV2 <-> DATE, DECIMALV3(p,s) <-> DECIMAL(p,s), and TEXT <-> STRING) or a
// safe widening type change supported by Apache Doris 4.x Light Schema Change (LSC),
// StarRocks 4.x, and Apache Iceberg v2:
//   - VARCHAR(m) -> VARCHAR(n) (where n >= m), STRING, or TEXT
//   - DATE / DATEV2 -> DATETIME / DATETIMEV2(p)
//   - DATETIME(p1) / DATETIMEV2(p1) -> DATETIME(p2) / DATETIMEV2(p2) where p2 >= p1 (bare DATETIME/DATETIMEV2 has precision 0)
//   - DECIMAL(p1, s) / DECIMALV3(p1, s) -> DECIMAL(p2, s) / DECIMALV3(p2, s) where p2 >= p1
//   - ARRAY<T1> -> ARRAY<T2> where T1 -> T2 is a safe type evolution
//   - TINYINT -> SMALLINT, INT, BIGINT, or LARGEINT
//   - SMALLINT -> INT, BIGINT, or LARGEINT
//   - INT -> BIGINT or LARGEINT
//   - BIGINT -> LARGEINT
//   - FLOAT -> DOUBLE
func normalizeDorisListPrefix(raw string) string {
	t := strings.TrimSpace(raw)
	if len(t) >= 5 && strings.EqualFold(t[:5], "LIST<") && strings.HasSuffix(t, ">") {
		return "ARRAY<" + t[5:]
	}
	return t
}

func isSafeDorisStructInnerEvolution(beforeInner, afterInner string) bool {
	partsB := splitTopLevelCommaList(beforeInner)
	partsA := splitTopLevelCommaList(afterInner)
	if len(partsB) == 0 || len(partsB) != len(partsA) {
		return false
	}
	for i := range partsB {
		nameB, _, typeB, okB := splitDorisStructFieldEntry(partsB[i])
		nameA, _, typeA, okA := splitDorisStructFieldEntry(partsA[i])
		if !okB || !okA || nameB != nameA {
			return false
		}
		if !isSafeDorisStructFieldValueEvolution(typeB, typeA) {
			return false
		}
	}
	return true
}

func isSafeDorisStructFieldValueEvolution(beforeType, afterType string) bool {
	rawB := normalizeDorisListPrefix(beforeType)
	rawA := normalizeDorisListPrefix(afterType)
	bt := strings.ToUpper(rawB)
	at := strings.ToUpper(rawA)
	if bt == "" || at == "" {
		return false
	}
	if strings.HasPrefix(bt, "ARRAY<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "ARRAY<") && strings.HasSuffix(at, ">") {
			return isSafeDorisStructFieldValueEvolution(rawB[len("ARRAY<"):len(rawB)-1], rawA[len("ARRAY<"):len(rawA)-1])
		}
		return false
	}
	if strings.HasPrefix(bt, "MAP<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "MAP<") && strings.HasSuffix(at, ">") {
			kB, vB, okB := splitIcebergTopLevelComma(rawB[len("MAP<") : len(rawB)-1])
			kA, vA, okA := splitIcebergTopLevelComma(rawA[len("MAP<") : len(rawA)-1])
			if okB && okA {
				return isSafeDorisStructFieldValueEvolution(kB, kA) &&
					isSafeDorisStructFieldValueEvolution(kA, kB) &&
					isSafeDorisStructFieldValueEvolution(vB, vA)
			}
		}
		return false
	}
	if strings.HasPrefix(bt, "STRUCT<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "STRUCT<") && strings.HasSuffix(at, ">") {
			return isSafeDorisStructInnerEvolution(rawB[len("STRUCT<"):len(rawB)-1], rawA[len("STRUCT<"):len(rawA)-1])
		}
		return false
	}
	if p1, ok1 := parseDorisDatetimePrecision(bt); ok1 {
		if p2, ok2 := parseDorisDatetimePrecision(at); ok2 {
			return p1 == p2
		}
		return false
	}
	canonB := dorisColumnStarRocksDDLType(bt, "")
	canonA := dorisColumnStarRocksDDLType(at, "")
	if canonB == canonA {
		return true
	}
	if m, okB := parseDorisVarcharLength(canonB); okB {
		if n, okA := parseDorisVarcharLength(canonA); okA {
			return n >= m
		}
		return canonA == "STRING"
	}
	return false
}

// IsSafeIcebergTypeEvolution reports whether evolving a column from beforeType
// to afterType is safe under Apache Iceberg v2 schema evolution rules.
func IsSafeIcebergTypeEvolution(beforeType, afterType string) bool {
	rawB := normalizeDorisListPrefix(beforeType)
	rawA := normalizeDorisListPrefix(afterType)
	bt := strings.ToUpper(rawB)
	at := strings.ToUpper(rawA)
	if bt == at {
		return true
	}
	if bt == "" || at == "" {
		return false
	}
	if strings.HasPrefix(bt, "ARRAY<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "ARRAY<") && strings.HasSuffix(at, ">") {
			return IsSafeIcebergTypeEvolution(rawB[len("ARRAY<"):len(rawB)-1], rawA[len("ARRAY<"):len(rawA)-1])
		}
		return false
	}
	if strings.HasPrefix(bt, "MAP<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "MAP<") && strings.HasSuffix(at, ">") {
			kB, vB, okB := splitIcebergTopLevelComma(rawB[len("MAP<") : len(rawB)-1])
			kA, vA, okA := splitIcebergTopLevelComma(rawA[len("MAP<") : len(rawA)-1])
			if okB && okA {
				return IsSafeIcebergTypeEvolution(kB, kA) &&
					IsSafeIcebergTypeEvolution(kA, kB) &&
					IsSafeIcebergTypeEvolution(vB, vA)
			}
		}
		return false
	}
	if strings.HasPrefix(bt, "STRUCT<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "STRUCT<") && strings.HasSuffix(at, ">") {
			partsB := splitTopLevelCommaList(rawB[len("STRUCT<") : len(rawB)-1])
			partsA := splitTopLevelCommaList(rawA[len("STRUCT<") : len(rawA)-1])
			if len(partsB) == 0 || len(partsB) != len(partsA) {
				return false
			}
			for i := range partsB {
				nameB, _, typeB, okB := splitDorisStructFieldEntry(partsB[i])
				nameA, _, typeA, okA := splitDorisStructFieldEntry(partsA[i])
				if !okB || !okA || nameB != nameA {
					return false
				}
				if !IsSafeIcebergTypeEvolution(typeB, typeA) {
					return false
				}
			}
			return true
		}
		return false
	}
	normalizeIcebergLeaf := func(raw string) string {
		upper := strings.ToUpper(strings.TrimSpace(raw))
		switch upper {
		case "LONG":
			return "BIGINT"
		case "TIMESTAMPTZ", "TIMESTAMP":
			return "DATETIME"
		}
		return upper
	}
	return IsSafeDorisTypeEvolution(normalizeIcebergLeaf(rawB), normalizeIcebergLeaf(rawA))
}

func IsSafeDorisTypeEvolution(beforeType, afterType string) bool {
	rawB := normalizeDorisListPrefix(beforeType)
	rawA := normalizeDorisListPrefix(afterType)
	bt := strings.ToUpper(rawB)
	at := strings.ToUpper(rawA)
	if bt == at {
		return true
	}
	if bt == "" || at == "" {
		return false
	}

	if strings.HasPrefix(bt, "ARRAY<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "ARRAY<") && strings.HasSuffix(at, ">") {
			innerB := rawB[len("ARRAY<") : len(rawB)-1]
			innerA := rawA[len("ARRAY<") : len(rawA)-1]
			return IsSafeDorisTypeEvolution(innerB, innerA)
		}
		return false
	}

	if strings.HasPrefix(bt, "MAP<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "MAP<") && strings.HasSuffix(at, ">") {
			innerB := strings.TrimSuffix(strings.TrimPrefix(bt, "MAP<"), ">")
			innerA := strings.TrimSuffix(strings.TrimPrefix(at, "MAP<"), ">")
			kB, vB, okB := splitIcebergTopLevelComma(innerB)
			kA, vA, okA := splitIcebergTopLevelComma(innerA)
			if okB && okA {
				return IsSafeDorisTypeEvolution(kB, kA) && IsSafeDorisTypeEvolution(kA, kB) && IsSafeDorisTypeEvolution(vB, vA)
			}
		}
		return false
	}

	if strings.HasPrefix(bt, "STRUCT<") && strings.HasSuffix(bt, ">") {
		if strings.HasPrefix(at, "STRUCT<") && strings.HasSuffix(at, ">") {
			innerB := rawB[len("STRUCT<") : len(rawB)-1]
			innerA := rawA[len("STRUCT<") : len(rawA)-1]
			return isSafeDorisStructInnerEvolution(innerB, innerA)
		}
		return false
	}

	if p1, okB := parseDorisDatetimePrecision(bt); okB {
		if p2, okA := parseDorisDatetimePrecision(at); okA {
			return p2 >= p1
		}
		return false
	}

	canonBefore := dorisColumnStarRocksDDLType(bt, "")
	canonAfter := dorisColumnStarRocksDDLType(at, "")
	if canonBefore == canonAfter {
		return true
	}

	if m, okB := parseDorisVarcharLength(canonBefore); okB {
		if n, okA := parseDorisVarcharLength(canonAfter); okA {
			return n >= m
		}
		return canonAfter == "STRING"
	}

	if p1, s1, okB := parseDorisDecimalParams(canonBefore); okB {
		if p2, s2, okA := parseDorisDecimalParams(canonAfter); okA {
			return p2 >= p1 && s1 == s2
		}
		return p1 == 38 && s1 == 0 && canonAfter == "LARGEINT"
	}

	switch canonBefore {
	case "TINYINT":
		return canonAfter == "SMALLINT" || canonAfter == "INT" || canonAfter == "BIGINT" || canonAfter == "LARGEINT" || canonAfter == "DECIMAL(38, 0)"
	case "SMALLINT":
		return canonAfter == "INT" || canonAfter == "BIGINT" || canonAfter == "LARGEINT" || canonAfter == "DECIMAL(38, 0)"
	case "INT":
		return canonAfter == "BIGINT" || canonAfter == "LARGEINT" || canonAfter == "DECIMAL(38, 0)"
	case "BIGINT":
		return canonAfter == "LARGEINT" || canonAfter == "DECIMAL(38, 0)"
	case "FLOAT":
		return canonAfter == "DOUBLE"
	case "DATE":
		_, okA := parseDorisDatetimePrecision(at)
		return okA
	default:
		return false
	}
}

// parseDorisDatetimePrecision extracts precision P (0 <= P <= 6) from "DATETIME", "DATETIMEV2",
// "DATETIME(P)", or "DATETIMEV2(P)". Bare "DATETIME" or "DATETIMEV2" has precision 0.
func parseDorisDatetimePrecision(upperType string) (int, bool) {
	switch upperType {
	case "DATETIME", "DATETIMEV2":
		return 0, true
	}
	var inner string
	switch {
	case strings.HasPrefix(upperType, "DATETIME(") && strings.HasSuffix(upperType, ")"):
		inner = strings.TrimSuffix(strings.TrimPrefix(upperType, "DATETIME("), ")")
	case strings.HasPrefix(upperType, "DATETIMEV2(") && strings.HasSuffix(upperType, ")"):
		inner = strings.TrimSuffix(strings.TrimPrefix(upperType, "DATETIMEV2("), ")")
	default:
		return 0, false
	}
	p, err := strconv.Atoi(strings.TrimSpace(inner))
	if err != nil || p < 0 || p > 6 {
		return 0, false
	}
	return p, true
}

// parseDorisDecimalParams extracts precision P and scale S from "DECIMAL(P, S)" or "DECIMALV3(P, S)".
func parseDorisDecimalParams(upperType string) (int, int, bool) {
	var inner string
	switch {
	case strings.HasPrefix(upperType, "DECIMAL(") && strings.HasSuffix(upperType, ")"):
		inner = strings.TrimSuffix(strings.TrimPrefix(upperType, "DECIMAL("), ")")
	case strings.HasPrefix(upperType, "DECIMALV3(") && strings.HasSuffix(upperType, ")"):
		inner = strings.TrimSuffix(strings.TrimPrefix(upperType, "DECIMALV3("), ")")
	default:
		return 0, 0, false
	}
	parts := strings.Split(inner, ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	p, errP := strconv.Atoi(strings.TrimSpace(parts[0]))
	s, errS := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errP != nil || errS != nil || p <= 0 || s < 0 || s > p {
		return 0, 0, false
	}
	return p, s, true
}

// parseDorisVarcharLength extracts the positive integer length N from "VARCHAR(N)".
func parseDorisVarcharLength(upperType string) (int, bool) {
	if !strings.HasPrefix(upperType, "VARCHAR(") || !strings.HasSuffix(upperType, ")") {
		return 0, false
	}
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(upperType, "VARCHAR("), ")"))
	if inner == "" {
		return 0, false
	}
	n, err := strconv.Atoi(inner)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// isDorisNonScalarColumnType reports whether dorisType is a complex or semi-structured
// Doris column type (ARRAY, MAP, STRUCT, JSON, JSONB, VARIANT) exempt from scalar default rules.
func isDorisNonScalarColumnType(dorisType string) bool {
	dt := strings.ToUpper(strings.TrimSpace(dorisType))
	switch dt {
	case "JSON", "JSONB", "VARIANT":
		return true
	}
	return strings.HasPrefix(dt, "ARRAY<") ||
		strings.HasPrefix(dt, "MAP<") ||
		strings.HasPrefix(dt, "STRUCT<")
}

// effectiveDorisUniqueKeys resolves the deduplicated UNIQUE KEY column list for t.
func effectiveDorisUniqueKeys(t DorisTableDescriptor) []string {
	if len(t.UniqueKeyColumns) > 0 {
		return dedupDorisColumnList(t.UniqueKeyColumns)
	}
	var uks []string
	for _, c := range t.Columns {
		if c.IsUniqueKey {
			uks = append(uks, c.ColumnName)
		}
	}
	return dedupDorisColumnList(uks)
}

// effectiveDorisDuplicateKeys resolves the deduplicated DUPLICATE KEY column list for t.
func effectiveDorisDuplicateKeys(t DorisTableDescriptor) []string {
	if len(t.DuplicateKeyColumns) > 0 {
		return dedupDorisColumnList(t.DuplicateKeyColumns)
	}
	if len(effectiveDorisUniqueKeys(t)) == 0 && len(t.Columns) > 0 && t.Columns[0].ColumnName != "" {
		return []string{t.Columns[0].ColumnName}
	}
	return nil
}

// effectiveDorisDistributionCols resolves the hash distribution column list for t.
func effectiveDorisDistributionCols(t DorisTableDescriptor) []string {
	if len(t.DistributionColumns) > 0 {
		return dedupDorisColumnList(t.DistributionColumns)
	}
	if s := strings.TrimSpace(t.DistributedByColumn); s != "" {
		return []string{s}
	}
	if uks := effectiveDorisUniqueKeys(t); len(uks) > 0 {
		if len(uks) > 1 && uks[0] == "tenant_id" {
			return []string{uks[1]}
		}
		return []string{uks[0]}
	}
	if dks := effectiveDorisDuplicateKeys(t); len(dks) > 0 {
		return []string{dks[0]}
	}
	return nil
}

// effectiveDorisSequenceCol resolves the sequence column name for t.
func effectiveDorisSequenceCol(t DorisTableDescriptor) string {
	if s := strings.TrimSpace(t.SequenceCol); s != "" {
		return s
	}
	if s := strings.TrimSpace(t.SequenceColumn); s != "" {
		return s
	}
	for _, c := range t.Columns {
		if c.IsSequenceCol {
			return c.ColumnName
		}
	}
	return ""
}

// dorisStringSlicesEqual reports whether a and b have identical elements in the same order.
func dorisStringSlicesEqual(a, b []string) bool {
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

// isPureIcebergDescriptor reports whether t was parsed from an Iceberg-only HCL
// block (having IcebergCatalog set and no Doris-specific key, distribution,
// sequence, or colocate clauses).
func isPureIcebergDescriptor(t DorisTableDescriptor) bool {
	if len(t.UniqueKeyColumns) > 0 || len(t.DuplicateKeyColumns) > 0 {
		return false
	}
	for _, c := range t.Columns {
		if c.IsUniqueKey || c.IsSequenceCol {
			return false
		}
	}
	if strings.TrimSpace(t.DistributedByColumn) != "" || len(t.DistributionColumns) > 0 {
		return false
	}
	if strings.TrimSpace(t.SequenceCol) != "" || strings.TrimSpace(t.SequenceColumn) != "" {
		return false
	}
	if strings.TrimSpace(t.ColocateGroup) != "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(t.SyncTier), "ICEBERG_ONLY") {
		return len(t.Columns) > 0
	}
	if strings.TrimSpace(t.SyncTier) != "" {
		return false
	}
	return strings.TrimSpace(t.IcebergCatalog) != "" && len(t.Columns) > 0
}

func toPureIcebergDescriptor(t DorisTableDescriptor) DorisTableDescriptor {
	t.SyncTier = "ICEBERG_ONLY"
	t.UniqueKeyColumns = nil
	t.DuplicateKeyColumns = nil
	t.DistributedByColumn = ""
	t.DistributionColumns = nil
	t.SequenceCol = ""
	t.SequenceColumn = ""
	t.ColocateGroup = ""
	if len(t.Columns) > 0 {
		cols := make([]DorisColumnDescriptor, len(t.Columns))
		copy(cols, t.Columns)
		for i := range cols {
			cols[i].IsUniqueKey = false
			cols[i].IsSequenceCol = false
		}
		t.Columns = cols
	}
	return t
}

// effectiveIcebergPartitionSpec resolves the normalized partition spec for an Iceberg table.
func effectiveIcebergPartitionSpec(t DorisTableDescriptor) string {
	if spec := strings.TrimSpace(t.IcebergPartitionSpec); spec != "" {
		parts := strings.Split(spec, ",")
		var norm []string
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				norm = append(norm, s)
			}
		}
		return strings.Join(norm, ", ")
	}
	return strings.Join(effectiveDorisPartitionCols(t), ", ")
}

// hasDorisTargetTable reports whether t materializes a physical table in
// Apache Doris or StarRocks (as opposed to living exclusively in Iceberg).
func hasDorisTargetTable(t DorisTableDescriptor) bool {
	if t.SyncTier == "ICEBERG_ONLY" {
		return false
	}
	uks := effectiveDorisUniqueKeys(t)
	dks := dedupDorisColumnList(t.DuplicateKeyColumns)
	if t.DatabaseScope == "GLOBAL_TERMINOLOGY" && t.SyncTier == "RELEASE_PARTITIONED" && len(uks) == 0 && len(dks) == 0 {
		return false
	}
	return true
}

// hasIcebergTargetTable reports whether t materializes a physical table in
// the Apache Iceberg catalog (as opposed to INTERNAL_ONLY tables).
func hasIcebergTargetTable(t DorisTableDescriptor) bool {
	return t.SyncTier != "INTERNAL_ONLY"
}

// effectiveDorisPartitionCols resolves the deduplicated partition column list for t.
func effectiveDorisPartitionCols(t DorisTableDescriptor) []string {
	if len(t.PartitionByColumns) > 0 {
		return dedupDorisColumnList(t.PartitionByColumns)
	}
	var cols []string
	for _, c := range t.Columns {
		if c.IsPartitionKey {
			cols = append(cols, c.ColumnName)
		}
	}
	cols = dedupDorisColumnList(cols)
	if len(cols) == 0 && t.SyncTier == "MONTHLY_PARTITIONED" {
		for _, c := range t.Columns {
			if c.ColumnName == "event_month" {
				return []string{"event_month"}
			}
		}
	}
	if len(cols) == 0 && t.SyncTier == "RELEASE_PARTITIONED" {
		for _, c := range t.Columns {
			if c.ColumnName == "release_id" {
				return []string{"release_id"}
			}
		}
	}
	return cols
}

// effectiveDorisPhysicalPartitionCols resolves the physical Doris partition columns,
// omitting partitions on UNIQUE KEY tables when partition columns are not a subset of unique keys.
func effectiveDorisPhysicalPartitionCols(t DorisTableDescriptor) []string {
	parts := effectiveDorisPartitionCols(t)
	if !shouldEmitDorisPartitionBy(effectiveDorisUniqueKeys(t), parts) {
		return nil
	}
	return parts
}

// BuildDorisAlterTableSQL validates evolving this table descriptor (before) into after
// and renders deterministic Apache Doris 4.x ALTER TABLE statements (MODIFY COLUMN for
// safe type widenings followed by ADD COLUMN for newly added columns).
func (t DorisTableDescriptor) BuildDorisAlterTableSQL(after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	return BuildDorisAlterTableSQL(t, after, tenantSlug)
}

// BuildStarRocksAlterTableSQL validates evolving this table descriptor (before) into after
// and renders deterministic StarRocks 4.x ALTER TABLE statements.
func (t DorisTableDescriptor) BuildStarRocksAlterTableSQL(after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	return BuildStarRocksAlterTableSQL(t, after, tenantSlug)
}

// BuildIcebergAlterTableSQL validates evolving this table descriptor (before) into after
// and renders deterministic Apache Iceberg ALTER TABLE statements.
func (t DorisTableDescriptor) BuildIcebergAlterTableSQL(after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	return BuildIcebergAlterTableSQL(t, after, tenantSlug)
}

// BuildDorisAlterTableSQL validates evolving before into after and returns the ordered
// Apache Doris 4.x ALTER TABLE statements (MODIFY COLUMN for widened/changed columns,
// ADD COLUMN for new columns, dynamic-partition SET updates, and MODIFY COMMENT for
// table comment changes). Returns (nil, nil) when no changes are required or when
// the table is Iceberg-only in both before and after.
func BuildDorisAlterTableSQL(before, after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	if !validateDescriptorIdentifiers(before) || !validateDescriptorIdentifiers(after) {
		return nil, fmt.Errorf("invalid DorisTableDescriptor identifiers in BuildDorisAlterTableSQL")
	}
	if !dorisSameDorisPhysicalTable(before, after) {
		return nil, fmt.Errorf("cannot generate ALTER TABLE across different physical tables (%q vs %q)", before.TableName, after.TableName)
	}
	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildDorisAlterTableSQL", tenantSlug)
	}
	if err := ValidateDorisTableEvolution(before, after); err != nil {
		return nil, err
	}
	beforeHasDoris := hasDorisTargetTable(before)
	afterHasDoris := hasDorisTargetTable(after)
	if !beforeHasDoris && !afterHasDoris {
		return nil, nil
	}
	if beforeHasDoris != afterHasDoris {
		return nil, fmt.Errorf("cannot generate Doris ALTER TABLE across sync_tier target transition (%q -> %q) for table %q", before.SyncTier, after.SyncTier, after.TableName)
	}
	beforeParts := effectiveDorisPhysicalPartitionCols(before)
	afterParts := effectiveDorisPhysicalPartitionCols(after)
	if !dorisStringSlicesEqual(beforeParts, afterParts) {
		return nil, fmt.Errorf("cannot mutate partition_by_columns on existing table %q (before=%v, after=%v)", after.TableName, beforeParts, afterParts)
	}

	fullTableName := dorisQualifiedTableName(after, slug)
	beforeColByName := make(map[string]DorisColumnDescriptor, len(before.Columns))
	for _, bc := range before.Columns {
		beforeColByName[bc.ColumnName] = bc
	}

	var stmts []string
	// 1. Safe type widenings or nullability changes on existing columns (MODIFY COLUMN).
	for _, ac := range after.Columns {
		bc, existed := beforeColByName[ac.ColumnName]
		if !existed {
			continue
		}
		beforeType := resolveDorisAlterColumnType(bc)
		afterType := resolveDorisAlterColumnType(ac)
		if beforeType == "" || afterType == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		if beforeType != afterType || bc.Nullable != ac.Nullable || bc.Comment != ac.Comment {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s;", fullTableName, formatDorisAlterColumnClauseWithComment(ac, afterType, true, bc.Comment != "" && ac.Comment == "")))
		}
	}
	// 2. Newly added columns (ADD COLUMN).
	for _, ac := range after.Columns {
		if _, existed := beforeColByName[ac.ColumnName]; existed {
			continue
		}
		afterType := resolveDorisAlterColumnType(ac)
		if afterType == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;", fullTableName, formatDorisAlterColumnClause(ac, afterType, true)))
	}
	// 3. Dynamic-partition property updates (SET (...)).
	dynStmt, err := buildDorisDynamicPartitionAlterSQL(before, after, fullTableName, false)
	if err != nil {
		return nil, err
	}
	if dynStmt != "" {
		stmts = append(stmts, dynStmt)
	}
	// 3b. Online Doris table property updates (group_commit_interval_ms, light_schema_change false -> true).
	propStmt, err := buildDorisMutablePropertiesAlterSQL(before, after, fullTableName)
	if err != nil {
		return nil, err
	}
	if propStmt != "" {
		stmts = append(stmts, propStmt)
	}
	// 4. Table-level comment update (MODIFY COMMENT).
	if before.Comment != after.Comment {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s MODIFY COMMENT %s;", fullTableName, quoteDorisSQLComment(after.Comment)))
	}
	return stmts, nil
}

// BuildStarRocksAlterTableSQL validates evolving before into after and returns the ordered
// StarRocks 4.x ALTER TABLE statements (MODIFY COLUMN for widened/changed columns,
// ADD COLUMN for new columns, dynamic-partition SET updates, and COMMENT = for
// table comment changes). Returns (nil, nil) when no changes are required or when
// the table is Iceberg-only in both before and after.
func BuildStarRocksAlterTableSQL(before, after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	if !validateDescriptorIdentifiers(before) || !validateDescriptorIdentifiers(after) {
		return nil, fmt.Errorf("invalid DorisTableDescriptor identifiers in BuildStarRocksAlterTableSQL")
	}
	if !dorisSameDorisPhysicalTable(before, after) {
		return nil, fmt.Errorf("cannot generate ALTER TABLE across different physical tables (%q vs %q)", before.TableName, after.TableName)
	}
	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildStarRocksAlterTableSQL", tenantSlug)
	}
	if err := validateDorisTableEvolutionWithOptions(before, after, false); err != nil {
		return nil, err
	}
	beforeHasSR := hasDorisTargetTable(before)
	afterHasSR := hasDorisTargetTable(after)
	if !beforeHasSR && !afterHasSR {
		return nil, nil
	}
	if beforeHasSR != afterHasSR {
		return nil, fmt.Errorf("cannot generate StarRocks ALTER TABLE across sync_tier target transition (%q -> %q) for table %q", before.SyncTier, after.SyncTier, after.TableName)
	}
	beforeParts := effectiveDorisPhysicalPartitionCols(before)
	afterParts := effectiveDorisPhysicalPartitionCols(after)
	if !dorisStringSlicesEqual(beforeParts, afterParts) {
		return nil, fmt.Errorf("cannot mutate partition_by_columns on existing table %q (before=%v, after=%v)", after.TableName, beforeParts, afterParts)
	}

	fullTableName := dorisQualifiedTableName(after, slug)
	beforeColByName := make(map[string]DorisColumnDescriptor, len(before.Columns))
	for _, bc := range before.Columns {
		beforeColByName[bc.ColumnName] = bc
	}

	var stmts []string
	for _, ac := range after.Columns {
		bc, existed := beforeColByName[ac.ColumnName]
		if !existed {
			continue
		}
		beforeSR := dorisColumnStarRocksDDLType(bc.DorisType, bc.IcebergType)
		afterSR := dorisColumnStarRocksDDLType(ac.DorisType, ac.IcebergType)
		if beforeSR == "" || afterSR == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		if beforeSR == afterSR && bc.Nullable == ac.Nullable {
			if bc.Comment != ac.Comment {
				stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s COMMENT %s;", fullTableName, formatDorisDDLColumnIdent(ac.ColumnName), quoteDorisSQLComment(ac.Comment)))
			}
		} else {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s;", fullTableName, formatDorisAlterColumnClauseWithComment(ac, afterSR, true, bc.Comment != "" && ac.Comment == "")))
		}
	}
	for _, ac := range after.Columns {
		if _, existed := beforeColByName[ac.ColumnName]; existed {
			continue
		}
		afterSR := dorisColumnStarRocksDDLType(ac.DorisType, ac.IcebergType)
		if afterSR == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;", fullTableName, formatDorisAlterColumnClause(ac, afterSR, true)))
	}
	dynStmt, err := buildDorisDynamicPartitionAlterSQL(before, after, fullTableName, true)
	if err != nil {
		return nil, err
	}
	if dynStmt != "" {
		stmts = append(stmts, dynStmt)
	}
	if before.Comment != after.Comment {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s COMMENT = %s;", fullTableName, quoteDorisSQLComment(after.Comment)))
	}
	return stmts, nil
}

func effectiveDorisDynamicPartitionPrefix(t DorisTableDescriptor) string {
	if strings.TrimSpace(t.DynamicPartitionTimeUnit) == "" {
		return ""
	}
	p := strings.TrimSpace(t.DynamicPartitionPrefix)
	if p == "" {
		return "p"
	}
	return p
}

func validateDorisDynamicPartitionAlterLayout(after DorisTableDescriptor, useStarRocks bool) error {
	afterParts := effectiveDorisPhysicalPartitionCols(after)
	if len(afterParts) != 1 {
		return fmt.Errorf("dynamic partitioning on table %q requires exactly one physical range partition column (got %d)", after.TableName, len(afterParts))
	}
	partCol := afterParts[0]
	var colType string
	for _, c := range after.Columns {
		if c.ColumnName == partCol {
			if useStarRocks {
				colType = dorisColumnStarRocksDDLType(c.DorisType, c.IcebergType)
			} else {
				colType = resolveDorisAlterColumnType(c)
			}
			break
		}
	}
	if !isDorisDynamicPartitionColumnType(colType) {
		return fmt.Errorf("dynamic partitioning on table %q requires partition column %q to have a DATE or DATETIME type (got %q)", after.TableName, partCol, colType)
	}
	return nil
}

func buildDorisDynamicPartitionAlterSQL(before, after DorisTableDescriptor, fullTableName string, useStarRocks bool) (string, error) {
	beforeUnit := strings.ToUpper(strings.TrimSpace(before.DynamicPartitionTimeUnit))
	afterUnit := strings.ToUpper(strings.TrimSpace(after.DynamicPartitionTimeUnit))
	if beforeUnit == "" && afterUnit == "" {
		return "", nil
	}
	var props []string
	if beforeUnit == "" && afterUnit != "" {
		enableVal := "true"
		if after.DynamicPartitionDisabled {
			enableVal = "false"
		}
		props = append(props,
			fmt.Sprintf(`"dynamic_partition.enable" = %q`, enableVal),
			fmt.Sprintf(`"dynamic_partition.time_unit" = %q`, afterUnit),
		)
		if after.DynamicPartitionStart < 0 {
			props = append(props, fmt.Sprintf(`"dynamic_partition.start" = "%d"`, after.DynamicPartitionStart))
		}
		props = append(props,
			fmt.Sprintf(`"dynamic_partition.end" = "%d"`, after.DynamicPartitionEnd),
			fmt.Sprintf(`"dynamic_partition.prefix" = %q`, effectiveDorisDynamicPartitionPrefix(after)),
		)
		if after.DynamicPartitionCreateHistoryPartition != nil {
			props = append(props, fmt.Sprintf(`"dynamic_partition.create_history_partition" = "%t"`, *after.DynamicPartitionCreateHistoryPartition))
		}
		if after.DynamicPartitionHistoryPartitionNum > 0 {
			props = append(props, fmt.Sprintf(`"dynamic_partition.history_partition_num" = "%d"`, after.DynamicPartitionHistoryPartitionNum))
		}
	} else if beforeUnit != "" && afterUnit == "" {
		if !before.DynamicPartitionDisabled {
			props = append(props, `"dynamic_partition.enable" = "false"`)
		}
	} else {
		beforeEnabled := !before.DynamicPartitionDisabled
		afterEnabled := !after.DynamicPartitionDisabled
		if beforeEnabled != afterEnabled {
			props = append(props, fmt.Sprintf(`"dynamic_partition.enable" = "%t"`, afterEnabled))
		}
		if beforeUnit != afterUnit {
			props = append(props, fmt.Sprintf(`"dynamic_partition.time_unit" = %q`, afterUnit))
		}
		if before.DynamicPartitionStart != after.DynamicPartitionStart && after.DynamicPartitionStart < 0 {
			props = append(props, fmt.Sprintf(`"dynamic_partition.start" = "%d"`, after.DynamicPartitionStart))
		}
		if before.DynamicPartitionEnd != after.DynamicPartitionEnd {
			props = append(props, fmt.Sprintf(`"dynamic_partition.end" = "%d"`, after.DynamicPartitionEnd))
		}
		beforePrefix := effectiveDorisDynamicPartitionPrefix(before)
		afterPrefix := effectiveDorisDynamicPartitionPrefix(after)
		if beforePrefix != afterPrefix {
			props = append(props, fmt.Sprintf(`"dynamic_partition.prefix" = %q`, afterPrefix))
		}
		beforeCHP := before.DynamicPartitionCreateHistoryPartition != nil && *before.DynamicPartitionCreateHistoryPartition
		afterCHP := after.DynamicPartitionCreateHistoryPartition != nil && *after.DynamicPartitionCreateHistoryPartition
		if beforeCHP != afterCHP {
			props = append(props, fmt.Sprintf(`"dynamic_partition.create_history_partition" = "%t"`, afterCHP))
		}
		if before.DynamicPartitionHistoryPartitionNum != after.DynamicPartitionHistoryPartitionNum {
			if after.DynamicPartitionHistoryPartitionNum > 0 {
				props = append(props, fmt.Sprintf(`"dynamic_partition.history_partition_num" = "%d"`, after.DynamicPartitionHistoryPartitionNum))
			} else if afterCHP {
				props = append(props, `"dynamic_partition.history_partition_num" = "-1"`)
			}
		}
	}
	if len(props) == 0 {
		return "", nil
	}
	if afterUnit != "" {
		if err := validateDorisDynamicPartitionAlterLayout(after, useStarRocks); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("ALTER TABLE %s SET (%s);", fullTableName, strings.Join(props, ", ")), nil
}

func effectiveDorisGroupCommitIntervalMs(t DorisTableDescriptor) int32 {
	if t.DisableGroupCommit {
		return 0
	}
	if t.GroupCommitIntervalMs > 0 {
		return t.GroupCommitIntervalMs
	}
	if t.DatabaseScope == "TENANT" || t.DatabaseScope == "" {
		return 2000
	}
	return 0
}

func buildDorisMutablePropertiesAlterSQL(before, after DorisTableDescriptor, fullTableName string) (string, error) {
	var props []string
	beforeGC := effectiveDorisGroupCommitIntervalMs(before)
	afterGC := effectiveDorisGroupCommitIntervalMs(after)
	if beforeGC > 0 && afterGC == 0 {
		return "", fmt.Errorf("cannot reset group_commit_interval_ms from %d to cluster default (0) on table %q; specify an explicit positive value or reconcile in live Doris", beforeGC, after.TableName)
	}
	if beforeGC != afterGC && afterGC > 0 {
		props = append(props, fmt.Sprintf(`"group_commit_interval_ms" = "%d"`, afterGC))
	}
	if !effectiveDorisLightSchemaChange(before) && effectiveDorisLightSchemaChange(after) {
		props = append(props, `"light_schema_change" = "true"`)
	}
	if len(props) == 0 {
		return "", nil
	}
	return fmt.Sprintf("ALTER TABLE %s SET (%s);", fullTableName, strings.Join(props, ", ")), nil
}

// BuildIcebergAlterTableSQL validates evolving before into after and returns the ordered
// Apache Iceberg ALTER TABLE statements (MODIFY COLUMN for widened/changed columns,
// ADD COLUMN for new columns, and SET ("comment" = ...) for table comment changes).
// Returns (nil, nil) when no changes are required or when
// SyncTier == "INTERNAL_ONLY" in both before and after.
func BuildIcebergAlterTableSQL(before, after DorisTableDescriptor, tenantSlug string) ([]string, error) {
	if !validateDescriptorIdentifiers(before) || !validateDescriptorIdentifiers(after) {
		return nil, fmt.Errorf("invalid DorisTableDescriptor identifiers in BuildIcebergAlterTableSQL")
	}
	if dorisTableEvolutionIdentity(before) != dorisTableEvolutionIdentity(after) {
		return nil, fmt.Errorf("cannot generate ALTER TABLE across different physical tables (%q vs %q)", before.TableName, after.TableName)
	}
	slug, ok := sanitizeDorisTenantSlug(tenantSlug)
	if !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildIcebergAlterTableSQL", tenantSlug)
	}
	beforeHasIce := hasIcebergTargetTable(before)
	afterHasIce := hasIcebergTargetTable(after)
	if beforeHasIce != afterHasIce {
		return nil, fmt.Errorf("cannot generate Iceberg ALTER TABLE across sync_tier target transition (%q -> %q) for table %q", before.SyncTier, after.SyncTier, after.TableName)
	}
	afterForLint := after
	if isPureIcebergDescriptor(before) && afterHasIce {
		afterForLint = toPureIcebergDescriptor(after)
	}
	if err := ValidateDorisTableEvolution(before, afterForLint); err != nil {
		return nil, err
	}
	if !beforeHasIce && !afterHasIce {
		return nil, nil
	}
	beforeParts := effectiveDorisPartitionCols(before)
	afterParts := effectiveDorisPartitionCols(after)
	beforeSpec := effectiveIcebergPartitionSpec(before)
	afterSpec := effectiveIcebergPartitionSpec(after)
	if beforeSpec != afterSpec || (len(beforeParts) > 0 && len(afterParts) > 0 && !dorisStringSlicesEqual(beforeParts, afterParts)) {
		return nil, fmt.Errorf("cannot mutate partition_by_columns on existing Iceberg table %q (before=%q, after=%q)", after.TableName, beforeSpec, afterSpec)
	}

	fullTableName := icebergQualifiedTableName(after, slug)
	beforeColByName := make(map[string]DorisColumnDescriptor, len(before.Columns))
	for _, bc := range before.Columns {
		beforeColByName[bc.ColumnName] = bc
	}

	var stmts []string
	for _, ac := range after.Columns {
		bc, existed := beforeColByName[ac.ColumnName]
		if !existed {
			continue
		}
		beforeIce := dorisColumnIcebergDDLType(bc.DorisType, bc.IcebergType)
		afterIce := dorisColumnIcebergDDLType(ac.DorisType, ac.IcebergType)
		if beforeIce == "" || afterIce == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		if beforeIce != afterIce && !IsSafeIcebergTypeEvolution(beforeIce, afterIce) {
			return nil, DorisEvolutionViolation{
				Rule:       DORIS006_SAFE_TYPE_EVOLUTION,
				TableName:  after.TableName,
				ColumnName: ac.ColumnName,
				Message:    fmt.Sprintf("unsafe Iceberg type evolution on column %q from %q to %q", ac.ColumnName, beforeIce, afterIce),
			}
		}
		if beforeIce != afterIce || bc.Nullable != ac.Nullable || bc.Comment != ac.Comment {
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s;", fullTableName, formatDorisAlterColumnClauseWithComment(ac, afterIce, false, bc.Comment != "" && ac.Comment == "")))
		}
	}
	for _, ac := range after.Columns {
		if _, existed := beforeColByName[ac.ColumnName]; existed {
			continue
		}
		afterIce := dorisColumnIcebergDDLType(ac.DorisType, ac.IcebergType)
		if afterIce == "" {
			return nil, fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", ac.ColumnName, after.TableName)
		}
		if !ac.Nullable && !isDorisNonScalarColumnType(afterIce) {
			return nil, fmt.Errorf("cannot add NOT NULL scalar column %q to existing Iceberg table %q: Iceberg ALTER TABLE ADD COLUMN does not support initial DEFAULT values", ac.ColumnName, after.TableName)
		}
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;", fullTableName, formatDorisAlterColumnClause(ac, afterIce, false)))
	}
	if before.Comment != after.Comment {
		stmts = append(stmts, fmt.Sprintf(`ALTER TABLE %s SET ("comment" = %s);`, fullTableName, quoteDorisSQLComment(after.Comment)))
	}
	return stmts, nil
}

func indexDorisSchemaEvolutionTables(
	before, after []DorisTableDescriptor,
	caller string,
) (map[string]DorisTableDescriptor, map[string]DorisTableDescriptor, map[string]int, map[string]int, error) {
	beforeByKey := make(map[string]DorisTableDescriptor, len(before))
	beforeByScope := make(map[string]DorisTableDescriptor, len(before))
	beforeScopeCount := make(map[string]int, len(before))
	for _, t := range before {
		if !validateDescriptorIdentifiers(t) {
			return nil, nil, nil, nil, fmt.Errorf("invalid DorisTableDescriptor identifiers for table %q in %s", t.TableName, caller)
		}
		key := dorisTableEvolutionIdentity(t)
		if _, dup := beforeByKey[key]; dup {
			return nil, nil, nil, nil, fmt.Errorf("duplicate table identity for table %q in %s", t.TableName, caller)
		}
		beforeByKey[key] = t
		scopeKey := dorisScopeTableIdentity(t)
		beforeByScope[scopeKey] = t
		beforeScopeCount[scopeKey]++
	}
	afterSeenKey := make(map[string]bool, len(after))
	afterScopeCount := make(map[string]int, len(after))
	for _, t := range after {
		if !validateDescriptorIdentifiers(t) {
			return nil, nil, nil, nil, fmt.Errorf("invalid DorisTableDescriptor identifiers for table %q in %s", t.TableName, caller)
		}
		key := dorisTableEvolutionIdentity(t)
		if afterSeenKey[key] {
			return nil, nil, nil, nil, fmt.Errorf("duplicate table identity for table %q in %s", t.TableName, caller)
		}
		afterSeenKey[key] = true
		scopeKey := dorisScopeTableIdentity(t)
		afterScopeCount[scopeKey]++
	}
	return beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount, nil
}

// rejectDuplicateDorisTargetScope rejects two after descriptors that materialize
// Doris or StarRocks tables with the same database scope and table name. The
// CREATE TABLE name omits IcebergCatalog, so both would target one physical table.
func rejectDuplicateDorisTargetScope(after []DorisTableDescriptor, engine, caller string) error {
	seen := make(map[string]bool, len(after))
	for _, t := range after {
		if !hasDorisTargetTable(t) {
			continue
		}
		scopeKey := dorisScopeTableIdentity(t)
		if seen[scopeKey] {
			return fmt.Errorf("duplicate %s table name %q in scope in %s", engine, t.TableName, caller)
		}
		seen[scopeKey] = true
	}
	return nil
}

func validateDorisNewTableColumns(t DorisTableDescriptor, engine string) error {
	if len(t.Columns) == 0 {
		return fmt.Errorf("failed to build %s CREATE TABLE SQL for new table %q: no columns", engine, t.TableName)
	}
	for _, c := range t.Columns {
		if strings.TrimSpace(c.DorisType) == "" && strings.TrimSpace(c.IcebergType) == "" {
			return fmt.Errorf("column %q in table %q has empty DorisType and IcebergType", c.ColumnName, t.TableName)
		}
	}
	return nil
}

// hasAmbiguousDorisCatalogOmission reports whether beforeTbl could not be paired by
// matchBeforeDorisTable because an omitted IcebergCatalog shared its (DatabaseScope, TableName)
// with multiple descriptors.
func hasAmbiguousDorisCatalogOmission(
	beforeTbl DorisTableDescriptor,
	after []DorisTableDescriptor,
	beforeScopeCount, afterScopeCount map[string]int,
) bool {
	scopeKey := dorisScopeTableIdentity(beforeTbl)
	if scopeKey == "" || (beforeScopeCount[scopeKey] <= 1 && afterScopeCount[scopeKey] <= 1) {
		return false
	}
	for _, afterTbl := range after {
		if dorisSameDorisPhysicalTable(beforeTbl, afterTbl) {
			return true
		}
	}
	return false
}

// BuildDorisSchemaMigrationSQL validates evolving a slice of before table descriptors
// into after table descriptors and returns the ordered Apache Doris 4.x DDL statements:
// ALTER TABLE statements for evolved existing tables and CREATE TABLE IF NOT EXISTS
// statements for newly added tables. Rejects dropping existing Doris tables.
func BuildDorisSchemaMigrationSQL(before, after []DorisTableDescriptor, tenantSlug string, buckets int) ([]string, error) {
	if _, ok := sanitizeDorisTenantSlug(tenantSlug); !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildDorisSchemaMigrationSQL", tenantSlug)
	}
	beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount, err := indexDorisSchemaEvolutionTables(before, after, "BuildDorisSchemaMigrationSQL")
	if err != nil {
		return nil, err
	}
	if err := ValidateDorisSchemaEvolution(before, after); err != nil {
		return nil, err
	}
	if err := rejectDuplicateDorisTargetScope(after, "Doris", "BuildDorisSchemaMigrationSQL"); err != nil {
		return nil, err
	}
	matchedBeforeKeys := make(map[string]bool, len(before))
	var stmts []string
	for _, afterTbl := range after {
		if beforeTbl, matchedKey, ok := matchBeforeDorisTable(afterTbl, beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount); ok {
			matchedBeforeKeys[matchedKey] = true
			alterStmts, err := BuildDorisAlterTableSQL(beforeTbl, afterTbl, tenantSlug)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, alterStmts...)
			continue
		}
		if !hasDorisTargetTable(afterTbl) {
			continue
		}
		if err := validateDorisNewTableColumns(afterTbl, "Doris"); err != nil {
			return nil, err
		}
		createSQL := afterTbl.BuildDorisCreateTableSQL(tenantSlug, buckets)
		if createSQL == "" {
			return nil, fmt.Errorf("failed to build Doris CREATE TABLE SQL for new table %q", afterTbl.TableName)
		}
		stmts = append(stmts, createSQL)
	}
	for _, beforeTbl := range before {
		key := dorisTableEvolutionIdentity(beforeTbl)
		if !matchedBeforeKeys[key] && hasDorisTargetTable(beforeTbl) {
			if hasAmbiguousDorisCatalogOmission(beforeTbl, after, beforeScopeCount, afterScopeCount) {
				return nil, fmt.Errorf("ambiguous IcebergCatalog omission for Doris table %q in BuildDorisSchemaMigrationSQL", beforeTbl.TableName)
			}
			return nil, fmt.Errorf("dropping existing Doris table %q is forbidden in BuildDorisSchemaMigrationSQL", beforeTbl.TableName)
		}
	}
	return stmts, nil
}

// BuildStarRocksSchemaMigrationSQL validates evolving a slice of before table descriptors
// into after table descriptors and returns the ordered StarRocks 4.x DDL statements:
// ALTER TABLE statements for evolved existing tables and CREATE TABLE IF NOT EXISTS
// statements for newly added tables. Rejects dropping existing StarRocks tables.
func BuildStarRocksSchemaMigrationSQL(before, after []DorisTableDescriptor, tenantSlug string, buckets int) ([]string, error) {
	if _, ok := sanitizeDorisTenantSlug(tenantSlug); !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildStarRocksSchemaMigrationSQL", tenantSlug)
	}
	beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount, err := indexDorisSchemaEvolutionTables(before, after, "BuildStarRocksSchemaMigrationSQL")
	if err != nil {
		return nil, err
	}
	if err := validateDorisSchemaEvolutionWithOptions(before, after, false); err != nil {
		return nil, err
	}
	if err := rejectDuplicateDorisTargetScope(after, "StarRocks", "BuildStarRocksSchemaMigrationSQL"); err != nil {
		return nil, err
	}
	matchedBeforeKeys := make(map[string]bool, len(before))
	var stmts []string
	for _, afterTbl := range after {
		if beforeTbl, matchedKey, ok := matchBeforeDorisTable(afterTbl, beforeByKey, beforeByScope, beforeScopeCount, afterScopeCount); ok {
			matchedBeforeKeys[matchedKey] = true
			alterStmts, err := BuildStarRocksAlterTableSQL(beforeTbl, afterTbl, tenantSlug)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, alterStmts...)
			continue
		}
		if !hasDorisTargetTable(afterTbl) {
			continue
		}
		if err := validateDorisNewTableColumns(afterTbl, "StarRocks"); err != nil {
			return nil, err
		}
		createSQL := afterTbl.BuildStarRocksCreateTableSQL(tenantSlug, buckets)
		if createSQL == "" {
			return nil, fmt.Errorf("failed to build StarRocks CREATE TABLE SQL for new table %q", afterTbl.TableName)
		}
		stmts = append(stmts, createSQL)
	}
	for _, beforeTbl := range before {
		key := dorisTableEvolutionIdentity(beforeTbl)
		if !matchedBeforeKeys[key] && hasDorisTargetTable(beforeTbl) {
			if hasAmbiguousDorisCatalogOmission(beforeTbl, after, beforeScopeCount, afterScopeCount) {
				return nil, fmt.Errorf("ambiguous IcebergCatalog omission for StarRocks table %q in BuildStarRocksSchemaMigrationSQL", beforeTbl.TableName)
			}
			return nil, fmt.Errorf("dropping existing StarRocks table %q is forbidden in BuildStarRocksSchemaMigrationSQL", beforeTbl.TableName)
		}
	}
	return stmts, nil
}

// BuildIcebergSchemaMigrationSQL validates evolving a slice of before table descriptors
// into after table descriptors and returns the ordered Apache Iceberg DDL statements:
// ALTER TABLE statements for evolved existing tables and CREATE TABLE IF NOT EXISTS
// statements for newly added tables. Rejects dropping existing Iceberg tables.
func BuildIcebergSchemaMigrationSQL(before, after []DorisTableDescriptor, tenantSlug string) ([]string, error) {
	if _, ok := sanitizeDorisTenantSlug(tenantSlug); !ok {
		return nil, fmt.Errorf("invalid tenantSlug %q in BuildIcebergSchemaMigrationSQL", tenantSlug)
	}
	beforeByKey, _, _, _, err := indexDorisSchemaEvolutionTables(before, after, "BuildIcebergSchemaMigrationSQL")
	if err != nil {
		return nil, err
	}
	afterForLint := make([]DorisTableDescriptor, len(after))
	for i, afterTbl := range after {
		key := dorisTableEvolutionIdentity(afterTbl)
		if beforeTbl, ok := beforeByKey[key]; ok && isPureIcebergDescriptor(beforeTbl) && hasIcebergTargetTable(afterTbl) {
			afterForLint[i] = toPureIcebergDescriptor(afterTbl)
		} else {
			afterForLint[i] = afterTbl
		}
	}
	if err := ValidateDorisSchemaEvolution(before, afterForLint); err != nil {
		return nil, err
	}
	matchedBeforeKeys := make(map[string]bool, len(before))
	var stmts []string
	for _, afterTbl := range after {
		key := dorisTableEvolutionIdentity(afterTbl)
		if beforeTbl, ok := beforeByKey[key]; ok {
			matchedBeforeKeys[key] = true
			alterStmts, err := BuildIcebergAlterTableSQL(beforeTbl, afterTbl, tenantSlug)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, alterStmts...)
			continue
		}
		if !hasIcebergTargetTable(afterTbl) {
			continue
		}
		if err := validateDorisNewTableColumns(afterTbl, "Iceberg"); err != nil {
			return nil, err
		}
		createSQL := afterTbl.BuildIcebergCreateTableSQL(tenantSlug)
		if createSQL == "" {
			return nil, fmt.Errorf("failed to build Iceberg CREATE TABLE SQL for new table %q", afterTbl.TableName)
		}
		stmts = append(stmts, createSQL)
	}
	for _, beforeTbl := range before {
		key := dorisTableEvolutionIdentity(beforeTbl)
		if !matchedBeforeKeys[key] && hasIcebergTargetTable(beforeTbl) {
			return nil, fmt.Errorf("dropping existing Iceberg table %q is forbidden in BuildIcebergSchemaMigrationSQL", beforeTbl.TableName)
		}
	}
	return stmts, nil
}

func resolveDorisAlterColumnType(c DorisColumnDescriptor) string {
	dt := strings.ToUpper(strings.TrimSpace(c.DorisType))
	if dt != "" {
		return dt
	}
	return dorisColumnIcebergDDLType(c.DorisType, c.IcebergType)
}

func dorisQualifiedTableName(t DorisTableDescriptor, slug string) string {
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		return "internal.terminology." + t.TableName
	case "GLOBAL_TERMINOLOGY_RAG":
		return "internal.terminology_rag." + t.TableName
	case "GLOBAL_TELEMETRY":
		return "internal.telemetry." + t.TableName
	case "GLOBAL_PLATFORM":
		return "internal." + formatDorisDDLColumnIdent(strings.TrimSpace(t.DatabaseName)) + "." + t.TableName
	default:
		return "internal.tenant_" + slug + "." + t.TableName
	}
}

func icebergQualifiedTableName(t DorisTableDescriptor, slug string) string {
	catalog := strings.TrimSpace(t.IcebergCatalog)
	if catalog == "" {
		catalog = "iceberg"
	}
	switch t.DatabaseScope {
	case "GLOBAL_TERMINOLOGY":
		return catalog + ".terminology." + t.TableName
	case "GLOBAL_TELEMETRY":
		return catalog + ".telemetry." + t.TableName
	case "GLOBAL_TERMINOLOGY_RAG":
		return catalog + ".terminology_rag." + t.TableName
	case "GLOBAL_PLATFORM":
		return catalog + "." + formatDorisDDLColumnIdent(strings.TrimSpace(t.DatabaseName)) + "." + t.TableName
	default:
		return catalog + ".tenant_" + slug + "." + t.TableName
	}
}

func formatDorisAlterColumnClause(c DorisColumnDescriptor, colType string, includeDefaults bool) string {
	return formatDorisAlterColumnClauseWithComment(c, colType, includeDefaults, false)
}

func formatDorisAlterColumnClauseWithComment(c DorisColumnDescriptor, colType string, includeDefaults, clearComment bool) string {
	colIdent := formatDorisDDLColumnIdent(c.ColumnName)
	clause := fmt.Sprintf("%s %s", colIdent, colType)
	if !c.Nullable {
		clause += " NOT NULL"
		if includeDefaults {
			cWithType := c
			cWithType.DorisType = colType
			if defVal, hasDef := resolveDorisColumnDefaultValue(cWithType); hasDef {
				clause += fmt.Sprintf(" DEFAULT %q", defVal)
			}
		}
	} else if includeDefaults && c.DefaultValue != "" {
		clause += fmt.Sprintf(" DEFAULT %q", c.DefaultValue)
	}
	if c.Comment != "" {
		clause += " COMMENT " + quoteDorisSQLComment(c.Comment)
	} else if clearComment {
		clause += ` COMMENT ""`
	}
	return clause
}
