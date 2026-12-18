package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Conversation search + Markdown export (M8-A).

type searchHitResponse struct {
	Type          string  `json:"type"`
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Snippet       string  `json:"snippet"`
	Score         float64 `json:"score"`
	CreatedAt     string  `json:"created_at"`
	RoomID        *string `json:"room_id,omitempty"`
	RoomName      string  `json:"room_name,omitempty"`
	TaskID        *string `json:"task_id,omitempty"`
	TaskTitle     string  `json:"task_title,omitempty"`
	MessageID     *string `json:"message_id,omitempty"`
	AgentName     string  `json:"agent_name,omitempty"`
	WorkflowID    *string `json:"workflow_id,omitempty"`
	WorkflowRunID *string `json:"workflow_run_id,omitempty"`
	Status        string  `json:"status,omitempty"`
	DeepLink      string  `json:"deep_link"`
}

func uuidPtrString(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

// searchDeepLink maps a hit to the UI route that lands on the exact
// message/task/workflow run.
func searchDeepLink(h domain.SearchHit) string {
	switch h.Type {
	case domain.SearchTypeMessage:
		if h.RoomID != nil {
			return "/rooms/" + h.RoomID.String() + "?message=" + h.ID.String()
		}
	case domain.SearchTypeRun:
		if h.RoomID != nil && h.MessageID != nil {
			return "/rooms/" + h.RoomID.String() + "?message=" + h.MessageID.String()
		}
		if h.TaskID != nil {
			return "/tasks?task=" + h.TaskID.String()
		}
	case domain.SearchTypeTask:
		return "/tasks?task=" + h.ID.String()
	case domain.SearchTypeWorkflow:
		if h.WorkflowID != nil && h.WorkflowRunID != nil {
			return "/workflows/" + h.WorkflowID.String() + "/runs/" + h.WorkflowRunID.String()
		}
	}
	return "/"
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeError(w, r, errInternal())
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	q := r.URL.Query()
	in := application.SearchInput{
		WorkspaceID: ws,
		Query:       q.Get("q"),
		Type:        q.Get("type"),
		Cursor:      q.Get("cursor"),
	}
	if raw := q.Get("room_id"); raw != "" {
		id, perr := uuid.Parse(raw)
		if perr != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		in.RoomID = &id
	}
	if raw := q.Get("limit"); raw != "" {
		v, perr := strconv.Atoi(raw)
		if perr != nil || v < 1 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		in.Limit = v
	}
	res, err := s.search.Search(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	hits := make([]searchHitResponse, 0, len(res.Hits))
	for _, h := range res.Hits {
		hits = append(hits, searchHitResponse{
			Type: h.Type, ID: h.ID.String(), Title: h.Title, Snippet: h.Snippet,
			Score: h.Score, CreatedAt: h.CreatedAt.UTC().Format(time.RFC3339),
			RoomID: uuidPtrString(h.RoomID), RoomName: h.RoomName,
			TaskID: uuidPtrString(h.TaskID), TaskTitle: h.TaskTitle,
			MessageID: uuidPtrString(h.MessageID), AgentName: h.AgentName,
			WorkflowID: uuidPtrString(h.WorkflowID), WorkflowRunID: uuidPtrString(h.WorkflowRunID),
			Status: h.Status, DeepLink: searchDeepLink(h),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": hits, "next_cursor": res.NextCursor,
	})
}

func (s *Server) exportMarkdown(w http.ResponseWriter, r *http.Request, res *application.ExportResult, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+res.Filename+"\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(res.Markdown))
}

func (s *Server) exportGate(w http.ResponseWriter, r *http.Request, param string) (ws, uid, id uuid.UUID, ok bool) {
	if s.search == nil {
		writeError(w, r, errInternal())
		return uuid.Nil, uuid.Nil, uuid.Nil, false
	}
	if format := r.URL.Query().Get("format"); format != "" && format != "md" {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, uuid.Nil, false
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, uuid.Nil, false
	}
	id, err = uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, uuid.Nil, false
	}
	uid, _ = UserID(r.Context())
	return ws, uid, id, true
}

func (s *Server) handleExportRoom(w http.ResponseWriter, r *http.Request) {
	ws, uid, id, ok := s.exportGate(w, r, "roomId")
	if !ok {
		return
	}
	res, err := s.search.ExportRoom(r.Context(), ws, uid, id)
	s.exportMarkdown(w, r, res, err)
}

func (s *Server) handleExportTask(w http.ResponseWriter, r *http.Request) {
	ws, uid, id, ok := s.exportGate(w, r, "taskId")
	if !ok {
		return
	}
	res, err := s.search.ExportTask(r.Context(), ws, uid, id)
	s.exportMarkdown(w, r, res, err)
}

func (s *Server) handleExportWorkflowRun(w http.ResponseWriter, r *http.Request) {
	ws, uid, id, ok := s.exportGate(w, r, "runId")
	if !ok {
		return
	}
	res, err := s.search.ExportWorkflowRun(r.Context(), ws, uid, id)
	s.exportMarkdown(w, r, res, err)
}
