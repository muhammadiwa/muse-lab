package muse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// museChatStream implements ports.ExecutionStream over the Noise
// gateway chat protocol (S702): subscribe, /chat/stream, then NDJSON
// delta events (delta.text_append token events; message_done settle
// and idle agent.status completion, mirroring the reference stream
// loop). Approval activity surfaces as an honest approval_required
// error (S704 sentinel decide/resume is not yet wired).

const (
	chatHardCap     = 240 * time.Second
	chatIdleInitial = 90 * time.Second
	chatIdleReset   = 75 * time.Second
	chatSettleDelay = 2 * time.Second
	chatReadSlice   = 2500 * time.Millisecond
)

type museChatStream struct {
	conn         *noiseConn
	hardDeadline time.Time
	idleDeadline time.Time

	replyText      string
	curMsgHasText  bool
	needParaSep    bool
	sawMessageDone bool
	lastActivity   string
	settleDeadline *time.Time

	pending  []ports.ExecutionEvent
	finished bool

	// usage holds provider-reported token counts captured from stream
	// payloads (delta.message_done / agent.status). The Muse gateway
	// protocol observed so far does not send token counts, so this
	// stays empty in practice and the done event reports no usage —
	// never a fabricated number. If a payload ever carries explicit
	// token fields, they are captured verbatim here and persisted to
	// task_runs.usage by the worker.
	usage map[string]any

	// fetchPending verifies a pending sentinel approval; injected in
	// tests, bound to the connection in production.
	fetchPending      func() (string, string, bool)
	emittedApprovalID string
}

func newMuseChatStream(conn *noiseConn, prompt string, timeout time.Duration, nodeID string) (*museChatStream, error) {
	subBody, _ := json.Marshal(map[string]any{"delta_stream": true})
	if err := conn.sendRequest(1, serviceDaemon, "POST", "/chat/subscribe", subBody); err != nil {
		return nil, err
	}
	if strings.TrimSpace(nodeID) == "" {
		nodeID = uuid.NewString()
	}
	chatBody, _ := json.Marshal(map[string]any{
		"items":        []any{map[string]any{"type": "text", "text": prompt}},
		"node_id":      nodeID,
		"capabilities": []string{"delta_stream"},
	})
	streamSID := conn.allocStreamID()
	if err := conn.sendRequest(streamSID, serviceDaemon, "POST", "/chat/stream", chatBody); err != nil {
		return nil, err
	}
	hard := chatHardCap
	if timeout > 0 && timeout < hard {
		hard = timeout
	}
	now := time.Now()
	return &museChatStream{
		conn:         conn,
		hardDeadline: now.Add(hard),
		idleDeadline: now.Add(chatIdleInitial),
		fetchPending: conn.fetchPendingApprovalDetail,
	}, nil
}

// DecideMuseApproval pushes a user decision for a sentinel approval
// back to the Muse VM (S704 decide half). It opens a short Noise
// connection, calls POST /approvals/{id}/decide on the sentinel
// service, and closes. The kill switch applies.
func (a *Adapter) DecideMuseApproval(ctx context.Context, credential, approvalID, decision string) error {
	id := strings.TrimSpace(approvalID)
	if strings.TrimSpace(credential) == "" || id == "" ||
		strings.ContainsAny(id, "/?#\\") || strings.Contains(id, "..") {
		return domain.ErrInvalidInput
	}
	if !a.noiseEnabled {
		return errors.New("muse: noise execution disabled")
	}
	creds, outcome, ferr := a.FetchGatewayCreds(ctx, credential)
	if ferr != nil && errors.Is(ferr, domain.ErrProxyUnavailable) {
		// Sentinel decision is account traffic: fail-closed (M8-C).
		return ferr
	}
	if outcome != GatewayReady {
		return fmt.Errorf("muse: gateway creds outcome %s", outcome)
	}
	conn, err := connectNoise(ctx, creds)
	if err != nil {
		return err
	}
	defer conn.close()
	bodyMap := map[string]any{
		"approval_id":          id,
		"decision":             decision,
		"notification_channel": "ui",
	}
	if decision == "allow_always" || decision == "deny_always" {
		bodyMap["always_scope"] = "destination_domain"
		if decision == "allow_always" {
			bodyMap["allow_always_scope"] = "destination_domain"
		}
	}
	body, _ := json.Marshal(bodyMap)
	status, _, err := conn.unaryJSON(serviceSentinel, "POST", "/approvals/"+id+"/decide", body, 15*time.Second)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return domain.ErrUnauthenticated
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("muse: sentinel decide HTTP %d", status)
	}
	return nil
}

func (s *museChatStream) hasText() bool { return strings.TrimSpace(s.replyText) != "" }

func (s *museChatStream) queueDone() {
	usage := s.usage
	if usage == nil {
		usage = map[string]any{}
	}
	s.pending = append(s.pending, ports.ExecutionEvent{Kind: "done", Usage: usage})
	s.finished = true
}

// captureUsage extracts explicit token-count fields from one stream
// payload. Only known token keys count (total_tokens, input/output or
// prompt/completion pairs), looked up at the payload top level and
// inside a nested "usage" object. Quota/percent fields are not token
// counts and are deliberately ignored.
func (s *museChatStream) captureUsage(payload map[string]any) {
	keys := []string{"total_tokens", "input_tokens", "output_tokens",
		"prompt_tokens", "completion_tokens"}
	sources := []map[string]any{payload}
	if nested, ok := payload["usage"].(map[string]any); ok {
		sources = append(sources, nested)
	}
	for _, src := range sources {
		for _, key := range keys {
			if v, ok := src[key].(float64); ok && v >= 0 {
				if s.usage == nil {
					s.usage = map[string]any{}
				}
				s.usage[key] = v
			}
		}
	}
}

func (s *museChatStream) queueError(code string) {
	if s.finished {
		return
	}
	s.pending = append(s.pending, ports.ExecutionEvent{Kind: "error", Code: code})
	s.finished = true
}

func (s *museChatStream) emitToken(text string) {
	if text == "" {
		return
	}
	s.replyText += text
	s.pending = append(s.pending, ports.ExecutionEvent{Kind: "token", Text: text})
}

func (s *museChatStream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	for {
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		if s.finished {
			return ports.ExecutionEvent{}, errors.New("EOF")
		}
		if err := ctx.Err(); err != nil {
			s.conn.close()
			return ports.ExecutionEvent{}, err
		}
		now := time.Now()
		if s.settleDeadline != nil && !now.Before(*s.settleDeadline) {
			s.settleDeadline = nil
			if s.hasText() {
				s.queueDone()
				continue
			}
		}
		if !now.Before(s.idleDeadline) || !now.Before(s.hardDeadline) {
			if s.hasText() {
				s.queueDone()
			} else {
				s.queueError("timeout")
			}
			continue
		}
		if len(s.conn.subLines) > 0 {
			line := s.conn.subLines[0]
			s.conn.subLines = s.conn.subLines[1:]
			s.processLine(ctx, line)
			continue
		}
		readTimeout := chatReadSlice
		if s.settleDeadline != nil {
			if r := time.Until(*s.settleDeadline); r < readTimeout {
				readTimeout = r
			}
			if readTimeout < 10*time.Millisecond {
				readTimeout = 10 * time.Millisecond
			}
		}
		ev, err := s.conn.readNextEvent(readTimeout)
		if err != nil {
			if errors.Is(err, errReadTimeout) {
				continue
			}
			if s.hasText() && s.sawMessageDone {
				s.queueDone()
			} else {
				s.queueError("provider_unavailable")
			}
			continue
		}
		s.idleDeadline = time.Now().Add(chatIdleReset)
		if s.idleDeadline.After(s.hardDeadline) {
			s.idleDeadline = s.hardDeadline
		}
		switch ev.kind {
		case evResponse, evBodyChunk:
			s.conn.pushSubBytes(ev.body)
		case evReset:
			// Reference stream loop ignores resets while streaming.
		}
	}
}

func isIdleActivity(code string) bool {
	switch code {
	case "", "idle", "ready", "done", "completed", "finished", "stopped", "error", "failed", "online":
		return true
	}
	return false
}

func isApprovalActivity(code string) bool {
	return strings.Contains(code, "approv") || strings.Contains(code, "permission") ||
		strings.Contains(code, "consent") || strings.Contains(code, "confirm")
}

func payloadStr(payload map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := payload[k].(string); ok {
			return strings.ToLower(strings.TrimSpace(v))
		}
	}
	return ""
}

// messageDonePendingWork mirrors muse_message_done_has_pending_work.
func messageDonePendingWork(payload map[string]any) bool {
	stop := payloadStr(payload, "stop_reason", "finish_reason")
	switch stop {
	case "tool_use", "tool_calls", "requires_action", "approval":
		return true
	}
	switch payloadStr(payload, "status") {
	case "waiting_approval", "pending_approval", "in_progress", "running":
		return true
	}
	if arr, ok := payload["actions"].([]any); ok && len(arr) > 0 {
		return true
	}
	if msgs := transcriptMessages(payload); msgs != nil {
		for i := len(msgs) - 1; i >= 0; i-- {
			m, _ := msgs[i].(map[string]any)
			if m == nil {
				continue
			}
			role, _ := m["role"].(string)
			if role != "assistant" {
				continue
			}
			if parts, ok := m["content"].([]any); ok {
				for _, p := range parts {
					pm, _ := p.(map[string]any)
					if pm == nil {
						continue
					}
					t, _ := pm["type"].(string)
					switch strings.ToLower(t) {
					case "tool_use", "tool_call", "approval", "permission", "egress_approval":
						return true
					}
				}
			}
			break
		}
	}
	return false
}

func transcriptMessages(payload map[string]any) []any {
	tr, _ := payload["transcript"].(map[string]any)
	if tr == nil {
		return nil
	}
	msgs, _ := tr["messages"].([]any)
	return msgs
}

// lastAssistantText extracts concatenated text parts of the last
// assistant transcript message (message_done fallback, reference).
func lastAssistantText(payload map[string]any) string {
	msgs := transcriptMessages(payload)
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m == nil {
			continue
		}
		role, _ := m["role"].(string)
		if role != "assistant" {
			continue
		}
		var sb strings.Builder
		if parts, ok := m["content"].([]any); ok {
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if pm == nil {
					continue
				}
				if t, ok := pm["text"].(string); ok {
					sb.WriteString(t)
				}
			}
		}
		return sb.String()
	}
	return ""
}

// verifyApproval mirrors the reference: keyword hits only become a
// real approval gate when the sentinel reports a pending approval.
// A verified approval is emitted as a synthetic muse.approval tool
// call so the worker parks the run into the EP-05 approval flow; the
// user's decision is pushed back to the sentinel by the application
// layer (DecideMuseApproval) before the run resumes (S704).
func (s *museChatStream) verifyApproval() {
	if s.fetchPending == nil {
		return
	}
	id, summary, found := s.fetchPending()
	if !found || id == "" || id == s.emittedApprovalID {
		return
	}
	s.emittedApprovalID = id
	if summary == "" {
		summary = "Persetujuan dari Muse VM"
	}
	s.pending = append(s.pending, ports.ExecutionEvent{
		Kind: "tool_call_req",
		ToolCall: &ports.ToolCallRequest{
			ID:   "muse-appr:" + id,
			Name: "muse.approval",
			Arguments: map[string]any{
				"approval_id": id,
				"summary":     summary,
			},
		},
	})
}

func (s *museChatStream) processLine(_ context.Context, line string) {
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return
	}
	evName, _ := ev["event"].(string)
	payload, _ := ev["payload"].(map[string]any)
	if payload == nil {
		payload = map[string]any{}
	}
	s.captureUsage(payload)
	switch evName {
	case "delta.message_start":
		s.curMsgHasText = false
		s.settleDeadline = nil
	case "delta.text_append":
		t, _ := payload["text"].(string)
		if t == "" {
			return
		}
		prefix := ""
		if s.needParaSep && s.hasText() {
			prefix = "\n\n"
			s.needParaSep = false
		}
		s.curMsgHasText = true
		s.settleDeadline = nil
		s.emitToken(prefix + t)
	case "delta.message_done":
		if !s.curMsgHasText {
			msgText := lastAssistantText(payload)
			if strings.TrimSpace(msgText) != "" && strings.TrimSpace(msgText) != strings.TrimSpace(s.replyText) {
				prefix := ""
				if s.hasText() {
					prefix = "\n\n"
				}
				s.emitToken(prefix + msgText)
			}
		}
		s.sawMessageDone = true
		s.curMsgHasText = false
		s.needParaSep = s.hasText()
		if s.hasText() {
			stillWorking := messageDonePendingWork(payload) ||
				(s.lastActivity != "" && !isIdleActivity(s.lastActivity) && s.lastActivity != "waiting_for_subagents")
			if stillWorking {
				s.settleDeadline = nil
			} else {
				d := time.Now().Add(chatSettleDelay)
				s.settleDeadline = &d
			}
		}
	case "agent.status":
		code := payloadStr(payload, "activity_code", "status")
		s.lastActivity = code
		if isApprovalActivity(code) {
			s.verifyApproval()
			return
		}
		if isIdleActivity(code) && s.sawMessageDone && s.hasText() {
			s.queueDone()
			return
		}
		if code != "" && code != "waiting_for_subagents" {
			s.settleDeadline = nil
		}
	default:
		low := strings.ToLower(evName)
		if strings.HasPrefix(low, "tool.") || strings.Contains(low, "tool_call") || strings.Contains(low, "tool_use") {
			s.settleDeadline = nil
		}
		isTerminalApproval := false
		for _, kw := range []string{"resolved", "approved", "denied", "auto_allow", "dismissed", "expired", "cancelled", "completed"} {
			if strings.Contains(low, kw) {
				isTerminalApproval = true
				break
			}
		}
		if !isTerminalApproval {
			for _, kw := range []string{"permission", "approval", "confirm", "consent", "authorize", "egress"} {
				if strings.Contains(low, kw) {
					s.verifyApproval()
					return
				}
			}
		}
	}
}
