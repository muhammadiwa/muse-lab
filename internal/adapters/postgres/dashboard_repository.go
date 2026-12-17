package postgres

import (
	"context"
	"fmt"
	"strings"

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

// ListAuditPaged returns one page of audit rows, newest first, narrowed by
// the optional exact-match filters (action also matches as a prefix when it
// ends with a dot).
func (s *Store) ListAuditPaged(ctx context.Context, workspaceID uuid.UUID, filter ports.AuditFilter, page domain.PageRequest) (domain.PageResult[ports.AuditRow], error) {
	page = page.Normalized()
	var conds strings.Builder
	args := []any{workspaceID}
	conds.WriteString(" WHERE workspace_id = $1")
	add := func(col string, v *string) {
		if v == nil || *v == "" {
			return
		}
		args = append(args, *v)
		fmt.Fprintf(&conds, " AND %s = $%d", col, len(args))
	}
	if filter.Action != nil && *filter.Action != "" {
		if strings.HasSuffix(*filter.Action, ".") {
			args = append(args, *filter.Action+"%")
			fmt.Fprintf(&conds, " AND action LIKE $%d", len(args))
		} else {
			add("action", filter.Action)
		}
	}
	add("resource_type", filter.ResourceType)
	add("result", filter.Result)

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs"+conds.String(), args...).Scan(&total); err != nil {
		return domain.PageResult[ports.AuditRow]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := `SELECT id, actor_type, actor_id, action, resource_type, resource_id, result, created_at
		FROM audit_logs` + conds.String() +
		fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[ports.AuditRow]{}, err
	}
	defer rows.Close()
	var out []ports.AuditRow
	for rows.Next() {
		var r ports.AuditRow
		if err := rows.Scan(&r.ID, &r.ActorType, &r.ActorID, &r.Action, &r.ResourceType, &r.ResourceID, &r.Result, &r.CreatedAt); err != nil {
			return domain.PageResult[ports.AuditRow]{}, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[ports.AuditRow]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

var _ ports.DashboardRepository = (*Store)(nil)
