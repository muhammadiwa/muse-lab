package application

import (
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M7 draft-vs-live: editing a published workflow must not change what
// trigger/manual runs execute until re-publish; test runs use the draft;
// a run already started keeps its definition.
func TestWorkflowDraftVsLiveIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "live-a-"+h.suffix)
	wf := h.makeWorkflow(t, "live-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja V1", AgentID: a.ID, PromptTemplate: "Versi satu {{input}}"},
	}, true)
	if wf.PublishedVersion == nil || *wf.PublishedVersion != wf.Version || wf.HasUnpublishedChanges() {
		t.Fatalf("fresh publish: published_version=%v version=%d dirty=%v", wf.PublishedVersion, wf.Version, wf.HasUnpublishedChanges())
	}

	// Edit the published workflow: draft changes, live must not.
	edited, err := h.ops.UpdateWorkflow(h.ctx, wf.ID, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: wf.Slug, Name: wf.Name,
		Steps: []WorkflowStepInput{
			{StepKey: "kerja", Name: "Kerja V2", AgentID: a.ID, PromptTemplate: "Versi dua {{input}}"},
			{StepKey: "tambahan", Name: "Tambahan V2", AgentID: a.ID, PromptTemplate: "Langkah baru", DependsOn: []string{"kerja"}},
		},
	})
	if err != nil {
		t.Fatalf("edit published: %v", err)
	}
	if !edited.HasUnpublishedChanges() {
		t.Fatal("edited published workflow must report unpublished changes")
	}
	if len(edited.LiveSteps()) != 1 || edited.LiveSteps()[0].Name != "Kerja V1" {
		t.Fatalf("live steps changed by draft edit: %+v", edited.LiveSteps())
	}

	// Manual run executes the LIVE (v1) definition: one step, old prompt.
	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "uji"})
	if err != nil {
		t.Fatalf("manual run: %v", err)
	}
	if len(run.Steps) != 1 || run.Steps[0].Name != "Kerja V1" || !strings.Contains(run.Steps[0].PromptTemplate, "Versi satu") {
		t.Fatalf("manual run used draft definition: %+v", run.Steps)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("live run status = %s", final.Status)
	}

	// Test run executes the DRAFT (v2): two steps.
	testRun, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "uji"})
	if err != nil {
		t.Fatalf("test run: %v", err)
	}
	if len(testRun.Steps) != 2 {
		t.Fatalf("test run steps = %d, want 2 (draft)", len(testRun.Steps))
	}
	_ = h.driveWorkflow(t, testRun.ID)

	// Re-publish: live becomes v2, dirty flag clears.
	republished, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished)
	if err != nil {
		t.Fatalf("re-publish: %v", err)
	}
	if republished.HasUnpublishedChanges() || len(republished.LiveSteps()) != 2 {
		t.Fatalf("after re-publish dirty=%v live steps=%d", republished.HasUnpublishedChanges(), len(republished.LiveSteps()))
	}
	run2, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "uji2"})
	if err != nil {
		t.Fatalf("manual run after re-publish: %v", err)
	}
	if len(run2.Steps) != 2 || run2.Steps[0].Name != "Kerja V2" {
		t.Fatalf("run after re-publish did not use new live definition: %+v", run2.Steps)
	}
	_ = h.driveWorkflow(t, run2.ID)
}

// M7 idempotency: duplicate webhook/GitHub deliveries and duplicate
// manual submits create exactly one run.
func TestWorkflowRunIdempotencyIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "idem-a-"+h.suffix)
	wf := h.makeWorkflow(t, "idem-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerjakan {{input}}"},
	}, false)
	_, secret, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{TriggerType: "webhook"})
	if err != nil {
		t.Fatalf("set webhook: %v", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish: %v", err)
	}

	first, deduped, err := h.ops.FireWorkflowWebhookIdempotent(h.ctx, wf.ID, secret,
		map[string]any{"prompt": "sekali"}, "webhook:"+wf.ID.String()+":delivery-1")
	if err != nil || deduped {
		t.Fatalf("first delivery deduped=%v err=%v", deduped, err)
	}
	second, deduped, err := h.ops.FireWorkflowWebhookIdempotent(h.ctx, wf.ID, secret,
		map[string]any{"prompt": "sekali"}, "webhook:"+wf.ID.String()+":delivery-1")
	if err != nil || !deduped {
		t.Fatalf("redelivery deduped=%v err=%v, want deduped", deduped, err)
	}
	if second.ID != first.ID {
		t.Fatalf("redelivery created a second run %s != %s", second.ID, first.ID)
	}
	_ = h.driveWorkflow(t, first.ID)

	// Manual double-submit with the same key.
	m1, deduped, err := h.ops.StartWorkflowRunIdempotent(h.ctx, h.wsID, h.userID, wf.ID, nil, "submit-abc")
	if err != nil || deduped {
		t.Fatalf("manual first deduped=%v err=%v", deduped, err)
	}
	m2, deduped, err := h.ops.StartWorkflowRunIdempotent(h.ctx, h.wsID, h.userID, wf.ID, nil, "submit-abc")
	if err != nil || !deduped || m2.ID != m1.ID {
		t.Fatalf("manual duplicate deduped=%v err=%v same=%v", deduped, err, m2.ID == m1.ID)
	}
	_ = h.driveWorkflow(t, m1.ID)

	// A different key is a genuinely new run.
	m3, deduped, err := h.ops.StartWorkflowRunIdempotent(h.ctx, h.wsID, h.userID, wf.ID, nil, "submit-def")
	if err != nil || deduped || m3.ID == m1.ID {
		t.Fatalf("manual new key deduped=%v err=%v", deduped, err)
	}
	_ = h.driveWorkflow(t, m3.ID)

	var runs int
	if err := h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM workflow_runs WHERE workspace_id=$1 AND workflow_id=$2`,
		h.wsID, wf.ID).Scan(&runs); err != nil {
		t.Fatalf("count runs: %v", err)
	}
	if runs != 3 {
		t.Fatalf("workflow runs = %d, want 3 (1 webhook + 2 manual keys)", runs)
	}
}
