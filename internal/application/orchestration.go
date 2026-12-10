package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// maxReviewRevisions bounds automatic revision loops in sequential
// review orchestration (S604): a failed review spawns at most this many
// stage-1 revisions before the task stays failed.
const maxReviewRevisions = 2

// sanitizeResultText redacts secret-bearing lines from a previous
// stage's result before it enters the next stage's prompt (S604).
func sanitizeResultText(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lower := strings.ToLower(line)
		for _, marker := range secretKeyMarkers {
			if strings.Contains(lower, marker) {
				lines[i] = "[baris diredaksi]"
				break
			}
		}
	}
	return truncateRunes(strings.Join(lines, "\n"), 4000)
}

func parentOutcomeNote(parent *domain.TaskRun) string {
	switch parent.Status {
	case domain.RunSucceeded:
		result := ""
		if parent.ResultSummary != nil {
			result = *parent.ResultSummary
		}
		return "Hasil tahap sebelumnya (disanitasi):\n" + sanitizeResultText(result)
	case domain.RunFailed:
		code := ""
		if parent.ErrorCode != nil {
			code = *parent.ErrorCode
		}
		return "Tahap sebelumnya gagal (error_code: " + code + "). Lanjutkan dengan hati-hati."
	case domain.RunCancelled:
		return "Tahap sebelumnya dibatalkan."
	default:
		return "Tahap sebelumnya belum selesai."
	}
}

func containsSecretPayload(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for key, val := range t {
			lower := strings.ToLower(key)
			for _, marker := range secretKeyMarkers {
				if strings.Contains(lower, marker) {
					if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
						return true
					}
					if val != nil {
						if _, isStr := val.(string); !isStr {
							return true
						}
					}
				}
			}
			if containsSecretPayload(val) {
				return true
			}
		}
	case []any:
		for _, val := range t {
			if containsSecretPayload(val) {
				return true
			}
		}
	case string:
		lower := strings.ToLower(t)
		for _, marker := range []string{"bearer ", "cookie:", "password=", "passwd=", "secret=", "token=", "api_key="} {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
}

// --- A2A relay (S603) ---

type PostRelayInput struct {
	WorkspaceID      uuid.UUID
	UserID           uuid.UUID
	RoomID           uuid.UUID
	MessageID        uuid.UUID
	CorrelationID    *uuid.UUID
	TaskID           *uuid.UUID
	SenderAgentID    uuid.UUID
	RecipientAgentID uuid.UUID
	Intent           string
	HopCount         int
	MaxHops          int
	TTLSeconds       int
	Payload          map[string]any
}

type PostRelayResult struct {
	Relay   *domain.RoomRelay
	Deduped bool
	Message *domain.Message
	Run     *domain.TaskRun
	Task    *domain.Task
}

// PostRelay validates and records one A2A relay (S603). Policy rejects
// (hop limit, expired TTL, loop, permission escalation, secret payload,
// non-member, recipient not ready) are recorded durably; a repeated
// message_id returns the original record without re-executing.
func (u *RuntimeUseCase) PostRelay(ctx context.Context, in PostRelayInput) (*PostRelayResult, error) {
	room, err := u.rooms.GetRoom(ctx, in.WorkspaceID, in.RoomID)
	if err != nil {
		return nil, err
	}
	if room.ArchivedAt != nil || room.Status == domain.RoomArchived {
		return nil, domain.ErrConflict
	}
	if in.MessageID == uuid.Nil || in.SenderAgentID == uuid.Nil || in.RecipientAgentID == uuid.Nil {
		return nil, domain.ErrInvalidInput
	}
	if existing, err := u.rooms.GetRelayByMessageID(ctx, in.WorkspaceID, in.MessageID); err == nil {
		return u.relayResult(ctx, in.WorkspaceID, existing, true), nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	intent := domain.RelayIntent(strings.TrimSpace(in.Intent))
	if intent == "" {
		intent = domain.RelayIntentDelegate
	}
	if !intent.IsValid() {
		return nil, domain.ErrInvalidInput
	}
	correlation := uuid.New()
	if in.CorrelationID != nil && *in.CorrelationID != uuid.Nil {
		correlation = *in.CorrelationID
	}
	maxHops := in.MaxHops
	if maxHops <= 0 {
		if v := policyInt(room.Settings, "max_hops", 0); v > 0 {
			maxHops = v
		} else {
			maxHops = 4
		}
	}
	hop := in.HopCount
	if hop < 1 {
		hop = 1
	}
	expiresAt := time.Now().Add(time.Duration(in.TTLSeconds) * time.Second)
	payload := in.Payload
	if payload == nil {
		payload = map[string]any{}
	}

	members, err := u.rooms.ListRoomMembers(ctx, in.WorkspaceID, in.RoomID, true)
	if err != nil {
		return nil, err
	}
	memberByID := make(map[uuid.UUID]domain.RoomMember, len(members))
	for _, m := range members {
		memberByID[m.AgentID] = m
	}
	priors, err := u.rooms.ListRelaysByCorrelation(ctx, in.WorkspaceID, correlation)
	if err != nil {
		return nil, err
	}
	var chain []string
	inChain := map[string]bool{}
	appendChain := func(id uuid.UUID) {
		s := id.String()
		if !inChain[s] {
			inChain[s] = true
			chain = append(chain, s)
		}
	}
	for _, prior := range priors {
		appendChain(prior.SenderAgentID)
		appendChain(prior.RecipientAgentID)
	}
	appendChain(in.SenderAgentID)

	relay := &domain.RoomRelay{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, RoomID: in.RoomID,
		MessageID: in.MessageID, CorrelationID: correlation, TaskID: in.TaskID,
		SenderAgentID: in.SenderAgentID, RecipientAgentID: in.RecipientAgentID,
		Intent: intent, HopCount: hop, MaxHops: maxHops, ExpiresAt: expiresAt,
		Payload: redactMap(payload), Chain: chain, Status: "dispatched",
	}
	reject := func(reason string) (*PostRelayResult, error) {
		relay.Status = "rejected"
		relay.Reason = &reason
		if reason == "secret_in_payload" {
			relay.Payload = nil
		}
		if cerr := u.rooms.CreateRoomRelay(ctx, relay); cerr != nil {
			if errors.Is(cerr, domain.ErrConflict) {
				if existing, gerr := u.rooms.GetRelayByMessageID(ctx, in.WorkspaceID, in.MessageID); gerr == nil {
					return u.relayResult(ctx, in.WorkspaceID, existing, true), nil
				}
			}
			return nil, cerr
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &in.WorkspaceID,
			ActorType:   "user", ActorID: in.UserID.String(), Action: "relay.rejected",
			ResourceType: "room_relay", ResourceID: relay.ID.String(), Result: "denied",
			TraceID:  TraceIDFrom(ctx),
			Metadata: map[string]any{"reason": reason, "message_id": in.MessageID.String()},
		})
		return &PostRelayResult{Relay: relay}, nil
	}

	if containsSecretPayload(payload) {
		return reject("secret_in_payload")
	}
	if in.TTLSeconds <= 0 || !time.Now().Before(expiresAt) {
		return reject("ttl_expired")
	}
	if hop > maxHops {
		return reject("hop_limit_exceeded")
	}
	senderMember, senderOK := memberByID[in.SenderAgentID]
	recipientMember, recipientOK := memberByID[in.RecipientAgentID]
	_ = senderMember
	if !senderOK || !recipientOK {
		return reject("not_room_member")
	}
	if raw, present := payload["requested_permission"]; present {
		reqStr, _ := raw.(string)
		if !domain.IsValidMemberRole(reqStr) || domain.MemberRoleRank(reqStr) > domain.MemberRoleRank(recipientMember.MemberRole) {
			return reject("permission_escalation")
		}
	}
	if in.RecipientAgentID == in.SenderAgentID || inChain[in.RecipientAgentID.String()] {
		return reject("loop_detected")
	}
	recipientAgent, err := u.agents.Get(ctx, in.WorkspaceID, in.RecipientAgentID)
	if err != nil {
		return nil, err
	}
	if recipientAgent.ArchivedAt != nil || recipientAgent.ActiveVersionID == nil {
		return reject("recipient_not_ready")
	}

	bodyText, _ := payload["body"].(string)
	if strings.TrimSpace(bodyText) == "" {
		bodyText = fmt.Sprintf("Relay %s dari agen %s", string(intent), in.SenderAgentID.String()[:8])
	}
	messageID := uuid.New()
	var task *domain.Task
	var run *domain.TaskRun
	if in.TaskID != nil {
		existing, terr := u.runtime.GetTask(ctx, in.WorkspaceID, *in.TaskID)
		if terr != nil {
			return nil, terr
		}
		if existing.RoomID == nil || *existing.RoomID != in.RoomID {
			return nil, domain.ErrInvalidInput
		}
		existingRuns, lerr := u.runtime.ListRunsByTask(ctx, in.WorkspaceID, existing.ID)
		if lerr != nil {
			return nil, lerr
		}
		maxNo := 0
		var parentID *uuid.UUID
		for i := range existingRuns {
			if existingRuns[i].RunNo > maxNo {
				maxNo = existingRuns[i].RunNo
				pid := existingRuns[i].ID
				parentID = &pid
			}
		}
		newRun := &domain.TaskRun{
			ID: uuid.New(), WorkspaceID: in.WorkspaceID, TaskID: existing.ID,
			AgentID: in.RecipientAgentID, AgentVersionID: *recipientAgent.ActiveVersionID,
			ParentRunID: parentID, RunNo: maxNo + 1, Status: domain.RunQueued,
			TraceID: traceUUIDFrom(ctx),
		}
		if cerr := u.runtime.CreateRun(ctx, newRun); cerr != nil {
			return nil, cerr
		}
		task = existing
		run = newRun
	} else {
		tasks, runs, derr := u.dispatchRoomTask(ctx, in.WorkspaceID, in.UserID, room, messageID, bodyText, []uuid.UUID{in.RecipientAgentID}, domain.ExecA2ARelay, nil)
		if derr != nil {
			return nil, derr
		}
		task = &tasks[0]
		run = &runs[0]
	}

	relay.TaskID = &task.ID
	relay.RunID = &run.ID
	if !inChain[in.RecipientAgentID.String()] {
		chain = append(chain, in.RecipientAgentID.String())
		relay.Chain = chain
	}
	msg := &domain.Message{
		ID: messageID, WorkspaceID: in.WorkspaceID, RoomID: in.RoomID,
		SenderType: "agent", SenderAgentID: &in.SenderAgentID,
		Content: bodyText, Status: "queued",
		Metadata: map[string]any{
			"relay_id": relay.ID.String(), "correlation_id": correlation.String(),
			"mentioned_agent_ids": []string{in.RecipientAgentID.String()},
			"task_id":             task.ID.String(), "intent": string(intent),
		},
		CorrelationID: uuid.New(),
	}
	if err := u.rooms.CreateMessage(ctx, msg); err != nil {
		return nil, err
	}
	relay.RoomMessageID = &msg.ID
	if cerr := u.rooms.CreateRoomRelay(ctx, relay); cerr != nil {
		if errors.Is(cerr, domain.ErrConflict) {
			if existing, gerr := u.rooms.GetRelayByMessageID(ctx, in.WorkspaceID, in.MessageID); gerr == nil {
				return u.relayResult(ctx, in.WorkspaceID, existing, true), nil
			}
		}
		return nil, cerr
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "relay.dispatched",
		ResourceType: "room_relay", ResourceID: relay.ID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"message_id": in.MessageID.String(), "hop_count": hop},
	})
	return &PostRelayResult{Relay: relay, Message: msg, Run: run, Task: task}, nil
}

func (u *RuntimeUseCase) relayResult(ctx context.Context, workspaceID uuid.UUID, relay *domain.RoomRelay, deduped bool) *PostRelayResult {
	res := &PostRelayResult{Relay: relay, Deduped: deduped}
	if relay.RoomMessageID != nil {
		if msg, err := u.rooms.GetMessage(ctx, workspaceID, relay.RoomID, *relay.RoomMessageID); err == nil {
			res.Message = msg
		}
	}
	if relay.RunID != nil {
		if run, err := u.runtime.GetRun(ctx, workspaceID, *relay.RunID); err == nil {
			res.Run = run
		}
	}
	if relay.TaskID != nil {
		if task, err := u.runtime.GetTask(ctx, workspaceID, *relay.TaskID); err == nil {
			res.Task = task
		}
	}
	return res
}

// --- Sequential review continuation (S604) ---

func findRunByID(runs []domain.TaskRun, id uuid.UUID) *domain.TaskRun {
	for i := range runs {
		if runs[i].ID == id {
			return &runs[i]
		}
	}
	return nil
}

func (u *RuntimeUseCase) createChildRun(ctx context.Context, task *domain.Task, agentID uuid.UUID, parentID *uuid.UUID) error {
	agent, err := u.agents.Get(ctx, task.WorkspaceID, agentID)
	if err != nil || agent.ActiveVersionID == nil {
		return nil
	}
	runs, err := u.runtime.ListRunsByTask(ctx, task.WorkspaceID, task.ID)
	if err != nil {
		return err
	}
	maxNo := 0
	for _, r := range runs {
		if r.RunNo > maxNo {
			maxNo = r.RunNo
		}
	}
	run := &domain.TaskRun{
		ID: uuid.New(), WorkspaceID: task.WorkspaceID, TaskID: task.ID,
		AgentID: agentID, AgentVersionID: *agent.ActiveVersionID,
		ParentRunID: parentID, RunNo: maxNo + 1, Status: domain.RunQueued,
		TraceID: traceUUIDFrom(ctx),
	}
	return u.runtime.CreateRun(ctx, run)
}

func (u *RuntimeUseCase) updateRoomMessageStatus(ctx context.Context, task *domain.Task) {
	if task.RoomID == nil {
		return
	}
	msg, err := u.rooms.GetMessageByTaskID(ctx, task.WorkspaceID, task.ID)
	if err != nil {
		return
	}
	runs, err := u.runtime.ListRunsByTask(ctx, task.WorkspaceID, task.ID)
	if err != nil || len(runs) == 0 {
		return
	}
	allTerminal := true
	allSucceeded := true
	for _, r := range runs {
		if !r.Status.IsTerminal() {
			allTerminal = false
		}
		if r.Status != domain.RunSucceeded {
			allSucceeded = false
		}
	}
	if !allTerminal {
		return
	}
	status := "failed"
	if allSucceeded {
		status = "completed"
	}
	_ = u.rooms.UpdateMessageStatus(ctx, task.WorkspaceID, msg.ID, status)
}

// afterRunSucceeded continues sequential review: a succeeded revision
// (stage-1 agent re-run after a failed review) spawns its reviewer.
func (u *RuntimeUseCase) afterRunSucceeded(ctx context.Context, run *domain.TaskRun) {
	task, err := u.runtime.GetTask(ctx, run.WorkspaceID, run.TaskID)
	if err != nil {
		return
	}
	u.updateRoomMessageStatus(ctx, task)
	if task.ExecutionMode != domain.ExecSequentialReview {
		return
	}
	runs, err := u.runtime.ListRunsByTask(ctx, run.WorkspaceID, run.TaskID)
	if err != nil || len(runs) < 2 {
		return
	}
	stage1, reviewer := runs[0], runs[1]
	if run.AgentID == stage1.AgentID && run.ParentRunID != nil {
		if parent := findRunByID(runs, *run.ParentRunID); parent != nil && parent.AgentID == reviewer.AgentID {
			_ = u.createChildRun(ctx, task, reviewer.AgentID, &run.ID)
		}
	}
}

// afterRunFailed continues sequential review: a failed reviewer spawns a
// bounded stage-1 revision.
func (u *RuntimeUseCase) afterRunFailed(ctx context.Context, run *domain.TaskRun) {
	task, err := u.runtime.GetTask(ctx, run.WorkspaceID, run.TaskID)
	if err != nil {
		return
	}
	u.updateRoomMessageStatus(ctx, task)
	if task.ExecutionMode != domain.ExecSequentialReview {
		return
	}
	runs, err := u.runtime.ListRunsByTask(ctx, run.WorkspaceID, run.TaskID)
	if err != nil || len(runs) < 2 {
		return
	}
	stage1, reviewer := runs[0], runs[1]
	if run.AgentID != reviewer.AgentID || run.ParentRunID == nil {
		return
	}
	revisions := 0
	for i := range runs {
		if runs[i].ParentRunID != nil {
			if p := findRunByID(runs, *runs[i].ParentRunID); p != nil && p.AgentID == reviewer.AgentID {
				revisions++
			}
		}
	}
	if revisions >= maxReviewRevisions {
		if u.log != nil {
			u.log.Info("sequential review revision limit reached", "task_id", task.ID.String())
		}
		return
	}
	_ = u.createChildRun(ctx, task, stage1.AgentID, &run.ID)
}

// --- Orchestration summary / aggregator (S604) ---

type OrchestrationChild struct {
	RunID         uuid.UUID
	AgentID       uuid.UUID
	AgentName     string
	RunNo         int
	Status        domain.RunStatus
	ParentRunID   *uuid.UUID
	ResultSummary *string
	ErrorCode     *string
}

type OrchestrationSummary struct {
	Task        *domain.Task
	Mode        domain.ExecutionMode
	Children    []OrchestrationChild
	AllTerminal bool
	Summary     string
}

// OrchestrationSummary builds the per-agent attributed aggregate view of
// a task's child runs. The summary is composed deterministically from
// persisted child results — no extra model call is invented.
func (u *RuntimeUseCase) OrchestrationSummary(ctx context.Context, workspaceID, taskID uuid.UUID) (*OrchestrationSummary, error) {
	task, err := u.runtime.GetTask(ctx, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	runs, err := u.runtime.ListRunsByTask(ctx, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	out := &OrchestrationSummary{Task: task, Mode: task.ExecutionMode, AllTerminal: len(runs) > 0}
	var lines []string
	for i := range runs {
		r := &runs[i]
		name := r.AgentID.String()
		if agent, aerr := u.agents.Get(ctx, workspaceID, r.AgentID); aerr == nil {
			name = agent.DisplayName
		}
		if !r.Status.IsTerminal() {
			out.AllTerminal = false
		}
		out.Children = append(out.Children, OrchestrationChild{
			RunID: r.ID, AgentID: r.AgentID, AgentName: name, RunNo: r.RunNo,
			Status: r.Status, ParentRunID: r.ParentRunID,
			ResultSummary: r.ResultSummary, ErrorCode: r.ErrorCode,
		})
		line := fmt.Sprintf("%s: %s", name, string(r.Status))
		if r.ResultSummary != nil && strings.TrimSpace(*r.ResultSummary) != "" {
			line += " — " + truncateRunes(sanitizeResultText(*r.ResultSummary), 200)
		} else if r.ErrorCode != nil {
			line += " (" + *r.ErrorCode + ")"
		}
		lines = append(lines, line)
	}
	out.Summary = strings.Join(lines, "\n")
	return out, nil
}
