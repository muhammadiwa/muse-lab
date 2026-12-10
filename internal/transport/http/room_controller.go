package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) roomFromURL(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "roomId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return uuid.Nil, uuid.Nil, false
	}
	if _, err := s.runtime.GetRoom(r.Context(), ws, id); err != nil {
		writeError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	return ws, id, true
}

func parseUUIDList(raw []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, domain.ErrInvalidInput
		}
		out = append(out, id)
	}
	return out, nil
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req createRoomRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	memberIDs, err := parseUUIDList(req.MemberAgentIDs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	room, members, err := s.runtime.CreateRoom(r.Context(), application.CreateRoomInput{
		WorkspaceID: ws, UserID: uid, Name: req.Name, Slug: req.Slug,
		Description: req.Description, RoomType: req.RoomType, Visibility: req.Visibility,
		Settings: req.Settings, MemberAgentIDs: memberIDs,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	resp := toRoomResponse(room)
	resp.Members = toRoomMemberResponses(members)
	for _, m := range members {
		if m.IsActive {
			resp.MemberCount++
		}
	}
	if latest, lerr := s.runtime.LatestRoomMessage(r.Context(), ws, room.ID); lerr == nil {
		resp.LastMessage = toLastMessageResponse(latest)
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.runtime.ListRoomsPaged(r.Context(), ws, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]roomResponse, 0, len(list))
	for i := range list {
		resp := toRoomResponse(&list[i])
		if members, merr := s.runtime.ListRoomMembers(r.Context(), ws, list[i].ID); merr == nil {
			resp.Members = toRoomMemberResponses(members)
			for _, m := range members {
				if m.IsActive {
					resp.MemberCount++
				}
			}
		}
		if latest, lerr := s.runtime.LatestRoomMessage(r.Context(), ws, list[i].ID); lerr == nil {
			resp.LastMessage = toLastMessageResponse(latest)
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetRoom(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	room, err := s.runtime.GetRoom(r.Context(), ws, roomID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	members, err := s.runtime.ListRoomMembers(r.Context(), ws, roomID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	resp := toRoomResponse(room)
	resp.Members = toRoomMemberResponses(members)
	for _, m := range members {
		if m.IsActive {
			resp.MemberCount++
		}
	}
	if latest, lerr := s.runtime.LatestRoomMessage(r.Context(), ws, roomID); lerr == nil {
		resp.LastMessage = toLastMessageResponse(latest)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateRoom(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req updateRoomRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	room, err := s.runtime.UpdateRoom(r.Context(), application.UpdateRoomInput{
		WorkspaceID: ws, UserID: uid, RoomID: roomID,
		Name: req.Name, Description: req.Description, Visibility: req.Visibility,
		RoomType: req.RoomType, Status: req.Status, Settings: req.Settings,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoomResponse(room))
}

func (s *Server) handleDeleteRoom(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.runtime.ArchiveRoom(r.Context(), ws, uid, roomID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "archived"})
}

func (s *Server) handleSetRoomMembers(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req setRoomMembersRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	inputs := make([]application.RoomMemberInput, 0, len(req.Members))
	for _, m := range req.Members {
		inputs = append(inputs, application.RoomMemberInput{AgentID: m.AgentID, Role: m.Role})
	}
	members, err := s.runtime.SetRoomMembers(r.Context(), ws, uid, roomID, inputs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": toRoomMemberResponses(members)})
}

func (s *Server) postMessage(w http.ResponseWriter, r *http.Request, replyTo *uuid.UUID) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req postMessageRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	targets, err := parseUUIDList(req.TargetAgentIDs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	attachmentIDs, err := parseUUIDList(req.AttachmentIDs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var correlation *uuid.UUID
	if req.CorrelationID != "" {
		id, err := uuid.Parse(req.CorrelationID)
		if err != nil {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		correlation = &id
	}
	res, err := s.runtime.PostMessage(r.Context(), application.PostMessageInput{
		WorkspaceID: ws, UserID: uid, RoomID: roomID, Body: req.Body,
		TargetAgentIDs: targets, AutoChannelRole: req.AutoChannelRole, ReplyToID: replyTo, ExecutionMode: req.ExecutionMode,
		AttachmentIDs:  attachmentIDs,
		IdempotencyKey: req.IdempotencyKey, CorrelationID: correlation,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	resp := map[string]any{"message": toMessageResponse(res.Message)}
	if res.Task != nil {
		resp["task"] = toTaskResponse(res.Task)
	}
	if res.Runs != nil {
		resp["runs"] = toRunResponses(res.Runs)
	}
	if res.Replayed {
		status = http.StatusOK
		resp["replayed"] = true
	}
	writeJSON(w, status, resp)
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request) {
	s.postMessage(w, r, nil)
}

func (s *Server) handleReplyMessage(w http.ResponseWriter, r *http.Request) {
	parentID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	s.postMessage(w, r, &parentID)
}

const maxRoomFileUploadBytes = 11 << 20 // body cap: 10 MiB file + multipart overhead

func (s *Server) handleUploadRoomFile(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, maxRoomFileUploadBytes)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	defer file.Close()
	f, err := s.runtime.UploadRoomFile(r.Context(), ws, roomID, uid, header.Filename, file)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": toRoomFileResponse(f)})
}

func (s *Server) handleGetRoomFile(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	fileID, err := uuid.Parse(chi.URLParam(r, "fileId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	f, rc, err := s.runtime.OpenRoomFile(r.Context(), ws, roomID, fileID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	defer rc.Close()
	inline := strings.HasPrefix(f.MimeType, "image/") || f.MimeType == "application/pdf"
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	h := w.Header()
	h.Set("Content-Type", f.MimeType)
	h.Set("Content-Length", strconv.FormatInt(f.SizeBytes, 10))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(f.OriginalName))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		limit = v
	}
	if before := r.URL.Query().Get("before"); before != "" {
		msgs, hasMore, err := s.runtime.ListMessagesBefore(r.Context(), ws, roomID, before, limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": toMessageResponses(msgs), "has_more": hasMore})
		return
	}
	msgs, nextCursor, err := s.runtime.ListMessages(r.Context(), ws, roomID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	resp := map[string]any{"messages": toMessageResponses(msgs)}
	if nextCursor != "" {
		resp["next_cursor"] = nextCursor
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRoomActivity(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.ListRoomActivityPaged(r.Context(), ws, roomID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": toRunEventResponses(res.Items), "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handlePostRelay(w http.ResponseWriter, r *http.Request) {
	ws, roomID, ok := s.roomFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req relayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	parseOpt := func(raw string) (*uuid.UUID, error) {
		if raw == "" {
			return nil, nil
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, domain.ErrInvalidInput
		}
		return &id, nil
	}
	messageID, err := uuid.Parse(req.MessageID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	senderID, err := uuid.Parse(req.SenderAgentID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	recipientID, err := uuid.Parse(req.RecipientAgentID)
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	correlation, err := parseOpt(req.CorrelationID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	taskID, err := parseOpt(req.TaskID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.runtime.PostRelay(r.Context(), application.PostRelayInput{
		WorkspaceID: ws, UserID: uid, RoomID: roomID, MessageID: messageID,
		CorrelationID: correlation, TaskID: taskID,
		SenderAgentID: senderID, RecipientAgentID: recipientID,
		Intent: req.Intent, HopCount: req.HopCount, MaxHops: req.MaxHops,
		TTLSeconds: req.TTLSeconds, Payload: req.Payload,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	resp := map[string]any{"relay": toRelayResponse(res.Relay), "deduped": res.Deduped}
	if res.Message != nil {
		resp["message"] = toMessageResponse(res.Message)
	}
	if res.Run != nil {
		resp["run"] = toRunResponse(res.Run)
	}
	if res.Deduped {
		status = http.StatusOK
	}
	writeJSON(w, status, resp)
}

func (s *Server) handleGetOrchestration(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	taskID, err := uuid.Parse(chi.URLParam(r, "taskId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	summary, err := s.runtime.OrchestrationSummary(r.Context(), ws, taskID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	children := make([]orchestrationChildResponse, 0, len(summary.Children))
	for _, c := range summary.Children {
		children = append(children, orchestrationChildResponse{
			RunID: c.RunID, AgentID: c.AgentID, AgentName: c.AgentName, RunNo: c.RunNo,
			Status: c.Status, ParentRunID: c.ParentRunID,
			ResultSummary: c.ResultSummary, ErrorCode: c.ErrorCode,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id":      taskID.String(),
		"mode":         string(summary.Mode),
		"all_terminal": summary.AllTerminal,
		"summary":      summary.Summary,
		"children":     children,
	})
}
