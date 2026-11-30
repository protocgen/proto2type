package generator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
)

type resolvedJSONSchemaConfig struct {
	preset            string
	isOpenAIStrict    bool
	isGemini          bool
	emitSchemaURI     bool
	hasAdditionalProp bool
	additionalPropVal bool
	fieldNames        string
	int64Style        string
	enumStyle         string
	emitValidation    bool
	excludeOutputOnly bool
}

type jsContext struct {
	cfg             resolvedJSONSchemaConfig
	msgsByName      map[string]*DomainMessage
	enumsByName     map[string]*DomainEnum
	rootMessageName string
}

func resolveJSONSchemaConfig(opts *Options) resolvedJSONSchemaConfig {
	preset := opts.JSONSchemaPreset
	if preset == "" {
		preset = "draft2020-12"
	}
	isOpenAIStrict := preset == "openai-strict"
	isGemini := preset == "gemini"

	hasAdditionalProp := false
	additionalPropVal := false
	switch opts.JSONSchemaAdditionalProperties {
	case "true":
		hasAdditionalProp = true
		additionalPropVal = true
	case "false":
		hasAdditionalProp = true
		additionalPropVal = false
	default:
		if isOpenAIStrict || isGemini {
			hasAdditionalProp = true
			additionalPropVal = false
		}
	}

	fieldNames := opts.JSONSchemaFieldNames
	if fieldNames == "" {
		fieldNames = "snake_case"
	}
	int64Style := opts.JSONSchemaInt64
	if int64Style == "" {
		int64Style = "integer"
	}
	enumStyle := opts.JSONSchemaEnumStyle
	if enumStyle == "" {
		enumStyle = "short"
	}

	return resolvedJSONSchemaConfig{
		preset:            preset,
		isOpenAIStrict:    isOpenAIStrict,
		isGemini:          isGemini,
		emitSchemaURI:     preset == "draft2020-12",
		hasAdditionalProp: hasAdditionalProp,
		additionalPropVal: additionalPropVal,
		fieldNames:        fieldNames,
		int64Style:        int64Style,
		enumStyle:         enumStyle,
		emitValidation:    opts.Validate != "false",
		excludeOutputOnly: opts.JSONSchemaExcludeOutputOnly,
	}
}

// generateJSONSchema generates JSON Schema output for a proto file.
func generateJSONSchema(gen *protogen.Plugin, file *protogen.File, opts *Options) error {
	if !opts.Domain {
		return nil
	}
	if err := validateJSONSchemaOptions(opts); err != nil {
		return err
	}

	ir, err := BuildDomainFile(file, opts)
	if err != nil {
		return err
	}
	if opts.Debug {
		irJSON, err := json.MarshalIndent(ir, "", "  ")
		if err == nil {
			_, _ = fmt.Fprintf(os.Stderr, "--- proto2type IR for %s ---\n%s\n", file.Desc.Path(), irJSON)
		}
	}

	topLevelMsgs := make([]*DomainMessage, 0, len(ir.Messages))
	for _, m := range ir.Messages {
		if !m.Skip {
			topLevelMsgs = append(topLevelMsgs, m)
		}
	}

	allMsgs := flattenMessages(ir.Messages)
	msgsByName := make(map[string]*DomainMessage, len(allMsgs))
	enumsByName := make(map[string]*DomainEnum, len(ir.Enums))
	for _, e := range ir.Enums {
		enumsByName[e.Name] = e
	}
	for _, m := range allMsgs {
		if m.Skip {
			continue
		}
		msgsByName[m.Name] = m
		for _, ne := range m.NestedEnums {
			enumsByName[ne.Name] = ne
		}
	}

	cfg := resolveJSONSchemaConfig(opts)

	if opts.JSONSchemaRootMessage != "" {
		rootMsg := findJSONSchemaRootMessage(allMsgs, opts.JSONSchemaRootMessage)
		if rootMsg == nil {
			return fmt.Errorf("proto2type: jsonschema_root_message %q not found in %s", opts.JSONSchemaRootMessage, file.Desc.Path())
		}
		outFile, err := resolveJSONSchemaOutputFile(file.Desc.Path(), opts.OutputFile)
		if err != nil {
			return err
		}
		doc := buildRootMessageSchema(rootMsg, msgsByName, enumsByName, cfg)
		return emitJSONSchemaFile(gen, outFile, doc)
	}

	if opts.JSONSchemaPerMessage {
		for _, m := range topLevelMsgs {
			outFile, err := perMessageSchemaFilename(file.Desc.Path(), m.Name)
			if err != nil {
				return err
			}
			doc := buildRootMessageSchema(m, msgsByName, enumsByName, cfg)
			if err := emitJSONSchemaFile(gen, outFile, doc); err != nil {
				return err
			}
		}
		return nil
	}

	outFile, err := resolveJSONSchemaOutputFile(file.Desc.Path(), opts.OutputFile)
	if err != nil {
		return err
	}
	if len(topLevelMsgs) == 1 {
		doc := buildRootMessageSchema(topLevelMsgs[0], msgsByName, enumsByName, cfg)
		return emitJSONSchemaFile(gen, outFile, doc)
	}

	doc := buildBundleSchema(ir, allMsgs, enumsByName, msgsByName, cfg)
	return emitJSONSchemaFile(gen, outFile, doc)
}

func findJSONSchemaRootMessage(msgs []*DomainMessage, target string) *DomainMessage {
	for _, m := range msgs {
		if m.Skip {
			continue
		}
		if m.Name == target || m.FullName == target {
			return m
		}
	}
	return nil
}

func resolveJSONSchemaOutputFile(protoPath, override string) (string, error) {
	if override != "" {
		return validateOutputFile(override)
	}
	return outputFilename(protoPath, ".schema.json")
}

func perMessageSchemaFilename(protoPath, msgName string) (string, error) {
	normalized := strings.ReplaceAll(protoPath, "\\", "/")
	dir := path.Dir(normalized)
	base := strings.TrimSuffix(path.Base(normalized), ".proto")
	fileName := fmt.Sprintf("%s_%s.schema.json", base, toSnakeCase(msgName))
	if dir != "." && dir != "" {
		fileName = path.Join(dir, fileName)
	}
	return validateOutputFile(fileName)
}

func emitJSONSchemaFile(gen *protogen.Plugin, outFile string, doc map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return fmt.Errorf("proto2type: encoding jsonschema %s: %w", outFile, err)
	}
	g := gen.NewGeneratedFile(outFile, "")
	if _, err := g.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("proto2type: writing jsonschema %s: %w", outFile, err)
	}
	return nil
}

func buildRootMessageSchema(
	rootMsg *DomainMessage,
	msgsByName map[string]*DomainMessage,
	enumsByName map[string]*DomainEnum,
	cfg resolvedJSONSchemaConfig,
) map[string]any {
	ctx := &jsContext{
		cfg:             cfg,
		msgsByName:      msgsByName,
		enumsByName:     enumsByName,
		rootMessageName: rootMsg.Name,
	}

	doc := buildMessageObjectSchema(rootMsg, ctx)
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = rootMsg.Name
	if rootMsg.Comment != "" {
		doc["description"] = rootMsg.Comment
	}

	reachMsgs, reachEnums := collectReachableDefs(rootMsg, ctx)
	defs := make(map[string]any, len(reachMsgs)+len(reachEnums))
	for _, msgName := range reachMsgs {
		if msgName == rootMsg.Name {
			continue
		}
		if dm := msgsByName[msgName]; dm != nil {
			defs[msgName] = buildMessageObjectSchema(dm, ctx)
		}
	}
	for _, enumName := range reachEnums {
		if de := enumsByName[enumName]; de != nil {
			defs[enumName] = buildEnumSchema(de, cfg)
		}
	}
	if len(defs) > 0 {
		doc["$defs"] = defs
	}
	return doc
}

func buildBundleSchema(
	ir *DomainFile,
	allMsgs []*DomainMessage,
	enumsByName map[string]*DomainEnum,
	msgsByName map[string]*DomainMessage,
	cfg resolvedJSONSchemaConfig,
) map[string]any {
	ctx := &jsContext{
		cfg:         cfg,
		msgsByName:  msgsByName,
		enumsByName: enumsByName,
	}

	doc := make(map[string]any, 3)
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = ir.SourcePath

	defs := make(map[string]any, len(allMsgs)+len(enumsByName))
	for _, m := range allMsgs {
		if m.Skip {
			continue
		}
		defs[m.Name] = buildMessageObjectSchema(m, ctx)
	}
	for name, e := range enumsByName {
		defs[name] = buildEnumSchema(e, cfg)
	}
	if len(defs) > 0 {
		doc["$defs"] = defs
	}
	return doc
}

func collectReachableDefs(rootMsg *DomainMessage, ctx *jsContext) (msgNames, enumNames []string) {
	seenMsgs := map[string]bool{rootMsg.Name: true}
	seenEnums := map[string]bool{}

	recordEnumRef := func(enumType, enumFullName string, vc *ValidateConstraints) {
		if enumType == "" || enumFullName == "google.protobuf.NullValue" {
			return
		}
		// Enum fields with a narrowed `buf.validate` `in` list inline their values directly
		// instead of referencing $defs.
		if ctx.cfg.emitValidation && vc != nil && !vc.IgnoreEmpty && len(vc.In) > 0 {
			if ctx.enumsByName[enumType] != nil {
				return
			}
		}
		seenEnums[enumType] = true
	}

	var walkMessage func(m *DomainMessage)
	walkMessage = func(m *DomainMessage) {
		for _, f := range m.Fields {
			if f.Computed != nil {
				continue
			}
			if f.IsOneof {
				if oo := findOneof(m, f.OneofTypeName); oo != nil {
					for _, v := range oo.Variants {
						switch v.Kind {
						case FieldKindMessage:
							if v.TypeName != "" && !seenMsgs[v.TypeName] {
								seenMsgs[v.TypeName] = true
								if target := ctx.msgsByName[v.TypeName]; target != nil {
									walkMessage(target)
								}
							}
						case FieldKindEnum:
							recordEnumRef(v.TypeName, v.EnumFullName, v.ValidateConstraints)
						}
					}
				}
				continue
			}
			if ctx.cfg.excludeOutputOnly && f.IsOutputOnly() {
				continue
			}
			if f.IsMap && f.MapValue != nil {
				switch f.MapValue.Kind {
				case FieldKindMessage:
					if f.MapValue.MessageTypeName != "" && !seenMsgs[f.MapValue.MessageTypeName] {
						seenMsgs[f.MapValue.MessageTypeName] = true
						if target := ctx.msgsByName[f.MapValue.MessageTypeName]; target != nil {
							walkMessage(target)
						}
					}
				case FieldKindEnum:
					recordEnumRef(f.MapValue.EnumTypeName, f.MapValue.EnumFullName, nil)
				}
				continue
			}
			switch f.Kind {
			case FieldKindMessage:
				if f.MessageTypeName != "" && !seenMsgs[f.MessageTypeName] {
					seenMsgs[f.MessageTypeName] = true
					if target := ctx.msgsByName[f.MessageTypeName]; target != nil {
						walkMessage(target)
					}
				}
			case FieldKindEnum:
				recordEnumRef(f.EnumTypeName, f.EnumFullName, f.ValidateConstraints)
			}
		}
	}

	walkMessage(rootMsg)

	for name := range seenMsgs {
		if name != rootMsg.Name {
			msgNames = append(msgNames, name)
		}
	}
	for name := range seenEnums {
		enumNames = append(enumNames, name)
	}
	sort.Strings(msgNames)
	sort.Strings(enumNames)
	return msgNames, enumNames
}
