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
	preset               string
	isOpenAIStrict       bool
	isGemini             bool
	isLLMTool            bool
	emitSchemaURI        bool
	hasAdditionalProp    bool
	additionalPropVal    bool
	fieldNames           string
	int64Style           string
	enumStyle            string
	emitValidation       bool
	excludeOutputOnly    bool
	inferRequired        bool
	omitUnspecifiedEnums bool
	inlineRefs           bool
	excludeTypes         map[string]bool
}

type jsContext struct {
	cfg              resolvedJSONSchemaConfig
	msgsByFullName   map[string]*DomainMessage
	enumsByFullName  map[string]*DomainEnum
	defKeyByFullName map[string]string
	fullNameByDefKey map[string]string
	rootFullName     string
	inlineAncestors  map[string]bool
	inlineDepth      int
	inlineExpansions int
}

func newJSContext(
	localMsgs []*DomainMessage,
	localEnums []*DomainEnum,
	extMsgs map[string]*DomainMessage,
	extEnums map[string]*DomainEnum,
	rootMsg *DomainMessage,
	cfg resolvedJSONSchemaConfig,
) *jsContext {
	msgsByFull := make(map[string]*DomainMessage, len(localMsgs)+len(extMsgs))
	enumsByFull := make(map[string]*DomainEnum, len(localEnums)+len(extEnums))
	shortCounts := make(map[string]int, len(localMsgs)+len(localEnums)+len(extMsgs)+len(extEnums))

	for _, m := range localMsgs {
		if m.Skip {
			continue
		}
		msgsByFull[m.FullName] = m
		shortCounts[m.Name]++
	}
	for _, e := range localEnums {
		enumsByFull[e.FullName] = e
		shortCounts[e.Name]++
	}

	extMsgKeys := make([]string, 0, len(extMsgs))
	for fullName, m := range extMsgs {
		if m == nil || m.Skip {
			continue
		}
		if _, exists := msgsByFull[fullName]; exists {
			continue
		}
		msgsByFull[fullName] = m
		shortCounts[m.Name]++
		extMsgKeys = append(extMsgKeys, fullName)
	}
	sort.Strings(extMsgKeys)

	extEnumKeys := make([]string, 0, len(extEnums))
	for fullName, e := range extEnums {
		if e == nil {
			continue
		}
		if _, exists := enumsByFull[fullName]; exists {
			continue
		}
		enumsByFull[fullName] = e
		shortCounts[e.Name]++
		extEnumKeys = append(extEnumKeys, fullName)
	}
	sort.Strings(extEnumKeys)

	defKeyByFull := make(map[string]string, len(msgsByFull)+len(enumsByFull))
	fullNameByDefKey := make(map[string]string, len(msgsByFull)+len(enumsByFull))
	usedDefKeys := make(map[string]bool, len(msgsByFull)+len(enumsByFull))

	assignUniqueKey := func(fullName, preferred string) {
		key := preferred
		if usedDefKeys[key] {
			base := fullName
			if base == "" {
				base = preferred
			}
			key = base
			for suffix := 2; usedDefKeys[key]; suffix++ {
				key = fmt.Sprintf("%s_%d", base, suffix)
			}
		}
		usedDefKeys[key] = true
		defKeyByFull[fullName] = key
		fullNameByDefKey[key] = fullName
	}

	for _, m := range localMsgs {
		if m.Skip {
			continue
		}
		assignUniqueKey(m.FullName, m.Name)
	}
	for _, e := range localEnums {
		assignUniqueKey(e.FullName, e.Name)
	}

	for _, fullName := range extMsgKeys {
		preferred := msgsByFull[fullName].Name
		if shortCounts[preferred] > 1 {
			preferred = fullName
		}
		assignUniqueKey(fullName, preferred)
	}
	for _, fullName := range extEnumKeys {
		preferred := enumsByFull[fullName].Name
		if shortCounts[preferred] > 1 {
			preferred = fullName
		}
		assignUniqueKey(fullName, preferred)
	}

	rootFullName := ""
	inlineAncestors := make(map[string]bool)
	if rootMsg != nil {
		rootFullName = rootMsg.FullName
		if cfg.inlineRefs {
			inlineAncestors[rootFullName] = true
		}
	}

	return &jsContext{
		cfg:              cfg,
		msgsByFullName:   msgsByFull,
		enumsByFullName:  enumsByFull,
		defKeyByFullName: defKeyByFull,
		fullNameByDefKey: fullNameByDefKey,
		rootFullName:     rootFullName,
		inlineAncestors:  inlineAncestors,
	}
}

func (c *jsContext) defKeyForFullName(fullName string) string {
	return c.defKeyByFullName[fullName]
}

func (c *jsContext) lookupMessageByDefKey(defKey string) *DomainMessage {
	fullName, ok := c.fullNameByDefKey[defKey]
	if !ok {
		return nil
	}
	return c.msgsByFullName[fullName]
}

func (c *jsContext) lookupEnumByDefKey(defKey string) *DomainEnum {
	fullName, ok := c.fullNameByDefKey[defKey]
	if !ok {
		return nil
	}
	return c.enumsByFullName[fullName]
}

func (c *jsContext) lookupEnumByFullName(fullName string) *DomainEnum {
	return c.enumsByFullName[fullName]
}

func resolveJSONSchemaConfig(opts *Options) resolvedJSONSchemaConfig {
	preset := opts.JSONSchemaPreset
	if preset == "" {
		preset = "draft2020-12"
	}
	isOpenAIStrict := preset == "openai-strict"
	isGemini := preset == "gemini"
	isLLMTool := preset == "llm-tool"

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
		if isOpenAIStrict || isGemini || isLLMTool {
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
		if isLLMTool {
			int64Style = "string"
		} else {
			int64Style = "integer"
		}
	}
	enumStyle := opts.JSONSchemaEnumStyle
	if enumStyle == "" {
		if isLLMTool {
			enumStyle = "proto"
		} else {
			enumStyle = "short"
		}
	}

	inferRequired := opts.JSONSchemaInferRequired == "true" || (opts.JSONSchemaInferRequired == "" && isLLMTool)
	omitUnspecifiedEnums := opts.JSONSchemaOmitUnspecifiedEnums == "true" ||
		(opts.JSONSchemaOmitUnspecifiedEnums == "" && (isLLMTool || enumStyle == "short"))
	inlineRefs := opts.JSONSchemaInlineRefs == "true" || (opts.JSONSchemaInlineRefs == "" && isLLMTool)

	var excludeTypes map[string]bool
	if opts.JSONSchemaExcludeTypes != "" {
		excludeTypes = make(map[string]bool)
		parts := strings.FieldsFunc(opts.JSONSchemaExcludeTypes, func(r rune) bool {
			return r == ',' || r == '+' || r == ';'
		})
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				excludeTypes[trimmed] = true
			}
		}
	}

	return resolvedJSONSchemaConfig{
		preset:               preset,
		isOpenAIStrict:       isOpenAIStrict,
		isGemini:             isGemini,
		isLLMTool:            isLLMTool,
		emitSchemaURI:        preset == "draft2020-12",
		hasAdditionalProp:    hasAdditionalProp,
		additionalPropVal:    additionalPropVal,
		fieldNames:           fieldNames,
		int64Style:           int64Style,
		enumStyle:            enumStyle,
		emitValidation:       opts.Validate != "false",
		excludeOutputOnly:    opts.JSONSchemaExcludeOutputOnly || isLLMTool,
		inferRequired:        inferRequired,
		omitUnspecifiedEnums: omitUnspecifiedEnums,
		inlineRefs:           inlineRefs,
		excludeTypes:         excludeTypes,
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

	localMsgs, localEnums := indexDomainFile(ir)
	extMsgs, extEnums := indexImportedFiles(gen, file, opts)

	cfg := resolveJSONSchemaConfig(opts)

	if opts.JSONSchemaRootMessage != "" {
		rootMsg := findJSONSchemaRootMessage(localMsgs, opts.JSONSchemaRootMessage)
		if rootMsg == nil {
			return fmt.Errorf("proto2type: jsonschema_root_message %q not found in %s", opts.JSONSchemaRootMessage, file.Desc.Path())
		}
		outFile, err := resolveJSONSchemaOutputFile(file.Desc.Path(), opts.OutputFile)
		if err != nil {
			return err
		}
		doc, err := buildRootMessageSchema(ir.SourcePath, rootMsg, localMsgs, localEnums, extMsgs, extEnums, cfg)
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
			doc, err := buildRootMessageSchema(ir.SourcePath, m, localMsgs, localEnums, extMsgs, extEnums, cfg)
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
		doc, err := buildRootMessageSchema(ir.SourcePath, topLevelMsgs[0], localMsgs, localEnums, extMsgs, extEnums, cfg)
		if err != nil {
			return err
		}
		return emitJSONSchemaFile(gen, outFile, doc)
	}

	if cfg.isOpenAIStrict {
		return fmt.Errorf("proto2type: jsonschema_preset=openai-strict requires an object root; specify jsonschema_root_message or jsonschema_per_message=true for %s", file.Desc.Path())
	}

	doc, err := buildBundleSchema(ir, localMsgs, localEnums, extMsgs, extEnums, cfg)
	if err != nil {
		return err
	}
	return emitJSONSchemaFile(gen, outFile, doc)
}

func indexDomainFile(ir *DomainFile) ([]*DomainMessage, []*DomainEnum) {
	flattened := flattenMessages(ir.Messages)
	localMsgs := make([]*DomainMessage, 0, len(flattened))
	localEnums := make([]*DomainEnum, 0, len(ir.Enums))
	localEnums = append(localEnums, ir.Enums...)
	for _, m := range flattened {
		if m.Skip {
			continue
		}
		localMsgs = append(localMsgs, m)
		localEnums = append(localEnums, m.NestedEnums...)
	}
	return localMsgs, localEnums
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
				mList, eList := indexDomainFile(impIR)
				for _, m := range mList {
					if _, exists := extMsgs[m.FullName]; !exists {
						extMsgs[m.FullName] = m
					}
				}
				for _, e := range eList {
					if _, exists := extEnums[e.FullName]; !exists {
						extEnums[e.FullName] = e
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
	localMsgs []*DomainMessage,
	localEnums []*DomainEnum,
	extMsgs map[string]*DomainMessage,
	extEnums map[string]*DomainEnum,
	cfg resolvedJSONSchemaConfig,
) (map[string]any, error) {
	ctx := newJSContext(localMsgs, localEnums, extMsgs, extEnums, rootMsg, cfg)

	doc, err := buildMessageObjectSchema(rootMsg, ctx)
	if err != nil {
		return nil, err
	}
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = rootMsg.Name
	if _, hasDesc := doc["description"]; !hasDesc && rootMsg.Comment != "" {
		doc["description"] = rootMsg.Comment
	}

	if !cfg.inlineRefs {
		defs := make(map[string]any)
		processed := map[string]bool{}
		if err := resolveTransitiveDefs(sourcePath, doc, defs, processed, ctx); err != nil {
			return nil, err
		}
		if len(defs) > 0 {
			doc["$defs"] = defs
		}
	}
	return doc, nil
}

func buildBundleSchema(
	ir *DomainFile,
	localMsgs []*DomainMessage,
	localEnums []*DomainEnum,
	extMsgs map[string]*DomainMessage,
	extEnums map[string]*DomainEnum,
	cfg resolvedJSONSchemaConfig,
) (map[string]any, error) {
	ctx := newJSContext(localMsgs, localEnums, extMsgs, extEnums, nil, cfg)

	doc := make(map[string]any, 3)
	if cfg.emitSchemaURI {
		doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	}
	doc["title"] = ir.SourcePath

	defs := make(map[string]any, len(localMsgs)+len(localEnums))
	processed := make(map[string]bool, len(localMsgs)+len(localEnums))
	for _, m := range localMsgs {
		if m.Skip {
			continue
		}
		defKey := ctx.defKeyForFullName(m.FullName)
		processed[defKey] = true
		obj, err := buildMessageObjectSchema(m, ctx)
		if err != nil {
			return nil, err
		}
		defs[defKey] = obj
	}
	for _, e := range localEnums {
		defKey := ctx.defKeyForFullName(e.FullName)
		processed[defKey] = true
		defs[defKey] = buildEnumSchema(e, cfg)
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
		for _, defKey := range pending {
			processed[defKey] = true
			if dm := ctx.lookupMessageByDefKey(defKey); dm != nil {
				obj, err := buildMessageObjectSchema(dm, ctx)
				if err != nil {
					return err
				}
				defs[defKey] = obj
				collectDefRefs(obj, pendingMap)
			} else if de := ctx.lookupEnumByDefKey(defKey); de != nil {
				defs[defKey] = buildEnumSchema(de, ctx.cfg)
			} else {
				return fmt.Errorf("proto2type: unresolved JSON Schema reference %q in %s", defKey, sourcePath)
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
