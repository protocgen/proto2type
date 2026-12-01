package generator

import (
	"fmt"
	"strings"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func buildMessageObjectSchema(m *DomainMessage, ctx *jsContext) (map[string]any, error) {
	obj := map[string]any{
		"type": "object",
	}
	if m.Comment != "" {
		obj["description"] = m.Comment
	}
	if ctx.cfg.hasAdditionalProp {
		obj["additionalProperties"] = ctx.cfg.additionalPropVal
	}

	properties := make(map[string]any, len(m.Fields))
	claimedProps := make(map[string]string, len(m.Fields))
	var required []string
	var propertyOrdering []string
	var oneofNotRules []any

	for _, f := range m.Fields {
		if f.Computed != nil {
			continue
		}
		if f.IsOneof {
			oo := findOneof(m, f.OneofTypeName)
			var activeVariants []string
			for _, v := range oo.Variants {
				if ctx.cfg.excludeOutputOnly && isOneofVariantOutputOnly(v) {
					continue
				}
				propName := resolveJSONSchemaFieldName(v.ProtoName, toCamelCase(v.ProtoName), v.NameOverride, ctx.cfg.fieldNames)
				if prevField, exists := claimedProps[propName]; exists {
					return nil, fmt.Errorf("proto2type: message %s has duplicate JSON property name %q from proto fields %q and %q", m.Name, propName, prevField, v.ProtoName)
				}
				claimedProps[propName] = v.ProtoName

				enumFull := variantEnumFullName(v)
				varField := &DomainField{
					Name:                v.ProtoName,
					CamelName:           toCamelCase(v.ProtoName),
					Kind:                v.Kind,
					ScalarKind:          v.ScalarKind,
					MessageTypeName:     v.TypeName,
					EnumTypeName:        v.TypeName,
					EnumFullName:        enumFull,
					ValidateConstraints: v.ValidateConstraints,
				}
				propSchema, err := buildSingularSchema(m.Name+"."+v.ProtoName, varField.Kind, varField.ScalarKind, variantMessageFullName(v), enumFull, ctx)
				if err != nil {
					return nil, err
				}
				if err := applyJSONSchemaConstraints(propSchema, varField, v.ValidateConstraints, ctx); err != nil {
					return nil, err
				}
				if ctx.cfg.isOpenAIStrict {
					propSchema = makeNullableSchema(propSchema)
					required = append(required, propName)
				}
				properties[propName] = propSchema
				propertyOrdering = append(propertyOrdering, propName)
				activeVariants = append(activeVariants, propName)
			}
			if len(activeVariants) >= 2 {
				if ctx.cfg.preset != "draft2020-12" {
					return nil, fmt.Errorf("proto2type: message %s has oneof %q with multiple variants, which cannot enforce mutual exclusion under jsonschema_preset=%s", m.Name, oo.FieldName, ctx.cfg.preset)
				}
				for i := 0; i < len(activeVariants); i++ {
					for j := i + 1; j < len(activeVariants); j++ {
						oneofNotRules = append(oneofNotRules, map[string]any{
							"not": map[string]any{
								"required": []string{activeVariants[i], activeVariants[j]},
							},
						})
					}
				}
			}
			continue
		}
		if ctx.cfg.excludeOutputOnly && f.IsOutputOnly() {
			continue
		}

		propName := resolveJSONSchemaFieldName(f.Name, f.CamelName, f.NameOverride, ctx.cfg.fieldNames)
		if prevField, exists := claimedProps[propName]; exists {
			return nil, fmt.Errorf("proto2type: message %s has duplicate JSON property name %q from proto fields %q and %q", m.Name, propName, prevField, f.Name)
		}
		claimedProps[propName] = f.Name

		isExplicitReq := f.IsRequired() || (f.ValidateConstraints != nil && f.ValidateConstraints.Required)

		propSchema, err := buildFieldSchema(m.Name, f, ctx)
		if err != nil {
			return nil, err
		}

		if isExplicitReq && !f.Repeated && f.Kind.IsWrapper() {
			stripNullFromSchema(propSchema)
		} else if ctx.cfg.isOpenAIStrict && !isExplicitReq && (f.Optional || !f.Repeated) {
			propSchema = makeNullableSchema(propSchema)
		}

		attachFieldMetadata(propSchema, f, ctx)

		properties[propName] = propSchema
		propertyOrdering = append(propertyOrdering, propName)

		if ctx.cfg.isOpenAIStrict || isExplicitReq {
			required = append(required, propName)
		}
	}

	obj["properties"] = properties
	if len(required) > 0 || ctx.cfg.isOpenAIStrict {
		if required == nil {
			required = []string{}
		}
		obj["required"] = required
	}
	if len(oneofNotRules) > 0 {
		obj["allOf"] = oneofNotRules
	}
	if ctx.cfg.isGemini && len(propertyOrdering) > 0 {
		obj["propertyOrdering"] = propertyOrdering
	}
	return obj, nil
}

func fieldMessageFullName(f *DomainField) string {
	if f != nil && f.ProtoField != nil && f.ProtoField.Desc.Message() != nil {
		return string(f.ProtoField.Desc.Message().FullName())
	}
	if f != nil {
		return f.MessageTypeName
	}
	return ""
}

func mapValueMessageFullName(f *DomainField) string {
	if f != nil && f.ProtoField != nil && f.ProtoField.Desc.IsMap() && f.ProtoField.Desc.MapValue().Message() != nil {
		return string(f.ProtoField.Desc.MapValue().Message().FullName())
	}
	if f != nil && f.MapValue != nil {
		return f.MapValue.MessageTypeName
	}
	return ""
}

func mapValueEnumFullName(f *DomainField) string {
	if f != nil && f.MapValue != nil && f.MapValue.EnumFullName != "" {
		return f.MapValue.EnumFullName
	}
	if f != nil && f.ProtoField != nil && f.ProtoField.Desc.IsMap() && f.ProtoField.Desc.MapValue().Enum() != nil {
		return string(f.ProtoField.Desc.MapValue().Enum().FullName())
	}
	if f != nil && f.MapValue != nil {
		return f.MapValue.EnumTypeName
	}
	return ""
}

func fieldEnumFullName(f *DomainField) string {
	if f != nil && f.EnumFullName != "" {
		return f.EnumFullName
	}
	if f != nil && f.ProtoField != nil && f.ProtoField.Desc.Enum() != nil {
		return string(f.ProtoField.Desc.Enum().FullName())
	}
	if f != nil {
		return f.EnumTypeName
	}
	return ""
}

func variantMessageFullName(v *OneofVariant) string {
	if v != nil && v.ProtoField != nil && v.ProtoField.Desc.Message() != nil {
		return string(v.ProtoField.Desc.Message().FullName())
	}
	if v != nil {
		return v.TypeName
	}
	return ""
}

func variantEnumFullName(v *OneofVariant) string {
	if v != nil && v.EnumFullName != "" {
		return v.EnumFullName
	}
	if v != nil && v.ProtoField != nil && v.ProtoField.Desc.Enum() != nil {
		return string(v.ProtoField.Desc.Enum().FullName())
	}
	if v != nil {
		return v.TypeName
	}
	return ""
}

func isOneofVariantOutputOnly(v *OneofVariant) bool {
	if v == nil || v.ProtoField == nil {
		return false
	}
	for _, b := range getFieldBehaviors(v.ProtoField) {
		if b == annotations.FieldBehavior_OUTPUT_ONLY {
			return true
		}
	}
	return false
}

func resolveJSONSchemaFieldName(snakeName, camelName, override, fieldNamesMode string) string {
	if override != "" {
		return override
	}
	if fieldNamesMode == "camelCase" && camelName != "" {
		return camelName
	}
	return snakeName
}

func attachFieldMetadata(propSchema map[string]any, f *DomainField, ctx *jsContext) {
	// OpenAI strict mode forbids keywords adjacent to a bare $ref object.
	if ctx.cfg.isOpenAIStrict {
		if _, isBareRef := propSchema["$ref"]; isBareRef {
			return
		}
	}
	if f.Comment != "" {
		propSchema["description"] = f.Comment
	}
	if ctx.cfg.preset == "draft2020-12" {
		if f.IsOutputOnly() {
			propSchema["readOnly"] = true
		}
		if f.Deprecated {
			propSchema["deprecated"] = true
		}
	}
}

func buildFieldSchema(msgName string, f *DomainField, ctx *jsContext) (map[string]any, error) {
	fieldLabel := msgName + "." + f.Name
	if f.IsMap {
		if ctx.cfg.isOpenAIStrict {
			return nil, fmt.Errorf("proto2type: field %s uses map, which is not supported under jsonschema_preset=openai-strict", fieldLabel)
		}
		var valSchema map[string]any
		if f.MapValue != nil {
			var err error
			valSchema, err = buildSingularSchema(fieldLabel, f.MapValue.Kind, f.MapValue.ScalarKind, mapValueMessageFullName(f), mapValueEnumFullName(f), ctx)
			if err != nil {
				return nil, err
			}
		} else {
			valSchema = map[string]any{}
		}
		s := map[string]any{
			"type":                 "object",
			"additionalProperties": valSchema,
		}
		if err := applyJSONSchemaConstraints(s, f, f.ValidateConstraints, ctx); err != nil {
			return nil, err
		}
		return s, nil
	}

	if f.Repeated {
		itemSchema, err := buildSingularSchema(fieldLabel, f.Kind, f.ScalarKind, fieldMessageFullName(f), fieldEnumFullName(f), ctx)
		if err != nil {
			return nil, err
		}
		s := map[string]any{
			"type":  "array",
			"items": itemSchema,
		}
		if err := applyJSONSchemaConstraints(s, f, f.ValidateConstraints, ctx); err != nil {
			return nil, err
		}
		return s, nil
	}

	s, err := buildSingularSchema(fieldLabel, f.Kind, f.ScalarKind, fieldMessageFullName(f), fieldEnumFullName(f), ctx)
	if err != nil {
		return nil, err
	}
	if err := applyJSONSchemaConstraints(s, f, f.ValidateConstraints, ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func buildSingularSchema(
	fieldLabel string,
	kind FieldKind,
	scalarKind protoreflect.Kind,
	messageFullName string,
	enumFullName string,
	ctx *jsContext,
) (map[string]any, error) {
	switch kind {
	case FieldKindScalar:
		return buildScalarSchema(scalarKind, ctx.cfg.int64Style), nil
	case FieldKindEnum:
		if enumFullName == "google.protobuf.NullValue" {
			return map[string]any{"type": "null"}, nil
		}
		return buildRefSchema(fieldLabel, enumFullName, ctx)
	case FieldKindMessage:
		if messageFullName == "" {
			if ctx.cfg.isOpenAIStrict {
				return nil, fmt.Errorf("proto2type: field %s uses an untyped message object, which is not supported under jsonschema_preset=openai-strict", fieldLabel)
			}
			return map[string]any{"type": "object"}, nil
		}
		return buildRefSchema(fieldLabel, messageFullName, ctx)
	case FieldKindTimestamp:
		return map[string]any{"type": "string", "format": "date-time"}, nil
	case FieldKindDuration:
		return map[string]any{"type": "string", "pattern": `^-?[0-9]+(\.[0-9]+)?s$`}, nil
	case FieldKindWrapperBool:
		return map[string]any{"type": []string{"boolean", "null"}}, nil
	case FieldKindWrapperInt32, FieldKindWrapperUInt32:
		return map[string]any{"type": []string{"integer", "null"}}, nil
	case FieldKindWrapperInt64, FieldKindWrapperUInt64:
		if ctx.cfg.int64Style == "string" {
			return map[string]any{"type": []string{"string", "null"}}, nil
		}
		return map[string]any{"type": []string{"integer", "null"}}, nil
	case FieldKindWrapperFloat, FieldKindWrapperDouble:
		return map[string]any{"type": []string{"number", "null"}}, nil
	case FieldKindWrapperString:
		return map[string]any{"type": []string{"string", "null"}}, nil
	case FieldKindWrapperBytes:
		return map[string]any{"type": []string{"string", "null"}, "contentEncoding": "base64"}, nil
	case FieldKindStruct, FieldKindAny:
		if ctx.cfg.isOpenAIStrict {
			return nil, fmt.Errorf("proto2type: field %s uses %s, which is not supported under jsonschema_preset=openai-strict", fieldLabel, kind)
		}
		return map[string]any{"type": "object"}, nil
	case FieldKindEmpty:
		s := map[string]any{"type": "object"}
		if ctx.cfg.hasAdditionalProp {
			s["properties"] = map[string]any{}
			s["additionalProperties"] = ctx.cfg.additionalPropVal
			if ctx.cfg.isOpenAIStrict {
				s["required"] = []string{}
			}
		}
		return s, nil
	case FieldKindListValue:
		if ctx.cfg.isOpenAIStrict {
			return nil, fmt.Errorf("proto2type: field %s uses %s, which is not supported under jsonschema_preset=openai-strict", fieldLabel, kind)
		}
		return map[string]any{"type": "array"}, nil
	case FieldKindValue:
		return map[string]any{}, nil
	case FieldKindFieldMask:
		return map[string]any{"type": "string"}, nil
	default:
		return map[string]any{}, nil
	}
}

func buildScalarSchema(kind protoreflect.Kind, int64Style string) map[string]any {
	switch kind {
	case protoreflect.BoolKind:
		return map[string]any{"type": "boolean"}
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return map[string]any{"type": "integer"}
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		if int64Style == "string" {
			return map[string]any{"type": "string"}
		}
		return map[string]any{"type": "integer"}
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return map[string]any{"type": "number"}
	case protoreflect.StringKind:
		return map[string]any{"type": "string"}
	case protoreflect.BytesKind:
		return map[string]any{"type": "string", "contentEncoding": "base64"}
	default:
		return map[string]any{}
	}
}

func buildRefSchema(fieldLabel, fullName string, ctx *jsContext) (map[string]any, error) {
	if fullName == "" {
		return nil, fmt.Errorf("proto2type: field %s has empty type reference", fieldLabel)
	}
	if ctx.rootFullName != "" && fullName == ctx.rootFullName {
		return map[string]any{"$ref": "#"}, nil
	}
	defKey := ctx.defKeyForFullName(fullName)
	if defKey == "" {
		return nil, fmt.Errorf("proto2type: unresolved JSON Schema reference %q for field %s", fullName, fieldLabel)
	}
	return map[string]any{"$ref": fmt.Sprintf("#/$defs/%s", defKey)}, nil
}

func makeNullableSchema(s map[string]any) map[string]any {
	if len(s) == 0 {
		return s
	}
	_, hasEnum := s["enum"]
	_, hasConst := s["const"]
	if anyOf, ok := s["anyOf"].([]any); ok && !hasEnum && !hasConst {
		for _, item := range anyOf {
			if m, ok := item.(map[string]any); ok && m["type"] == "null" {
				return s
			}
		}
		s["anyOf"] = append(anyOf, map[string]any{"type": "null"})
		return s
	}
	_, hasRef := s["$ref"]
	if !hasEnum && !hasConst && !hasRef {
		if t, ok := s["type"]; ok {
			switch tv := t.(type) {
			case string:
				if tv == "null" {
					return s
				}
				s["type"] = []string{tv, "null"}
				return s
			case []string:
				for _, item := range tv {
					if item == "null" {
						return s
					}
				}
				s["type"] = append(tv, "null")
				return s
			}
		}
	}
	desc, hasDesc := s["description"]
	if hasDesc {
		delete(s, "description")
	}
	wrapped := map[string]any{
		"anyOf": []any{
			s,
			map[string]any{"type": "null"},
		},
	}
	if hasDesc {
		wrapped["description"] = desc
	}
	return wrapped
}

func stripNullFromSchema(s map[string]any) {
	if t, ok := s["type"]; ok {
		switch tv := t.(type) {
		case []string:
			filtered := make([]string, 0, len(tv))
			for _, item := range tv {
				if item != "null" {
					filtered = append(filtered, item)
				}
			}
			if len(filtered) == 1 {
				s["type"] = filtered[0]
			} else if len(filtered) > 1 {
				s["type"] = filtered
			}
		case []any:
			filtered := make([]string, 0, len(tv))
			for _, item := range tv {
				if str, ok := item.(string); ok && str != "null" {
					filtered = append(filtered, str)
				}
			}
			if len(filtered) == 1 {
				s["type"] = filtered[0]
			} else if len(filtered) > 1 {
				s["type"] = filtered
			}
		}
	}
	if anyOf, ok := s["anyOf"].([]any); ok {
		for _, item := range anyOf {
			if m, ok := item.(map[string]any); ok {
				stripNullFromSchema(m)
			}
		}
	}
}

func buildEnumSchema(e *DomainEnum, cfg resolvedJSONSchemaConfig) map[string]any {
	s := make(map[string]any, 3)
	if cfg.enumStyle == "integer" {
		s["type"] = "integer"
		vals := make([]int32, 0, len(e.Values))
		for _, v := range e.Values {
			vals = append(vals, v.Number)
		}
		s["enum"] = vals
	} else {
		s["type"] = "string"
		vals := enumStringValues(e, cfg.enumStyle)
		s["enum"] = vals
	}
	if e.Comment != "" {
		s["description"] = e.Comment
	}
	return s
}

func enumStringValues(e *DomainEnum, enumStyle string) []string {
	vals := make([]string, 0, len(e.Values))
	for _, v := range e.Values {
		if enumStyle == "proto" {
			vals = append(vals, v.ProtoName)
			continue
		}
		isUnspecified := v.IsDefault && (strings.HasSuffix(v.ProtoName, "_UNSPECIFIED") || v.ProtoName == "UNSPECIFIED")
		if isUnspecified && len(e.Values) > 1 {
			continue
		}
		vals = append(vals, toSnakeCase(v.Name))
	}
	return vals
}

func formatEnumValue(v *DomainEnumValue, enumStyle string) any {
	switch enumStyle {
	case "integer":
		return v.Number
	case "proto":
		return v.ProtoName
	default:
		return toSnakeCase(v.Name)
	}
}
