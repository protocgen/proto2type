package generator

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// maxNestingDepth is the maximum allowed depth for nested proto messages.
// Deeply nested messages (100+ levels) could cause stack overflow; this
// guard fails gracefully with a clear error.
const maxNestingDepth = 64

// BuildDomainFile builds the IR for a single proto source file.
// It consolidates the scanning/walking logic that was previously duplicated
// across go_domain.go and rust_domain.go.
//
// NOTE: Cross-package type references (PB-3) are not yet handled. The IR
// currently processes one file at a time and uses bare PascalCase names
// for MessageTypeName/EnumTypeName. When multi-file IR support is added,
// irMessageNameFromDesc and irEnumNameFromDesc will need package-qualified
// names to disambiguate types from different proto packages.
func BuildDomainFile(file *protogen.File, opts *Options) (*DomainFile, error) {
	df := &DomainFile{
		SourcePath: file.Desc.Path(),
		Package:    string(file.Desc.Package()),
	}

	// Top-level enums.
	for _, enum := range file.Enums {
		df.Enums = append(df.Enums, buildDomainEnum(enum, "", opts))
	}

	// Top-level messages.
	for _, msg := range file.Messages {
		dm, err := buildDomainMessage(msg, "", opts, 0)
		if err != nil {
			return nil, err
		}
		if dm != nil {
			df.Messages = append(df.Messages, dm)
		}
	}

	// Services.
	for _, svc := range file.Services {
		ds := buildDomainService(svc)
		if ds != nil {
			df.Services = append(df.Services, ds)
		}
	}

	// Post-process: detect flattened name collisions (PB-4).
	// e.g. message Foo_Bar {} and message Foo { message Bar {} } both
	// flatten to "FooBar", which would produce duplicate type names.
	if err := detectNameCollisions(df); err != nil {
		return nil, err
	}

	// Post-process: detect recursive types and set NeedsBox on fields
	// that participate in type cycles (e.g. TreeNode.parent -> TreeNode).
	markRecursiveFields(df)

	return df, nil
}

// buildDomainMessage recursively builds the IR for a message and its children.
// parentName is empty for top-level messages; for nested messages it is the
// flattened parent name (e.g. "User" → nested "Settings" becomes "User_Settings").
// depth tracks the current nesting level; exceeding maxNestingDepth panics.
// Returns nil if the message is skipped.
func buildDomainMessage(msg *protogen.Message, parentName string, opts *Options, depth int) (*DomainMessage, error) {
	if depth >= maxNestingDepth {
		return nil, fmt.Errorf("proto2type: message %q exceeds maximum nesting depth of %d", msg.Desc.FullName(), maxNestingDepth)
	}
	if isMessageSkipped(msg) {
		return &DomainMessage{
			Name:     irMessageName(msg, parentName),
			FullName: string(msg.Desc.FullName()),
			Skip:     true,
		}, nil
	}

	name := irMessageName(msg, parentName)

	dm := &DomainMessage{
		Name:                name,
		FullName:            string(msg.Desc.FullName()),
		Comment:             cleanComment(string(msg.Comments.Leading)),
		ProtoMsg:            msg,
		PostgresTableName:   resolvePostgresTableName(msg, extractTableMeta(msg)),
		ValidateCELMessages: extractMessageCELMessages(msg),
	}

	dm.ProtoGoIdent = msg.GoIdent
	// Detect non-synthetic oneofs for converter warning comments.
	for _, o := range msg.Oneofs {
		if !o.Desc.IsSynthetic() {
			dm.HasNonSyntheticOneof = true
			break
		}
	}

	// Nested enums (before fields, so enum type names are available).
	for _, enum := range msg.Enums {
		dm.NestedEnums = append(dm.NestedEnums, buildDomainEnum(enum, name, opts))
	}

	// Track oneofs we've already processed.
	seenOneofs := map[string]bool{}

	for _, field := range msg.Fields {
		// Oneof members: collect into DomainOneof instead of Fields.
		if field.Oneof != nil && !field.Oneof.Desc.IsSynthetic() {
			oneofName := string(field.Oneof.Desc.Name())
			if !seenOneofs[oneofName] {
				seenOneofs[oneofName] = true
				do := buildDomainOneof(msg, field.Oneof, name, opts)
				dm.Oneofs = append(dm.Oneofs, do)
				// Insert a collapsed oneof placeholder into Fields at the
				// correct proto declaration position.
				dm.Fields = append(dm.Fields, &DomainField{
					Name:          oneofName,
					PascalName:    toPascalCase(oneofName),
					CamelName:     toCamelCase(oneofName),
					IsOneof:       true,
					OneofTypeName: do.Name,
				})
			}
			continue
		}

		if isFieldSkipped(field) {
			continue
		}

		df, err := buildDomainField(field, opts)
		if err != nil {
			return nil, err
		}
		if df.DocID {
			dm.HasDocID = true
		}
		if df.Encrypt {
			dm.HasEncryptedFields = true
		}
		if df.Computed != nil {
			dm.HasComputedFields = true
		}
		dm.Fields = append(dm.Fields, df)
	}

	// Post-build: validate computed fields reference existing string source fields.
	fieldByName := make(map[string]*DomainField, len(dm.Fields))
	for _, f := range dm.Fields {
		fieldByName[f.Name] = f
	}
	for _, f := range dm.Fields {
		if f.Computed == nil {
			continue
		}
		src, ok := fieldByName[f.Computed.Source]
		if !ok {
			return nil, fmt.Errorf("proto2type: computed field %q in %s references unknown source %q",
				f.Name, dm.FullName, f.Computed.Source)
		}
		if src.Computed != nil {
			return nil, fmt.Errorf("proto2type: computed field %q in %s references another computed field %q",
				f.Name, dm.FullName, f.Computed.Source)
		}
		if src.Kind != FieldKindScalar || src.ScalarKind != protoreflect.StringKind {
			return nil, fmt.Errorf("proto2type: computed field %q in %s: source %q must be a string scalar",
				f.Name, dm.FullName, f.Computed.Source)
		}
		if src.Repeated || src.IsMap {
			return nil, fmt.Errorf("proto2type: computed field %q in %s: source %q must not be repeated or map",
				f.Name, dm.FullName, f.Computed.Source)
		}
		if src.Optional {
			return nil, fmt.Errorf("proto2type: computed field %q in %s: source %q must not be optional (pointer types unsupported)",
				f.Name, dm.FullName, f.Computed.Source)
		}
	}

	// Nested messages (skip synthetic map-entry messages).
	for _, nested := range msg.Messages {
		if nested.Desc.IsMapEntry() {
			continue
		}
		child, err := buildDomainMessage(nested, name, opts, depth+1)
		if err != nil {
			return nil, err
		}
		if child != nil {
			dm.NestedMessages = append(dm.NestedMessages, child)
		}
	}

	return dm, nil
}

// buildDomainField builds the IR for a single field.
func buildDomainField(field *protogen.Field, opts *Options) (*DomainField, error) {
	protoName := string(field.Desc.Name())

	camelName := toCamelCase(protoName)
	if opts.Lang == "typescript" {
		camelName = string(field.Desc.JSONName())
	}

	optsMsg, ok := field.Desc.Options().(*descriptorpb.FieldOptions)
	isDeprecated := false
	if ok && optsMsg != nil {
		isDeprecated = optsMsg.GetDeprecated()
	}

	df := &DomainField{
		Name:        protoName,
		PascalName:  toPascalCase(protoName),
		CamelName:   camelName,
		ProtoNumber: int(field.Desc.Number()),
		Optional:    field.Desc.HasOptionalKeyword(),
		Repeated:    field.Desc.IsList(),
		IsMap:       field.Desc.IsMap(),

		// Annotations
		DocID:           isDocumentID(field),
		ServerTimestamp: isServerTimestamp(field),
		FieldSkip:       isFieldSkipped(field),
		NameOverride:    fieldNameOverride(field),
		Inline:          isInline(field) || (extractColumnMeta(field) != nil && extractColumnMeta(field).InlineNested),
		EnumAsString:    isEnumAsString(field, opts),
		Omitempty:       shouldOmitempty(field, opts),
		Deprecated:      isDeprecated,
		Encrypt:         validateEncrypt(field),

		FieldBehaviors:      getFieldBehaviors(field),
		ValidateConstraints: extractValidateConstraints(field),
		Comment:             cleanFieldComment(field),
		ProtoField:          field,
	}

	// Populate proto2 custom default value (if present).
	if field.Desc.HasDefault() {
		df.Proto2DefaultValue = field.Desc.Default().String()
	}

	// Populate computed field config.
	if cf := getComputedField(field); cf != nil && cf.Source != "" && cf.Transform != "" {
		switch cf.Transform {
		case "lower", "upper":
			// supported
		default:
			return nil, fmt.Errorf("proto2type: computed field %q has unsupported transform %q (supported: lower, upper)",
				protoName, cf.Transform)
		}
		if cf.Source == protoName {
			return nil, fmt.Errorf("proto2type: computed field %q references itself as source", protoName)
		}
		df.Computed = &ComputedFieldIR{
			Source:       cf.Source,
			SourcePascal: toPascalCase(cf.Source),
			Transform:    cf.Transform,
		}
	}

	df.ProtoGoName = field.GoName
	if field.Enum != nil {
		df.ProtoEnumGoIdent = field.Enum.GoIdent
	}
	if field.Message != nil {
		df.ProtoMessageGoIdent = field.Message.GoIdent
	}

	// Map fields.
	if field.Desc.IsMap() {
		df.MapKey = classifyMapPart(field.Desc.MapKey(), nil, opts)
		df.MapValue = classifyMapValue(field, opts)
		// The "outer" kind for the field itself is still Message (map entries
		// are messages), but we record FieldKindMessage to indicate it's a map.
		// Consumers check IsMap first.
		df.Kind = FieldKindMessage
		return df, nil
	}

	// Repeated and singular fields.
	kind, scalarKind := classifyField(field)
	df.Kind = kind
	df.ScalarKind = scalarKind

	if kind == FieldKindMessage {
		df.MessageTypeName = irMessageNameFromDesc(field.Desc.Message())
		df.MessageFullName = string(field.Desc.Message().FullName())
		// Track cross-file references for import generation.
		if field.Desc.Message().ParentFile() != field.Desc.ParentFile() {
			df.MessageSourcePath = string(field.Desc.Message().ParentFile().Path())
		}
	}
	if kind == FieldKindEnum {
		df.EnumTypeName = irEnumNameFromDesc(field.Desc.Enum())
		df.EnumFullName = string(field.Desc.Enum().FullName())
		df.EnumValueNames = buildEnumValueNames(field.Desc.Enum())
		if field.Desc.Enum().ParentFile() != field.Desc.ParentFile() {
			df.EnumSourcePath = string(field.Desc.Enum().ParentFile().Path())
		}
		if enumDesc := field.Desc.Enum(); enumDesc.Values().Len() > 0 {
			df.EnumDefaultName = string(enumDesc.Values().Get(0).Name())
		}
	}

	return df, nil
}

// classifyField returns the FieldKind and (for scalars) the ScalarKind.
func classifyField(field *protogen.Field) (FieldKind, protoreflect.Kind) {
	if isWellKnownTimestamp(field) {
		return FieldKindTimestamp, 0
	}
	if isWellKnownDuration(field) {
		return FieldKindDuration, 0
	}
	if isWellKnownWrapper(field) {
		return classifyWrapper(field), 0
	}
	if isWellKnownStruct(field) {
		return FieldKindStruct, 0
	}
	if isWellKnownValue(field) {
		return FieldKindValue, 0
	}
	if isWellKnownListValue(field) {
		return FieldKindListValue, 0
	}
	if isWellKnownFieldMask(field) {
		return FieldKindFieldMask, 0
	}
	if isWellKnownEmpty(field) {
		return FieldKindEmpty, 0
	}
	if isWellKnownAny(field) {
		return FieldKindAny, 0
	}
	if field.Desc.Kind() == protoreflect.MessageKind {
		return FieldKindMessage, 0
	}
	if field.Desc.Kind() == protoreflect.EnumKind {
		return FieldKindEnum, 0
	}
	return FieldKindScalar, field.Desc.Kind()
}

// classifyWrapper returns the specific wrapper FieldKind.
func classifyWrapper(field *protogen.Field) FieldKind {
	switch string(field.Desc.Message().FullName()) {
	case "google.protobuf.BoolValue":
		return FieldKindWrapperBool
	case "google.protobuf.Int32Value":
		return FieldKindWrapperInt32
	case "google.protobuf.Int64Value":
		return FieldKindWrapperInt64
	case "google.protobuf.UInt32Value":
		return FieldKindWrapperUInt32
	case "google.protobuf.UInt64Value":
		return FieldKindWrapperUInt64
	case "google.protobuf.FloatValue":
		return FieldKindWrapperFloat
	case "google.protobuf.DoubleValue":
		return FieldKindWrapperDouble
	case "google.protobuf.StringValue":
		return FieldKindWrapperString
	case "google.protobuf.BytesValue":
		return FieldKindWrapperBytes
	default:
		return FieldKindWrapperString // fallback
	}
}

// classifyMapPart classifies a map key descriptor.
func classifyMapPart(fd protoreflect.FieldDescriptor, _ *protogen.Field, _ *Options) *MapTypeInfo {
	return &MapTypeInfo{
		Kind:       FieldKindScalar,
		ScalarKind: fd.Kind(),
	}
}

// classifyMapValue classifies the value part of a map field.
func classifyMapValue(field *protogen.Field, opts *Options) *MapTypeInfo {
	valDesc := field.Desc.MapValue()
	mi := &MapTypeInfo{}

	if valDesc.Kind() == protoreflect.MessageKind {
		fullName := string(valDesc.Message().FullName())
		switch fullName {
		case "google.protobuf.Timestamp":
			mi.Kind = FieldKindTimestamp
		case "google.protobuf.Duration":
			mi.Kind = FieldKindDuration
		case "google.protobuf.Struct":
			mi.Kind = FieldKindStruct
		case "google.protobuf.Value":
			mi.Kind = FieldKindValue
		case "google.protobuf.ListValue":
			mi.Kind = FieldKindListValue
		case "google.protobuf.FieldMask":
			mi.Kind = FieldKindFieldMask
		case "google.protobuf.Empty":
			mi.Kind = FieldKindEmpty
		case "google.protobuf.Any":
			mi.Kind = FieldKindAny
		case "google.protobuf.StringValue":
			mi.Kind = FieldKindWrapperString
		case "google.protobuf.BoolValue":
			mi.Kind = FieldKindWrapperBool
		case "google.protobuf.Int32Value":
			mi.Kind = FieldKindWrapperInt32
		case "google.protobuf.Int64Value":
			mi.Kind = FieldKindWrapperInt64
		case "google.protobuf.UInt32Value":
			mi.Kind = FieldKindWrapperUInt32
		case "google.protobuf.UInt64Value":
			mi.Kind = FieldKindWrapperUInt64
		case "google.protobuf.FloatValue":
			mi.Kind = FieldKindWrapperFloat
		case "google.protobuf.DoubleValue":
			mi.Kind = FieldKindWrapperDouble
		case "google.protobuf.BytesValue":
			mi.Kind = FieldKindWrapperBytes
		default:
			mi.Kind = FieldKindMessage
			mi.MessageTypeName = irMessageNameFromDesc(valDesc.Message())
			mi.MessageFullName = fullName
			if valDesc.Message().ParentFile() != field.Desc.ParentFile() {
				mi.SourcePath = string(valDesc.Message().ParentFile().Path())
			}
			// Store the GoIdent so Go converters can produce qualified refs (e.g. pb.Settings).
			// field.Message is the map entry; its Fields[1] is the value field.
			if len(field.Message.Fields) > 1 && field.Message.Fields[1].Message != nil {
				mi.ProtoGoIdent = field.Message.Fields[1].Message.GoIdent
			}
		}
		return mi
	}

	if valDesc.Kind() == protoreflect.EnumKind {
		mi.Kind = FieldKindEnum
		mi.EnumTypeName = irEnumNameFromDesc(valDesc.Enum())
		mi.EnumFullName = string(valDesc.Enum().FullName())
		if valDesc.Enum().ParentFile() != field.Desc.ParentFile() {
			mi.SourcePath = string(valDesc.Enum().ParentFile().Path())
		}
		return mi
	}

	mi.Kind = FieldKindScalar
	mi.ScalarKind = valDesc.Kind()
	return mi
}

// buildDomainEnum builds the IR for a proto enum.
func buildDomainEnum(enum *protogen.Enum, parentName string, opts *Options) *DomainEnum {
	enumName := toPascalCase(string(enum.Desc.Name()))
	if parentName != "" {
		enumName = parentName + enumName
	}

	de := &DomainEnum{
		Name:     enumName,
		FullName: string(enum.Desc.FullName()),
		Comment:  cleanComment(string(enum.Comments.Leading)),
	}

	for i, val := range enum.Values {
		num := val.Desc.Number()
		valName := stripEnumPrefix(enumName, string(val.Desc.Name()))
		if opts.Lang == "typescript" {
			valName = string(val.Desc.Name())
		}
		de.Values = append(de.Values, &DomainEnumValue{
			Name:      valName,
			ProtoName: string(val.Desc.Name()),
			Number:    int32(num),
			IsDefault: i == 0 && num == 0,
			Comment:   cleanComment(string(val.Comments.Leading)),
		})
	}

	return de
}

// buildDomainOneof builds the IR for a oneof group.
func buildDomainOneof(msg *protogen.Message, oneof *protogen.Oneof, msgIRName string, opts *Options) *DomainOneof {
	oneofPascal := toPascalCase(string(oneof.Desc.Name()))

	do := &DomainOneof{
		Name:        msgIRName + oneofPascal,
		FieldName:   string(oneof.Desc.Name()),
		ProtoGoName: oneof.GoName,
		Required:    extractOneofRequired(oneof),
		Comment:     cleanComment(string(oneof.Comments.Leading)),
	}

	for _, field := range oneof.Fields {
		kind, scalarKind := classifyField(field)
		variant := &OneofVariant{
			Name:         toPascalCase(string(field.Desc.Name())),
			ProtoName:    string(field.Desc.Name()),
			Kind:         kind,
			ScalarKind:   scalarKind,
			ProtoGoIdent: field.GoIdent,
			ProtoGoName:  field.GoName,
			NameOverride: fieldNameOverride(field),
			ColumnMeta:   extractColumnMeta(field),
			Comment:      cleanFieldComment(field),
			ProtoField:   field,
		}

		switch kind {
		case FieldKindMessage:
			variant.TypeName = irMessageNameFromDesc(field.Desc.Message())
			variant.MessageFullName = string(field.Desc.Message().FullName())
			variant.ProtoMessageGoIdent = field.Message.GoIdent
			if field.Desc.Message().ParentFile() != field.Desc.ParentFile() {
				variant.SourcePath = string(field.Desc.Message().ParentFile().Path())
			}
		case FieldKindEnum:
			variant.ProtoEnumGoIdent = field.Enum.GoIdent
			variant.EnumFullName = string(field.Desc.Enum().FullName())
			variant.EnumValueNames = buildEnumValueNames(field.Desc.Enum())
			if isEnumAsString(field, opts) {
				variant.EnumAsString = true
			} else {
				variant.TypeName = irEnumNameFromDesc(field.Desc.Enum())
			}
			if field.Desc.Enum().ParentFile() != field.Desc.ParentFile() {
				variant.SourcePath = string(field.Desc.Enum().ParentFile().Path())
			}
		}

		do.Variants = append(do.Variants, variant)

		// Extract buf.validate constraints for oneof variant fields.
		if vc := extractValidateConstraints(field); vc != nil && vc.HasConstraints() {
			variant.ValidateConstraints = vc
		}
	}

	return do
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// irMessageName returns the flattened IR name for a message.
// Top-level: PascalCase(name). Nested: ParentChild (PascalCase concat).
func irMessageName(msg *protogen.Message, parentName string) string {
	name := toPascalCase(string(msg.Desc.Name()))
	if parentName != "" {
		return parentName + name
	}
	return name
}

// irMessageNameFromDesc builds the IR name from a MessageDescriptor,
// using PascalCase concatenation for nested types (e.g. OrganizationDepartment).
func irMessageNameFromDesc(md protoreflect.MessageDescriptor) string {
	parent, ok := md.Parent().(protoreflect.MessageDescriptor)
	if !ok {
		return toPascalCase(string(md.Name()))
	}
	return irMessageNameFromDesc(parent) + toPascalCase(string(md.Name()))
}

// cleanComment trims whitespace from a proto comment string and sanitises
// sequences that could break block-comment syntax (e.g. Kotlin's /** */).
func cleanComment(s string) string {
	s = strings.TrimSpace(s)
	// Strip proto comment line prefixes (e.g. "// Foo" → "Foo").
	// protogen.Comments may include the "// " prefix per line.
	var cleaned []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "// ") {
			line = strings.TrimPrefix(line, "// ")
		} else {
			line = strings.TrimPrefix(line, "//")
		}
		cleaned = append(cleaned, line)
	}
	s = strings.TrimSpace(strings.Join(cleaned, "\n"))
	// Prevent a proto comment containing "*/" from prematurely closing
	// a generated block comment (SEC-1).
	s = strings.ReplaceAll(s, "*/", "* /")
	return s
}

// cleanFieldComment extracts and cleans the leading comment from a proto field.
func cleanFieldComment(field *protogen.Field) string {
	return cleanComment(string(field.Comments.Leading))
}

// irEnumNameFromDesc builds the IR name from an EnumDescriptor,
// using PascalCase concatenation for nested types.
func irEnumNameFromDesc(ed protoreflect.EnumDescriptor) string {
	parent, ok := ed.Parent().(protoreflect.MessageDescriptor)
	if !ok {
		return toPascalCase(string(ed.Name()))
	}
	return irMessageNameFromDesc(parent) + toPascalCase(string(ed.Name()))
}

// ---------------------------------------------------------------------------
// Flattened name collision detection
// ---------------------------------------------------------------------------

// detectNameCollisions walks all messages and enums in the IR and returns an error if
// two types produce the same flattened name or the same resolved PostgreSQL table name.
// This catches cases like:
//
//	message Foo_Bar {}          → "FooBar"
//	message Foo { message Bar {} } → "FooBar"   (collision!)
func detectNameCollisions(df *DomainFile) error {
	// name → proto full name of the first type that claimed it.
	seen := make(map[string]string)

	if err := collectMessageNames(df.Messages, seen); err != nil {
		return err
	}

	for _, e := range df.Enums {
		if err := recordName(seen, e.Name, e.FullName); err != nil {
			return err
		}
	}

	seenTables := make(map[string]*DomainMessage)
	isLakehouse := domainMessagesHaveLakehouseMeta(df.Messages)
	if err := collectPostgresTableNames(df.Messages, seenTables, isLakehouse); err != nil {
		return err
	}
	return nil
}

func domainMessagesHaveLakehouseMeta(msgs []*DomainMessage) bool {
	for _, msg := range msgs {
		if msg.Skip {
			continue
		}
		if messageHasLakehouseTableMeta(extractDorisTableMeta(msg.ProtoMsg)) {
			return true
		}
	}
	return false
}

// collectPostgresTableNames recursively checks that no two messages in msgs resolve
// to the same physical PostgreSQL table name within the same schema when table metadata is present.
func collectPostgresTableNames(msgs []*DomainMessage, seen map[string]*DomainMessage, isLakehouse bool) error {
	for _, msg := range msgs {
		if msg.Skip {
			continue
		}
		if msg.PostgresTableName != "" {
			meta := extractTableMeta(msg.ProtoMsg)
			schemaName := resolvePostgresTableCollisionSchema(isLakehouse, meta)
			key := postgresResolvedSchemaTableKey(schemaName, msg.PostgresTableName)
			if prev, ok := seen[key]; ok && prev.FullName != msg.FullName {
				if meta != nil || extractTableMeta(prev.ProtoMsg) != nil {
					return fmt.Errorf("proto2type: PostgreSQL table name collision in schema %q — %q and %q both resolve to %q",
						schemaName, msg.FullName, prev.FullName, msg.PostgresTableName)
				}
			} else {
				seen[key] = msg
			}
		}
		if err := collectPostgresTableNames(msg.NestedMessages, seen, isLakehouse); err != nil {
			return err
		}
	}
	return nil
}

// collectMessageNames recursively collects message (and nested enum) names,
// panicking on duplicates.
func collectMessageNames(msgs []*DomainMessage, seen map[string]string) error {
	for _, msg := range msgs {
		if msg.Skip {
			continue
		}
		if err := recordName(seen, msg.Name, msg.FullName); err != nil {
			return err
		}

		// Nested enums inside this message.
		for _, e := range msg.NestedEnums {
			if err := recordName(seen, e.Name, e.FullName); err != nil {
				return err
			}
		}

		if err := collectMessageNames(msg.NestedMessages, seen); err != nil {
			return err
		}
	}
	return nil
}

// recordName checks if name is already in seen and panics with a collision
// error if so; otherwise it records it.
func recordName(seen map[string]string, name, fullName string) error {
	if prev, ok := seen[name]; ok {
		return fmt.Errorf("proto2type: name collision — %q and %q both flatten to %q", fullName, prev, name)
	}
	seen[name] = fullName
	return nil
}

// ---------------------------------------------------------------------------
// Recursive type detection
// ---------------------------------------------------------------------------

// markRecursiveFields detects message types that are part of recursive cycles
// and sets NeedsBox=true on singular message fields that reference them.
//
// Algorithm: build a directed graph (message name → set of referenced message
// names from singular fields), then for each message check if any singular
// field type is reachable back to the containing message via DFS.
// Repeated fields and map values don't need Box because Vec/HashMap already
// provide heap indirection.
func markRecursiveFields(df *DomainFile) {
	// Build adjacency list: message name → set of singular message-typed field names.
	// We only consider singular (non-repeated, non-map) message fields because
	// Vec<T> and HashMap<K,V> already break the infinite-size struct.
	adj := make(map[string][]string)
	collectEdges(df.Messages, adj)

	// Mark fields whose type can reach back to the containing message.
	markFieldsInMessages(df.Messages, adj)
}

// collectEdges recursively gathers singular message-field edges into adj.
func collectEdges(msgs []*DomainMessage, adj map[string][]string) {
	for _, msg := range msgs {
		if msg.Skip {
			continue
		}
		for _, f := range msg.Fields {
			if f.Kind == FieldKindMessage && !f.Repeated && !f.IsMap {
				adj[msg.Name] = append(adj[msg.Name], f.MessageTypeName)
			}
		}
		// Oneof variants with message types also need edges.
		for _, o := range msg.Oneofs {
			for _, v := range o.Variants {
				if v.Kind == FieldKindMessage {
					adj[msg.Name] = append(adj[msg.Name], v.TypeName)
				}
			}
		}
		collectEdges(msg.NestedMessages, adj)
	}
}

// canReachSelf returns true if 'target' is reachable from 'current' via the
// adjacency list. Uses DFS with a visited set to avoid infinite loops.
func canReachSelf(target, current string, adj map[string][]string, visited map[string]bool) bool {
	for _, next := range adj[current] {
		if next == target {
			return true
		}
		if visited[next] {
			continue
		}
		visited[next] = true
		if canReachSelf(target, next, adj, visited) {
			return true
		}
	}
	return false
}

// markFieldsInMessages sets NeedsBox on singular message fields where the
// field's type can reach back to the containing message via the type graph.
//
// Optimization: precompute the set of all message names that participate in
// any cycle (O(V+E)), then for each field just check if both the containing
// message and the field's type are in the recursive set and connected.
func markFieldsInMessages(msgs []*DomainMessage, adj map[string][]string) {
	// Precompute: which messages are in any cycle?
	recursive := findRecursiveMessages(adj)

	markFieldsWithRecursiveSet(msgs, adj, recursive)
}

// findRecursiveMessages returns the set of message names that are part of
// at least one cycle in the type graph. Uses iterative DFS with coloring:
// WHITE (unvisited), GRAY (in progress), BLACK (done).
func findRecursiveMessages(adj map[string][]string) map[string]bool {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int)
	recursive := make(map[string]bool)

	// Stack entry for iterative DFS
	type frame struct {
		node string
		idx  int // index into adj[node]
	}

	for startNode := range adj {
		if color[startNode] != white {
			continue
		}

		stack := []frame{{node: startNode, idx: 0}}
		color[startNode] = gray

		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			neighbors := adj[top.node]

			if top.idx >= len(neighbors) {
				color[top.node] = black
				stack = stack[:len(stack)-1]
				continue
			}

			next := neighbors[top.idx]
			top.idx++

			switch color[next] {
			case white:
				color[next] = gray
				stack = append(stack, frame{node: next, idx: 0})
			case gray:
				// Found a cycle — mark all nodes on the stack from 'next' onward.
				marking := false
				for _, f := range stack {
					if f.node == next {
						marking = true
					}
					if marking {
						recursive[f.node] = true
					}
				}
			}
		}
	}

	return recursive
}

// markFieldsWithRecursiveSet marks NeedsBox on fields using the precomputed
// recursive set. A field needs Box if both the containing message and the
// field's target type are in the recursive set AND the target can reach back.
func markFieldsWithRecursiveSet(msgs []*DomainMessage, adj map[string][]string, recursive map[string]bool) {
	visited := make(map[string]bool)
	for _, msg := range msgs {
		if msg.Skip {
			continue
		}
		// Only run expensive reachability if this message is in a cycle.
		if recursive[msg.Name] {
			for _, f := range msg.Fields {
				if f.Kind == FieldKindMessage && !f.Repeated && !f.IsMap {
					if recursive[f.MessageTypeName] {
						clear(visited)
						if canReachSelf(msg.Name, f.MessageTypeName, adj, visited) {
							f.NeedsBox = true
						}
					}
				}
			}
			for _, o := range msg.Oneofs {
				for _, v := range o.Variants {
					if v.Kind == FieldKindMessage && recursive[v.TypeName] {
						clear(visited)
						if canReachSelf(msg.Name, v.TypeName, adj, visited) {
							v.NeedsBox = true
						}
					}
				}
			}
		}
		markFieldsWithRecursiveSet(msg.NestedMessages, adj, recursive)
	}
}

// buildDomainService builds the IR for a single proto service.
func buildDomainService(svc *protogen.Service) *DomainService {
	ds := &DomainService{
		Name:     svc.GoName,
		FullName: string(svc.Desc.FullName()),
		Comment:  cleanComment(svc.Comments.Leading.String()),
	}

	for _, method := range svc.Methods {
		dm := &DomainMethod{
			Name:            method.GoName,
			Comment:         cleanComment(method.Comments.Leading.String()),
			InputType:       irMessageNameFromDesc(method.Input.Desc),
			OutputType:      irMessageNameFromDesc(method.Output.Desc),
			ClientStreaming: method.Desc.IsStreamingClient(),
			ServerStreaming: method.Desc.IsStreamingServer(),
		}
		if method.Input.Desc.ParentFile() != svc.Desc.ParentFile() {
			dm.InputSourcePath = string(method.Input.Desc.ParentFile().Path())
		}
		if method.Output.Desc.ParentFile() != svc.Desc.ParentFile() {
			dm.OutputSourcePath = string(method.Output.Desc.ParentFile().Path())
		}
		ds.Methods = append(ds.Methods, dm)
	}

	return ds
}

// buildEnumValueNames maps proto enum numeric values to their proto names.
func buildEnumValueNames(enumDesc protoreflect.EnumDescriptor) map[int32]string {
	if enumDesc == nil || enumDesc.Values().Len() == 0 {
		return nil
	}
	names := make(map[int32]string, enumDesc.Values().Len())
	for i := 0; i < enumDesc.Values().Len(); i++ {
		ev := enumDesc.Values().Get(i)
		names[int32(ev.Number())] = string(ev.Name())
	}
	return names
}
