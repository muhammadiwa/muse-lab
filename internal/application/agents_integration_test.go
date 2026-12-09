package application

import (
	"bytes"
	"context"
	"errors"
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

// Integration coverage for EP-01 (S101-S105) and S201 against a real
// database. Skipped when TEST_DATABASE_URL is not provided.
func TestAgentEP01Integration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	audit := NewAuditService(store, log)
	agents := NewAgentUseCase(store, store, store, v, audit, mock.New())
	accounts := NewAccountUseCase(store, store, store, v, mock.New(), audit)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	suffix := uuid.NewString()[:8]
	slugOf := func(name string) string { return name + "-" + suffix }

	// S101/S102: create + version + publish.
	agent, err := agents.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: slugOf("ep01-main"), DisplayName: "EP01 Main",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	temp := 0.7
	ver, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "EP01 Persona", SystemInstruction: "sys", ProviderKey: "mock",
		Temperature: &temp, ToolPolicy: map[string]any{"mode": "deny-all"},
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if ver.VersionNo != 1 || ver.ConfigHash == "" {
		t.Fatalf("version = %+v, want version_no=1 with hash", ver)
	}
	if err := agents.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// S101: PATCH.
	newName := "EP01 Renamed"
	patched, err := agents.Update(ctx, UpdateAgentInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID, DisplayName: &newName,
	})
	if err != nil {
		t.Fatalf("update agent: %v", err)
	}
	if patched.DisplayName != newName {
		t.Fatalf("display_name = %q, want %q", patched.DisplayName, newName)
	}

	// S103: skill CRUD + content_ref policy.
	skill, err := agents.CreateSkill(ctx, CreateSkillInput{
		WorkspaceID: wsID, UserID: userID, Name: "EP01 Skill", Slug: slugOf("ep01-skill"),
		ContentRef: "skills/ep01/playbook",
	})
	if err != nil {
		t.Fatalf("create skill: %v", err)
	}
	if _, err := agents.CreateSkill(ctx, CreateSkillInput{
		WorkspaceID: wsID, UserID: userID, Name: "Bad", Slug: slugOf("ep01-bad"),
		ContentRef: "https://example.com/run.sh",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("executable content_ref err = %v, want ErrInvalidInput", err)
	}

	// S103/S102: bind skills to a draft version; published is immutable.
	ver2, err := agents.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "EP01 Persona v2", SystemInstruction: "sys2", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version2: %v", err)
	}
	bound, err := agents.SetVersionSkills(ctx, wsID, userID, agent.ID, ver2.ID, []VersionSkillInput{
		{SkillID: skill.ID},
	})
	if err != nil {
		t.Fatalf("bind skills to draft: %v", err)
	}
	if len(bound) != 1 || bound[0].SkillName != "EP01 Skill" {
		t.Fatalf("bound = %+v, want 1 skill EP01 Skill", bound)
	}
	if _, err := agents.SetVersionSkills(ctx, wsID, userID, agent.ID, ver.ID, []VersionSkillInput{
		{SkillID: skill.ID},
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("bind skills to published err = %v, want ErrConflict", err)
	}

	// S201: enabled/priority bindings + deterministic resolution.
	acc, err := accounts.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID, UserID: userID, ProviderKey: "mock",
		Credential: "ep01-credential-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect mock account: %v", err)
	}
	acc2, err := accounts.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID, UserID: userID, ProviderKey: "mock",
		Credential: "ep01-credential2-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect mock account2: %v", err)
	}
	disabled := false
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary, Enabled: &disabled},
		{AccountID: acc2.ID, Role: domain.BindingFallback, Priority: 5},
	}); err != nil {
		t.Fatalf("set bindings: %v", err)
	}
	_, resolved, err := agents.ResolveBinding(ctx, wsID, agent.ID)
	if err != nil {
		t.Fatalf("resolve binding: %v", err)
	}
	if resolved.ID != acc2.ID {
		t.Fatalf("resolved account = %s, want fallback %s (primary disabled)", resolved.ID, acc2.ID)
	}
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
		{AccountID: acc2.ID, Role: domain.BindingPrimary},
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("two enabled primaries err = %v, want ErrConflict", err)
	}
	// Restore single primary for S105.
	if err := agents.SetBindings(ctx, wsID, userID, agent.ID, []BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("restore bindings: %v", err)
	}

	// S105: single-turn test via mock provider; no binding -> validation error.
	res, err := agents.TestAgent(ctx, wsID, userID, agent.ID, "halo EP01")
	if err != nil {
		t.Fatalf("test agent: %v", err)
	}
	if len(res.Events) == 0 || res.Usage == nil {
		t.Fatalf("test events = %d usage = %v, want events + usage", len(res.Events), res.Usage)
	}
	joined := ""
	for _, ev := range res.Events {
		joined += ev.Text
	}
	if joined == "" || res.Events[len(res.Events)-1].Kind != "done" {
		t.Fatalf("test joined=%q last=%+v, want echoed reply ending done", joined, res.Events[len(res.Events)-1])
	}

	// S101: clone copies config as draft version, never bindings.
	clone, err := agents.Clone(ctx, CloneAgentInput{
		WorkspaceID: wsID, UserID: userID, SourceID: agent.ID, Slug: slugOf("ep01-clone"),
	})
	if err != nil {
		t.Fatalf("clone agent: %v", err)
	}
	cloneVers, err := agents.Versions(ctx, wsID, clone.ID)
	if err != nil {
		t.Fatalf("clone versions: %v", err)
	}
	if len(cloneVers) != 1 {
		t.Fatalf("clone versions = %d, want 1 copied version", len(cloneVers))
	}
	cloneBindings, err := store.ListBindings(ctx, wsID, clone.ID)
	if err != nil {
		t.Fatalf("clone bindings: %v", err)
	}
	if len(cloneBindings) != 0 {
		t.Fatalf("clone bindings = %d, want 0 (never copied)", len(cloneBindings))
	}
	if _, err := agents.TestAgent(ctx, wsID, userID, clone.ID, "halo"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("test clone without publish err = %v, want ErrConflict", err)
	}

	// S101: archive hides from list; explicit Get still returns archived.
	if err := agents.Archive(ctx, wsID, userID, clone.ID); err != nil {
		t.Fatalf("archive clone: %v", err)
	}
	got, err := agents.Get(ctx, wsID, clone.ID)
	if err != nil {
		t.Fatalf("get archived: %v", err)
	}
	if got.Status != domain.AgentArchived || got.ArchivedAt == nil {
		t.Fatalf("archived agent = %+v, want status archived with archived_at", got)
	}
	list, err := agents.List(ctx, wsID)
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}
	for _, a := range list {
		if a.ID == clone.ID {
			t.Fatal("archived agent must be excluded from list")
		}
	}
}
