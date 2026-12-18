package application

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Expression templates (n8n-style) used in prompt templates, condition
// values, and MCP argument / payload mapping values:
//
//	{{input}}                        run input prompt text
//	{{input.payload.judul}}          field of the run input object
//	{{previous_result}}              result of the previous succeeded step
//	{{previous_result.skor}}         JSON field of that result
//	{{step.<key>.result}}            result of a named step
//	{{step.<key>.result.items[0].nama}}  nested JSON field / array index
//
// Validation runs at save time so a malformed expression is rejected
// with a clear message instead of silently rendering literally.

var expressionPathRe = regexp.MustCompile(
	`^(input|previous_result|step\.[a-z0-9]([a-z0-9_-]*[a-z0-9])?\.result)` +
		`(\.[A-Za-z_][A-Za-z0-9_]*|\[[0-9]+\])*$`)

// findExpressions returns the inner text of every {{...}} placeholder.
// A lone "{{" without a closing "}}" is reported as an error.
func findExpressions(template string) ([]string, error) {
	var out []string
	rest := template
	for {
		open := strings.Index(rest, "{{")
		if open < 0 {
			return out, nil
		}
		rest = rest[open+2:]
		closeIdx := strings.Index(rest, "}}")
		if closeIdx < 0 {
			return nil, &domain.ValidationError{
				Message: "Ekspresi tidak ditutup: ada \"{{\" tanpa \"}}\" penutup.",
			}
		}
		out = append(out, rest[:closeIdx])
		rest = rest[closeIdx+2:]
	}
}

// validateExpressionTemplate checks every placeholder in one template
// string. fieldLabel names the field in the error message.
func validateExpressionTemplate(template, fieldLabel string) error {
	exprs, err := findExpressions(template)
	if err != nil {
		if ve, ok := err.(*domain.ValidationError); ok {
			return &domain.ValidationError{Message: fieldLabel + ": " + ve.Message}
		}
		return err
	}
	for _, expr := range exprs {
		trimmed := strings.TrimSpace(expr)
		if trimmed == "" {
			return &domain.ValidationError{
				Message: fieldLabel + ": ekspresi kosong \"{{}}\" tidak valid.",
			}
		}
		if !expressionPathRe.MatchString(trimmed) {
			return &domain.ValidationError{
				Message: fmt.Sprintf(
					"%s: ekspresi \"{{%s}}\" tidak dikenal. Pakai {{input}}, "+
						"{{previous_result}}, atau {{step.<key>.result}} "+
						"(boleh lanjut field JSON, mis. {{step.riset.result.judul}}).",
					fieldLabel, trimmed),
			}
		}
	}
	return nil
}

// validateStepExpressions validates the prompt template plus every
// string value in the step config (condition value, MCP arguments,
// adapter payload mapping) at workflow save time.
func validateStepExpressions(stepName, prompt string, config map[string]any) error {
	if err := validateExpressionTemplate(prompt, fmt.Sprintf("Node %q instruksi", stepName)); err != nil {
		return err
	}
	var walk func(v any, label string) error
	walk = func(v any, label string) error {
		switch value := v.(type) {
		case string:
			return validateExpressionTemplate(value, label)
		case map[string]any:
			for k, item := range value {
				if err := walk(item, label+"."+k); err != nil {
					return err
				}
			}
		case []any:
			for i, item := range value {
				if err := walk(item, fmt.Sprintf("%s[%d]", label, i)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for key, value := range config {
		// Only template-bearing config keys are expressions; identifiers
		// like server_name/tool_name/operator must stay literal.
		switch key {
		case "arguments", "payload_mapping", "value":
			if err := walk(value, fmt.Sprintf("Node %q %s", stepName, key)); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseResultJSON tries to decode a step result as JSON for field
// access; ok=false when the result is plain text.
func parseResultJSON(result string) (any, bool) {
	trimmed := strings.TrimSpace(result)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, false
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return nil, false
	}
	return value, true
}

// traverseExpressionPath walks .field / [index] segments over decoded
// JSON data. Missing fields resolve to nil (rendered as empty).
func traverseExpressionPath(value any, path string) any {
	rest := path
	for len(rest) > 0 {
		if rest[0] == '.' {
			rest = rest[1:]
			end := strings.IndexAny(rest, ".[")
			field := rest
			if end >= 0 {
				field = rest[:end]
				rest = rest[end:]
			} else {
				rest = ""
			}
			obj, ok := value.(map[string]any)
			if !ok {
				return nil
			}
			value = obj[field]
		} else if rest[0] == '[' {
			end := strings.Index(rest, "]")
			if end < 0 {
				return nil
			}
			idx, err := strconv.Atoi(rest[1:end])
			if err != nil {
				return nil
			}
			rest = rest[end+1:]
			arr, ok := value.([]any)
			if !ok || idx < 0 || idx >= len(arr) {
				return nil
			}
			value = arr[idx]
		} else {
			return nil
		}
	}
	return value
}

// formatExpressionValue renders a resolved value as template text.
func formatExpressionValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(raw)
	}
}

// renderExpressionTemplate substitutes every {{...}} placeholder using
// the run input and the succeeded step results before currentKey.
// Unknown or malformed placeholders (only possible in data saved before
// save-time validation existed) stay literal.
func renderExpressionTemplate(template string, input map[string]any, steps []domain.WorkflowRunStep, currentKey string) string {
	inputText, _ := input["prompt"].(string)
	if strings.TrimSpace(inputText) == "" {
		if v, ok := input["input"].(string); ok {
			inputText = v
		}
	}
	results := map[string]string{}
	previous := ""
	for _, st := range steps {
		if st.StepKey == currentKey {
			break
		}
		if st.Status == domain.WorkflowStepSucceeded && st.ResultSummary != nil {
			results[st.StepKey] = *st.ResultSummary
			previous = *st.ResultSummary
		}
	}

	resolve := func(expr string) (string, bool) {
		trimmed := strings.TrimSpace(expr)
		if !expressionPathRe.MatchString(trimmed) {
			return "", false
		}
		switch {
		case trimmed == "input":
			return inputText, true
		case strings.HasPrefix(trimmed, "input.") || strings.HasPrefix(trimmed, "input["):
			return formatExpressionValue(traverseExpressionPath(input, trimmed[len("input"):])), true
		case trimmed == "previous_result":
			return previous, true
		case strings.HasPrefix(trimmed, "previous_result.") || strings.HasPrefix(trimmed, "previous_result["):
			parsed, ok := parseResultJSON(previous)
			if !ok {
				return "", true
			}
			return formatExpressionValue(traverseExpressionPath(parsed, trimmed[len("previous_result"):])), true
		case strings.HasPrefix(trimmed, "step."):
			rest := trimmed[len("step."):]
			dot := strings.Index(rest, ".result")
			if dot < 0 {
				return "", false
			}
			key := rest[:dot]
			path := rest[dot+len(".result"):]
			result, ok := results[key]
			if !ok {
				// Known syntax, step has no result (yet): render empty
				// like n8n's undefined instead of leaking the template.
				return "", true
			}
			if path == "" {
				return result, true
			}
			parsed, isJSON := parseResultJSON(result)
			if !isJSON {
				return "", true
			}
			return formatExpressionValue(traverseExpressionPath(parsed, path)), true
		}
		return "", false
	}

	var out strings.Builder
	rest := template
	for {
		open := strings.Index(rest, "{{")
		if open < 0 {
			out.WriteString(rest)
			break
		}
		closeIdx := strings.Index(rest[open+2:], "}}")
		if closeIdx < 0 {
			out.WriteString(rest)
			break
		}
		expr := rest[open+2 : open+2+closeIdx]
		if value, ok := resolve(expr); ok {
			out.WriteString(rest[:open])
			out.WriteString(value)
		} else {
			out.WriteString(rest[:open+2+closeIdx+2])
		}
		rest = rest[open+2+closeIdx+2:]
	}
	return strings.TrimSpace(out.String())
}

// pinnedDataResultText converts pinned JSON data to the step result
// text downstream templates consume: strings pass through, everything
// else becomes compact JSON (so {{step.x.result.field}} can traverse).
func pinnedDataResultText(data any) string {
	if text, ok := data.(string); ok {
		return text
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return string(raw)
}

// pinnedBranchResult derives a condition outcome from pinned data:
// {"branch_result": true}, a bare bool, or the text "true"/"false".
func pinnedBranchResult(data any) *bool {
	switch v := data.(type) {
	case bool:
		return &v
	case string:
		if strings.EqualFold(strings.TrimSpace(v), "true") {
			b := true
			return &b
		}
		if strings.EqualFold(strings.TrimSpace(v), "false") {
			b := false
			return &b
		}
	case map[string]any:
		if b, ok := v["branch_result"].(bool); ok {
			return &b
		}
	}
	return nil
}
