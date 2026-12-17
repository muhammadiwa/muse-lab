package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// NotificationRepository persists in-app notifications and Web Push
// subscriptions (M6). Insert is idempotent per (user, dedupe_key).
type NotificationRepository interface {
	InsertNotifications(ctx context.Context, rows []domain.Notification) (int, error)
	ListNotificationsPaged(ctx context.Context, workspaceID, userID uuid.UUID, unreadOnly bool, page domain.PageRequest) (domain.PageResult[domain.Notification], error)
	UnreadNotificationCount(ctx context.Context, workspaceID, userID uuid.UUID) (int, error)
	MarkNotificationRead(ctx context.Context, workspaceID, userID, id uuid.UUID) error
	MarkAllNotificationsRead(ctx context.Context, workspaceID, userID uuid.UUID) (int, error)
	// DeleteReadNotificationsOlderThan is the retention purge: only read
	// notifications older than the window are removed.
	DeleteReadNotificationsOlderThan(ctx context.Context, workspaceID, userID uuid.UUID, days int) (int, error)
	ListWorkspaceMemberIDs(ctx context.Context, workspaceID uuid.UUID) ([]uuid.UUID, error)

	UpsertPushSubscription(ctx context.Context, sub *domain.PushSubscription) error
	DeletePushSubscription(ctx context.Context, workspaceID, userID uuid.UUID, endpoint string) error
	ListPushSubscriptions(ctx context.Context, workspaceID, userID uuid.UUID) ([]domain.PushSubscription, error)
}
