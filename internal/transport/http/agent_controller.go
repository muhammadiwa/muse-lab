package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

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
	bindings, _ := s.agents.AllBindings(r.Context(), ws)
	accounts, _ := s.accounts.List(r.Context(), ws)
	accByID := map[string]*domain.MuseAccount{}
	for i := range accounts {
		accByID[accounts[i].ID.String()] = &accounts[i]
	}
	primary := map[string]string{}
	for _, b := range bindings {
		if b.Enabled && b.Role == domain.BindingPrimary {
			primary[b.AgentID.String()] = b.AccountID.String()
		}
	}
	out := make([]agentResponse, 0, len(list))
	for i := range list {
		resp := toAgentResponse(&list[i])
		if accID, ok := primary[list[i].ID.String()]; ok {
			if acc := accByID[accID]; acc != nil {
				label := acc.Label
				resp.AccountLabel = &label
				if p, ok := acc.QuotaSnapshot["percent_used"].(float64); ok {
					v := int(p)
					resp.CapacityPercent = &v
				}
			}
		}
		out = append(out, resp)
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
