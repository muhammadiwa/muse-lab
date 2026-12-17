package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	sum, err := s.dashboard.Summary(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type presenceResponse struct {
		ID           string  `json:"id"`
		Name         string  `json:"name"`
		Role         *string `json:"role,omitempty"`
		Description  *string `json:"description,omitempty"`
		Persona      string  `json:"persona"`
		Status       string  `json:"status"`
		AccountLabel *string `json:"account_label,omitempty"`
	}
	presence := make([]presenceResponse, 0, len(sum.Presence))
	for _, p := range sum.Presence {
		presence = append(presence, presenceResponse{
			ID: p.Agent.ID.String(), Name: p.Agent.DisplayName, Role: p.Agent.RoleKey,
			Description: p.Agent.Description, Persona: p.PersonaName, Status: string(p.Status), AccountLabel: p.AccountLabel,
		})
	}
	accounts := make([]accountResponse, 0, len(sum.Accounts))
	for i := range sum.Accounts {
		accounts = append(accounts, toAccountResponse(&sum.Accounts[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts": map[string]any{
			"active_agents":      sum.Counts.ActiveAgents,
			"total_agents":       sum.Counts.TotalAgents,
			"connected_accounts": sum.Counts.ConnectedAccounts,
			"healthy_accounts":   sum.Counts.HealthyAccounts,
		},
		"presence": presence,
		"accounts": accounts,
	})
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	limit := 20
	if q := r.URL.Query().Get("limit"); q != "" {
		if n, err := strconv.Atoi(q); err == nil {
			limit = n
		}
	}
	rows, err := s.dashboard.Activity(r.Context(), ws, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type activityItem struct {
		Action       string `json:"action"`
		ResourceType string `json:"resource_type"`
		ResourceID   string `json:"resource_id"`
		Result       string `json:"result"`
		CreatedAt    string `json:"created_at"`
	}
	out := make([]activityItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, activityItem{
			Action: row.Action, ResourceType: row.ResourceType, ResourceID: row.ResourceID,
			Result: row.Result, CreatedAt: row.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": out})
}

// handleAudit serves the paged, filterable audit log behind the Logs &
// Audit page: ?action= (exact, or prefix when it ends with a dot),
// ?resource_type=, ?result=, plus the shared ?page/?per_page contract.
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.dashboard.AuditPaged(r.Context(), ws, ports.AuditFilter{
		Action:       queryPtr(r, "action"),
		ResourceType: queryPtr(r, "resource_type"),
		Result:       queryPtr(r, "result"),
	}, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type auditItem struct {
		ID           int64     `json:"id"`
		ActorType    string    `json:"actor_type"`
		ActorID      string    `json:"actor_id"`
		Action       string    `json:"action"`
		ResourceType string    `json:"resource_type"`
		ResourceID   string    `json:"resource_id"`
		Result       string    `json:"result"`
		CreatedAt    time.Time `json:"created_at"`
	}
	out := make([]auditItem, 0, len(res.Items))
	for _, row := range res.Items {
		out = append(out, auditItem{
			ID: row.ID, ActorType: row.ActorType, ActorID: row.ActorID,
			Action: row.Action, ResourceType: row.ResourceType, ResourceID: row.ResourceID,
			Result: row.Result, CreatedAt: row.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out, "pagination": toPaginationResponse(res.Meta)})
}
