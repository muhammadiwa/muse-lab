package application

import (
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func exprSteps() []domain.WorkflowRunStep {
	riset := `{"judul":"Riset AI","skor":9,"items":[{"nama":"satu"},{"nama":"dua"}]}`
	return []domain.WorkflowRunStep{
		{StepKey: "riset", Status: domain.WorkflowStepSucceeded, ResultSummary: &riset},
		{StepKey: "ringkas", Status: domain.WorkflowStepPending},
	}
}

func TestRenderExpressionTemplate(t *testing.T) {
	input := map[string]any{
		"prompt":  "topik utama",
		"payload": map[string]any{"judul": "Dari Webhook", "prioritas": float64(3)},
	}
	cases := []struct{ template, want string }{
		{"Halo {{input}}", "Halo topik utama"},
		{"Judul: {{input.payload.judul}} ({{input.payload.prioritas}})", "Judul: Dari Webhook (3)"},
		{"Prev: {{previous_result.judul}}", "Prev: Riset AI"},
		{"Skor {{step.riset.result.skor}}", "Skor 9"},
		{"Item {{step.riset.result.items[1].nama}}", "Item dua"},
		{"Raw {{step.riset.result}}", `Raw {"judul":"Riset AI","skor":9,"items":[{"nama":"satu"},{"nama":"dua"}]}`},
		{"Hilang[{{step.riset.result.tidak_ada}}]", "Hilang[]"},
		{"Belum[{{step.ringkas.result}}]", "Belum[]"},
		{"Spasi {{ step.riset.result.judul }} ok", "Spasi Riset AI ok"},
	}
	for _, tc := range cases {
		got := renderExpressionTemplate(tc.template, input, exprSteps(), "ringkas")
		if got != tc.want {
			t.Errorf("render %q = %q, want %q", tc.template, got, tc.want)
		}
	}
}

func TestValidateExpressionTemplate(t *testing.T) {
	valid := []string{
		"tanpa ekspresi",
		"{{input}} {{previous_result}} {{step.riset.result}}",
		"{{step.riset.result.items[0].nama}}",
		"{{input.payload.judul}}",
	}
	for _, tpl := range valid {
		if err := validateExpressionTemplate(tpl, "uji"); err != nil {
			t.Errorf("valid %q rejected: %v", tpl, err)
		}
	}
	invalid := []string{
		"{{foo}}",
		"{{step.riset}}",
		"{{step.riset.result",
		"{{}}",
		"{{input..judul}}",
		"{{step.Riset.result}}",
	}
	for _, tpl := range invalid {
		err := validateExpressionTemplate(tpl, "uji")
		if err == nil {
			t.Errorf("invalid %q accepted", tpl)
			continue
		}
		if !strings.Contains(err.Error(), "uji") {
			t.Errorf("error for %q should name the field: %v", tpl, err)
		}
	}
}

func TestPinnedDataHelpers(t *testing.T) {
	if got := pinnedDataResultText("teks"); got != "teks" {
		t.Errorf("string pin = %q", got)
	}
	if got := pinnedDataResultText(map[string]any{"a": float64(1)}); got != `{"a":1}` {
		t.Errorf("object pin = %q", got)
	}
	if b := pinnedBranchResult(map[string]any{"branch_result": true}); b == nil || !*b {
		t.Errorf("branch pin object = %v", b)
	}
	if b := pinnedBranchResult("false"); b == nil || *b {
		t.Errorf("branch pin text = %v", b)
	}
	if b := pinnedBranchResult(map[string]any{"judul": "x"}); b != nil {
		t.Errorf("branch pin none = %v", b)
	}
}
