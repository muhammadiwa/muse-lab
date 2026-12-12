package application

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type workflowEngineHarness struct {
	svc   *RuntimeUseCase
	store *postgres.Store
	pool  *pgxpool.Pool
	ws    uuid.UUID
	user  uuid.UUID
}

func setupWorkflowEngine(t *testing.T) *workflowEngineHarness {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x78}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	svc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	svc.SetWorkflowRepository(store)

	suffix := uuid.NewString()[:8]
	h := &workflowEngineHarness{svc: svc, store: store, pool: pool}
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"wfe-"+suffix+"@test.local", "WFE").Scan(&h.user); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"WFE WS", "wfe-"+suffix, h.user).Scan(&h.ws); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	return h
}

func (h *workflowEngineHarness) publishRun(t *testing.T, name string, steps []domain.WorkflowNodeDef) *domain.WorkflowRun {
	t.Helper()
	ctx := context.Background()
	wf, _, err := h.svc.CreateWorkflow(ctx, h.ws, h.user, name, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	nodes := []domain.WorkflowNodeDef{{Key: "start", Type: "start", Config: map[string]any{}}}
	nodes = append(nodes, steps...)
	nodes = append(nodes, domain.WorkflowNodeDef{Key: "end", Type: "end", Config: map[string]any{}})
	edges := []domain.WorkflowEdgeDef{}
	for i := 0; i < len(nodes)-1; i++ {
		edges = append(edges, domain.WorkflowEdgeDef{Source: nodes[i].Key, Target: nodes[i+1].Key})
	}
	def := domain.WorkflowDefinition{Nodes: nodes, Edges: edges}
	if _, err := h.svc.SaveWorkflowDefinition(ctx, h.ws, h.user, wf.ID, def); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, verrs, err := h.svc.PublishWorkflow(ctx, h.ws, h.user, wf.ID); err != nil || len(verrs) > 0 {
		t.Fatalf("publish: verrs=%v err=%v", verrs, err)
	}
	run, err := h.svc.RunWorkflow(ctx, h.ws, h.user, wf.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return run
}

func (h *workflowEngineHarness) driveUntil(t *testing.T, runID uuid.UUID, want func(domain.WorkflowRunStatus) bool) *domain.WorkflowRun {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(30 * time.Second)
	for {
		run, err := h.svc.GetWorkflowRun(ctx, h.ws, runID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		if want(run.Status) {
			return run
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s stuck at %s after deadline (current=%v results=%v)", runID, run.Status, run.CurrentNodeKey, run.NodeResults)
		}
		processed, err := h.svc.ProcessNextWorkflowRun(ctx, "test-engine")
		if err != nil {
			t.Fatalf("process: %v", err)
		}
		if !processed {
			time.Sleep(1100 * time.Millisecond)
		}
	}
}

func resultByKey(results []domain.WorkflowNodeResult, key string) *domain.WorkflowNodeResult {
	for i := range results {
		if results[i].NodeKey == key {
			return &results[i]
		}
	}
	return nil
}

func TestWorkflowEngineLinearSuccess(t *testing.T) {
	h := setupWorkflowEngine(t)
	run := h.publishRun(t, "linear", []domain.WorkflowNodeDef{
		{Key: "notify_1", Type: "notify", Config: map[string]any{"message": "halo"}},
		{Key: "delay_1", Type: "delay", Config: map[string]any{"seconds": float64(1)}},
		{Key: "transform_1", Type: "transform", Config: map[string]any{"note": "petakan output"}},
	})
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed || s == domain.WorkflowRunCancelled
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	for _, key := range []string{"start", "notify_1", "delay_1", "transform_1", "end"} {
		res := resultByKey(final.NodeResults, key)
		if res == nil || res.Status != "succeeded" {
			t.Fatalf("node %s: %+v", key, res)
		}
	}
}

func TestWorkflowEngineApprovalParkResume(t *testing.T) {
	h := setupWorkflowEngine(t)
	ctx := context.Background()
	run := h.publishRun(t, "approval", []domain.WorkflowNodeDef{
		{Key: "approval_1", Type: "approval", Config: map[string]any{"summary": "Setujui konten ini"}},
		{Key: "notify_1", Type: "notify", Config: map[string]any{"message": "disetujui"}},
	})
	parked := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunWaitingApproval || s == domain.WorkflowRunFailed || s == domain.WorkflowRunSucceeded
	})
	if parked.Status != domain.WorkflowRunWaitingApproval {
		t.Fatalf("want waiting_approval, got %s results=%v", parked.Status, parked.NodeResults)
	}
	appr, err := h.store.GetApprovalByResource(ctx, h.ws, domain.ApprovalResourceWorkflowRun, run.ID)
	if err != nil {
		t.Fatalf("approval by resource: %v", err)
	}
	if appr.Status != domain.ApprovalPending {
		t.Fatalf("approval status = %s", appr.Status)
	}
	if _, err := h.svc.DecideApproval(ctx, h.ws, h.user, appr.ID, "approved", nil); err != nil {
		t.Fatalf("decide: %v", err)
	}
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed || s == domain.WorkflowRunCancelled
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("after approval want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	res := resultByKey(final.NodeResults, "approval_1")
	if res == nil || res.Status != "succeeded" || res.ApprovalID != appr.ID.String() {
		t.Fatalf("approval node result: %+v", res)
	}
}

func TestWorkflowEngineAgentTaskFailureAndRetry(t *testing.T) {
	h := setupWorkflowEngine(t)
	ctx := context.Background()
	run := h.publishRun(t, "agent missing", []domain.WorkflowNodeDef{
		{Key: "agent_1", Type: "agent_task", Config: map[string]any{"agent_id": uuid.NewString(), "prompt": "kerjakan"}},
	})
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunFailed || s == domain.WorkflowRunSucceeded
	})
	if final.Status != domain.WorkflowRunFailed {
		t.Fatalf("want failed, got %s", final.Status)
	}
	res := resultByKey(final.NodeResults, "agent_1")
	if res == nil || res.Error != "agent_submit_failed" {
		t.Fatalf("agent node result: %+v", res)
	}

	retried, err := h.svc.RetryWorkflowRun(ctx, h.ws, h.user, run.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Status != domain.WorkflowRunQueued {
		t.Fatalf("after retry want queued, got %s", retried.Status)
	}
	final2 := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunFailed || s == domain.WorkflowRunSucceeded
	})
	// Retry resets attempt, so the second execution claims attempt 1
	// again and re-executes the node (fails the same way here).
	if final2.Status != domain.WorkflowRunFailed || final2.Attempt != 1 {
		t.Fatalf("second failure: status=%s attempt=%d", final2.Status, final2.Attempt)
	}
	if res := resultByKey(final2.NodeResults, "agent_1"); res == nil || res.Error != "agent_submit_failed" {
		t.Fatalf("second agent node result: %+v", res)
	}
}

func TestWorkflowEngineConsecutiveDelays(t *testing.T) {
	h := setupWorkflowEngine(t)
	run := h.publishRun(t, "two delays", []domain.WorkflowNodeDef{
		{Key: "delay_1", Type: "delay", Config: map[string]any{"seconds": float64(1)}},
		{Key: "delay_2", Type: "delay", Config: map[string]any{"seconds": float64(1)}},
	})
	start := time.Now()
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	if elapsed := time.Since(start); elapsed < 1900*time.Millisecond {
		t.Fatalf("two 1s delays must both wait, elapsed=%v", elapsed)
	}
}

func TestWorkflowEngineLongDelayNotStolen(t *testing.T) {
	h := setupWorkflowEngine(t)
	ctx := context.Background()
	run := h.publishRun(t, "long delay", []domain.WorkflowNodeDef{
		{Key: "delay_1", Type: "delay", Config: map[string]any{"seconds": float64(3600)}},
	})
	if _, err := h.svc.ProcessNextWorkflowRun(ctx, "test-engine"); err != nil {
		t.Fatalf("process: %v", err)
	}
	parked, err := h.svc.GetWorkflowRun(ctx, h.ws, run.ID)
	if err != nil || parked.Status != domain.WorkflowRunRunning || parked.NextRunAt == nil {
		t.Fatalf("want parked running with wake, got %+v err=%v", parked, err)
	}
	// Backdate started_at beyond the stale window: a future delay
	// wake must still protect the run from reclaim.
	if _, err := h.pool.Exec(ctx, `UPDATE workflow_runs SET started_at = now() - interval '11 minutes' WHERE id = $1`, run.ID); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	for i := 0; i < 3; i++ {
		_, _ = h.svc.ProcessNextWorkflowRun(ctx, "test-engine")
	}
	after, err := h.svc.GetWorkflowRun(ctx, h.ws, run.ID)
	if err != nil {
		t.Fatalf("get after: %v", err)
	}
	if after.Status != domain.WorkflowRunRunning || after.Attempt != parked.Attempt {
		t.Fatalf("delayed run stolen: status=%s attempt=%d want running attempt=%d", after.Status, after.Attempt, parked.Attempt)
	}
}

func (h *workflowEngineHarness) publishRunGraph(t *testing.T, name string, def domain.WorkflowDefinition) *domain.WorkflowRun {
	t.Helper()
	ctx := context.Background()
	wf, _, err := h.svc.CreateWorkflow(ctx, h.ws, h.user, name, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := h.svc.SaveWorkflowDefinition(ctx, h.ws, h.user, wf.ID, def); err != nil {
		t.Fatalf("save graph: %v", err)
	}
	if _, verrs, err := h.svc.PublishWorkflow(ctx, h.ws, h.user, wf.ID); err != nil || len(verrs) > 0 {
		t.Fatalf("publish graph: verrs=%v err=%v", verrs, err)
	}
	run, err := h.svc.RunWorkflow(ctx, h.ws, h.user, wf.ID)
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	return run
}

func TestWorkflowEngineFanOut(t *testing.T) {
	h := setupWorkflowEngine(t)
	def := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			{Key: "start", Type: "start", Config: map[string]any{}},
			{Key: "a", Type: "notify", Config: map[string]any{"message": "A"}},
			{Key: "b", Type: "notify", Config: map[string]any{"message": "B"}},
			{Key: "end", Type: "end", Config: map[string]any{}},
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "a"},
			{Source: "start", Target: "b"},
			{Source: "a", Target: "end"},
			{Source: "b", Target: "end"},
		},
	}
	run := h.publishRunGraph(t, "fanout", def)
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	for _, key := range []string{"a", "b", "end"} {
		if res := resultByKey(final.NodeResults, key); res == nil || res.Status != "succeeded" {
			t.Fatalf("fanout node %s: %+v", key, res)
		}
	}
}

func TestWorkflowEngineConditionBranch(t *testing.T) {
	h := setupWorkflowEngine(t)
	def := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			{Key: "start", Type: "start", Config: map[string]any{}},
			{Key: "notify_1", Type: "notify", Config: map[string]any{"message": "yes"}},
			{Key: "cond", Type: "condition", Config: map[string]any{}},
			{Key: "yes_branch", Type: "notify", Config: map[string]any{"message": "Y"}},
			{Key: "no_branch", Type: "notify", Config: map[string]any{"message": "N"}},
			{Key: "end", Type: "end", Config: map[string]any{}},
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "notify_1"},
			{Source: "notify_1", Target: "cond"},
			{Source: "cond", Target: "yes_branch", Condition: "message == yes"},
			{Source: "cond", Target: "no_branch", Condition: "default"},
			{Source: "yes_branch", Target: "end"},
			{Source: "no_branch", Target: "end"},
		},
	}
	run := h.publishRunGraph(t, "condition", def)
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	if res := resultByKey(final.NodeResults, "yes_branch"); res == nil || res.Status != "succeeded" {
		t.Fatalf("yes_branch: %+v", res)
	}
	if res := resultByKey(final.NodeResults, "no_branch"); res == nil || res.Status != "skipped" {
		t.Fatalf("no_branch want skipped, got %+v", res)
	}
}

func TestWorkflowEngineMCPToolNode(t *testing.T) {
	h := setupWorkflowEngine(t)
	ctx := context.Background()
	fake := &fakeMCPClient{callOut: map[string]any{"echo": "hi"}}
	h.svc.SetMCPClient(fake)
	suffix := uuid.NewString()[:8]
	srv, err := h.svc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: h.ws, UserID: h.user, Name: "wf-mcp-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create mcp server: %v", err)
	}
	tool, err := h.svc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: h.ws, UserID: h.user, ServerID: srv.ID, ToolName: "echo_text",
		RiskLevel: "low", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
	})
	if err != nil {
		t.Fatalf("create mcp tool: %v", err)
	}
	if _, err := h.svc.UpdateMCPTool(ctx, UpdateMCPToolInput{
		WorkspaceID: h.ws, UserID: h.user, ToolID: tool.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}
	run := h.publishRun(t, "mcp node", []domain.WorkflowNodeDef{
		{Key: "tool_1", Type: "mcp_tool", Config: map[string]any{"tool_id": tool.ID.String(), "arguments": map[string]any{"text": "hi"}}},
	})
	final := h.driveUntil(t, run.ID, func(s domain.WorkflowRunStatus) bool {
		return s == domain.WorkflowRunSucceeded || s == domain.WorkflowRunFailed
	})
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("want succeeded, got %s results=%v", final.Status, final.NodeResults)
	}
	res := resultByKey(final.NodeResults, "tool_1")
	if res == nil || res.Status != "succeeded" || res.Output["invocation_id"] == nil {
		t.Fatalf("tool node result: %+v", res)
	}
}
