package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// approvalTTL is how long a pending approval stays decidable (S501).
const approvalTTL = 24 * time.Hour

// defaultMaxToolCallsPerRun caps total tool calls per run when the
// version tool policy does not set max_tool_calls (S503 explosion limit).
const defaultMaxToolCallsPerRun = 10

// defaultMaxToolOutputBytes caps stored tool output when a binding does
// not set limits.max_output.
const defaultMaxToolOutputBytes = 64 * 1024

// RegisterToolHandler registers the in-process handler for a catalog tool
// name. Production execution goes through the MCP client executor; a
// registered handler (tests) takes precedence when present.
func (u *RuntimeUseCase) RegisterToolHandler(toolName string, handler ports.ToolHandler) {
	u.toolMu.Lock()
	defer u.toolMu.Unlock()
	if u.toolHandlers == nil {
		u.toolHandlers = make(map[string]ports.ToolHandler)
	}
	u.toolHandlers[toolName] = handler
}

func (u *RuntimeUseCase) toolHandlerFor(toolName string) ports.ToolHandler {
	u.toolMu.RLock()
	defer u.toolMu.RUnlock()
	return u.toolHandlers[toolName]
}

type toolResolution struct {
	park            bool
	failInternal    bool
	alreadyResolved bool
	payload         map[string]any
}

func toolResultPayload(inv *domain.ToolInvocation, status, errorCode string, result map[string]any) map[string]any {
	payload := map[string]any{
		"kind":         "tool_result",
		"tool_call_id": inv.ToolCallID,
		"tool":         inv.ToolName,
		"status":       status,
	}
	if errorCode != "" {
		payload["error_code"] = errorCode
	}
	if result != nil {
		payload["result"] = result
	}
	return payload
}

// handleToolCall applies the S502/S503 policy ladder to one model tool
// call and records the durable invocation. Deny-by-default: unknown or
// disabled tools, missing bindings, explosion limits, and private egress
// targets are denied (and recorded as violations) before any handler runs.
func (u *RuntimeUseCase) handleToolCall(ctx context.Context, run *domain.TaskRun, version *domain.AgentVersion, tc ports.ToolCallRequest) toolResolution {
	ws := run.WorkspaceID
	callID := tc.ID
	if callID == "" {
		// Providers must supply stable IDs for idempotent resume; without
		// one, each encounter is treated as a fresh call.
		callID = uuid.NewString()
	}
	failInternal := toolResolution{failInternal: true}

	if tc.ID != "" {
		if existing, gerr := u.tools.GetInvocationByToolCall(ctx, ws, run.ID, callID); gerr == nil && existing != nil {
			switch existing.Status {
			case domain.InvocationSucceeded, domain.InvocationFailed,
				domain.InvocationDenied, domain.InvocationTimedOut, domain.InvocationRunning:
				return toolResolution{alreadyResolved: true}
			case domain.InvocationApproved:
				if existing.ToolName == "muse.approval" {
					// The sentinel decision was already pushed when
					// the EP-05 approval was decided; the synthetic
					// tool itself has no handler to run.
					return toolResolution{payload: toolResultPayload(existing, "succeeded", "", map[string]any{"decided": true})}
				}
				// Approval was granted against the catalog state at
				// park time. Re-run the policy ladder against the
				// current state before executing anything.
				if denyCode, violation, failed := u.revalidateApprovedInvocation(ctx, ws, version, existing, tc); failed {
					return failInternal
				} else if denyCode != "" {
					code := denyCode
					_ = u.tools.UpdateInvocation(ctx, ws, existing.ID, domain.InvocationDenied, nil, &code, &violation, nil, nil)
					return toolResolution{payload: toolResultPayload(existing, "denied", denyCode, nil)}
				}
				return u.executeInvocation(ctx, run, version, existing, tc)
			case domain.InvocationPending:
				return toolResolution{park: true}
			}
		} else if gerr != nil && !errors.Is(gerr, domain.ErrNotFound) {
			return failInternal
		}
	}

	if tc.Name == "muse.approval" {
		return u.handleMuseApprovalCall(ctx, run, tc, callID)
	}

	tool, server, rerr := u.resolveTool(ctx, ws, version.ID, tc)
	if rerr != nil {
		return failInternal
	}

	inv := &domain.ToolInvocation{
		ID:            uuid.New(),
		WorkspaceID:   ws,
		RunID:         &run.ID,
		AgentID:       &run.AgentID,
		ToolName:      tc.Name,
		ToolCallID:    callID,
		Status:        domain.InvocationPending,
		InputRedacted: redactMap(tc.Arguments),
		TraceID:       run.TraceID,
	}
	deny := func(code string, violation bool) toolResolution {
		inv.Status = domain.InvocationDenied
		inv.ErrorCode = &code
		inv.Violation = violation
		if tool != nil {
			inv.ToolID = &tool.ID
		}
		if cerr := u.tools.CreateToolInvocation(ctx, inv); cerr != nil {
			return failInternal
		}
		return toolResolution{payload: toolResultPayload(inv, "denied", code, nil)}
	}

	if tool == nil {
		return deny("tool_unknown", true)
	}
	inv.ToolID = &tool.ID
	if !tool.Enabled {
		return deny("tool_disabled", true)
	}
	if server != nil && server.ArchivedAt != nil {
		return deny("tool_server_archived", true)
	}
	if server != nil && server.Status == domain.MCPServerDisabled {
		return deny("tool_server_disabled", true)
	}

	bindings, berr := u.tools.ListVersionTools(ctx, ws, version.ID)
	if berr != nil {
		return failInternal
	}
	var binding *domain.AgentToolBinding
	for i := range bindings {
		if bindings[i].ToolID == tool.ID {
			binding = &bindings[i]
			break
		}
	}
	if binding == nil || !binding.Enabled {
		return deny("no_binding", true)
	}

	if fieldErrs := ValidateToolArguments(tc.Arguments, tool.InputSchema); len(fieldErrs) > 0 {
		return deny("schema_invalid", false)
	}

	runLimit := policyInt(version.ToolPolicy, "max_tool_calls", defaultMaxToolCallsPerRun)
	if runLimit > 0 {
		if cnt, cerr := u.tools.CountInvocationsForRun(ctx, ws, run.ID); cerr != nil {
			return failInternal
		} else if cnt >= runLimit {
			return deny("explosion_limit", true)
		}
	}
	if lim := policyInt(binding.Limits, "max_calls", 0); lim > 0 {
		if cnt, cerr := u.tools.CountInvocationsForRunTool(ctx, ws, run.ID, tool.ID); cerr != nil {
			return failInternal
		} else if cnt >= lim {
			return deny("explosion_limit", true)
		}
	}

	allowPrivate := false
	if server != nil {
		if v, ok := server.EgressPolicy["allow_local"].(bool); ok && v {
			allowPrivate = true
		}
	}
	if v, ok := binding.Limits["allow_private_targets"].(bool); ok && v {
		allowPrivate = true
	}
	if egressBlockedForServer(server, allowPrivate, tc.Arguments) {
		return deny("egress_blocked", true)
	}

	if cerr := u.tools.CreateToolInvocation(ctx, inv); cerr != nil {
		return failInternal
	}

	if binding.ApprovalMode.RequiresApproval(tool.RiskLevel) {
		expiresAt := time.Now().Add(approvalTTL)
		appr := &domain.Approval{
			ID:                 uuid.New(),
			WorkspaceID:        ws,
			ResourceType:       domain.ApprovalResourceToolInvocation,
			ResourceID:         inv.ID,
			RequestedByAgentID: &run.AgentID,
			ActionSummary:      fmt.Sprintf("Persetujuan tool %s oleh agen %s", tool.ToolName, version.PersonaName),
			RiskLevel:          tool.RiskLevel,
			Status:             domain.ApprovalPending,
			ExpiresAt:          &expiresAt,
		}
		if cerr := u.approvals.CreateApproval(ctx, appr); cerr != nil {
			return failInternal
		}
		_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationPending, nil, nil, nil, &appr.ID, nil)
		return toolResolution{park: true}
	}

	return u.executeInvocation(ctx, run, version, inv, tc)
}

// handleMuseApprovalCall creates the durable invocation + EP-05
// approval for a verified Muse VM approval (S704) and parks the run.
// The synthetic tool_call_id embeds the sentinel approval ID so
// re-encounters during resume replay are idempotent.
func (u *RuntimeUseCase) handleMuseApprovalCall(ctx context.Context, run *domain.TaskRun, tc ports.ToolCallRequest, callID string) toolResolution {
	ws := run.WorkspaceID
	sentinelID := strings.TrimPrefix(callID, "muse-appr:")
	summary, _ := tc.Arguments["summary"].(string)
	if strings.TrimSpace(summary) == "" {
		summary = "Persetujuan dari Muse VM"
	}
	inv := &domain.ToolInvocation{
		ID:            uuid.New(),
		WorkspaceID:   ws,
		RunID:         &run.ID,
		AgentID:       &run.AgentID,
		ToolName:      "muse.approval",
		ToolCallID:    callID,
		Status:        domain.InvocationPending,
		InputRedacted: redactMap(map[string]any{"approval_id": sentinelID, "summary": summary}),
		TraceID:       run.TraceID,
	}
	if cerr := u.tools.CreateToolInvocation(ctx, inv); cerr != nil {
		if existing, gerr := u.tools.GetInvocationByToolCall(ctx, ws, run.ID, callID); gerr == nil && existing != nil {
			if existing.Status == domain.InvocationPending {
				return toolResolution{park: true}
			}
			return toolResolution{alreadyResolved: true}
		}
		return toolResolution{failInternal: true}
	}
	expiresAt := time.Now().Add(approvalTTL)
	appr := &domain.Approval{
		ID:                 uuid.New(),
		WorkspaceID:        ws,
		ResourceType:       domain.ApprovalResourceToolInvocation,
		ResourceID:         inv.ID,
		RequestedByAgentID: &run.AgentID,
		ActionSummary:      fmt.Sprintf("Persetujuan Muse: %s", summary),
		RiskLevel:          domain.RiskHigh,
		Status:             domain.ApprovalPending,
		ExpiresAt:          &expiresAt,
	}
	if cerr := u.approvals.CreateApproval(ctx, appr); cerr != nil {
		return toolResolution{failInternal: true}
	}
	_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationPending, nil, nil, nil, &appr.ID, nil)
	return toolResolution{park: true}
}

// resolveTool finds the catalog tool (and its server) for one call. A
// server-scoped call resolves by server name. An unscoped call resolves
// through the version's bindings first (the allowlist is per-version):
// exactly one bound tool with that name wins; otherwise it must match
// exactly one catalog server, else it is unknown/ambiguous and denied.
func (u *RuntimeUseCase) resolveTool(ctx context.Context, ws, versionID uuid.UUID, tc ports.ToolCallRequest) (*domain.MCPTool, *domain.MCPServer, error) {
	if tc.ServerKey != "" {
		server, err := u.tools.GetMCPServerByName(ctx, ws, tc.ServerKey)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		matches, err := u.tools.ListMCPToolsByName(ctx, ws, tc.Name)
		if err != nil {
			return nil, nil, err
		}
		for i := range matches {
			if matches[i].ServerID == server.ID {
				return &matches[i], server, nil
			}
		}
		return nil, nil, nil
	}
	if bindings, berr := u.tools.ListVersionTools(ctx, ws, versionID); berr == nil {
		bound := make(map[uuid.UUID]bool, len(bindings))
		for _, b := range bindings {
			bound[b.ToolID] = true
		}
		matches, merr := u.tools.ListMCPToolsByName(ctx, ws, tc.Name)
		if merr != nil {
			return nil, nil, merr
		}
		var only *domain.MCPTool
		count := 0
		for i := range matches {
			if bound[matches[i].ID] {
				only = &matches[i]
				count++
			}
		}
		if count == 1 && only != nil {
			server, serr := u.tools.GetMCPServer(ctx, ws, only.ServerID)
			if serr != nil && !errors.Is(serr, domain.ErrNotFound) {
				return nil, nil, serr
			}
			return only, server, nil
		}
	}
	matches, err := u.tools.ListMCPToolsByName(ctx, ws, tc.Name)
	if err != nil {
		return nil, nil, err
	}
	if len(matches) != 1 {
		return nil, nil, nil
	}
	tool := matches[0]
	server, err := u.tools.GetMCPServer(ctx, ws, tool.ServerID)
	if errors.Is(err, domain.ErrNotFound) {
		return &tool, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &tool, server, nil
}

// revalidateApprovedInvocation re-checks the policy ladder for an
// approved invocation against the current catalog state. It returns a
// deny code (empty to proceed), whether the denial is a policy
// violation, and whether the revalidation itself failed internally.
func (u *RuntimeUseCase) revalidateApprovedInvocation(ctx context.Context, ws uuid.UUID, version *domain.AgentVersion, inv *domain.ToolInvocation, tc ports.ToolCallRequest) (string, bool, bool) {
	if inv.ToolID == nil {
		return "tool_unknown", true, false
	}
	tool, err := u.tools.GetMCPTool(ctx, ws, *inv.ToolID)
	if errors.Is(err, domain.ErrNotFound) {
		return "tool_unknown", true, false
	}
	if err != nil {
		return "", false, true
	}
	if !tool.Enabled {
		return "tool_disabled", true, false
	}
	server, serr := u.tools.GetMCPServer(ctx, ws, tool.ServerID)
	if serr != nil && !errors.Is(serr, domain.ErrNotFound) {
		return "", false, true
	}
	if server != nil && server.ArchivedAt != nil {
		return "tool_server_archived", true, false
	}
	if server != nil && server.Status == domain.MCPServerDisabled {
		return "tool_server_disabled", true, false
	}
	bindings, berr := u.tools.ListVersionTools(ctx, ws, version.ID)
	if berr != nil {
		return "", false, true
	}
	var binding *domain.AgentToolBinding
	for i := range bindings {
		if bindings[i].ToolID == tool.ID {
			binding = &bindings[i]
			break
		}
	}
	if binding == nil || !binding.Enabled {
		return "no_binding", true, false
	}
	if ferrs := ValidateToolArguments(tc.Arguments, tool.InputSchema); len(ferrs) > 0 {
		return "schema_invalid", false, false
	}
	allowPrivate := false
	if server != nil {
		if v, ok := server.EgressPolicy["allow_local"].(bool); ok && v {
			allowPrivate = true
		}
	}
	if v, ok := binding.Limits["allow_private_targets"].(bool); ok && v {
		allowPrivate = true
	}
	if egressBlockedForServer(server, allowPrivate, tc.Arguments) {
		return "egress_blocked", true, false
	}
	return "", false, false
}

// executeInvocation runs the registered handler for an approved or
// never-gated invocation and records the outcome. Output is redacted and
// size-capped before storage; tool output is untrusted content.
func (u *RuntimeUseCase) executeInvocation(ctx context.Context, run *domain.TaskRun, version *domain.AgentVersion, inv *domain.ToolInvocation, tc ports.ToolCallRequest) toolResolution {
	ws := run.WorkspaceID
	started := time.Now()
	duration := func() *int64 {
		ms := time.Since(started).Milliseconds()
		return &ms
	}
	handler := u.toolHandlerFor(inv.ToolName)
	if handler == nil && u.mcpClient == nil {
		code := "handler_unavailable"
		_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationFailed, nil, &code, nil, nil, duration())
		return toolResolution{payload: toolResultPayload(inv, "failed", code, nil)}
	}
	_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationRunning, nil, nil, nil, nil, nil)
	// Load the catalog tool/server once for execution timeout and
	// output validation.
	var catTool *domain.MCPTool
	var catServer *domain.MCPServer
	if inv.ToolID != nil {
		if t, terr := u.tools.GetMCPTool(ctx, ws, *inv.ToolID); terr == nil {
			catTool = t
			if s, serr := u.tools.GetMCPServer(ctx, ws, t.ServerID); serr == nil {
				catServer = s
			}
		}
	}
	var out map[string]any
	var err error
	if handler != nil {
		execTimeout := 30 * time.Second
		if catServer != nil && catServer.TimeoutMs > 0 {
			execTimeout = time.Duration(catServer.TimeoutMs) * time.Millisecond
		}
		execCtx, cancel := context.WithTimeout(ctx, execTimeout)
		out, err = handler.ExecuteTool(execCtx, ports.ToolExecutionRequest{
			ToolName:  inv.ToolName,
			ServerKey: tc.ServerKey,
			Arguments: tc.Arguments,
		})
		cancel()
	} else {
		out, err = u.executeViaMCPClient(ctx, ws, inv, tc)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ports.ErrMCPTimeout) {
			code := "tool_timeout"
			_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationTimedOut, nil, &code, nil, nil, duration())
			return toolResolution{payload: toolResultPayload(inv, "timed_out", code, nil)}
		}
		code := "tool_error"
		if strings.Contains(err.Error(), "egress_blocked") {
			code = "egress_blocked"
		}
		_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationFailed, nil, &code, nil, nil, duration())
		return toolResolution{payload: toolResultPayload(inv, "failed", code, nil)}
	}
	if catTool != nil && len(catTool.OutputSchema) > 0 {
		if ferrs := ValidateToolArguments(out, catTool.OutputSchema); len(ferrs) > 0 {
			code := "output_invalid"
			_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationFailed, nil, &code, nil, nil, duration())
			return toolResolution{payload: toolResultPayload(inv, "failed", code, nil)}
		}
	}
	maxOutput := defaultMaxToolOutputBytes
	if bindings, berr := u.tools.ListVersionTools(ctx, ws, version.ID); berr == nil {
		for _, b := range bindings {
			if inv.ToolID != nil && b.ToolID == *inv.ToolID {
				if lim := policyInt(b.Limits, "max_output", 0); lim > 0 {
					maxOutput = lim
				}
			}
		}
	}
	redacted := capToolOutput(redactMap(out), maxOutput)
	_ = u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationSucceeded, redacted, nil, nil, nil, duration())
	return toolResolution{payload: toolResultPayload(inv, "succeeded", "", redacted)}
}

// --- Redaction and output caps ---

var secretKeyMarkers = []string{
	"password", "passwd", "secret", "token", "cookie",
	"api_key", "apikey", "authorization", "credential",
}

func redactMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := redactValue(m).(map[string]any)
	return v
}

func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			lower := strings.ToLower(k)
			secret := false
			for _, marker := range secretKeyMarkers {
				if strings.Contains(lower, marker) {
					secret = true
					break
				}
			}
			if secret {
				out[k] = "[redacted]"
			} else {
				out[k] = redactValue(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = redactValue(val)
		}
		return out
	default:
		return v
	}
}

func capToolOutput(m map[string]any, maxBytes int) map[string]any {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil || len(b) <= maxBytes {
		return m
	}
	runes := []rune(string(b))
	preview := runes
	if len(preview) > 4096 {
		preview = preview[:4096]
	}
	return map[string]any{"_truncated": true, "preview": string(preview)}
}

// --- Egress guard (S503) ---

var urlArgumentKeys = []string{"url", "target_url", "endpoint", "href", "uri", "callback_url"}

func blockedEgressTarget(arguments map[string]any, allowPrivate bool) bool {
	for _, raw := range extractURLs(arguments) {
		if isBlockedTarget(raw, allowPrivate) {
			return true
		}
	}
	return false
}

func extractURLs(arguments map[string]any) []string {
	var out []string
	extractURLsFromValue(arguments, &out)
	return out
}

// extractURLsFromValue walks nested objects and arrays so URL-valued
// arguments cannot hide below the top level.
func extractURLsFromValue(v any, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		for key, val := range t {
			lower := strings.ToLower(key)
			matched := false
			for _, candidate := range urlArgumentKeys {
				if lower == candidate {
					matched = true
					break
				}
			}
			if matched {
				if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
					*out = append(*out, s)
					continue
				}
			}
			extractURLsFromValue(val, out)
		}
	case []any:
		for _, item := range t {
			extractURLsFromValue(item, out)
		}
	}
}

// allowedHostsOf reads the egress_policy.allowed_hosts allowlist:
// exact hosts, plus leading-dot suffix entries (".example.com").
func allowedHostsOf(server *domain.MCPServer) []string {
	if server == nil {
		return nil
	}
	raw, ok := server.EgressPolicy["allowed_hosts"].([]any)
	if !ok {
		if list, ok := server.EgressPolicy["allowed_hosts"].([]string); ok {
			return list
		}
		return nil
	}
	var out []string
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.ToLower(strings.TrimSpace(s)))
		}
	}
	return out
}

func hostAllowedByList(host string, allowed []string) bool {
	h := strings.ToLower(host)
	if portHost, _, err := net.SplitHostPort(h); err == nil {
		h = portHost
	}
	for _, entry := range allowed {
		e := entry
		if portHost, _, err := net.SplitHostPort(e); err == nil {
			e = portHost
		}
		if strings.HasPrefix(e, ".") {
			if strings.HasSuffix(h, e) {
				return true
			}
			continue
		}
		if h == e {
			return true
		}
	}
	return false
}

// egressBlockedForServer applies the private-target guard plus the
// server's allowed_hosts allowlist when one is configured. A listed
// host must still pass the private-target guard unless allowPrivate
// is set.
func egressBlockedForServer(server *domain.MCPServer, allowPrivate bool, arguments map[string]any) bool {
	allowed := allowedHostsOf(server)
	for _, raw := range extractURLs(arguments) {
		if len(allowed) > 0 {
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() == "" {
				return true
			}
			if !hostAllowedByList(u.Hostname(), allowed) {
				return true
			}
		}
		if isBlockedTarget(raw, allowPrivate) {
			return true
		}
	}
	return false
}

func isBlockedTarget(raw string, allowPrivate bool) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	host := u.Hostname()
	if host == "" {
		return true
	}
	if allowPrivate {
		return false
	}
	if isInternalHostname(host) {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPrivateIP(ip)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return true // fail closed on unresolvable targets
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return true
		}
	}
	return false
}

func isInternalHostname(host string) bool {
	h := strings.ToLower(host)
	if h == "localhost" || h == "metadata" || h == "metadata.google.internal" {
		return true
	}
	if strings.HasSuffix(h, ".localhost") {
		return true
	}
	// Single-label names are intranet hosts, never public egress targets.
	return !strings.Contains(h, ".")
}

func isPrivateIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() {
		return true
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	// Cloud metadata addresses beyond link-local (e.g. Alibaba 100.100.100.200
	// sits in CGNAT space IsPrivate may not cover on older Go versions).
	return ip.String() == "100.100.100.200"
}

func policyBool(policy map[string]any, key string) bool {
	v, _ := policy[key].(bool)
	return v
}

func policyRisk(policy map[string]any, key string) domain.RiskLevel {
	if s, ok := policy[key].(string); ok {
		if r := domain.RiskLevel(strings.ToLower(strings.TrimSpace(s))); r.IsValid() {
			return r
		}
	}
	return domain.RiskMedium
}
