package application

import (
	"bytes"
	"context"
	"errors"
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

// Integration coverage for the EP-08 agent-detail backend additions:
// status pause/resume transitions, agent-scoped tasks/logs/metrics read
// models. Skipped when TEST_DATABASE_URL is not provided.
func TestAgentEP08DetailIntegration(t *testing.T) {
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

	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x44}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agents, store, store, store, audit, log)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	suffix := uuid.NewString()[:8]

	agent, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "ep08-detail-" + suffix, DisplayName: "EP08 Detail",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	// Draft agents cannot pause (draft -> disabled is not in the diagram).
	if _, err := agents.SetStatus(ctx, wsID, userID, agent.ID, "disabled"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("draft pause err = %v, want ErrConflict", err)
	}
	// Presence states are not settable over the API.
	if _, err := agents.SetStatus(ctx, wsID, userID, agent.ID, "busy"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("busy status err = %v, want ErrInvalidInput", err)
	}
	if _, err := agents.SetStatus(ctx, wsID, userID, uuid.New(), "disabled"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown agent status err = %v, want ErrNotFound", err)
	}

	ver, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "EP08 Persona", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := agents.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// Pause then resume a ready agent.
	paused, err := agents.SetStatus(ctx, wsID, userID, agent.ID, "disabled")
	if err != nil || paused.Status != domain.AgentDisabled {
		t.Fatalf("pause = %+v err=%v, want disabled", paused, err)
	}
	resumed, err := agents.SetStatus(ctx, wsID, userID, agent.ID, "ready")
	if err != nil || resumed.Status != domain.AgentReady {
		t.Fatalf("resume = %+v err=%v, want ready", resumed, err)
	}

	// Secret-less fixture account on the mock provider (any worker can run it).
	acc := &domain.MuseAccount{
		ID: uuid.New(), WorkspaceID: wsID, ProviderKey: "mock",
		Label: "ep08-fixture-" + suffix, ConnectionStatus: domain.ConnConnected,
		CreatedBy: &userID,
	}
	if err := store.CreateAccount(ctx, acc); err != nil {
		t.Fatalf("create fixture account: %v", err)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind fixture: %v", err)
	}

	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "detail ep08"},
	})
	if err != nil {
		t.Fatalf("submit task: %v", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		r, err := runtimeSvc.GetRun(ctx, wsID, run.ID)
		if err == nil && r.Status.IsTerminal() {
			if r.Status != domain.RunSucceeded {
				t.Fatalf("run status = %s, want succeeded", r.Status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run not terminal before deadline (err=%v)", err)
		}
		_, _ = runtimeSvc.ProcessNext(ctx, "w-ep08-detail")
		time.Sleep(50 * time.Millisecond)
	}

	entries, err := runtimeSvc.ListAgentTasks(ctx, wsID, agent.ID, 10)
	if err != nil {
		t.Fatalf("list agent tasks: %v", err)
	}
	if len(entries) != 1 || entries[0].RunCount != 1 || entries[0].LatestRunStatus == nil || *entries[0].LatestRunStatus != domain.RunSucceeded {
		t.Fatalf("agent tasks = %+v, want 1 entry run_count=1 succeeded", entries)
	}

	events, err := runtimeSvc.ListAgentLogs(ctx, wsID, agent.ID, 50)
	if err != nil || len(events) == 0 {
		t.Fatalf("agent logs = %d err=%v, want events", len(events), err)
	}
	hasToken := false
	for _, ev := range events {
		if ev.EventType == "token" {
			hasToken = true
		}
		if ev.RunID != run.ID {
			t.Fatalf("log event run_id = %s, want %s", ev.RunID, run.ID)
		}
	}
	if !hasToken {
		t.Fatalf("agent logs contain no token events: %v", events)
	}

	metrics, err := runtimeSvc.AgentMetrics(ctx, wsID, agent.ID)
	if err != nil {
		t.Fatalf("agent metrics: %v", err)
	}
	if metrics.TotalRuns != 1 || metrics.TasksCount != 1 || metrics.ByStatus[string(domain.RunSucceeded)] != 1 || metrics.LastRunAt == nil {
		t.Fatalf("metrics = %+v, want total=1 tasks=1 succeeded=1 last_run_at set", metrics)
	}

	// Cross-workspace reads fail as not found.
	if _, err := runtimeSvc.ListAgentTasks(ctx, uuid.New(), agent.ID, 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-workspace list err = %v, want ErrNotFound", err)
	}
	if _, err := runtimeSvc.AgentMetrics(ctx, uuid.New(), agent.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-workspace metrics err = %v, want ErrNotFound", err)
	}
}
