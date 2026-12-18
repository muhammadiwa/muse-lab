package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type createTaskRequest struct {
	AgentID        string         `json:"agent_id"`
	Title          string         `json:"title,omitempty"`
	Description    string         `json:"description,omitempty"`
	Input          map[string]any `json:"input,omitempty"`
	ExecutionMode  string         `json:"execution_mode,omitempty"`
	Priority       int            `json:"priority,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}

type startRunRequest struct {
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type taskResponse struct {
	ID              uuid.UUID            `json:"id"`
	WorkspaceID     uuid.UUID            `json:"workspace_id"`
	Title           string               `json:"title"`
	Description     *string              `json:"description,omitempty"`
	Status          domain.TaskStatus    `json:"status"`
	ExecutionMode   domain.ExecutionMode `json:"execution_mode"`
	AssignedAgentID *uuid.UUID           `json:"assigned_agent_id,omitempty"`
	Priority        int                  `json:"priority"`
	IdempotencyKey  *string              `json:"idempotency_key,omitempty"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
	CompletedAt     *time.Time           `json:"completed_at,omitempty"`
}

func toTaskResponse(t *domain.Task) taskResponse {
	return taskResponse{
		ID: t.ID, WorkspaceID: t.WorkspaceID, Title: t.Title, Description: t.Description,
		Status: t.Status, ExecutionMode: t.ExecutionMode, AssignedAgentID: t.AssignedAgentID,
		Priority: t.Priority, IdempotencyKey: t.IdempotencyKey,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, CompletedAt: t.CompletedAt,
	}
}

type runResponse struct {
	ID             uuid.UUID        `json:"id"`
	TaskID         uuid.UUID        `json:"task_id"`
	AgentID        uuid.UUID        `json:"agent_id"`
	AgentVersionID uuid.UUID        `json:"agent_version_id"`
	AccountID      *uuid.UUID       `json:"account_id,omitempty"`
	RunNo          int              `json:"run_no"`
	Status         domain.RunStatus `json:"status"`
	Attempt        int              `json:"attempt"`
	TraceID        uuid.UUID        `json:"trace_id"`
	ResultSummary  *string          `json:"result_summary,omitempty"`
	ErrorCode      *string          `json:"error_code,omitempty"`
	Usage          map[string]any   `json:"usage,omitempty"`
	InputSnapshot  map[string]any   `json:"input_snapshot,omitempty"`
	StartedAt      *time.Time       `json:"started_at,omitempty"`
	FinishedAt     *time.Time       `json:"finished_at,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
}

func toRunResponse(r *domain.TaskRun) runResponse {
	return runResponse{
		ID: r.ID, TaskID: r.TaskID, AgentID: r.AgentID, AgentVersionID: r.AgentVersionID, AccountID: r.AccountID,
		RunNo: r.RunNo, Status: r.Status, Attempt: r.Attempt, TraceID: r.TraceID,
		ResultSummary: r.ResultSummary, ErrorCode: r.ErrorCode, Usage: r.Usage,
		InputSnapshot: r.InputSnapshot, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		CreatedAt: r.CreatedAt,
	}
}

type runEventResponse struct {
	RunID      string         `json:"run_id"`
	SequenceNo int64          `json:"sequence_no"`
	EventType  string         `json:"event_type"`
	Payload    map[string]any `json:"payload"`
	CreatedAt  time.Time      `json:"created_at"`
}

func toRunEventResponses(events []domain.RunEvent) []runEventResponse {
	out := make([]runEventResponse, 0, len(events))
	for _, ev := range events {
		out = append(out, runEventResponse{
			RunID:      ev.RunID.String(),
			SequenceNo: ev.SequenceNo, EventType: ev.EventType,
			Payload: ev.Payload, CreatedAt: ev.CreatedAt,
		})
	}
	return out
}

func toRunResponses(runs []domain.TaskRun) []runResponse {
	out := make([]runResponse, 0, len(runs))
	for i := range runs {
		out = append(out, toRunResponse(&runs[i]))
	}
	return out
}

type retryRunRequest struct {
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type cancelRunResponse struct {
	RunID                  uuid.UUID        `json:"run_id"`
	Status                 domain.RunStatus `json:"status"`
	CancelRequestedAt      *time.Time       `json:"cancel_requested_at,omitempty"`
	ProviderSupportsCancel bool             `json:"provider_supports_cancel"`
}

type ticketResponse struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}
