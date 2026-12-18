package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- AnalyticsRepository (M6): live aggregates, workspace-scoped ---

func (s *Store) countByStatus(ctx context.Context, query string, args ...any) (map[string]int, int, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := map[string]int{}
	total := 0
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, 0, err
		}
		out[status] = n
		total += n
	}
	return out, total, rows.Err()
}

func (s *Store) AnalyticsSummary(ctx context.Context, workspaceID uuid.UUID, since time.Time, days int) (*domain.AnalyticsSummary, error) {
	sum := &domain.AnalyticsSummary{
		Days: days, Since: since, Generated: time.Now(),
		AccountsByStatus: map[string]int{}, AgentsByStatus: map[string]int{},
		RunsByStatus: map[string]int{}, WorkflowRunsByStat: map[string]int{},
		MCPServersByStatus: map[string]int{}, InvocationsByStat: map[string]int{},
		ApprovalsByStatus: map[string]int{},
		DailyRuns:         []domain.AnalyticsDay{}, AgentRuns: []domain.AnalyticsAgentRuns{},
		AccountRows: []domain.AnalyticsAccount{}, TopTools: []domain.AnalyticsToolUse{},
	}
	var err error
	if sum.AccountsByStatus, sum.AccountsTotal, err = s.countByStatus(ctx, `
		SELECT connection_status, count(*) FROM muse_accounts
		WHERE workspace_id = $1 AND archived_at IS NULL GROUP BY 1`, workspaceID); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT avg((quota_snapshot->>'percent_used')::numeric),
		       count(*) FILTER (WHERE (quota_snapshot->>'percent_used')::numeric >= 80)
		FROM muse_accounts
		WHERE workspace_id = $1 AND archived_at IS NULL
		  AND quota_snapshot->>'percent_used' IS NOT NULL`, workspaceID).
		Scan(&sum.AvgQuotaPercent, &sum.AccountsNearLimit); err != nil {
		return nil, err
	}
	if sum.AgentsByStatus, sum.AgentsTotal, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM agents
		WHERE workspace_id = $1 AND archived_at IS NULL GROUP BY 1`, workspaceID); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tasks WHERE workspace_id = $1 AND created_at >= $2`,
		workspaceID, since).Scan(&sum.TasksTotal); err != nil {
		return nil, err
	}
	if sum.RunsByStatus, sum.RunsTotal, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM task_runs
		WHERE workspace_id = $1 AND created_at >= $2 GROUP BY 1`, workspaceID, since); err != nil {
		return nil, err
	}
	if finished := sum.RunsByStatus["succeeded"] + sum.RunsByStatus["failed"]; finished > 0 {
		rate := float64(sum.RunsByStatus["succeeded"]) / float64(finished) * 100
		sum.RunSuccessRate = &rate
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT avg(extract(epoch FROM (finished_at - started_at)))
		FROM task_runs
		WHERE workspace_id = $1 AND created_at >= $2
		  AND started_at IS NOT NULL AND finished_at IS NOT NULL`,
		workspaceID, since).Scan(&sum.AvgRunDurationSecs); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE status = 'published')
		FROM workflows WHERE workspace_id = $1 AND archived_at IS NULL`,
		workspaceID).Scan(&sum.WorkflowsTotal, &sum.WorkflowsPublished); err != nil {
		return nil, err
	}
	if sum.WorkflowRunsByStat, _, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM workflow_runs
		WHERE workspace_id = $1 AND created_at >= $2 GROUP BY 1`, workspaceID, since); err != nil {
		return nil, err
	}
	if sum.MCPServersByStatus, sum.MCPServersTotal, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM mcp_servers
		WHERE workspace_id = $1 AND archived_at IS NULL GROUP BY 1`, workspaceID); err != nil {
		return nil, err
	}
	if sum.InvocationsByStat, sum.InvocationsTotal, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM tool_invocations
		WHERE workspace_id = $1 AND created_at >= $2 GROUP BY 1`, workspaceID, since); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tool_invocations
		WHERE workspace_id = $1 AND created_at >= $2 AND violation`,
		workspaceID, since).Scan(&sum.InvocationViolates); err != nil {
		return nil, err
	}
	if sum.ApprovalsByStatus, _, err = s.countByStatus(ctx, `
		SELECT status, count(*) FROM approvals
		WHERE workspace_id = $1 AND created_at >= $2 GROUP BY 1`, workspaceID, since); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM approvals WHERE workspace_id = $1 AND status = 'pending'`,
		workspaceID).Scan(&sum.ApprovalsPending); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM rooms WHERE workspace_id = $1 AND archived_at IS NULL),
		       (SELECT count(*) FROM messages WHERE workspace_id = $1 AND created_at >= $2)`,
		workspaceID, since).Scan(&sum.RoomsTotal, &sum.MessagesInWindow); err != nil {
		return nil, err
	}

	// Daily run series over the whole window (zero-filled).
	rows, err := s.pool.Query(ctx, `
		SELECT to_char(d.day, 'YYYY-MM-DD'),
		       count(r.id) FILTER (WHERE r.status = 'succeeded'),
		       count(r.id) FILTER (WHERE r.status = 'failed'),
		       count(r.id) FILTER (WHERE r.status NOT IN ('succeeded','failed'))
		FROM generate_series(date_trunc('day', $2::timestamptz), date_trunc('day', now()), interval '1 day') AS d(day)
		LEFT JOIN task_runs r
		  ON r.workspace_id = $1 AND date_trunc('day', r.created_at) = d.day
		GROUP BY d.day ORDER BY d.day`, workspaceID, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d domain.AnalyticsDay
		if err := rows.Scan(&d.Day, &d.Succeeded, &d.Failed, &d.Other); err != nil {
			rows.Close()
			return nil, err
		}
		sum.DailyRuns = append(sum.DailyRuns, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT a.id, a.display_name, count(r.id),
		       count(r.id) FILTER (WHERE r.status = 'succeeded'),
		       count(r.id) FILTER (WHERE r.status = 'failed')
		FROM agents a
		LEFT JOIN task_runs r ON r.agent_id = a.id AND r.created_at >= $2
		WHERE a.workspace_id = $1 AND a.archived_at IS NULL
		GROUP BY a.id, a.display_name
		ORDER BY count(r.id) DESC, max(r.created_at) DESC NULLS LAST, a.display_name ASC
		LIMIT 20`, workspaceID, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ar domain.AnalyticsAgentRuns
		var id uuid.UUID
		if err := rows.Scan(&id, &ar.AgentName, &ar.Total, &ar.Succeeded, &ar.Failed); err != nil {
			rows.Close()
			return nil, err
		}
		ar.AgentID = id.String()
		sum.AgentRuns = append(sum.AgentRuns, ar)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT acc.id, acc.label, acc.provider_key, acc.connection_status,
		       (acc.quota_snapshot->>'percent_used')::numeric,
		       acc.health_checked_at,
		       (SELECT count(*) FROM agent_account_bindings b WHERE b.account_id = acc.id AND b.enabled)
		FROM muse_accounts acc
		WHERE acc.workspace_id = $1 AND acc.archived_at IS NULL
		ORDER BY acc.created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ar domain.AnalyticsAccount
		var id uuid.UUID
		if err := rows.Scan(&id, &ar.Label, &ar.ProviderKey, &ar.Status,
			&ar.QuotaPercent, &ar.HealthChecked, &ar.BoundAgentCnt); err != nil {
			rows.Close()
			return nil, err
		}
		ar.AccountID = id.String()
		sum.AccountRows = append(sum.AccountRows, ar)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT tool_name, count(*),
		       count(*) FILTER (WHERE status = 'succeeded'),
		       count(*) FILTER (WHERE status IN ('failed','timed_out')),
		       count(*) FILTER (WHERE status = 'denied')
		FROM tool_invocations
		WHERE workspace_id = $1 AND created_at >= $2
		GROUP BY tool_name ORDER BY count(*) DESC, tool_name ASC LIMIT 10`,
		workspaceID, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tu domain.AnalyticsToolUse
		if err := rows.Scan(&tu.ToolName, &tu.Total, &tu.Succeeded, &tu.Failed, &tu.Denied); err != nil {
			rows.Close()
			return nil, err
		}
		sum.TopTools = append(sum.TopTools, tu)
	}
	rows.Close()
	return sum, rows.Err()
}

var _ ports.AnalyticsRepository = (*Store)(nil)
