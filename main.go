// proto2type generates native language types and storage structs from Protocol
// Buffer definitions, with support for multiple storage backends.
//
// Usage as a protoc plugin:
//
//	protoc --proto2type_out=. --proto2type_opt=backend=firestore your.proto
//
// Usage with buf:
//
//	# buf.gen.yaml
//	plugins:
//	  - local: protoc-gen-proto2type
//	    out: gen/go
//	    opt:
//	      - backend=firestore
package main

import (
	"flag"
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/protocgen/proto2type/generator"
)

// presetFlag implements flag.Value for the ts_preset flag.
type presetFlag struct {
	opts *generator.Options
}

// stringListFlag implements flag.Value by accumulating values with '+' separators
// so repeated flags survive protoc's comma-based parameter splitting.
type stringListFlag struct {
	dst *string
}

func (s stringListFlag) String() string {
	if s.dst == nil {
		return ""
	}
	return *s.dst
}

func (s stringListFlag) Set(val string) error {
	val = strings.TrimSpace(val)
	if val == "" {
		return nil
	}
	if *s.dst == "" {
		*s.dst = val
	} else {
		*s.dst += "+" + val
	}
	return nil
}

// String returns the current TypeScript preset value.
func (p presetFlag) String() string { return p.opts.TSPreset }

// Set applies the TypeScript preset configuration to the underlying Options.
func (p presetFlag) Set(val string) error {
	p.opts.TSPreset = val
	switch val {
	case "zod-strict":
		p.opts.TSStrict = true
		p.opts.TSExplicitTypes = true
		p.opts.Validate = "true"
	case "zod-v4-strict":
		p.opts.TSZodVersion = "v4"
		p.opts.TSStrict = true
		p.opts.TSExplicitTypes = true
		p.opts.Validate = "true"
	case "types-only":
		p.opts.TSTypesOnly = true
	}
	return nil
}

// main is the entry point for the protoc-gen-proto2type plugin.
func main() {
	var flags flag.FlagSet
	opts := &generator.Options{}

	flags.StringVar(&opts.Lang, "lang", "go", "target language: go, rust, python, kotlin, typescript, jsonschema")
	flags.StringVar(&opts.Backend, "backend", "", "storage backend: firestore, mongo, dynamodb, datastore, spanner, sqlite, buffa, jsonrpc, postgres, doris, starrocks")
	flags.StringVar(&opts.PostgresMode, "postgres_mode", "", "postgres backend mode: ''/'orm' (struct), 'none' (disabled), 'hcl' (Atlas HCL), 'ddl' (SQL DDL), 'both'/'tables'/'all' (struct + HCL + DDL), 'search_index' (HAPI-style FHIR search index extraction)")
	flags.StringVar(&opts.PostgresSearchParams, "postgres_search_params", "", "path to FHIR SearchParameter JSON bundle (required for postgres_mode=search_index)")
	flags.StringVar(&opts.DorisMode, "doris_mode", "", "doris/starrocks backend mode: '' (go storage structs + SQL scanners), 'ddl' (Doris & Iceberg SQL DDL), 'hcl' (Atlas Doris & Iceberg HCL), 'both' (Go and Doris & Iceberg SQL DDL), 'all' (Go, Doris, StarRocks & Iceberg SQL DDL and Atlas HCL), 'starrocks' (StarRocks SQL DDL + Atlas HCL), 'starrocks_both' (Go, StarRocks SQL DDL + Atlas HCL), 'starrocks_ddl' (StarRocks SQL DDL), 'starrocks_hcl' (StarRocks Atlas HCL)")
	flags.StringVar(&opts.DorisStorageVault, "doris_storage_vault", "", "storage vault name for Doris PROPERTIES (\"storage_vault_name\" = ...)")
	flags.StringVar(&opts.IcebergCatalog, "iceberg_catalog", "", "catalog name for Iceberg DDL (<catalog>.<db>.<table>, default \"iceberg\")")
	flags.BoolVar(&opts.Domain, "domain", true, "generate domain types + proto converters")
	flags.StringVar(&opts.OutputFile, "output_file", "", "override output filename")
	flags.BoolVar(&opts.EnumAsString, "enum_as_string", false, "store enums as string names")
	flags.BoolVar(&opts.OmitemptyDefault, "omitempty_default", true, "default omitempty for optional fields")
	flags.StringVar(&opts.GoPackage, "go_package", "", "override Go package for generated types (import path;package_name)")
	flags.BoolVar(&opts.RustExhaustive, "rust_exhaustive", false, "generate exhaustive Rust structs (omit #[non_exhaustive])")
	flags.StringVar(&opts.BufModule, "rust_buffa_module", "", "Rust module path for buffa proto types (required for backend=buffa)")
	flags.StringVar(&opts.Validate, "validate", "", "validation strategy: true (default per lang), validator (Rust), native (Kotlin)")
	flags.StringVar(&opts.BufOneofPrefix, "rust_buffa_oneof_prefix", "", "module prefix before oneof submodule (e.g. __buffa for connectrpc-build)")
	flags.StringVar(&opts.DomainModule, "rust_domain_module", "", "Rust module path for domain type imports in buffa output (default: use super::*)")
	flags.StringVar(&opts.PythonBaseClass, "python_base_class", "BaseModel", "Python: custom Pydantic base class")
	flags.StringVar(&opts.PythonAliasGenerator, "python_alias_generator", "", "Python: alias generator (camel)")
	flags.StringVar(&opts.PythonEnumStyle, "python_enum_style", "", "Python: enum style (raw)")
	flags.StringVar(&opts.PythonPreset, "python_preset", "", "Python: preset (a2a)")
	flags.StringVar(&opts.PythonDescription, "python_description", "", "Python: module-level docstring")
	flags.BoolVar(&opts.PythonStripProtoSuffix, "python_strip_proto_suffix", false, "Python: use base.py instead of base_pb2_pydantic.py")
	flags.StringVar(&opts.TSInt64Style, "ts_int64", "string", "TypeScript: int64 representation (string, bigint)")
	flags.StringVar(&opts.TSEnumStyle, "ts_enum_style", "enum", "TypeScript: enum style (enum, native)")
	flags.BoolVar(&opts.TSExplicitTypes, "ts_explicit_types", true, "TypeScript: emit explicit interface types")
	flags.StringVar(&opts.TSZodImport, "ts_zod_import", "zod", "TypeScript: Zod import path")
	flags.StringVar(&opts.TSZodVersion, "ts_zod_version", "v3", "TypeScript: Zod version target (v3, v4)")
	flags.BoolVar(&opts.TSTypesOnly, "ts_types_only", false, "TypeScript: emit plain types without Zod")
	flags.BoolVar(&opts.TSStrict, "ts_strict", false, "TypeScript: append .strict() to reject unknown fields")
	flags.StringVar(&opts.TSOutputSuffix, "ts_output_suffix", ".type", "TypeScript: output file suffix (default .type)")
	flags.Var(presetFlag{opts: opts}, "ts_preset", "TypeScript: preset (zod-strict, zod-v4-strict, types-only)")
	flags.BoolVar(&opts.GoConstructor, "go_constructor", true, "generate NewXxx() constructors for types with required fields")
	flags.StringVar(&opts.JSONSchemaPreset, "jsonschema_preset", "", "JSON Schema preset: draft2020-12, openai-strict, gemini, llm-tool")
	flags.StringVar(&opts.JSONSchemaFieldNames, "jsonschema_field_names", "", "JSON Schema property names: snake_case (default), camelCase")
	flags.StringVar(&opts.JSONSchemaRootMessage, "jsonschema_root_message", "", "JSON Schema: emit specific message at root with reachable $defs")
	flags.BoolVar(&opts.JSONSchemaPerMessage, "jsonschema_per_message", false, "JSON Schema: emit one <file>_<message>.schema.json per top-level message")
	flags.StringVar(&opts.JSONSchemaAdditionalProperties, "jsonschema_additional_properties", "", "JSON Schema: override additionalProperties (true, false)")
	flags.StringVar(&opts.JSONSchemaInt64, "jsonschema_int64", "", "JSON Schema: int64 representation (integer, string; preset-dependent default)")
	flags.StringVar(&opts.JSONSchemaEnumStyle, "jsonschema_enum_style", "", "JSON Schema: enum style (short, proto, integer; preset-dependent default)")
	flags.BoolVar(&opts.JSONSchemaExcludeOutputOnly, "jsonschema_exclude_output_only", false, "JSON Schema: omit fields with field_behavior=OUTPUT_ONLY")
	flags.StringVar(&opts.JSONSchemaInferRequired, "jsonschema_infer_required", "", "JSON Schema: infer required fields from zero-value protovalidate failures ('', 'true', 'false')")
	flags.StringVar(&opts.JSONSchemaOmitUnspecifiedEnums, "jsonschema_omit_unspecified_enums", "", "JSON Schema: omit *_UNSPECIFIED enum values ('', 'true', 'false')")
	flags.StringVar(&opts.JSONSchemaInlineRefs, "jsonschema_inline_refs", "", "JSON Schema: inline enums and non-cyclic messages instead of $defs/$ref ('', 'true', 'false')")
	flags.BoolVar(&opts.JSONSchemaGoEmbed, "jsonschema_go_embed", false, "JSON Schema: emit Go *_toolschema.pb.go and toolschema_catalog.pb.go instead of .schema.json")
	flags.Var(stringListFlag{dst: &opts.JSONSchemaExcludeTypes}, "jsonschema_exclude_types", "JSON Schema: '+'-separated (or repeated) proto message full names to exclude from emitted schemas")
	flags.BoolVar(&opts.Debug, "debug", false, "emit IR debug information to stderr")

	protogen.Options{
		ParamFunc: flags.Set,
	}.Run(func(gen *protogen.Plugin) error {
		gen.SupportedFeatures = uint64(
			pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL,
		)

		if strings.Contains(opts.TSZodImport, "..") || strings.HasPrefix(opts.TSZodImport, "/") {
			return fmt.Errorf("ts_zod_import must not contain path traversal")
		}
		if opts.OutputFile != "" {
			if _, err := generator.ValidateOutputFile(opts.OutputFile); err != nil {
				return err
			}
		}

		var generatedCount int
		for _, f := range gen.Files {
			if f.Generate {
				generatedCount++
			}
		}

		if !opts.Domain && opts.Backend == "" {
			return fmt.Errorf("proto2type: must specify at least one of domain=true or backend=<name>")
		}

		if opts.PostgresMode != "" {
			pgTargets, err := opts.ParsePostgresMode()
			if err != nil {
				return err
			}
			if pgTargets.NeedsSearchParams() && opts.PostgresSearchParams == "" {
				return fmt.Errorf("postgres_mode=%s requires postgres_search_params to be specified", opts.PostgresMode)
			}
		}

		if opts.DorisMode != "" {
			if _, err := opts.ParseDorisMode(); err != nil {
				return err
			}
		}

		if err := generator.ValidateOutputFileOptions(opts, generatedCount); err != nil {
			return err
		}

		// Instantiate a new runner for this invocation.
		runner := generator.NewRunner()

		return runner.Generate(gen, opts)
	})
}
