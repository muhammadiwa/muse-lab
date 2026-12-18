package application

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Stitch-alignment integration tests: triggers, fan-out, approval gate,
// timeout/retry/on-error, metrics, and the content pipeline template.
// Same harness as the M6 tests (real Postgres + mock provider agents).

func (h *opsHarness) makeWorkflow(t *testing.T, slug string, steps []WorkflowStepInput, publish bool) *domain.Workflow {
	t.Helper()
	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: slug, Name: "Workflow " + slug, Steps: steps,
	})
	if err != nil {
		t.Fatalf("create workflow %s: %v", slug, err)
	}
	if publish {
		if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
			t.Fatalf("publish workflow %s: %v", slug, err)
		}
		wf, err = h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
		if err != nil {
			t.Fatalf("reload workflow: %v", err)
		}
	}
	return wf
}

func TestWorkflowWebhookTriggerIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "wh-a-"+h.suffix)
	wf := h.makeWorkflow(t, "wh-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerjakan: {{input}}"},
	}, false)

	// Enable webhook while draft: secret returned once, only hint stored.
	updated, secret, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "webhook",
	})
	if err != nil {
		t.Fatalf("set webhook trigger: %v", err)
	}
	if secret == "" || updated.WebhookSecretHint == nil || *updated.WebhookSecretHint != secret[len(secret)-4:] {
		t.Fatalf("secret/hint mismatch: hint=%v", updated.WebhookSecretHint)
	}
	if updated.WebhookSecretHash == nil || *updated.WebhookSecretHash == secret {
		t.Fatalf("secret must be stored hashed, not plaintext")
	}

	// Draft workflow must not run from webhook.
	if _, err := h.ops.FireWorkflowWebhook(h.ctx, wf.ID, secret, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("webhook on draft err = %v, want ErrConflict", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish: %v", err)
	}
	// Wrong secret is indistinguishable from unknown workflow.
	if _, err := h.ops.FireWorkflowWebhook(h.ctx, wf.ID, "whsec_salah", nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("webhook wrong secret err = %v, want ErrNotFound", err)
	}
	run, err := h.ops.FireWorkflowWebhook(h.ctx, wf.ID, secret,
		map[string]any{"prompt": "dari webhook", "payload": map[string]any{"prompt": "dari webhook"}})
	if err != nil {
		t.Fatalf("fire webhook: %v", err)
	}
	if run.TriggerSource != "webhook" {
		t.Fatalf("trigger_source = %q, want webhook", run.TriggerSource)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("webhook run status = %s", final.Status)
	}

	// Rotating replaces the secret; the old one stops working.
	_, secret2, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "webhook", RotateWebhookSecret: true,
	})
	if err != nil || secret2 == "" || secret2 == secret {
		t.Fatalf("rotate secret: %v", err)
	}
	if _, err := h.ops.FireWorkflowWebhook(h.ctx, wf.ID, secret, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("old secret err = %v, want ErrNotFound", err)
	}
	// Switching to manual clears the secret.
	manual, _, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{TriggerType: "manual"})
	if err != nil {
		t.Fatalf("set manual: %v", err)
	}
	if manual.WebhookSecretHash != nil || manual.WebhookSecretHint != nil {
		t.Fatalf("manual trigger must clear webhook secret")
	}
}

func TestWorkflowScheduleTriggerIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "sch-a-"+h.suffix)
	wf := h.makeWorkflow(t, "sch-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Kerja terjadwal"},
	}, true)

	updated, _, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "schedule", ScheduleKind: "daily", ScheduleTime: "07:00", ScheduleTimezone: "Asia/Jakarta",
	})
	if err != nil {
		t.Fatalf("set schedule: %v", err)
	}
	if updated.NextRunAt == nil || !updated.NextRunAt.After(time.Now()) {
		t.Fatalf("next_run_at = %v, want future", updated.NextRunAt)
	}
	if _, _, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "schedule", ScheduleKind: "daily", ScheduleTime: "99:99",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid schedule time err = %v", err)
	}

	// Force the slot due and reconcile: exactly one schedule run starts
	// and next_run_at advances into the future.
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE workflows SET next_run_at = now() - interval '1 minute' WHERE id = $1`, wf.ID); err != nil {
		t.Fatalf("force due: %v", err)
	}
	h.ops.ReconcileWorkflows(h.ctx)
	h.ops.ReconcileWorkflows(h.ctx) // second tick must not double-fire
	runs, err := h.ops.ListWorkflowRuns(h.ctx, h.wsID, wf.ID, domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs.Items) != 1 || runs.Items[0].TriggerSource != "schedule" {
		t.Fatalf("schedule runs = %+v, want exactly one schedule run", runs.Items)
	}
	fresh, err := h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if fresh.NextRunAt == nil || !fresh.NextRunAt.After(time.Now()) || fresh.LastTriggeredAt == nil {
		t.Fatalf("after fire next=%v last=%v", fresh.NextRunAt, fresh.LastTriggeredAt)
	}
	final := h.driveWorkflow(t, runs.Items[0].ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("schedule run status = %s", final.Status)
	}
}

func TestWorkflowFanOutApprovalIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "fan-a-"+h.suffix)
	wf := h.makeWorkflow(t, "fan-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "awal", Name: "Awal", AgentID: a.ID, PromptTemplate: "Mulai {{input}}"},
		{StepKey: "riset", Name: "Riset", AgentID: a.ID, PromptTemplate: "Riset", DependsOn: []string{"awal"}},
		{StepKey: "ide", Name: "Ide", AgentID: a.ID, PromptTemplate: "Ide", DependsOn: []string{"awal"}},
		{StepKey: "gabung", Name: "Gabung", AgentID: a.ID,
			PromptTemplate: "Gabung {{step.riset.result}} + {{step.ide.result}}",
			DependsOn:      []string{"riset", "ide"}},
		{StepKey: "qa", Name: "QA Gate", Kind: "approval", PromptTemplate: "Setujui hasil gabungan?",
			DependsOn: []string{"gabung"}},
		{StepKey: "akhir", Name: "Akhir", AgentID: a.ID, PromptTemplate: "Selesai", DependsOn: []string{"qa"}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "topik"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	// Drive until the approval gate is pending.
	deadline := time.Now().Add(30 * time.Second)
	var approvalID *uuid.UUID
	fanOutSubmitted := false
	for time.Now().Before(deadline) {
		_, _ = h.runtime.ProcessNext(h.ctx, "fan-test-worker")
		h.ops.ReconcileWorkflows(h.ctx)
		current, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		byKey := map[string]domain.WorkflowRunStep{}
		for _, st := range current.Steps {
			byKey[st.StepKey] = st
		}
		// Fan-out: both branches get tasks from one reconcile pass.
		if byKey["riset"].TaskRunID != nil && byKey["ide"].TaskRunID != nil {
			fanOutSubmitted = true
		}
		if byKey["qa"].Status == domain.WorkflowStepRunning && byKey["qa"].ApprovalID != nil {
			approvalID = byKey["qa"].ApprovalID
			break
		}
		if current.Status.IsTerminal() {
			t.Fatalf("run terminal before approval: %s steps=%+v", current.Status, current.Steps)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !fanOutSubmitted {
		t.Fatalf("fan-out branches were not both submitted")
	}
	if approvalID == nil {
		t.Fatalf("approval gate never became pending")
	}
	// The run must pause at the gate: akhir not submitted yet.
	paused, _ := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	for _, st := range paused.Steps {
		if st.StepKey == "akhir" && st.Status != domain.WorkflowStepPending {
			t.Fatalf("akhir status = %s before approval, want pending", st.Status)
		}
	}
	note := "oke lanjut"
	if _, err := h.store.DecideApproval(h.ctx, h.wsID, *approvalID, h.userID, domain.ApprovalApproved, &note); err != nil {
		t.Fatalf("decide approval: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("final status = %s steps=%+v", final.Status, final.Steps)
	}
	for _, st := range final.Steps {
		if st.Status != domain.WorkflowStepSucceeded {
			t.Fatalf("step %s status = %s", st.StepKey, st.Status)
		}
	}
}

func TestWorkflowRetryContinueAndTimeoutIntegration(t *testing.T) {
	h := setupOps(t)
	good := h.makeMockAgent(t, "rc-good-"+h.suffix)
	// Unpublished agent: submit always conflicts (agent_not_runnable).
	bad, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "rc-bad-" + h.suffix, DisplayName: "Agent Belum Publish",
	})
	if err != nil {
		t.Fatalf("create bad agent: %v", err)
	}
	// Draft + test run: the unpublished agent cannot pass the publish gate.
	wf := h.makeWorkflow(t, "rc-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "gagal", Name: "Gagal Terus", AgentID: bad.ID, PromptTemplate: "x",
			MaxRetry: 1, OnError: "continue"},
		{StepKey: "lanjut", Name: "Tetap Lanjut", AgentID: good.ID, PromptTemplate: "lanjut",
			DependsOn: []string{"gagal"}},
	}, false)
	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("continue-policy run status = %s steps=%+v", final.Status, final.Steps)
	}
	if final.Steps[0].Status != domain.WorkflowStepFailed || final.Steps[0].Attempt != 2 {
		t.Fatalf("failed step = %+v, want failed with 2 attempts (1 + max_retry 1)", final.Steps[0])
	}
	if final.Steps[1].Status != domain.WorkflowStepSucceeded {
		t.Fatalf("dependent step = %+v, want succeeded", final.Steps[1])
	}

	// Timeout: a running step past its timeout fails with step_timeout.
	wf2 := h.makeWorkflow(t, "rc-timeout-"+h.suffix, []WorkflowStepInput{
		{StepKey: "lambat", Name: "Lambat", AgentID: good.ID, PromptTemplate: "lambat",
			TimeoutSeconds: 1},
	}, true)
	run2, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf2.ID, nil)
	if err != nil {
		t.Fatalf("start timeout run: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE workflow_run_steps SET started_at = now() - interval '10 seconds'
		 WHERE workflow_run_id = $1`, run2.ID); err != nil {
		t.Fatalf("backdate step: %v", err)
	}
	h.ops.ReconcileWorkflows(h.ctx)
	timedOut, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run2.ID)
	if err != nil {
		t.Fatalf("get timeout run: %v", err)
	}
	if timedOut.Status != domain.WorkflowRunFailed ||
		timedOut.Steps[0].ErrorCode == nil || *timedOut.Steps[0].ErrorCode != "step_timeout" {
		t.Fatalf("timeout run = %s step=%+v, want failed/step_timeout", timedOut.Status, timedOut.Steps[0])
	}
}

func TestWorkflowMetricsAndAggregatesIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "met-a-"+h.suffix)
	wf := h.makeWorkflow(t, "met-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "satu {{input}}",
			OutputArtifact: "satu.json"},
		{StepKey: "dua", Name: "Dua", AgentID: a.ID, PromptTemplate: "dua {{previous_result}}",
			DependsOn: []string{"satu"}},
	}, true)
	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "metrik"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s", final.Status)
	}
	// Mock provider reports units, not tokens: tokens must stay absent.
	for _, st := range final.Steps {
		if st.Tokens != nil {
			t.Fatalf("step %s tokens = %d, want nil (provider did not report tokens)", st.StepKey, *st.Tokens)
		}
		if len(st.ToolCalls) != 0 {
			t.Fatalf("step %s tool calls = %+v, want none", st.StepKey, st.ToolCalls)
		}
	}
	// Simulate a provider that really reported tokens + one MCP call on
	// step satu, then metrics must surface exactly those numbers.
	stepOne := final.Steps[0]
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE task_runs SET usage = '{"input_tokens": 100, "output_tokens": 23}'::jsonb WHERE id = $1`,
		*stepOne.TaskRunID); err != nil {
		t.Fatalf("set usage: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `
		INSERT INTO tool_invocations (id, workspace_id, run_id, agent_id, tool_name, tool_call_id,
		    status, input_redacted, duration_ms, trace_id, finished_at)
		VALUES ($1,$2,$3,$4,'web_search','call-1','succeeded','{"query":"kopi"}'::jsonb,214,$5,now())`,
		uuid.New(), h.wsID, *stepOne.TaskRunID, a.ID, uuid.New()); err != nil {
		t.Fatalf("insert invocation: %v", err)
	}
	withMetrics, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("get run with metrics: %v", err)
	}
	if withMetrics.Steps[0].Tokens == nil || *withMetrics.Steps[0].Tokens != 123 {
		t.Fatalf("step satu tokens = %v, want 123", withMetrics.Steps[0].Tokens)
	}
	if len(withMetrics.Steps[0].ToolCalls) != 1 ||
		withMetrics.Steps[0].ToolCalls[0].ToolName != "web_search" ||
		withMetrics.Steps[0].ToolCalls[0].DurationMs == nil ||
		*withMetrics.Steps[0].ToolCalls[0].DurationMs != 214 {
		t.Fatalf("step satu tool calls = %+v", withMetrics.Steps[0].ToolCalls)
	}

	// List aggregates: 1 succeeded, 0 failed, success rate 100.
	list, err := h.ops.ListWorkflows(h.ctx, h.wsID, "", domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil {
		t.Fatalf("list workflows: %v", err)
	}
	var found *domain.Workflow
	for i := range list.Items {
		if list.Items[i].ID == wf.ID {
			found = &list.Items[i]
		}
	}
	if found == nil || found.RunsSucceeded != 1 || found.RunsFailed != 0 ||
		found.SuccessRatePercent() == nil || *found.SuccessRatePercent() != 100 ||
		found.LastRunStatus == nil || *found.LastRunStatus != "succeeded" {
		t.Fatalf("aggregates = %+v", found)
	}
}

func TestWorkflowTemplateAndValidateIntegration(t *testing.T) {
	h := setupOps(t)
	// No agents yet: template creation conflicts honestly.
	if _, err := h.ops.CreateWorkflowFromTemplate(h.ctx, h.wsID, h.userID, "content-pipeline"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("template without agents err = %v, want ErrConflict", err)
	}
	h.makeMockAgent(t, "tpl-a-"+h.suffix)
	wf, err := h.ops.CreateWorkflowFromTemplate(h.ctx, h.wsID, h.userID, "content-pipeline")
	if err != nil {
		t.Fatalf("create from template: %v", err)
	}
	agentSteps, approvalSteps := 0, 0
	for _, st := range wf.Steps {
		switch st.Kind {
		case domain.WorkflowStepAgent:
			agentSteps++
			if st.AgentID == nil {
				t.Fatalf("template agent step %s has no agent", st.StepKey)
			}
		case domain.WorkflowStepApproval:
			approvalSteps++
		}
	}
	if agentSteps != 9 || approvalSteps != 1 {
		t.Fatalf("template steps agent=%d approval=%d, want 9+1", agentSteps, approvalSteps)
	}
	issues, err := h.ops.ValidateWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("template validate issues = %v, want none", issues)
	}
	// Second instantiation gets a suffixed slug instead of conflicting.
	wf2, err := h.ops.CreateWorkflowFromTemplate(h.ctx, h.wsID, h.userID, "content-pipeline")
	if err != nil {
		t.Fatalf("create template again: %v", err)
	}
	if wf2.Slug == wf.Slug {
		t.Fatalf("template slugs collide: %s", wf2.Slug)
	}
	// Test run works on the draft template (before publish).
	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "brief uji"})
	if err != nil {
		t.Fatalf("test run draft: %v", err)
	}
	if run.TriggerSource != "test" {
		t.Fatalf("test run source = %q", run.TriggerSource)
	}
	// Cancel it: the QA gate would otherwise pause the run.
	if _, err := h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, run.ID); err != nil {
		t.Fatalf("cancel test run: %v", err)
	}
	// Revisions: creation snapshot exists at version 1.
	revisions, err := h.ops.ListWorkflowRevisions(h.ctx, h.wsID, wf.ID)
	if err != nil || len(revisions) != 1 || revisions[0].Version != 1 || revisions[0].StepCount != 10 {
		t.Fatalf("revisions = %+v err=%v", revisions, err)
	}
}
