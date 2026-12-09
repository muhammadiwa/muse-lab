package application

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// recordingMuseProvider stands in for the muse adapter in the EP-05
// approval registry: it records sentinel decisions pushed by
// DecideApproval instead of dialing a gateway.
type recordingMuseProvider struct {
	*mock.Adapter
	mu        sync.Mutex
	decisions []string
}

func (f *recordingMuseProvider) ProviderKey() string { return "muse" }

func (f *recordingMuseProvider) DecideMuseApproval(_ context.Context, credential, approvalID, decision string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decisions = append(f.decisions, approvalID+"|"+decision+"|cred="+boolWord(credential != ""))
	return nil
}

func boolWord(b bool) string {
	if b {
		return "present"
	}
	return "missing"
}

func (f *recordingMuseProvider) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.decisions...)
}

// Integration coverage for EP-07 S704: a verified Muse approval
// becomes a synthetic muse.approval tool invocation parked in the
// EP-05 approval flow; deciding it pushes the decision to the
// sentinel decider and lets the invocation resolve on re-encounter.
func TestMuseApprovalGateIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x77}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	fakeMuse := &recordingMuseProvider{Adapter: mock.New()}
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New(), fakeMuse)
	accounts := NewAccountUseCase(store, store, store, v, mock.New(), audit, mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agents, store, store, store, audit, log)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	suffix := uuid.NewString()[:8]

	acc, err := accounts.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID, UserID: userID, ProviderKey: "mock",
		Credential: "ep07-gate-" + suffix,
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := accounts.HealthCheck(ctx, wsID, acc.ID); err != nil {
		t.Fatalf("health: %v", err)
	}
	agent, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "ep07-gate-" + suffix, DisplayName: "EP07 Gate",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "Gate", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := agents.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "gate test"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	call := func(id string) ports.ToolCallRequest {
		return ports.ToolCallRequest{
			ID: "muse-appr:" + id, Name: "muse.approval",
			Arguments: map[string]any{"approval_id": id, "summary": "akses jaringan uji"},
		}
	}

	// Park: first encounter creates invocation + approval and parks.
	res := runtimeSvc.handleToolCall(ctx, run, ver, call("appr-1"))
	if !res.park || res.failInternal {
		t.Fatalf("first call = %+v, want park", res)
	}
	inv, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "muse-appr:appr-1")
	if err != nil || inv.Status != domain.InvocationPending || inv.ToolName != "muse.approval" {
		t.Fatalf("invocation = %+v err=%v, want pending muse.approval", inv, err)
	}
	appr, err := store.GetApprovalByResource(ctx, wsID, domain.ApprovalResourceToolInvocation, inv.ID)
	if err != nil || appr.Status != domain.ApprovalPending {
		t.Fatalf("approval = %+v err=%v, want pending", appr, err)
	}
	if !strings.Contains(appr.ActionSummary, "akses jaringan uji") {
		t.Fatalf("approval summary = %q", appr.ActionSummary)
	}
	// Re-encounter while pending parks again without duplicating.
	res = runtimeSvc.handleToolCall(ctx, run, ver, call("appr-1"))
	if !res.park {
		t.Fatalf("re-encounter = %+v, want park", res)
	}
	invocations, err := runtimeSvc.ListInvocations(ctx, wsID, &run.ID)
	if err != nil {
		t.Fatalf("list invocations: %v", err)
	}
	count := 0
	for _, i := range invocations {
		if i.ToolCallID == "muse-appr:appr-1" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("invocations for appr-1 = %d, want exactly 1", count)
	}

	// Approve: decision reaches the sentinel decider with credential.
	if _, err := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "approved", nil); err != nil {
		t.Fatalf("decide approved: %v", err)
	}
	decisions := fakeMuse.recorded()
	if len(decisions) != 1 || decisions[0] != "appr-1|allow_once|cred=present" {
		t.Fatalf("sentinel decisions = %v, want [appr-1|allow_once|cred=present]", decisions)
	}
	inv, err = store.GetInvocationByToolCall(ctx, wsID, run.ID, "muse-appr:appr-1")
	if err != nil || inv.Status != domain.InvocationApproved {
		t.Fatalf("invocation after approve = %+v err=%v, want approved", inv, err)
	}
	// Re-encounter after approval resolves without parking or re-deciding.
	res = runtimeSvc.handleToolCall(ctx, run, ver, call("appr-1"))
	if res.park || res.payload == nil || res.payload["status"] != "succeeded" {
		t.Fatalf("post-approve call = %+v, want succeeded payload", res)
	}
	if got := fakeMuse.recorded(); len(got) != 1 {
		t.Fatalf("sentinel re-decided on resume: %v", got)
	}

	// Reject path pushes deny and resolves as denied.
	res = runtimeSvc.handleToolCall(ctx, run, ver, call("appr-2"))
	if !res.park {
		t.Fatalf("appr-2 first call = %+v, want park", res)
	}
	inv2, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "muse-appr:appr-2")
	if err != nil {
		t.Fatalf("inv2: %v", err)
	}
	appr2, err := store.GetApprovalByResource(ctx, wsID, domain.ApprovalResourceToolInvocation, inv2.ID)
	if err != nil {
		t.Fatalf("appr2: %v", err)
	}
	if _, err := runtimeSvc.DecideApproval(ctx, wsID, userID, appr2.ID, "rejected", nil); err != nil {
		t.Fatalf("decide rejected: %v", err)
	}
	decisions = fakeMuse.recorded()
	if len(decisions) != 2 || decisions[1] != "appr-2|deny|cred=present" {
		t.Fatalf("sentinel decisions = %v, want second deny for appr-2", decisions)
	}
	inv2, err = store.GetInvocationByToolCall(ctx, wsID, run.ID, "muse-appr:appr-2")
	if err != nil || inv2.Status != domain.InvocationDenied {
		t.Fatalf("inv2 after reject = %+v err=%v, want denied", inv2, err)
	}
	res = runtimeSvc.handleToolCall(ctx, run, ver, call("appr-2"))
	if res.park || res.payload != nil {
		t.Fatalf("post-reject call = %+v, want already-resolved no-op", res)
	}

	_ = errors.Is
}
