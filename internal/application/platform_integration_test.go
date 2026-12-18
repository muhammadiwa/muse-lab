package application

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// wirePlatform connects the settings/knowledge seams the way main.go does.
func wirePlatform(h *opsHarness) {
	h.agents.SetSettingsReader(h.store)
	h.runtime.SetSettingsReader(h.store)
	h.accounts.SetSettingsReader(h.store)
	h.runtime.SetKnowledgeRetriever(h.ops)
}

func TestChunkKnowledgeAndTSQuery(t *testing.T) {
	content := "# Failover\n\n" + strings.Repeat("Kuota akun mencapai ambang batas. ", 80) +
		"\n\n# Approval\n\nTool destruktif wajib approval manual sebelum dieksekusi."
	chunks := ChunkKnowledge(content)
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want >=2", len(chunks))
	}
	if chunks[0].Heading != "Failover" {
		t.Fatalf("first heading = %q", chunks[0].Heading)
	}
	last := chunks[len(chunks)-1]
	if last.Heading != "Approval" || !strings.Contains(last.Content, "approval manual") {
		t.Fatalf("last chunk = %+v", last)
	}
	if got := BuildTSQuery("Bagaimana aturan failover kuota?"); got != "bagaimana | aturan | failover | kuota" {
		t.Fatalf("tsquery = %q", got)
	}
	if got := BuildTSQuery("a b ?"); got != "" {
		t.Fatalf("empty tsquery = %q", got)
	}
}

func TestKnowledgeLifecycleIntegration(t *testing.T) {
	h := setupOps(t)
	wirePlatform(h)
	agent := h.makeMockAgent(t, "kb-a-"+h.suffix)

	src, err := h.ops.CreateKnowledgeSource(h.ctx, h.wsID, h.userID, CreateKnowledgeInput{
		Name: "SOP Failover Kuota", SourceType: domain.KnowledgeSOP,
		Description: "Aturan failover akun Muse",
		Content: "# Failover\n\nKetika kuota akun Muse mencapai ambang 85 persen, " +
			"task baru dialihkan ke akun standby tanpa memutus sesi room aktif.\n\n" +
			"# Approval\n\nTool MCP destruktif wajib approval manual dari owner workspace.",
		AgentIDs: []uuid.UUID{agent.ID},
	})
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	if src.ChunkCount < 2 || len(src.AgentNames) != 1 {
		t.Fatalf("source = %+v", src)
	}

	list, stats, err := h.ops.ListKnowledgeSources(h.ctx, h.wsID, "", "")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v err=%v", list, err)
	}
	if stats.TotalSources != 1 || stats.IndexedChunks < 2 || stats.AvgRetrievalMs != nil {
		t.Fatalf("stats before search = %+v (avg must be nil, not invented)", stats)
	}

	res, err := h.ops.SearchKnowledge(h.ctx, h.wsID, "aturan failover kuota akun standby", nil, 3)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res.Chunks) == 0 || !strings.Contains(res.Chunks[0].Content, "85 persen") {
		t.Fatalf("search results = %+v", res.Chunks)
	}
	if res.Chunks[0].Score <= 0 || res.Chunks[0].Score > 1 {
		t.Fatalf("score = %v, want 0..1", res.Chunks[0].Score)
	}

	detail, chunks, err := h.ops.GetKnowledgeSource(h.ctx, h.wsID, src.ID)
	if err != nil || len(chunks) < 2 {
		t.Fatalf("detail chunks=%d err=%v", len(chunks), err)
	}
	if detail.QueryHits < 1 || detail.QueryHits24h < 1 {
		t.Fatalf("query hits not recorded: %+v", detail)
	}
	_, stats, err = h.ops.ListKnowledgeSources(h.ctx, h.wsID, "", "")
	if err != nil || stats.AvgRetrievalMs == nil || stats.RetrievalQueries < 1 {
		t.Fatalf("stats after search = %+v err=%v", stats, err)
	}

	// Re-index rebuilds chunks from stored content.
	reindexed, err := h.ops.ReindexKnowledgeSource(h.ctx, h.wsID, h.userID, src.ID)
	if err != nil || reindexed.ChunkCount != src.ChunkCount || reindexed.LastIndexedAt == nil {
		t.Fatalf("reindex = %+v err=%v", reindexed, err)
	}

	// Archive removes it from search; restore brings it back.
	archived := "archived"
	if _, err := h.ops.UpdateKnowledgeSource(h.ctx, h.wsID, h.userID, src.ID,
		UpdateKnowledgeInput{Status: &archived}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	res, err = h.ops.SearchKnowledge(h.ctx, h.wsID, "failover kuota standby", nil, 3)
	if err != nil || len(res.Chunks) != 0 {
		t.Fatalf("archived source still searchable: %+v err=%v", res, err)
	}
	indexed := "indexed"
	if _, err := h.ops.UpdateKnowledgeSource(h.ctx, h.wsID, h.userID, src.ID,
		UpdateKnowledgeInput{Status: &indexed}); err != nil {
		t.Fatalf("restore: %v", err)
	}

	if err := h.ops.DeleteKnowledgeSource(h.ctx, h.wsID, h.userID, src.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := h.ops.GetKnowledgeSource(h.ctx, h.wsID, src.ID); err == nil {
		t.Fatal("deleted source still readable")
	}
	// Cross-workspace isolation.
	if _, err := h.ops.CreateKnowledgeSource(h.ctx, uuid.New(), h.userID, CreateKnowledgeInput{
		Name: "x", SourceType: "bogus", Content: "isi",
	}); err == nil {
		t.Fatal("invalid source type accepted")
	}
}

func TestKnowledgeRetrievalIntoAgentRunIntegration(t *testing.T) {
	h := setupOps(t)
	wirePlatform(h)
	agent := h.makeMockAgent(t, "kb-run-"+h.suffix)
	if _, err := h.ops.CreateKnowledgeSource(h.ctx, h.wsID, h.userID, CreateKnowledgeInput{
		Name: "Playbook Eskalasi", SourceType: domain.KnowledgePlaybook,
		Content:  "# Eskalasi\n\nKode rahasia playbook adalah zebra-ungu-42 untuk eskalasi prioritas tinggi.",
		AgentIDs: []uuid.UUID{agent.ID},
	}); err != nil {
		t.Fatalf("create source: %v", err)
	}
	_, run, _, err := h.runtime.SubmitTask(h.ctx, SubmitTaskInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "Apa kode eskalasi prioritas tinggi di playbook?"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	for i := 0; i < 20; i++ {
		processed, perr := h.runtime.ProcessNext(h.ctx, "kb-test-worker")
		if perr != nil {
			t.Fatalf("process: %v", perr)
		}
		if !processed {
			break
		}
	}
	fresh, err := h.runtime.GetRun(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if fresh.Status != domain.RunSucceeded {
		t.Fatalf("run status = %s err=%v", fresh.Status, fresh.ErrorCode)
	}
	// Mock provider echoes the prompt, so the retrieved chunk text in the
	// result proves retrieval was injected into the run.
	if fresh.ResultSummary == nil || !strings.Contains(*fresh.ResultSummary, "zebra-ungu-42") {
		t.Fatalf("result does not contain retrieved knowledge: %v", fresh.ResultSummary)
	}
	if got := fresh.InputSnapshot["knowledge_chunks"]; got == nil {
		t.Fatalf("snapshot missing knowledge_chunks: %v", fresh.InputSnapshot)
	}
}

func TestGatewayOverviewIntegration(t *testing.T) {
	h := setupOps(t)
	wirePlatform(h)
	agent := h.makeMockAgent(t, "gw-a-"+h.suffix)

	srv, err := h.runtime.CreateMCPServer(h.ctx, CreateMCPServerInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "gw-srv-" + h.suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	tool, err := h.runtime.CreateMCPTool(h.ctx, CreateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ServerID: srv.ID, ToolName: "gw_tool",
		RiskLevel: "high", InputSchema: map[string]any{"type": "object"},
	})
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}
	if _, err := h.runtime.UpdateMCPTool(h.ctx, UpdateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ToolID: tool.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}
	// One succeeded + one failed invocation with measured durations.
	for _, inv := range []struct {
		status string
		dur    int64
	}{{"succeeded", 100}, {"failed", 300}} {
		if _, err := h.pool.Exec(h.ctx, `
			INSERT INTO tool_invocations (workspace_id, agent_id, tool_id, tool_name, status, duration_ms, trace_id)
			VALUES ($1,$2,$3,'gw_tool',$4,$5,$6)`,
			h.wsID, agent.ID, tool.ID, inv.status, inv.dur, uuid.New()); err != nil {
			t.Fatalf("seed invocation: %v", err)
		}
	}

	o, err := h.ops.GatewayOverview(h.ctx, h.wsID)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if o.AgentsTotal != 1 || o.AgentsReady != 1 || o.AccountsConnected != 1 {
		t.Fatalf("agents/accounts = %+v", o)
	}
	if o.MCPServersTotal != 1 || o.MCPToolsEnabled != 1 || len(o.MCPServers) != 1 {
		t.Fatalf("mcp = %+v", o)
	}
	if o.Invocations24h != 2 || o.InvocationErrors24h != 1 {
		t.Fatalf("invocations = %d errors=%d", o.Invocations24h, o.InvocationErrors24h)
	}
	if o.ErrorRatePercent == nil || *o.ErrorRatePercent != 50 {
		t.Fatalf("error rate = %v, want 50", o.ErrorRatePercent)
	}
	if o.AvgLatencyMs == nil || *o.AvgLatencyMs != 200 {
		t.Fatalf("avg latency = %v, want 200", o.AvgLatencyMs)
	}
	if !o.DestructiveApproval {
		t.Fatal("destructive approval default must be on")
	}
	if len(o.Agents) != 1 || len(o.Sessions) == 0 {
		t.Fatalf("registry/sessions rows missing: agents=%d sessions=%d", len(o.Agents), len(o.Sessions))
	}
	// Empty workspace: rates are nil ("—" in UI), never invented.
	empty, err := h.ops.GatewayOverview(h.ctx, uuid.New())
	if err != nil {
		t.Fatalf("empty overview: %v", err)
	}
	if empty.ErrorRatePercent != nil || empty.AvgLatencyMs != nil {
		t.Fatalf("empty workspace invented metrics: %+v", empty)
	}
}

func TestSettingsEffectsIntegration(t *testing.T) {
	h := setupOps(t)
	wirePlatform(h)
	agent := h.makeMockAgent(t, "set-a-"+h.suffix)

	// Defaults.
	st, err := h.ops.GetSettings(h.ctx, h.wsID)
	if err != nil || !st.MCPDestructiveApproval || st.QuotaAlertThreshold != 80 || st.MultiAccountStrategy != "manual" {
		t.Fatalf("defaults = %+v err=%v", st, err)
	}

	// Timezone change reschedules a published daily workflow.
	wf, err := h.ops.CreateWorkflow(h.ctx, WorkflowInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "set-wf-" + h.suffix, Name: "Jadwal Harian",
		Steps: []WorkflowStepInput{{StepKey: "satu", Name: "Satu", AgentID: agent.ID, PromptTemplate: "halo"}},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if _, _, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "schedule", ScheduleKind: "daily", ScheduleTime: "09:00",
	}); err != nil {
		t.Fatalf("set trigger: %v", err)
	}
	before, err := h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil || before.NextRunAt == nil {
		t.Fatalf("workflow before tz change = %+v err=%v", before, err)
	}
	tz := "Asia/Makassar"
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{Timezone: &tz}); err != nil {
		t.Fatalf("update tz: %v", err)
	}
	after, err := h.ops.GetWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil {
		t.Fatalf("get workflow: %v", err)
	}
	if after.ScheduleTimezone != "Asia/Makassar" || after.NextRunAt == nil || after.NextRunAt.Equal(*before.NextRunAt) {
		t.Fatalf("schedule not moved: tz=%s next=%v before=%v", after.ScheduleTimezone, after.NextRunAt, before.NextRunAt)
	}

	// Quota alert: mock account reports 42%; threshold 40 must notify.
	threshold := 40
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{QuotaAlertThreshold: &threshold}); err != nil {
		t.Fatalf("update threshold: %v", err)
	}
	bindings, err := h.agents.Bindings(h.ctx, h.wsID, agent.ID)
	if err != nil || len(bindings) != 1 {
		t.Fatalf("bindings = %+v err=%v", bindings, err)
	}
	accID := bindings[0].AccountID
	if _, err := h.accounts.HealthCheck(h.ctx, h.wsID, accID); err != nil {
		t.Fatalf("health check: %v", err)
	}
	var alerts int
	if err := h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM notifications WHERE workspace_id=$1 AND type='account_quota_alert'`,
		h.wsID).Scan(&alerts); err != nil || alerts < 1 {
		t.Fatalf("quota alerts = %d err=%v, want >=1", alerts, err)
	}

	// Retention default comes from settings.
	retention := 30
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{NotificationRetentionDays: &retention}); err != nil {
		t.Fatalf("update retention: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `
		INSERT INTO notifications (workspace_id, user_id, type, title, read_at, created_at)
		VALUES ($1,$2,'run_succeeded','lama', now() - interval '40 days', now() - interval '40 days'),
		       ($1,$2,'run_succeeded','baru', now() - interval '10 days', now() - interval '10 days')`,
		h.wsID, h.userID); err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	deleted, err := h.ops.PurgeReadNotifications(h.ctx, h.wsID, h.userID, 0)
	if err != nil || deleted != 1 {
		t.Fatalf("purge deleted=%d err=%v, want 1 (40d old, retention 30d)", deleted, err)
	}

	// Revoke sessions: token_version bumped + account disconnected.
	var versionBefore int
	if err := h.pool.QueryRow(h.ctx, `SELECT token_version FROM users WHERE id=$1`, h.userID).Scan(&versionBefore); err != nil {
		t.Fatalf("token version: %v", err)
	}
	members, accounts, err := h.ops.RevokeSessions(h.ctx, h.wsID, h.userID)
	if err != nil || members < 1 || accounts < 1 {
		t.Fatalf("revoke members=%d accounts=%d err=%v", members, accounts, err)
	}
	var versionAfter int
	var connStatus string
	if err := h.pool.QueryRow(h.ctx, `SELECT token_version FROM users WHERE id=$1`, h.userID).Scan(&versionAfter); err != nil {
		t.Fatalf("token version after: %v", err)
	}
	if err := h.pool.QueryRow(h.ctx, `SELECT connection_status FROM muse_accounts WHERE id=$1`, accID).Scan(&connStatus); err != nil {
		t.Fatalf("account status: %v", err)
	}
	if versionAfter != versionBefore+1 || connStatus != "disconnected" {
		t.Fatalf("revoke effect version %d->%d status=%s", versionBefore, versionAfter, connStatus)
	}
}

func TestSettingsStrategyAndDestructiveGateIntegration(t *testing.T) {
	h := setupOps(t)
	wirePlatform(h)
	agent := h.makeMockAgent(t, "strat-a-"+h.suffix)

	// Second account with lower quota; primary (mock, 42%) vs fallback 10%.
	acc2, err := h.accounts.Connect(h.ctx, ConnectAccountInput{
		WorkspaceID: h.wsID, UserID: h.userID, ProviderKey: "mock",
		Credential: "strat-credential-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect acc2: %v", err)
	}
	bindings, err := h.agents.Bindings(h.ctx, h.wsID, agent.ID)
	if err != nil || len(bindings) != 1 {
		t.Fatalf("bindings = %+v", bindings)
	}
	primaryID := bindings[0].AccountID
	if err := h.agents.SetBindings(h.ctx, h.wsID, h.userID, agent.ID, []BindingInput{
		{AccountID: primaryID, Role: domain.BindingPrimary},
		{AccountID: acc2.ID, Role: domain.BindingFallback, Priority: 1},
	}); err != nil {
		t.Fatalf("set bindings: %v", err)
	}
	// Primary quota 90%, fallback 10% (direct snapshot write).
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE muse_accounts SET quota_snapshot='{"percent_used":90}'::jsonb WHERE id=$1`, primaryID); err != nil {
		t.Fatalf("quota primary: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE muse_accounts SET quota_snapshot='{"percent_used":10}'::jsonb WHERE id=$1`, acc2.ID); err != nil {
		t.Fatalf("quota fallback: %v", err)
	}
	// Manual: primary wins despite hot quota.
	_, acc, err := h.agents.ResolveBinding(h.ctx, h.wsID, agent.ID)
	if err != nil || acc.ID != primaryID {
		t.Fatalf("manual resolve = %v err=%v, want primary", acc, err)
	}
	strategy := "quota_priority"
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{MultiAccountStrategy: &strategy}); err != nil {
		t.Fatalf("update strategy: %v", err)
	}
	_, acc, err = h.agents.ResolveBinding(h.ctx, h.wsID, agent.ID)
	if err != nil || acc.ID != acc2.ID {
		t.Fatalf("quota resolve = %v err=%v, want low-quota fallback", acc, err)
	}

	// Destructive gate: high-risk tool bound approval_mode=never parks
	// while the setting is on, executes when turned off.
	srv, err := h.runtime.CreateMCPServer(h.ctx, CreateMCPServerInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: "strat-srv-" + h.suffix,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp", TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	tool, err := h.runtime.CreateMCPTool(h.ctx, CreateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ServerID: srv.ID, ToolName: "danger_tool",
		RiskLevel: "high", InputSchema: map[string]any{"type": "object"},
	})
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}
	if _, err := h.runtime.UpdateMCPTool(h.ctx, UpdateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ToolID: tool.ID, Enabled: boolPtr(true),
	}); err != nil {
		t.Fatalf("enable tool: %v", err)
	}
	fresh, err := h.agents.Get(h.ctx, h.wsID, agent.ID)
	if err != nil || fresh.ActiveVersionID == nil {
		t.Fatalf("agent = %+v err=%v", fresh, err)
	}
	// Active version is immutable for tool bindings? SetVersionTools on a
	// draft version instead, then call the gateway directly with it.
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		PersonaName: "Strat", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if _, err := h.runtime.SetVersionTools(h.ctx, h.wsID, h.userID, agent.ID, ver.ID, []VersionToolInput{
		{ToolID: tool.ID, ApprovalMode: "never"},
	}); err != nil {
		t.Fatalf("bind tool: %v", err)
	}
	handler := &countingHandler{out: map[string]any{"done": true}}
	h.runtime.RegisterToolHandler("danger_tool", handler)
	_, run, _, err := h.runtime.SubmitTask(h.ctx, SubmitTaskInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "gate test"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	call := func(id string) ports.ToolCallRequest {
		return ports.ToolCallRequest{ID: id, Name: "danger_tool", Arguments: map[string]any{}}
	}
	// Setting defaults ON: parks for approval, handler not executed.
	res := h.runtime.handleToolCall(h.ctx, run, ver, call("gate-1"))
	if !res.park || handler.calls != 0 {
		t.Fatalf("destructive gate on: park=%v calls=%d, want park/0", res.park, handler.calls)
	}
	off := false
	if _, err := h.ops.UpdateSettings(h.ctx, h.wsID, h.userID, UpdateSettingsInput{MCPDestructiveApproval: &off}); err != nil {
		t.Fatalf("turn gate off: %v", err)
	}
	res = h.runtime.handleToolCall(h.ctx, run, ver, call("gate-2"))
	if res.park || res.payload == nil || res.payload["status"] != "succeeded" || handler.calls != 1 {
		t.Fatalf("destructive gate off: %+v calls=%d, want succeeded/1", res, handler.calls)
	}
}
