package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// --- DTOs ---

type workflowResponse struct {
	ID          uuid.UUID  `json:"id"`
	WorkspaceID uuid.UUID  `json:"workspace_id"`
	Name        string     `json:"name"`
	Description *string    `json:"description,omitempty"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func toWorkflowResponse(w *domain.Workflow) workflowResponse {
	return workflowResponse{
		ID: w.ID, WorkspaceID: w.WorkspaceID, Name: w.Name,
		Description: w.Description, Status: string(w.Status),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

type workflowVersionResponse struct {
	ID             uuid.UUID                 `json:"id"`
	WorkflowID     uuid.UUID                 `json:"workflow_id"`
	VersionNo      int                       `json:"version_no"`
	Definition     domain.WorkflowDefinition `json:"definition"`
	DefinitionHash string                    `json:"definition_hash"`
	PublishedAt    *time.Time                `json:"published_at,omitempty"`
	CreatedAt      time.Time                 `json:"created_at"`
}

func toWorkflowVersionResponse(v *domain.WorkflowVersion) workflowVersionResponse {
	if v == nil {
		return workflowVersionResponse{}
	}
	return workflowVersionResponse{
		ID: v.ID, WorkflowID: v.WorkflowID, VersionNo: v.VersionNo,
		Definition: v.Definition, DefinitionHash: v.DefinitionHash,
		PublishedAt: v.PublishedAt, CreatedAt: v.CreatedAt,
	}
}

type workflowRunResponse struct {
	ID             uuid.UUID                  `json:"id"`
	WorkspaceID    uuid.UUID                  `json:"workspace_id"`
	WorkflowID     uuid.UUID                  `json:"workflow_id"`
	VersionID      uuid.UUID                  `json:"workflow_version_id"`
	Status         string                     `json:"status"`
	TriggerType    string                     `json:"trigger_type"`
	StartedAt      *time.Time                 `json:"started_at,omitempty"`
	FinishedAt     *time.Time                 `json:"finished_at,omitempty"`
	TraceID        uuid.UUID                  `json:"trace_id"`
	CreatedAt      time.Time                  `json:"created_at"`
	CurrentNodeKey *string                    `json:"current_node_key,omitempty"`
	NodeResults    []domain.WorkflowNodeResult `json:"node_results"`
	Attempt        int                        `json:"attempt"`
}

func toWorkflowRunResponse(r *domain.WorkflowRun) workflowRunResponse {
	results := r.NodeResults
	if results == nil {
		results = []domain.WorkflowNodeResult{}
	}
	return workflowRunResponse{
		ID: r.ID, WorkspaceID: r.WorkspaceID, WorkflowID: r.WorkflowID,
		VersionID: r.VersionID, Status: string(r.Status),
		TriggerType: r.TriggerType, StartedAt: r.StartedAt,
		FinishedAt: r.FinishedAt, TraceID: r.TraceID, CreatedAt: r.CreatedAt,
		CurrentNodeKey: r.CurrentNodeKey, NodeResults: results, Attempt: r.Attempt,
	}
}

type createWorkflowRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type updateWorkflowRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Status      *string `json:"status"`
}

type saveWorkflowDefinitionRequest struct {
	Definition domain.WorkflowDefinition `json:"definition"`
}

// workflowUserID resolves the caller identity; a missing identity is
// a request error, never a silent Nil creator.
func (s *Server) workflowUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	uid, hasUser := UserID(r.Context())
	if !hasUser || uid == uuid.Nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, false
	}
	return uid, true
}

type workflowFromURLResult struct {
	ws uuid.UUID
	id uuid.UUID
	ok bool
}

func (s *Server) workflowFromURL(w http.ResponseWriter, r *http.Request) workflowFromURLResult {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return workflowFromURLResult{}
	}
	id, err := uuid.Parse(chi.URLParam(r, "workflowId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return workflowFromURLResult{}
	}
	return workflowFromURLResult{ws: ws, id: id, ok: true}
}

// --- Handlers ---

func (s *Server) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	var req createWorkflowRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	wf, version, err := s.runtime.CreateWorkflow(r.Context(), ws, uid, req.Name, req.Description)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"workflow": toWorkflowResponse(wf),
		"version":  toWorkflowVersionResponse(version),
	})
}

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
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
	status := r.URL.Query().Get("status")
	res, err := s.runtime.ListWorkflowsPaged(r.Context(), ws, status, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]workflowResponse, 0, len(res.Items))
	for i := range res.Items {
		out = append(out, toWorkflowResponse(&res.Items[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	detail, err := s.runtime.GetWorkflowDetail(r.Context(), ref.ws, ref.id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := map[string]any{"workflow": toWorkflowResponse(detail.Workflow)}
	if detail.Latest != nil {
		body["latest_version"] = toWorkflowVersionResponse(detail.Latest)
	} else {
		body["latest_version"] = nil
	}
	if detail.Published != nil {
		body["published_version"] = toWorkflowVersionResponse(detail.Published)
	} else {
		body["published_version"] = nil
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	var req updateWorkflowRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	wf, err := s.runtime.UpdateWorkflow(r.Context(), ref.ws, uid, ref.id, req.Name, req.Description, req.Status)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handleSaveWorkflowDefinition(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	var req saveWorkflowDefinitionRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	v, err := s.runtime.SaveWorkflowDefinition(r.Context(), ref.ws, uid, ref.id, req.Definition)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowVersionResponse(v))
}

func (s *Server) handleValidateWorkflow(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	var req struct {
		Definition *domain.WorkflowDefinition `json:"definition"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	errs, err := s.runtime.ValidateWorkflowDefinition(r.Context(), ref.ws, ref.id, req.Definition)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if errs == nil {
		errs = []application.WorkflowValidationError{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": len(errs) == 0, "errors": errs})
}

func (s *Server) handlePublishWorkflow(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	v, validationErrs, err := s.runtime.PublishWorkflow(r.Context(), ref.ws, uid, ref.id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if len(validationErrs) > 0 {
		details := make([]fieldError, 0, len(validationErrs))
		for _, ve := range validationErrs {
			field := ve.NodeKey
			if field == "" {
				field = "definition"
			}
			details = append(details, fieldError{Field: field, Reason: ve.Message})
		}
		writeJSON(w, http.StatusUnprocessableEntity, errorBody{
			Error:     APIError{Code: "workflow_invalid", Message: "Definisi workflow belum valid."},
			Details:   details,
			RequestID: RequestID(r),
		})
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowVersionResponse(v))
}

func (s *Server) handleRunWorkflow(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	run, err := s.runtime.RunWorkflow(r.Context(), ref.ws, uid, ref.id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowRunResponse(run))
}

func (s *Server) handleListWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	ref := s.workflowFromURL(w, r)
	if !ref.ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListWorkflowRunsPaged(r.Context(), ref.ws, ref.id, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]workflowRunResponse, 0, len(res.Items))
	for i := range res.Items {
		out = append(out, toWorkflowRunResponse(&res.Items[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetWorkflowRun(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "runId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, err := s.runtime.GetWorkflowRun(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowRunResponse(run))
}

func (s *Server) handleCancelWorkflowRun(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	id, err := uuid.Parse(chi.URLParam(r, "runId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, err := s.runtime.CancelWorkflowRun(r.Context(), ws, uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowRunResponse(run))
}

func (s *Server) handleRetryWorkflowRun(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, ok := s.workflowUserID(w, r); if !ok { return }
	id, err := uuid.Parse(chi.URLParam(r, "runId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, err := s.runtime.RetryWorkflowRun(r.Context(), ws, uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowRunResponse(run))
}
