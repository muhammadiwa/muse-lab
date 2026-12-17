package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// handleAnalyticsSummary serves GET /analytics/summary?days=30 — live
// workspace usage aggregates (accounts/quota, agents, runs, workflows,
// MCP invocations, approvals) for the Analytics page.
func (s *Server) handleAnalyticsSummary(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		days = n
	}
	sum, err := s.ops.AnalyticsSummary(r.Context(), ws, days)
	if err != nil {
		writeError(w, r, err)
		return
	}
	daily := make([]map[string]any, 0, len(sum.DailyRuns))
	for _, d := range sum.DailyRuns {
		daily = append(daily, map[string]any{
			"day": d.Day, "succeeded": d.Succeeded, "failed": d.Failed, "other": d.Other,
		})
	}
	agentRuns := make([]map[string]any, 0, len(sum.AgentRuns))
	for _, a := range sum.AgentRuns {
		agentRuns = append(agentRuns, map[string]any{
			"agent_id": a.AgentID, "agent_name": a.AgentName, "total": a.Total,
			"succeeded": a.Succeeded, "failed": a.Failed,
		})
	}
	accounts := make([]map[string]any, 0, len(sum.AccountRows))
	for _, a := range sum.AccountRows {
		accounts = append(accounts, map[string]any{
			"account_id": a.AccountID, "label": a.Label, "provider_key": a.ProviderKey,
			"status": a.Status, "quota_percent": a.QuotaPercent,
			"health_checked_at": a.HealthChecked, "bound_agents": a.BoundAgentCnt,
		})
	}
	tools := make([]map[string]any, 0, len(sum.TopTools))
	for _, t := range sum.TopTools {
		tools = append(tools, map[string]any{
			"tool_name": t.ToolName, "total": t.Total, "succeeded": t.Succeeded,
			"failed": t.Failed, "denied": t.Denied,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"days":         sum.Days,
		"since":        sum.Since.Format(time.RFC3339),
		"generated_at": sum.Generated.Format(time.RFC3339),
		"accounts": map[string]any{
			"total": sum.AccountsTotal, "by_status": sum.AccountsByStatus,
			"avg_quota_percent": sum.AvgQuotaPercent, "near_limit": sum.AccountsNearLimit,
			"rows": accounts,
		},
		"agents": map[string]any{"total": sum.AgentsTotal, "by_status": sum.AgentsByStatus},
		"runs": map[string]any{
			"tasks_total": sum.TasksTotal, "total": sum.RunsTotal, "by_status": sum.RunsByStatus,
			"success_rate_percent": sum.RunSuccessRate, "avg_duration_seconds": sum.AvgRunDurationSecs,
			"daily": daily, "by_agent": agentRuns,
		},
		"workflows": map[string]any{
			"total": sum.WorkflowsTotal, "published": sum.WorkflowsPublished,
			"runs_by_status": sum.WorkflowRunsByStat,
		},
		"mcp": map[string]any{
			"servers_total": sum.MCPServersTotal, "servers_by_status": sum.MCPServersByStatus,
			"invocations_total": sum.InvocationsTotal, "invocations_by_status": sum.InvocationsByStat,
			"violations": sum.InvocationViolates, "top_tools": tools,
		},
		"approvals": map[string]any{
			"pending": sum.ApprovalsPending, "by_status": sum.ApprovalsByStatus,
		},
		"rooms": map[string]any{"total": sum.RoomsTotal, "messages": sum.MessagesInWindow},
	})
}
