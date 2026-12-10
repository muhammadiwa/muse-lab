package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// handleAgentHeartbeat records presence for the detail/list views
// (S903). Authenticated by the workspace bearer token like other
// protected routes; no audit row (high-frequency telemetry).
func (s *Server) handleAgentHeartbeat(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	agent, err := s.agents.Heartbeat(r.Context(), ws, agentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id":          agent.ID.String(),
		"last_heartbeat_at": agent.LastHeartbeatAt,
		"presence":          string(agent.Presence(time.Now().UTC())),
	})
}

// handleSetAgentStatus applies pause (disabled) / resume (ready)
// transitions for the detail view (S801).
func (s *Server) handleSetAgentStatus(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req setAgentStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	agent, err := s.agents.SetStatus(r.Context(), ws, uid, agentID, req.Status)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAgentResponse(agent))
}

func (s *Server) handleListAgentAccounts(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.agents.BindingsPaged(r.Context(), ws, agentID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": toAgentBindingResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetAgentVersion(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	versionID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	version, err := s.agents.Version(r.Context(), ws, versionID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if version.AgentID != agentID {
		writeError(w, r, domain.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, toFullVersionResponse(version))
}

// resolveDetailVersionID picks ?version_id= or the agent's active version.
// ok=false means the caller should answer with an empty list.
func (s *Server) resolveDetailVersionID(r *http.Request, ws, agentID uuid.UUID) (uuid.UUID, bool, error) {
	if raw := r.URL.Query().Get("version_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return uuid.Nil, false, domain.ErrInvalidInput
		}
		return id, true, nil
	}
	agent, err := s.agents.Get(r.Context(), ws, agentID)
	if err != nil {
		return uuid.Nil, false, err
	}
	if agent.ActiveVersionID == nil {
		return uuid.Nil, false, nil
	}
	return *agent.ActiveVersionID, true, nil
}

func (s *Server) handleListAgentTools(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	versionID, hasVersion, err := s.resolveDetailVersionID(r, ws, agentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !hasVersion {
		writeJSON(w, http.StatusOK, map[string]any{"tools": []agentToolBindingResponse{}, "pagination": toPaginationResponse(domain.NewPageMeta(page, 0))})
		return
	}
	res, err := s.runtime.ListVersionToolsPaged(r.Context(), ws, versionID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": toAgentToolBindingResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleListAgentSkills(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	versionID, hasVersion, err := s.resolveDetailVersionID(r, ws, agentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !hasVersion {
		writeJSON(w, http.StatusOK, map[string]any{"skills": []versionSkillResponse{}, "pagination": toPaginationResponse(domain.NewPageMeta(page, 0))})
		return
	}
	res, err := s.agents.ListVersionSkillsPaged(r.Context(), ws, versionID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": toVersionSkillResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleListAgentTasks(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListAgentTasksPaged(r.Context(), ws, agentID, page)
	entries := res.Items
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]agentTaskResponse, 0, len(entries))
	for _, e := range entries {
		resp := agentTaskResponse{
			ID: e.Task.ID.String(), Title: e.Task.Title, Status: string(e.Task.Status),
			ExecutionMode: string(e.Task.ExecutionMode), RunCount: e.RunCount,
			LatestRunStatus: e.LatestRunStatus, CreatedAt: e.Task.CreatedAt,
		}
		if e.Task.RoomID != nil {
			rid := e.Task.RoomID.String()
			resp.RoomID = &rid
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleListAgentLogs(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListAgentLogsPaged(r.Context(), ws, agentID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": toRunEventResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetAgentMetrics(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	m, err := s.runtime.AgentMetrics(r.Context(), ws, agentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, agentMetricsResponse{
		AgentID: agentID.String(), TotalRuns: m.TotalRuns, ByStatus: m.ByStatus,
		TasksCount: m.TasksCount, LastRunAt: m.LastRunAt,
	})
}
