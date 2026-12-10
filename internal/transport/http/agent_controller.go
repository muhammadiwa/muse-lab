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
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	filter := domain.AgentListFilter{
		Status: r.URL.Query().Get("status"),
		Query:  r.URL.Query().Get("q"),
	}
	res, err := s.agents.ListPaged(r.Context(), ws, filter, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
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
	writeJSON(w, http.StatusOK, map[string]any{"agents": out, "pagination": toPaginationResponse(res.Meta)})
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
		ModelKey: req.ModelKey, Temperature: req.Temperature, MaxOutputTokens: req.MaxOutputTokens,
		TimeoutSeconds: req.TimeoutSeconds, MaxConcurrency: req.MaxConcurrency,
		FallbackPolicy: req.FallbackPolicy, ToolPolicy: req.ToolPolicy, ContextPolicy: req.ContextPolicy,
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
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.agents.VersionsPaged(r.Context(), ws, agentID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]versionResponse, 0, len(list))
	for _, v := range list {
		out = append(out, versionResponse{
			ID: v.ID.String(), VersionNo: v.VersionNo, PersonaName: v.PersonaName,
			ProviderKey: v.ProviderKey, ModelKey: v.ModelKey, ConfigHash: v.ConfigHash,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": out, "pagination": toPaginationResponse(res.Meta)})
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
			AccountID: accID, Role: domain.BindingRole(b.Role), Priority: b.Priority, Enabled: b.Enabled,
		})
	}
	uid, _ := UserID(r.Context())
	if err := s.agents.SetBindings(r.Context(), ws, uid, agentID, inputs); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req updateAgentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	acc, err := s.agents.Update(r.Context(), application.UpdateAgentInput{
		WorkspaceID: ws, UserID: uid, AgentID: agentID,
		Slug: req.Slug, DisplayName: req.DisplayName, Description: req.Description, RoleKey: req.RoleKey,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAgentResponse(acc))
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.agents.Archive(r.Context(), ws, uid, agentID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "archived"})
}

func (s *Server) handleCloneAgent(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req cloneAgentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	acc, err := s.agents.Clone(r.Context(), application.CloneAgentInput{
		WorkspaceID: ws, UserID: uid, SourceID: agentID, Slug: req.Slug, DisplayName: req.DisplayName,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAgentResponse(acc))
}

func (s *Server) handleTestAgent(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req testAgentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	res, err := s.agents.TestAgent(r.Context(), ws, uid, agentID, req.Prompt)
	if err != nil {
		writeError(w, r, err)
		return
	}
	events := make([]testAgentEvent, 0, len(res.Events))
	for _, ev := range res.Events {
		events = append(events, testAgentEvent{Kind: ev.Kind, Text: ev.Text, Code: ev.Code, Usage: ev.Usage})
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events, "usage": res.Usage})
}

func (s *Server) handleSetAgentSkills(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req setVersionSkillsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	versionID, err := uuid.Parse(req.VersionID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	inputs := make([]application.VersionSkillInput, 0, len(req.Skills))
	for _, sk := range req.Skills {
		skillID, err := uuid.Parse(sk.SkillID)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		inputs = append(inputs, application.VersionSkillInput{SkillID: skillID, Enabled: sk.Enabled, Config: sk.Config})
	}
	bound, err := s.agents.SetVersionSkills(r.Context(), ws, uid, agentID, versionID, inputs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version_id": versionID.String(), "skills": toVersionSkillResponses(bound)})
}

func (s *Server) handleCreateSkill(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req skillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	sk, err := s.agents.CreateSkill(r.Context(), application.CreateSkillInput{
		WorkspaceID: ws, UserID: uid, Name: req.Name, Slug: req.Slug,
		Description: req.Description, ContentRef: req.ContentRef,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toSkillResponse(sk))
}

func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.agents.ListSkillsPaged(r.Context(), ws, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]skillResponse, 0, len(list))
	for i := range list {
		out = append(out, toSkillResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) skillFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "skillId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func (s *Server) handleGetSkill(w http.ResponseWriter, r *http.Request) {
	ws, skillID, ok := s.skillFromURL(w, r)
	if !ok {
		return
	}
	sk, err := s.agents.GetSkill(r.Context(), ws, skillID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSkillResponse(sk))
}

func (s *Server) handleUpdateSkill(w http.ResponseWriter, r *http.Request) {
	ws, skillID, ok := s.skillFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req updateSkillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	sk, err := s.agents.UpdateSkill(r.Context(), application.UpdateSkillInput{
		WorkspaceID: ws, UserID: uid, SkillID: skillID,
		Name: req.Name, Description: req.Description, ContentRef: req.ContentRef,
		Status: req.Status, Version: req.Version,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSkillResponse(sk))
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	ws, skillID, ok := s.skillFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.agents.ArchiveSkill(r.Context(), ws, uid, skillID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "archived"})
}
