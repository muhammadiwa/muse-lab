package application

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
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

// Pin scope: pins substitute execution in manual runs but are ignored by
// production trigger runs (webhook + schedule), recorded on the run, and
// orphan pins are cleaned when the step disappears from the definition.
func TestWorkflowPinIgnoredOnTriggerRunsIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "pintrig-a-"+h.suffix)
	wf := h.makeWorkflow(t, "pintrig-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerja {{input}}"},
		{StepKey: "gate", Name: "Gate", Kind: "approval", PromptTemplate: "Setujui?",
			DependsOn: []string{"kerja"}},
	}, true)
	for _, key := range []string{"kerja", "gate"} {
		if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, key,
			map[string]any{"result": "PIN-" + key}); err != nil {
			t.Fatalf("pin %s: %v", key, err)
		}
	}

	// Manual run: pins honored, gate does not park.
	manual, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "manual"})
	if err != nil {
		t.Fatalf("manual run: %v", err)
	}
	manualFinal := h.driveWorkflow(t, manual.ID)
	if manualFinal.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("manual pinned run status = %s steps=%+v", manualFinal.Status, manualFinal.Steps)
	}
	for _, st := range manualFinal.Steps {
		if st.DataSource != "pinned" || st.Attempt != 0 {
			t.Fatalf("manual run step %s should be pinned, got %+v", st.StepKey, st)
		}
	}

	// Webhook run: pins ignored, agent executes, gate parks for real.
	_, secret, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID,
		WorkflowTriggerInput{TriggerType: "webhook"})
	if err != nil {
		t.Fatalf("set webhook trigger: %v", err)
	}
	hookRun, err := h.ops.FireWorkflowWebhook(h.ctx, wf.ID, secret,
		map[string]any{"prompt": "dari webhook"})
	if err != nil {
		t.Fatalf("fire webhook: %v", err)
	}
	ignored, _ := hookRun.Input["pinned_steps_ignored"].([]any)
	if len(ignored) != 2 {
		t.Fatalf("webhook run input pinned_steps_ignored = %v, want both keys recorded", hookRun.Input)
	}
	// Drive until the gate parks; neither step may be pinned.
	var gateApproval *domain.WorkflowRunStep
	for i := 0; i < 200 && gateApproval == nil; i++ {
		_, _ = h.runtime.ProcessNext(h.ctx, "pintrig-worker")
		h.ops.ReconcileWorkflows(h.ctx)
		current, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, hookRun.ID)
		if err != nil {
			t.Fatalf("get webhook run: %v", err)
		}
		for j := range current.Steps {
			st := &current.Steps[j]
			if st.DataSource == "pinned" {
				t.Fatalf("webhook run step %s used pin data: %+v", st.StepKey, st)
			}
			if st.StepKey == "gate" && st.Status == domain.WorkflowStepRunning && st.ApprovalID != nil {
				gateApproval = st
			}
		}
		if current.Status.IsTerminal() {
			t.Fatalf("webhook run terminal before gate parked: %s steps=%+v", current.Status, current.Steps)
		}
	}
	if gateApproval == nil {
		t.Fatalf("approval gate never parked on webhook run (pin skipped it?)")
	}
	note := "oke"
	if _, err := h.store.DecideApproval(h.ctx, h.wsID, *gateApproval.ApprovalID,
		h.userID, domain.ApprovalApproved, &note); err != nil {
		t.Fatalf("approve gate: %v", err)
	}
	if final := h.driveWorkflow(t, hookRun.ID); final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("webhook run final status = %s steps=%+v", final.Status, final.Steps)
	}

	// Schedule run: same pin-ignoring behavior.
	schedWf := h.makeWorkflow(t, "pinsched-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerja terjadwal"},
	}, true)
	if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, schedWf.ID, "kerja",
		map[string]any{"result": "PIN-SCHED"}); err != nil {
		t.Fatalf("pin schedule step: %v", err)
	}
	if _, _, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, schedWf.ID,
		WorkflowTriggerInput{TriggerType: "schedule", ScheduleKind: "interval",
			ScheduleIntervalMinutes: 60, ScheduleTimezone: "Asia/Jakarta"}); err != nil {
		t.Fatalf("set schedule trigger: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE workflows SET next_run_at = now() - interval '1 minute' WHERE id = $1`, schedWf.ID); err != nil {
		t.Fatalf("force schedule due: %v", err)
	}
	h.ops.ReconcileWorkflows(h.ctx)
	runs, err := h.ops.ListWorkflowRuns(h.ctx, h.wsID, schedWf.ID, domain.PageRequest{Page: 1, PerPage: 5})
	if err != nil || len(runs.Items) != 1 || runs.Items[0].TriggerSource != "schedule" {
		t.Fatalf("schedule runs = %+v err=%v", runs.Items, err)
	}
	schedFinal := h.driveWorkflow(t, runs.Items[0].ID)
	st := runStepByKey(schedFinal, "kerja")
	if st.DataSource == "pinned" || st.Attempt < 1 || st.TaskID == nil {
		t.Fatalf("schedule run step should execute for real, got %+v", st)
	}
	if _, ok := schedFinal.Input["pinned_steps_ignored"]; !ok {
		t.Fatalf("schedule run input missing pinned_steps_ignored: %v", schedFinal.Input)
	}

	// Orphan pin cleanup: removing the step deletes its pin, and reusing
	// the key for a new node does not resurrect it.
	orphanWf := h.makeWorkflow(t, "pinorphan-"+h.suffix, []WorkflowStepInput{
		{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "satu"},
		{StepKey: "dua", Name: "Dua", AgentID: a.ID, PromptTemplate: "dua", DependsOn: []string{"satu"}},
	}, false)
	if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, orphanWf.ID, "dua",
		map[string]any{"result": "PIN-YATIM"}); err != nil {
		t.Fatalf("pin dua: %v", err)
	}
	updated, err := h.ops.UpdateWorkflow(h.ctx, orphanWf.ID, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: orphanWf.Slug, Name: orphanWf.Name,
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "satu"},
		},
	})
	if err != nil {
		t.Fatalf("update removing step: %v", err)
	}
	if len(updated.PinnedData) != 0 {
		t.Fatalf("orphan pin survived step removal: %+v", updated.PinnedData)
	}
	updated, err = h.ops.UpdateWorkflow(h.ctx, orphanWf.ID, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: orphanWf.Slug, Name: orphanWf.Name,
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "satu"},
			{StepKey: "dua", Name: "Gate Baru", Kind: "approval", PromptTemplate: "Setujui?",
				DependsOn: []string{"satu"}},
		},
	})
	if err != nil {
		t.Fatalf("update reusing key: %v", err)
	}
	if len(updated.PinnedData) != 0 {
		t.Fatalf("pin resurrected on reused key: %+v", updated.PinnedData)
	}
}

// Orphan approvals: cancelling or timing out a run closes its pending
// approvals (workflow gate and parked MCP node) so they can no longer
// be decided with no effect.
func TestWorkflowOrphanApprovalsClosedIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "orph-a-"+h.suffix)

	parkGate := func(slug string, timeoutSeconds int) (*domain.WorkflowRun, uuid.UUID) {
		t.Helper()
		wf := h.makeWorkflow(t, slug, []WorkflowStepInput{
			{StepKey: "gate", Name: "Gate", Kind: "approval", PromptTemplate: "Setujui?",
				TimeoutSeconds: timeoutSeconds},
			{StepKey: "akhir", Name: "Akhir", AgentID: a.ID, PromptTemplate: "selesai",
				DependsOn: []string{"gate"}},
		}, true)
		run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
		if err != nil {
			t.Fatalf("start %s: %v", slug, err)
		}
		gate := runStepByKey(run, "gate")
		if gate.Status != domain.WorkflowStepRunning || gate.ApprovalID == nil {
			t.Fatalf("gate not parked: %+v", gate)
		}
		return run, *gate.ApprovalID
	}

	// Cancel: approval becomes cancelled and can no longer be decided.
	run, approvalID := parkGate("orph-cancel-"+h.suffix, 0)
	if _, err := h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, run.ID); err != nil {
		t.Fatalf("cancel run: %v", err)
	}
	appr, err := h.store.GetApproval(h.ctx, h.wsID, approvalID)
	if err != nil {
		t.Fatalf("get approval: %v", err)
	}
	if appr.Status != domain.ApprovalCancelled {
		t.Fatalf("approval after cancel = %s, want cancelled", appr.Status)
	}
	if _, err := h.store.DecideApproval(h.ctx, h.wsID, approvalID, h.userID,
		domain.ApprovalApproved, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("decide cancelled approval err = %v, want ErrConflict", err)
	}

	// Timeout: approval expires with the step and the run fails.
	run2, approvalID2 := parkGate("orph-timeout-"+h.suffix, 1)
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE workflow_run_steps SET started_at = now() - interval '10 seconds'
		 WHERE workflow_run_id = $1 AND step_key = 'gate'`, run2.ID); err != nil {
		t.Fatalf("backdate gate: %v", err)
	}
	h.ops.ReconcileWorkflows(h.ctx)
	final2, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run2.ID)
	if err != nil {
		t.Fatalf("get timeout run: %v", err)
	}
	if final2.Status != domain.WorkflowRunFailed {
		t.Fatalf("timeout run status = %s steps=%+v", final2.Status, final2.Steps)
	}
	appr2, err := h.store.GetApproval(h.ctx, h.wsID, approvalID2)
	if err != nil {
		t.Fatalf("get timeout approval: %v", err)
	}
	if appr2.Status != domain.ApprovalExpired {
		t.Fatalf("approval after timeout = %s, want expired", appr2.Status)
	}

	// Parked MCP node (high risk): cancel closes its approval too.
	handler := &workflowToolHandler{}
	orphTool := h.makeMCPTool(t, "orph-srv-"+h.suffix, "orph_tool_"+h.suffix, "high", handler)
	orphAgent := h.makeMockAgent(t, "orph-a-"+h.suffix)
	h.bindToolToAgent(t, orphAgent, orphTool, "never", true, nil)
	mcpWf := h.makeWorkflow(t, "orph-mcp-"+h.suffix, []WorkflowStepInput{
		{StepKey: "panggil", Name: "Panggil", Kind: "mcp", AgentID: orphAgent.ID,
			Config: map[string]any{
				"server_name": "orph-srv-" + h.suffix,
				"tool_name":   "orph_tool_" + h.suffix,
				"arguments":   map[string]any{},
			}},
	}, true)
	mcpRun, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, mcpWf.ID, nil)
	if err != nil {
		t.Fatalf("start mcp run: %v", err)
	}
	mcpStep := runStepByKey(mcpRun, "panggil")
	if mcpStep.Status != domain.WorkflowStepRunning || mcpStep.ApprovalID == nil {
		t.Fatalf("mcp node not parked: %+v", mcpStep)
	}
	if handler.calls != 0 {
		t.Fatalf("high-risk tool executed before approval: %d calls", handler.calls)
	}
	if _, err := h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, mcpRun.ID); err != nil {
		t.Fatalf("cancel mcp run: %v", err)
	}
	appr3, err := h.store.GetApproval(h.ctx, h.wsID, *mcpStep.ApprovalID)
	if err != nil {
		t.Fatalf("get mcp approval: %v", err)
	}
	if appr3.Status != domain.ApprovalCancelled {
		t.Fatalf("mcp approval after cancel = %s, want cancelled", appr3.Status)
	}
	if handler.calls != 0 {
		t.Fatalf("high-risk tool executed after cancel: %d calls", handler.calls)
	}
}

// Retry guard: a failed run can be retried exactly once (even under
// concurrent retries), and a run of an archived workflow cannot retry.
func TestWorkflowRetryGuardIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "retryguard-a-"+h.suffix)

	// Gate with a 1s timeout, backdated: deterministic failed run.
	makeFailedRun := func(slug string) (*domain.Workflow, *domain.WorkflowRun) {
		t.Helper()
		wf := h.makeWorkflow(t, slug, []WorkflowStepInput{
			{StepKey: "gate", Name: "Gate", Kind: "approval", PromptTemplate: "Setujui?",
				TimeoutSeconds: 1},
			{StepKey: "akhir", Name: "Akhir", AgentID: a.ID, PromptTemplate: "selesai",
				DependsOn: []string{"gate"}},
		}, true)
		run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
		if err != nil {
			t.Fatalf("start %s: %v", slug, err)
		}
		if _, err := h.pool.Exec(h.ctx,
			`UPDATE workflow_run_steps SET started_at = now() - interval '10 seconds'
			 WHERE workflow_run_id = $1 AND step_key = 'gate'`, run.ID); err != nil {
			t.Fatalf("backdate gate: %v", err)
		}
		h.ops.ReconcileWorkflows(h.ctx)
		final, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
		if err != nil || final.Status != domain.WorkflowRunFailed {
			t.Fatalf("failed run setup: status=%v err=%v", final.Status, err)
		}
		return wf, final
	}

	_, failed := makeFailedRun("retryguard-" + h.suffix)

	// Two concurrent retries: exactly one wins the claim.
	type retryResult struct {
		run *domain.WorkflowRun
		err error
	}
	results := make(chan retryResult, 2)
	for i := 0; i < 2; i++ {
		go func() {
			run, err := h.ops.RetryWorkflowRun(h.ctx, h.wsID, h.userID, failed.ID)
			results <- retryResult{run, err}
		}()
	}
	wins, losses := 0, 0
	var retryRun *domain.WorkflowRun
	for i := 0; i < 2; i++ {
		res := <-results
		if res.err == nil {
			wins++
			retryRun = res.run
		} else {
			losses++
			if !strings.Contains(res.err.Error(), "sudah pernah di-retry") {
				t.Fatalf("losing retry err = %v, want already-retried message", res.err)
			}
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatalf("concurrent retries wins=%d losses=%d, want 1/1", wins, losses)
	}
	// Sequential second retry is rejected too; exactly one retry row.
	if _, err := h.ops.RetryWorkflowRun(h.ctx, h.wsID, h.userID, failed.ID); err == nil ||
		!strings.Contains(err.Error(), "sudah pernah di-retry") {
		t.Fatalf("second retry err = %v, want already-retried rejection", err)
	}
	var retryRows int
	if err := h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM workflow_runs WHERE retry_of_id = $1`, failed.ID).Scan(&retryRows); err != nil {
		t.Fatalf("count retry rows: %v", err)
	}
	if retryRows != 1 {
		t.Fatalf("retry rows = %d, want exactly 1", retryRows)
	}
	if retryRun != nil {
		_, _ = h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, retryRun.ID)
	}

	// Archived workflow: its failed run cannot be retried.
	archWf, archFailed := makeFailedRun("retryguard-arch-" + h.suffix)
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, archWf.ID,
		domain.WorkflowArchived); err != nil {
		t.Fatalf("archive workflow: %v", err)
	}
	_, err := h.ops.RetryWorkflowRun(h.ctx, h.wsID, h.userID, archFailed.ID)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "diarsipkan") {
		t.Fatalf("retry archived workflow err = %v, want archived rejection", err)
	}
}

// Modern backup round-trip: agent + MCP + condition/QA-loop + branch +
// approval + adapter + escalation + backoff + positions + sticky + pin
// + webhook trigger (without secret) survive export/import into another
// workspace, with explicit warnings instead of silent truncation.
func TestBackupModernWorkflowRoundTripIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "bkmodern-a-"+h.suffix)
	handler := &workflowToolHandler{respond: func(_ int, _ ports.ToolExecutionRequest) map[string]any {
		return map[string]any{"ok": true}
	}}
	bkTool := h.makeMCPTool(t, "bkmodern-srv-"+h.suffix, "bkmodern_tool_"+h.suffix, "low", handler)
	h.bindToolToAgent(t, a, bkTool, "never", true, nil)

	wf := h.makeWorkflow(t, "bkmodern-"+h.suffix, []WorkflowStepInput{
		{StepKey: "naskah", Name: "Naskah", AgentID: a.ID, PromptTemplate: "Tulis {{input}}",
			PosX: 10, PosY: 20, MaxRetry: 1, RetryBackoffSeconds: 5,
			OnError: "escalate", EscalateTo: "penolong", OutputArtifact: "naskah.md"},
		{StepKey: "penolong", Name: "Penolong", AgentID: a.ID, PromptTemplate: "Tangani eskalasi",
			PosX: 10, PosY: 220},
		{StepKey: "echo", Name: "Echo MCP", Kind: "mcp", AgentID: a.ID, DependsOn: []string{"naskah"},
			PosX: 320, PosY: 20, RetryBackoffSeconds: 7,
			Config: map[string]any{
				"server_name": "bkmodern-srv-" + h.suffix,
				"tool_name":   "bkmodern_tool_" + h.suffix,
				"arguments":   map[string]any{"text": "{{step.naskah.result}}"},
			}},
		{StepKey: "kondisi", Name: "QA Lulus?", Kind: "condition", DependsOn: []string{"echo"},
			PosX: 620, PosY: 20,
			Config: map[string]any{
				"source_step": "echo", "operator": "contains", "value": "ok",
				"loop_target": "echo", "max_iterations": float64(2),
			}},
		{StepKey: "lolos", Name: "Lolos", AgentID: a.ID, PromptTemplate: "Terbitkan",
			DependsOn: []string{"kondisi"}, PosX: 920, PosY: 20,
			Config: map[string]any{"branch_of": "kondisi", "branch": "true"}},
		{StepKey: "manual", Name: "Manual", AgentID: a.ID, PromptTemplate: "Perbaiki manual",
			DependsOn: []string{"kondisi"}, PosX: 920, PosY: 220,
			Config: map[string]any{"branch_of": "kondisi", "branch": "false"}},
		{StepKey: "gate", Name: "Gate", Kind: "approval", PromptTemplate: "Setujui terbit?",
			DependsOn: []string{"lolos", "manual"}, PosX: 1220, PosY: 120},
		{StepKey: "kirim", Name: "Kirim Threads", Kind: "adapter", AgentID: a.ID, DependsOn: []string{"gate"},
			PosX: 1520, PosY: 120,
			Config: map[string]any{
				"platform":    "threads",
				"server_name": "bkmodern-srv-" + h.suffix,
				"tool_name":   "bkmodern_tool_" + h.suffix,
				"payload_mapping": map[string]any{
					"text": "{{step.naskah.result}}",
				},
			}},
	}, true)
	if _, err := h.ops.ReplaceWorkflowStickyNotes(h.ctx, h.wsID, h.userID, wf.ID, []StickyNoteInput{
		{Text: "Catatan backup modern", Color: "ungu", PosX: 40, PosY: 420, Width: 280, Height: 180},
	}); err != nil {
		t.Fatalf("sticky note: %v", err)
	}
	if _, err := h.ops.PinWorkflowStepData(h.ctx, h.wsID, h.userID, wf.ID, "naskah",
		map[string]any{"judul": "Pin Backup"}); err != nil {
		t.Fatalf("pin naskah: %v", err)
	}
	_, webhookSecret, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID,
		WorkflowTriggerInput{TriggerType: "webhook"})
	if err != nil || webhookSecret == "" {
		t.Fatalf("set webhook trigger: secret=%q err=%v", webhookSecret, err)
	}

	envelope, _, exportReport, err := h.ops.ExportWorkspace(h.ctx, h.wsID, h.userID, "password-backup-modern")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.Contains(string(envelope), webhookSecret) {
		t.Fatalf("envelope leaks webhook secret")
	}
	if exportReport.SecretsSkipped < 2 {
		t.Fatalf("export secrets_skipped = %d, want account + webhook counted", exportReport.SecretsSkipped)
	}

	// Fresh workspace B.
	suffixB := uuid.NewString()[:8]
	var userB, wsB uuid.UUID
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"bkmodern-b-"+suffixB+"@test.local", "BK Modern B").Scan(&userB); err != nil {
		t.Fatalf("seed user B: %v", err)
	}
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"BK Modern WS B", "bkmodern-b-"+suffixB, userB).Scan(&wsB); err != nil {
		t.Fatalf("seed workspace B: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1,$2,'owner')`,
		wsB, userB); err != nil {
		t.Fatalf("seed membership B: %v", err)
	}

	report, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-backup-modern")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if report.WorkflowsCreated != 1 {
		t.Fatalf("import report = %+v warnings=%v", report, report.Warnings)
	}
	joinedWarnings := strings.Join(report.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "tanpa secret") ||
		!strings.Contains(joinedWarnings, "dipulihkan sebagai draft") {
		t.Fatalf("import warnings must explain inactive trigger + draft, got: %v", report.Warnings)
	}
	if report.SecretsSkipped < 2 {
		t.Fatalf("import secrets_skipped = %d, want account + webhook counted", report.SecretsSkipped)
	}

	wfB, err := h.store.GetWorkflowBySlug(h.ctx, wsB, "bkmodern-"+h.suffix)
	if err != nil {
		t.Fatalf("workflow B: %v", err)
	}
	if wfB.Status != domain.WorkflowDraft {
		t.Fatalf("workflow B status = %s, want draft until trigger reactivated", wfB.Status)
	}
	if wfB.TriggerType != domain.WorkflowTriggerWebhook ||
		wfB.WebhookSecretHash != nil || wfB.WebhookSecretHint != nil {
		t.Fatalf("trigger B = %s hash=%v hint=%v, want webhook without secret",
			wfB.TriggerType, wfB.WebhookSecretHash, wfB.WebhookSecretHint)
	}
	if len(wfB.Steps) != 8 {
		t.Fatalf("workflow B steps = %d, want 8 whole: %+v", len(wfB.Steps), wfB.Steps)
	}
	byKey := map[string]domain.WorkflowStep{}
	for _, st := range wfB.Steps {
		byKey[st.StepKey] = st
	}
	naskah := byKey["naskah"]
	if naskah.EscalateTo == nil || *naskah.EscalateTo != "penolong" ||
		naskah.RetryBackoffSeconds != 5 || naskah.PosX != 10 || naskah.PosY != 20 ||
		naskah.OutputArtifact == nil || *naskah.OutputArtifact != "naskah.md" {
		t.Fatalf("naskah step lost fields: %+v", naskah)
	}
	echo := byKey["echo"]
	if echo.Kind != domain.WorkflowStepMCP || echo.RetryBackoffSeconds != 7 ||
		configString(echo.Config, "server_name") != "bkmodern-srv-"+h.suffix ||
		configString(echo.Config, "tool_name") != "bkmodern_tool_"+h.suffix ||
		configMap(echo.Config, "arguments")["text"] != "{{step.naskah.result}}" {
		t.Fatalf("echo MCP step lost config: %+v", echo)
	}
	kondisi := byKey["kondisi"]
	if configString(kondisi.Config, "loop_target") != "echo" ||
		configInt(kondisi.Config, "max_iterations") != 2 ||
		configString(kondisi.Config, "source_step") != "echo" {
		t.Fatalf("QA-loop condition lost config: %+v", kondisi)
	}
	if configString(byKey["lolos"].Config, "branch") != "true" ||
		configString(byKey["manual"].Config, "branch") != "false" {
		t.Fatalf("branch membership lost: lolos=%+v manual=%+v", byKey["lolos"], byKey["manual"])
	}
	kirim := byKey["kirim"]
	if kirim.Kind != domain.WorkflowStepAdapter ||
		configString(kirim.Config, "platform") != "threads" ||
		configMap(kirim.Config, "payload_mapping")["text"] != "{{step.naskah.result}}" {
		t.Fatalf("adapter step lost config: %+v", kirim)
	}
	if len(wfB.StickyNotes) != 1 || wfB.StickyNotes[0].Text != "Catatan backup modern" ||
		wfB.StickyNotes[0].Color != "ungu" {
		t.Fatalf("sticky notes B = %+v", wfB.StickyNotes)
	}
	if len(wfB.PinnedData) != 1 || wfB.PinnedData[0].StepKey != "naskah" {
		t.Fatalf("pinned data B = %+v", wfB.PinnedData)
	}
	if pinData, ok := wfB.PinnedData[0].Data.(map[string]any); !ok || pinData["judul"] != "Pin Backup" {
		t.Fatalf("pin data B = %#v", wfB.PinnedData[0].Data)
	}

	// Reactivation path: re-save trigger (fresh secret), then publish
	// passes the full gate in the restored workspace.
	if _, secretB, err := h.ops.SetWorkflowTrigger(h.ctx, wsB, userB, wfB.ID,
		WorkflowTriggerInput{TriggerType: "webhook"}); err != nil || secretB == "" || secretB == webhookSecret {
		t.Fatalf("reactivate trigger B: secret set=%v err=%v", secretB != "", err)
	}
	publishedB, err := h.ops.SetWorkflowStatus(h.ctx, wsB, userB, wfB.ID, domain.WorkflowPublished)
	if err != nil {
		t.Fatalf("publish restored workflow: %v", err)
	}
	if publishedB.Status != domain.WorkflowPublished {
		t.Fatalf("restored workflow status = %s", publishedB.Status)
	}

	// No silent truncation: a payload whose agent step references a
	// missing agent (with an MCP step after it) is skipped whole with a
	// warning naming the step, and creates nothing.
	badPayload := &backupPayload{
		Format: backupFormat, Version: backupVersion,
		Workspace: backupWorkspace{Name: "Bad", Slug: "bad"},
		Workflows: []backupWorkflow{{
			Slug: "bkmodern-bad-" + h.suffix, Name: "Bad Workflow", Status: "published",
			Steps: []backupWorkflowStep{
				{StepKey: "awal", Name: "Awal", Kind: "agent", AgentSlug: "agent-tidak-ada",
					PromptTemplate: "kerja"},
				{StepKey: "echo", Name: "Echo", Kind: "mcp", DependsOn: []string{"awal"},
					Config: map[string]any{"server_name": "x", "tool_name": "y"}},
			},
		}},
	}
	plain, err := json.Marshal(badPayload)
	if err != nil {
		t.Fatalf("marshal bad payload: %v", err)
	}
	badEnvelope, err := encryptBackup(plain, "password-backup-modern")
	if err != nil {
		t.Fatalf("encrypt bad payload: %v", err)
	}
	badReport, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, badEnvelope, "password-backup-modern")
	if err != nil {
		t.Fatalf("import bad payload: %v", err)
	}
	if badReport.WorkflowsCreated != 0 ||
		!strings.Contains(strings.Join(badReport.Warnings, "\n"), "dilewati utuh") ||
		!strings.Contains(strings.Join(badReport.Warnings, "\n"), "awal") {
		t.Fatalf("bad import report = %+v warnings=%v", badReport, badReport.Warnings)
	}
	if _, err := h.store.GetWorkflowBySlug(h.ctx, wsB, "bkmodern-bad-"+h.suffix); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("truncated workflow was created anyway: err=%v", err)
	}
}
