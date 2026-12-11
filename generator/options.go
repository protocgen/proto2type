package generator

import (
	"fmt"
	"strings"
)

// Options holds the plugin configuration parsed from command-line flags.
type Options struct {
	// Lang is the target language (go, python, kotlin, typescript).
	Lang string

	// Backend is the storage backend (firestore, mongo, dynamodb, datastore, spanner).
	// Empty string means no storage types are generated.
	Backend string

	// PostgresMode controls the Postgres backend behavior.
	// Supports single modes, shorthands, and '+'- or ','-separated composable tokens:
	//   "" or "types" | "tables" | "orm" | "go" | "rust" (default) — struct-per-message (<prefix>_postgres.type.go / .rs)
	//   "none"                     — disabled
	//   "ddl" | "sql"              — PostgreSQL SQL DDL (<prefix>_postgres.sql)
	//   "hcl" | "atlas"            — Atlas PostgreSQL HCL (<prefix>_postgres.hcl)
	//   "both"                     — language storage types + PostgreSQL SQL DDL
	//   "all"                      — language storage types + PostgreSQL SQL DDL + Atlas HCL
	//   "search_index"             — HAPI-style search index extraction functions (FHIR)
	//   "search_index_ddl"         — HAPI-style search index SQL DDL (<prefix>_search_index.sql)
	//   "search_index_hcl"         — HAPI-style search index Atlas HCL (<prefix>_search_index.hcl)
	//   composable examples: "ddl+hcl", "types+hcl", "search_index+ddl+hcl"
	PostgresMode string

	// PostgresSearchParams is the path to a FHIR SearchParameter JSON bundle.
	// Required when PostgresMode includes "search_index", "search_index_ddl", or "search_index_hcl".
	// e.g. "fhir/r4/search-parameters.json"
	PostgresSearchParams string

	// DorisMode controls the Doris/StarRocks/Iceberg lakehouse backend behavior.
	// Supports single modes, shorthands, and '+'- or ','-separated composable tokens:
	//   ""              (default) — Go storage structs + SQL row scanners
	//   "go" | "types"            — Go storage structs + SQL row scanners
	//   "ddl" | "sql"             — Doris & Iceberg SQL DDL (<prefix>_doris.sql, <prefix>_iceberg.sql)
	//   "hcl" | "atlas"           — Atlas Doris & Iceberg HCL (<prefix>_doris.hcl, <prefix>_iceberg.hcl)
	//   "both"                    — Go storage structs + SQL scanners and Doris & Iceberg SQL DDL
	//   "all"                     — all 3 dialects: Go storage structs + SQL scanners, Doris/StarRocks/Iceberg SQL DDL, and Atlas HCL
	//   "starrocks"               — StarRocks SQL DDL and Atlas HCL (<prefix>_starrocks.sql, <prefix>_starrocks.hcl)
	//   "starrocks_both"          — Go storage structs + SQL scanners, StarRocks SQL DDL, and StarRocks Atlas HCL
	//   "starrocks_ddl"           — StarRocks SQL DDL (<prefix>_starrocks.sql)
	//   "starrocks_hcl"           — StarRocks Atlas HCL (<prefix>_starrocks.hcl)
	//   composable examples: "ddl+hcl", "go+hcl", "starrocks_ddl+hcl"
	DorisMode string

	// DorisStorageVault sets the default Apache Doris storage_vault_name property
	// when not explicitly set on (proto2type.message).table.storage_vault_name.
	// When empty, "storage_vault_name" is omitted from Doris CREATE TABLE PROPERTIES.
	DorisStorageVault string

	// IcebergCatalog sets the default Apache Iceberg catalog prefix (<catalog>.<db>.<table>)
	// when not explicitly set on (proto2type.message).table.iceberg_catalog.
	// Defaults to "iceberg" in DDL generation when empty.
	IcebergCatalog string

	// Domain controls whether domain types and proto converters are generated.
	Domain bool

	// OutputFile overrides the default output filename.
	OutputFile string

	// EnumAsString stores enums as string names instead of int32.
	EnumAsString bool

	// OmitemptyDefault controls whether optional/zero-value fields get omitempty by default.
	OmitemptyDefault bool

	// GoPackage overrides the Go package name for generated types.
	// When set, generated types use this as their Go import path and the converters
	// import the proto types from the original go_package in the .proto file.
	GoPackage string

	// RustExhaustive controls whether Rust structs are generated as exhaustive (omitting #[non_exhaustive]).
	// Default: false. Set to true for vendored codegen where the consumer owns the types.
	RustExhaustive bool

	// BufModule is the Rust module path where buffa-generated proto types live.
	// Required for backend=buffa (e.g. "crate::proto::candela::harness::v1").
	BufModule string

	// Validate selects the validation strategy for code generation.
	// When non-empty, enables validation code generation from buf.validate constraints.
	// When empty (default), no validation code is generated.
	//
	// Supported values ("true" selects the default strategy per language):
	//
	//   Go:     "true" → protovalidate delegation via Validate() method.
	//           "native" → pure Go checks in Validate(), zero external deps.
	//   Rust:   "true" | "validator" → validator crate (#[derive(Validate)]).
	//   Kotlin: "true" | "native"   → hand-rolled validate(): List<String>.
	//   Python: constraints are always emitted via Pydantic Field() args.
	//
	// Oneof mutual-exclusion checks (Go) are always generated regardless of this flag.
	//
	// NOTE: length validation counts characters (Unicode scalar values), not bytes.
	// This differs from proto's min_len/max_len which count bytes, but matches
	// user expectations and is consistent with Python/Pydantic.
	Validate string

	// BufOneofPrefix is an optional module prefix inserted between the buffa module
	// and the "oneof" submodule in generated Rust code.
	// When empty (default), oneof paths are: __buffa_mod::oneof::<msg>::<Variant>
	// When set (e.g. "__buffa"), paths become: __buffa_mod::__buffa::oneof::<msg>::<Variant>
	// connectrpc-build uses "__buffa" as its prefix.
	BufOneofPrefix string

	// DomainModule is an optional Rust module path for domain type imports in buffa output.
	// When empty (default), generates: use super::*;
	// When set (e.g. "candela_core::harness"), generates: use candela_core::harness::*;
	// This allows generated buffa converters to be placed in any module, not just
	// as a sibling of the domain type definitions.
	DomainModule string

	// PythonBaseClass overrides the Pydantic base class (default: "BaseModel").
	PythonBaseClass string

	// PythonAliasGenerator adds model_config with alias generation ("camel" for to_camel).
	PythonAliasGenerator string

	// PythonEnumStyle controls enum generation: "" (default, prefix-stripped lowercase)
	// or "raw" (original proto names with UNSPECIFIED).
	PythonEnumStyle string

	// PythonPreset applies preset configurations ("a2a" sets alias_generator=camel + enum_style=raw).
	PythonPreset string

	// PythonDescription overrides module-level docstring.
	PythonDescription string

	// PythonStripProtoSuffix uses base.py instead of base_pb2_pydantic.py (Python only).
	PythonStripProtoSuffix bool

	// TSInt64Style controls int64/uint64 representation in TypeScript:
	// "string" (default, JSON-safe) or "bigint".
	TSInt64Style string

	// TSEnumStyle controls enum representation in TypeScript:
	// "enum" (default, z.enum) or "native" (z.nativeEnum with const object).
	TSEnumStyle string

	// TSExplicitTypes emits explicit export interface alongside z.infer
	// for improved IDE performance in large codebases.
	TSExplicitTypes bool

	// TSZodImport controls the zod import path (default "zod").
	TSZodImport string

	// TSZodVersion controls the target Zod API version in TypeScript:
	// "v3" (default, Zod 3.x compatible) or "v4" (idiomatic Zod 4.x, no deprecated v3 APIs).
	TSZodVersion string

	// TSTypesOnly emits plain TypeScript interfaces and type aliases without
	// Zod schemas or runtime dependencies. Incompatible with validate.
	TSTypesOnly bool

	// TSStrict appends .strict() to all generated Zod object schemas,
	// rejecting unknown fields per ProtoJSON spec. Default: false.
	TSStrict bool

	// TSPreset applies preset configurations for TypeScript.
	TSPreset string

	// TSOutputSuffix overrides the default TypeScript output file extension.
	TSOutputSuffix string

	// GoConstructor generates NewXxx() constructor functions for domain types
	// that have required fields (google.api.field_behavior=REQUIRED or
	// buf.validate.field.required=true). OUTPUT_ONLY fields are excluded.
	// Default: true.
	GoConstructor bool

	// JSONSchemaPreset selects the JSON Schema dialect/compatibility preset:
	// "" / "draft2020-12" (default), "openai-strict", "gemini", or "llm-tool".
	JSONSchemaPreset string

	// JSONSchemaFieldNames controls property naming in emitted JSON Schemas:
	// "" / "snake_case" (default) or "camelCase".
	JSONSchemaFieldNames string

	// JSONSchemaRootMessage emits a single message at the root of the schema with
	// only its transitively reachable $defs (matched by Name or FullName).
	JSONSchemaRootMessage string

	// JSONSchemaPerMessage emits one self-contained <base>_<message>.schema.json
	// per non-skipped top-level message in the proto file.
	JSONSchemaPerMessage bool

	// JSONSchemaAdditionalProperties overrides additionalProperties on object schemas:
	// "" (preset default: "false" for openai-strict/gemini/llm-tool, omitted for draft2020-12),
	// "true", or "false".
	JSONSchemaAdditionalProperties string

	// JSONSchemaInt64 controls 64-bit integer representation in JSON Schema:
	// "" (preset default: "string" for llm-tool, "integer" otherwise), "integer", or "string".
	JSONSchemaInt64 string

	// JSONSchemaEnumStyle controls enum serialization in JSON Schema:
	// "" (preset default: "proto" for llm-tool, "short" otherwise),
	// "short" (prefix-stripped lowercase snake_case, skipping *_UNSPECIFIED),
	// "proto" (proto enum names), or "integer" (numeric values).
	JSONSchemaEnumStyle string

	// JSONSchemaExcludeOutputOnly omits fields annotated with
	// google.api.field_behavior = OUTPUT_ONLY from emitted JSON Schemas.
	JSONSchemaExcludeOutputOnly bool

	// JSONSchemaInferRequired infers required fields from zero-value protovalidate
	// violations ("", "true", "false"; defaults to true for llm-tool).
	JSONSchemaInferRequired string

	// JSONSchemaOmitUnspecifiedEnums omits zero-value *_UNSPECIFIED / UNSPECIFIED
	// enum values ("", "true", "false"; defaults to true for llm-tool and short).
	JSONSchemaOmitUnspecifiedEnums string

	// JSONSchemaInlineRefs inlines enums and non-cyclic messages directly instead of
	// emitting $defs/$ref ("", "true", "false"; defaults to true for llm-tool).
	JSONSchemaInlineRefs string

	// JSONSchemaGoEmbed emits Go *_toolschema.pb.go and toolschema_catalog.pb.go
	// files instead of .schema.json files when lang=jsonschema.
	JSONSchemaGoEmbed bool

	// JSONSchemaExcludeTypes lists comma-separated proto message full names
	// (e.g. "azra.common.v1.AuditContext") whose fields are omitted from emitted schemas.
	JSONSchemaExcludeTypes string

	// Debug emits IR debug information to stderr when set.
	Debug bool
}

// ValidateEnabled returns true if any validation strategy is configured.
func (o *Options) ValidateEnabled() bool {
	return o.Validate != ""
}

// ValidateNative returns true if the native (zero-dependency) validation strategy is selected.
func (o *Options) ValidateNative() bool {
	return o.Validate == "native"
}

// IsTSZodV4 returns true when TypeScript codegen targets Zod v4.
func (o *Options) IsTSZodV4() bool {
	return o.TSZodVersion == "v4"
}

// PostgresModeTargets describes the resolved output targets for postgres_mode.
type PostgresModeTargets struct {
	EmitTypes          bool
	EmitDDL            bool
	EmitHCL            bool
	EmitSearchIndexGo  bool
	EmitSearchIndexDDL bool
	EmitSearchIndexHCL bool
}

// NeedsSearchParams reports whether the resolved postgres_mode targets require
// postgres_search_params to be configured.
func (t PostgresModeTargets) NeedsSearchParams() bool {
	return t.EmitSearchIndexGo || t.EmitSearchIndexDDL || t.EmitSearchIndexHCL
}

// ParsePostgresMode parses o.PostgresMode into its composable output targets.
// Empty string defaults to EmitTypes: true. Multiple tokens may be combined
// using '+' or ',' (e.g. "ddl+hcl", "types+hcl", "search_index+ddl+hcl").
func (o *Options) ParsePostgresMode() (PostgresModeTargets, error) {
	raw := strings.TrimSpace(o.PostgresMode)
	if raw == "" {
		return PostgresModeTargets{EmitTypes: true}, nil
	}
	if raw == "none" {
		return PostgresModeTargets{}, nil
	}
	tokens := splitModeTokens(raw)
	if len(tokens) == 0 {
		return PostgresModeTargets{}, fmt.Errorf("unknown postgres_mode: %q (must be '', 'none', 'orm', 'tables', 'types', 'go', 'rust', 'ddl', 'hcl', 'both', 'all', 'search_index', 'search_index_ddl', 'search_index_hcl', or a '+'-separated combination)", o.PostgresMode)
	}
	var targets PostgresModeTargets
	var hasSearchIndex bool
	for _, tok := range tokens {
		switch tok {
		case "none":
			return PostgresModeTargets{}, fmt.Errorf("unknown postgres_mode: %q ('none' cannot be combined with other mode tokens)", o.PostgresMode)
		case "tables", "types", "orm", "go", "rust":
			targets.EmitTypes = true
		case "ddl", "sql":
			targets.EmitDDL = true
		case "hcl", "atlas":
			targets.EmitHCL = true
		case "both":
			targets.EmitTypes = true
			targets.EmitDDL = true
		case "all":
			targets.EmitTypes = true
			targets.EmitDDL = true
			targets.EmitHCL = true
		case "search_index":
			targets.EmitSearchIndexGo = true
			hasSearchIndex = true
		case "search_index_ddl":
			targets.EmitSearchIndexDDL = true
		case "search_index_hcl":
			targets.EmitSearchIndexHCL = true
		default:
			return PostgresModeTargets{}, fmt.Errorf("unknown postgres_mode: %q (unknown token %q; valid tokens: 'none', 'orm', 'tables', 'types', 'go', 'rust', 'ddl', 'hcl', 'both', 'all', 'search_index', 'search_index_ddl', 'search_index_hcl')", o.PostgresMode, tok)
		}
	}
	// When "search_index" is combined with "ddl" or "hcl" (e.g., "search_index+ddl",
	// "search_index+hcl", "types+search_index+hcl", "all+search_index"), also emit
	// the corresponding search_index schema files; when table types were not requested,
	// route DDL/HCL exclusively to the search_index schema files.
	if hasSearchIndex {
		if targets.EmitDDL {
			targets.EmitSearchIndexDDL = true
			if !targets.EmitTypes {
				targets.EmitDDL = false
			}
		}
		if targets.EmitHCL {
			targets.EmitSearchIndexHCL = true
			if !targets.EmitTypes {
				targets.EmitHCL = false
			}
		}
	}
	return targets, nil
}

// DorisModeTargets describes the resolved output targets for doris_mode.
type DorisModeTargets struct {
	EmitGo           bool
	EmitDorisDDL     bool
	EmitDorisHCL     bool
	EmitStarRocksDDL bool
	EmitStarRocksHCL bool
}

// ParseDorisMode parses o.DorisMode (and o.Backend) into its composable output targets.
// Multiple tokens may be combined using '+' or ',' (e.g. "ddl+hcl", "go+hcl", "starrocks_ddl+hcl").
func (o *Options) ParseDorisMode() (DorisModeTargets, error) {
	raw := strings.TrimSpace(o.DorisMode)
	if raw == "" {
		if o.Backend == "starrocks" {
			return DorisModeTargets{
				EmitGo:           true,
				EmitStarRocksDDL: true,
				EmitStarRocksHCL: true,
			}, nil
		}
		return DorisModeTargets{EmitGo: true}, nil
	}
	tokens := splitModeTokens(raw)
	if len(tokens) == 0 {
		return DorisModeTargets{}, fmt.Errorf("unknown doris_mode: %q (must be '', 'go', 'types', 'ddl', 'hcl', 'both', 'all', 'starrocks', 'starrocks_both', 'starrocks_ddl', 'starrocks_hcl', or a '+'-separated combination)", o.DorisMode)
	}
	var targets DorisModeTargets
	for _, tok := range tokens {
		switch tok {
		case "go", "types":
			targets.EmitGo = true
		case "ddl", "sql":
			targets.EmitDorisDDL = true
		case "hcl", "atlas":
			targets.EmitDorisHCL = true
		case "both":
			targets.EmitGo = true
			targets.EmitDorisDDL = true
		case "all":
			targets.EmitGo = true
			targets.EmitDorisDDL = true
			targets.EmitDorisHCL = true
			targets.EmitStarRocksDDL = true
			targets.EmitStarRocksHCL = true
		case "starrocks":
			targets.EmitStarRocksDDL = true
			targets.EmitStarRocksHCL = true
		case "starrocks_both":
			targets.EmitGo = true
			targets.EmitStarRocksDDL = true
			targets.EmitStarRocksHCL = true
		case "starrocks_ddl":
			targets.EmitStarRocksDDL = true
		case "starrocks_hcl":
			targets.EmitStarRocksHCL = true
		default:
			return DorisModeTargets{}, fmt.Errorf("unknown doris_mode: %q (unknown token %q; valid tokens: 'go', 'types', 'ddl', 'hcl', 'both', 'all', 'starrocks', 'starrocks_both', 'starrocks_ddl', 'starrocks_hcl')", o.DorisMode, tok)
		}
	}
	return targets, nil
}

func splitModeTokens(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '+' || r == ','
	})
	var out []string
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// willEmitDomain reports whether Go/target domain types will be emitted for opts,
// matching generateGo's backend-specific domain suppression rules.
func willEmitDomain(opts *Options) bool {
	if opts == nil || !opts.Domain {
		return false
	}
	if opts.Lang != "" && opts.Lang != "go" {
		return true
	}
	isLakehouseBackend := opts.Backend == "doris" || opts.Backend == "starrocks"
	if isLakehouseBackend {
		isLakehouseSchemaOnly := false
		if dt, err := opts.ParseDorisMode(); err == nil && !dt.EmitGo {
			isLakehouseSchemaOnly = true
		}
		if opts.GoPackage == "" || isLakehouseSchemaOnly {
			return false
		}
	}
	if opts.Backend == "postgres" {
		isPostgresSchemaOnly := false
		if pt, err := opts.ParsePostgresMode(); err == nil && !pt.EmitTypes && !pt.EmitSearchIndexGo {
			isPostgresSchemaOnly = true
		}
		if isPostgresSchemaOnly && opts.GoPackage == "" {
			return false
		}
	}
	return true
}

func validateLangBackendOptions(opts *Options) error {
	if opts == nil {
		return nil
	}
	if opts.Lang == "rust" && opts.Backend == "postgres" {
		pgTargets, err := opts.ParsePostgresMode()
		if err != nil {
			return err
		}
		if pgTargets.EmitSearchIndexGo {
			return fmt.Errorf("proto2type: postgres_mode=%q (Go search_index) is not supported for lang=%q", opts.PostgresMode, opts.Lang)
		}
	}
	if opts.Lang == "jsonschema" {
		return validateJSONSchemaOptions(opts)
	}
	return nil
}

func validateJSONSchemaOptions(opts *Options) error {
	if opts.Backend != "" {
		return fmt.Errorf("proto2type: jsonschema does not support backend %q", opts.Backend)
	}
	switch opts.JSONSchemaPreset {
	case "", "draft2020-12", "openai-strict", "gemini", "llm-tool":
	default:
		return fmt.Errorf("proto2type: unknown jsonschema_preset %q (must be 'draft2020-12', 'openai-strict', 'gemini', or 'llm-tool')", opts.JSONSchemaPreset)
	}
	switch opts.JSONSchemaFieldNames {
	case "", "snake_case", "camelCase":
	default:
		return fmt.Errorf("proto2type: unknown jsonschema_field_names %q (must be 'snake_case' or 'camelCase')", opts.JSONSchemaFieldNames)
	}
	switch opts.JSONSchemaAdditionalProperties {
	case "", "true", "false":
	default:
		return fmt.Errorf("proto2type: unknown jsonschema_additional_properties %q (must be '', 'true', or 'false')", opts.JSONSchemaAdditionalProperties)
	}
	switch opts.JSONSchemaInt64 {
	case "", "integer", "string":
	default:
		return fmt.Errorf("proto2type: unknown jsonschema_int64 %q (must be 'integer' or 'string')", opts.JSONSchemaInt64)
	}
	switch opts.JSONSchemaEnumStyle {
	case "", "short", "proto", "integer":
	default:
		return fmt.Errorf("proto2type: unknown jsonschema_enum_style %q (must be 'short', 'proto', or 'integer')", opts.JSONSchemaEnumStyle)
	}
	if err := validateOptionalBoolString("jsonschema_infer_required", opts.JSONSchemaInferRequired); err != nil {
		return err
	}
	if err := validateOptionalBoolString("jsonschema_omit_unspecified_enums", opts.JSONSchemaOmitUnspecifiedEnums); err != nil {
		return err
	}
	if err := validateOptionalBoolString("jsonschema_inline_refs", opts.JSONSchemaInlineRefs); err != nil {
		return err
	}
	if opts.JSONSchemaPerMessage && opts.JSONSchemaRootMessage != "" {
		return fmt.Errorf("proto2type: jsonschema_per_message=true cannot be combined with jsonschema_root_message=%q", opts.JSONSchemaRootMessage)
	}
	if opts.JSONSchemaGoEmbed {
		if opts.JSONSchemaPerMessage {
			return fmt.Errorf("proto2type: jsonschema_go_embed=true cannot be combined with jsonschema_per_message=true")
		}
		if opts.JSONSchemaRootMessage != "" {
			return fmt.Errorf("proto2type: jsonschema_go_embed=true cannot be combined with jsonschema_root_message=%q", opts.JSONSchemaRootMessage)
		}
		if opts.OutputFile != "" {
			return fmt.Errorf("proto2type: jsonschema_go_embed=true cannot be combined with output_file=%q", opts.OutputFile)
		}
	}
	if opts.JSONSchemaPreset == "openai-strict" && opts.JSONSchemaAdditionalProperties == "true" {
		return fmt.Errorf("proto2type: jsonschema_additional_properties=true is incompatible with jsonschema_preset=openai-strict")
	}
	return nil
}

func validateOptionalBoolString(name, val string) error {
	switch val {
	case "", "true", "false":
		return nil
	default:
		return fmt.Errorf("proto2type: unknown %s %q (must be '', 'true', or 'false')", name, val)
	}
}

// ValidateOutputFileOptions checks that opts.OutputFile is safe and compatible
// with the configured domain/backend/mode options and input file count.
func ValidateOutputFileOptions(opts *Options, generatedFileCount int) error {
	if opts == nil || opts.OutputFile == "" {
		return nil
	}
	if _, err := validateOutputFile(opts.OutputFile); err != nil {
		return err
	}
	if err := validateLangBackendOptions(opts); err != nil {
		return err
	}
	if opts.Lang == "jsonschema" && opts.JSONSchemaPerMessage {
		return fmt.Errorf("output_file cannot be used with jsonschema_per_message=true")
	}
	if opts.Lang == "jsonschema" && opts.JSONSchemaGoEmbed {
		return fmt.Errorf("output_file cannot be used with jsonschema_go_embed=true")
	}
	emitDomain := willEmitDomain(opts)
	if emitDomain && opts.Backend != "" {
		return fmt.Errorf("output_file cannot be used when both domain=true and backend=%q are enabled", opts.Backend)
	}
	if !emitDomain && opts.Backend == "postgres" {
		pgTargets, err := opts.ParsePostgresMode()
		if err != nil {
			return err
		}
		targetCount := boolToInt(pgTargets.EmitTypes) +
			boolToInt(pgTargets.EmitDDL) +
			boolToInt(pgTargets.EmitHCL) +
			boolToInt(pgTargets.EmitSearchIndexGo) +
			boolToInt(pgTargets.EmitSearchIndexDDL) +
			boolToInt(pgTargets.EmitSearchIndexHCL)
		if targetCount > 1 {
			return fmt.Errorf("output_file cannot be used with multi-file postgres_mode=%q", opts.PostgresMode)
		}
		if opts.Lang != "" && opts.Lang != "go" && generatedFileCount > 1 {
			return fmt.Errorf("output_file cannot be used with multiple proto files for lang=%q", opts.Lang)
		}
		return nil
	}
	if !emitDomain && (opts.Backend == "doris" || opts.Backend == "starrocks") {
		dorisTargets, err := opts.ParseDorisMode()
		if err != nil {
			return err
		}
		targetCount := boolToInt(dorisTargets.EmitGo) +
			boolToInt(dorisTargets.EmitDorisDDL) +
			boolToInt(dorisTargets.EmitDorisHCL) +
			boolToInt(dorisTargets.EmitStarRocksDDL) +
			boolToInt(dorisTargets.EmitStarRocksHCL)
		if targetCount > 1 {
			return fmt.Errorf("output_file cannot be used with multi-file doris_mode=%q", opts.DorisMode)
		}
		if opts.Lang != "" && opts.Lang != "go" && generatedFileCount > 1 {
			return fmt.Errorf("output_file cannot be used with multiple proto files for lang=%q", opts.Lang)
		}
		return nil
	}
	if generatedFileCount > 1 {
		return fmt.Errorf("output_file cannot be used with multiple proto files")
	}
	return nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// TableMetaConfig is an alias for DorisTableMetaIR, representing table-level metadata
// extracted from (proto2type.message).table (extension 1307) or legacy table_meta (extension 50201).
type TableMetaConfig = DorisTableMetaIR

// ColumnConfig is an alias for DorisColumnMetaIR, representing column-level metadata
// extracted from (proto2type.field).column (extension 1307) or legacy column_meta (extension 50200).
type ColumnConfig = DorisColumnMetaIR
