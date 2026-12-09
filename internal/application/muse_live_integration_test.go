package application

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/muse"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/config"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Live Muse execution probe (EP-07 S702). Gated by
// MUSE_LIVE_GATEWAY_PROBE=1: submits a real task on the first connected
// muse account's workspace and runs it through the in-process worker.
// Logs only the assistant reply text and run status.
func TestMuseLiveExecutionIntegration(t *testing.T) {
	if os.Getenv("MUSE_LIVE_GATEWAY_PROBE") != "1" {
		t.Skip("set MUSE_LIVE_GATEWAY_PROBE=1 to run the live Muse execution probe")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL/DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	store := postgres.NewStore(pool)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	masterKey, err := cfg.MasterKey()
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	v, err := vault.NewEnvelope(masterKey)
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelWarn}))
	audit := NewAuditService(store, log)
	agents := NewAgentUseCase(store, store, store, v, audit, muse.New())
	runtimeSvc := NewRuntimeUseCase(store, agents, store, store, store, audit, log)

	var accountID, wsID, userID uuid.UUID
	var label string
	if err := pool.QueryRow(ctx, `
		SELECT a.id, a.workspace_id, w.created_by, a.label
		FROM muse_accounts a
		JOIN workspaces w ON w.id = a.workspace_id
		WHERE a.provider_key='muse' AND a.connection_status='connected'
		  AND a.archived_at IS NULL AND w.created_by IS NOT NULL
		ORDER BY a.created_at ASC LIMIT 1`).Scan(&accountID, &wsID, &userID, &label); err != nil {
		t.Skipf("no connected muse account with owning workspace: %v", err)
	}

	suffix := uuid.NewString()[:8]
	agent, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID,
		Slug: "ep07-live-" + suffix, DisplayName: "EP07 Live",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "EP07 Live", SystemInstruction: "You are concise.",
		ProviderKey: muse.ProviderKey,
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := agents.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: accountID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind account: %v", err)
	}

	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "Reply with exactly this word and nothing else: EP07OK"},
	})
	if err != nil {
		t.Fatalf("submit task: %v", err)
	}
	t.Logf("submitted run=%s account=%q", run.ID, label)

	deadline := time.Now().Add(420 * time.Second)
	for {
		r, err := runtimeSvc.GetRun(ctx, wsID, run.ID)
		if err == nil && r.Status.IsTerminal() {
			summary := ""
			if r.ResultSummary != nil {
				summary = *r.ResultSummary
			}
			t.Logf("terminal status=%s error_code=%v summary=%q", r.Status, r.ErrorCode, summary)
			if r.Status != domain.RunSucceeded {
				t.Fatalf("live run status = %s, want succeeded", r.Status)
			}
			if !strings.Contains(summary, "EP07OK") {
				t.Fatalf("live reply missing EP07OK: %q", summary)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("live run not terminal before deadline (err=%v)", err)
		}
		_, _ = runtimeSvc.ProcessNext(ctx, "w-ep07-live")
		time.Sleep(100 * time.Millisecond)
	}
}
