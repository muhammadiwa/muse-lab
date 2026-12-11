package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func queryPtr(r *http.Request, keys ...string) *string {
	for _, k := range keys {
		if v := r.URL.Query().Get(k); v != "" {
			return &v
		}
	}
	return nil
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.runtime.ListApprovalsPaged(r.Context(), ws,
		queryPtr(r, "status"), queryPtr(r, "risk", "risk_level"), queryPtr(r, "resource_type"), page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": toApprovalResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetApproval(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "approvalId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	appr, err := s.runtime.GetApproval(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalResponse(appr))
}

func (s *Server) handleDecideApproval(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "approvalId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	var req decideApprovalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	appr, err := s.runtime.DecideApproval(r.Context(), ws, uid, id, req.Decision, req.Note)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalResponse(appr))
}

func (s *Server) handleListInvocations(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var runID *uuid.UUID
	if raw := r.URL.Query().Get("run_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		runID = &id
	}
	status := r.URL.Query().Get("status")
	if status != "" {
		switch domain.ToolInvocationStatus(status) {
		case domain.InvocationPending, domain.InvocationApproved, domain.InvocationRunning,
			domain.InvocationSucceeded, domain.InvocationFailed, domain.InvocationDenied, domain.InvocationTimedOut:
		default:
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListInvocationsPaged(r.Context(), ws, runID, status, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invocations": toToolInvocationResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}
