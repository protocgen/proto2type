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
	"google.golang.org/protobuf/reflect/protoreflect"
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
	extMsgsByName   map[string]*DomainMessage
	extEnumsByName  map[string]*DomainEnum
	rootMessageName string
}

func (c *jsContext) lookupMessage(name string) *DomainMessage {
	if dm := c.msgsByName[name]; dm != nil {
		return dm
	}
	return c.extMsgsByName[name]
}

func (c *jsContext) lookupEnum(name string) *DomainEnum {
	if de := c.enumsByName[name]; de != nil {
		return de
	}
	return c.extEnumsByName[name]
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

	allMsgs, msgsByName, enumsByName := indexDomainFile(ir)
	extMsgs, extEnums := indexImportedFiles(gen, file, opts)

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
		doc, err := buildRootMessageSchema(ir.SourcePath, rootMsg, msgsByName, enumsByName, extMsgs, extEnums, cfg)
		if err != nil {
			return err
		}
		return emitJSONSchemaFile(gen, outFile, doc)
	}

	if opts.JSONSchemaPerMessage {
		for _, m := range topLevelMsgs {
			outFile, err := perMessageSchemaFilename(file.Desc.Path(), m.Name)
			if err != nil {
				return err
			}
			doc, err := buildRootMessageSchema(ir.SourcePath, m, msgsByName, enumsByName, extMsgs, extEnums, cfg)
			if err != nil {
				return err
			}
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
		doc, err := buildRootMessageSchema(ir.SourcePath, topLevelMsgs[0], msgsByName, enumsByName, extMsgs, extEnums, cfg)
		if err != nil {
			return err
		}
		return emitJSONSchemaFile(gen, outFile, doc)
	}

	if cfg.isOpenAIStrict {
		return fmt.Errorf("proto2type: jsonschema_preset=openai-strict requires an object root; specify jsonschema_root_message or jsonschema_per_message=true for %s", file.Desc.Path())
	}

	doc, err := buildBundleSchema(ir, allMsgs, enumsByName, msgsByName, extMsgs, extEnums, cfg)
	if err != nil {
		return err
	}
	return emitJSONSchemaFile(gen, outFile, doc)
}

func indexDomainFile(ir *DomainFile) ([]*DomainMessage, map[string]*DomainMessage, map[string]*DomainEnum) {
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
	return allMsgs, msgsByName, enumsByName
}

func isWellKnownOrAnnotationProto(p string) bool {
	return strings.HasPrefix(p, "google/protobuf/") ||
		strings.HasPrefix(p, "google/api/") ||
		strings.HasPrefix(p, "buf/validate/") ||
		strings.HasPrefix(p, "proto2type/")
}

func indexImportedFiles(gen *protogen.Plugin, root *protogen.File, opts *Options) (map[string]*DomainMessage, map[string]*DomainEnum) {
	extMsgs := make(map[string]*DomainMessage)
	extEnums := make(map[string]*DomainEnum)
	if gen == nil || root == nil {
		return extMsgs, extEnums
	}

	byPath := make(map[string]*protogen.File, len(gen.Files))
	for _, f := range gen.Files {
		byPath[f.Desc.Path()] = f
	}

	visited := map[string]bool{root.Desc.Path(): true}
	var walkImports func(f *protogen.File)
	walkImports = func(f *protogen.File) {
		imports := f.Desc.Imports()
		for i := 0; i < imports.Len(); i++ {
			impPath := imports.Get(i).Path()
			if visited[impPath] || isWellKnownOrAnnotationProto(impPath) {
				continue
			}
			visited[impPath] = true
			impFile := byPath[impPath]
			if impFile == nil || impFile.Desc.Syntax() == protoreflect.Proto2 {
				continue
			}
			impIR, err := BuildDomainFile(impFile, opts)
			if err == nil {
				_, mMap, eMap := indexDomainFile(impIR)
				for k, v := range mMap {
					if _, exists := extMsgs[k]; !exists {
						extMsgs[k] = v
					}
				}
				for k, v := range eMap {
					if _, exists := extEnums[k]; !exists {
						extEnums[k] = v
					}
				}
			}
			walkImports(impFile)
		}
	}
	walkImports(root)
	return extMsgs, extEnums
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
	sourcePath string,
	rootMsg *DomainMessage,
	msgsByName map[string]*DomainMessage,
	enumsByName map[string]*DomainEnum,
	extMsgs map[string]*DomainMessage,
	extEnums map[string]*DomainEnum,
	cfg resolvedJSONSchemaConfig,
) (map[string]any, error) {
	ctx := &jsContext{
		cfg:             cfg,
		msgsByName:      msgsByName,
		enumsByName:     enumsByName,
		extMsgsByName:   extMsgs,
		extEnumsByName:  extEnums,
		rootMessageName: rootMsg.Name,
	}

	doc, err := buildMessageObjectSchema(rootMsg, ctx)
	if err != nil {
		return nil, err
	}
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = rootMsg.Name
	if rootMsg.Comment != "" {
		doc["description"] = rootMsg.Comment
	}

	defs := make(map[string]any)
	processed := map[string]bool{rootMsg.Name: true}
	if err := resolveTransitiveDefs(sourcePath, doc, defs, processed, ctx); err != nil {
		return nil, err
	}
	if len(defs) > 0 {
		doc["$defs"] = defs
	}
	return doc, nil
}

func buildBundleSchema(
	ir *DomainFile,
	allMsgs []*DomainMessage,
	enumsByName map[string]*DomainEnum,
	msgsByName map[string]*DomainMessage,
	extMsgs map[string]*DomainMessage,
	extEnums map[string]*DomainEnum,
	cfg resolvedJSONSchemaConfig,
) (map[string]any, error) {
	ctx := &jsContext{
		cfg:            cfg,
		msgsByName:     msgsByName,
		enumsByName:    enumsByName,
		extMsgsByName:  extMsgs,
		extEnumsByName: extEnums,
	}

	doc := make(map[string]any, 3)
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = ir.SourcePath

	defs := make(map[string]any, len(allMsgs)+len(enumsByName))
	processed := make(map[string]bool, len(allMsgs)+len(enumsByName))
	for _, m := range allMsgs {
		if m.Skip {
			continue
		}
		processed[m.Name] = true
		obj, err := buildMessageObjectSchema(m, ctx)
		if err != nil {
			return nil, err
		}
		defs[m.Name] = obj
	}
	for name, e := range enumsByName {
		processed[name] = true
		defs[name] = buildEnumSchema(e, cfg)
	}
	if err := resolveTransitiveDefs(ir.SourcePath, doc, defs, processed, ctx); err != nil {
		return nil, err
	}
	if len(defs) > 0 {
		doc["$defs"] = defs
	}
	return doc, nil
}

func resolveTransitiveDefs(
	sourcePath string,
	rootNode map[string]any,
	defs map[string]any,
	processed map[string]bool,
	ctx *jsContext,
) error {
	pendingMap := make(map[string]bool)
	collectDefRefs(rootNode, pendingMap)
	for _, v := range defs {
		collectDefRefs(v, pendingMap)
	}

	for {
		var pending []string
		for refName := range pendingMap {
			if !processed[refName] {
				pending = append(pending, refName)
			}
		}
		if len(pending) == 0 {
			return nil
		}
		sort.Strings(pending)
		for _, name := range pending {
			processed[name] = true
			if dm := ctx.lookupMessage(name); dm != nil {
				obj, err := buildMessageObjectSchema(dm, ctx)
				if err != nil {
					return err
				}
				defs[name] = obj
				collectDefRefs(obj, pendingMap)
			} else if de := ctx.lookupEnum(name); de != nil {
				defs[name] = buildEnumSchema(de, ctx.cfg)
			} else {
				return fmt.Errorf("proto2type: unresolved JSON Schema reference %q in %s", name, sourcePath)
			}
		}
	}
}

func collectDefRefs(node any, out map[string]bool) {
	switch val := node.(type) {
	case map[string]any:
		if ref, ok := val["$ref"].(string); ok {
			if target, trimmed := strings.CutPrefix(ref, "#/$defs/"); trimmed && target != "" {
				out[target] = true
			}
		}
		for _, child := range val {
			collectDefRefs(child, out)
		}
	case []any:
		for _, item := range val {
			collectDefRefs(item, out)
		}
	}
}
