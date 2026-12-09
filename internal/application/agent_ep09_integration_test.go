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

// Integration coverage for EP-09: heartbeat presence (S903) and audit
// completeness/hygiene + usage recording (S902). Skipped when
// TEST_DATABASE_URL is not set.
func TestAgentEP09ObservabilityIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x55}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New())
	accounts := NewAccountUseCase(store, store, store, v, mock.New(), audit, mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agents, store, store, store, audit, log)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	suffix := uuid.NewString()[:8]

	agent, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "ep09-main-" + suffix, DisplayName: "EP09 Main",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "EP09 Persona", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := agents.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// S903: heartbeat lifecycle.
	if _, err := agents.Heartbeat(ctx, wsID, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("heartbeat unknown agent err = %v, want ErrNotFound", err)
	}
	if _, err := agents.Heartbeat(ctx, uuid.New(), agent.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("heartbeat cross-workspace err = %v, want ErrNotFound", err)
	}
	hb, err := agents.Heartbeat(ctx, wsID, agent.ID)
	if err != nil || hb.LastHeartbeatAt == nil {
		t.Fatalf("heartbeat = %+v err=%v, want last_heartbeat_at set", hb, err)
	}
	if age := time.Since(*hb.LastHeartbeatAt); age < 0 || age > time.Minute {
		t.Fatalf("heartbeat age = %v, want fresh", age)
	}

	// S903: a busy agent with a stale heartbeat is reported idle; a fresh
	// heartbeat reports busy (simulated runtime presence write via SQL).
	if _, err := pool.Exec(ctx, `
		UPDATE agents SET status='busy', last_heartbeat_at = now() - interval '10 minutes'
		WHERE workspace_id=$1 AND id=$2`, wsID, agent.ID); err != nil {
		t.Fatalf("simulate stale busy: %v", err)
	}
	staleAgent, err := agents.Get(ctx, wsID, agent.ID)
	if err != nil {
		t.Fatalf("get stale agent: %v", err)
	}
	if staleAgent.Status != domain.AgentBusy {
		t.Fatalf("stored status = %s, want busy (raw status untouched)", staleAgent.Status)
	}
	if p := staleAgent.Presence(time.Now()); p != domain.AgentIdle {
		t.Fatalf("stale busy presence = %s, want idle", p)
	}
	if _, err := agents.Heartbeat(ctx, wsID, agent.ID); err != nil {
		t.Fatalf("fresh heartbeat: %v", err)
	}
	freshAgent, err := agents.Get(ctx, wsID, agent.ID)
	if err != nil {
		t.Fatalf("get fresh agent: %v", err)
	}
	if p := freshAgent.Presence(time.Now()); p != domain.AgentBusy {
		t.Fatalf("fresh busy presence = %s, want busy", p)
	}

	// S903: archived agents reject heartbeats.
	agent2, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "ep09-arch-" + suffix, DisplayName: "EP09 Archive",
	})
	if err != nil {
		t.Fatalf("create agent2: %v", err)
	}
	if err := store.ArchiveAgent(ctx, wsID, agent2.ID); err != nil {
		t.Fatalf("archive agent2: %v", err)
	}
	if _, err := agents.Heartbeat(ctx, wsID, agent2.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("heartbeat archived err = %v, want ErrConflict", err)
	}

	// S902: credential sentinel must never land in audit metadata.
	sentinel := "EP09-SENTINEL-" + suffix + "-do-not-leak"
	acc, err := accounts.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID, UserID: userID, ProviderKey: "mock", Credential: sentinel,
	})
	if err != nil {
		t.Fatalf("connect sentinel account: %v", err)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("set bindings: %v", err)
	}

	countAudit := func(action string, resourceID uuid.UUID) int {
		deadline := time.Now().Add(10 * time.Second)
		for {
			var n int
			err := pool.QueryRow(ctx, `
				SELECT count(*) FROM audit_logs
				WHERE workspace_id=$1 AND action=$2 AND resource_id=$3`, wsID, action, resourceID).Scan(&n)
			if err != nil {
				t.Fatalf("count audit %s: %v", action, err)
			}
			if n > 0 || time.Now().After(deadline) {
				return n
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if n := countAudit("agent.version_created", agent.ID); n == 0 {
		t.Fatal("audit agent.version_created missing")
	}
	if n := countAudit("agent.bindings_updated", agent.ID); n == 0 {
		t.Fatal("audit agent.bindings_updated missing")
	}
	if n := countAudit("agent.version_published", agent.ID); n == 0 {
		t.Fatal("audit agent.version_published missing")
	}
	if n := countAudit("account.connected", acc.ID); n == 0 {
		t.Fatal("audit account.connected missing")
	}
	var leak int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE workspace_id=$1 AND metadata_redacted::text LIKE '%' || $2 || '%'`, wsID, sentinel).Scan(&leak); err != nil {
		t.Fatalf("scan audit leak: %v", err)
	}
	if leak != 0 {
		t.Fatalf("credential sentinel found in %d audit rows", leak)
	}

	// S902: usage from the done event is persisted on the run.
	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "usage ep09"},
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
			if len(r.Usage) == 0 {
				t.Fatalf("run usage empty after success: %+v", r)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run not terminal before deadline (err=%v)", err)
		}
		_, _ = runtimeSvc.ProcessNext(ctx, "w-ep09")
		time.Sleep(50 * time.Millisecond)
	}
	if n := countAudit("run.succeeded", run.ID); n == 0 {
		t.Fatal("audit run.succeeded missing")
	}
}
