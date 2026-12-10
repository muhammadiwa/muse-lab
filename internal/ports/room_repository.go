package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// RoomRepository persists rooms, agent membership, messages, and A2A
// relay records (EP-06).
type RoomRepository interface {
	CreateRoom(ctx context.Context, r *domain.Room) error
	GetRoom(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Room, error)
	ListRooms(ctx context.Context, workspaceID uuid.UUID) ([]domain.Room, error)
	ListRoomsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Room], error)
	UpdateRoom(ctx context.Context, workspaceID, id uuid.UUID, name, description, visibility, roomType *string, status *string, settings map[string]any) error
	ArchiveRoom(ctx context.Context, workspaceID, id uuid.UUID) error

	// SetRoomMembers upserts the given active members and deactivates
	// current members absent from the list (removal, S601).
	SetRoomMembers(ctx context.Context, workspaceID, roomID uuid.UUID, members []domain.RoomMember) error
	ListRoomMembers(ctx context.Context, workspaceID, roomID uuid.UUID, activeOnly bool) ([]domain.RoomMember, error)

	CreateMessage(ctx context.Context, m *domain.Message) error
	GetMessage(ctx context.Context, workspaceID, roomID, id uuid.UUID) (*domain.Message, error)
	GetMessageByIdempotencyKey(ctx context.Context, workspaceID, roomID uuid.UUID, key string) (*domain.Message, error)
	GetMessageByCorrelation(ctx context.Context, workspaceID, correlationID uuid.UUID) (*domain.Message, error)
	GetMessageByTaskID(ctx context.Context, workspaceID, taskID uuid.UUID) (*domain.Message, error)
	// ListMessages returns messages after the (created_at, id) cursor in
	// ascending timeline order, at most limit rows.
	ListMessages(ctx context.Context, workspaceID, roomID uuid.UUID, afterCreatedAt *time.Time, afterID *uuid.UUID, limit int) ([]domain.Message, error)
	// ListMessagesBefore returns messages strictly before the
	// (created_at, id) cursor in DESCENDING timeline order (newest
	// first), at most limit rows. Nil cursor means the latest page.
	ListMessagesBefore(ctx context.Context, workspaceID, roomID uuid.UUID, beforeCreatedAt *time.Time, beforeID *uuid.UUID, limit int) ([]domain.Message, error)
	// LatestRoomMessage returns the newest room message, or
	// domain.ErrNotFound when the room has no messages yet.
	LatestRoomMessage(ctx context.Context, workspaceID, roomID uuid.UUID) (*domain.Message, error)

	// Room files (attachments): metadata + ACL records; bytes live in
	// the FileStore. A file links to exactly one message at post time.
	CreateRoomFile(ctx context.Context, f *domain.RoomFile) error
	GetRoomFile(ctx context.Context, workspaceID, roomID, fileID uuid.UUID) (*domain.RoomFile, error)
	ListRoomFilesByIDs(ctx context.Context, workspaceID, roomID uuid.UUID, ids []uuid.UUID) ([]domain.RoomFile, error)
	LinkRoomFilesToMessage(ctx context.Context, workspaceID, roomID, messageID uuid.UUID, ids []uuid.UUID) error

	// Room thread bindings: one provider node lane per
	// (workspace, room, agent, account).
	GetRoomThreadBinding(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) (*domain.RoomThreadBinding, error)
	PutRoomThreadBinding(ctx context.Context, b *domain.RoomThreadBinding) error
	DeleteRoomThreadBinding(ctx context.Context, workspaceID, roomID, agentID, accountID uuid.UUID) error
	UpdateMessageMetadata(ctx context.Context, workspaceID, id uuid.UUID, metadata map[string]any) error
	UpdateMessageStatus(ctx context.Context, workspaceID, id uuid.UUID, status string) error

	CreateRoomRelay(ctx context.Context, r *domain.RoomRelay) error
	GetRelayByMessageID(ctx context.Context, workspaceID, messageID uuid.UUID) (*domain.RoomRelay, error)
	ListRelaysByCorrelation(ctx context.Context, workspaceID, correlationID uuid.UUID) ([]domain.RoomRelay, error)

	ListTasksByRoom(ctx context.Context, workspaceID, roomID uuid.UUID) ([]domain.Task, error)
	ListTasksByRoomPaged(ctx context.Context, workspaceID, roomID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Task], error)
	// ListRoomActivity returns the most recent run events across the
	// room's tasks, newest first (callers reverse for display order).
	ListRoomActivity(ctx context.Context, workspaceID, roomID uuid.UUID, limit int) ([]domain.RunEvent, error)
	ListRoomActivityPaged(ctx context.Context, workspaceID, roomID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error)
}
