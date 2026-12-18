package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Integration tests for the completed workflow nodes: condition/branch,
// QA loop, MCP node, platform adapter, GitHub trigger, retry backoff,
// on-error escalation, and canvas positions. Same harness as M6 tests
// (real Postgres + mock provider agents + in-process MCP handlers).

type workflowToolHandler struct {
	calls   int
	lastReq ports.ToolExecutionRequest
	respond func(call int, req ports.ToolExecutionRequest) map[string]any
}

func (h *workflowToolHandler) ExecuteTool(_ context.Context, req ports.ToolExecutionRequest) (map[string]any, error) {
	h.calls++
	h.lastReq = req
	if h.respond != nil {
		return h.respond(h.calls, req), nil
	}
	return map[string]any{"ok": true}, nil
}

// makeMCPTool registers an enabled catalog tool on a new server and
// wires an in-process handler for it (production uses the MCP client).
func (h *opsHarness) makeMCPTool(t *testing.T, serverName, toolName, risk string, handler *workflowToolHandler) *domain.MCPTool {
	t.Helper()
	srv, err := h.runtime.CreateMCPServer(h.ctx, CreateMCPServerInput{
		WorkspaceID: h.wsID, UserID: h.userID, Name: serverName,
		Transport: "streamable_http", Endpoint: "https://example.invalid/mcp",
		TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatalf("create mcp server: %v", err)
	}
	tool, err := h.runtime.CreateMCPTool(h.ctx, CreateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ServerID: srv.ID, ToolName: toolName,
		RiskLevel: risk, InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("create mcp tool: %v", err)
	}
	enabled := true
	if _, err := h.runtime.UpdateMCPTool(h.ctx, UpdateMCPToolInput{
		WorkspaceID: h.wsID, UserID: h.userID, ToolID: tool.ID, Enabled: &enabled,
	}); err != nil {
		t.Fatalf("enable mcp tool: %v", err)
	}
	h.runtime.RegisterToolHandler(toolName, handler)
	return tool
}

// bindToolToAgent publishes a new agent version binding the tool with the
// given approval mode/limits, merging any existing active bindings. This
// is the policy a workflow MCP/adapter node owned by the agent obeys.
func (h *opsHarness) bindToolToAgent(t *testing.T, agent *domain.Agent, tool *domain.MCPTool, mode string, enabled bool, limits map[string]any) {
	t.Helper()
	var inputs []VersionToolInput
	if agent.ActiveVersionID != nil {
		existing, err := h.runtime.ListVersionTools(h.ctx, h.wsID, *agent.ActiveVersionID)
		if err != nil {
			t.Fatalf("list existing bindings: %v", err)
		}
		for _, b := range existing {
			if b.ToolID == tool.ID {
				continue
			}
			en := b.Enabled
			inputs = append(inputs, VersionToolInput{ToolID: b.ToolID, ApprovalMode: string(b.ApprovalMode), Enabled: &en, Limits: b.Limits})
		}
	}
	inputs = append(inputs, VersionToolInput{ToolID: tool.ID, ApprovalMode: mode, Enabled: &enabled, Limits: limits})
	ver, err := h.agents.CreateVersion(h.ctx, CreateVersionInput{
		WorkspaceID: h.wsID, UserID: h.userID, AgentID: agent.ID,
		PersonaName: "Persona " + agent.Slug, SystemInstruction: "Kamu agent uji.",
		ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version for binding: %v", err)
	}
	if _, err := h.runtime.SetVersionTools(h.ctx, h.wsID, h.userID, agent.ID, ver.ID, inputs); err != nil {
		t.Fatalf("bind tool to agent: %v", err)
	}
	if err := h.agents.Publish(h.ctx, h.wsID, h.userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish binding version: %v", err)
	}
	fresh, err := h.agents.Get(h.ctx, h.wsID, agent.ID)
	if err != nil {
		t.Fatalf("reload agent: %v", err)
	}
	*agent = *fresh
}

func runStepByKey(run *domain.WorkflowRun, key string) *domain.WorkflowRunStep {
	for i := range run.Steps {
		if run.Steps[i].StepKey == key {
			return &run.Steps[i]
		}
	}
	return nil
}

func TestWorkflowBranchConditionIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "br-a-"+h.suffix)
	wf := h.makeWorkflow(t, "br-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "cek", Name: "Cek", AgentID: a.ID, PromptTemplate: "Hasil QA: LULUS semua"},
		{StepKey: "kondisi", Name: "QA Lulus?", Kind: "condition", DependsOn: []string{"cek"},
			Config: map[string]any{"source_step": "cek", "operator": "contains", "value": "lulus"}},
		{StepKey: "terbit", Name: "Terbit", AgentID: a.ID, PromptTemplate: "Terbitkan konten",
			DependsOn: []string{"kondisi"},
			Config:    map[string]any{"branch_of": "kondisi", "branch": "true"}},
		{StepKey: "perbaiki", Name: "Perbaiki", AgentID: a.ID, PromptTemplate: "Perbaiki konten",
			DependsOn: []string{"kondisi"},
			Config:    map[string]any{"branch_of": "kondisi", "branch": "false"}},
		{StepKey: "selesai", Name: "Selesai", AgentID: a.ID, PromptTemplate: "Rangkum akhir",
			DependsOn: []string{"terbit", "perbaiki"}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, map[string]any{"prompt": "mulai"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	cond := runStepByKey(final, "kondisi")
	if cond.BranchResult == nil || !*cond.BranchResult {
		t.Fatalf("branch_result = %v, want true", cond.BranchResult)
	}
	if got := runStepByKey(final, "terbit").Status; got != domain.WorkflowStepSucceeded {
		t.Fatalf("true branch status = %s, want succeeded", got)
	}
	skipped := runStepByKey(final, "perbaiki")
	if skipped.Status != domain.WorkflowStepSkipped {
		t.Fatalf("false branch status = %s, want skipped", skipped.Status)
	}
	if skipped.ResultSummary == nil || !strings.Contains(*skipped.ResultSummary, "cabang false") {
		t.Fatalf("skip reason = %v, want honest branch explanation", skipped.ResultSummary)
	}
	if got := runStepByKey(final, "selesai").Status; got != domain.WorkflowStepSucceeded {
		t.Fatalf("merge step status = %s, want succeeded", got)
	}
}

func TestWorkflowQALoopIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{respond: func(call int, _ ports.ToolExecutionRequest) map[string]any {
		if call < 3 {
			return map[string]any{"status": "retry", "call": call}
		}
		return map[string]any{"status": "ok", "call": call}
	}}
	qaTool := h.makeMCPTool(t, "qa-srv-"+h.suffix, "qa_check_"+h.suffix, "low", handler)
	qaAgent := h.makeMockAgent(t, "qa-a-"+h.suffix)
	h.bindToolToAgent(t, qaAgent, qaTool, "never", true, nil)
	wf := h.makeWorkflow(t, "qa-loop-"+h.suffix, []WorkflowStepInput{
		{StepKey: "qa", Name: "QA Check", Kind: "mcp", AgentID: qaAgent.ID,
			Config: map[string]any{"server_name": "qa-srv-" + h.suffix, "tool_name": "qa_check_" + h.suffix}},
		{StepKey: "kondisi", Name: "QA OK?", Kind: "condition", DependsOn: []string{"qa"},
			Config: map[string]any{"source_step": "qa", "operator": "contains", "value": "\"ok\"",
				"loop_target": "qa", "max_iterations": float64(5)}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	if handler.calls != 3 {
		t.Fatalf("qa tool calls = %d, want 3 (2 loop repeats)", handler.calls)
	}
	cond := runStepByKey(final, "kondisi")
	if cond.BranchResult == nil || !*cond.BranchResult || cond.Iteration != 2 {
		t.Fatalf("condition branch=%v iteration=%d, want true/2", cond.BranchResult, cond.Iteration)
	}
	if got := runStepByKey(final, "qa").Iteration; got != 2 {
		t.Fatalf("qa iteration = %d, want 2", got)
	}
}

func TestWorkflowQALoopMaxIterationsIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{respond: func(call int, _ ports.ToolExecutionRequest) map[string]any {
		return map[string]any{"status": "retry", "call": call}
	}}
	qaTool := h.makeMCPTool(t, "qa-max-"+h.suffix, "qa_never_"+h.suffix, "low", handler)
	a := h.makeMockAgent(t, "qa-max-a-"+h.suffix)
	h.bindToolToAgent(t, a, qaTool, "never", true, nil)
	wf := h.makeWorkflow(t, "qa-max-wf-"+h.suffix, []WorkflowStepInput{
		{StepKey: "qa", Name: "QA Check", Kind: "mcp", AgentID: a.ID,
			Config: map[string]any{"server_name": "qa-max-" + h.suffix, "tool_name": "qa_never_" + h.suffix}},
		{StepKey: "kondisi", Name: "QA OK?", Kind: "condition", DependsOn: []string{"qa"},
			Config: map[string]any{"source_step": "qa", "operator": "contains", "value": "\"ok\"",
				"loop_target": "qa", "max_iterations": float64(2)}},
		{StepKey: "manual", Name: "Tinjau Manual", AgentID: a.ID, PromptTemplate: "Tinjau manual",
			DependsOn: []string{"kondisi"},
			Config:    map[string]any{"branch_of": "kondisi", "branch": "false"}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	if handler.calls != 3 {
		t.Fatalf("qa tool calls = %d, want 3 (initial + maks 2 iterasi)", handler.calls)
	}
	cond := runStepByKey(final, "kondisi")
	if cond.BranchResult == nil || *cond.BranchResult {
		t.Fatalf("branch_result = %v, want false after max iterations", cond.BranchResult)
	}
	if cond.ResultSummary == nil || !strings.Contains(*cond.ResultSummary, "maks 2 iterasi") {
		t.Fatalf("condition result = %v, want max-iteration note", cond.ResultSummary)
	}
	if got := runStepByKey(final, "manual").Status; got != domain.WorkflowStepSucceeded {
		t.Fatalf("false branch status = %s, want succeeded", got)
	}
}

func TestWorkflowMCPNodeIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{respond: func(_ int, req ports.ToolExecutionRequest) map[string]any {
		return map[string]any{"echo": req.Arguments["query"], "found": true}
	}}
	searchTool := h.makeMCPTool(t, "search-srv-"+h.suffix, "web_search_"+h.suffix, "low", handler)
	a := h.makeMockAgent(t, "mcp-a-"+h.suffix)
	h.bindToolToAgent(t, a, searchTool, "never", true, nil)
	wf := h.makeWorkflow(t, "mcp-node-"+h.suffix, []WorkflowStepInput{
		{StepKey: "cari", Name: "Cari", Kind: "mcp", AgentID: a.ID,
			Config: map[string]any{
				"server_name": "search-srv-" + h.suffix,
				"tool_name":   "web_search_" + h.suffix,
				"arguments":   map[string]any{"query": "{{input}}"},
			}},
		{StepKey: "ringkas", Name: "Ringkas", AgentID: a.ID,
			PromptTemplate: "Ringkas hasil tool: {{step.cari.result}}", DependsOn: []string{"cari"}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "kopi tubruk"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	cari := runStepByKey(final, "cari")
	if cari.ResultSummary == nil || !strings.Contains(*cari.ResultSummary, "kopi tubruk") {
		t.Fatalf("mcp result = %v, want rendered query echo", cari.ResultSummary)
	}
	if len(cari.ToolCalls) != 1 || cari.ToolCalls[0].Status != "succeeded" {
		t.Fatalf("tool calls metric = %+v, want 1 succeeded invocation", cari.ToolCalls)
	}
	ringkas := runStepByKey(final, "ringkas")
	if ringkas.ResultSummary == nil || !strings.Contains(*ringkas.ResultSummary, "kopi tubruk") {
		t.Fatalf("agent step did not receive mcp result template: %v", ringkas.ResultSummary)
	}
}

func TestWorkflowMCPNodeApprovalIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{}
	riskyTool := h.makeMCPTool(t, "risky-srv-"+h.suffix, "publish_"+h.suffix, "high", handler)
	riskyAgent := h.makeMockAgent(t, "risky-a-"+h.suffix)
	h.bindToolToAgent(t, riskyAgent, riskyTool, "never", true, nil)
	wf := h.makeWorkflow(t, "mcp-approval-"+h.suffix, []WorkflowStepInput{
		{StepKey: "terbit", Name: "Terbit", Kind: "mcp", AgentID: riskyAgent.ID,
			Config: map[string]any{"server_name": "risky-srv-" + h.suffix, "tool_name": "publish_" + h.suffix}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	parked, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	step := runStepByKey(parked, "terbit")
	if step.Status != domain.WorkflowStepRunning || step.ApprovalID == nil {
		t.Fatalf("high-risk mcp step = %+v, want running parked on approval", step)
	}
	if handler.calls != 0 {
		t.Fatalf("tool executed before approval: %d calls", handler.calls)
	}
	if _, err := h.runtime.DecideApproval(h.ctx, h.wsID, h.userID, *step.ApprovalID, "approved", nil); err != nil {
		t.Fatalf("approve: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	if handler.calls != 1 {
		t.Fatalf("tool calls after approval = %d, want 1", handler.calls)
	}
}

func TestWorkflowAdapterNodeIntegration(t *testing.T) {
	h := setupOps(t)
	handler := &workflowToolHandler{respond: func(_ int, req ports.ToolExecutionRequest) map[string]any {
		return map[string]any{"posted": true, "platform": req.Arguments["platform"]}
	}}
	socialTool := h.makeMCPTool(t, "social-srv-"+h.suffix, "social_post_"+h.suffix, "low", handler)
	a := h.makeMockAgent(t, "ad-a-"+h.suffix)
	h.bindToolToAgent(t, a, socialTool, "never", true, nil)
	wf := h.makeWorkflow(t, "adapter-"+h.suffix, []WorkflowStepInput{
		{StepKey: "naskah", Name: "Naskah", AgentID: a.ID, PromptTemplate: "Tulis caption kopi"},
		{StepKey: "threads", Name: "Threads Adapter", Kind: "adapter", AgentID: a.ID, DependsOn: []string{"naskah"},
			Config: map[string]any{
				"platform":    "threads",
				"server_name": "social-srv-" + h.suffix,
				"tool_name":   "social_post_" + h.suffix,
				"payload_mapping": map[string]any{
					"text": "{{step.naskah.result}}",
				},
			}},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	if handler.lastReq.Arguments["platform"] != "threads" {
		t.Fatalf("adapter payload platform = %v, want threads", handler.lastReq.Arguments["platform"])
	}
	text, _ := handler.lastReq.Arguments["text"].(string)
	if !strings.Contains(text, "caption kopi") {
		t.Fatalf("adapter payload text = %q, want mapped previous result", text)
	}
}

func TestWorkflowAdapterUnregisteredServerFailsHonestly(t *testing.T) {
	h := setupOps(t)
	// Draft: the publish gate rejects an unregistered MCP target, so the
	// honest-failure path is exercised through a test run instead.
	wf := h.makeWorkflow(t, "adapter-missing-"+h.suffix, []WorkflowStepInput{
		{StepKey: "ig", Name: "Instagram Adapter", Kind: "adapter",
			Config: map[string]any{
				"platform":    "instagram",
				"server_name": "social-belum-terdaftar-" + h.suffix,
				"tool_name":   "social_post",
				"payload_mapping": map[string]any{
					"text": "{{input}}",
				},
			}},
	}, false)
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err == nil ||
		!strings.Contains(err.Error(), "belum terdaftar") {
		t.Fatalf("publish unregistered adapter err = %v, want validation rejection", err)
	}

	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID,
		map[string]any{"prompt": "halo"})
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunFailed {
		t.Fatalf("run status = %s, want failed (no mock success)", final.Status)
	}
	step := runStepByKey(final, "ig")
	if step.ErrorCode == nil || *step.ErrorCode != "mcp_server_not_registered" {
		t.Fatalf("error_code = %v, want mcp_server_not_registered", step.ErrorCode)
	}
	if step.ResultSummary == nil || !strings.Contains(*step.ResultSummary, "belum terdaftar") {
		t.Fatalf("failure message = %v, want clear unregistered message", step.ResultSummary)
	}
	// Validate reports the same problem before publish/run.
	issues, err := h.ops.ValidateWorkflow(h.ctx, h.wsID, wf.ID)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	found := false
	for _, issue := range issues {
		if strings.Contains(issue, "belum terdaftar") {
			found = true
		}
	}
	if !found {
		t.Fatalf("validate issues = %v, want unregistered server issue", issues)
	}
}

func TestWorkflowGitHubTriggerIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "gh-a-"+h.suffix)
	wf := h.makeWorkflow(t, "gh-main-"+h.suffix, []WorkflowStepInput{
		{StepKey: "kerja", Name: "Kerja", AgentID: a.ID, PromptTemplate: "Tangani: {{input}}"},
	}, false)

	updated, secret, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "github", GitHubEvents: []string{"issues.opened", "push"},
	})
	if err != nil {
		t.Fatalf("set github trigger: %v", err)
	}
	if secret == "" || updated.GitHubSecretRefID == nil || updated.GitHubSecretHint == nil ||
		*updated.GitHubSecretHint != secret[len(secret)-4:] {
		t.Fatalf("github secret/hint mismatch: hint=%v", updated.GitHubSecretHint)
	}
	if len(updated.GitHubEvents) != 2 {
		t.Fatalf("github events = %v", updated.GitHubEvents)
	}

	sign := func(secret string, body []byte) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	issueBody, _ := json.Marshal(map[string]any{
		"action": "opened",
		"issue":  map[string]any{"title": "Bug kopi", "body": "Rasa pahit"},
	})
	var payload map[string]any
	_ = json.Unmarshal(issueBody, &payload)

	// Draft workflow must not run even with a valid signature.
	if _, _, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret, issueBody), issueBody, payload); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("github on draft err = %v, want ErrConflict", err)
	}
	if _, err := h.ops.SetWorkflowStatus(h.ctx, h.wsID, h.userID, wf.ID, domain.WorkflowPublished); err != nil {
		t.Fatalf("publish: %v", err)
	}
	// Bad signature is indistinguishable from unknown workflow.
	if _, _, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign("ghsec_salah", issueBody), issueBody, payload); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("github bad signature err = %v, want ErrNotFound", err)
	}
	// Tampered body fails HMAC.
	tampered := append([]byte{}, issueBody...)
	tampered[2] = 'X'
	if _, _, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret, issueBody), tampered, payload); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("github tampered body err = %v, want ErrNotFound", err)
	}
	// Filtered-out event: acknowledged, no run.
	closedBody, _ := json.Marshal(map[string]any{"action": "closed", "issue": map[string]any{"title": "x"}})
	var closedPayload map[string]any
	_ = json.Unmarshal(closedBody, &closedPayload)
	run, matched, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret, closedBody), closedBody, closedPayload)
	if err != nil || matched || run != nil {
		t.Fatalf("filtered event = run %v matched %v err %v, want no run", run, matched, err)
	}
	// Matching event runs with trigger_source github and issue prompt.
	run, matched, err = h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret, issueBody), issueBody, payload)
	if err != nil || !matched || run == nil {
		t.Fatalf("matching event = run %v matched %v err %v", run, matched, err)
	}
	if run.TriggerSource != "github" {
		t.Fatalf("trigger_source = %q, want github", run.TriggerSource)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("github run status = %s", final.Status)
	}
	kerja := runStepByKey(final, "kerja")
	if kerja.ResultSummary == nil || !strings.Contains(*kerja.ResultSummary, "Bug kopi") {
		t.Fatalf("agent prompt did not carry issue title: %v", kerja.ResultSummary)
	}

	// Rotation: old secret stops working, new one works.
	_, secret2, err := h.ops.SetWorkflowTrigger(h.ctx, h.wsID, h.userID, wf.ID, WorkflowTriggerInput{
		TriggerType: "github", GitHubEvents: []string{"issues.opened"}, RotateWebhookSecret: true,
	})
	if err != nil || secret2 == "" || secret2 == secret {
		t.Fatalf("rotate github secret: %v", err)
	}
	if _, _, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret, issueBody), issueBody, payload); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("old github secret err = %v, want ErrNotFound", err)
	}
	if _, matched, err := h.ops.FireGitHubWebhook(h.ctx, wf.ID, "issues", sign(secret2, issueBody), issueBody, payload); err != nil || !matched {
		t.Fatalf("new github secret matched=%v err=%v", matched, err)
	}
}

func TestWorkflowRetryBackoffIntegration(t *testing.T) {
	h := setupOps(t)
	// Agent without a published version: submit fails agent_not_runnable.
	agent, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "bo-a-" + h.suffix, DisplayName: "BO Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	// Draft + test run: an agent without a published version cannot pass
	// the publish gate, but backoff behavior still needs proving.
	wf := h.makeWorkflow(t, "backoff-"+h.suffix, []WorkflowStepInput{
		{StepKey: "gagal", Name: "Selalu Gagal", AgentID: agent.ID, PromptTemplate: "kerja",
			MaxRetry: 2, RetryBackoffSeconds: 30},
	}, false)

	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	afterFirst, err := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	step := runStepByKey(afterFirst, "gagal")
	if step.Status != domain.WorkflowStepPending || step.Attempt != 1 {
		t.Fatalf("after first failure step = %+v, want pending attempt 1", step)
	}
	if step.LastBackoffSeconds != 30 || step.NextAttemptAt == nil ||
		!step.NextAttemptAt.After(time.Now().Add(20*time.Second)) {
		t.Fatalf("backoff gate = %ds next=%v, want 30s scheduled", step.LastBackoffSeconds, step.NextAttemptAt)
	}
	// Reconciler must not resubmit before the gate opens.
	h.ops.ReconcileWorkflows(h.ctx)
	still, _ := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	if got := runStepByKey(still, "gagal").Attempt; got != 1 {
		t.Fatalf("attempt before backoff elapsed = %d, want 1", got)
	}
	// Open the gate manually; second failure doubles the delay.
	if _, err := h.pool.Exec(h.ctx,
		`UPDATE workflow_run_steps SET next_attempt_at = now() - interval '1 second' WHERE workflow_run_id = $1`, run.ID); err != nil {
		t.Fatalf("open backoff gate: %v", err)
	}
	h.ops.ReconcileWorkflows(h.ctx)
	afterSecond, _ := h.ops.GetWorkflowRun(h.ctx, h.wsID, run.ID)
	step = runStepByKey(afterSecond, "gagal")
	if step.Attempt != 2 || step.LastBackoffSeconds != 60 {
		t.Fatalf("after second failure attempt=%d backoff=%ds, want 2/60", step.Attempt, step.LastBackoffSeconds)
	}
}

func TestWorkflowEscalationIntegration(t *testing.T) {
	h := setupOps(t)
	broken, err := h.agents.Create(h.ctx, CreateAgentInput{
		WorkspaceID: h.wsID, UserID: h.userID, Slug: "esc-broken-" + h.suffix, DisplayName: "Broken",
	})
	if err != nil {
		t.Fatalf("create broken agent: %v", err)
	}
	helper := h.makeMockAgent(t, "esc-helper-"+h.suffix)
	// Draft + test run: the broken agent cannot pass the publish gate.
	wf := h.makeWorkflow(t, "escalation-"+h.suffix, []WorkflowStepInput{
		{StepKey: "utama", Name: "Utama", AgentID: broken.ID, PromptTemplate: "kerja utama",
			OnError: "escalate", EscalateTo: "penolong"},
		{StepKey: "penolong", Name: "Penolong", AgentID: helper.ID, PromptTemplate: "tangani eskalasi"},
		{StepKey: "lanjut", Name: "Lanjut", AgentID: helper.ID, PromptTemplate: "lanjut setelah utama",
			DependsOn: []string{"utama"}},
	}, false)

	run, err := h.ops.StartWorkflowTestRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	if got := runStepByKey(final, "utama").Status; got != domain.WorkflowStepFailed {
		t.Fatalf("source status = %s, want failed", got)
	}
	if got := runStepByKey(final, "penolong").Status; got != domain.WorkflowStepSucceeded {
		t.Fatalf("escalation status = %s, want succeeded", got)
	}
	if got := runStepByKey(final, "lanjut").Status; got != domain.WorkflowStepSucceeded {
		t.Fatalf("downstream status = %s, want succeeded after escalation", got)
	}
}

func TestWorkflowEscalationNotNeededIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "esc-ok-"+h.suffix)
	wf := h.makeWorkflow(t, "escalation-ok-"+h.suffix, []WorkflowStepInput{
		{StepKey: "utama", Name: "Utama", AgentID: a.ID, PromptTemplate: "kerja utama",
			OnError: "escalate", EscalateTo: "penolong"},
		{StepKey: "penolong", Name: "Penolong", AgentID: a.ID, PromptTemplate: "tangani eskalasi"},
	}, true)

	run, err := h.ops.StartWorkflowRun(h.ctx, h.wsID, h.userID, wf.ID, nil)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	final := h.driveWorkflow(t, run.ID)
	if final.Status != domain.WorkflowRunSucceeded {
		t.Fatalf("run status = %s, steps=%+v", final.Status, final.Steps)
	}
	penolong := runStepByKey(final, "penolong")
	if penolong.Status != domain.WorkflowStepSkipped {
		t.Fatalf("escalation status = %s, want skipped when source succeeds", penolong.Status)
	}
	if penolong.ResultSummary == nil || !strings.Contains(*penolong.ResultSummary, "tidak dibutuhkan") {
		t.Fatalf("skip reason = %v", penolong.ResultSummary)
	}
}

func TestWorkflowCanvasPositionsIntegration(t *testing.T) {
	h := setupOps(t)
	a := h.makeMockAgent(t, "pos-a-"+h.suffix)
	wf := h.makeWorkflow(t, "positions-"+h.suffix, []WorkflowStepInput{
		{StepKey: "satu", Name: "Satu", AgentID: a.ID, PromptTemplate: "satu", PosX: 120, PosY: 80},
		{StepKey: "dua", Name: "Dua", AgentID: a.ID, PromptTemplate: "dua", DependsOn: []string{"satu"}},
	}, false)
	if wf.Steps[0].PosX != 120 || wf.Steps[0].PosY != 80 {
		t.Fatalf("saved position = %v,%v", wf.Steps[0].PosX, wf.Steps[0].PosY)
	}
	versionBefore := wf.Version
	updated, err := h.ops.UpdateWorkflowStepPositions(h.ctx, h.wsID, wf.ID, []ports.WorkflowStepPosition{
		{StepKey: "satu", PosX: 300, PosY: 210},
		{StepKey: "dua", PosX: 620, PosY: 210},
	})
	if err != nil {
		t.Fatalf("update positions: %v", err)
	}
	if updated.Version != versionBefore {
		t.Fatalf("positions bumped version %d -> %d", versionBefore, updated.Version)
	}
	for _, st := range updated.Steps {
		if st.StepKey == "dua" && (st.PosX != 620 || st.PosY != 210) {
			t.Fatalf("dua position = %v,%v", st.PosX, st.PosY)
		}
	}
}
