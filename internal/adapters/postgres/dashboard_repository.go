package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- DashboardRepository ---

func (s *Store) DashboardCounts(ctx context.Context, workspaceID uuid.UUID) (domain.DashboardCounts, error) {
	var c domain.DashboardCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('ready','idle','busy')),
			COUNT(*)
		FROM agents WHERE workspace_id = $1 AND archived_at IS NULL`, workspaceID).
		Scan(&c.ActiveAgents, &c.TotalAgents)
	if err != nil {
		return c, err
	}
	err = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE connection_status IN ('connected','degraded')),
			COUNT(*) FILTER (WHERE connection_status = 'connected')
		FROM muse_accounts WHERE workspace_id = $1 AND archived_at IS NULL`, workspaceID).
		Scan(&c.ConnectedAccounts, &c.HealthyAccounts)
	return c, err
}

func (s *Store) ListRecentAudit(ctx context.Context, workspaceID uuid.UUID, limit int) ([]ports.AuditRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_type, actor_id, action, resource_type, resource_id, result, created_at
		FROM audit_logs
		WHERE workspace_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ports.AuditRow
	for rows.Next() {
		var r ports.AuditRow
		if err := rows.Scan(&r.ID, &r.ActorType, &r.ActorID, &r.Action, &r.ResourceType, &r.ResourceID, &r.Result, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

var _ ports.DashboardRepository = (*Store)(nil)
