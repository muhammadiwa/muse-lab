package postgres

import "testing"

func TestTokensFromUsage(t *testing.T) {
	cases := []struct {
		name  string
		usage map[string]any
		want  int64
		ok    bool
	}{
		{"total", map[string]any{"total_tokens": float64(4120)}, 4120, true},
		{"input output", map[string]any{"input_tokens": float64(100), "output_tokens": float64(23)}, 123, true},
		{"prompt completion", map[string]any{"prompt_tokens": float64(10), "completion_tokens": float64(5)}, 15, true},
		{"mock units are not tokens", map[string]any{"input_units": float64(7), "output_units": float64(7)}, 0, false},
		{"empty", map[string]any{}, 0, false},
		{"half pair", map[string]any{"input_tokens": float64(10)}, 0, false},
		{"negative", map[string]any{"total_tokens": float64(-1)}, 0, false},
	}
	for _, tc := range cases {
		got, ok := tokensFromUsage(tc.usage)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("%s: tokensFromUsage = %d,%v want %d,%v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}
