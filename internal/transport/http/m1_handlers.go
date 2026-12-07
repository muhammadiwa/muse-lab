package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// workspaceFromRequest resolves the tenant from X-Workspace-ID and verifies
// membership. Returns ErrForbidden when the user is not an active member.
func (s *Server) workspaceFromRequest(r *http.Request) (uuid.UUID, error) {
	uid, ok := UserID(r.Context())
	if !ok {
		return uuid.Nil, errUnauthenticated()
	}
	raw := r.Header.Get("X-Workspace-ID")
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, domain.ErrInvalidInput
	}
	if _, err := s.workspace.GetWorkspace(r.Context(), uid, id); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// --- Accounts ---

type connectAccountRequest struct {
	ProviderKey string `json:"provider_key"`
	Label       string `json:"label"`
	Credential  string `json:"credential"`
}

type accountResponse struct {
	ID               string         `json:"id"`
	ProviderKey      string         `json:"provider_key"`
	Label            string         `json:"label"`
	DisplayIdentity  *string        `json:"display_identity,omitempty"`
	ConnectionStatus string         `json:"connection_status"`
	HealthCheckedAt  *string        `json:"health_checked_at,omitempty"`
	Quota            map[string]any `json:"quota,omitempty"`
	LastError        *string        `json:"last_error,omitempty"`
}

func toAccountResponse(a *domain.MuseAccount) accountResponse {
	resp := accountResponse{
		ID:               a.ID.String(),
		ProviderKey:      a.ProviderKey,
		Label:            a.Label,
		DisplayIdentity:  a.DisplayIdentity,
		ConnectionStatus: string(a.ConnectionStatus),
		Quota:            a.QuotaSnapshot,
		LastError:        a.LastErrorCode,
	}
	if a.HealthCheckedAt != nil {
		v := a.HealthCheckedAt.UTC().Format("2006-01-02T15:04:05Z")
		resp.HealthCheckedAt = &v
	}
	return resp
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list, err := s.accounts.List(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]accountResponse, 0, len(list))
	for i := range list {
		out = append(out, toAccountResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

func (s *Server) handleConnectAccount(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req connectAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	acc, err := s.accounts.Connect(r.Context(), application.ConnectAccountInput{
		WorkspaceID: ws,
		UserID:      uid,
		ProviderKey: req.ProviderKey,
		Label:       req.Label,
		Credential:  req.Credential,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAccountResponse(acc))
}

func (s *Server) accountFromURL(w http.ResponseWriter, r *http.Request) (*domain.MuseAccount, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "accountId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return nil, uuid.Nil, false
	}
	acc, err := s.accounts.Get(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return nil, uuid.Nil, false
	}
	return acc, ws, true
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	acc, _, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAccountResponse(acc))
}

func (s *Server) handleAccountHealthCheck(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	updated, err := s.accounts.HealthCheck(r.Context(), ws, acc.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAccountResponse(updated))
}

func (s *Server) handleAccountDisable(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.accounts.Disable(r.Context(), ws, uid, acc.ID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

// --- Agents ---

type createAgentRequest struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	RoleKey     string `json:"role_key"`
}

type agentResponse struct {
	ID            string  `json:"id"`
	Slug          string  `json:"slug"`
	DisplayName   string  `json:"display_name"`
	Description   *string `json:"description,omitempty"`
	RoleKey       *string `json:"role_key,omitempty"`
	Status        string  `json:"status"`
	ActiveVersion *string `json:"active_version_id,omitempty"`
}

func toAgentResponse(a *domain.Agent) agentResponse {
	resp := agentResponse{
		ID:          a.ID.String(),
		Slug:        a.Slug,
		DisplayName: a.DisplayName,
		Description: a.Description,
		RoleKey:     a.RoleKey,
		Status:      string(a.Status),
	}
	if a.ActiveVersionID != nil {
		v := a.ActiveVersionID.String()
		resp.ActiveVersion = &v
	}
	return resp
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list, err := s.agents.List(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]agentResponse, 0, len(list))
	for i := range list {
		out = append(out, toAgentResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}

func (s *Server) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req createAgentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	a, err := s.agents.Create(r.Context(), application.CreateAgentInput{
		WorkspaceID: ws, UserID: uid, Slug: req.Slug, DisplayName: req.DisplayName,
		Description: req.Description, RoleKey: req.RoleKey,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAgentResponse(a))
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "agentId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	a, err := s.agents.Get(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAgentResponse(a))
}

type createVersionRequest struct {
	PersonaName        string `json:"persona_name"`
	PersonaDescription string `json:"persona_description"`
	SystemInstruction  string `json:"system_instruction"`
	ProviderKey        string `json:"provider_key"`
	ModelKey           string `json:"model_key"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
	MaxConcurrency     int    `json:"max_concurrency"`
}

type versionResponse struct {
	ID          string `json:"id"`
	VersionNo   int    `json:"version_no"`
	PersonaName string `json:"persona_name"`
	ProviderKey string `json:"provider_key"`
	ModelKey    string `json:"model_key"`
	ConfigHash  string `json:"config_hash"`
}

func (s *Server) agentFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "agentId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	if _, err := s.agents.Get(r.Context(), ws, id); err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func (s *Server) handleCreateAgentVersion(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req createVersionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	v, err := s.agents.CreateVersion(r.Context(), application.CreateVersionInput{
		WorkspaceID: ws, UserID: uid, AgentID: agentID,
		PersonaName: req.PersonaName, PersonaDescription: req.PersonaDescription,
		SystemInstruction: req.SystemInstruction, ProviderKey: req.ProviderKey,
		ModelKey: req.ModelKey, TimeoutSeconds: req.TimeoutSeconds, MaxConcurrency: req.MaxConcurrency,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, versionResponse{
		ID: v.ID.String(), VersionNo: v.VersionNo, PersonaName: v.PersonaName,
		ProviderKey: v.ProviderKey, ModelKey: v.ModelKey, ConfigHash: v.ConfigHash,
	})
}

func (s *Server) handleListAgentVersions(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	list, err := s.agents.Versions(r.Context(), ws, agentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]versionResponse, 0, len(list))
	for _, v := range list {
		out = append(out, versionResponse{
			ID: v.ID.String(), VersionNo: v.VersionNo, PersonaName: v.PersonaName,
			ProviderKey: v.ProviderKey, ModelKey: v.ModelKey, ConfigHash: v.ConfigHash,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": out})
}

type publishRequest struct {
	VersionID string `json:"version_id"`
}

func (s *Server) handlePublishAgent(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req publishRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	versionID, err := uuid.Parse(req.VersionID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	if err := s.agents.Publish(r.Context(), ws, uid, agentID, versionID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "published"})
}

type setBindingsRequest struct {
	Bindings []struct {
		AccountID string `json:"account_id"`
		Role      string `json:"role"`
		Priority  int    `json:"priority"`
	} `json:"bindings"`
}

func (s *Server) handleSetBindings(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	var req setBindingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	inputs := make([]application.BindingInput, 0, len(req.Bindings))
	for _, b := range req.Bindings {
		accID, err := uuid.Parse(b.AccountID)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		inputs = append(inputs, application.BindingInput{
			AccountID: accID, Role: domain.BindingRole(b.Role), Priority: b.Priority,
		})
	}
	if err := s.agents.SetBindings(r.Context(), ws, agentID, inputs); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// --- Dashboard ---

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
		Persona      string  `json:"persona"`
		Status       string  `json:"status"`
		AccountLabel *string `json:"account_label,omitempty"`
	}
	presence := make([]presenceResponse, 0, len(sum.Presence))
	for _, p := range sum.Presence {
		presence = append(presence, presenceResponse{
			ID: p.Agent.ID.String(), Name: p.Agent.DisplayName, Role: p.Agent.RoleKey,
			Persona: p.PersonaName, Status: string(p.Status), AccountLabel: p.AccountLabel,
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
