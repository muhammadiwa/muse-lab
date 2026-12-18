package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Workflow MCP/adapter nodes execute one registered MCP tool directly
// from the workflow engine, through the same catalog policy ladder as
// agent tool calls: deny-by-default (unknown/disabled tool, disabled or
// archived server), argument schema validation, egress guard, redacted
// capped output, and a durable tool_invocations row linked to the run
// step. High/critical risk tools require a human approval first; the
// workflow engine parks the step on a real approvals row and only then
// calls ExecuteWorkflowMCPTool with approved=true.

// WorkflowMCPResolution is the catalog lookup result for one node target.
// Code is empty when the tool is executable; otherwise it is the honest
// failure code the step records (never a mock success).
type WorkflowMCPResolution struct {
	Server *domain.MCPServer
	Tool   *domain.MCPTool
	// Binding is the owning agent's tool policy for this node (M7). It is
	// set only when the agent's active version binds the tool enabled.
	Binding *domain.AgentToolBinding
	Code    string
	Message string
}

// ResolveWorkflowMCPToolForAgent resolves the catalog target AND the
// owning agent's tool policy: the node must name an agent whose active
// version binds this exact tool enabled. A tool the agent is not bound
// to (or bound disabled) is denied — workflow nodes never bypass the
// agent tool policy that agent runs obey.
func (u *RuntimeUseCase) ResolveWorkflowMCPToolForAgent(ctx context.Context, ws uuid.UUID, agentID *uuid.UUID, serverRef, toolName string) WorkflowMCPResolution {
	res := u.ResolveWorkflowMCPTool(ctx, ws, serverRef, toolName)
	if res.Code != "" {
		return res
	}
	if agentID == nil || *agentID == uuid.Nil {
		res.Code = "mcp_agent_required"
		res.Message = "Node MCP/adapter wajib memilih agent pemilik policy. Pilih agent yang tool-nya terikat dan aktif, lalu publish ulang."
		return res
	}
	agent, err := u.agents.Get(ctx, ws, *agentID)
	if err != nil || agent.ArchivedAt != nil || agent.ActiveVersionID == nil {
		res.Code = "mcp_agent_invalid"
		res.Message = "Agent pemilik policy node MCP tidak ditemukan, terarsip, atau belum punya versi aktif terpublish."
		return res
	}
	bindings, err := u.tools.ListVersionTools(ctx, ws, *agent.ActiveVersionID)
	if err != nil {
		res.Code = "mcp_resolve_failed"
		res.Message = "Gagal membaca policy tool agent: " + truncateProbeError(err)
		return res
	}
	for i := range bindings {
		if bindings[i].ToolID == res.Tool.ID {
			if !bindings[i].Enabled {
				res.Code = "tool_binding_disabled"
				res.Message = fmt.Sprintf("Tool %q terikat ke agent %q tetapi binding-nya dinonaktifkan. Aktifkan binding tool agent itu atau pilih agent lain.", res.Tool.ToolName, agent.Slug)
				return res
			}
			res.Binding = &bindings[i]
			return res
		}
	}
	res.Code = "tool_not_allowed_for_agent"
	res.Message = fmt.Sprintf("Tool %q tidak terikat ke agent %q, jadi node ini ditolak oleh policy tool agent. Ikatkan tool ke versi aktif agent atau pilih agent yang berhak.", res.Tool.ToolName, agent.Slug)
	return res
}

// ResolveWorkflowMCPTool finds the target server (by UUID or name) and
// tool for a workflow MCP/adapter node.
func (u *RuntimeUseCase) ResolveWorkflowMCPTool(ctx context.Context, ws uuid.UUID, serverRef, toolName string) WorkflowMCPResolution {
	serverRef = strings.TrimSpace(serverRef)
	toolName = strings.TrimSpace(toolName)
	if serverRef == "" || toolName == "" {
		return WorkflowMCPResolution{Code: "mcp_target_missing",
			Message: "Node MCP belum dikonfigurasi: server dan tool tujuan wajib diisi."}
	}
	var server *domain.MCPServer
	var err error
	if id, perr := uuid.Parse(serverRef); perr == nil {
		server, err = u.tools.GetMCPServer(ctx, ws, id)
	} else {
		server, err = u.tools.GetMCPServerByName(ctx, ws, serverRef)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return WorkflowMCPResolution{Code: "mcp_server_not_registered",
			Message: fmt.Sprintf("Server MCP %q belum terdaftar di workspace ini. Daftarkan dulu di halaman MCP, lalu jalankan ulang.", serverRef)}
	}
	if err != nil {
		return WorkflowMCPResolution{Code: "mcp_resolve_failed", Message: "Gagal membaca katalog MCP: " + truncateProbeError(err)}
	}
	if server.ArchivedAt != nil {
		return WorkflowMCPResolution{Server: server, Code: "tool_server_archived",
			Message: fmt.Sprintf("Server MCP %q sudah diarsipkan.", server.Name)}
	}
	if server.Status == domain.MCPServerDisabled {
		return WorkflowMCPResolution{Server: server, Code: "tool_server_disabled",
			Message: fmt.Sprintf("Server MCP %q sedang dinonaktifkan.", server.Name)}
	}
	tools, err := u.tools.ListMCPTools(ctx, ws, server.ID)
	if err != nil {
		return WorkflowMCPResolution{Server: server, Code: "mcp_resolve_failed", Message: "Gagal membaca katalog MCP: " + truncateProbeError(err)}
	}
	for i := range tools {
		if tools[i].ToolName == toolName {
			tool := &tools[i]
			if !tool.Enabled {
				return WorkflowMCPResolution{Server: server, Tool: tool, Code: "tool_disabled",
					Message: fmt.Sprintf("Tool %q di server %q belum diaktifkan di katalog MCP.", toolName, server.Name)}
			}
			return WorkflowMCPResolution{Server: server, Tool: tool}
		}
	}
	return WorkflowMCPResolution{Server: server, Code: "mcp_tool_not_registered",
		Message: fmt.Sprintf("Tool %q tidak ditemukan di server MCP %q. Jalankan discovery di halaman MCP atau perbaiki nama tool node.", toolName, server.Name)}
}

// WorkflowMCPNeedsApproval reports whether the resolved tool's risk
// level requires a human approval before execution.
func WorkflowMCPNeedsApproval(res WorkflowMCPResolution) bool {
	if res.Tool == nil {
		return false
	}
	if res.Tool.RiskLevel == domain.RiskHigh || res.Tool.RiskLevel == domain.RiskCritical {
		return true
	}
	// The owning agent's binding can be stricter (approval_mode=always),
	// never weaker than the catalog risk gate above.
	return res.Binding != nil && res.Binding.ApprovalMode.RequiresApproval(res.Tool.RiskLevel)
}

// ExecuteWorkflowMCPTool runs one workflow node tool call and records
// the invocation. It returns the redacted output on success, or a
// failure code + human message. approved must be true only after a
// human approved the parked step; high/critical tools refuse otherwise.
func (u *RuntimeUseCase) ExecuteWorkflowMCPTool(ctx context.Context, ws, runStepID uuid.UUID, agentID *uuid.UUID, serverRef, toolName string, arguments map[string]any, approved bool) (map[string]any, string, string) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	res := u.ResolveWorkflowMCPToolForAgent(ctx, ws, agentID, serverRef, toolName)
	traceID, _ := uuid.Parse(TraceIDFrom(ctx))
	inv := &domain.ToolInvocation{
		ID:                uuid.New(),
		WorkspaceID:       ws,
		ToolName:          strings.TrimSpace(toolName),
		ToolCallID:        "workflow:" + runStepID.String() + ":" + uuid.NewString(),
		Status:            domain.InvocationRunning,
		InputRedacted:     redactMap(arguments),
		TraceID:           traceID,
		WorkflowRunStepID: &runStepID,
	}
	if res.Tool != nil {
		inv.ToolID = &res.Tool.ID
	}
	if err := u.tools.CreateToolInvocation(ctx, inv); err != nil {
		return nil, "mcp_invocation_failed", "Gagal mencatat invocation tool: " + truncateProbeError(err)
	}
	started := time.Now()
	finish := func(status domain.ToolInvocationStatus, code string, violation bool, output map[string]any) {
		dur := time.Since(started).Milliseconds()
		var codePtr *string
		if code != "" {
			codePtr = &code
		}
		var violPtr *bool
		if violation {
			v := true
			violPtr = &v
		}
		u.logInvocationUpdateError(ctx, ws, inv.ID,
			u.tools.UpdateInvocation(ctx, ws, inv.ID, status, output, codePtr, violPtr, nil, &dur))
	}

	if res.Code != "" {
		finish(domain.InvocationDenied, res.Code, true, nil)
		return nil, res.Code, res.Message
	}
	if WorkflowMCPNeedsApproval(res) && !approved {
		finish(domain.InvocationDenied, "approval_required", false, nil)
		return nil, "approval_required",
			fmt.Sprintf("Tool %q berisiko %s dan butuh persetujuan manusia sebelum dijalankan.", res.Tool.ToolName, res.Tool.RiskLevel)
	}
	if fieldErrs := ValidateToolArguments(arguments, res.Tool.InputSchema); len(fieldErrs) > 0 {
		finish(domain.InvocationDenied, "schema_invalid", false, nil)
		msgs := make([]string, 0, len(fieldErrs))
		for _, fe := range fieldErrs {
			msgs = append(msgs, fe.Field+": "+fe.Message)
		}
		return nil, "schema_invalid", "Argumen node tidak sesuai skema tool: " + strings.Join(msgs, "; ")
	}
	if lim := bindingLimitInt(res.Binding, "max_input_bytes"); lim > 0 {
		if encoded, merr := json.Marshal(arguments); merr == nil && len(encoded) > lim {
			finish(domain.InvocationDenied, "input_too_large", true, nil)
			return nil, "input_too_large", fmt.Sprintf("Argumen node %d byte melewati limit binding agent max_input_bytes=%d.", len(encoded), lim)
		}
	}
	allowPrivate := false
	if v, ok := res.Server.EgressPolicy["allow_local"].(bool); ok && v {
		allowPrivate = true
	}
	if res.Binding != nil {
		if v, ok := res.Binding.Limits["allow_private_targets"].(bool); ok && v {
			allowPrivate = true
		}
	}
	if egressBlockedForServer(res.Server, allowPrivate, arguments) {
		finish(domain.InvocationDenied, "egress_blocked", true, nil)
		return nil, "egress_blocked", "Target argumen diblokir egress policy server MCP."
	}

	handler := u.toolHandlerFor(res.Tool.ToolName)
	if handler == nil && u.mcpClient == nil {
		finish(domain.InvocationFailed, "handler_unavailable", false, nil)
		return nil, "handler_unavailable", "Klien MCP tidak tersedia di server ini."
	}
	var out map[string]any
	var err error
	if handler != nil {
		timeout := 30 * time.Second
		if res.Server.TimeoutMs > 0 {
			timeout = time.Duration(res.Server.TimeoutMs) * time.Millisecond
		}
		if lim := bindingLimitInt(res.Binding, "timeout_ms"); lim > 0 {
			timeout = time.Duration(lim) * time.Millisecond
		}
		execCtx, cancel := context.WithTimeout(ctx, timeout)
		out, err = handler.ExecuteTool(execCtx, ports.ToolExecutionRequest{
			ToolName: res.Tool.ToolName, ServerKey: res.Server.Name, Arguments: arguments,
		})
		cancel()
	} else {
		out, err = u.executeViaMCPClient(ctx, ws, inv, ports.ToolCallRequest{
			Name: res.Tool.ToolName, ServerKey: res.Server.Name, Arguments: arguments,
		}, bindingLimitInt(res.Binding, "timeout_ms"))
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ports.ErrMCPTimeout) {
			finish(domain.InvocationTimedOut, "tool_timeout", false, nil)
			return nil, "tool_timeout", "Tool MCP melewati batas waktu: " + truncateProbeError(err)
		}
		code := "tool_error"
		status := domain.InvocationFailed
		violation := false
		if strings.Contains(err.Error(), "egress_blocked") {
			code = "egress_blocked"
			status = domain.InvocationDenied
			violation = true
		}
		finish(status, code, violation, nil)
		return nil, code, "Panggilan tool MCP gagal: " + truncateProbeError(err)
	}
	if len(res.Tool.OutputSchema) > 0 {
		if ferrs := ValidateToolArguments(out, res.Tool.OutputSchema); len(ferrs) > 0 {
			finish(domain.InvocationFailed, "output_invalid", false, nil)
			return nil, "output_invalid", "Output tool tidak sesuai output_schema katalog."
		}
	}
	maxOutput := defaultMaxToolOutputBytes
	if lim := bindingLimitInt(res.Binding, "max_output"); lim > 0 {
		maxOutput = lim
	}
	redacted := capToolOutput(redactMap(out), maxOutput)
	finish(domain.InvocationSucceeded, "", false, redacted)
	return redacted, "", ""
}

// workflowMCPResultText renders a tool output as the step result text
// that {{step.<key>.result}} templates consume.
func workflowMCPResultText(output map[string]any) string {
	if output == nil {
		return "{}"
	}
	raw, err := json.Marshal(output)
	if err != nil {
		return fmt.Sprintf("%v", output)
	}
	return string(raw)
}
