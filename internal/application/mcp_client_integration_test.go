package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// fakeMCPClient stands in for an external MCP server in integration
// tests: fixed catalog, toggleable probe failure, recorded headers.
type fakeMCPClient struct {
	mu           sync.Mutex
	tools        []ports.DiscoveredTool
	probeErr     error
	listErr      error
	callErr      error
	expectTool   string
	callOut      map[string]any
	lastHeaders  map[string]string
	lastCallTool string
	lastCallArgs map[string]any
	callCount    int
}

func (f *fakeMCPClient) recordHeaders(h map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastHeaders = h
}

func (f *fakeMCPClient) Probe(_ context.Context, target ports.MCPTarget) (ports.ProbeResult, error) {
	f.recordHeaders(target.Headers)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.probeErr != nil {
		return ports.ProbeResult{}, f.probeErr
	}
	return ports.ProbeResult{ServerName: "fake-mcp", ProtocolVersion: "2025-03-26", LatencyMs: 7}, nil
}

func (f *fakeMCPClient) ListTools(ctx context.Context, target ports.MCPTarget) ([]ports.DiscoveredTool, error) {
	f.recordHeaders(target.Headers)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]ports.DiscoveredTool, len(f.tools))
	copy(out, f.tools)
	return out, nil
}

func (f *fakeMCPClient) CallTool(ctx context.Context, target ports.MCPTarget, toolName string, arguments map[string]any) (map[string]any, error) {
	f.recordHeaders(target.Headers)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCallTool = toolName
	f.lastCallArgs = arguments
	f.callCount++
	if f.callErr != nil {
		return nil, f.callErr
	}
	if f.expectTool != "" && toolName != f.expectTool {
		return nil, fmt.Errorf("fake mcp: unexpected tool %q", toolName)
	}
	return f.callOut, nil
}

func (f *fakeMCPClient) calls() (tool string, args map[string]any, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCallTool, f.lastCallArgs, f.callCount
}

func (f *fakeMCPClient) headers() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastHeaders
}

// TestMCPClientFlowIntegration covers the MCP detail-page backend end to
// end against a real catalog: vault secret create/rotate, probe status
// recording, two-phase discovery (preview then apply, new tools
// disabled), schema-validated manual test calls recorded with a null
// agent, and per-tool binding listing.
func TestMCPClientFlowIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x4d}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)

	fake := &fakeMCPClient{
		tools: []ports.DiscoveredTool{
			{
				Name:        "echo_text",
				Description: "Echoes the given text.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []any{"text"},
					"properties": map[string]any{
						"text": map[string]any{"type": "string"},
					},
				},
			},
			{
				Name:        "delete_records",
				Description: "Delete records by id.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []any{"id"},
					"properties": map[string]any{
						"id": map[string]any{"type": "string"},
					},
				},
			},
		},
		callOut: map[string]any{"ok": true},
	}
	runtimeSvc.SetMCPClient(fake)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-it-"+suffix+"@test.local", "MCP IT").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP IT WS", "mcp-it-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	// Secret without a wired vault must be refused, never stored plain.
	noVaultSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	if _, err := noVaultSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "novault-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
		Secret: "must-not-store",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("create server with secret but no vault: err=%v, want ErrInvalidInput", err)
	}

	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "fake-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
		Secret: "s3cr3t-value", AuthMode: "bearer",
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	if srv.SecretRefID == nil {
		t.Fatalf("server has no secret ref after create with secret")
	}
	if strings.Contains(fmt.Sprint(srv.EgressPolicy), "s3cr3t-value") {
		t.Fatalf("egress policy leaks raw secret: %v", srv.EgressPolicy)
	}
	assertSecretPlain(t, ctx, store, v, *srv.SecretRefID, "s3cr3t-value")

	// Probe success: status flips to connected, bearer header carries
	// the decrypted secret to the client target.
	updated, probe, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !probe.OK || probe.ServerName != "fake-mcp" {
		t.Fatalf("probe result = %+v, want ok fake-mcp", probe)
	}
	if updated.Status != domain.MCPServerConnected || updated.LastProbeAt == nil || updated.LastProbeError != nil {
		t.Fatalf("after probe success: status=%s at=%v err=%v", updated.Status, updated.LastProbeAt, updated.LastProbeError)
	}
	if got := fake.headers()["Authorization"]; got != "Bearer s3cr3t-value" {
		t.Fatalf("probe Authorization header = %q, want Bearer secret", got)
	}

	// Probe failure: status error with the message recorded.
	fake.mu.Lock()
	fake.probeErr = errors.New("connection refused 127.0.0.1:9")
	fake.mu.Unlock()
	updated, probe, err = runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil {
		t.Fatalf("probe failure path: %v", err)
	}
	if probe.OK || !strings.Contains(probe.Error, "connection refused") {
		t.Fatalf("probe failure result = %+v", probe)
	}
	if updated.Status != domain.MCPServerError || updated.LastProbeError == nil || !strings.Contains(*updated.LastProbeError, "connection refused") {
		t.Fatalf("after probe failure: status=%s err=%v", updated.Status, updated.LastProbeError)
	}
	fake.mu.Lock()
	fake.probeErr = nil
	fake.mu.Unlock()

	// Discovery preview writes nothing; apply creates disabled tools.
	preview, err := runtimeSvc.DiscoverMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(preview.New) != 2 || len(preview.Changed) != 0 || len(preview.Removed) != 0 {
		t.Fatalf("preview = new:%d changed:%v removed:%v, want 2 new", len(preview.New), preview.Changed, preview.Removed)
	}
	if tools, _ := runtimeSvc.ListMCPTools(ctx, wsID, srv.ID); len(tools) != 0 {
		t.Fatalf("discover must not write, catalog has %d tools", len(tools))
	}
	created, updatedN, _, err := runtimeSvc.ApplyDiscoveryResult(ctx, wsID, userID, srv.ID, []DiscoverApplySelection{
		{ToolName: "echo_text"}, {ToolName: "delete_records"},
	})
	if err != nil {
		t.Fatalf("apply discovery: %v", err)
	}
	if created != 2 || updatedN != 0 {
		t.Fatalf("apply created=%d updated=%d, want 2/0", created, updatedN)
	}
	tools, err := runtimeSvc.ListMCPTools(ctx, wsID, srv.ID)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	var echoTool, deleteTool *domain.MCPTool
	for i := range tools {
		if tools[i].Enabled {
			t.Fatalf("discovered tool %s must start disabled", tools[i].ToolName)
		}
		switch tools[i].ToolName {
		case "echo_text":
			echoTool = &tools[i]
		case "delete_records":
			deleteTool = &tools[i]
		}
	}
	if echoTool == nil || deleteTool == nil {
		t.Fatalf("catalog missing discovered tools: %+v", tools)
	}
	if deleteTool.RiskLevel != domain.RiskHigh {
		t.Fatalf("delete_records risk = %s, want high (suggested)", deleteTool.RiskLevel)
	}

	// Changed description shows up in preview and applies as update.
	fake.mu.Lock()
	fake.tools[0].Description = "Echoes text, louder."
	fake.mu.Unlock()
	preview, err = runtimeSvc.DiscoverMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil {
		t.Fatalf("discover changed: %v", err)
	}
	if len(preview.New) != 0 || len(preview.Changed) != 1 || preview.Changed[0].ToolName != "echo_text" {
		t.Fatalf("changed preview = %+v", preview)
	}
	created, updatedN, _, err = runtimeSvc.ApplyDiscoveryResult(ctx, wsID, userID, srv.ID, []DiscoverApplySelection{{ToolName: "echo_text"}})
	if err != nil || created != 0 || updatedN != 1 {
		t.Fatalf("apply update created=%d updated=%d err=%v, want 0/1", created, updatedN, err)
	}

	// Schema-invalid test call is denied with field errors.
	res, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, echoTool.ID, map[string]any{}, false)
	if err != nil {
		t.Fatalf("test invalid: %v", err)
	}
	if res.Status != "denied" || res.ErrorCode != "schema_invalid" || len(res.FieldErrors) == 0 {
		t.Fatalf("test invalid result = %+v", res)
	}

	// Valid test call succeeds and is recorded with a null agent.
	res, err = runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, echoTool.ID, map[string]any{"text": "halo"}, false)
	if err != nil {
		t.Fatalf("test valid: %v", err)
	}
	if res.Status != "succeeded" || res.Output["ok"] != true {
		t.Fatalf("test valid result = %+v", res)
	}
	var nullAgent int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM tool_invocations WHERE id = $1 AND agent_id IS NULL AND run_id IS NULL`, res.InvocationID).Scan(&nullAgent); err != nil {
		t.Fatalf("invocation lookup: %v", err)
	}
	if nullAgent != 1 {
		t.Fatalf("manual invocation not recorded with null agent/run")
	}

	// High-risk tools need explicit confirmation.
	if _, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, deleteTool.ID, map[string]any{"id": "1"}, false); !errors.Is(err, ErrTestConfirmationRequired) {
		t.Fatalf("high-risk test without confirm: err=%v, want ErrTestConfirmationRequired", err)
	}
	res, err = runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, deleteTool.ID, map[string]any{"id": "1"}, true)
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("high-risk test with confirm: res=%+v err=%v", res, err)
	}

	// Secret rotation updates the same ref and switches the header.
	rotated, err := runtimeSvc.RotateMCPServerSecret(ctx, wsID, userID, srv.ID, "rotated-999", "custom_header", "X-Api-Key")
	if err != nil {
		t.Fatalf("rotate secret: %v", err)
	}
	if rotated.SecretRefID == nil || *rotated.SecretRefID != *srv.SecretRefID {
		t.Fatalf("rotation must reuse the secret ref")
	}
	assertSecretPlain(t, ctx, store, v, *rotated.SecretRefID, "rotated-999")
	if _, _, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID); err != nil {
		t.Fatalf("probe after rotate: %v", err)
	}
	if got := fake.headers()["X-Api-Key"]; got != "rotated-999" {
		t.Fatalf("custom header after rotate = %q, want rotated secret", got)
	}
	if got := fake.headers()["Authorization"]; got != "" {
		t.Fatalf("bearer header must be gone after custom_header rotate, got %q", got)
	}

	// Binding a tool to a draft version shows up in the binding list.
	agent, err := agentsSvc.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "mcp-it-" + suffix, DisplayName: "MCP IT Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agentsSvc.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "Tester", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if _, err := runtimeSvc.SetVersionTools(ctx, wsID, userID, agent.ID, ver.ID, []VersionToolInput{
		{ToolID: echoTool.ID, ApprovalMode: "never"},
	}); err != nil {
		t.Fatalf("set version tools: %v", err)
	}
	bindings, err := runtimeSvc.ListMCPToolBindings(ctx, wsID, echoTool.ID)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(bindings) != 1 || bindings[0].AgentID != agent.ID || bindings[0].AgentName != "MCP IT Agent" {
		t.Fatalf("bindings = %+v, want the single draft-version binding", bindings)
	}
	if bindings[0].IsActiveVersion {
		t.Fatalf("draft version must not report as active version")
	}
}

func assertSecretPlain(t *testing.T, ctx context.Context, store *postgres.Store, v ports.Vault, refID uuid.UUID, want string) {
	t.Helper()
	ref, err := store.GetSecretRef(ctx, refID)
	if err != nil {
		t.Fatalf("get secret ref: %v", err)
	}
	plain, err := v.Decrypt(ref.EncryptedCiphertext, ref.WrappedDataKey)
	if err != nil {
		t.Fatalf("decrypt secret ref: %v", err)
	}
	if string(plain) != want {
		t.Fatalf("decrypted secret = %q, want %q", plain, want)
	}
}
