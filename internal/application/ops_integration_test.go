package application

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// opsHarness is the shared M6 integration fixture: isolated user/workspace
// per test on the test database, mock provider agents that really execute.
type opsHarness struct {
	ctx      context.Context
	pool     *pgxpool.Pool
	store    *postgres.Store
	ops      *OpsUseCase
	runtime  *RuntimeUseCase
	agents   *AgentUseCase
	accounts *AccountUseCase
	wsID     uuid.UUID
	userID   uuid.UUID
	suffix   string
}

func setupOps(t *testing.T) *opsHarness {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x6d}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	audit := NewAuditService(store, log)
	accountsSvc := NewAccountUseCase(store, store, store, v, mock.New(), audit)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	ops := NewOpsUseCase(store, agentsSvc, accountsSvc, runtimeSvc, audit, log)
	ops.SetSecretVault(v, store)
	runtimeSvc.SetNotifier(ops)
	accountsSvc.SetNotifier(ops)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"m6-"+suffix+"@test.local", "M6 Test").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"M6 WS "+suffix, "m6-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1,$2,'owner')`,
		wsID, userID); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	return &opsHarness{
		ctx: ctx, pool: pool, store: store, ops: ops, runtime: runtimeSvc,
		agents: agentsSvc, accounts: accountsSvc, wsID: wsID, userID: userID, suffix: suffix,
	}
}

// makeMockAgent creates a published agent bound to a connected mock account.
func (h *opsHarness) makeMockAgent(t *testing.T, slug string) *domain.Agent {
	t.Helper()
	acc, err := h.accounts.Connect(h.ctx, ConnectAccountInput{
		WorkspaceID: h.wsID, UserID: h.userID, ProviderKey: "mock",
		Credential: "m6-credential-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect mock account: %v", err)
	}
	agent, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: slug, DisplayName: "Agent " + slug,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		PersonaName: "Persona " + slug, SystemInstruction: "Kamu agent uji.",
		ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind account: %v", err)
	}
	if err := h.agents.Publish(h.ctx, h.wsID, h.userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish agent: %v", err)
	}
	fresh, err := h.agents.Get(h.ctx, h.wsID, agent.ID)
	if err != nil {
		t.Fatalf("reload agent: %v", err)
	}
	return fresh
}

// driveWorkflow processes queued runs and reconciles until the workflow
// run is terminal or the deadline passes.
func (h *opsHarness) driveWorkflow(t *testing.T, runID uuid.UUID) *domain.WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		processed, err := h.runtime.ProcessNext(h.ctx, "m6-test-worker")
		if err != nil {
			t.Fatalf("process next: %v", err)
		}
		h.ops.ReconcileWorkflows(h.ctx)
		run, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, runID)
		if err != nil {
			t.Fatalf("get workflow run: %v", err)
		}
		if run.Status.IsTerminal() {
			return run
		}
		if !processed {
			time.Sleep(50 * time.Millisecond)
		}
	}
	run, _ := h.ops.GetWorkflowRun(h.ctx, h.wsID, runID)
	t.Fatalf("workflow run %s not terminal in time, status=%s steps=%+v", runID, run.Status, run.Steps)
	return nil
}

func TestWorkflowLifecycleIntegration(t *testing.T) {
	h := setupOps(t)
	a1 := h.makeMockAgent(t, "wf-a-"+h.suffix)
	a2 := h.makeMockAgent(t, "wf-b-"+h.suffix)

	// Invalid DAG is rejected.
	_, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "wf-cycle-" + h.suffix, Name: "Cycle",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: a1.ID, PromptTemplate: "x", DependsOn: []string{"dua"}},
			{StepKey: "dua", Name: "Dua", AgentID: a2.ID, PromptTemplate: "y", DependsOn: []string{"satu"}},
		},
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("cycle workflow err = %v, want ErrInvalidInput", err)
	}

	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "wf-main-" + h.suffix, Name: "Workflow Utama",
		Description: "Dua langkah berurutan",
		Steps: []WorkflowStepInput{
			{StepKey: "riset", Name: "Riset", AgentID: a1.ID, PromptTemplate: "Riset topik: {{input}}"},
			{StepKey: "ringkas", Name: "Ringkas", AgentID: a2.ID,
				PromptTemplate: "Ringkas hasil berikut: {{previous_result}}", DependsOn: []string{"riset"}},
		},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if wf.Status != domain.WorkflowDraft || len(wf.Steps) != 2 {
		t.Fatalf("workflow = %+v", wf)
	}

	// Draft cannot run.
	if _, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("run draft err = %v, want ErrConflict", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish workflow: %v", err)
	}

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "kopi tubruk"})
	if err != nil {
		t.Fatalf("start workflow run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("workflow run status = %s, steps=%+v", final.Status, final.Steps)
	}
	for _, st := range final.Steps {
		if st.Status != domain.WorkflowStepSucceeded || st.TaskRunID == nil {
			t.Fatalf("step %+v not succeeded with task run", st)
		}
	}
	// Second step prompt must carry the first step result (mock echoes prompt).
	if final.Steps[1].ResultSummary == nil ||
		!strings.Contains(*final.Steps[1].ResultSummary, "kopi tubruk") {
		t.Fatalf("step2 result does not contain propagated input: %v", final.Steps[1].ResultSummary)
	}
	// task_runs.workflow_run_id linked.
	var linked int
	if err := h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM task_runs WHERE workflow_run_id = $1`, run.ID).Scan(&linked); err != nil {
		t.Fatalf("count linked runs: %v", err)
	}
	if linked != 2 {
		t.Fatalf("linked task runs = %d, want 2", linked)
	}

	// Cross-workspace isolation.
	if _, err := h.ops.GetWorkflow(h.ctx, uuid.New(), wf.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-workspace get err = %v, want ErrNotFound", err)
	}
}

func TestWorkflowCancelAndRetryIntegration(t *testing.T) {
	h := setupOps(t)
	// Agent without account binding: its step task fails at validation
	// (no_binding), which fails the workflow; retry re-runs from failure.
	agent, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "wf-nobind-" + h.suffix, DisplayName: "NoBind",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		PersonaName: "NoBind", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := h.agents.Publish(h.ctx, h.wsID, h.userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	// Bind a primary account so the workflow passes the publish gate;
	// the binding is removed again after publish so the step task still
	// fails at validation (no_binding) when the run executes.
	bindAcc, err := h.accounts.Connect(h.ctx, ConnectAccountInput{
		WorkspaceID: h.wsID, UserID: h.userID, ProviderKey: "mock",
		Credential: "m6-bind-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect bind account: %v", err)
	}
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, []BindingInput{
		{AccountID: bindAcc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind account: %v", err)
	}
	okAgent := h.makeMockAgent(t, "wf-ok-"+h.suffix)

	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "wf-fail-" + h.suffix, Name: "Workflow Gagal",
		Steps: []WorkflowStepInput{
			{StepKey: "awal", Name: "Awal", AgentID: okAgent.ID, PromptTemplate: "mulai {{input}}"},
			{StepKey: "gagal", Name: "Gagal", AgentID: agent.ID, PromptTemplate: "lanjut", DependsOn: []string{"awal"}},
			{StepKey: "akhir", Name: "Akhir", AgentID: okAgent.ID, PromptTemplate: "selesai", DependsOn: []string{"gagal"}},
		},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish workflow: %v", err)
	}
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, nil); err != nil {
		t.Fatalf("unbind account after publish: %v", err)
	}
	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "uji"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunFailed {
		t.Fatalf("status = %s, want failed (%+v)", final.Status, final.Steps)
	}
	if final.Steps[0].Status != domain.WorkflowStepSucceeded ||
		final.Steps[1].Status != domain.WorkflowStepFailed ||
		final.Steps[2].Status != domain.WorkflowStepSkipped {
		t.Fatalf("step states = %s/%s/%s", final.Steps[0].Status, final.Steps[1].Status, final.Steps[2].Status)
	}

	// Fix the binding, then retry: succeeded step carried, rest re-run.
	acc, err := h.accounts.Connect(h.ctx, ConnectAccountInput{
		WorkspaceID: h.wsID, UserID: h.userID, ProviderKey: "mock",
		Credential: "m6-fix-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect fix account: %v", err)
	}
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind fix account: %v", err)
	}
	retry, err := h.ops.RetryWorkflowRun(h.ctx, h.wsID, h.userID, run.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retry.RetryOfID == nil || *retry.RetryOfID != run.ID {
		t.Fatalf("retry_of = %v", retry.RetryOfID)
	}
	finalRetry := h.driveWorkflow(t, retry.ID)
	if finalRetry.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("retry status = %s (%+v)", finalRetry.Status, finalRetry.Steps)
	}
	if finalRetry.Steps[0].TaskRunID == nil || final.Steps[0].TaskRunID == nil ||
		*finalRetry.Steps[0].TaskRunID != *final.Steps[0].TaskRunID {
		t.Fatalf("succeeded step not carried over on retry")
	}

	// Cancel a fresh run before driving it.
	run2, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "batal"})
	if err != nil {
		t.Fatalf("start run2: %v", err)
	}
	cancelled, err := h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, run2.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelled.Status != domain.WorkflowRunCancelled {
		t.Fatalf("cancelled status = %s", cancelled.Status)
	}
	if _, err := h.ops.CancelWorkflowRun(h.ctx, h.wsID, h.userID, run2.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("cancel terminal err = %v, want ErrConflict", err)
	}
}

func TestAnalyticsSummaryIntegration(t *testing.T) {
	h := setupOps(t)
	agent := h.makeMockAgent(t, "an-a-"+h.suffix)
	if _, _, _, err := h.runtime.SubmitTask(h.ctx, SubmitTaskInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "analytics uji"},
	}); err != nil {
		t.Fatalf("submit task: %v", err)
	}
	// Drain the queued run so it lands in succeeded.
	for i := 0; i < 20; i++ {
		processed, err := h.runtime.ProcessNext(h.ctx, "m6-analytics-worker")
		if err != nil {
			t.Fatalf("process: %v", err)
		}
		if !processed {
			break
		}
	}
	sum, err := h.ops.AnalyticsSummary(h.ctx, h.wsID, 7)
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if sum.AgentsTotal != 1 || sum.AccountsTotal != 1 {
		t.Fatalf("agents=%d accounts=%d, want 1/1", sum.AgentsTotal, sum.AccountsTotal)
	}
	if sum.RunsTotal < 1 || sum.RunsByStatus["succeeded"] < 1 {
		t.Fatalf("runs total=%d by_status=%v", sum.RunsTotal, sum.RunsByStatus)
	}
	if len(sum.DailyRuns) != 7 {
		t.Fatalf("daily series len = %d, want 7", len(sum.DailyRuns))
	}
	if len(sum.AgentRuns) != 1 || sum.AgentRuns[0].Succeeded < 1 {
		t.Fatalf("agent runs = %+v", sum.AgentRuns)
	}
	if len(sum.AccountRows) != 1 || sum.AccountRows[0].BoundAgentCnt != 1 {
		t.Fatalf("account rows = %+v", sum.AccountRows)
	}
	// Other workspace sees zeros.
	other, err := h.ops.AnalyticsSummary(h.ctx, uuid.New(), 7)
	if err != nil {
		t.Fatalf("analytics other: %v", err)
	}
	if other.AgentsTotal != 0 || other.RunsTotal != 0 {
		t.Fatalf("cross-workspace leak: %+v", other)
	}
}

func TestNotificationsFromRealEventsIntegration(t *testing.T) {
	h := setupOps(t)
	agent := h.makeMockAgent(t, "nt-a-"+h.suffix)

	// Run terminal event -> notification.
	if _, _, _, err := h.runtime.SubmitTask(h.ctx, SubmitTaskInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "notifikasi uji"},
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	for i := 0; i < 20; i++ {
		processed, err := h.runtime.ProcessNext(h.ctx, "m6-notif-worker")
		if err != nil {
			t.Fatalf("process: %v", err)
		}
		if !processed {
			break
		}
	}

	// Approval pending event -> notification (dedupe on repeat).
	appr := &domain.Approval{
		ID: uuid.New(), WorkspaceID: h.wsID, ResourceType: domain.ApprovalResourceRun,
		ResourceID: uuid.New(), ActionSummary: "Persetujuan uji notifikasi",
		RiskLevel: domain.RiskMedium, Status: domain.ApprovalPending,
	}
	h.ops.NotifyApprovalPending(h.ctx, appr)
	h.ops.NotifyApprovalPending(h.ctx, appr)

	// Workflow terminal event -> notification.
	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "nt-wf-" + h.suffix, Name: "WF Notif",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: agent.ID, PromptTemplate: "halo {{input}}"},
		},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish: %v", err)
	}
	wrun, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "dunia"})
	if err != nil {
		t.Fatalf("start workflow: %v", err)
	}
	if final := h.driveWorkflow(t, wrun.ID); final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("workflow status = %s", final.Status)
	}

	page, err := h.ops.ListNotifications(h.ctx, h.wsID, h.userID, false, domain.PageRequest{Page: 1, PerPage: 50})
	if err != nil {
		t.Fatalf("list notifications: %v", err)
	}
	types := map[string]int{}
	for _, n := range page.Items {
		types[n.Type]++
	}
	if types[domain.NotifyRunSucceeded] < 1 {
		t.Fatalf("no run_succeeded notification: %v", types)
	}
	if types[domain.NotifyApprovalPending] != 1 {
		t.Fatalf("approval notifications = %d, want 1 (dedupe)", types[domain.NotifyApprovalPending])
	}
	if types[domain.NotifyWorkflowSucceeded] != 1 {
		t.Fatalf("workflow notifications = %d, want 1", types[domain.NotifyWorkflowSucceeded])
	}

	unread, err := h.ops.UnreadNotifications(h.ctx, h.wsID, h.userID)
	if err != nil || unread != len(page.Items) {
		t.Fatalf("unread = %d err=%v, want %d", unread, err, len(page.Items))
	}
	if err := h.ops.MarkNotificationRead(h.ctx, h.wsID, h.userID, page.Items[0].ID); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if _, err := h.ops.MarkAllNotificationsRead(h.ctx, h.wsID, h.userID); err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if unread, _ := h.ops.UnreadNotifications(h.ctx, h.wsID, h.userID); unread != 0 {
		t.Fatalf("unread after mark-all = %d", unread)
	}
	// Retention: nothing old enough yet; invalid window rejected.
	if deleted, err := h.ops.PurgeReadNotifications(h.ctx, h.wsID, h.userID, 90); err != nil || deleted != 0 {
		t.Fatalf("purge deleted=%d err=%v", deleted, err)
	}
	if _, err := h.ops.PurgeReadNotifications(h.ctx, h.wsID, h.userID, 3); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("purge short window err = %v", err)
	}

	// Push subscription foundation: stored, status honest about VAPID.
	if err := h.ops.SubscribePush(h.ctx, h.wsID, h.userID,
		"https://push.example.test/sub/"+h.suffix, "p256dh-test", "auth-test", "go-test"); err != nil {
		t.Fatalf("subscribe push: %v", err)
	}
	status, err := h.ops.PushStatus(h.ctx, h.wsID, h.userID)
	if err != nil {
		t.Fatalf("push status: %v", err)
	}
	if status.Configured || status.SendingActive || status.SubscriptionCnt != 1 {
		t.Fatalf("push status = %+v, want unconfigured with 1 subscription", status)
	}
	if err := h.ops.UnsubscribePush(h.ctx, h.wsID, h.userID,
		"https://push.example.test/sub/"+h.suffix); err != nil {
		t.Fatalf("unsubscribe push: %v", err)
	}
}

func TestBackupRoundTripIntegration(t *testing.T) {
	h := setupOps(t)
	agent := h.makeMockAgent(t, "bk-a-"+h.suffix)

	skill, err := h.agents.CreateSkill(h.ctx, CreateSkillInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "Skill Backup " + h.suffix,
		Slug: "bk-skill-" + h.suffix, Description: "skill uji", ContentRef: "skills/bk.md",
	})
	if err != nil {
		t.Fatalf("create skill: %v", err)
	}
	active := "active"
	if _, err := h.agents.UpdateSkill(h.ctx, UpdateSkillInput{
		WorkspaceID: h.wsID, UserID: h.userID, SkillID: skill.ID, Status: &active,
	}); err != nil {
		t.Fatalf("activate skill: %v", err)
	}

	srv, err := h.runtime.CreateMCPServer(h.ctx, CreateMCPServerInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "bk-mcp-" + h.suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
		Secret: "mcp-secret-uji-" + h.suffix,
	})
	if err != nil {
		t.Fatalf("create mcp server: %v", err)
	}
	if _, err := h.runtime.CreateMCPTool(h.ctx, CreateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ServerID: srv.ID, ToolName: "bk_tool",
		Description: "tool uji", RiskLevel: "low",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}); err != nil {
		t.Fatalf("create mcp tool: %v", err)
	}

	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "bk-wf-" + h.suffix, Name: "WF Backup",
		Steps: []WorkflowStepInput{
			{StepKey: "satu", Name: "Satu", AgentID: agent.ID, PromptTemplate: "halo {{input}}"},
		},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish workflow: %v", err)
	}

	envelope, filename, exportReport, err := h.ops.ExportWorkspace(h.ctx, h.wsID, h.userID, "password-backup-uji")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if filename == "" || exportReport.SecretsSkipped < 2 {
		t.Fatalf("export filename=%q report=%+v", filename, exportReport)
	}
	if strings.Contains(string(envelope), "mcp-secret-uji") {
		t.Fatalf("envelope leaks MCP secret")
	}

	// Fresh empty workspace B.
	suffixB := uuid.NewString()[:8]
	var userB, wsB uuid.UUID
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"m6b-"+suffixB+"@test.local", "M6 B").Scan(&userB); err != nil {
		t.Fatalf("seed user B: %v", err)
	}
	if err := h.pool.QueryRow(h.ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"M6 WS B", "m6b-"+suffixB, userB).Scan(&wsB); err != nil {
		t.Fatalf("seed workspace B: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1,$2,'owner')`,
		wsB, userB); err != nil {
		t.Fatalf("seed membership B: %v", err)
	}

	if _, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-salah-uji"); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("import wrong password err = %v", err)
	}
	report, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-backup-uji")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if report.AgentsCreated != 1 || report.SkillsCreated != 1 ||
		report.WorkflowsCreated != 1 || report.MCPServersUpsert != 1 || report.MCPToolsUpsert != 1 {
		t.Fatalf("import report = %+v", report)
	}
	// The only expected warning is the honest note that workspace
	// identity/settings were restored from the backup (M7 DR).
	for _, w := range report.Warnings {
		if !strings.Contains(w, "pengaturan workspace dipulihkan") {
			t.Fatalf("unexpected import warning: %v", report.Warnings)
		}
	}

	agentsB, err := h.store.ListAgents(h.ctx, wsB)
	if err != nil || len(agentsB) != 1 || agentsB[0].ActiveVersionID == nil {
		t.Fatalf("agents B = %+v err=%v", agentsB, err)
	}
	skillsB, _ := h.store.ListSkills(h.ctx, wsB)
	if len(skillsB) != 1 || skillsB[0].Status != domain.SkillActive {
		t.Fatalf("skills B = %+v", skillsB)
	}
	serversB, _ := h.store.ListMCPServers(h.ctx, wsB)
	if len(serversB) != 1 || serversB[0].SecretRefID != nil || serversB[0].Status != domain.MCPServerDraft {
		t.Fatalf("servers B = %+v (secret must not restore, status draft)", serversB)
	}
	toolsB, _ := h.store.ListMCPTools(h.ctx, wsB, serversB[0].ID)
	if len(toolsB) != 1 || toolsB[0].ToolName != "bk_tool" {
		t.Fatalf("tools B = %+v", toolsB)
	}
	wfB, err := h.store.GetWorkflowBySlug(h.ctx, wsB, "bk-wf-"+h.suffix)
	if err != nil || wfB.Status != domain.WorkflowPublished || len(wfB.Steps) != 1 {
		t.Fatalf("workflow B = %+v err=%v", wfB, err)
	}
	accountsB, _ := h.store.ListAccounts(h.ctx, wsB)
	if len(accountsB) != 1 || accountsB[0].ConnectionStatus != domain.ConnDisconnected || accountsB[0].SecretRefID != nil {
		t.Fatalf("accounts B = %+v (must restore disconnected, no secret)", accountsB)
	}

	// Re-import merges without duplicates or deletion.
	report2, err := h.ops.ImportWorkspace(h.ctx, wsB, userB, envelope, "password-backup-uji")
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if report2.AgentsCreated != 0 || report2.WorkflowsCreated != 0 || report2.SkillsCreated != 0 {
		t.Fatalf("re-import created duplicates: %+v", report2)
	}
	agentsB2, _ := h.store.ListAgents(h.ctx, wsB)
	if len(agentsB2) != 1 {
		t.Fatalf("agents B after re-import = %d", len(agentsB2))
	}
	history, err := h.ops.BackupHistory(h.ctx, wsB, domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil || len(history.Items) != 2 {
		t.Fatalf("backup history B = %d err=%v", len(history.Items), err)
	}
}
