package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- NotificationRepository (M6) ---

func (s *Store) InsertNotifications(ctx context.Context, rows []domain.Notification) (int, error) {
	inserted := 0
	for _, n := range rows {
		if n.ID == uuid.Nil {
			n.ID = uuid.New()
		}
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO notifications (id, workspace_id, user_id, type, title, body,
			    resource_type, resource_id, link, dedupe_key)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
			n.ID, n.WorkspaceID, n.UserID, n.Type, n.Title, n.Body,
			n.ResourceType, n.ResourceID, n.Link, n.DedupeKey)
		if err != nil {
			return inserted, err
		}
		inserted += int(tag.RowsAffected())
	}
	return inserted, nil
}

const notificationSelect = `
	SELECT id, workspace_id, user_id, type, title, body, resource_type,
	       resource_id, link, dedupe_key, read_at, created_at
	FROM notifications`

func scanNotification(row rowScanner) (*domain.Notification, error) {
	var n domain.Notification
	err := row.Scan(&n.ID, &n.WorkspaceID, &n.UserID, &n.Type, &n.Title, &n.Body,
		&n.ResourceType, &n.ResourceID, &n.Link, &n.DedupeKey, &n.ReadAt, &n.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (s *Store) ListNotificationsPaged(ctx context.Context, workspaceID, userID uuid.UUID, unreadOnly bool, page domain.PageRequest) (domain.PageResult[domain.Notification], error) {
	page = page.Normalized()
	where := "workspace_id = $1 AND user_id = $2"
	if unreadOnly {
		where += " AND read_at IS NULL"
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE "+where,
		workspaceID, userID).Scan(&total); err != nil {
		return domain.PageResult[domain.Notification]{}, err
	}
	rows, err := s.pool.Query(ctx, notificationSelect+" WHERE "+where+
		" ORDER BY created_at DESC LIMIT $3 OFFSET $4",
		workspaceID, userID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Notification]{}, err
	}
	defer rows.Close()
	out := []domain.Notification{}
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return domain.PageResult[domain.Notification]{}, err
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Notification]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) UnreadNotificationCount(ctx context.Context, workspaceID, userID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM notifications
		WHERE workspace_id = $1 AND user_id = $2 AND read_at IS NULL`,
		workspaceID, userID).Scan(&n)
	return n, err
}

func (s *Store) MarkNotificationRead(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE notifications SET read_at = COALESCE(read_at, now())
		WHERE workspace_id = $1 AND user_id = $2 AND id = $3`,
		workspaceID, userID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) MarkAllNotificationsRead(ctx context.Context, workspaceID, userID uuid.UUID) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE notifications SET read_at = now()
		WHERE workspace_id = $1 AND user_id = $2 AND read_at IS NULL`,
		workspaceID, userID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) DeleteReadNotificationsOlderThan(ctx context.Context, workspaceID, userID uuid.UUID, days int) (int, error) {
	if days < 1 {
		return 0, domain.ErrInvalidInput
	}
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM notifications
		WHERE workspace_id = $1 AND user_id = $2 AND read_at IS NOT NULL
		  AND created_at < now() - make_interval(days => $3)`,
		workspaceID, userID, days)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) ListWorkspaceMemberIDs(ctx context.Context, workspaceID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT user_id FROM workspace_members WHERE workspace_id = $1 AND status = 'active'`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		// Single-user workspaces created before membership rows existed:
		// fall back to the workspace creator so events still land.
		var creator *uuid.UUID
		err := s.pool.QueryRow(ctx, `SELECT created_by FROM workspaces WHERE id = $1`, workspaceID).Scan(&creator)
		if err == nil && creator != nil {
			out = append(out, *creator)
		}
	}
	return out, nil
}

func (s *Store) UpsertPushSubscription(ctx context.Context, sub *domain.PushSubscription) error {
	if sub.ID == uuid.Nil {
		sub.ID = uuid.New()
	}
	sub.CreatedAt = time.Now()
	sub.UpdatedAt = sub.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO push_subscriptions (id, workspace_id, user_id, endpoint, p256dh, auth, user_agent)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (endpoint) DO UPDATE
		SET workspace_id = EXCLUDED.workspace_id, user_id = EXCLUDED.user_id,
		    p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
		    user_agent = EXCLUDED.user_agent, updated_at = now()`,
		sub.ID, sub.WorkspaceID, sub.UserID, sub.Endpoint, sub.P256dh, sub.Auth, sub.UserAgent)
	if err != nil {
		return fmt.Errorf("upsert push subscription: %w", err)
	}
	return nil
}

func (s *Store) DeletePushSubscription(ctx context.Context, workspaceID, userID uuid.UUID, endpoint string) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM push_subscriptions
		WHERE workspace_id = $1 AND user_id = $2 AND endpoint = $3`,
		workspaceID, userID, endpoint)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListPushSubscriptions(ctx context.Context, workspaceID, userID uuid.UUID) ([]domain.PushSubscription, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at
		FROM push_subscriptions WHERE workspace_id = $1 AND user_id = $2
		ORDER BY created_at ASC`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PushSubscription{}
	for rows.Next() {
		var sub domain.PushSubscription
		if err := rows.Scan(&sub.ID, &sub.WorkspaceID, &sub.UserID, &sub.Endpoint,
			&sub.P256dh, &sub.Auth, &sub.UserAgent, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

var _ ports.NotificationRepository = (*Store)(nil)
