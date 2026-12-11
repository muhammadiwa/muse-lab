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
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// countingHandler records executions and returns a fixed output.
type countingHandler struct {
	calls      int
	out        map[string]any
	err        error
	blockOnCtx bool
}

func (h *countingHandler) ExecuteTool(ctx context.Context, _ ports.ToolExecutionRequest) (map[string]any, error) {
	h.calls++
	if h.blockOnCtx {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return h.out, h.err
}

// TestMCPGatewayServerStatusIntegration covers EP-A: a disabled server
// must block gateway execution, probe must not resurrect a disabled
// server, and manual PATCH may only set draft/disabled (probe owns
// connected/error).
func TestMCPGatewayServerStatusIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x61}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	fake := &fakeMCPClient{callOut: map[string]any{"ok": true}}
	runtimeSvc.SetMCPClient(fake)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-gw-"+suffix+"@test.local", "MCP GW").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP GW WS", "mcp-gw-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	handler := &countingHandler{out: map[string]any{"done": true}}
	runtimeSvc.RegisterToolHandler("gw_tool", handler)

	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "gw-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
		TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	tool, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: "gw_tool",
		RiskLevel: "low", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}
	if _, err := runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ToolID: tool.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}

	agent, err := agentsSvc.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "mcp-gw-" + suffix, DisplayName: "GW Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agentsSvc.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "GW", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if _, err := runtimeSvc.SetVersionTools(ctx, wsID, userID, agent.ID, ver.ID, []VersionToolInput{
		{ToolID: tool.ID, ApprovalMode: "never"},
	}); err != nil {
		t.Fatalf("bind tool: %v", err)
	}
	if err := agentsSvc.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "gw test"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	call := func(id string) ports.ToolCallRequest {
		return ports.ToolCallRequest{ID: id, Name: "gw_tool", Arguments: map[string]any{}}
	}

	// Baseline: draft server executes through the handler.
	res := runtimeSvc.handleToolCall(ctx, run, ver, call("gw-call-1"))
	if res.failInternal || res.payload == nil || res.payload["status"] != "succeeded" {
		t.Fatalf("baseline call = %+v, want succeeded", res)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}

	// Manual PATCH may not fake probe-owned statuses.
	for _, st := range []string{"connected", "error", "degraded"} {
		s := st
		if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
			WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &s,
		}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("PATCH status %q: err=%v, want ErrInvalidInput", st, err)
		}
	}

	// Disable the server: gateway must deny before execution.
	disabled := "disabled"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &disabled,
	}); err != nil {
		t.Fatalf("disable server: %v", err)
	}
	res = runtimeSvc.handleToolCall(ctx, run, ver, call("gw-call-2"))
	if res.failInternal || res.payload == nil || res.payload["status"] != "denied" || res.payload["error_code"] != "tool_server_disabled" {
		t.Fatalf("disabled-server call = %+v, want denied tool_server_disabled", res)
	}
	if handler.calls != 1 {
		t.Fatalf("handler executed against disabled server: calls=%d", handler.calls)
	}
	inv, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "gw-call-2")
	if err != nil {
		t.Fatalf("get denied invocation: %v", err)
	}
	if inv.Status != domain.InvocationDenied || !inv.Violation || inv.ErrorCode == nil || *inv.ErrorCode != "tool_server_disabled" {
		t.Fatalf("denied invocation = %+v", inv)
	}

	// Probe must not resurrect or dial a disabled server.
	if _, _, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("probe disabled server: err=%v, want ErrConflict", err)
	}
	after, err := runtimeSvc.GetMCPServer(ctx, wsID, srv.ID)
	if err != nil {
		t.Fatalf("get server after probe: %v", err)
	}
	if after.Status != domain.MCPServerDisabled || after.LastProbeAt != nil {
		t.Fatalf("probe touched disabled server: status=%s lastProbeAt=%v", after.Status, after.LastProbeAt)
	}

	// Re-enable as draft: probe works again and owns the status.
	draft := "draft"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &draft,
	}); err != nil {
		t.Fatalf("re-enable server: %v", err)
	}
	updated, probe, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil || !probe.OK {
		t.Fatalf("probe after re-enable: probe=%+v err=%v", probe, err)
	}
	if updated.Status != domain.MCPServerConnected {
		t.Fatalf("status after probe = %s, want connected", updated.Status)
	}
}

func boolPtr(b bool) *bool { return &b }

// TestMCPOutputSchemaIntegration covers EP-C: output violating the
// catalog output_schema fails the invocation (gateway and test
// endpoint) instead of being recorded as success.
func TestMCPOutputSchemaIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x62}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	fake := &fakeMCPClient{callOut: map[string]any{"wrong": true}}
	runtimeSvc.SetMCPClient(fake)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-out-"+suffix+"@test.local", "MCP OUT").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP OUT WS", "mcp-out-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	outSchema := map[string]any{
		"type":     "object",
		"required": []any{"status"},
		"properties": map[string]any{
			"status": map[string]any{"type": "string"},
		},
	}
	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "out-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
		EgressPolicy: map[string]any{"allow_local": true},
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	tool, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: "out_tool",
		RiskLevel: "low", OutputSchema: outSchema,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}

	// Test endpoint: fake returns {"wrong":true} -> output_invalid.
	res, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, tool.ID, map[string]any{}, false)
	if err != nil {
		t.Fatalf("test tool: %v", err)
	}
	if res.Status != "failed" || res.ErrorCode != "output_invalid" || len(res.FieldErrors) == 0 {
		t.Fatalf("test output_invalid result = %+v", res)
	}
	inv, err := store.GetToolInvocation(ctx, wsID, res.InvocationID)
	if err != nil {
		t.Fatalf("get invocation: %v", err)
	}
	if inv.Status != domain.InvocationFailed || inv.ErrorCode == nil || *inv.ErrorCode != "output_invalid" {
		t.Fatalf("invocation = %+v, want failed/output_invalid", inv)
	}

	// Gateway: handler output violates the same schema.
	handler := &countingHandler{out: map[string]any{"wrong": true}}
	runtimeSvc.RegisterToolHandler("out_tool", handler)
	if _, err := runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ToolID: tool.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}
	agent, err := agentsSvc.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "mcp-out-" + suffix, DisplayName: "Out Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agentsSvc.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "Out", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if _, err := runtimeSvc.SetVersionTools(ctx, wsID, userID, agent.ID, ver.ID, []VersionToolInput{
		{ToolID: tool.ID, ApprovalMode: "never"},
	}); err != nil {
		t.Fatalf("bind tool: %v", err)
	}
	if err := agentsSvc.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "out test"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	gres := runtimeSvc.handleToolCall(ctx, run, ver, ports.ToolCallRequest{
		ID: "out-call-1", Name: "out_tool", Arguments: map[string]any{},
	})
	if gres.failInternal || gres.payload == nil || gres.payload["status"] != "failed" || gres.payload["error_code"] != "output_invalid" {
		t.Fatalf("gateway output_invalid = %+v", gres)
	}
	ginv, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "out-call-1")
	if err != nil {
		t.Fatalf("get gateway invocation: %v", err)
	}
	if ginv.Status != domain.InvocationFailed || ginv.ErrorCode == nil || *ginv.ErrorCode != "output_invalid" {
		t.Fatalf("gateway invocation = %+v, want failed/output_invalid", ginv)
	}
}

// TestMCPGatewayResumeAndTimeoutIntegration covers EP-D: an approved
// invocation is revalidated against current catalog state on resume,
// and a handler exceeding the server timeout lands in timed_out.
func TestMCPGatewayResumeAndTimeoutIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x63}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	runtimeSvc.SetMCPClient(&fakeMCPClient{callOut: map[string]any{"ok": true}})

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-resume-"+suffix+"@test.local", "MCP RESUME").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP RESUME WS", "mcp-resume-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	handler := &countingHandler{out: map[string]any{"done": true}}
	runtimeSvc.RegisterToolHandler("resume_tool", handler)
	runtimeSvc.RegisterToolHandler("slow_tool", &countingHandler{blockOnCtx: true})

	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "resume-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 50,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	mkTool := func(name, risk string) *domain.MCPTool {
		tool, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
			WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: name,
			RiskLevel: risk, InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		})
		if err != nil {
			t.Fatalf("create tool %s: %v", name, err)
		}
		if _, err := runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
			WorkspaceID: wsID, UserID: userID, ToolID: tool.ID, Enabled: boolPtr(true),
		}); err != nil {
			t.Fatalf("enable tool %s: %v", name, err)
		}
		return tool
	}
	resumeTool := mkTool("resume_tool", "high")
	slowTool := mkTool("slow_tool", "low")

	agent, err := agentsSvc.Create(ctx, CreateAgentInput{
		WorkspaceID: wsID, UserID: userID, Slug: "mcp-resume-" + suffix, DisplayName: "Resume Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agentsSvc.CreateVersion(ctx, CreateVersionInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		PersonaName: "Resume", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if _, err := runtimeSvc.SetVersionTools(ctx, wsID, userID, agent.ID, ver.ID, []VersionToolInput{
		{ToolID: resumeTool.ID, ApprovalMode: "always"},
		{ToolID: slowTool.ID, ApprovalMode: "never"},
	}); err != nil {
		t.Fatalf("bind tools: %v", err)
	}
	if err := agentsSvc.Publish(ctx, wsID, userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	_, run, _, err := runtimeSvc.SubmitTask(ctx, SubmitTaskInput{
		WorkspaceID: wsID, UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "resume test"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	// Park on the always-approve binding, approve, then disable the
	// server before resume: execution must be denied, handler untouched.
	callResume := ports.ToolCallRequest{ID: "resume-call-1", Name: "resume_tool", Arguments: map[string]any{}}
	res := runtimeSvc.handleToolCall(ctx, run, ver, callResume)
	if !res.park || res.failInternal {
		t.Fatalf("first call = %+v, want park", res)
	}
	inv, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "resume-call-1")
	if err != nil {
		t.Fatalf("get parked invocation: %v", err)
	}
	appr, err := store.GetApprovalByResource(ctx, wsID, domain.ApprovalResourceToolInvocation, inv.ID)
	if err != nil {
		t.Fatalf("get approval: %v", err)
	}
	if _, err := runtimeSvc.DecideApproval(ctx, wsID, userID, appr.ID, "approved", nil); err != nil {
		t.Fatalf("decide approved: %v", err)
	}
	disabled := "disabled"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &disabled,
	}); err != nil {
		t.Fatalf("disable server: %v", err)
	}
	res = runtimeSvc.handleToolCall(ctx, run, ver, callResume)
	if res.failInternal || res.payload == nil || res.payload["status"] != "denied" || res.payload["error_code"] != "tool_server_disabled" {
		t.Fatalf("resume after disable = %+v, want denied tool_server_disabled", res)
	}
	if handler.calls != 0 {
		t.Fatalf("handler executed despite revalidation deny: calls=%d", handler.calls)
	}
	inv, err = store.GetInvocationByToolCall(ctx, wsID, run.ID, "resume-call-1")
	if err != nil {
		t.Fatalf("get resumed invocation: %v", err)
	}
	if inv.Status != domain.InvocationDenied {
		t.Fatalf("resumed invocation status = %s, want denied", inv.Status)
	}

	// Handler timeout: server TimeoutMs=50, handler blocks on ctx.
	draft := "draft"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &draft,
	}); err != nil {
		t.Fatalf("re-enable server: %v", err)
	}
	res = runtimeSvc.handleToolCall(ctx, run, ver, ports.ToolCallRequest{
		ID: "slow-call-1", Name: "slow_tool", Arguments: map[string]any{},
	})
	if res.failInternal || res.payload == nil || res.payload["status"] != "timed_out" || res.payload["error_code"] != "tool_timeout" {
		t.Fatalf("slow call = %+v, want timed_out/tool_timeout", res)
	}
	slowInv, err := store.GetInvocationByToolCall(ctx, wsID, run.ID, "slow-call-1")
	if err != nil {
		t.Fatalf("get slow invocation: %v", err)
	}
	if slowInv.Status != domain.InvocationTimedOut {
		t.Fatalf("slow invocation status = %s, want timed_out", slowInv.Status)
	}
}

// TestMCPTestEndpointRecordingIntegration covers EP-F: every manual
// test attempt is recorded, including schema-invalid, confirm-refused,
// egress-blocked, and disabled-server attempts.
func TestMCPTestEndpointRecordingIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x64}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	runtimeSvc.SetMCPClient(&fakeMCPClient{callOut: map[string]any{"ok": true}})

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-rec-"+suffix+"@test.local", "MCP REC").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP REC WS", "mcp-rec-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "rec-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
		EgressPolicy: map[string]any{"allow_local": true, "allowed_hosts": []any{"8.8.8.8"}},
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	echo, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: "rec_echo",
		RiskLevel: "low",
		InputSchema: map[string]any{
			"type":     "object",
			"required": []any{"text"},
			"properties": map[string]any{
				"text": map[string]any{"type": "string"},
			},
		},
	})
	if err != nil {
		t.Fatalf("create echo tool: %v", err)
	}
	danger, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: "rec_danger",
		RiskLevel: "high", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("create danger tool: %v", err)
	}

	assertInv := func(id uuid.UUID, wantStatus domain.ToolInvocationStatus, wantCode string) {
		t.Helper()
		inv, err := store.GetToolInvocation(ctx, wsID, id)
		if err != nil {
			t.Fatalf("get invocation %s: %v", id, err)
		}
		if inv.Status != wantStatus {
			t.Fatalf("invocation %s status = %s, want %s", id, inv.Status, wantStatus)
		}
		if wantCode != "" && (inv.ErrorCode == nil || *inv.ErrorCode != wantCode) {
			t.Fatalf("invocation %s code = %v, want %s", id, inv.ErrorCode, wantCode)
		}
		if inv.AgentID != nil {
			t.Fatalf("manual invocation %s must have null agent", id)
		}
	}

	// Schema-invalid: recorded denied with a real invocation id.
	res, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, echo.ID, map[string]any{}, false)
	if err != nil {
		t.Fatalf("schema-invalid test: %v", err)
	}
	if res.Status != "denied" || res.ErrorCode != "schema_invalid" || res.InvocationID == uuid.Nil {
		t.Fatalf("schema-invalid result = %+v", res)
	}
	assertInv(res.InvocationID, domain.InvocationDenied, "schema_invalid")

	// Confirm-refused: error returned, invocation still recorded.
	if _, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, danger.ID, map[string]any{}, false); !errors.Is(err, ErrTestConfirmationRequired) {
		t.Fatalf("confirm-refused err = %v, want ErrTestConfirmationRequired", err)
	}
	var confirmInv uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM tool_invocations WHERE workspace_id=$1 AND tool_id=$2 AND error_code='approval_required' ORDER BY created_at DESC LIMIT 1`, wsID, danger.ID).Scan(&confirmInv); err != nil {
		t.Fatalf("find approval_required invocation: %v", err)
	}
	assertInv(confirmInv, domain.InvocationDenied, "approval_required")

	// Egress-blocked (host outside allowed_hosts): recorded denied.
	res, err = runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, echo.ID, map[string]any{"text": "x", "url": "https://1.1.1.1/evil"}, false)
	if err != nil {
		t.Fatalf("egress test: %v", err)
	}
	if res.Status != "denied" || res.ErrorCode != "egress_blocked" {
		t.Fatalf("egress result = %+v", res)
	}
	assertInv(res.InvocationID, domain.InvocationDenied, "egress_blocked")

	// Disabled server: recorded denied, call never happens.
	disabled := "disabled"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, Status: &disabled,
	}); err != nil {
		t.Fatalf("disable server: %v", err)
	}
	res, err = runtimeSvc.TestMCPTool(ctx, wsID, userID, srv.ID, echo.ID, map[string]any{"text": "x"}, false)
	if err != nil {
		t.Fatalf("disabled test: %v", err)
	}
	if res.Status != "denied" || res.ErrorCode != "tool_server_disabled" {
		t.Fatalf("disabled result = %+v", res)
	}
	assertInv(res.InvocationID, domain.InvocationDenied, "tool_server_disabled")
}

// TestMCPDiscoveryRemovedIntegration covers EP-G: catalog tools the
// server no longer lists are disabled on apply, never deleted.
func TestMCPDiscoveryRemovedIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x65}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	runtimeSvc.SetMCPClient(&fakeMCPClient{
		tools: []ports.DiscoveredTool{{
			Name: "still_here", Description: "Masih ada.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		}},
	})

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-disc-"+suffix+"@test.local", "MCP DISC").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP DISC WS", "mcp-disc-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "disc-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	ghost, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srv.ID, ToolName: "ghost_tool",
		RiskLevel: "low",
	})
	if err != nil {
		t.Fatalf("create ghost tool: %v", err)
	}
	if _, err := runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ToolID: ghost.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable ghost tool: %v", err)
	}

	preview, err := runtimeSvc.DiscoverMCPServer(ctx, wsID, userID, srv.ID)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(preview.Removed) != 1 || preview.Removed[0] != "ghost_tool" {
		t.Fatalf("preview removed = %v, want [ghost_tool]", preview.Removed)
	}

	created, updated, disabled, err := runtimeSvc.ApplyDiscoveryResult(ctx, wsID, userID, srv.ID, []DiscoverApplySelection{
		{ToolName: "still_here"},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if created != 1 || updated != 0 || disabled != 1 {
		t.Fatalf("apply created=%d updated=%d disabled=%d, want 1/0/1", created, updated, disabled)
	}
	after, err := store.GetMCPTool(ctx, wsID, ghost.ID)
	if err != nil {
		t.Fatalf("ghost tool must not be deleted: %v", err)
	}
	if after.Enabled {
		t.Fatal("removed tool must be disabled after apply")
	}
}

// TestMCPSecretHardeningIntegration covers EP-H: egress keys are
// allowlist-sanitized, userinfo endpoints are rejected, rotation
// without a mode preserves the configured auth mode, and auth_mode
// "none" actually suppresses the header.
func TestMCPSecretHardeningIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x66}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	fake := &fakeMCPClient{callOut: map[string]any{"ok": true}}
	runtimeSvc.SetMCPClient(fake)

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-sec-"+suffix+"@test.local", "MCP SEC").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP SEC WS", "mcp-sec-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	// Userinfo endpoint rejected at create.
	if _, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "userinfo-" + suffix,
		Transport: "streamable_http", Endpoint: "https://user:pass123@example.invalid/mcp",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("userinfo endpoint err=%v, want ErrInvalidInput", err)
	}

	// Unknown egress keys dropped.
	srv, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "sec-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
		EgressPolicy: map[string]any{
			"allowed_hosts": []any{"api.example.com"},
			"api_key":       "rawsecretvalue",
			"foo":           "bar",
		},
		Secret: "first-secret", AuthMode: "custom_header", AuthHeader: "X-Key",
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	if _, leaked := srv.EgressPolicy["api_key"]; leaked {
		t.Fatalf("egress api_key survived sanitization: %v", srv.EgressPolicy)
	}
	if _, leaked := srv.EgressPolicy["foo"]; leaked {
		t.Fatalf("egress foo survived sanitization: %v", srv.EgressPolicy)
	}
	if srv.EgressPolicy["auth_mode"] != "custom_header" {
		t.Fatalf("auth_mode = %v, want custom_header", srv.EgressPolicy["auth_mode"])
	}

	// Rotate without mode preserves custom_header.
	rotated, err := runtimeSvc.RotateMCPServerSecret(ctx, wsID, userID, srv.ID, "second-secret", "", "")
	if err != nil {
		t.Fatalf("rotate without mode: %v", err)
	}
	if rotated.EgressPolicy["auth_mode"] != "custom_header" {
		t.Fatalf("auth_mode after bare rotate = %v, want preserved custom_header", rotated.EgressPolicy["auth_mode"])
	}
	if _, _, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got := fake.headers()["X-Key"]; got != "second-secret" {
		t.Fatalf("X-Key header = %q, want second-secret", got)
	}
	if got := fake.headers()["Authorization"]; got != "" {
		t.Fatalf("Authorization must be absent in custom mode, got %q", got)
	}

	// Mode none suppresses the header entirely.
	rotated, err = runtimeSvc.RotateMCPServerSecret(ctx, wsID, userID, srv.ID, "third-secret", "none", "")
	if err != nil {
		t.Fatalf("rotate none: %v", err)
	}
	if rotated.EgressPolicy["auth_mode"] != "none" {
		t.Fatalf("auth_mode = %v, want none stored explicitly", rotated.EgressPolicy["auth_mode"])
	}
	if _, _, err := runtimeSvc.ProbeMCPServer(ctx, wsID, userID, srv.ID); err != nil {
		t.Fatalf("probe none: %v", err)
	}
	if got := fake.headers()["Authorization"]; got != "" {
		t.Fatalf("Authorization must be absent in none mode, got %q", got)
	}
	if got := fake.headers()["X-Key"]; got != "" {
		t.Fatalf("X-Key must be absent in none mode, got %q", got)
	}
}

// TestMCPListFiltersIntegration covers EP-J backend: status-filtered
// server pagination, enabled-filtered tool pagination, and
// status-filtered invocation pagination.
func TestMCPListFiltersIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x67}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	audit := NewAuditService(store, log)
	agentsSvc := NewAgentUseCase(store, store, store, v, audit, mock.New(), mock.New())
	runtimeSvc := NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	runtimeSvc.SetSecretVault(v, store)
	runtimeSvc.SetMCPClient(&fakeMCPClient{callOut: map[string]any{"ok": true}})

	suffix := uuid.NewString()[:8]
	var userID, wsID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1,$2) RETURNING id`,
		"mcp-list-"+suffix+"@test.local", "MCP LIST").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug, created_by) VALUES ($1,$2,$3) RETURNING id`,
		"MCP LIST WS", "mcp-list-"+suffix, userID).Scan(&wsID); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	page := domain.PageRequest{Page: 1, PerPage: 10}

	srvA, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "list-a-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
	})
	if err != nil {
		t.Fatalf("create server A: %v", err)
	}
	srvB, err := runtimeSvc.CreateMCPServer(ctx, CreateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, Name: "list-b-" + suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
	})
	if err != nil {
		t.Fatalf("create server B: %v", err)
	}
	disabled := "disabled"
	if _, err := runtimeSvc.UpdateMCPServer(ctx, UpdateMCPServerInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srvB.ID, Status: &disabled,
	}); err != nil {
		t.Fatalf("disable server B: %v", err)
	}

	onlyDisabled, err := runtimeSvc.ListMCPServersPaged(ctx, wsID, "disabled", page)
	if err != nil {
		t.Fatalf("list disabled servers: %v", err)
	}
	if onlyDisabled.Meta.TotalItems != 1 || len(onlyDisabled.Items) != 1 || onlyDisabled.Items[0].ID != srvB.ID {
		t.Fatalf("disabled filter = %+v", onlyDisabled)
	}
	onlyDraft, err := runtimeSvc.ListMCPServersPaged(ctx, wsID, "draft", page)
	if err != nil {
		t.Fatalf("list draft servers: %v", err)
	}
	if onlyDraft.Meta.TotalItems != 1 || onlyDraft.Items[0].ID != srvA.ID {
		t.Fatalf("draft filter = %+v", onlyDraft)
	}

	toolOn, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srvA.ID, ToolName: "list_on", RiskLevel: "low",
	})
	if err != nil {
		t.Fatalf("create enabled tool: %v", err)
	}
	if _, err := runtimeSvc.UpdateMCPTool(ctx, UpdateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ToolID: toolOn.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}
	if _, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srvA.ID, ToolName: "list_off", RiskLevel: "low",
	}); err != nil {
		t.Fatalf("create disabled tool: %v", err)
	}
	enabledOnly, err := runtimeSvc.ListMCPToolsPaged(ctx, wsID, srvA.ID, boolPtr(true), page)
	if err != nil {
		t.Fatalf("list enabled tools: %v", err)
	}
	if enabledOnly.Meta.TotalItems != 1 || enabledOnly.Items[0].ToolName != "list_on" {
		t.Fatalf("enabled filter = %+v", enabledOnly)
	}

	// One denied (disabled server B tool) + one succeeded (server A tool).
	toolB, err := runtimeSvc.CreateMCPTool(ctx, CreateMCPToolInput{
		WorkspaceID: wsID, UserID: userID, ServerID: srvB.ID, ToolName: "list_b_tool", RiskLevel: "low",
	})
	if err != nil {
		t.Fatalf("create tool B: %v", err)
	}
	denied, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srvB.ID, toolB.ID, map[string]any{}, false)
	if err != nil {
		t.Fatalf("disabled test: %v", err)
	}
	if denied.Status != "denied" {
		t.Fatalf("denied result = %+v", denied)
	}
	okRes, err := runtimeSvc.TestMCPTool(ctx, wsID, userID, srvA.ID, toolOn.ID, map[string]any{}, false)
	if err != nil {
		t.Fatalf("enabled test: %v", err)
	}
	if okRes.Status != "succeeded" {
		t.Fatalf("enabled result = %+v", okRes)
	}
	deniedOnly, err := runtimeSvc.ListInvocationsPaged(ctx, wsID, nil, "denied", page)
	if err != nil {
		t.Fatalf("list denied invocations: %v", err)
	}
	found := false
	for _, inv := range deniedOnly.Items {
		if inv.ID == denied.InvocationID {
			found = true
		}
	}
	if !found || deniedOnly.Meta.TotalItems < 1 {
		t.Fatalf("denied invocation filter missed the recorded denial: %+v", deniedOnly.Meta)
	}
	succeededOnly, err := runtimeSvc.ListInvocationsPaged(ctx, wsID, nil, "succeeded", page)
	if err != nil {
		t.Fatalf("list succeeded invocations: %v", err)
	}
	found = false
	for _, inv := range succeededOnly.Items {
		if inv.ID == okRes.InvocationID {
			found = true
		}
	}
	if !found {
		t.Fatalf("succeeded invocation filter missed the recorded success")
	}
}
