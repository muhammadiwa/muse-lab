package application

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
)

// ToolFieldError is one input-schema validation failure.
type ToolFieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidateToolArguments checks arguments against a JSON-Schema subset:
// required fields, primitive types, string length caps, pattern, numeric
// bounds, enums, array items, and additionalProperties. Nested objects
// recurse. Unsupported keywords (format, $ref, propertyNames) are
// ignored rather than failing closed, matching the gateway's permissive
// stance for hand-registered tools.
func ValidateToolArguments(args map[string]any, schema map[string]any) []ToolFieldError {
	if len(schema) == 0 {
		return nil
	}
	return validateObject(args, schema, "")
}

func validateObject(args map[string]any, schema map[string]any, prefix string) []ToolFieldError {
	var errs []ToolFieldError
	if required, ok := schema["required"].([]any); ok {
		for _, r := range required {
			field, _ := r.(string)
			if field == "" {
				continue
			}
			v, present := args[field]
			if !present || v == nil || isEmptyString(v) {
				errs = append(errs, ToolFieldError{Field: joinField(prefix, field), Message: "wajib diisi"})
			}
		}
	}
	props, _ := schema["properties"].(map[string]any)
	if ap, present := schema["additionalProperties"]; present {
		for field, v := range args {
			if _, known := props[field]; known {
				continue
			}
			switch rule := ap.(type) {
			case bool:
				if !rule {
					errs = append(errs, ToolFieldError{Field: joinField(prefix, field), Message: "properti tidak diizinkan"})
				}
			case map[string]any:
				errs = append(errs, validateValue(v, rule, joinField(prefix, field))...)
			}
		}
	}
	for field, raw := range props {
		sub, _ := raw.(map[string]any)
		if sub == nil {
			continue
		}
		v, present := args[field]
		if !present || v == nil {
			continue
		}
		errs = append(errs, validateValue(v, sub, joinField(prefix, field))...)
	}
	return errs
}

func joinField(prefix, field string) string {
	if prefix == "" {
		return field
	}
	return prefix + "." + field
}

func isEmptyString(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

func schemaTypes(schema map[string]any) []string {
	switch t := schema["type"].(type) {
	case string:
		if t != "" {
			return []string{t}
		}
	case []any:
		var out []string
		for _, item := range t {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	}
	return nil
}

func valueMatchesType(v any, t string) bool {
	switch t {
	case "string":
		_, ok := v.(string)
		return ok
	case "number", "integer":
		_, ok := toFloat(v)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "null":
		return v == nil
	}
	return true
}

func validateValue(v any, schema map[string]any, field string) []ToolFieldError {
	var errs []ToolFieldError
	if enumRaw, ok := schema["enum"].([]any); ok && len(enumRaw) > 0 {
		found := false
		for _, e := range enumRaw {
			if reflect.DeepEqual(e, v) || fmt.Sprint(e) == fmt.Sprint(v) && fmt.Sprintf("%T", e) == fmt.Sprintf("%T", v) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, ToolFieldError{Field: field, Message: "nilai tidak ada di daftar enum"})
		}
	}
	types := schemaTypes(schema)
	if len(types) > 0 {
		matched := false
		for _, t := range types {
			if valueMatchesType(v, t) {
				matched = true
				break
			}
		}
		if !matched {
			return append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("harus berupa %s", strings.Join(types, " atau "))})
		}
	} else if _, hasProps := schema["properties"]; hasProps {
		if _, ok := v.(map[string]any); !ok {
			return append(errs, ToolFieldError{Field: field, Message: "harus berupa object"})
		}
		obj := v.(map[string]any)
		return append(errs, validateObject(obj, schema, field)...)
	} else if itemSchema, hasItems := schema["items"].(map[string]any); hasItems {
		arr, ok := v.([]any)
		if !ok {
			return append(errs, ToolFieldError{Field: field, Message: "harus berupa array"})
		}
		for i, item := range arr {
			errs = append(errs, validateValue(item, itemSchema, fmt.Sprintf("%s[%d]", field, i))...)
		}
		return errs
	}
	t := ""
	if len(types) == 1 {
		t = types[0]
	} else if len(types) > 1 {
		for _, cand := range types {
			if valueMatchesType(v, cand) {
				t = cand
				break
			}
		}
	}
	switch t {
	case "string":
		s, ok := v.(string)
		if !ok {
			return append(errs, ToolFieldError{Field: field, Message: "harus berupa string"})
		}
		if maxLen, ok := toFloat(schema["maxLength"]); ok && float64(len([]rune(s))) > maxLen {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("melebihi maxLength %d", int(maxLen))})
		}
		if minLen, ok := toFloat(schema["minLength"]); ok && float64(len([]rune(s))) < minLen {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("kurang dari minLength %d", int(minLen))})
		}
		if pattern, ok := schema["pattern"].(string); ok && pattern != "" {
			re, err := regexp.Compile(pattern)
			if err != nil {
				errs = append(errs, ToolFieldError{Field: field, Message: "pattern schema tidak valid"})
			} else if !re.MatchString(s) {
				errs = append(errs, ToolFieldError{Field: field, Message: "tidak sesuai pattern"})
			}
		}
	case "number", "integer":
		f, ok := toFloat(v)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return append(errs, ToolFieldError{Field: field, Message: "harus berupa angka"})
		}
		if t == "integer" && f != math.Trunc(f) {
			errs = append(errs, ToolFieldError{Field: field, Message: "harus berupa bilangan bulat"})
		}
		if max, ok := toFloat(schema["maximum"]); ok && f > max {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("melebihi maximum %v", max)})
		}
		if min, ok := toFloat(schema["minimum"]); ok && f < min {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("kurang dari minimum %v", min)})
		}
		if max, ok := toFloat(schema["exclusiveMaximum"]); ok && f >= max {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("harus kurang dari %v", max)})
		}
		if min, ok := toFloat(schema["exclusiveMinimum"]); ok && f <= min {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("harus lebih dari %v", min)})
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			errs = append(errs, ToolFieldError{Field: field, Message: "harus berupa boolean"})
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			errs = append(errs, ToolFieldError{Field: field, Message: "harus berupa array"})
			break
		}
		if maxItems, ok := toFloat(schema["maxItems"]); ok && float64(len(arr)) > maxItems {
			errs = append(errs, ToolFieldError{Field: field, Message: fmt.Sprintf("melebihi maxItems %d", int(maxItems))})
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok && len(itemSchema) > 0 {
			for i, item := range arr {
				errs = append(errs, validateValue(item, itemSchema, fmt.Sprintf("%s[%d]", field, i))...)
			}
		}
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			errs = append(errs, ToolFieldError{Field: field, Message: "harus berupa object"})
			break
		}
		errs = append(errs, validateObject(obj, schema, field)...)
	}
	return errs
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case jsonNumber:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

type jsonNumber interface {
	Float64() (float64, error)
}
