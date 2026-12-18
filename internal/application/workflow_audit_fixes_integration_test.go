package application

import (
	"errors"
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Regression tests for the 2026-12-18 workflow audit fixes: publish
// validation gate, pin scope, orphan approvals, retry guard, and the
// modern backup round-trip. Same harness as the M6 tests (real Postgres
// + mock provider agents).

// F1: publishing must run the full validation — an archived agent, an
// agent without an enabled primary binding, and an unregistered MCP
// target are all rejected, and the workflow stays draft.
func TestWorkflowPublishValidationGateIntegration(t *testing.T) {
	h := setupOps(t)
	good := h.makeMockAgent(t, "pub-good-"+h.suffix)

	// Agent without any account binding.
	noBind, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "pub-nobind-" + h.suffix,
		DisplayName: "Tanpa Binding",
	})
	if err != nil {
		t.Fatalf("create nobind agent: %v", err)
	}
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: noBind.ID,
		PersonaName: "NB", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create nobind version: %v", err)
	}
	if err := h.agents.Publish(h.ctx, h.wsID, h.userID, noBind.ID, ver.ID); err != nil {
		t.Fatalf("publish nobind version: %v", err)
	}

	// Agent archived after the workflow was saved.
	toArchive := h.makeMockAgent(t, "pub-arch-"+h.suffix)

	cases := []struct {
		slug  string
		steps []WorkflowStepInput
		want  string
	}{
		{
			slug: "pub-nobind-wf-" + h.suffix,
			steps: []WorkflowStepInput{
				{StepKey: "kerja", Name: "Kerja", AgentID: noBind.ID, PromptTemplate: "kerja"},
			},
			want: "belum terikat akun primary",
		},
		{
			slug: "pub-arch-wf-" + h.suffix,
			steps: []WorkflowStepInput{
				{StepKey: "kerja", Name: "Kerja", AgentID: toArchive.ID, PromptTemplate: "kerja"},
			},
			want: "sudah diarsipkan",
		},
		{
			slug: "pub-mcp-wf-" + h.suffix,
			steps: []WorkflowStepInput{
				{StepKey: "panggil", Name: "Panggil Tool", Kind: "mcp",
					Config: map[string]any{
						"server_name": "server-tidak-ada-" + h.suffix,
						"tool_name":   "echo_text",
					}},
			},
			want: "belum terdaftar",
		},
	}
	for _, tc := range cases {
		wf := h.makeWorkflow(t, tc.slug, tc.steps, false)
		if tc.slug == "pub-arch-wf-"+h.suffix {
			if err := h.agents.Archive(h.ctx, h.wsID, h.userID, toArchive.ID); err != nil {
				t.Fatalf("archive agent: %v", err)
			}
		}
		_, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished)
		var ve *domain.ValidationError
		if !errors.As(err, &ve) || !strings.Contains(ve.Message, "belum bisa dipublish") ||
			!strings.Contains(ve.Message, tc.want) {
			t.Fatalf("publish %s err = %v, want validation rejection containing %q", tc.slug, err, tc.want)
		}
		fresh, err := h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
		if err != nil {
			t.Fatalf("reload %s: %v", tc.slug, err)
		}
		if fresh.Status != domain.WorkflowDraft {
			t.Fatalf("workflow %s status = %s after rejected publish, want draft", tc.slug, fresh.Status)
		}
	}

	// A fully valid workflow still publishes.
	okWf := h.makeWorkflow(t, "pub-ok-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: good.ID, PromptTemplate: "kerja {{input}}"},
		{StepKey: "gate", Name: "Gate", Kind: "approval", PromptTemplate: "Setujui?",
			DependsOn: []string{"kerja"}},
	}, false)
	published, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, okWf.ID, domain.WorkflowPublished)
	if err != nil {
		t.Fatalf("publish valid workflow: %v", err)
	}
	if published.Status != domain.WorkflowPublished {
		t.Fatalf("valid workflow status = %s, want published", published.Status)
	}
}
