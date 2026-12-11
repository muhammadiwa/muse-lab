package application

import (
	"testing"
)

func TestValidateToolArguments(t *testing.T) {
	schema := map[string]any{
		"type":     "object",
		"required": []any{"text", "count"},
		"properties": map[string]any{
			"text":  map[string]any{"type": "string", "maxLength": float64(5)},
			"count": map[string]any{"type": "integer", "minimum": float64(1), "maximum": float64(10)},
			"flag":  map[string]any{"type": "boolean"},
			"mode":  map[string]any{"type": "string", "enum": []any{"a", "b"}},
			"tags":  map[string]any{"type": "array", "maxItems": float64(2)},
			"meta": map[string]any{
				"type":     "object",
				"required": []any{"region"},
				"properties": map[string]any{
					"region": map[string]any{"type": "string"},
				},
			},
		},
	}

	ok := map[string]any{"text": "halo", "count": float64(3), "flag": true, "mode": "a", "tags": []any{"x"}}
	if errs := ValidateToolArguments(ok, schema); len(errs) != 0 {
		t.Fatalf("valid args rejected: %v", errs)
	}

	cases := []struct {
		name string
		args map[string]any
		want string // field expected to fail
	}{
		{"missing required", map[string]any{"count": float64(1)}, "text"},
		{"empty required string", map[string]any{"text": "  ", "count": float64(1)}, "text"},
		{"wrong string type", map[string]any{"text": float64(1), "count": float64(1)}, "text"},
		{"too long", map[string]any{"text": "terlalu panjang", "count": float64(1)}, "text"},
		{"below minimum", map[string]any{"text": "ok", "count": float64(0)}, "count"},
		{"above maximum", map[string]any{"text": "ok", "count": float64(99)}, "count"},
		{"non integer", map[string]any{"text": "ok", "count": 1.5}, "count"},
		{"wrong bool type", map[string]any{"text": "ok", "count": float64(1), "flag": "yes"}, "flag"},
		{"enum violation", map[string]any{"text": "ok", "count": float64(1), "mode": "z"}, "mode"},
		{"too many items", map[string]any{"text": "ok", "count": float64(1), "tags": []any{"a", "b", "c"}}, "tags"},
		{"nested required", map[string]any{"text": "ok", "count": float64(1), "meta": map[string]any{}}, "meta.region"},
	}
	for _, tc := range cases {
		errs := ValidateToolArguments(tc.args, schema)
		found := false
		for _, e := range errs {
			if e.Field == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: errs=%v, want field %q to fail", tc.name, errs, tc.want)
		}
	}

	// pattern, additionalProperties, array items, nested empty required.
	ext := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"code":  map[string]any{"type": "string", "pattern": "^[A-Z]{2}[0-9]+$"},
			"items": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			"meta": map[string]any{
				"type":     "object",
				"required": []any{"region"},
				"properties": map[string]any{
					"region": map[string]any{"type": "string"},
				},
			},
		},
	}
	if errs := ValidateToolArguments(map[string]any{"code": "AB12", "items": []any{float64(1)}}, ext); len(errs) != 0 {
		t.Fatalf("valid ext args rejected: %v", errs)
	}
	extCases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"pattern mismatch", map[string]any{"code": "ab12"}, "code"},
		{"extra property", map[string]any{"surprise": true}, "surprise"},
		{"bad array item", map[string]any{"items": []any{"nope"}}, "items[0]"},
		{"nested empty required", map[string]any{"meta": map[string]any{"region": "  "}}, "meta.region"},
	}
	for _, tc := range extCases {
		errs := ValidateToolArguments(tc.args, ext)
		found := false
		for _, e := range errs {
			if e.Field == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: errs=%v, want field %q to fail", tc.name, errs, tc.want)
		}
	}

	if errs := ValidateToolArguments(map[string]any{"anything": true}, nil); len(errs) != 0 {
		t.Fatalf("empty schema must pass everything, got %v", errs)
	}
	if errs := ValidateToolArguments(map[string]any{"anything": true}, map[string]any{}); len(errs) != 0 {
		t.Fatalf("empty schema map must pass everything, got %v", errs)
	}
}

func TestValidateToolArgumentsHardening(t *testing.T) {
	// Invalid regex pattern must fail closed, not silently pass.
	badPattern := map[string]any{
		"type":       "object",
		"properties": map[string]any{"code": map[string]any{"type": "string", "pattern": "[unclosed"}},
	}
	if errs := ValidateToolArguments(map[string]any{"code": "AB"}, badPattern); len(errs) == 0 {
		t.Fatal("invalid pattern must produce a field error")
	}

	// Multi-type unions accept any listed type and reject others.
	union := map[string]any{
		"type":       "object",
		"properties": map[string]any{"v": map[string]any{"type": []any{"string", "null"}}},
	}
	if errs := ValidateToolArguments(map[string]any{"v": "x"}, union); len(errs) != 0 {
		t.Fatalf("union string rejected: %v", errs)
	}
	if errs := ValidateToolArguments(map[string]any{"v": float64(1)}, union); len(errs) == 0 {
		t.Fatal("union must reject number")
	}

	// Typeless object schema still recurses into properties.
	typelessObj := map[string]any{
		"properties": map[string]any{"region": map[string]any{"type": "string"}},
		"required":   []any{"region"},
	}
	wrapped := map[string]any{
		"type":       "object",
		"properties": map[string]any{"meta": typelessObj},
	}
	if errs := ValidateToolArguments(map[string]any{"meta": map[string]any{}}, wrapped); len(errs) == 0 {
		t.Fatal("typeless object must enforce required")
	}
	if errs := ValidateToolArguments(map[string]any{"meta": "nope"}, wrapped); len(errs) == 0 {
		t.Fatal("typeless object must reject non-object")
	}

	// Typeless array schema still validates items.
	typelessArr := map[string]any{
		"type":       "object",
		"properties": map[string]any{"items": map[string]any{"items": map[string]any{"type": "integer"}}},
	}
	if errs := ValidateToolArguments(map[string]any{"items": []any{"x"}}, typelessArr); len(errs) == 0 {
		t.Fatal("typeless array must validate items")
	}

	// Typed enum: string "true" must not satisfy boolean enum [true].
	boolEnum := map[string]any{
		"type":       "object",
		"properties": map[string]any{"flag": map[string]any{"type": "boolean", "enum": []any{true}}},
	}
	if errs := ValidateToolArguments(map[string]any{"flag": "true"}, boolEnum); len(errs) == 0 {
		t.Fatal("string must not satisfy boolean enum")
	}
	if errs := ValidateToolArguments(map[string]any{"flag": true}, boolEnum); len(errs) != 0 {
		t.Fatalf("boolean enum member rejected: %v", errs)
	}
}
