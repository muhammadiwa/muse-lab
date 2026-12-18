package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Gateway / Knowledge / Settings endpoints (Stitch 04/08/08b/10).

func (s *Server) platformWS(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	if !s.opsOr500(w, r) {
		return uuid.Nil, uuid.Nil, false
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	uid, _ := UserID(r.Context())
	return ws, uid, true
}

// --- Gateway ---

func (s *Server) handleGatewayOverview(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	o, err := s.ops.GatewayOverview(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	agents := make([]map[string]any, 0, len(o.Agents))
	for _, a := range o.Agents {
		agents = append(agents, map[string]any{
			"id": a.ID, "name": a.Name, "slug": a.Slug, "status": a.Status,
			"role_key": a.RoleKey, "account_label": a.AccountLabel,
			"quota_percent": a.QuotaPercent, "tools_enabled": a.ToolsEnabled,
			"last_heartbeat_at": a.LastHeartbeatAt,
		})
	}
	sessions := make([]map[string]any, 0, len(o.Sessions))
	for _, sess := range o.Sessions {
		sessions = append(sessions, map[string]any{
			"kind": sess.Kind, "id": sess.ID, "name": sess.Name,
			"status": sess.Status, "detail": sess.Detail, "updated_at": sess.UpdatedAt,
		})
	}
	servers := make([]map[string]any, 0, len(o.MCPServers))
	for _, m := range o.MCPServers {
		hosts := m.AllowedHosts
		if hosts == nil {
			hosts = []string{}
		}
		servers = append(servers, map[string]any{
			"id": m.ID, "name": m.Name, "transport": m.Transport, "status": m.Status,
			"endpoint": m.Endpoint, "tools_total": m.ToolsTotal, "tools_enabled": m.ToolsEnabled,
			"invocations_24h": m.Invocations24h, "errors_24h": m.Errors24h,
			"avg_latency_ms": m.AvgLatencyMs, "last_probe_at": m.LastProbeAt,
			"allow_local": m.AllowLocal, "allowed_hosts": hosts,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agents_total": o.AgentsTotal, "agents_ready": o.AgentsReady,
		"agents_by_status": o.AgentsByStatus,
		"rooms_active":     o.RoomsActive, "runs_active": o.RunsActive,
		"workflow_runs_active": o.WorkflowRunsActive, "workflows_published": o.WorkflowsPublished,
		"accounts_total": o.AccountsTotal, "accounts_connected": o.AccountsConnected,
		"mcp_servers_total": o.MCPServersTotal, "mcp_servers_connected": o.MCPServersConnected,
		"mcp_tools_total": o.MCPToolsTotal, "mcp_tools_enabled": o.MCPToolsEnabled,
		"invocations_24h": o.Invocations24h, "invocation_errors_24h": o.InvocationErrors24h,
		"error_rate_percent": o.ErrorRatePercent, "avg_latency_ms": o.AvgLatencyMs,
		"pending_approvals": o.PendingApprovals,
		"relays_24h":        o.Relays24h, "messages_24h": o.Messages24h,
		"policy": map[string]any{
			"destructive_approval":     o.DestructiveApproval,
			"bindings_approval_always": o.BindingsApprovalAlways,
			"bindings_approval_auto":   o.BindingsApprovalAuto,
			"bindings_approval_never":  o.BindingsApprovalNever,
			"servers_allow_local":      o.ServersAllowLocal,
			"servers_with_allowlist":   o.ServersWithAllowlist,
		},
		"agents": agents, "sessions": sessions, "mcp_servers": servers,
	})
}

// --- Knowledge ---

func knowledgeSourceJSON(src *domain.KnowledgeSource, withContent bool) map[string]any {
	agentIDs := make([]string, 0, len(src.AgentIDs))
	for _, id := range src.AgentIDs {
		agentIDs = append(agentIDs, id.String())
	}
	names := src.AgentNames
	if names == nil {
		names = []string{}
	}
	out := map[string]any{
		"id": src.ID, "name": src.Name, "source_type": src.SourceType,
		"collection": src.Collection, "description": src.Description,
		"status": src.Status, "chunk_count": src.ChunkCount,
		"query_hits": src.QueryHits, "query_hits_24h": src.QueryHits24h,
		"last_indexed_at": src.LastIndexedAt,
		"agent_ids":       agentIDs, "agent_names": names,
		"created_at": src.CreatedAt, "updated_at": src.UpdatedAt,
	}
	if withContent {
		out["content"] = src.Content
	}
	return out
}

func knowledgeChunkJSON(c *domain.KnowledgeChunk) map[string]any {
	return map[string]any{
		"id": c.ID, "source_id": c.SourceID, "source_name": c.SourceName,
		"chunk_index": c.ChunkIndex, "heading": c.Heading, "content": c.Content,
		"token_estimate": c.TokenEstimate, "score": c.Score,
	}
}

func (s *Server) handleListKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	list, stats, err := s.ops.ListKnowledgeSources(r.Context(), ws,
		r.URL.Query().Get("type"), r.URL.Query().Get("status"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	sources := make([]map[string]any, 0, len(list))
	for i := range list {
		sources = append(sources, knowledgeSourceJSON(&list[i], false))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sources": sources,
		"stats": map[string]any{
			"total_sources": stats.TotalSources, "skills_active": stats.SkillsActive,
			"indexed_chunks": stats.IndexedChunks, "avg_retrieval_ms": stats.AvgRetrievalMs,
			"retrieval_queries": stats.RetrievalQueries, "by_type": stats.ByType,
		},
	})
}

type createKnowledgeRequest struct {
	Name        string   `json:"name"`
	SourceType  string   `json:"source_type"`
	Collection  string   `json:"collection"`
	Description string   `json:"description"`
	Content     string   `json:"content"`
	AgentIDs    []string `json:"agent_ids"`
}

func (s *Server) handleCreateKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	var req createKnowledgeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 3<<20)).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	agentIDs, err := parseUUIDList(req.AgentIDs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	src, err := s.ops.CreateKnowledgeSource(r.Context(), ws, uid, application.CreateKnowledgeInput{
		Name: req.Name, SourceType: req.SourceType, Collection: req.Collection,
		Description: req.Description, Content: req.Content, AgentIDs: agentIDs,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, knowledgeSourceJSON(src, false))
}

var knowledgeTextExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".csv": true,
	".json": true, ".yaml": true, ".yml": true, ".log": true,
}

func (s *Server) handleUploadKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(3 << 20); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !knowledgeTextExts[ext] {
		writeError(w, r, &domain.ValidationError{Message: "Hanya file teks yang didukung (.txt, .md, .csv, .json, .yaml)"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(file, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		writeError(w, r, &domain.ValidationError{Message: "File terlalu besar (maks 2 MiB teks)"})
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		name = header.Filename
	}
	var agentIDs []uuid.UUID
	if raw := strings.TrimSpace(r.FormValue("agent_ids")); raw != "" {
		agentIDs, err = parseUUIDList(strings.Split(raw, ","))
		if err != nil {
			writeError(w, r, err)
			return
		}
	}
	src, err := s.ops.CreateKnowledgeSource(r.Context(), ws, uid, application.CreateKnowledgeInput{
		Name: name, SourceType: r.FormValue("source_type"),
		Collection: r.FormValue("collection"), Description: r.FormValue("description"),
		Content: string(body), AgentIDs: agentIDs,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, knowledgeSourceJSON(src, false))
}

func (s *Server) handleGetKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	src, chunks, err := s.ops.GetKnowledgeSource(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := knowledgeSourceJSON(src, true)
	chunkList := make([]map[string]any, 0, len(chunks))
	for i := range chunks {
		chunkList = append(chunkList, knowledgeChunkJSON(&chunks[i]))
	}
	out["chunks"] = chunkList
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	var req struct {
		Name        *string   `json:"name"`
		SourceType  *string   `json:"source_type"`
		Collection  *string   `json:"collection"`
		Description *string   `json:"description"`
		Status      *string   `json:"status"`
		AgentIDs    *[]string `json:"agent_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	in := application.UpdateKnowledgeInput{
		Name: req.Name, SourceType: req.SourceType, Collection: req.Collection,
		Description: req.Description, Status: req.Status,
	}
	if req.AgentIDs != nil {
		ids, perr := parseUUIDList(*req.AgentIDs)
		if perr != nil {
			writeError(w, r, perr)
			return
		}
		in.AgentIDs = &ids
	}
	src, err := s.ops.UpdateKnowledgeSource(r.Context(), ws, uid, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, knowledgeSourceJSON(src, false))
}

func (s *Server) handleDeleteKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	if err := s.ops.DeleteKnowledgeSource(r.Context(), ws, uid, id); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleReindexKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "sourceId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	src, err := s.ops.ReindexKnowledgeSource(r.Context(), ws, uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, knowledgeSourceJSON(src, false))
}

func (s *Server) handleSearchKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	var req struct {
		Query    string `json:"query"`
		SourceID string `json:"source_id"`
		TopK     int    `json:"top_k"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	var sourceID *uuid.UUID
	if strings.TrimSpace(req.SourceID) != "" {
		id, err := uuid.Parse(req.SourceID)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		sourceID = &id
	}
	res, err := s.ops.SearchKnowledge(r.Context(), ws, req.Query, sourceID, req.TopK)
	if err != nil {
		writeError(w, r, err)
		return
	}
	results := make([]map[string]any, 0, len(res.Chunks))
	for i := range res.Chunks {
		results = append(results, knowledgeChunkJSON(&res.Chunks[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results, "duration_ms": res.DurationMs,
		"mode": "full-text",
	})
}

// --- Settings ---

func settingsJSON(st *domain.WorkspaceSettings) map[string]any {
	return map[string]any{
		"workspace_id": st.WorkspaceID, "workspace_name": st.Name, "slug": st.Slug,
		"timezone": st.Timezone, "locale": st.Locale,
		"multi_account_strategy":      st.MultiAccountStrategy,
		"mcp_destructive_approval":    st.MCPDestructiveApproval,
		"quota_alert_enabled":         st.QuotaAlertEnabled,
		"quota_alert_threshold":       st.QuotaAlertThreshold,
		"notification_retention_days": st.NotificationRetentionDays,
		"health_check_light_seconds":  st.HealthCheckLightSeconds,
		"health_check_full_seconds":   st.HealthCheckFullSeconds,
		"failover_max_accounts":       st.FailoverMaxAccounts,
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	st, err := s.ops.GetSettings(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	user, err := s.auth.UserByID(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	overview, err := s.ops.GatewayOverview(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	push, err := s.ops.PushStatus(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := settingsJSON(st)
	out["profile"] = map[string]any{
		"id": user.ID, "email": user.Email, "display_name": user.DisplayName,
		"last_login_at": user.LastLoginAt, "created_at": user.CreatedAt,
	}
	out["status"] = map[string]any{
		"accounts_total": overview.AccountsTotal, "accounts_connected": overview.AccountsConnected,
		"agents_total": overview.AgentsTotal, "agents_ready": overview.AgentsReady,
		"mcp_servers_total": overview.MCPServersTotal, "mcp_servers_connected": overview.MCPServersConnected,
		"pending_approvals": overview.PendingApprovals,
	}
	out["push"] = map[string]any{
		"configured": push.Configured, "vapid_configured": push.VAPIDConfigured,
		"sending_active": push.SendingActive, "subscription_count": push.SubscriptionCnt,
	}
	// Token masking is system behaviour (redacted logs/invocations), not a
	// toggle: reported locked so the UI cannot pretend to switch it off.
	out["token_masking"] = map[string]any{"enabled": true, "locked": true}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	var req struct {
		WorkspaceName             *string `json:"workspace_name"`
		Timezone                  *string `json:"timezone"`
		Locale                    *string `json:"locale"`
		MultiAccountStrategy      *string `json:"multi_account_strategy"`
		MCPDestructiveApproval    *bool   `json:"mcp_destructive_approval"`
		QuotaAlertEnabled         *bool   `json:"quota_alert_enabled"`
		QuotaAlertThreshold       *int    `json:"quota_alert_threshold"`
		NotificationRetentionDays *int    `json:"notification_retention_days"`
		HealthCheckLightSeconds   *int    `json:"health_check_light_seconds"`
		HealthCheckFullSeconds    *int    `json:"health_check_full_seconds"`
		FailoverMaxAccounts       *int    `json:"failover_max_accounts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	st, err := s.ops.UpdateSettings(r.Context(), ws, uid, application.UpdateSettingsInput{
		Name: req.WorkspaceName, Timezone: req.Timezone, Locale: req.Locale,
		MultiAccountStrategy:   req.MultiAccountStrategy,
		MCPDestructiveApproval: req.MCPDestructiveApproval,
		QuotaAlertEnabled:      req.QuotaAlertEnabled, QuotaAlertThreshold: req.QuotaAlertThreshold,
		NotificationRetentionDays: req.NotificationRetentionDays,
		HealthCheckLightSeconds:   req.HealthCheckLightSeconds,
		HealthCheckFullSeconds:    req.HealthCheckFullSeconds,
		FailoverMaxAccounts:       req.FailoverMaxAccounts,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsJSON(st))
}

func (s *Server) handleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	ws, uid, ok := s.platformWS(w, r)
	if !ok {
		return
	}
	members, accounts, err := s.ops.RevokeSessions(r.Context(), ws, uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked_members": members, "accounts_disconnected": accounts,
		"revoked_at": time.Now().UTC(),
	})
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req struct {
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	u, err := s.auth.UpdateProfile(r.Context(), uid, req.DisplayName)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	sess, err := s.auth.ChangePassword(r.Context(), uid, req.CurrentPassword, req.NewPassword)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// Other sessions are revoked via token_version; this session gets a
	// fresh pair (new access token in body, refresh cookie rotated).
	s.setRefreshCookie(w, r, sess.RefreshToken)
	writeJSON(w, http.StatusOK, map[string]any{
		"changed": true, "other_sessions_revoked": true,
		"access_token": sess.AccessToken, "access_expires_at": sess.AccessExpiry.Unix(),
	})
}
