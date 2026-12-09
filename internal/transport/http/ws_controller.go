package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// handleIssueWSTicket mints a single-use ticket for the caller's current
// workspace (S402). The ticket replaces the long-lived access token in
// the websocket URL.
func (s *Server) handleIssueWSTicket(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	ticket, expiresAt := s.runtime.IssueWSTicket(uid, ws)
	writeJSON(w, http.StatusCreated, ticketResponse{
		Ticket:    ticket,
		ExpiresAt: expiresAt,
	})
}

func mapRunEventType(eventType string) string {
	switch eventType {
	case "token":
		return "run.output.delta"
	case "done":
		return "run.completed"
	case "error":
		return "run.failed"
	default:
		return "run.progress"
	}
}

func runTerminalEventType(status domain.RunStatus) string {
	switch status {
	case domain.RunSucceeded:
		return "run.completed"
	case domain.RunFailed:
		return "run.failed"
	case domain.RunCancelled:
		return "run.cancelled"
	default:
		return "run.progress"
	}
}

// handleWS upgrades to websocket and streams one run's events after the
// client's sequence cursor (S401/QA-020). The single-use ticket is the
// only credential accepted here; it scopes the connection to one
// workspace, and runs outside it are rejected before upgrade.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runID, err := uuid.Parse(q.Get("run_id"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	var after int64
	if raw := q.Get("after"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
	}
	_, wsID, ok := s.runtime.ConsumeWSTicket(q.Get("ticket"))
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	run, err := s.runtime.GetRun(r.Context(), wsID, runID)
	if err != nil {
		writeError(w, r, domain.ErrForbidden)
		return
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeError(w, r, errInternal())
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + wsAcceptKey(key) + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		return
	}
	if err := brw.Flush(); err != nil {
		return
	}
	ws := &wsConn{conn: conn, br: brw.Reader}

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		for {
			opcode, payload, rerr := ws.readFrame()
			if rerr != nil {
				return
			}
			switch opcode {
			case wsOpcodePing:
				_ = ws.writeFrame(wsOpcodePong, payload)
			case wsOpcodeClose:
				return
			}
		}
	}()

	send := func(envelope map[string]any) bool {
		b, merr := json.Marshal(envelope)
		if merr != nil {
			return false
		}
		return ws.writeText(b) == nil
	}
	baseEnvelope := func() map[string]any {
		return map[string]any{
			"workspace_id":   wsID.String(),
			"resource":       map[string]any{"type": "run", "id": runID.String()},
			"correlation_id": run.TraceID.String(),
		}
	}

	sent := after
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-clientDone:
			return
		case <-ticker.C:
		}
		events, lerr := s.runtime.ListRunEvents(context.Background(), wsID, runID, sent)
		if lerr != nil {
			return
		}
		for _, ev := range events {
			env := baseEnvelope()
			env["id"] = fmt.Sprint(ev.ID)
			env["type"] = mapRunEventType(ev.EventType)
			env["sequence"] = ev.SequenceNo
			env["occurred_at"] = ev.CreatedAt.UTC().Format(time.RFC3339)
			env["data"] = ev.Payload
			if !send(env) {
				return
			}
			sent = ev.SequenceNo
		}
		if !run.Status.IsTerminal() {
			fresh, ferr := s.runtime.GetRun(context.Background(), wsID, runID)
			if ferr != nil {
				return
			}
			run = fresh
			continue
		}
		if len(events) > 0 {
			continue // drain remaining events before the terminal frame
		}
		env := baseEnvelope()
		env["id"] = uuid.NewString()
		env["type"] = runTerminalEventType(run.Status)
		env["sequence"] = sent
		env["occurred_at"] = time.Now().UTC().Format(time.RFC3339)
		env["data"] = map[string]any{"status": string(run.Status)}
		_ = send(env)
		_ = ws.writeClose()
		return
	}
}
