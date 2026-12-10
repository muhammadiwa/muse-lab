package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type createRoomRequest struct {
	Name           string         `json:"name"`
	Slug           string         `json:"slug,omitempty"`
	Description    string         `json:"description,omitempty"`
	RoomType       string         `json:"room_type,omitempty"`
	Visibility     string         `json:"visibility,omitempty"`
	Settings       map[string]any `json:"settings,omitempty"`
	MemberAgentIDs []string       `json:"member_agent_ids,omitempty"`
}

type updateRoomRequest struct {
	Name        *string        `json:"name,omitempty"`
	Description *string        `json:"description,omitempty"`
	Visibility  *string        `json:"visibility,omitempty"`
	RoomType    *string        `json:"room_type,omitempty"`
	Status      *string        `json:"status,omitempty"`
	Settings    map[string]any `json:"settings,omitempty"`
}

type setRoomMembersRequest struct {
	Members []struct {
		AgentID string `json:"agent_id"`
		Role    string `json:"role,omitempty"`
	} `json:"members"`
}

type roomMemberResponse struct {
	AgentID    uuid.UUID `json:"agent_id"`
	MemberRole string    `json:"member_role"`
	IsActive   bool      `json:"is_active"`
	JoinedAt   time.Time `json:"joined_at"`
}

func toRoomMemberResponses(in []domain.RoomMember) []roomMemberResponse {
	out := make([]roomMemberResponse, 0, len(in))
	for _, m := range in {
		out = append(out, roomMemberResponse{
			AgentID: m.AgentID, MemberRole: m.MemberRole, IsActive: m.IsActive, JoinedAt: m.JoinedAt,
		})
	}
	return out
}

type roomResponse struct {
	ID          uuid.UUID            `json:"id"`
	WorkspaceID uuid.UUID            `json:"workspace_id"`
	Name        string               `json:"name"`
	Slug        string               `json:"slug"`
	Description *string              `json:"description,omitempty"`
	RoomType    *string              `json:"room_type,omitempty"`
	Visibility  string               `json:"visibility"`
	Status      domain.RoomStatus    `json:"status"`
	Settings    map[string]any       `json:"settings"`
	CreatedBy   *uuid.UUID           `json:"created_by,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	MemberCount int                  `json:"member_count"`
	Members     []roomMemberResponse `json:"members,omitempty"`
	LastMessage *lastMessageResponse `json:"last_message,omitempty"`
}

type lastMessageResponse struct {
	Content       string     `json:"content"`
	SenderType    string     `json:"sender_type"`
	SenderAgentID *uuid.UUID `json:"sender_agent_id,omitempty"`
	Status        string     `json:"status"`
	CreatedAt     time.Time  `json:"created_at"`
}

func toLastMessageResponse(m *domain.Message) *lastMessageResponse {
	if m == nil {
		return nil
	}
	return &lastMessageResponse{
		Content: m.Content, SenderType: m.SenderType, SenderAgentID: m.SenderAgentID,
		Status: m.Status, CreatedAt: m.CreatedAt,
	}
}

func toRoomResponse(r *domain.Room) roomResponse {
	return roomResponse{
		ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Slug: r.Slug,
		Description: r.Description, RoomType: r.RoomType, Visibility: r.Visibility,
		Status: r.Status, Settings: r.Settings, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

type postMessageRequest struct {
	Body            string   `json:"body"`
	TargetAgentIDs  []string `json:"target_agent_ids,omitempty"`
	AutoChannelRole string   `json:"auto_channel_role,omitempty"`
	ExecutionMode   string   `json:"execution_mode,omitempty"`
	AttachmentIDs   []string `json:"attachment_ids,omitempty"`
	IdempotencyKey  string   `json:"idempotency_key,omitempty"`
	CorrelationID   string   `json:"correlation_id,omitempty"`
}

type roomFileResponse struct {
	ID           uuid.UUID  `json:"id"`
	RoomID       uuid.UUID  `json:"room_id"`
	MessageID    *uuid.UUID `json:"message_id,omitempty"`
	OriginalName string     `json:"original_name"`
	MimeType     string     `json:"mime_type"`
	SizeBytes    int64      `json:"size_bytes"`
	CreatedAt    time.Time  `json:"created_at"`
}

func toRoomFileResponse(f *domain.RoomFile) roomFileResponse {
	return roomFileResponse{
		ID: f.ID, RoomID: f.RoomID, MessageID: f.MessageID,
		OriginalName: f.OriginalName, MimeType: f.MimeType,
		SizeBytes: f.SizeBytes, CreatedAt: f.CreatedAt,
	}
}

type messageResponse struct {
	ID            uuid.UUID      `json:"id"`
	WorkspaceID   uuid.UUID      `json:"workspace_id"`
	RoomID        uuid.UUID      `json:"room_id"`
	ThreadID      *uuid.UUID     `json:"thread_id,omitempty"`
	SenderType    string         `json:"sender_type"`
	SenderUserID  *uuid.UUID     `json:"sender_user_id,omitempty"`
	SenderAgentID *uuid.UUID     `json:"sender_agent_id,omitempty"`
	Content       string         `json:"content"`
	Status        string         `json:"status"`
	Metadata      map[string]any `json:"metadata"`
	CorrelationID uuid.UUID      `json:"correlation_id"`
	CreatedAt     time.Time      `json:"created_at"`
}

func toMessageResponse(m *domain.Message) messageResponse {
	return messageResponse{
		ID: m.ID, WorkspaceID: m.WorkspaceID, RoomID: m.RoomID, ThreadID: m.ThreadID,
		SenderType: m.SenderType, SenderUserID: m.SenderUserID, SenderAgentID: m.SenderAgentID,
		Content: m.Content, Status: m.Status, Metadata: m.Metadata,
		CorrelationID: m.CorrelationID, CreatedAt: m.CreatedAt,
	}
}

func toMessageResponses(in []domain.Message) []messageResponse {
	out := make([]messageResponse, 0, len(in))
	for i := range in {
		out = append(out, toMessageResponse(&in[i]))
	}
	return out
}

type relayRequest struct {
	MessageID        string         `json:"message_id"`
	CorrelationID    string         `json:"correlation_id,omitempty"`
	TaskID           string         `json:"task_id,omitempty"`
	SenderAgentID    string         `json:"sender_agent_id"`
	RecipientAgentID string         `json:"recipient_agent_id"`
	Intent           string         `json:"intent,omitempty"`
	HopCount         int            `json:"hop_count,omitempty"`
	MaxHops          int            `json:"max_hops,omitempty"`
	TTLSeconds       int            `json:"ttl_seconds,omitempty"`
	Payload          map[string]any `json:"payload,omitempty"`
}

type relayResponse struct {
	ID               uuid.UUID          `json:"id"`
	RoomID           uuid.UUID          `json:"room_id"`
	MessageID        uuid.UUID          `json:"message_id"`
	CorrelationID    uuid.UUID          `json:"correlation_id"`
	TaskID           *uuid.UUID         `json:"task_id,omitempty"`
	RoomMessageID    *uuid.UUID         `json:"room_message_id,omitempty"`
	RunID            *uuid.UUID         `json:"run_id,omitempty"`
	SenderAgentID    uuid.UUID          `json:"sender_agent_id"`
	RecipientAgentID uuid.UUID          `json:"recipient_agent_id"`
	Intent           domain.RelayIntent `json:"intent"`
	HopCount         int                `json:"hop_count"`
	MaxHops          int                `json:"max_hops"`
	ExpiresAt        time.Time          `json:"expires_at"`
	Status           string             `json:"status"`
	Reason           *string            `json:"reason,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
}

func toRelayResponse(r *domain.RoomRelay) relayResponse {
	return relayResponse{
		ID: r.ID, RoomID: r.RoomID, MessageID: r.MessageID, CorrelationID: r.CorrelationID,
		TaskID: r.TaskID, RoomMessageID: r.RoomMessageID, RunID: r.RunID,
		SenderAgentID: r.SenderAgentID, RecipientAgentID: r.RecipientAgentID,
		Intent: r.Intent, HopCount: r.HopCount, MaxHops: r.MaxHops,
		ExpiresAt: r.ExpiresAt, Status: r.Status, Reason: r.Reason, CreatedAt: r.CreatedAt,
	}
}

type orchestrationChildResponse struct {
	RunID         uuid.UUID        `json:"run_id"`
	AgentID       uuid.UUID        `json:"agent_id"`
	AgentName     string           `json:"agent_name"`
	RunNo         int              `json:"run_no"`
	Status        domain.RunStatus `json:"status"`
	ParentRunID   *uuid.UUID       `json:"parent_run_id,omitempty"`
	ResultSummary *string          `json:"result_summary,omitempty"`
	ErrorCode     *string          `json:"error_code,omitempty"`
}
