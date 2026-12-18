package application

import (
	"os"
	"strings"

	"github.com/google/uuid"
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

// M7 agent tool policy on MCP nodes: unbound/disabled tools are denied,
// approval_mode=always parks even a low-risk tool, and binding limits
// are enforced.
func TestWorkflowMCPNodeAgentPolicyIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{}
	tool := h.makeMCPTool(t, "pol-srv-"+h.suffix, "pol_tool_"+h.suffix, "low", handler)
	owner := h.makeMockAgent(t, "pol-owner-"+h.suffix)
	outsider := h.makeMockAgent(t, "pol-outsider-"+h.suffix)
	h.bindToolToAgent(t, owner, tool, "never", true, nil)

	mcpStep := func(agentID uuid.UUID) []WorkflowStepInput {
		return []WorkflowStepInput{
			{StepKey: "panggil", Name: "Panggil", Kind: "mcp", AgentID: agentID,
				Config: map[string]any{"server_name": "pol-srv-" + h.suffix, "tool_name": "pol_tool_" + h.suffix}},
		}
	}

	// Agent without a binding: publish gate rejects, test run fails
	// honestly with the policy code, handler never executes.
	denied := h.makeWorkflow(t, "pol-denied-"+h.suffix, mcpStep(outsider.ID), false)
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, denied.ID, domain.WorkflowPublished); err == nil ||
		!strings.Contains(err.Error(), "tidak terikat") {
		t.Fatalf("publish unbound mcp node err = %v, want policy rejection", err)
	}
	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, denied.ID, nil)
	if err != nil {
		t.Fatalf("test run denied: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	step := runStepByKey(final, "panggil")
	if final.Status != domain.WorkflowRunFailed || step.ErrorCode == nil || *step.ErrorCode != "tool_not_allowed_for_agent" {
		t.Fatalf("unbound run = %s code=%v, want failed tool_not_allowed_for_agent", final.Status, step.ErrorCode)
	}
	if handler.calls != 0 {
		t.Fatalf("forbidden tool executed %d times", handler.calls)
	}

	// Node without any agent owner is denied too.
	noAgent := h.makeWorkflow(t, "pol-noagent-"+h.suffix, []WorkflowStepInput{
		{StepKey: "panggil", Name: "Panggil", Kind: "mcp",
			Config: map[string]any{"server_name": "pol-srv-" + h.suffix, "tool_name": "pol_tool_" + h.suffix}},
	}, false)
	run, err = h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, noAgent.ID, nil)
	if err != nil {
		t.Fatalf("test run no agent: %v", err)
	}
	final = h.driveWorkflow(t, run.ID)
	step = runStepByKey(final, "panggil")
	if step.ErrorCode == nil || *step.ErrorCode != "mcp_agent_required" {
		t.Fatalf("no-agent code = %v, want mcp_agent_required", step.ErrorCode)
	}

	// Disabled binding is denied.
	disabledAgent := h.makeMockAgent(t, "pol-disabled-"+h.suffix)
	h.bindToolToAgent(t, disabledAgent, tool, "never", false, nil)
	disabledWf := h.makeWorkflow(t, "pol-disabled-wf-"+h.suffix, mcpStep(disabledAgent.ID), false)
	run, err = h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, disabledWf.ID, nil)
	if err != nil {
		t.Fatalf("test run disabled: %v", err)
	}
	final = h.driveWorkflow(t, run.ID)
	step = runStepByKey(final, "panggil")
	if step.ErrorCode == nil || *step.ErrorCode != "tool_binding_disabled" {
		t.Fatalf("disabled binding code = %v, want tool_binding_disabled", step.ErrorCode)
	}
	if handler.calls != 0 {
		t.Fatalf("disabled-binding tool executed %d times", handler.calls)
	}

	// Bound + enabled executes.
	okWf := h.makeWorkflow(t, "pol-ok-"+h.suffix, mcpStep(owner.ID), true)
	run, err = h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, okWf.ID, nil)
	if err != nil {
		t.Fatalf("run bound: %v", err)
	}
	final = h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded || handler.calls != 1 {
		t.Fatalf("bound run = %s calls=%d, want succeeded/1", final.Status, handler.calls)
	}

	// approval_mode=always parks even this low-risk tool.
	strict := h.makeMockAgent(t, "pol-strict-"+h.suffix)
	h.bindToolToAgent(t, strict, tool, "always", true, nil)
	strictWf := h.makeWorkflow(t, "pol-strict-wf-"+h.suffix, mcpStep(strict.ID), true)
	run, err = h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, strictWf.ID, nil)
	if err != nil {
		t.Fatalf("run strict: %v", err)
	}
	parked, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("get strict run: %v", err)
	}
	step = runStepByKey(parked, "panggil")
	if step.Status != domain.WorkflowStepRunning || step.ApprovalID == nil {
		t.Fatalf("approval_mode=always step = %+v, want parked on approval", step)
	}
	if handler.calls != 1 {
		t.Fatalf("strict tool executed before approval: calls=%d", handler.calls)
	}
	if _, err := h.runtime.DecideApproval(h.ctx, h.wsID, h.userID, *step.ApprovalID, "approved", nil); err != nil {
		t.Fatalf("approve strict: %v", err)
	}
	final = h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded || handler.calls != 2 {
		t.Fatalf("strict run after approval = %s calls=%d", final.Status, handler.calls)
	}

	// Binding limit max_input_bytes is enforced.
	limited := h.makeMockAgent(t, "pol-limited-"+h.suffix)
	h.bindToolToAgent(t, limited, tool, "never", true, map[string]any{"max_input_bytes": float64(8)})
	limitedWf := h.makeWorkflow(t, "pol-limited-wf-"+h.suffix, []WorkflowStepInput{
		{StepKey: "panggil", Name: "Panggil", Kind: "mcp", AgentID: limited.ID,
			Config: map[string]any{"server_name": "pol-srv-" + h.suffix, "tool_name": "pol_tool_" + h.suffix,
				"arguments": map[string]any{"query": "argumen yang jelas lebih dari delapan byte"}}},
	}, true)
	run, err = h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, limitedWf.ID, nil)
	if err != nil {
		t.Fatalf("run limited: %v", err)
	}
	final = h.driveWorkflow(t, run.ID)
	step = runStepByKey(final, "panggil")
	if step.ErrorCode == nil || *step.ErrorCode != "input_too_large" {
		t.Fatalf("limited code = %v, want input_too_large", step.ErrorCode)
	}
	if handler.calls != 2 {
		t.Fatalf("over-limit tool executed: calls=%d", handler.calls)
	}
}

// M7 backup DR drill: export a workspace with knowledge, rooms,
// messages, runs and audit, restore into a fresh empty workspace, and
// verify the data is actually back (search works, history counts,
// draft-vs-live dirty state preserved, secrets absent, re-import
// dedupes history).
func TestBackupDRRestoreDrillIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "dr-a-"+h.suffix)

	// Knowledge assigned to the agent.
	if _, err := h.ops.CreateKnowledgeSource(h.ctx, h.wsID, h.userID, CreateKnowledgeInput{
		Name: "SOP Kopi " + h.suffix, SourceType: "sop", Collection: "Operasional",
		Description: "Prosedur seduh", Content: "Seduh kopi tubruk dengan air 92 derajat selama empat menit.",
		AgentIDs: []uuid.UUID{a.ID},
	}); err != nil {
		t.Fatalf("create knowledge: %v", err)
	}

	// Room + member + message.
	room, _, err := h.runtime.CreateRoom(h.ctx, CreateRoomInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "Ruang DR " + h.suffix,
		Slug: "dr-room-" + h.suffix, Visibility: "private",
		MemberAgentIDs: []uuid.UUID{a.ID},
	})
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `
		INSERT INTO messages (workspace_id, room_id, sender_type, sender_user_id, content, correlation_id)
		VALUES ($1,$2,'user',$3,'Halo dari sebelum backup',$4)`,
		h.wsID, room.ID, h.userID, uuid.New()); err != nil {
		t.Fatalf("seed message: %v", err)
	}

	// Published workflow, one succeeded run, then a dirty draft edit.
	wf := h.makeWorkflow(t, "dr-wf-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja V1", AgentID: a.ID, PromptTemplate: "Versi satu"},
	}, true)
	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	if final := h.driveWorkflow(t, run.ID); final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("source run status = %s", final.Status)
	}
	if _, err := h.ops.UpdateWorkflow(h.ctx, wf.ID, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: wf.Slug, Name: wf.Name,
		Steps: []WorkflowStepInput{
			{StepKey: "kerja", Name: "Kerja V2 draft", AgentID: a.ID, PromptTemplate: "Versi dua"},
		},
	}); err != nil {
		t.Fatalf("dirty edit: %v", err)
	}

	envelope, _, exportReport, err := h.ops.ExportWorkspace(h.ctx, h.wsID, h.userID, "password-dr-drill")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	for _, table := range []string{"knowledge_sources", "rooms", "messages", "workflow_runs", "task_runs", "audit_logs"} {
		if exportReport.HistoryRows[table] == 0 {
			t.Fatalf("export history %s = 0 rows", table)
		}
	}
	if strings.Contains(string(envelope), "m6-credential") {
		t.Fatal("envelope leaks account credential")
	}

	// Fresh empty workspace B (the DR target).
	suffixB := uuid.NewString()[:8]
	var userB, wsB uuid.UUID
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"dr-b-"+suffixB+"@test.local", "DR B").Scan(&userB); err != nil {
		t.Fatalf("seed user B: %v", err)
	}
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"DR WS B", "dr-b-"+suffixB, userB).Scan(&wsB); err != nil {
		t.Fatalf("seed workspace B: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1,$2,'owner')`,
		wsB, userB); err != nil {
		t.Fatalf("seed membership B: %v", err)
	}

	report, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-dr-drill")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, table := range []string{"knowledge_sources", "knowledge_chunks", "rooms", "messages", "workflow_runs", "workflow_run_steps", "tasks", "task_runs", "audit_logs"} {
		if report.HistoryRows[table] == 0 {
			t.Fatalf("restored history %s = 0 (warnings=%v)", table, report.Warnings)
		}
	}

	count := func(query string, args ...any) int {
		var n int
		if err := h.pool.QueryRow(h.ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("count %q: %v", query, err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM messages WHERE workspace_id=$1 AND content LIKE 'Halo dari sebelum%'`, wsB); n != 1 {
		t.Fatalf("restored messages = %d", n)
	}
	if n := count(`SELECT count(*) FROM room_members WHERE workspace_id=$1`, wsB); n != 1 {
		t.Fatalf("restored room members = %d", n)
	}
	if n := count(`SELECT count(*) FROM knowledge_source_agents WHERE workspace_id=$1`, wsB); n != 1 {
		t.Fatalf("restored knowledge bindings = %d", n)
	}
	if n := count(`SELECT count(*) FROM workflow_runs WHERE workspace_id=$1 AND status='succeeded'`, wsB); n != 1 {
		t.Fatalf("restored succeeded workflow runs = %d", n)
	}
	auditBefore := count(`SELECT count(*) FROM audit_logs WHERE workspace_id=$1`, wsB)
	if auditBefore == 0 {
		t.Fatal("audit trail not restored")
	}

	// Knowledge search works on restored chunks.
	agentsB, err := h.store.ListAgents(h.ctx, wsB)
	if err != nil || len(agentsB) != 1 {
		t.Fatalf("agents B = %v err=%v", agentsB, err)
	}
	chunks, err := h.ops.RetrieveForAgent(h.ctx, wsB, agentsB[0].ID, "kopi tubruk", 5)
	if err != nil || len(chunks) == 0 {
		t.Fatalf("restored knowledge retrieval chunks=%d err=%v", len(chunks), err)
	}

	// Draft-vs-live dirty state preserved: draft V2, live V1.
	wfB, err := h.store.GetWorkflowBySlug(h.ctx, wsB, wf.Slug)
	if err != nil {
		t.Fatalf("workflow B: %v", err)
	}
	if !wfB.HasUnpublishedChanges() {
		t.Fatal("restored workflow lost its unpublished-changes state")
	}
	if len(wfB.LiveSteps()) != 1 || wfB.LiveSteps()[0].Name != "Kerja V1" {
		t.Fatalf("restored live steps = %+v", wfB.LiveSteps())
	}
	if len(wfB.Steps) != 1 || wfB.Steps[0].Name != "Kerja V2 draft" {
		t.Fatalf("restored draft steps = %+v", wfB.Steps)
	}

	// Accounts restored without secrets.
	accountsB, _ := h.store.ListAccounts(h.ctx, wsB)
	for _, acc := range accountsB {
		if acc.SecretRefID != nil {
			t.Fatal("restored account carries a secret reference")
		}
	}

	// Re-import dedupes history (no duplicate messages/audit).
	report2, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-dr-drill")
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if report2.HistoryRows["messages"] != 0 || report2.HistoryRows["audit_logs"] != 0 {
		t.Fatalf("re-import duplicated history: %+v", report2.HistoryRows)
	}
	if n := count(`SELECT count(*) FROM messages WHERE workspace_id=$1`, wsB); n != 1 {
		t.Fatalf("messages after re-import = %d", n)
	}
}

// Scheduled backup writes an encrypted file per workspace and prunes.
func TestScheduledBackupIntegration(t *testing.T) {
	h := setupOps(t)
	// The shared test DB accumulates hundreds of workspaces; archive the
	// others for this test so scheduled backup only exports ours.
	rows, err := h.pool.Query(h.ctx, `UPDATE workspaces SET archived_at=now() WHERE id<>$1 AND archived_at IS NULL RETURNING id`, h.wsID)
	if err != nil {
		t.Fatalf("archive others: %v", err)
	}
	var archived []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err == nil {
			archived = append(archived, id)
		}
	}
	rows.Close()
	defer func() {
		_, _ = h.pool.Exec(h.ctx, `UPDATE workspaces SET archived_at=NULL WHERE id=ANY($1)`, archived)
	}()
	dir := t.TempDir()
	written, err := h.ops.RunScheduledBackup(h.ctx, dir, "password-jadwal-backup", 2)
	if err != nil {
		t.Fatalf("scheduled backup: %v", err)
	}
	if len(written) == 0 {
		t.Fatal("scheduled backup wrote no files")
	}
	for _, path := range written {
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			t.Fatalf("backup file %s unreadable: %v", path, err)
		}
		if strings.Contains(string(data), "m6-credential") {
			t.Fatal("scheduled backup leaks credential")
		}
	}
}
