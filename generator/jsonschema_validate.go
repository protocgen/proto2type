package generator

import (
	"fmt"
	"strconv"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func applyJSONSchemaConstraints(schema map[string]any, f *DomainField, vc *ValidateConstraints, ctx *jsContext) {
	if !ctx.cfg.emitValidation || vc == nil || vc.IgnoreEmpty {
		return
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
		return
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
		return
	}

	if f.Kind == FieldKindWrapperString || (f.Kind == FieldKindScalar && f.ScalarKind == protoreflect.StringKind) {
		applyJSONSchemaStringConstraints(schema, vc, ctx.cfg.preset)
		return
	}

	if f.Kind == FieldKindEnum && len(vc.In) > 0 {
		applyJSONSchemaEnumInConstraint(schema, f.EnumTypeName, vc.In, ctx)
		return
	}

	if isJSONSchemaNumericField(f, ctx.cfg.int64Style) {
		applyJSONSchemaNumericConstraints(schema, f, vc)
	}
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

func applyJSONSchemaEnumInConstraint(schema map[string]any, enumTypeName string, inIDs []string, ctx *jsContext) {
	de := ctx.lookupEnum(enumTypeName)
	if de == nil {
		return
	}
	byNumber := make(map[string]*DomainEnumValue, len(de.Values))
	for _, v := range de.Values {
		byNumber[fmt.Sprintf("%d", v.Number)] = v
	}
	var allowed []any
	for _, idStr := range inIDs {
		if v := byNumber[idStr]; v != nil {
			allowed = append(allowed, formatEnumValue(v, ctx.cfg.enumStyle))
		}
	}
	if len(allowed) == 0 {
		return
	}
	delete(schema, "$ref")
	if ctx.cfg.enumStyle == "integer" {
		schema["type"] = "integer"
	} else {
		schema["type"] = "string"
	}
	schema["enum"] = allowed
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
		lowerF   float64
	)
	if vc.Gt != nil {
		if v, ok := parseNum(*vc.Gt); ok {
			if fVal, err := strconv.ParseFloat(*vc.Gt, 64); err == nil {
				hasLower = true
				isGt = true
				lowerKey = "exclusiveMinimum"
				lowerVal = v
				lowerF = fVal
			}
		}
	} else if vc.Gte != nil {
		if v, ok := parseNum(*vc.Gte); ok {
			if fVal, err := strconv.ParseFloat(*vc.Gte, 64); err == nil {
				hasLower = true
				lowerKey = "minimum"
				lowerVal = v
				lowerF = fVal
			}
		}
	}

	var (
		hasUpper bool
		isLt     bool
		upperKey string
		upperVal any
		upperF   float64
	)
	if vc.Lt != nil {
		if v, ok := parseNum(*vc.Lt); ok {
			if fVal, err := strconv.ParseFloat(*vc.Lt, 64); err == nil {
				hasUpper = true
				isLt = true
				upperKey = "exclusiveMaximum"
				upperVal = v
				upperF = fVal
			}
		}
	} else if vc.Lte != nil {
		if v, ok := parseNum(*vc.Lte); ok {
			if fVal, err := strconv.ParseFloat(*vc.Lte, 64); err == nil {
				hasUpper = true
				upperKey = "maximum"
				upperVal = v
				upperF = fVal
			}
		}
	}

	isReversed := hasLower && hasUpper && (lowerF > upperF || (lowerF == upperF && (isGt || isLt)))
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
