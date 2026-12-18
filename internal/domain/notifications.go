package domain

import (
	"time"

	"github.com/google/uuid"
)

// Notification types generated from real workspace events (M6).
const (
	NotifyApprovalPending   = "approval_pending"
	NotifyRunSucceeded      = "run_succeeded"
	NotifyRunFailed         = "run_failed"
	NotifyRunCancelled      = "run_cancelled"
	NotifyWorkflowSucceeded = "workflow_succeeded"
	NotifyWorkflowFailed    = "workflow_failed"
	NotifyWorkflowCancelled = "workflow_cancelled"
	NotifyAccountAttention  = "account_attention"
	NotifyQuotaAlert        = "account_quota_alert"
	NotifyBackupCompleted   = "backup_completed"
	NotifyBackupImported    = "backup_imported"
)

// Notification is one in-app notification for one workspace member.
type Notification struct {
	ID           uuid.UUID
	WorkspaceID  uuid.UUID
	UserID       uuid.UUID
	Type         string
	Title        string
	Body         string
	ResourceType *string
	ResourceID   *string
	Link         *string
	DedupeKey    *string
	ReadAt       *time.Time
	CreatedAt    time.Time
}

// PushSubscription is a stored Web Push endpoint for one user. Sending
// additionally requires VAPID keys; without them this is foundation only.
type PushSubscription struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Endpoint    string
	P256dh      string
	Auth        string
	UserAgent   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
