# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **LLM Tool JSON Schema preset (`jsonschema_preset=llm-tool`) and Go tool-schema emitter (`jsonschema_go_embed=true`)**:
  - Extracted `repeated.items` (`ValidateConstraints.Items`), `(buf.validate.field).cel` / `(buf.validate.message).cel` rule messages, and `(buf.validate.oneof).required` + oneof variant comments into the IR.
  - Added `jsonschema_preset=llm-tool` (`snake_case`, `enum_style=proto` without `*_UNSPECIFIED`, `infer_required=true`, `inline_refs=true`, `additional_properties=false`, `exclude_output_only=true`, `int64=string`, honest `google.type.Date` object, no `$schema`), plus individual flags `jsonschema_infer_required`, `jsonschema_omit_unspecified_enums`, `jsonschema_inline_refs`, `jsonschema_exclude_types`, and `jsonschema_go_embed`.
  - Added zero-value `required` inference via `protovalidate.Validate(dynamicpb.NewMessage(desc))` and cycle-safe recursive schema inlining (standalone and embedded message schemas omit `$defs`/`$ref`).
  - Added Go embed emitter (`*_toolschema.pb.go` + `toolschema_catalog.pb.go`) exporting deterministic `ToolSchema_<Msg>() json.RawMessage`, `LookupToolSchema(fullName string) (json.RawMessage, bool)`, and `ToolSchemas() map[string]json.RawMessage` with zero `init()` side effects.

### Fixed

- **JSON Schema `IGNORE_IF_ZERO_VALUE` (`IgnoreEmpty`)**: Preserve value bounds (`minLength`, `maxLength`, `pattern`, `format`, `minimum`, `maximum`, `enum` minus `""`, etc.) on optional bounded fields while keeping them omitted from `required`.

### Added

- **PostgreSQL SQL DDL (`_postgres.sql`), Atlas HCL (`_postgres.hcl`), and `PG001`–`PG007` schema evolution linter**:
  - Added `BuildPostgresCreateTableSQL`, `BuildPostgresAtlasHCL`, `ParsePostgresAtlasHCL`, `BuildPostgresAlterTableSQL`, `BuildPostgresSchemaMigrationSQL`, `LintPostgresTableEvolution`, and `ValidatePostgresSchemaEvolution` using strict relational PostgreSQL types (`VARCHAR(n)`, `TEXT`, `BOOLEAN`, `SMALLINT`, `INTEGER`, `BIGINT`, `NUMERIC(p, s)`, `REAL`, `DOUBLE PRECISION`, `BYTEA`, `DATE`, `TIMESTAMPTZ`, `VECTOR(dim)`, and 1D arrays `T[]`) while forbidding `JSON`, `JSONB`, and `VARIANT`.
  - Added `(proto2type.field).column.postgres_type` (`field 11`) for explicit PostgreSQL column type overrides.
  - Added `_search_index.sql` (`search_index_ddl`), `_search_index.hcl` (`search_index_hcl`), and `PostgresSearchIndexTables()` for `fhir_search_parameter_*` tables (`string`, `token`, `date`, `reference`, `quantity`, `number`, `uri`).
  - Flattened `(proto2type.field).inline = true` nested message fields into `<parent>_<child>` columns on Go and Rust `<Name>Postgres` structs and in PostgreSQL DDL/HCL.
- **Composable `postgres_mode` and `doris_mode` options**:
  - Both `postgres_mode` and `doris_mode` now accept `+`- or `,`-separated target combinations (e.g. `postgres_mode=types+hcl`, `ddl+hcl`, `search_index+ddl+hcl`, `all`; `doris_mode=go+hcl`, `ddl+hcl`, `go+starrocks_hcl`).
  - Automatically skips domain file emission in schema-only modes (`ddl`, `hcl`, `search_index*`) so separate `protoc` invocations do not collide on `.type.go` / `.type.rs`.

### Fixed

- **Rust PostgreSQL backend (`rust_postgres.go`)**:
  - Removed all `sqlx::types::Json` (`JSONB`) wrappers in favor of native PostgreSQL 1D arrays (`Vec<T>`) for repeated scalars, enums, timestamps, durations, and `FieldMask`, flattened columns for `inline` nested messages, and `String` / `Option<String>` (`TEXT`) for dynamic WKT/map shapes.
  - Fixed `into_domain()` overwriting `Timestamp`, `Duration`, `FieldMask`, and wrapper fields with `.map(|j| j.0)`.
  - Fixed enum conversions to use `<EnumTypeName>::from_i32(...)` from the IR instead of `try_from`, and removed unused `epoch_ms_to_datetime` / `InvalidTimestamp` helpers.
- **Doris / StarRocks / Iceberg HCL round-tripping & strict relational linting (`doris_hcl.go`, `doris_linter.go`)**:
  - Preserved table properties (`buckets`, `auto_buckets`, `enable_mow`, `colocate_with`, `file_cache_ttl_seconds`, `storage_vault_name`, `iceberg_catalog`, `iceberg_partition_spec`, `sequence_col`) and index blocks across `BuildDorisAtlasHCL`, `BuildIcebergAtlasHCL`, `BuildStarRocksAtlasHCL`, and `ParseDorisAtlasHCL`.
  - Forbade `JSON`, `JSONB`, and `VARIANT` in `DORIS006` (`IsSafeDorisTypeEvolution` and `LintDorisTableEvolution`).

## [0.11.0] - 2026-10-27

### Added

- **Doris 4.x, StarRocks 4.x & Iceberg `ALTER TABLE` and multi-table schema migration planners**:
  - Added `BuildDorisAlterTableSQL`, `BuildStarRocksAlterTableSQL`, and `BuildIcebergAlterTableSQL` (and receiver methods on `DorisTableDescriptor`) to validate `before` → `after` table descriptors and emit deterministic `MODIFY COLUMN` and `ADD COLUMN` migration statements (#229).
  - Added slice-level `BuildDorisSchemaMigrationSQL`, `BuildStarRocksSchemaMigrationSQL`, and `BuildIcebergSchemaMigrationSQL` to plan full multi-table schema migrations (`ALTER TABLE` for evolved tables and `CREATE TABLE IF NOT EXISTS` for newly added tables while rejecting dropped tables).
- **Emitted runtime schema evolution linter (`DORIS001` – `DORIS006`)**:
  - Generated `<name>_doris.type.go` files now export `LintDorisTableEvolution`, `ValidateDorisTableEvolution`, `LintDorisSchemaEvolution`, `ValidateDorisSchemaEvolution`, `IsSafeDorisTypeEvolution`, and `DorisTableDescriptor.LintEvolution` directly in the generated package without importing `generator` (#227).
- **Configurable HNSW vector dimension (`embedding_dimension`)**:
  - Added `(proto2type.message).table.embedding_dimension` (`field 14`) and `DorisTableDescriptor.EmbeddingDimension` for Doris `USING ANN` and StarRocks `USING VECTOR` HNSW indexes (#227).
- **Doris / StarRocks / Iceberg golden test suite**:
  - Added `testdata/proto/lakehouse.proto`, `testdata/proto/buf.gen.doris.yaml`, checked-in golden files under `testdata/golden/go/doris/`, and round-trip + schema evolution integration tests in `tests/integration/doris_golden_test.go` (#229).

### Fixed

- Emit `PARTITION BY RANGE(<cols>) ()` / `PARTITION BY LIST(<cols>) ()` in `BuildDorisCreateTableSQL` and `BuildStarRocksCreateTableSQL` when partition columns are configured (#229).
- Exclude `ARRAY<...>` columns from receiving invalid `USING BITMAP` indexes in StarRocks SQL DDL and Atlas HCL (#229).

## [0.10.1] - 2026-10-26

### Added

- **Aligned `IsSafeDorisTypeEvolution` LSC widening rules with `atlas-doris` (`DORIS006`)**:
  - Added support for `DATE`/`DATEV2` → `DATETIME`/`DATETIMEV2(p)`, `DATETIME(p1)` → `DATETIME(p2)` (`p2 >= p1`), `DECIMAL`/`DECIMALV3(p1, s)` → `DECIMAL`/`DECIMALV3(p2, s)` (`p2 >= p1`), `VARCHAR(m)` → `STRING`/`TEXT`, `TINYINT`/`SMALLINT`/`INT`/`BIGINT` → `LARGEINT`, and recursive `ARRAY<T1>` → `ARRAY<T2>` element widening (#226).

### Fixed

- Isolated `doris_mode=ddl`, `doris_mode=hcl`, and `doris_mode=both` from emitting `_starrocks.sql` and `_starrocks.hcl` artifacts unless `doris_mode=all` or a `starrocks*` mode is selected (#225).

## [0.10.0] - 2026-10-25

### Added

- **StarRocks 4.x SQL DDL & Atlas HCL codegen (`backend=starrocks` / `doris_mode=starrocks*`)**:
  - Added `BuildStarRocksCreateTableSQL` and `BuildStarRocksAtlasHCL` with `PRIMARY KEY` + persistent index, `GIN("parser" = "english")`, `NGRAMBF`, `VECTOR` HNSW indexes, and shared-nothing / shared-data `storage_volume` + `datacache.enable` properties (#224).
- **Atlas HCL emitter & parser (`doris_mode=hcl`, `ParseDorisAtlasHCL`)**:
  - Added `BuildDorisAtlasHCL`, `BuildIcebergAtlasHCL`, and `ParseDorisAtlasHCL` for round-trip inspection and schema evolution linting (#221, #222, #223).

## [0.9.0] - 2026-10-23

### Added

- **Apache Doris 4.x & Apache Iceberg Lakehouse backend (`backend=doris`)**:
  - Generates Go `*Doris` storage structs with `db:""` and `doris:""` tags, `TableName()`, `Columns()`, `Values()`, `ScanRow()`, `ToProto()`/`FromProto()`, `Scan<Name>Proto()`, `<Name>ProtoValues()`, `<Name>DorisTable()`, `BuildDorisCreateTableSQL`, and `BuildIcebergCreateTableSQL` helpers (#216, #217, #218).
  - Supports `doris_mode=go` (default), `doris_mode=ddl` (`<prefix>_doris.sql` and `<prefix>_iceberg.sql`), and `doris_mode=both`.
  - Added `(proto2type.message).table` (`TableOptions`) and `(proto2type.field).column` (`ColumnOptions`) proto extensions, plus wire-compatible decoding for `azra.common.v1.table_meta` (`50201`) and `column_meta` (`50200`).
  - Supports `google.type.Date` (`YYYY-MM-DD`), enum prefix stripping (`strip_enum_prefix`), real `proto3` `oneof` variants, and multi-level `inline_nested` message flattening with collision-free Go field naming.
- **PostgreSQL FHIR search index extraction generator (`backend=postgres,postgres_mode=search_index`)**:
  - Generates HAPI-style FHIR SearchParameter index extraction code for PostgreSQL, supporting choice types, repeated `CodeableConcept` fields, and `Period` date ranges (#210, #212).
- **Multi-language service/RPC interface generation**: Added service and RPC interface generation across supported language backends (#196, #197, #198).
- **Rust PostgreSQL storage backend**: Added `backend=postgres` support for Rust (#195).
- **Python cross-file imports**: Added cross-file Python imports for referenced protobuf message and enum types (#194).

## [0.8.3] - 2026-08-27

### Added

- **Go: `NewXxx()` constructors for required fields**: Messages with `REQUIRED` fields now generate constructor functions (e.g. `NewUser(email, displayName string) *User`). OUTPUT_ONLY fields are excluded. Enabled by default, opt-out via `go_constructor=false`. (#96, #180)
- **IR: `ProtoNumber` on `DomainField`**: Proto field number is now available in the IR for stable ordering.

### Fixed

- **Go constructor: keyword safety**: Parameter names that collide with Go keywords (e.g. `type`) are sanitized with a trailing underscore. (#180)
- **Rust SQLite integration test**: Added `handle` column to test schema after the IgnoreEmpty test field was added in v0.8.2. (#180)
- **IgnoreEmpty parity (all backends)**: Constraints (length, pattern, regex, format) are now correctly enforced only when values are non-empty across Go, TypeScript, Kotlin, Rust, and Python. (#179)
- **Python: `@field_validator` for IgnoreEmpty**: Pydantic `Field()` constraints are skipped in favor of a `@field_validator` that checks only when non-empty. (#179)

## [0.8.2] - 2026-08-27

### Added

- **Go API Server example**: Standalone `examples/go-api-server/` with HTTP server, SQLite, and before/after README showing proto2type domain types in action. (#176)
- **TypeScript frontend example**: React + Zod form sharing the same `user.proto` as the Go server — the cross-language story. (#177)
- **README examples table**: Links to both examples from the main README.
- **Kotlin: `DefinedOnly` enum validation**: `EnumAsString` fields now validate against known enum constants. Typed enum fields are guaranteed by Kotlin's type system. (#179)
- **Kotlin: `IgnoreEmpty` support**: Fields with `ignore = IGNORE_IF_ZERO_VALUE` skip constraint checks on zero values (`""`, `0`, `0L`, `0.0f`, `false`). (#179)
- **Rust: `DefinedOnly` enum validation**: `EnumAsString` fields get custom validator checking defined constants. Typed enums are guaranteed by Rust's closed enum. (#179)
- **Rust: `IgnoreEmpty` support**: Routes format/range checks to custom validation with zero-value guard when `ignore = IGNORE_IF_ZERO_VALUE`. (#179)
- **CI: TS example typecheck**: `tsc --noEmit` step for `examples/ts-frontend`. (#178)

### Fixed

- **TS/Zod: format checks now skip empty strings**: `email`, `uri`, `uuid`, `hostname`, `ip` validations now use `.refine(v => v === "" || ...)` instead of native Zod methods, matching Go/Kotlin proto3 zero-value semantics. Migration: add `min_len: 1` if you relied on empty string rejection. (#178)

### Changed

- **TS example: Known Limitations removed**: The email IgnoreEmpty drift is fixed, so the section is no longer needed. (#178)

## [0.8.1] - 2026-08-24

### Added

- **Go native: `DefinedOnly` enum validation**: Fields with `(buf.validate.field).enum.defined_only = true` now emit a `switch` on valid enum numbers (or string names for `enum_as_string`), rejecting unknown values. De-duplicates values for `allow_alias` enums. (#171)
- **Go native: `IgnoreEmpty` support**: Fields with `ignore = IGNORE_IF_ZERO_VALUE` skip constraint checks when the field has its zero value (`""`, `0`, `nil`, empty slice/map). Handles `EnumAsString` fields correctly. (#171)
- **Go native: oneof variant constraints**: Constrained oneof variant fields (email, min/max length, pattern, prefix/suffix, etc.) are now validated when the variant is set. Message-valued variants always call `.Validate()` for nested validation. (#171)
- **Rust docs**: Standalone `docs/rust.md` reference covering serde, validator, buffa, and SQLite backends. (#170)
- **CHANGELOG**: Added for v0.8.0 and v0.7.2. (#170)
- **README cross-links**: Language Docs table linking all 5 standalone guides. (#170)
- **Rust integration tests**: 13 tests in `tests/rust-integration/tests/validate.rs`. (#170)

### Fixed

- **Go native: imported enum DefinedOnly**: Emits a generated comment instead of silently skipping when the enum definition is in an imported file. (#171)

## [0.8.0] - 2026-08-24

### Added

- **Go `validate=native`**: Pure Go constraint checks in `Validate() error` with zero external dependencies. Supports string (length, pattern, email, uuid, uri, hostname, ip, prefix, suffix, contains), numeric bounds, temporal bounds via `time.Parse(RFC3339Nano)`, repeated (min/max items, unique), const/in/not_in, nested message recursion, and required field nil checks. Hoists compiled `regexp.Regexp` as package-level vars. (#168)
- **Go native validation golden files**: `testdata/golden/go/gen_native/` with `buf.gen.go-native.yaml` template. 17 e2e tests covering email, display_name length, age bounds, roles items, phone pattern, nested address, zip regex, oneof exclusion, nil receiver, recursive categories. (#169)
- **Standalone documentation**: New `docs/go.md` (Go reference), `docs/python-pydantic.md` (Pydantic v2), `docs/kotlin.md` (kotlinx.serialization), `docs/rust.md` (Rust/serde/validator). (#168, #169, #170)

### Fixed

- **Go native: map field recursion**: Skip `IsMap` fields in nested validation — `map[K]V` types don't have `Validate()` methods. (#169)
- **Go native: pointer dereference**: Parenthesized dereference `(*x)` for correct method calls on optional fields. (#168)
- **Go native: pattern escaping**: Use `strconv.Quote` instead of raw backtick literals for patterns containing backticks. (#168)
- **Go native: IP validation**: Added IP regex + validation check (was opening guard block but emitting no check). (#168)
- **Go native: time.RFC3339Nano**: Qualified via `QualifiedGoIdent` and parse error properly handled. (#168)

### Changed

- Generator version bumped `0.7.1` → `0.8.0`.
- `lefthook.yml` golden-check now includes `buf.gen.go-native.yaml`.

## [0.7.2] - 2026-08-23

### Fixed

- **TS/Zod docs expansion**: WKT table expanded from 6 to 15 entries (ListValue, Empty, Any, all wrapper types). (#167)
- **TS/Zod docs**: Category recursive type now shows `| null` matching golden output. Struct WKT shows `_safeKey` usage. (#167)
- **Kotlin docs**: ProtoJSON compatibility notes for Duration/FieldMask/BytesValue. Ktor dependency block. Unsigned integer overflow bounds. (#168)
- **Python docs**: Escaped pipe characters in WKT table. Replaced `z.lazy()` reference with `model_rebuild()`. (#168)

## [0.7.1] - 2026-08-23

### Added
- **Timestamp range constraints** (Kotlin + Rust): `Gte`/`Gt`/`Lte`/`Lt` on `google.protobuf.Timestamp` fields now emit runtime validation checks. Kotlin uses `Instant.parse().compareTo()`, Rust uses `DateTime::parse_from_rfc3339()` for oneof variants. TypeScript already supported these.
- **Examples guide** (`examples/GUIDE.md`): Frontend-focused walkthrough for TypeScript + Zod validation with React Hook Form, Next.js API routes, and tRPC integration. Includes multi-language comparison and validation rules reference.
- **Rust import scanner**: `irScanRustImports` now scans oneof variants and map values for `Timestamp` kind, ensuring `chrono` imports are emitted correctly.
- **Rust struct-level custom validation**: Non-derive constraints (prefix, suffix, contains, const, in, not_in, timestamp range) now emit `#[validate(custom(function = "..."))]` attributes and standalone validation functions. Type-specific validators for string, numeric, and timestamp fields.
- **TS cross-file import filtering**: `collectTSImports` checks `generatedPaths` to skip imports for ungenerated proto files during partial `buf generate`.

### Fixed
- **CI: Language compile checks no longer skip**: Removed `needs: golden-test` dependency from Rust, Kotlin, TypeScript, Python, and Rust Integration checks. All 10 CI jobs now run in parallel.
- **TS: Const/In/NotIn error message quoting**: Pre-quoted string values (e.g. `"hello"`) no longer produce broken TypeScript syntax in `.refine()` error messages. Empty string constants render as `<empty string>`.
- **Security: `output_file` path traversal**: Added validation rejecting `..`, absolute Unix paths, and Windows absolute paths (`C:\`, UNC `\\`) in the `output_file` option.
- **Rust SQLite optional WKT conversions**: Explicit generic types for `row.get` with optional Timestamp/Duration fields.
- **Documentation sync**: Fixed React Hook Form example (`useForm<FormInput, unknown, User>`), expanded validation constraints table, updated Known Limitations.

## [0.7.0] - 2026-08-22

### Added
- **Option rename** for consistent `rust_*` prefix: `buffa_module` → `rust_buffa_module`, `buffa_oneof_prefix` → `rust_buffa_oneof_prefix`, `domain_module` → `rust_domain_module`.
- **MIGRATION.md**: Comprehensive migration guide for v0.6.x → v0.7.0 breaking changes.
- **Rust/Kotlin string constraints**: Prefix, Suffix, Contains, Const, In, NotIn validation for both backends.
- **Backend validation unit tests**: `rust_validate_test.go` and `kotlin_validate_test.go`.
- **README options documentation**: Expanded with Rust, TypeScript, Python option tables and validation strategies.

### Fixed
- **Security: Rust regex injection** — raw string delimiters with dynamic delimiter sizing.
- **Security: Expanded ReDoS detection** — adjacent unbounded quantifiers and overlapping character classes.
- **Security: Rust oneof scalar constraints** — previously silently ignored.
- **Performance: Kotlin regex hoisting** to file-level `private val` constants.
- **Performance: TS module-level constant deduplication** for oneof keys and prototype pollution checks.
- **Performance: O(V+E) recursive cycle detection** via precomputed DFS.
- **Correctness: WKT Duration bounds** — strip `s` suffix for Rust/Kotlin.
- **Correctness: TS constraint ordering** — native ZodString methods before `.refine()` calls.
- **Correctness: Unicode string length** — `[...v].length` (TS), `.codePointCount()` (Kotlin).
- **Correctness: RegExp `"u"` flag** on all generated TS patterns.

## [0.6.0] - 2026-07-04

### Added
- **Kotlin validation codegen** (`validate=true`): Native `validate(): List<String>` and `validateOrThrow()` extension functions generated from `buf.validate` constraints. Supports email, string length, numeric range, pattern regex, repeated min/max items, optional field null safety (`?.let`), and recursive nested message validation.
- **Rust validation codegen** (`validate=true`): `#[derive(Validate)]` with `#[validate(...)]` attributes from the `validator` crate. Supports email, length, range, pattern, nested, and required constraints.
- **`validate` option**: Changed from `bool` to `string` to support multiple validation strategies per language (e.g. `validator` vs `garde` for Rust). `validate=true` selects the default strategy per language. Added `ValidateEnabled()` helper method.

### Changed
- **All messages get `validate()`/`validateOrThrow()`** (Kotlin): When `validate=true`, even messages without direct constraints get empty validation functions, enabling safe recursive nested validation.

### Fixed
- **CI: `buf-setup-action` rate limiting**: Added `github_token` to prevent GitHub API rate limit errors during CI.
- **Rust CI: missing `lazy_static` + `regex` dependencies**: Added crate dependencies needed by generated pattern/UUID validation code.

## [0.5.0] - 2026-07-03

### Added

- **Python/Pydantic backend** (`lang=python`): Generate Pydantic BaseModel classes from proto definitions. Absorbs all functionality from the standalone `proto2pydantic` tool.
- **IR: `field_behavior` support**: `google.api.field_behavior` annotations are now extracted to the shared IR. Python backend uses them for `REQUIRED` and `OUTPUT_ONLY` semantics.
- **IR: `buf/validate` constraints**: `buf/validate` field rules are now extracted to the shared IR. Python backend maps them to Pydantic `Field()` kwargs.
- **Complete `buf/validate` rule coverage**: Added extraction for `uint64`, `sint32`, `sint64`, `fixed32`, `fixed64`, `sfixed32`, `sfixed64` bounds and `map` `min_pairs`/`max_pairs`.
- Python options: `base_class`, `alias_generator`, `enum_style`, `preset`, `description`, `strip_proto_suffix`.
- A2A preset (`python_preset=a2a`): Configures camelCase aliases and raw enum names for A2A/ProtoJSON compatibility.
- **Python runtime integration tests**: 17 tests validating generated Pydantic models at runtime via `uv run` — imports, serialization, constraints, enums, oneofs, datetime, bytes, keyword escaping.

### Fixed

- `buf/validate` constraint `gte: 0` no longer silently dropped (uses pointer semantics instead of `!= 0` check).
- Default enum style no longer references `_UNSPECIFIED` values that were skipped from the enum class.
- **`model_config` always emits `populate_by_name=True`**: Keyword-escaped fields (e.g. `type_` with `alias='type'`) can now be set by both field name and alias.
- **`ConfigDict` import conditional on usage**: Only imported when `model_config` is emitted (skipped for custom base classes).
- **Alias function helper extracted**: Deduplicates alias resolution between import and `model_config` emission, preventing drift.

## [0.4.2] - 2026-07-02

### Fixed

- **Buffa enum fields**: Generated converters now use `buffa::EnumValue::from()` and `.to_i32()` instead of bare `i32` casts, matching buffa's actual `EnumValue<E>` wrapper type.
- **Buffa message fields**: Generated converters now use `.as_option()` instead of `.as_ref()` for reading `MessageField<T>` values.
- **Buffa document_id fields**: Fields annotated with `document_id=true` are no longer skipped in buffa converters. This annotation only applies to storage backends (Firestore, SQLite).
- **Buffa optional message fields**: Domain→buffa conversion now uses `.as_ref()` which handles both `Option<T>` and `Option<Box<T>>` via auto-deref.
- **Buffa `google.protobuf.Struct`**: Added conversion support for Struct fields via serde roundtrip (`serde_json::Map` ↔ `buffa_types::google::protobuf::Struct`).

## [0.4.1] - 2026-07-02

### Added
- **Buffa `rust_domain_module` option**: Configurable Rust module path for domain type imports. When set, generates `use <rust_domain_module>::*;` instead of `use super::*;`, allowing generated buffa converters to be placed in any module without manual import patching.

## [0.4.0] - 2026-07-02

### Added
- **Kotlin backend** (`lang=kotlin`): Generates `@Serializable` data classes using `kotlinx.serialization` and `kotlinx.datetime`. Includes sealed class oneofs, enum classes with `@SerialName`, and full WKT support.
- **Intermediate Representation (IR)**: Shared type-walking layer used by Go, Rust, and Kotlin backends. Eliminates duplicated proto-walking logic.
- **Optional WKT support**: `optional google.protobuf.Timestamp` now generates `*time.Time` (Go), `Option<DateTime<Utc>>` (Rust), `Instant?` (Kotlin). Same for Duration and Enum.
- **complex.proto test suite**: Comprehensive test proto covering nested types, recursive messages, maps, WKTs, enums, and all edge cases.
- **Buffa `buffa_oneof_prefix` option**: Configurable module prefix for oneof submodules (`buffa_oneof_prefix=__buffa`) to match `connectrpc-build`'s `__buffa::oneof::` layout.
- **JSON-RPC flat-enum backend** (`backend=jsonrpc`): Generates flat Rust enums for proto oneofs, suitable for JSON-RPC wire format.

### Fixed
- SQLite `u64` overflow: Replaced `as i64`/`as u64` casts with `TryFrom` + `ConversionError::Overflow`
- Enum alias dedup: Proto enums with `allow_alias` no longer produce duplicate variant declarations
- Comment injection: Proto comments containing `*/` are sanitized to prevent code injection in generated block comments
- Optional enum Go converter: `ToProto`/`FromProto` now correctly handle pointer types for optional enums
- Firestore/Mongo `ToDomain`/`FromDomain`: Handle type mismatch between storage (non-pointer) and domain (pointer) for optional fields

## [0.3.0] - 2025-06-28

### Added

- **Rust language backend** with SQLite storage — generate domain structs and SQLite `Row` types from proto definitions
- **Rust enum generation** — `#[repr(i32)]` enums with `from_i32()`, `Display`, `Default`, `Serialize/Deserialize`
- **Oneof support** — tagged Rust enums (`#[serde(tag, content)]`), stored as JSON in SQLite
- **Well-Known Type mappings** — `Timestamp→DateTime<Utc>`, `Duration→i64` (ms), `Struct→Map`, `Value→serde_json::Value`, `ListValue→Vec<Value>`, `FieldMask→Vec<String>`, `Empty→()`
- **`TryFrom` impls** — `TryFrom<&Domain> for Row` (always), `TryFrom<Row> for Domain` (when no `document_id`)
- **`Default` derive** on all domain structs
- **`#[non_exhaustive]`** on all domain structs for forward compatibility
- **`PartialEq`** on all Row structs for test assertions
- **Version stamp** — `// proto2type v0.3.0` in all generated file headers
- **`ConversionError`** custom error type with `Json` and `InvalidTimestamp` variants
- **Keyword escaping** — `r#` prefix for most Rust keywords; `_` suffix for `self/super/crate/true/false`
- **`#[serde(default)]`** on `Vec` and `HashMap` fields
- **`into_domain(self)`** consuming conversion alongside borrowing `to_domain(&self)`
- **Security documentation** — `SECURITY.md` with trust model, code injection analysis, supply chain risks
- **`cargo audit`** in CI pipeline
- **`chrono`** pinned to `>=0.4.20` (RUSTSEC-2020-0159 mitigation)
- **Lefthook** hooks — pre-commit (gofmt, go-vet, golangci-lint) and pre-push (go test, golden file drift check)
- **Go integration tests** — 14 protoc-based tests exercising type resolution, enum gen, oneof detection, WKTs, import scanning, SQLite conversions via `buf build`
- **Rust integration tests** — 27 SQLite round-trip tests covering domain↔row, TryFrom, enum, oneof, nested `Option<Box<T>>`, unicode, binary blobs
- **CI jobs** — `golden-test-rust`, `rust-compile-check`, `rust-integration-test`

### Changed

- SQLite unsigned types (`u32/u64`) stored as `i64` with cast conversions
- `Duration` stored as `i64` milliseconds (not `chrono::Duration`) for serde compatibility
- `epoch_ms_to_datetime` returns `Result` instead of panicking
- Nested messages stored as `Option<String>` (JSON) in SQLite
- Error propagation uses `?` operator with `ConversionError` throughout

## [0.2.0] - 2025-06-27

### Added

- `enum_as_string` field option for per-field enum string serialization
- Repeated message fields use element-wise conversion in converters

## [0.1.0] - Initial Release

### Added

- Go language backend with Firestore and MongoDB storage
- Domain type generation from protobuf definitions
- Clone/Equal method generation
- FieldMask support
- Proto↔Domain converters
- Custom field options (`document_id`, `server_timestamp`, `skip`, `inline`, `name`)
