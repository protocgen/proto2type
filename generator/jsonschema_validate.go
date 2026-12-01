package generator

import (
	"cmp"
	"fmt"
	"strconv"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func applyJSONSchemaConstraints(schema map[string]any, f *DomainField, vc *ValidateConstraints, ctx *jsContext) error {
	if !ctx.cfg.emitValidation || vc == nil || vc.IgnoreEmpty {
		return nil
	}

	if f.IsMap {
		if ctx.cfg.preset == "draft2020-12" {
			if vc.MinItems != nil {
				schema["minProperties"] = *vc.MinItems
			}
			if vc.MaxItems != nil {
				schema["maxProperties"] = *vc.MaxItems
			}
		}
		return nil
	}

	if f.Repeated {
		if vc.MinItems != nil {
			schema["minItems"] = *vc.MinItems
		}
		if vc.MaxItems != nil {
			schema["maxItems"] = *vc.MaxItems
		}
		if vc.Unique && ctx.cfg.preset == "draft2020-12" {
			schema["uniqueItems"] = true
		}
		return nil
	}

	if f.Kind == FieldKindWrapperString || (f.Kind == FieldKindScalar && f.ScalarKind == protoreflect.StringKind) {
		applyJSONSchemaStringConstraints(schema, vc, ctx.cfg.preset)
		return nil
	}

	if f.Kind == FieldKindEnum && len(vc.In) > 0 {
		return applyJSONSchemaEnumInConstraint(schema, f.Name, fieldEnumFullName(f), vc, ctx)
	}

	if isJSONSchemaNumericField(f, ctx.cfg.int64Style) {
		applyJSONSchemaNumericConstraints(schema, f, vc)
	}
	return nil
}

func applyJSONSchemaStringConstraints(schema map[string]any, vc *ValidateConstraints, preset string) {
	if vc.MinLength != nil {
		schema["minLength"] = *vc.MinLength
	}
	if vc.MaxLength != nil {
		schema["maxLength"] = *vc.MaxLength
	}
	if vc.Len != nil {
		schema["minLength"] = *vc.Len
		schema["maxLength"] = *vc.Len
	}
	if vc.Pattern != "" {
		schema["pattern"] = vc.Pattern
	}
	switch {
	case vc.Email:
		schema["format"] = "email"
	case vc.UUID:
		schema["format"] = "uuid"
	case vc.URI:
		schema["format"] = "uri"
	case vc.Hostname:
		schema["format"] = "hostname"
	}
	if vc.Const != nil {
		if unquoted, err := strconv.Unquote(*vc.Const); err == nil {
			schema["const"] = unquoted
		} else {
			schema["const"] = *vc.Const
		}
	}
	if len(vc.In) > 0 {
		inVals := make([]string, 0, len(vc.In))
		for _, raw := range vc.In {
			if unquoted, err := strconv.Unquote(raw); err == nil {
				inVals = append(inVals, unquoted)
			} else {
				inVals = append(inVals, raw)
			}
		}
		schema["enum"] = inVals
	}
	if len(vc.NotIn) > 0 && preset == "draft2020-12" {
		notVals := make([]string, 0, len(vc.NotIn))
		for _, raw := range vc.NotIn {
			if unquoted, err := strconv.Unquote(raw); err == nil {
				notVals = append(notVals, unquoted)
			} else {
				notVals = append(notVals, raw)
			}
		}
		schema["not"] = map[string]any{"enum": notVals}
	}
}

func applyJSONSchemaEnumInConstraint(schema map[string]any, fieldLabel, enumFullName string, vc *ValidateConstraints, ctx *jsContext) error {
	if enumFullName == "google.protobuf.NullValue" {
		for _, idStr := range vc.In {
			if idStr != "0" {
				return fmt.Errorf("proto2type: field %s google.protobuf.NullValue allowlist value %q is not representable as JSON null", fieldLabel, idStr)
			}
		}
		return nil
	}
	de := ctx.lookupEnumByFullName(enumFullName)
	if de == nil {
		return fmt.Errorf("proto2type: unresolved enum %q for field %s", enumFullName, fieldLabel)
	}
	byNumber := make(map[string]*DomainEnumValue, len(de.Values))
	for _, v := range de.Values {
		byNumber[fmt.Sprintf("%d", v.Number)] = v
	}
	allowed := make([]any, 0, len(vc.In))
	for _, idStr := range vc.In {
		if v := byNumber[idStr]; v != nil {
			allowed = append(allowed, formatEnumValue(v, ctx.cfg.enumStyle))
			continue
		}
		if ctx.cfg.enumStyle == "integer" && !vc.DefinedOnly {
			num, err := strconv.ParseInt(idStr, 10, 32)
			if err != nil {
				return fmt.Errorf("proto2type: invalid enum allowlist value %q for field %s", idStr, fieldLabel)
			}
			allowed = append(allowed, int32(num))
			continue
		}
		return fmt.Errorf("proto2type: field %s enum allowlist value %q cannot be represented with jsonschema_enum_style=%s", fieldLabel, idStr, ctx.cfg.enumStyle)
	}
	if len(allowed) == 0 {
		return fmt.Errorf("proto2type: field %s has empty representable enum allowlist with jsonschema_enum_style=%s", fieldLabel, ctx.cfg.enumStyle)
	}
	delete(schema, "$ref")
	if ctx.cfg.enumStyle == "integer" {
		schema["type"] = "integer"
	} else {
		schema["type"] = "string"
	}
	schema["enum"] = allowed
	return nil
}

func isJSONSchemaNumericField(f *DomainField, int64Style string) bool {
	if f.Kind == FieldKindWrapperFloat || f.Kind == FieldKindWrapperDouble ||
		f.Kind == FieldKindWrapperInt32 || f.Kind == FieldKindWrapperUInt32 {
		return true
	}
	if f.Kind == FieldKindWrapperInt64 || f.Kind == FieldKindWrapperUInt64 {
		return int64Style != "string"
	}
	if f.Kind != FieldKindScalar {
		return false
	}
	switch f.ScalarKind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.FloatKind, protoreflect.DoubleKind:
		return true
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return int64Style != "string"
	default:
		return false
	}
}

func applyJSONSchemaNumericConstraints(schema map[string]any, f *DomainField, vc *ValidateConstraints) {
	isFloat := f.Kind == FieldKindWrapperFloat || f.Kind == FieldKindWrapperDouble ||
		(f.Kind == FieldKindScalar && (f.ScalarKind == protoreflect.FloatKind || f.ScalarKind == protoreflect.DoubleKind))
	isUnsigned := f.Kind == FieldKindWrapperUInt32 || f.Kind == FieldKindWrapperUInt64 ||
		(f.Kind == FieldKindScalar && (f.ScalarKind == protoreflect.Uint32Kind || f.ScalarKind == protoreflect.Fixed32Kind ||
			f.ScalarKind == protoreflect.Uint64Kind || f.ScalarKind == protoreflect.Fixed64Kind))

	parseNum := func(raw string) (any, bool) {
		if isFloat {
			v, err := strconv.ParseFloat(raw, 64)
			return v, err == nil
		}
		if isUnsigned {
			v, err := strconv.ParseUint(raw, 10, 64)
			return v, err == nil
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil
	}

	var (
		hasLower bool
		isGt     bool
		lowerKey string
		lowerVal any
	)
	if vc.Gt != nil {
		if v, ok := parseNum(*vc.Gt); ok {
			hasLower = true
			isGt = true
			lowerKey = "exclusiveMinimum"
			lowerVal = v
		}
	} else if vc.Gte != nil {
		if v, ok := parseNum(*vc.Gte); ok {
			hasLower = true
			lowerKey = "minimum"
			lowerVal = v
		}
	}

	var (
		hasUpper bool
		isLt     bool
		upperKey string
		upperVal any
	)
	if vc.Lt != nil {
		if v, ok := parseNum(*vc.Lt); ok {
			hasUpper = true
			isLt = true
			upperKey = "exclusiveMaximum"
			upperVal = v
		}
	} else if vc.Lte != nil {
		if v, ok := parseNum(*vc.Lte); ok {
			hasUpper = true
			upperKey = "maximum"
			upperVal = v
		}
	}

	cmpBounds := 0
	if hasLower && hasUpper {
		cmpBounds = compareNumericBounds(lowerVal, upperVal)
	}
	isReversed := hasLower && hasUpper && (cmpBounds > 0 || (cmpBounds == 0 && (isGt || isLt)))
	if isReversed {
		baseType, hasType := schema["type"]
		delete(schema, "type")
		lowerBranch := map[string]any{lowerKey: lowerVal}
		upperBranch := map[string]any{upperKey: upperVal}
		if hasType {
			lowerBranch["type"] = baseType
			upperBranch["type"] = baseType
		}
		schema["anyOf"] = []any{lowerBranch, upperBranch}
	} else {
		if hasLower {
			schema[lowerKey] = lowerVal
		}
		if hasUpper {
			schema[upperKey] = upperVal
		}
	}
	if vc.Const != nil {
		if v, ok := parseNum(*vc.Const); ok {
			schema["const"] = v
		}
	}
	if len(vc.In) > 0 {
		var vals []any
		for _, raw := range vc.In {
			if v, ok := parseNum(raw); ok {
				vals = append(vals, v)
			}
		}
		if len(vals) > 0 {
			schema["enum"] = vals
		}
	}
}

func compareNumericBounds(a, b any) int {
	switch av := a.(type) {
	case int64:
		bv := b.(int64)
		return cmp.Compare(av, bv)
	case uint64:
		bv := b.(uint64)
		return cmp.Compare(av, bv)
	case float64:
		bv := b.(float64)
		return cmp.Compare(av, bv)
	default:
		return 0
	}
}
