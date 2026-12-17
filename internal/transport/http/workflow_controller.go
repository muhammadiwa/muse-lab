package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// --- Workflow DTOs (M6) ---

type workflowStepRequest struct {
	StepKey        string   `json:"step_key"`
	Name           string   `json:"name"`
	AgentID        string   `json:"agent_id"`
	PromptTemplate string   `json:"prompt_template"`
	DependsOn      []string `json:"depends_on"`
}

type workflowRequest struct {
	Slug        string                `json:"slug"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Steps       []workflowStepRequest `json:"steps"`
}

type workflowStepResponse struct {
	ID             string   `json:"id"`
	StepKey        string   `json:"step_key"`
	Position       int      `json:"position"`
	Name           string   `json:"name"`
	AgentID        string   `json:"agent_id"`
	AgentName      string   `json:"agent_name,omitempty"`
	PromptTemplate string   `json:"prompt_template"`
	DependsOn      []string `json:"depends_on"`
}

type workflowResponse struct {
	ID          string                 `json:"id"`
	Slug        string                 `json:"slug"`
	Name        string                 `json:"name"`
	Description *string                `json:"description,omitempty"`
	Status      string                 `json:"status"`
	Steps       []workflowStepResponse `json:"steps"`
	RunCount    int                    `json:"run_count"`
	LastRunAt   *time.Time             `json:"last_run_at,omitempty"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

func toWorkflowResponse(w *domain.Workflow) workflowResponse {
	steps := make([]workflowStepResponse, 0, len(w.Steps))
	for _, st := range w.Steps {
		deps := st.DependsOn
		if deps == nil {
			deps = []string{}
		}
		steps = append(steps, workflowStepResponse{
			ID: st.ID.String(), StepKey: st.StepKey, Position: st.Position,
			Name: st.Name, AgentID: st.AgentID.String(), AgentName: st.AgentName,
			PromptTemplate: st.PromptTemplate, DependsOn: deps,
		})
	}
	return workflowResponse{
		ID: w.ID.String(), Slug: w.Slug, Name: w.Name, Description: w.Description,
		Status: string(w.Status), Steps: steps, RunCount: w.RunCount,
		LastRunAt: w.LastRunAt, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

type workflowRunStepResponse struct {
	ID             string     `json:"id"`
	StepKey        string     `json:"step_key"`
	Position       int        `json:"position"`
	Name           string     `json:"name"`
	AgentID        string     `json:"agent_id"`
	AgentName      string     `json:"agent_name,omitempty"`
	PromptTemplate string     `json:"prompt_template"`
	DependsOn      []string   `json:"depends_on"`
	Status         string     `json:"status"`
	TaskID         *string    `json:"task_id,omitempty"`
	TaskRunID      *string    `json:"task_run_id,omitempty"`
	ResultSummary  *string    `json:"result_summary,omitempty"`
	ErrorCode      *string    `json:"error_code,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

type workflowRunResponse struct {
	ID           string                    `json:"id"`
	WorkflowID   string                    `json:"workflow_id"`
	WorkflowName string                    `json:"workflow_name,omitempty"`
	Status       string                    `json:"status"`
	Input        map[string]any            `json:"input"`
	ErrorCode    *string                   `json:"error_code,omitempty"`
	RetryOfID    *string                   `json:"retry_of_id,omitempty"`
	Steps        []workflowRunStepResponse `json:"steps"`
	StartedAt    *time.Time                `json:"started_at,omitempty"`
	FinishedAt   *time.Time                `json:"finished_at,omitempty"`
	CreatedAt    time.Time                 `json:"created_at"`
	UpdatedAt    time.Time                 `json:"updated_at"`
}

func uuidPtrStr(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

func toWorkflowRunResponse(r *domain.WorkflowRun) workflowRunResponse {
	steps := make([]workflowRunStepResponse, 0, len(r.Steps))
	for _, st := range r.Steps {
		deps := st.DependsOn
		if deps == nil {
			deps = []string{}
		}
		steps = append(steps, workflowRunStepResponse{
			ID: st.ID.String(), StepKey: st.StepKey, Position: st.Position,
			Name: st.Name, AgentID: st.AgentID.String(), AgentName: st.AgentName,
			PromptTemplate: st.PromptTemplate, DependsOn: deps,
			Status: string(st.Status), TaskID: uuidPtrStr(st.TaskID),
			TaskRunID: uuidPtrStr(st.TaskRunID), ResultSummary: st.ResultSummary,
			ErrorCode: st.ErrorCode, StartedAt: st.StartedAt, FinishedAt: st.FinishedAt,
		})
	}
	input := r.Input
	if input == nil {
		input = map[string]any{}
	}
	return workflowRunResponse{
		ID: r.ID.String(), WorkflowID: r.WorkflowID.String(), WorkflowName: r.WorkflowName,
		Status: string(r.Status), Input: input, ErrorCode: r.ErrorCode,
		RetryOfID: uuidPtrStr(r.RetryOfID), Steps: steps,
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (s *Server) opsOr500(w http.ResponseWriter, r *http.Request) bool {
	if s.ops == nil {
		writeError(w, r, errInternal())
		return false
	}
	return true
}

func parseWorkflowRequest(r *http.Request) (workflowRequest, []application.WorkflowStepInput, error) {
	var req workflowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return req, nil, domain.ErrInvalidInput
	}
	steps := make([]application.WorkflowStepInput, 0, len(req.Steps))
	for _, st := range req.Steps {
		agentID, err := uuid.Parse(st.AgentID)
		if err != nil {
			return req, nil, domain.ErrInvalidInput
		}
		steps = append(steps, application.WorkflowStepInput{
			StepKey: st.StepKey, Name: st.Name, AgentID: agentID,
			PromptTemplate: st.PromptTemplate, DependsOn: st.DependsOn,
		})
	}
	return req, steps, nil
}

func (s *Server) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	req, steps, err := parseWorkflowRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	wf, err := s.ops.CreateWorkflow(r.Context(), application.WorkflowInput{
		WorkspaceID: ws, UserID: uid, Slug: req.Slug, Name: req.Name,
		Description: req.Description, Steps: steps,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowResponse(wf))
}

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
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
	res, err := s.ops.ListWorkflows(r.Context(), ws, r.URL.Query().Get("status"), page)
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

func (s *Server) workflowIDFromURL(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	wf, err := s.ops.GetWorkflow(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	req, steps, err := parseWorkflowRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	wf, err := s.ops.UpdateWorkflow(r.Context(), id, application.WorkflowInput{
		WorkspaceID: ws, UserID: uid, Slug: req.Slug, Name: req.Name,
		Description: req.Description, Steps: steps,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) workflowStatusHandler(status domain.WorkflowStatus) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.opsOr500(w, r) {
			return
		}
		ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
		if !ok {
			return
		}
		uid, _ := UserID(r.Context())
		wf, err := s.ops.SetWorkflowStatus(r.Context(), ws, uid, id, status)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
	}
}

func (s *Server) handleStartWorkflowRun(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		Input map[string]any `json:"input"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, err := s.ops.StartWorkflowRun(r.Context(), ws, uid, id, req.Input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowRunResponse(run))
}

func (s *Server) handleListWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.ops.ListWorkflowRuns(r.Context(), ws, id, page)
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
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "runId")
	if !ok {
		return
	}
	run, err := s.ops.GetWorkflowRun(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowRunResponse(run))
}

func (s *Server) handleCancelWorkflowRun(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "runId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	run, err := s.ops.CancelWorkflowRun(r.Context(), ws, uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowRunResponse(run))
}

func (s *Server) handleRetryWorkflowRun(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "runId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	run, err := s.ops.RetryWorkflowRun(r.Context(), ws, uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowRunResponse(run))
}
