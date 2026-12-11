package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) serverFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "serverId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	if _, err := s.runtime.GetMCPServer(r.Context(), ws, id); err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func (s *Server) handleCreateMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req mcpServerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	srv, err := s.runtime.CreateMCPServer(r.Context(), application.CreateMCPServerInput{
		WorkspaceID: ws, UserID: uid, Name: req.Name, Transport: req.Transport,
		Endpoint: req.Endpoint, TimeoutMs: req.TimeoutMs, EgressPolicy: req.EgressPolicy,
		Secret: req.Secret, AuthMode: req.AuthMode, AuthHeader: req.AuthHeader,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMCPServerResponse(srv))
}

func (s *Server) handleListMCPServers(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.runtime.ListMCPServersPaged(r.Context(), ws, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]mcpServerResponse, 0, len(list))
	for i := range list {
		out = append(out, toMCPServerResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	srv, err := s.runtime.GetMCPServer(r.Context(), ws, serverID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMCPServerResponse(srv))
}

func (s *Server) handleUpdateMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req updateMCPServerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	srv, err := s.runtime.UpdateMCPServer(r.Context(), application.UpdateMCPServerInput{
		WorkspaceID: ws, UserID: uid, ServerID: serverID,
		Name: req.Name, Transport: req.Transport, Endpoint: req.Endpoint,
		Status: req.Status, TimeoutMs: req.TimeoutMs, EgressPolicy: req.EgressPolicy,
		Secret: req.Secret, AuthMode: req.AuthMode, AuthHeader: req.AuthHeader,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMCPServerResponse(srv))
}

func (s *Server) handleDeleteMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.runtime.ArchiveMCPServer(r.Context(), ws, uid, serverID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "archived"})
}

func (s *Server) handleListMCPTools(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListMCPToolsPaged(r.Context(), ws, serverID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]mcpToolResponse, 0, len(list))
	for i := range list {
		out = append(out, toMCPToolResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleCreateMCPTool(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req mcpToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	tool, err := s.runtime.CreateMCPTool(r.Context(), application.CreateMCPToolInput{
		WorkspaceID: ws, UserID: uid, ServerID: serverID, ToolName: req.ToolName,
		Description: req.Description, InputSchema: req.InputSchema,
		OutputSchema: req.OutputSchema, RiskLevel: req.RiskLevel,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMCPToolResponse(tool))
}

func (s *Server) handleUpdateMCPTool(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	toolID, err := uuid.Parse(chi.URLParam(r, "toolId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	var req updateMCPToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	tool, err := s.runtime.UpdateMCPTool(r.Context(), application.UpdateMCPToolInput{
		WorkspaceID: ws, UserID: uid, ToolID: toolID,
		Enabled: req.Enabled, RiskLevel: req.RiskLevel, Description: req.Description,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMCPToolResponse(tool))
}

func (s *Server) handleSetAgentTools(w http.ResponseWriter, r *http.Request) {
	ws, agentID, ok := s.agentFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req setVersionToolsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	versionID, err := uuid.Parse(req.VersionID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	inputs := make([]application.VersionToolInput, 0, len(req.Tools))
	for _, t := range req.Tools {
		toolID, err := uuid.Parse(t.ToolID)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		inputs = append(inputs, application.VersionToolInput{
			ToolID: toolID, ApprovalMode: t.ApprovalMode, Enabled: t.Enabled, Limits: t.Limits,
		})
	}
	bound, err := s.runtime.SetVersionTools(r.Context(), ws, uid, agentID, versionID, inputs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version_id": versionID.String(), "tools": toToolBindingResponses(bound)})
}

func (s *Server) handleProbeMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	srv, probe, err := s.runtime.ProbeMCPServer(r.Context(), ws, uid, serverID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server": toMCPServerResponse(srv),
		"probe": map[string]any{
			"ok": probe.OK, "latency_ms": probe.LatencyMs,
			"server_name": probe.ServerName, "protocol_version": probe.ProtocolVersion,
			"error": probe.Error,
		},
	})
}

func (s *Server) handleDiscoverMCPServer(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	preview, err := s.runtime.DiscoverMCPServer(r.Context(), ws, uid, serverID)
	if err != nil {
		if err == application.ErrMCPClientUnavailable {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error_code": "mcp_client_unavailable", "message": "Klien MCP belum terpasang di server."})
			return
		}
		writeError(w, r, err)
		return
	}
	newTools := make([]map[string]any, 0, len(preview.New))
	for _, d := range preview.New {
		newTools = append(newTools, map[string]any{
			"tool_name": d.Name, "description": d.Description,
			"input_schema": d.InputSchema, "output_schema": d.OutputSchema,
			"suggested_risk": suggestRiskForClient(d.Name, d.Description),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"new_tools":     newTools,
		"changed_tools": preview.Changed,
		"removed_tools": preview.Removed,
		"discovered_at": preview.DiscoveredAt,
	})
}

func suggestRiskForClient(name, description string) string {
	// Mirrors application.suggestRisk; kept local to avoid exporting it.
	text := strings.ToLower(name + " " + description)
	for _, kw := range []string{"delete", "remove", "drop", "purge", "publish", "send", "post", "execute"} {
		if strings.Contains(text, kw) {
			return "high"
		}
	}
	return "medium"
}

func (s *Server) handleApplyDiscovery(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req discoverApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	selections := make([]application.DiscoverApplySelection, 0, len(req.Tools))
	for _, t := range req.Tools {
		selections = append(selections, application.DiscoverApplySelection{ToolName: t.ToolName, RiskLevel: t.RiskLevel})
	}
	created, updated, err := s.runtime.ApplyDiscoveryResult(r.Context(), ws, uid, serverID, selections)
	if err != nil {
		if err == application.ErrMCPClientUnavailable {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error_code": "mcp_client_unavailable", "message": "Klien MCP belum terpasang di server."})
			return
		}
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": created, "updated": updated})
}

func (s *Server) handleRotateMCPSecret(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req rotateSecretRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	srv, err := s.runtime.RotateMCPServerSecret(r.Context(), ws, uid, serverID, req.Secret, req.AuthMode, req.AuthHeader)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMCPServerResponse(srv))
}

func (s *Server) handleTestMCPTool(w http.ResponseWriter, r *http.Request) {
	ws, serverID, ok := s.serverFromURL(w, r)
	if !ok {
		return
	}
	toolID, err := uuid.Parse(chi.URLParam(r, "toolId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	var req testToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	res, err := s.runtime.TestMCPTool(r.Context(), ws, uid, serverID, toolID, req.Arguments, req.Confirm)
	if err != nil {
		if err == application.ErrTestConfirmationRequired {
			writeJSON(w, http.StatusForbidden, map[string]any{"error_code": "approval_required", "message": "Uji tool risiko tinggi memerlukan konfirmasi."})
			return
		}
		if err == application.ErrMCPClientUnavailable {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error_code": "mcp_client_unavailable", "message": "Klien MCP belum terpasang di server."})
			return
		}
		writeError(w, r, err)
		return
	}
	resp := map[string]any{
		"status":        res.Status,
		"output":        res.Output,
		"error_code":    res.ErrorCode,
		"error_message": res.ErrorMessage,
		"duration_ms":   res.DurationMs,
		"invocation_id": res.InvocationID,
	}
	if len(res.FieldErrors) > 0 {
		resp["field_errors"] = res.FieldErrors
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListToolBindings(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	toolID, err := uuid.Parse(chi.URLParam(r, "toolId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	bindings, err := s.runtime.ListMCPToolBindings(r.Context(), ws, toolID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, map[string]any{
			"agent_id": b.AgentID, "agent_name": b.AgentName,
			"agent_version_id": b.AgentVersionID, "version_no": b.VersionNo,
			"is_active_version": b.IsActiveVersion,
			"enabled": b.Binding.Enabled, "approval_mode": string(b.Binding.ApprovalMode),
			"limits": b.Binding.Limits,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": out})
}
