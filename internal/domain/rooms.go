package domain

import (
	"time"

	"github.com/google/uuid"
)

// Room is a collaboration space where agents are mentioned and tasks are
// dispatched (S601). Users participate through workspace membership;
// room_members tracks agents only (FINAL_DATABASE_DESIGN 2.5).
type RoomStatus string

const (
	RoomActive   RoomStatus = "active"
	RoomPaused   RoomStatus = "paused"
	RoomArchived RoomStatus = "archived"
)

type Room struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Name        string
	Slug        string
	Description *string
	RoomType    *string
	Visibility  string
	Status      RoomStatus
	Settings    map[string]any
	CreatedBy   *uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

type RoomMember struct {
	WorkspaceID uuid.UUID
	RoomID      uuid.UUID
	AgentID     uuid.UUID
	MemberRole  string
	JoinedAt    time.Time
	IsActive    bool
}

// RoomFile is one uploaded room attachment. Bytes live in the file store
// under StoredName; MessageID is nil until the file is attached to a
// posted message, and then never changes.
type RoomFile struct {
	ID              uuid.UUID
	WorkspaceID     uuid.UUID
	RoomID          uuid.UUID
	MessageID       *uuid.UUID
	UploaderUserID  *uuid.UUID
	OriginalName    string
	StoredName      string
	MimeType        string
	SizeBytes       int64
	ChecksumSHA256  string
	CreatedAt       time.Time
}

// RoomThreadBinding is one provider chat node lane for a room member
// agent executing through one specific account.
type RoomThreadBinding struct {
	WorkspaceID uuid.UUID
	RoomID      uuid.UUID
	AgentID     uuid.UUID
	AccountID   uuid.UUID
	NodeID      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// MemberRoleRank orders room roles for permission checks (S603):
// a sender may not raise a recipient above the recipient's current rank.
func MemberRoleRank(role string) int {
	switch role {
	case "owner":
		return 3
	case "lead":
		return 2
	case "viewer":
		return 0
	default:
		return 1
	}
}

func IsValidMemberRole(role string) bool {
	switch role {
	case "owner", "lead", "member", "viewer":
		return true
	}
	return false
}

// Message is one room message. Metadata carries validated mention
// targets (agent IDs, never raw names) plus dispatch linkage (S602).
type Message struct {
	ID             uuid.UUID
	WorkspaceID    uuid.UUID
	RoomID         uuid.UUID
	ThreadID       *uuid.UUID // parent message for replies
	SenderType     string     // user | agent | system | tool
	SenderUserID   *uuid.UUID
	SenderAgentID  *uuid.UUID
	Content        string
	ContentFormat  string
	Status         string // queued | sent | streaming | completed | failed
	Metadata       map[string]any
	CorrelationID  uuid.UUID
	IdempotencyKey *string
	CreatedAt      time.Time
}

type RelayIntent string

const (
	RelayIntentDelegate RelayIntent = "delegate"
	RelayIntentInform   RelayIntent = "inform"
	RelayIntentReview   RelayIntent = "review"
	RelayIntentResult   RelayIntent = "result"
)

func (i RelayIntent) IsValid() bool {
	switch i {
	case RelayIntentDelegate, RelayIntentInform, RelayIntentReview, RelayIntentResult:
		return true
	}
	return false
}

// RoomRelay is the durable A2A relay record: dispatched relays link to
// the created message/run; rejected relays keep the policy reason (S603).
type RoomRelay struct {
	ID               uuid.UUID
	WorkspaceID      uuid.UUID
	RoomID           uuid.UUID
	MessageID        uuid.UUID
	CorrelationID    uuid.UUID
	TaskID           *uuid.UUID
	RoomMessageID    *uuid.UUID
	RunID            *uuid.UUID
	SenderAgentID    uuid.UUID
	RecipientAgentID uuid.UUID
	Intent           RelayIntent
	HopCount         int
	MaxHops          int
	ExpiresAt        time.Time
	Payload          map[string]any
	Chain            []string
	Status           string // dispatched | rejected
	Reason           *string
	CreatedAt        time.Time
}
