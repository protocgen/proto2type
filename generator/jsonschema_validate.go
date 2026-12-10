package generator

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

var (
	sharedProtoValidatorOnce sync.Once
	sharedProtoValidator     protovalidate.Validator
	sharedProtoValidatorErr  error
)

func getSharedProtoValidator() (protovalidate.Validator, error) {
	sharedProtoValidatorOnce.Do(func() {
		sharedProtoValidator, sharedProtoValidatorErr = protovalidate.New()
	})
	return sharedProtoValidator, sharedProtoValidatorErr
}

func inferRequiredFields(m *DomainMessage, ctx *jsContext) (map[string]bool, error) {
	if ctx == nil || !ctx.cfg.inferRequired || m == nil || m.ProtoMsg == nil {
		return nil, nil
	}
	validator, err := getSharedProtoValidator()
	if err != nil {
		return nil, fmt.Errorf("proto2type: init protovalidate: %w", err)
	}
	zeroMsg := dynamicpb.NewMessage(m.ProtoMsg.Desc)
	err = validator.Validate(zeroMsg)
	if err == nil {
		return nil, nil
	}
	var rtErr *protovalidate.RuntimeError
	if errors.As(err, &rtErr) {
		return nil, nil
	}
	var valErr *protovalidate.ValidationError
	if !errors.As(err, &valErr) {
		return nil, fmt.Errorf("proto2type: protovalidate zero-value check on %s: %w", m.FullName, err)
	}

	realOneofs := make(map[string]bool)
	oneofs := m.ProtoMsg.Desc.Oneofs()
	for i := 0; i < oneofs.Len(); i++ {
		oo := oneofs.Get(i)
		if !oo.IsSynthetic() {
			realOneofs[string(oo.Name())] = true
		}
	}

	inferred := make(map[string]bool)
	for _, v := range valErr.Violations {
		if v == nil || v.Proto == nil {
			continue
		}
		elems := v.Proto.GetField().GetElements()
		if len(elems) != 1 {
			continue
		}
		fname := elems[0].GetFieldName()
		if fname == "" || realOneofs[fname] {
			continue
		}
		inferred[fname] = true
	}
	return inferred, nil
}

func applyJSONSchemaConstraints(schema map[string]any, f *DomainField, vc *ValidateConstraints, ctx *jsContext) error {
	if !ctx.cfg.emitValidation || vc == nil {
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
		if vc.Items != nil {
			if itemSchema, ok := schema["items"].(map[string]any); ok {
				itemField := &DomainField{
					Name:            f.Name + "[]",
					Kind:            f.Kind,
					ScalarKind:      f.ScalarKind,
					MessageTypeName: f.MessageTypeName,
					MessageFullName: f.MessageFullName,
					EnumTypeName:    f.EnumTypeName,
					EnumFullName:    f.EnumFullName,
					ProtoField:      f.ProtoField,
				}
				if err := applyJSONSchemaConstraints(itemSchema, itemField, vc.Items, ctx); err != nil {
					return err
				}
				if len(vc.Items.CELMessages) > 0 && (!ctx.cfg.isOpenAIStrict || itemSchema["$ref"] == nil) {
					appendSchemaDescription(itemSchema, "Constraints: "+strings.Join(uniqueNonEmptyStrings(vc.Items.CELMessages), "; "))
				}
			}
		}
		return nil
	}

	if f.Kind == FieldKindWrapperString || (f.Kind == FieldKindScalar && f.ScalarKind == protoreflect.StringKind) {
		applyJSONSchemaStringConstraints(schema, vc, ctx.cfg.preset)
		return nil
	}

	if f.Kind == FieldKindEnum {
		if len(vc.In) > 0 {
			return applyJSONSchemaEnumInConstraint(schema, f.Name, fieldEnumFullName(f), vc, ctx)
		}
		if len(vc.NotIn) > 0 {
			return applyJSONSchemaEnumNotInConstraint(schema, f.Name, fieldEnumFullName(f), vc, ctx)
		}
		return nil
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
			val := raw
			if unquoted, err := strconv.Unquote(raw); err == nil {
				val = unquoted
			}
			if vc.IgnoreEmpty && val == "" {
				continue
			}
			inVals = append(inVals, val)
		}
		if len(inVals) > 0 {
			schema["enum"] = inVals
		} else if vc.IgnoreEmpty {
			schema["maxLength"] = uint64(0)
		}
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
	notInSet := make(map[string]bool, len(vc.NotIn))
	for _, raw := range vc.NotIn {
		notInSet[raw] = true
	}
	allowed := make([]any, 0, len(vc.In))
	for _, idStr := range vc.In {
		if notInSet[idStr] {
			continue
		}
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

func applyJSONSchemaEnumNotInConstraint(schema map[string]any, fieldLabel, enumFullName string, vc *ValidateConstraints, ctx *jsContext) error {
	if enumFullName == "google.protobuf.NullValue" {
		for _, idStr := range vc.NotIn {
			if idStr == "0" {
				return fmt.Errorf("proto2type: field %s google.protobuf.NullValue excludes 0, leaving no valid JSON value", fieldLabel)
			}
		}
		return nil
	}
	de := ctx.lookupEnumByFullName(enumFullName)
	if de == nil {
		return fmt.Errorf("proto2type: unresolved enum %q for field %s", enumFullName, fieldLabel)
	}
	excluded := make(map[string]bool, len(vc.NotIn))
	for _, idStr := range vc.NotIn {
		excluded[idStr] = true
	}
	allowed := make([]any, 0, len(de.Values))
	for _, v := range de.Values {
		if excluded[fmt.Sprintf("%d", v.Number)] {
			continue
		}
		if ctx.cfg.omitUnspecifiedEnums && isUnspecifiedEnumValue(v) && len(de.Values) > 1 {
			continue
		}
		allowed = append(allowed, formatEnumValue(v, ctx.cfg.enumStyle))
	}
	if len(allowed) == 0 {
		return fmt.Errorf("proto2type: field %s enum not_in leaves no representable values with jsonschema_enum_style=%s", fieldLabel, ctx.cfg.enumStyle)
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

func formatInt64BoundsHint(f *DomainField, vc *ValidateConstraints, ctx *jsContext) string {
	if ctx == nil || !ctx.cfg.isLLMTool || ctx.cfg.int64Style != "string" || vc == nil {
		return ""
	}
	if !isJSONSchema64BitIntField(f) {
		return ""
	}
	isUnsigned := f.Kind == FieldKindWrapperUInt64 ||
		(f.Kind == FieldKindScalar && (f.ScalarKind == protoreflect.Uint64Kind || f.ScalarKind == protoreflect.Fixed64Kind))

	var lowerPart, upperPart string
	var lowerRaw, upperRaw string
	var isStrictLower, isStrictUpper bool
	if vc.Gt != nil {
		lowerRaw = *vc.Gt
		lowerPart = "> " + lowerRaw
		isStrictLower = true
	} else if vc.Gte != nil {
		lowerRaw = *vc.Gte
		lowerPart = ">= " + lowerRaw
	}
	if vc.Lt != nil {
		upperRaw = *vc.Lt
		upperPart = "< " + upperRaw
		isStrictUpper = true
	} else if vc.Lte != nil {
		upperRaw = *vc.Lte
		upperPart = "<= " + upperRaw
	}

	var parts []string
	if lowerPart != "" && upperPart != "" {
		isReversed := false
		if isUnsigned {
			lv, lerr := strconv.ParseUint(lowerRaw, 10, 64)
			uv, uerr := strconv.ParseUint(upperRaw, 10, 64)
			if lerr == nil && uerr == nil {
				c := cmp.Compare(lv, uv)
				isReversed = c > 0 || (c == 0 && (isStrictLower || isStrictUpper))
			}
		} else {
			lv, lerr := strconv.ParseInt(lowerRaw, 10, 64)
			uv, uerr := strconv.ParseInt(upperRaw, 10, 64)
			if lerr == nil && uerr == nil {
				c := cmp.Compare(lv, uv)
				isReversed = c > 0 || (c == 0 && (isStrictLower || isStrictUpper))
			}
		}
		if isReversed {
			parts = append(parts, lowerPart+" or "+upperPart)
		} else {
			parts = append(parts, lowerPart+" and "+upperPart)
		}
	} else if lowerPart != "" {
		parts = append(parts, lowerPart)
	} else if upperPart != "" {
		parts = append(parts, upperPart)
	}

	if vc.Const != nil {
		parts = append(parts, "== "+*vc.Const)
	}
	if len(vc.In) > 0 {
		parts = append(parts, "in ["+strings.Join(vc.In, ", ")+"]")
	}
	if len(parts) == 0 {
		return ""
	}
	return "Integer string (" + strings.Join(parts, ", ") + ")."
}

func isJSONSchema64BitIntField(f *DomainField) bool {
	if f == nil {
		return false
	}
	if f.Kind == FieldKindWrapperInt64 || f.Kind == FieldKindWrapperUInt64 {
		return true
	}
	if f.Kind != FieldKindScalar {
		return false
	}
	switch f.ScalarKind {
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return true
	default:
		return false
	}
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
