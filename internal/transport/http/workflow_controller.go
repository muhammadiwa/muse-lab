package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Workflow DTOs (M6) ---

type workflowStepRequest struct {
	StepKey             string         `json:"step_key"`
	Name                string         `json:"name"`
	Kind                string         `json:"kind"`
	AgentID             string         `json:"agent_id"`
	PromptTemplate      string         `json:"prompt_template"`
	DependsOn           []string       `json:"depends_on"`
	TimeoutSeconds      int            `json:"timeout_seconds"`
	MaxRetry            int            `json:"max_retry"`
	OnError             string         `json:"on_error"`
	OutputArtifact      string         `json:"output_artifact"`
	Config              map[string]any `json:"config"`
	PosX                float64        `json:"pos_x"`
	PosY                float64        `json:"pos_y"`
	RetryBackoffSeconds int            `json:"retry_backoff_seconds"`
	EscalateTo          string         `json:"escalate_to"`
}

type workflowRequest struct {
	Slug        string                `json:"slug"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Steps       []workflowStepRequest `json:"steps"`
}

type workflowStepResponse struct {
	ID                  string         `json:"id"`
	StepKey             string         `json:"step_key"`
	Position            int            `json:"position"`
	Name                string         `json:"name"`
	Kind                string         `json:"kind"`
	AgentID             string         `json:"agent_id,omitempty"`
	AgentName           string         `json:"agent_name,omitempty"`
	AccountLabel        string         `json:"account_label,omitempty"`
	PromptTemplate      string         `json:"prompt_template"`
	DependsOn           []string       `json:"depends_on"`
	TimeoutSeconds      int            `json:"timeout_seconds"`
	MaxRetry            int            `json:"max_retry"`
	OnError             string         `json:"on_error"`
	OutputArtifact      *string        `json:"output_artifact,omitempty"`
	Config              map[string]any `json:"config"`
	PosX                float64        `json:"pos_x"`
	PosY                float64        `json:"pos_y"`
	RetryBackoffSeconds int            `json:"retry_backoff_seconds"`
	EscalateTo          *string        `json:"escalate_to,omitempty"`
}

type workflowTriggerResponse struct {
	Type                    string     `json:"type"`
	ScheduleKind            *string    `json:"schedule_kind,omitempty"`
	ScheduleTime            *string    `json:"schedule_time,omitempty"`
	ScheduleIntervalMinutes *int       `json:"schedule_interval_minutes,omitempty"`
	ScheduleTimezone        string     `json:"schedule_timezone"`
	NextRunAt               *time.Time `json:"next_run_at,omitempty"`
	LastTriggeredAt         *time.Time `json:"last_triggered_at,omitempty"`
	WebhookSecretHint       *string    `json:"webhook_secret_hint,omitempty"`
	WebhookPath             string     `json:"webhook_path,omitempty"`
	GitHubEvents            []string   `json:"github_events,omitempty"`
	GitHubSecretHint        *string    `json:"github_secret_hint,omitempty"`
	GitHubPath              string     `json:"github_path,omitempty"`
}

type workflowStickyNoteResponse struct {
	ID     string  `json:"id"`
	Text   string  `json:"text"`
	Color  string  `json:"color"`
	PosX   float64 `json:"pos_x"`
	PosY   float64 `json:"pos_y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type workflowPinnedDataResponse struct {
	StepKey     string    `json:"step_key"`
	Data        any       `json:"data"`
	Source      string    `json:"source"`
	SourceRunID *string   `json:"source_run_id,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type workflowResponse struct {
	ID          string  `json:"id"`
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Status      string  `json:"status"`
	Version     int     `json:"version"`
	// Draft-vs-live: version of the live published snapshot and whether
	// the draft has edits that are not live yet.
	PublishedVersion      *int                         `json:"published_version,omitempty"`
	HasUnpublishedChanges bool                         `json:"has_unpublished_changes"`
	Steps                 []workflowStepResponse       `json:"steps"`
	RunCount              int                          `json:"run_count"`
	RunsSucceeded         int                          `json:"runs_succeeded"`
	RunsFailed            int                          `json:"runs_failed"`
	SuccessRatePercent    *float64                     `json:"success_rate_percent,omitempty"`
	LastRunAt             *time.Time                   `json:"last_run_at,omitempty"`
	LastRunStatus         *string                      `json:"last_run_status,omitempty"`
	Trigger               workflowTriggerResponse      `json:"trigger"`
	StickyNotes           []workflowStickyNoteResponse `json:"sticky_notes"`
	PinnedData            []workflowPinnedDataResponse `json:"pinned_data"`
	CreatedAt             time.Time                    `json:"created_at"`
	UpdatedAt             time.Time                    `json:"updated_at"`
}

func toWorkflowResponse(w *domain.Workflow) workflowResponse {
	steps := make([]workflowStepResponse, 0, len(w.Steps))
	for _, st := range w.Steps {
		deps := st.DependsOn
		if deps == nil {
			deps = []string{}
		}
		agentID := ""
		if st.AgentID != nil {
			agentID = st.AgentID.String()
		}
		config := st.Config
		if config == nil {
			config = map[string]any{}
		}
		steps = append(steps, workflowStepResponse{
			ID: st.ID.String(), StepKey: st.StepKey, Position: st.Position,
			Name: st.Name, Kind: string(st.Kind), AgentID: agentID, AgentName: st.AgentName,
			AccountLabel: st.AccountLabel, PromptTemplate: st.PromptTemplate, DependsOn: deps,
			TimeoutSeconds: st.TimeoutSeconds, MaxRetry: st.MaxRetry,
			OnError: string(st.OnError), OutputArtifact: st.OutputArtifact,
			Config: config, PosX: st.PosX, PosY: st.PosY,
			RetryBackoffSeconds: st.RetryBackoffSeconds, EscalateTo: st.EscalateTo,
		})
	}
	trigger := workflowTriggerResponse{
		Type: string(w.TriggerType), ScheduleKind: w.ScheduleKind,
		ScheduleTime: w.ScheduleTime, ScheduleIntervalMinutes: w.ScheduleIntervalMinutes,
		ScheduleTimezone: w.ScheduleTimezone, NextRunAt: w.NextRunAt,
		LastTriggeredAt: w.LastTriggeredAt, WebhookSecretHint: w.WebhookSecretHint,
		GitHubEvents: w.GitHubEvents, GitHubSecretHint: w.GitHubSecretHint,
	}
	if w.TriggerType == domain.WorkflowTriggerWebhook {
		trigger.WebhookPath = "/api/v1/hooks/workflows/" + w.ID.String()
	}
	if w.TriggerType == domain.WorkflowTriggerGitHub {
		trigger.GitHubPath = "/api/v1/hooks/github/" + w.ID.String()
	}
	notes := make([]workflowStickyNoteResponse, 0, len(w.StickyNotes))
	for _, n := range w.StickyNotes {
		notes = append(notes, workflowStickyNoteResponse{
			ID: n.ID.String(), Text: n.Text, Color: n.Color,
			PosX: n.PosX, PosY: n.PosY, Width: n.Width, Height: n.Height,
		})
	}
	pins := make([]workflowPinnedDataResponse, 0, len(w.PinnedData))
	for _, pin := range w.PinnedData {
		pins = append(pins, workflowPinnedDataResponse{
			StepKey: pin.StepKey, Data: pin.Data, Source: pin.Source,
			SourceRunID: uuidPtrStr(pin.SourceRunID), UpdatedAt: pin.UpdatedAt,
		})
	}
	return workflowResponse{
		StickyNotes: notes, PinnedData: pins,
		ID: w.ID.String(), Slug: w.Slug, Name: w.Name, Description: w.Description,
		Status: string(w.Status), Version: w.Version,
		PublishedVersion: w.PublishedVersion, HasUnpublishedChanges: w.HasUnpublishedChanges(),
		Steps: steps, RunCount: w.RunCount,
		RunsSucceeded: w.RunsSucceeded, RunsFailed: w.RunsFailed,
		SuccessRatePercent: w.SuccessRatePercent(),
		LastRunAt:          w.LastRunAt, LastRunStatus: w.LastRunStatus, Trigger: trigger,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

type workflowToolCallResponse struct {
	ID         string         `json:"id"`
	ToolName   string         `json:"tool_name"`
	Status     string         `json:"status"`
	DurationMs *int64         `json:"duration_ms,omitempty"`
	ErrorCode  *string        `json:"error_code,omitempty"`
	Input      map[string]any `json:"input,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
}

type workflowRunStepResponse struct {
	ID                  string                     `json:"id"`
	StepKey             string                     `json:"step_key"`
	Position            int                        `json:"position"`
	Name                string                     `json:"name"`
	Kind                string                     `json:"kind"`
	AgentID             string                     `json:"agent_id,omitempty"`
	AgentName           string                     `json:"agent_name,omitempty"`
	AccountLabel        string                     `json:"account_label,omitempty"`
	PromptTemplate      string                     `json:"prompt_template"`
	DependsOn           []string                   `json:"depends_on"`
	TimeoutSeconds      int                        `json:"timeout_seconds"`
	MaxRetry            int                        `json:"max_retry"`
	OnError             string                     `json:"on_error"`
	OutputArtifact      *string                    `json:"output_artifact,omitempty"`
	Config              map[string]any             `json:"config"`
	RetryBackoffSeconds int                        `json:"retry_backoff_seconds"`
	EscalateTo          *string                    `json:"escalate_to,omitempty"`
	Status              string                     `json:"status"`
	Attempt             int                        `json:"attempt"`
	DataSource          string                     `json:"data_source,omitempty"`
	BranchResult        *bool                      `json:"branch_result,omitempty"`
	Iteration           int                        `json:"iteration"`
	NextAttemptAt       *time.Time                 `json:"next_attempt_at,omitempty"`
	LastBackoffSeconds  int                        `json:"last_backoff_seconds"`
	ApprovalID          *string                    `json:"approval_id,omitempty"`
	TaskID              *string                    `json:"task_id,omitempty"`
	TaskRunID           *string                    `json:"task_run_id,omitempty"`
	ResultSummary       *string                    `json:"result_summary,omitempty"`
	ErrorCode           *string                    `json:"error_code,omitempty"`
	StartedAt           *time.Time                 `json:"started_at,omitempty"`
	FinishedAt          *time.Time                 `json:"finished_at,omitempty"`
	DurationMs          *int64                     `json:"duration_ms,omitempty"`
	Tokens              *int64                     `json:"tokens,omitempty"`
	ToolCalls           []workflowToolCallResponse `json:"tool_calls"`
}

type workflowRunResponse struct {
	ID            string                    `json:"id"`
	WorkflowID    string                    `json:"workflow_id"`
	WorkflowName  string                    `json:"workflow_name,omitempty"`
	Status        string                    `json:"status"`
	TriggerSource string                    `json:"trigger_source"`
	PartialFrom   *string                   `json:"partial_from_step_key,omitempty"`
	Input         map[string]any            `json:"input"`
	ErrorCode     *string                   `json:"error_code,omitempty"`
	RetryOfID     *string                   `json:"retry_of_id,omitempty"`
	Steps         []workflowRunStepResponse `json:"steps"`
	StartedAt     *time.Time                `json:"started_at,omitempty"`
	FinishedAt    *time.Time                `json:"finished_at,omitempty"`
	CreatedAt     time.Time                 `json:"created_at"`
	UpdatedAt     time.Time                 `json:"updated_at"`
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
		agentID := ""
		if st.AgentID != nil {
			agentID = st.AgentID.String()
		}
		var durationMs *int64
		if st.StartedAt != nil && st.FinishedAt != nil {
			ms := st.FinishedAt.Sub(*st.StartedAt).Milliseconds()
			if ms < 0 {
				ms = 0
			}
			durationMs = &ms
		}
		toolCalls := make([]workflowToolCallResponse, 0, len(st.ToolCalls))
		for _, call := range st.ToolCalls {
			toolCalls = append(toolCalls, workflowToolCallResponse{
				ID: call.ID.String(), ToolName: call.ToolName, Status: call.Status,
				DurationMs: call.DurationMs, ErrorCode: call.ErrorCode, Input: call.Input,
				CreatedAt: call.CreatedAt, FinishedAt: call.FinishedAt,
			})
		}
		config := st.Config
		if config == nil {
			config = map[string]any{}
		}
		steps = append(steps, workflowRunStepResponse{
			ID: st.ID.String(), StepKey: st.StepKey, Position: st.Position,
			Name: st.Name, Kind: string(st.Kind), AgentID: agentID, AgentName: st.AgentName,
			AccountLabel: st.AccountLabel, PromptTemplate: st.PromptTemplate, DependsOn: deps,
			TimeoutSeconds: st.TimeoutSeconds, MaxRetry: st.MaxRetry,
			OnError: string(st.OnError), OutputArtifact: st.OutputArtifact,
			Config: config, RetryBackoffSeconds: st.RetryBackoffSeconds,
			EscalateTo: st.EscalateTo,
			Status:     string(st.Status), Attempt: st.Attempt, DataSource: st.DataSource,
			BranchResult: st.BranchResult, Iteration: st.Iteration,
			NextAttemptAt: st.NextAttemptAt, LastBackoffSeconds: st.LastBackoffSeconds,
			ApprovalID: uuidPtrStr(st.ApprovalID),
			TaskID:     uuidPtrStr(st.TaskID), TaskRunID: uuidPtrStr(st.TaskRunID),
			ResultSummary: st.ResultSummary, ErrorCode: st.ErrorCode,
			StartedAt: st.StartedAt, FinishedAt: st.FinishedAt,
			DurationMs: durationMs, Tokens: st.Tokens, ToolCalls: toolCalls,
		})
	}
	input := r.Input
	if input == nil {
		input = map[string]any{}
	}
	return workflowRunResponse{
		ID: r.ID.String(), WorkflowID: r.WorkflowID.String(), WorkflowName: r.WorkflowName,
		Status: string(r.Status), TriggerSource: r.TriggerSource, PartialFrom: r.PartialFromStepKey,
		Input: input, ErrorCode: r.ErrorCode,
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
		var agentID uuid.UUID
		if strings.TrimSpace(st.AgentID) != "" {
			parsed, err := uuid.Parse(st.AgentID)
			if err != nil {
				return req, nil, domain.ErrInvalidInput
			}
			agentID = parsed
		}
		steps = append(steps, application.WorkflowStepInput{
			StepKey: st.StepKey, Name: st.Name, Kind: st.Kind, AgentID: agentID,
			PromptTemplate: st.PromptTemplate, DependsOn: st.DependsOn,
			TimeoutSeconds: st.TimeoutSeconds, MaxRetry: st.MaxRetry,
			OnError: st.OnError, OutputArtifact: st.OutputArtifact,
			Config: st.Config, PosX: st.PosX, PosY: st.PosY,
			RetryBackoffSeconds: st.RetryBackoffSeconds, EscalateTo: st.EscalateTo,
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
		Input          map[string]any `json:"input"`
		IdempotencyKey string         `json:"idempotency_key"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = strings.TrimSpace(req.IdempotencyKey)
	}
	run, deduped, err := s.ops.StartWorkflowRunIdempotent(r.Context(), ws, uid, id, req.Input, key)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if deduped {
		w.Header().Set("Idempotency-Deduped", "true")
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

// --- Stitch alignment handlers: validate, test run, trigger, template,
// revisions, and the public webhook endpoint. ---

func (s *Server) handleValidateWorkflow(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	issues, err := s.ops.ValidateWorkflow(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": len(issues) == 0, "issues": issues})
}

func (s *Server) handleTestRunWorkflow(w http.ResponseWriter, r *http.Request) {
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
	run, err := s.ops.StartWorkflowTestRun(r.Context(), ws, uid, id, req.Input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowRunResponse(run))
}

func (s *Server) handleSetWorkflowTrigger(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		Type                    string   `json:"type"`
		ScheduleKind            string   `json:"schedule_kind"`
		ScheduleTime            string   `json:"schedule_time"`
		ScheduleIntervalMinutes int      `json:"schedule_interval_minutes"`
		ScheduleTimezone        string   `json:"schedule_timezone"`
		RotateWebhookSecret     bool     `json:"rotate_webhook_secret"`
		GitHubEvents            []string `json:"github_events"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	wf, secret, err := s.ops.SetWorkflowTrigger(r.Context(), ws, uid, id, application.WorkflowTriggerInput{
		TriggerType: req.Type, ScheduleKind: req.ScheduleKind, ScheduleTime: req.ScheduleTime,
		ScheduleIntervalMinutes: req.ScheduleIntervalMinutes, ScheduleTimezone: req.ScheduleTimezone,
		RotateWebhookSecret: req.RotateWebhookSecret, GitHubEvents: req.GitHubEvents,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	resp := map[string]any{"workflow": toWorkflowResponse(wf)}
	if secret != "" {
		// Shown exactly once; webhook keeps only a hash, GitHub keeps
		// the secret envelope-encrypted in the vault for HMAC checks.
		resp["webhook_secret"] = secret
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateWorkflowFromTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		Template string `json:"template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	wf, err := s.ops.CreateWorkflowFromTemplate(r.Context(), ws, uid, req.Template)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowResponse(wf))
}

func (s *Server) handleListWorkflowRevisions(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	revisions, err := s.ops.ListWorkflowRevisions(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	type revisionResponse struct {
		ID        string    `json:"id"`
		Version   int       `json:"version"`
		Name      string    `json:"name"`
		StepCount int       `json:"step_count"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := make([]revisionResponse, 0, len(revisions))
	for _, rev := range revisions {
		out = append(out, revisionResponse{
			ID: rev.ID.String(), Version: rev.Version, Name: rev.Name,
			StepCount: rev.StepCount, CreatedAt: rev.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": out})
}

// handleWorkflowWebhook is the public trigger endpoint. Authentication is
// the per-workflow secret (X-Webhook-Secret header or Bearer token);
// only published webhook workflows run. Body JSON becomes run input:
// {"prompt": "..."} or any object (kept under input.payload).
func (s *Server) handleWorkflowWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "workflowId"))
	if err != nil {
		writeError(w, r, domain.ErrNotFound)
		return
	}
	secret := strings.TrimSpace(r.Header.Get("X-Webhook-Secret"))
	if secret == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			secret = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	input := map[string]any{}
	if len(strings.TrimSpace(string(body))) > 0 {
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		if prompt, ok := payload["prompt"].(string); ok && strings.TrimSpace(prompt) != "" {
			input["prompt"] = prompt
		}
		input["payload"] = payload
	}
	deliveryKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if deliveryKey == "" {
		deliveryKey = strings.TrimSpace(r.Header.Get("X-Delivery-Id"))
	}
	if deliveryKey != "" {
		deliveryKey = "webhook:" + id.String() + ":" + deliveryKey
	}
	run, deduped, err := s.ops.FireWorkflowWebhookIdempotent(r.Context(), id, secret, input, deliveryKey)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"run_id": run.ID.String(), "workflow_id": run.WorkflowID.String(),
		"status": string(run.Status), "deduped": deduped,
	})
}

// handleUpdateWorkflowPositions persists canvas drag positions without
// bumping the workflow version.
func (s *Server) handleUpdateWorkflowPositions(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	var req struct {
		Positions []struct {
			StepKey string  `json:"step_key"`
			PosX    float64 `json:"pos_x"`
			PosY    float64 `json:"pos_y"`
		} `json:"positions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	positions := make([]ports.WorkflowStepPosition, 0, len(req.Positions))
	for _, pos := range req.Positions {
		positions = append(positions, ports.WorkflowStepPosition{
			StepKey: pos.StepKey, PosX: pos.PosX, PosY: pos.PosY,
		})
	}
	wf, err := s.ops.UpdateWorkflowStepPositions(r.Context(), ws, id, positions)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

// handleGitHubWebhook is the public GitHub trigger endpoint. The raw
// body is HMAC-verified against the per-workflow secret
// (X-Hub-Signature-256); X-GitHub-Event + payload action are matched
// against the configured filter. Filtered-out events and ping are
// acknowledged without starting a run.
func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "workflowId"))
	if err != nil {
		writeError(w, r, domain.ErrNotFound)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	payload := map[string]any{}
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	event := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
	run, matched, deduped, err := s.ops.FireGitHubWebhookIdempotent(r.Context(), id, event,
		r.Header.Get("X-Hub-Signature-256"), body, payload,
		strings.TrimSpace(r.Header.Get("X-GitHub-Delivery")))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !matched || run == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"matched": false, "event": event,
			"message": "Event tidak cocok dengan filter trigger; workflow tidak dijalankan.",
		})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"matched": true, "run_id": run.ID.String(),
		"workflow_id": run.WorkflowID.String(), "status": string(run.Status),
		"deduped": deduped,
	})
}

// --- Canvas data handlers: sticky notes, pin data, partial execution ---

func (s *Server) handleReplaceStickyNotes(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		Notes []struct {
			ID     string  `json:"id"`
			Text   string  `json:"text"`
			Color  string  `json:"color"`
			PosX   float64 `json:"pos_x"`
			PosY   float64 `json:"pos_y"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	inputs := make([]application.StickyNoteInput, 0, len(req.Notes))
	for _, n := range req.Notes {
		var noteID uuid.UUID
		if strings.TrimSpace(n.ID) != "" {
			parsed, err := uuid.Parse(n.ID)
			if err != nil {
				writeError(w, r, domain.ErrInvalidInput)
				return
			}
			noteID = parsed
		}
		inputs = append(inputs, application.StickyNoteInput{
			ID: noteID, Text: n.Text, Color: n.Color,
			PosX: n.PosX, PosY: n.PosY, Width: n.Width, Height: n.Height,
		})
	}
	wf, err := s.ops.ReplaceWorkflowStickyNotes(r.Context(), ws, uid, id, inputs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handlePinWorkflowStep(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		Data any `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		writeError(w, r, &domain.ValidationError{Message: "Body pin harus JSON berbentuk {\"data\": <nilai JSON> }."})
		return
	}
	wf, err := s.ops.PinWorkflowStepData(r.Context(), ws, uid, id, chi.URLParam(r, "stepKey"), req.Data)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handlePinWorkflowStepFromLastRun(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	wf, err := s.ops.PinWorkflowStepFromLastRun(r.Context(), ws, uid, id, chi.URLParam(r, "stepKey"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handleUnpinWorkflowStep(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	wf, err := s.ops.UnpinWorkflowStepData(r.Context(), ws, uid, id, chi.URLParam(r, "stepKey"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkflowResponse(wf))
}

func (s *Server) handlePartialRunWorkflow(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, id, ok := s.workflowIDFromURL(w, r, "workflowId")
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req struct {
		FromStepKey string         `json:"from_step_key"`
		Input       map[string]any `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.FromStepKey) == "" {
		writeError(w, r, &domain.ValidationError{Message: "Partial execution butuh from_step_key: node awal eksekusi."})
		return
	}
	run, err := s.ops.StartWorkflowPartialRun(r.Context(), ws, uid, id, req.FromStepKey, req.Input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toWorkflowRunResponse(run))
}
