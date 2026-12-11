package application

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestWorkflowFlowIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	if err := postgres.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x77}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetWorkflowRepository(store)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"wf-"+suffix+"@test.local", "WF").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"WF WS", "wf-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	// Create: draft workflow + v1 skeleton.
	wf, v1, err := runtimeSvc.CreateWorkflow(ctx, wsID, userID, "Konten pipeline "+suffix, "riset lalu tulis")
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if wf.Status != domain.WorkflowDraft || v1.VersionNo != 1 || len(v1.Definition.Nodes) != 2 {
		t.Fatalf("unexpected create result: wf=%+v v1=%+v", wf, v1)
	}

	// Run before publish must conflict.
	if _, err := runtimeSvc.RunWorkflow(ctx, wsID, userID, wf.ID); err == nil {
		t.Fatal("run before publish must fail")
	}

	// Save a two-step draft definition (updates v1 in place).
	agentID := uuid.NewString()
	def := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			{Key: "start", Type: "start", Config: map[string]any{}},
			{Key: "agent_1", Type: "agent_task", Config: map[string]any{"agent_id": agentID, "prompt": "riset dulu"}},
			{Key: "delay_1", Type: "delay", Config: map[string]any{"seconds": float64(30)}},
			{Key: "end", Type: "end", Config: map[string]any{}},
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "agent_1"},
			{Source: "agent_1", Target: "delay_1"},
			{Source: "delay_1", Target: "end"},
		},
	}
	saved, err := runtimeSvc.SaveWorkflowDefinition(ctx, wsID, userID, wf.ID, def)
	if err != nil {
		t.Fatalf("save definition: %v", err)
	}
	if saved.ID != v1.ID || saved.VersionNo != 1 {
		t.Fatalf("draft save must update v1 in place, got v%d %s", saved.VersionNo, saved.ID)
	}

	// Validate + publish.
	errs, err := runtimeSvc.ValidateWorkflowDefinition(ctx, wsID, wf.ID, nil)
	if err != nil || len(errs) != 0 {
		t.Fatalf("validate: errs=%v err=%v", errs, err)
	}
	published, verrs, err := runtimeSvc.PublishWorkflow(ctx, wsID, userID, wf.ID)
	if err != nil || len(verrs) != 0 || published == nil || published.PublishedAt == nil {
		t.Fatalf("publish: published=%v verrs=%v err=%v", published, verrs, err)
	}
	detail, err := runtimeSvc.GetWorkflowDetail(ctx, wsID, wf.ID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.Workflow.Status != domain.WorkflowPublished || detail.Published == nil {
		t.Fatalf("after publish: %+v", detail)
	}

	// Editing after publish creates a new draft version; published stays.
	saved2, err := runtimeSvc.SaveWorkflowDefinition(ctx, wsID, userID, wf.ID, def)
	if err != nil {
		t.Fatalf("save after publish: %v", err)
	}
	if saved2.VersionNo != 2 || saved2.PublishedAt != nil {
		t.Fatalf("expected new draft v2, got v%d published=%v", saved2.VersionNo, saved2.PublishedAt)
	}

	// Run + list + cancel.
	run, err := runtimeSvc.RunWorkflow(ctx, wsID, userID, wf.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Status != domain.WorkflowRunQueued || run.VersionID != published.ID {
		t.Fatalf("unexpected run: %+v", run)
	}
	runs, err := runtimeSvc.ListWorkflowRunsPaged(ctx, wsID, wf.ID, domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil || runs.Meta.TotalItems != 1 || len(runs.Items) != 1 {
		t.Fatalf("list runs: total=%d err=%v", runs.Meta.TotalItems, err)
	}
	cancelled, err := runtimeSvc.CancelWorkflowRun(ctx, wsID, userID, run.ID)
	if err != nil || cancelled.Status != domain.WorkflowRunCancelled {
		t.Fatalf("cancel: %+v err=%v", cancelled, err)
	}
	if _, err := runtimeSvc.CancelWorkflowRun(ctx, wsID, userID, run.ID); err == nil {
		t.Fatal("second cancel must fail")
	}

	// Invalid definition cannot publish.
	bad, _, err := runtimeSvc.CreateWorkflow(ctx, wsID, userID, "Bad "+suffix, "")
	if err != nil {
		t.Fatalf("create bad workflow: %v", err)
	}
	badDef := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			{Key: "start", Type: "start", Config: map[string]any{}},
			{Key: "agent_1", Type: "agent_task", Config: map[string]any{}},
			{Key: "end", Type: "end", Config: map[string]any{}},
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "agent_1"},
			{Source: "agent_1", Target: "end"},
		},
	}
	if _, err := runtimeSvc.SaveWorkflowDefinition(ctx, wsID, userID, bad.ID, badDef); err != nil {
		t.Fatalf("save bad definition: %v", err)
	}
	vBad, verrs, err := runtimeSvc.PublishWorkflow(ctx, wsID, userID, bad.ID)
	if err != nil || vBad != nil || len(verrs) == 0 {
		t.Fatalf("publish invalid: v=%v verrs=%v err=%v", vBad, verrs, err)
	}

	// Paged list with status filter.
	res, err := runtimeSvc.ListWorkflowsPaged(ctx, wsID, "published", domain.PageRequest{Page: 1, PerPage: 10})
	if err != nil || res.Meta.TotalItems != 1 {
		t.Fatalf("list published: total=%d err=%v", res.Meta.TotalItems, err)
	}
}
