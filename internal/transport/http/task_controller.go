package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) taskFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "taskId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	if _, err := s.runtime.GetTask(r.Context(), ws, id); err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func decodeOptionalJSON(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, v)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req createTaskRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	agentID, err := uuid.Parse(req.AgentID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	task, run, replayed, err := s.runtime.SubmitTask(r.Context(), application.SubmitTaskInput{
		WorkspaceID: ws, UserID: uid, AgentID: agentID,
		Title: req.Title, Description: req.Description, Input: req.Input,
		ExecutionMode: req.ExecutionMode, Priority: req.Priority,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	resp := map[string]any{"task": toTaskResponse(task), "run": toRunResponse(run)}
	if replayed {
		status = http.StatusOK
		resp["replayed"] = true
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	ws, taskID, ok := s.taskFromURL(w, r)
	if !ok {
		return
	}
	task, err := s.runtime.GetTask(r.Context(), ws, taskID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTaskResponse(task))
}

func (s *Server) handleStartTaskRun(w http.ResponseWriter, r *http.Request) {
	ws, taskID, ok := s.taskFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req startRunRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, replayed, err := s.runtime.StartRun(r.Context(), application.StartRunInput{
		WorkspaceID: ws, UserID: uid, TaskID: taskID, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	resp := map[string]any{"run": toRunResponse(run)}
	if replayed {
		status = http.StatusOK
		resp["replayed"] = true
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleListTaskRuns(w http.ResponseWriter, r *http.Request) {
	ws, taskID, ok := s.taskFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListRunsPaged(r.Context(), ws, taskID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": toRunResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	runID, err := uuid.Parse(chi.URLParam(r, "runId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	detail, err := s.runtime.GetRunDetail(r.Context(), ws, runID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":    toRunResponse(detail.Run),
		"events": toRunEventResponses(detail.Events),
	})
}

func (s *Server) runFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	runID, err := uuid.Parse(chi.URLParam(r, "runId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	if _, err := s.runtime.GetRun(r.Context(), ws, runID); err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, runID, true
}

// handleListRunEvents replays persisted events after a sequence cursor (S401).
func (s *Server) handleListRunEvents(w http.ResponseWriter, r *http.Request) {
	ws, runID, ok := s.runFromURL(w, r)
	if !ok {
		return
	}
	var after int64
	if raw := r.URL.Query().Get("after"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		after = v
	}
	events, err := s.runtime.ListRunEvents(r.Context(), ws, runID, after)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": toRunEventResponses(events)})
}

// handleCancelRun persists a cancellation request (S403). The executing
// worker observes it and ends the run cancelled; queued runs cancel now.
func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	ws, runID, ok := s.runFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	res, err := s.runtime.CancelRun(r.Context(), ws, uid, runID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cancelRunResponse{
		RunID:                  res.Run.ID,
		Status:                 res.Run.Status,
		CancelRequestedAt:      res.Run.CancelRequestedAt,
		ProviderSupportsCancel: res.ProviderSupportsCancel,
	})
}

// handleRetryRun queues a manual follow-up run for a failed run (S403).
func (s *Server) handleRetryRun(w http.ResponseWriter, r *http.Request) {
	ws, runID, ok := s.runFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req retryRunRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	run, replayed, err := s.runtime.RetryRun(r.Context(), ws, uid, runID, req.IdempotencyKey)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	resp := map[string]any{"run": toRunResponse(run)}
	if replayed {
		status = http.StatusOK
		resp["replayed"] = true
	}
	writeJSON(w, status, resp)
}
