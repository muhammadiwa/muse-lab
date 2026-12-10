package application

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Rooms (S601) ---

func roomSlugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteRune('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "room"
	}
	if len(slug) > 60 {
		slug = slug[:60]
	}
	return slug
}

type CreateRoomInput struct {
	WorkspaceID    uuid.UUID
	UserID         uuid.UUID
	Name           string
	Slug           string
	Description    string
	RoomType       string
	Visibility     string
	Settings       map[string]any
	MemberAgentIDs []uuid.UUID
}

func (u *RuntimeUseCase) CreateRoom(ctx context.Context, in CreateRoomInput) (*domain.Room, []domain.RoomMember, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, nil, domain.ErrInvalidInput
	}
	slug := strings.TrimSpace(strings.ToLower(in.Slug))
	if slug == "" {
		slug = roomSlugify(name)
	}
	visibility := strings.TrimSpace(in.Visibility)
	if visibility == "" {
		visibility = "private"
	}
	if visibility != "private" && visibility != "workspace" {
		return nil, nil, domain.ErrInvalidInput
	}
	settings := in.Settings
	if settings == nil {
		settings = map[string]any{}
	}
	room := &domain.Room{
		ID: uuid.New(), WorkspaceID: in.WorkspaceID, Name: name, Slug: slug,
		Description: nilIfEmpty(in.Description), RoomType: nilIfEmpty(in.RoomType),
		Visibility: visibility, Status: domain.RoomActive, Settings: settings,
		CreatedBy: &in.UserID,
	}
	if err := u.rooms.CreateRoom(ctx, room); err != nil {
		return nil, nil, err
	}
	if len(in.MemberAgentIDs) > 0 {
		members := make([]domain.RoomMember, 0, len(in.MemberAgentIDs))
		for _, id := range in.MemberAgentIDs {
			members = append(members, domain.RoomMember{
				WorkspaceID: in.WorkspaceID, RoomID: room.ID, AgentID: id, MemberRole: "member",
			})
		}
		if err := u.rooms.SetRoomMembers(ctx, in.WorkspaceID, room.ID, members); err != nil {
			return nil, nil, err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "room.created",
		ResourceType: "room", ResourceID: room.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"slug": slug},
	})
	members, err := u.rooms.ListRoomMembers(ctx, in.WorkspaceID, room.ID, false)
	if err != nil {
		return room, nil, nil
	}
	return room, members, nil
}

func (u *RuntimeUseCase) GetRoom(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Room, error) {
	return u.rooms.GetRoom(ctx, workspaceID, id)
}

func (u *RuntimeUseCase) ListRooms(ctx context.Context, workspaceID uuid.UUID) ([]domain.Room, error) {
	return u.rooms.ListRooms(ctx, workspaceID)
}

func (u *RuntimeUseCase) ListRoomsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Room], error) {
	return u.rooms.ListRoomsPaged(ctx, workspaceID, page)
}

type UpdateRoomInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	RoomID      uuid.UUID
	Name        *string
	Description *string
	Visibility  *string
	RoomType    *string
	Status      *string
	Settings    map[string]any
}

func (u *RuntimeUseCase) UpdateRoom(ctx context.Context, in UpdateRoomInput) (*domain.Room, error) {
	if in.Visibility != nil && *in.Visibility != "private" && *in.Visibility != "workspace" {
		return nil, domain.ErrInvalidInput
	}
	if in.Status != nil {
		switch domain.RoomStatus(*in.Status) {
		case domain.RoomActive, domain.RoomPaused:
		default:
			return nil, domain.ErrInvalidInput
		}
	}
	if err := u.rooms.UpdateRoom(ctx, in.WorkspaceID, in.RoomID, in.Name, in.Description, in.Visibility, in.RoomType, in.Status, in.Settings); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "room.updated",
		ResourceType: "room", ResourceID: in.RoomID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return u.rooms.GetRoom(ctx, in.WorkspaceID, in.RoomID)
}

func (u *RuntimeUseCase) ArchiveRoom(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	if err := u.rooms.ArchiveRoom(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "room.archived",
		ResourceType: "room", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

type RoomMemberInput struct {
	AgentID string
	Role    string
}

// SetRoomMembers replaces the room's agent membership set (S601). Agents
// absent from the list are deactivated and stop being mention targets.
func (u *RuntimeUseCase) SetRoomMembers(ctx context.Context, workspaceID, userID, roomID uuid.UUID, inputs []RoomMemberInput) ([]domain.RoomMember, error) {
	room, err := u.rooms.GetRoom(ctx, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	if room.ArchivedAt != nil {
		return nil, domain.ErrConflict
	}
	members := make([]domain.RoomMember, 0, len(inputs))
	seen := map[uuid.UUID]bool{}
	for _, in := range inputs {
		id, err := uuid.Parse(in.AgentID)
		if err != nil {
			return nil, domain.ErrInvalidInput
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		role := strings.TrimSpace(in.Role)
		if role == "" {
			role = "member"
		}
		if !domain.IsValidMemberRole(role) {
			return nil, domain.ErrInvalidInput
		}
		members = append(members, domain.RoomMember{
			WorkspaceID: workspaceID, RoomID: roomID, AgentID: id, MemberRole: role,
		})
	}
	if err := u.rooms.SetRoomMembers(ctx, workspaceID, roomID, members); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "room.members_updated",
		ResourceType: "room", ResourceID: roomID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"count": len(members)},
	})
	return u.rooms.ListRoomMembers(ctx, workspaceID, roomID, false)
}

func (u *RuntimeUseCase) ListRoomMembers(ctx context.Context, workspaceID, roomID uuid.UUID) ([]domain.RoomMember, error) {
	if _, err := u.rooms.GetRoom(ctx, workspaceID, roomID); err != nil {
		return nil, err
	}
	return u.rooms.ListRoomMembers(ctx, workspaceID, roomID, false)
}

var mentionPattern = regexp.MustCompile(`@([A-Za-z0-9_.\-]+)`)

// parseMentions extracts distinct mention tokens in first-seen order.
func parseMentions(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionPattern.FindAllStringSubmatch(body, -1) {
		token := strings.Trim(m[1], ".")
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return out
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

// resolveMentions maps mention tokens to validated active-member agent
// IDs. Unresolvable or ambiguous tokens are returned unresolved and are
// never dispatched from (S602).
func (u *RuntimeUseCase) resolveMentions(ctx context.Context, workspaceID uuid.UUID, members []domain.RoomMember, tokens []string) ([]uuid.UUID, []string) {
	active := make(map[uuid.UUID]domain.RoomMember, len(members))
	orderedIDs := make([]uuid.UUID, 0, len(members))
	for _, m := range members {
		if m.IsActive {
			active[m.AgentID] = m
			orderedIDs = append(orderedIDs, m.AgentID)
		}
	}
	agentsByID := map[uuid.UUID]*domain.Agent{}
	loadAgent := func(id uuid.UUID) *domain.Agent {
		if a, ok := agentsByID[id]; ok {
			return a
		}
		a, err := u.agents.Get(ctx, workspaceID, id)
		if err != nil {
			agentsByID[id] = nil
			return nil
		}
		agentsByID[id] = a
		return a
	}
	var resolved []uuid.UUID
	seenResolved := map[uuid.UUID]bool{}
	add := func(id uuid.UUID) {
		if !seenResolved[id] {
			seenResolved[id] = true
			resolved = append(resolved, id)
		}
	}
	var unresolved []string
	for _, token := range tokens {
		if strings.EqualFold(token, "team") {
			for _, id := range orderedIDs {
				add(id)
			}
			continue
		}
		var candidates []uuid.UUID
		seenCand := map[uuid.UUID]bool{}
		for _, id := range orderedIDs {
			a := loadAgent(id)
			if a == nil {
				continue
			}
			match := strings.EqualFold(a.Slug, token) || strings.EqualFold(a.DisplayName, token)
			if !match && a.ActiveVersionID != nil {
				if ver, verr := u.agents.Version(ctx, workspaceID, *a.ActiveVersionID); verr == nil {
					match = strings.EqualFold(ver.PersonaName, token)
				}
			}
			if match && !seenCand[id] {
				seenCand[id] = true
				candidates = append(candidates, id)
			}
		}
		if len(candidates) == 1 {
			add(candidates[0])
		} else {
			unresolved = append(unresolved, token)
		}
	}
	return resolved, unresolved
}

// --- Messages and dispatch (S601/S602/S604) ---

type PostMessageInput struct {
	WorkspaceID    uuid.UUID
	UserID         uuid.UUID
	RoomID         uuid.UUID
	Body           string
	TargetAgentIDs []uuid.UUID
	// AutoChannelRole optionally routes the message to the member with
	// the given role_key whose bound account has the lowest quota usage.
	AutoChannelRole string
	AttachmentIDs   []uuid.UUID
	ReplyToID       *uuid.UUID
	ExecutionMode   string
	IdempotencyKey  string
	CorrelationID   *uuid.UUID
}

type PostMessageResult struct {
	Message  *domain.Message
	Task     *domain.Task
	Runs     []domain.TaskRun
	Replayed bool
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// enabledRoomSharedSkills extracts enabled {name, content} entries from
// room settings.shared_skills, capped per skill for the frozen snapshot.
func enabledRoomSharedSkills(settings map[string]any) []any {
	raw, ok := settings["shared_skills"].([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if en, ok := m["enabled"].(bool); ok && !en {
			continue
		}
		name, _ := m["name"].(string)
		content, _ := m["content"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(content) == "" {
			continue
		}
		out = append(out, map[string]any{
			"name":    strings.TrimSpace(name),
			"content": truncateRunes(strings.TrimSpace(content), maxSharedSkillRunes),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (u *RuntimeUseCase) roomMemberRoles(ctx context.Context, workspaceID, roomID uuid.UUID, targets []uuid.UUID) map[string]any {
	members, err := u.rooms.ListRoomMembers(ctx, workspaceID, roomID, false)
	if err != nil {
		return nil
	}
	roleByAgent := make(map[uuid.UUID]string, len(members))
	for _, m := range members {
		roleByAgent[m.AgentID] = m.MemberRole
	}
	out := make(map[string]any, len(targets))
	for _, tid := range targets {
		if r, ok := roleByAgent[tid]; ok && r != "" {
			out[tid.String()] = r
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// roomHistoryMessages freezes the latest room messages (before the new
// one) as a transcript for buildContext. Best-effort: failures yield no
// history rather than blocking dispatch.
func (u *RuntimeUseCase) roomHistoryMessages(ctx context.Context, workspaceID, roomID, excludeID uuid.UUID) []any {
	rows, err := u.rooms.ListMessagesBefore(ctx, workspaceID, roomID, nil, nil, 30)
	if err != nil {
		return nil
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	names := make(map[uuid.UUID]string)
	out := make([]any, 0, len(rows))
	for _, m := range rows {
		if m.ID == excludeID {
			continue
		}
		content := truncateRunes(strings.TrimSpace(m.Content), 1000)
		if content == "" {
			continue
		}
		role := "user"
		switch m.SenderType {
		case "agent":
			role = "agent"
			if m.SenderAgentID != nil {
				name, ok := names[*m.SenderAgentID]
				if !ok {
					name = "agent"
					if a, gerr := u.agents.Get(ctx, workspaceID, *m.SenderAgentID); gerr == nil && a.DisplayName != "" {
						name = a.DisplayName
					}
					names[*m.SenderAgentID] = name
				}
				role = name
			}
		case "system", "tool":
			role = m.SenderType
		}
		out = append(out, map[string]any{"role": role, "content": content})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// autoChannelCandidate is one member agent considered for auto routing.
type autoChannelCandidate struct {
	AgentID     uuid.UUID
	Order       int
	PercentUsed *float64
}

// pickAutoChannelCandidate chooses the candidate whose bound account has
// the lowest quota usage. Exhausted accounts (>=100) are ineligible;
// unknown usage scores neutral (50) so it never beats a known low usage
// but still wins over exhausted accounts. Ties break by member order.
func pickAutoChannelCandidate(cands []autoChannelCandidate) *uuid.UUID {
	var best *autoChannelCandidate
	bestScore := 0.0
	for i := range cands {
		c := &cands[i]
		score := 50.0
		if c.PercentUsed != nil {
			if *c.PercentUsed >= 100 {
				continue
			}
			score = *c.PercentUsed
		}
		if best == nil || score < bestScore || (score == bestScore && c.Order < best.Order) {
			best = c
			bestScore = score
		}
	}
	if best == nil {
		return nil
	}
	id := best.AgentID
	return &id
}

func (u *RuntimeUseCase) pickAutoChannelAgent(ctx context.Context, workspaceID uuid.UUID, members []domain.RoomMember, role string) (*uuid.UUID, error) {
	want := strings.ToLower(strings.TrimSpace(role))
	cands := make([]autoChannelCandidate, 0, len(members))
	for i, m := range members {
		a, err := u.agents.Get(ctx, workspaceID, m.AgentID)
		if err != nil {
			return nil, err
		}
		if a.RoleKey == nil || strings.ToLower(strings.TrimSpace(*a.RoleKey)) != want {
			continue
		}
		cand := autoChannelCandidate{AgentID: m.AgentID, Order: i}
		if _, acc, rerr := u.agents.ResolveBinding(ctx, workspaceID, m.AgentID); rerr == nil && acc != nil {
			if p, ok := acc.QuotaSnapshot["percent_used"].(float64); ok {
				v := p
				cand.PercentUsed = &v
			}
		}
		cands = append(cands, cand)
	}
	return pickAutoChannelCandidate(cands), nil
}

func resolveDispatchMode(raw string, targetCount int) (domain.ExecutionMode, error) {
	mode := domain.ExecutionMode(strings.TrimSpace(raw))
	if mode == "" {
		if targetCount <= 1 {
			return domain.ExecSingle, nil
		}
		return domain.ExecParallel, nil
	}
	if !mode.IsValid() {
		return "", domain.ErrInvalidInput
	}
	return mode, nil
}

// dispatchRoomTask creates one task plus one child run per target agent
// with frozen active versions. Sequential modes chain runs through
// parent_run_id so the executor gates each stage on its predecessor.
func (u *RuntimeUseCase) dispatchRoomTask(ctx context.Context, workspaceID, userID uuid.UUID, room *domain.Room, messageID uuid.UUID, prompt string, targets []uuid.UUID, mode domain.ExecutionMode, attachmentFiles []domain.RoomFile) ([]domain.Task, []domain.TaskRun, error) {
	agentsByID := make(map[uuid.UUID]*domain.Agent, len(targets))
	for _, id := range targets {
		a, err := u.agents.Get(ctx, workspaceID, id)
		if err != nil {
			return nil, nil, err
		}
		if a.ArchivedAt != nil || a.ActiveVersionID == nil {
			return nil, nil, domain.ErrConflict
		}
		agentsByID[id] = a
	}
	if mode == domain.ExecSequentialReview && len(targets) < 2 {
		return nil, nil, domain.ErrInvalidInput
	}
	taskID := uuid.New()
	input := map[string]any{
		"prompt":     prompt,
		"room_id":    room.ID.String(),
		"message_id": messageID.String(),
	}
	// Freeze room shared context into the task so every child run sees the
	// same snapshot: brief, enabled shared skills, per-agent member roles,
	// recent room history (the local continuity form), and attachment
	// refs. Provider-side continuity additionally reuses the bound
	// gateway node lane per (agent, account) at execution time (§12.21);
	// cross-stream recall is a lane-reuse hypothesis with a fresh-lane
	// fallback, not a proven gateway guarantee.
	if brief, ok := room.Settings["brief"].(string); ok && strings.TrimSpace(brief) != "" {
		input["shared_context"] = truncateRunes(strings.TrimSpace(brief), maxSharedContextRunes)
	}
	if skills := enabledRoomSharedSkills(room.Settings); len(skills) > 0 {
		input["shared_skills"] = skills
	}
	if roles := u.roomMemberRoles(ctx, workspaceID, room.ID, targets); len(roles) > 0 {
		input["member_roles"] = roles
	}
	if hist := u.roomHistoryMessages(ctx, workspaceID, room.ID, messageID); len(hist) > 0 {
		input["messages"] = hist
	}
	if refs := u.freezeAttachmentRefs(ctx, workspaceID, attachmentFiles); len(refs) > 0 {
		input["files"] = refs
	}
	task := &domain.Task{
		ID:            taskID,
		WorkspaceID:   workspaceID,
		RoomID:        &room.ID,
		Title:         truncateRunes(strings.TrimSpace(prompt), 80),
		Input:         input,
		CreatedBy:     &userID,
		Status:        domain.TaskQueued,
		ExecutionMode: mode,
	}
	if len(targets) == 1 {
		task.AssignedAgentID = &targets[0]
	}
	chain := mode == domain.ExecSequentialReview || mode == domain.ExecA2ARelay
	runs := make([]domain.TaskRun, len(targets))
	var prevID *uuid.UUID
	for i, tid := range targets {
		run := domain.TaskRun{
			ID:             uuid.New(),
			WorkspaceID:    workspaceID,
			TaskID:         taskID,
			AgentID:        tid,
			AgentVersionID: *agentsByID[tid].ActiveVersionID,
			RunNo:          i + 1,
			Status:         domain.RunQueued,
			TraceID:        traceUUIDFrom(ctx),
		}
		if chain && prevID != nil {
			pid := *prevID
			run.ParentRunID = &pid
		}
		runs[i] = run
		prevID = &runs[i].ID
	}
	if err := u.runtime.CreateTaskWithRun(ctx, task, &runs[0]); err != nil {
		return nil, nil, err
	}
	for i := 1; i < len(runs); i++ {
		if err := u.runtime.CreateRun(ctx, &runs[i]); err != nil {
			return nil, nil, err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "room.dispatched",
		ResourceType: "task", ResourceID: taskID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"room_id": room.ID.String(), "mode": string(mode), "targets": len(targets)},
	})
	return []domain.Task{*task}, runs, nil
}

func (u *RuntimeUseCase) postMessageReplay(ctx context.Context, workspaceID uuid.UUID, msg *domain.Message) (*PostMessageResult, error) {
	res := &PostMessageResult{Message: msg, Replayed: true}
	if taskIDStr, ok := msg.Metadata["task_id"].(string); ok {
		if taskID, err := uuid.Parse(taskIDStr); err == nil {
			if task, terr := u.runtime.GetTask(ctx, workspaceID, taskID); terr == nil {
				res.Task = task
				if runs, rerr := u.runtime.ListRunsByTask(ctx, workspaceID, taskID); rerr == nil {
					res.Runs = runs
				}
			}
		}
	}
	return res, nil
}

// PostMessage stores a validated message and dispatches child runs to the
// resolved targets (explicit IDs, validated mentions, reply inheritance,
// or @team/broadcast to all active agent members).
func (u *RuntimeUseCase) PostMessage(ctx context.Context, in PostMessageInput) (*PostMessageResult, error) {
	room, err := u.rooms.GetRoom(ctx, in.WorkspaceID, in.RoomID)
	if err != nil {
		return nil, err
	}
	if room.ArchivedAt != nil || room.Status == domain.RoomArchived {
		return nil, domain.ErrConflict
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len([]rune(body)) > 20000 {
		return nil, domain.ErrInvalidInput
	}
	var parent *domain.Message
	if in.ReplyToID != nil {
		parent, err = u.rooms.GetMessage(ctx, in.WorkspaceID, in.RoomID, *in.ReplyToID)
		if err != nil {
			return nil, err
		}
	}
	if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
		if existing, err := u.rooms.GetMessageByIdempotencyKey(ctx, in.WorkspaceID, in.RoomID, key); err == nil {
			return u.postMessageReplay(ctx, in.WorkspaceID, existing)
		}
	}
	correlation := uuid.New()
	if in.CorrelationID != nil && *in.CorrelationID != uuid.Nil {
		correlation = *in.CorrelationID
		if existing, err := u.rooms.GetMessageByCorrelation(ctx, in.WorkspaceID, correlation); err == nil {
			return u.postMessageReplay(ctx, in.WorkspaceID, existing)
		}
	}

	members, err := u.rooms.ListRoomMembers(ctx, in.WorkspaceID, in.RoomID, true)
	if err != nil {
		return nil, err
	}
	activeSet := make(map[uuid.UUID]bool, len(members))
	for _, m := range members {
		activeSet[m.AgentID] = true
	}

	var targets []uuid.UUID
	var unresolved []string
	var autoChannelRole string
	var autoChannelAgent *uuid.UUID
	switch {
	case len(in.TargetAgentIDs) > 0:
		seen := map[uuid.UUID]bool{}
		for _, id := range in.TargetAgentIDs {
			if !activeSet[id] {
				return nil, domain.ErrInvalidInput
			}
			if !seen[id] {
				seen[id] = true
				targets = append(targets, id)
			}
		}
	default:
		tokens := parseMentions(body)
		if len(tokens) > 0 {
			targets, unresolved = u.resolveMentions(ctx, in.WorkspaceID, members, tokens)
		} else if role := strings.TrimSpace(in.AutoChannelRole); role != "" {
			picked, perr := u.pickAutoChannelAgent(ctx, in.WorkspaceID, members, role)
			if perr != nil {
				return nil, perr
			}
			if picked == nil {
				return nil, domain.ErrConflict
			}
			targets = []uuid.UUID{*picked}
			autoChannelRole = role
			autoChannelAgent = picked
		} else if parent != nil {
			if rawIDs, ok := parent.Metadata["mentioned_agent_ids"].([]any); ok {
				for _, raw := range rawIDs {
					if s, ok := raw.(string); ok {
						if id, perr := uuid.Parse(s); perr == nil && activeSet[id] {
							targets = append(targets, id)
						}
					}
				}
			}
			if len(targets) == 0 {
				for _, m := range members {
					targets = append(targets, m.AgentID)
				}
			}
		} else {
			for _, m := range members {
				targets = append(targets, m.AgentID)
			}
		}
	}

	mode, err := resolveDispatchMode(in.ExecutionMode, len(targets))
	if err != nil {
		return nil, err
	}

	messageID := uuid.New()
	var task *domain.Task
	var runs []domain.TaskRun
	attachmentFiles, err := u.validatePostAttachments(ctx, in.WorkspaceID, in.RoomID, in.AttachmentIDs)
	if err != nil {
		return nil, err
	}
	status := "sent"
	if len(targets) > 0 {
		tasks, childRuns, derr := u.dispatchRoomTask(ctx, in.WorkspaceID, in.UserID, room, messageID, body, targets, mode, attachmentFiles)
		if derr != nil {
			return nil, derr
		}
		task = &tasks[0]
		runs = childRuns
		status = "queued"
	}

	metadata := map[string]any{
		"mentioned_agent_ids": uuidStrings(targets),
		"mention_unresolved":  unresolved,
	}
	if task != nil {
		metadata["task_id"] = task.ID.String()
	}
	if autoChannelRole != "" {
		metadata["auto_routed_channel"] = autoChannelRole
		if autoChannelAgent != nil {
			metadata["auto_routed_agent_id"] = autoChannelAgent.String()
		}
	}
	if len(attachmentFiles) > 0 {
		metadata["attachments"] = attachmentMetadata(attachmentFiles)
	}
	msg := &domain.Message{
		ID: messageID, WorkspaceID: in.WorkspaceID, RoomID: in.RoomID, ThreadID: in.ReplyToID,
		SenderType: "user", SenderUserID: &in.UserID, Content: body,
		Status: status, Metadata: metadata, CorrelationID: correlation,
		IdempotencyKey: keyPtr(in.IdempotencyKey),
	}
	if err := u.rooms.CreateMessage(ctx, msg); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
				if existing, gerr := u.rooms.GetMessageByIdempotencyKey(ctx, in.WorkspaceID, in.RoomID, key); gerr == nil {
					return u.postMessageReplay(ctx, in.WorkspaceID, existing)
				}
			}
			if existing, gerr := u.rooms.GetMessageByCorrelation(ctx, in.WorkspaceID, correlation); gerr == nil {
				return u.postMessageReplay(ctx, in.WorkspaceID, existing)
			}
		}
		return nil, err
	}
	if len(attachmentFiles) > 0 {
		ids := make([]uuid.UUID, 0, len(attachmentFiles))
		for _, f := range attachmentFiles {
			ids = append(ids, f.ID)
		}
		if err := u.rooms.LinkRoomFilesToMessage(ctx, in.WorkspaceID, in.RoomID, msg.ID, ids); err != nil {
			return nil, err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "message.created",
		ResourceType: "message", ResourceID: msg.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{
			"room_id": in.RoomID.String(), "targets": len(targets), "unresolved": len(unresolved),
		},
	})
	return &PostMessageResult{Message: msg, Task: task, Runs: runs}, nil
}

// --- Message timeline & activity ---

func encodeRoomCursor(at time.Time, id uuid.UUID) string {
	raw := fmt.Sprintf("%d|%s", at.UnixNano(), id.String())
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeRoomCursor(cursor string) (*time.Time, *uuid.UUID, error) {
	rawBytes, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, nil, domain.ErrInvalidInput
	}
	parts := strings.SplitN(string(rawBytes), "|", 2)
	if len(parts) != 2 {
		return nil, nil, domain.ErrInvalidInput
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil, nil, domain.ErrInvalidInput
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return nil, nil, domain.ErrInvalidInput
	}
	at := time.Unix(0, nanos).UTC()
	return &at, &id, nil
}

func (u *RuntimeUseCase) ListMessages(ctx context.Context, workspaceID, roomID uuid.UUID, cursor string, limit int) ([]domain.Message, string, error) {
	if _, err := u.rooms.GetRoom(ctx, workspaceID, roomID); err != nil {
		return nil, "", err
	}
	var afterAt *time.Time
	var afterID *uuid.UUID
	if strings.TrimSpace(cursor) != "" {
		at, id, err := decodeRoomCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		afterAt, afterID = at, id
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	msgs, err := u.rooms.ListMessages(ctx, workspaceID, roomID, afterAt, afterID, limit)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(msgs) == limit {
		last := msgs[len(msgs)-1]
		next = encodeRoomCursor(last.CreatedAt, last.ID)
	}
	return msgs, next, nil
}

// ListMessagesBefore returns the page of messages immediately older than
// the cursor in ascending timeline order. The sentinel cursor "latest"
// returns the newest page. hasMore reports whether older messages exist
// beyond the returned page.
func (u *RuntimeUseCase) ListMessagesBefore(ctx context.Context, workspaceID, roomID uuid.UUID, beforeCursor string, limit int) ([]domain.Message, bool, error) {
	if _, err := u.rooms.GetRoom(ctx, workspaceID, roomID); err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var beforeAt *time.Time
	var beforeID *uuid.UUID
	if c := strings.TrimSpace(beforeCursor); c != "" && c != "latest" {
		at, id, err := decodeRoomCursor(c)
		if err != nil {
			return nil, false, err
		}
		beforeAt, beforeID = at, id
	}
	rows, err := u.rooms.ListMessagesBefore(ctx, workspaceID, roomID, beforeAt, beforeID, limit+1)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, hasMore, nil
}

// LatestRoomMessage returns the newest message in a room, or
// domain.ErrNotFound when the room has no messages yet.
func (u *RuntimeUseCase) LatestRoomMessage(ctx context.Context, workspaceID, roomID uuid.UUID) (*domain.Message, error) {
	return u.rooms.LatestRoomMessage(ctx, workspaceID, roomID)
}

func (u *RuntimeUseCase) ListRoomActivity(ctx context.Context, workspaceID, roomID uuid.UUID, limit int) ([]domain.RunEvent, error) {
	if _, err := u.rooms.GetRoom(ctx, workspaceID, roomID); err != nil {
		return nil, err
	}
	events, err := u.rooms.ListRoomActivity(ctx, workspaceID, roomID, limit)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

// ListRoomActivityPaged returns one page in display (ascending) order;
// the repository reads newest-first pages, so each page is reversed here.
func (u *RuntimeUseCase) ListRoomActivityPaged(ctx context.Context, workspaceID, roomID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error) {
	if _, err := u.rooms.GetRoom(ctx, workspaceID, roomID); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	res, err := u.rooms.ListRoomActivityPaged(ctx, workspaceID, roomID, page)
	if err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	for i, j := 0, len(res.Items)-1; i < j; i, j = i+1, j-1 {
		res.Items[i], res.Items[j] = res.Items[j], res.Items[i]
	}
	return res, nil
}
