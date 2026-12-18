package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Tasks ---

func (s *Store) CreateTaskWithRun(ctx context.Context, t *domain.Task, r *domain.TaskRun) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	input, _ := json.Marshal(t.Input)
	t.CreatedAt = time.Now()
	t.UpdatedAt = t.CreatedAt
	if t.Status == "" {
		t.Status = domain.TaskQueued
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO tasks (id, workspace_id, room_id, title, description, input, created_by,
			assigned_agent_id, priority, status, execution_mode, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		t.ID, t.WorkspaceID, t.RoomID, t.Title, t.Description, input, t.CreatedBy,
		t.AssignedAgentID, t.Priority, string(t.Status), string(t.ExecutionMode), t.IdempotencyKey); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if err := insertRun(ctx, tx, r); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetTask(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Task, error) {
	row := s.pool.QueryRow(ctx, taskSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanTask(row)
}

func (s *Store) GetTaskByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.Task, error) {
	row := s.pool.QueryRow(ctx, taskSelect+` WHERE workspace_id = $1 AND idempotency_key = $2`, workspaceID, key)
	return scanTask(row)
}

const taskSelect = `
	SELECT id, workspace_id, room_id, title, description, input, created_by,
	       assigned_agent_id, priority, status, execution_mode, idempotency_key,
	       created_at, updated_at, completed_at
	FROM tasks`

func scanTask(row rowScanner) (*domain.Task, error) {
	var t domain.Task
	var status, mode string
	var input []byte
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.RoomID, &t.Title, &t.Description, &input,
		&t.CreatedBy, &t.AssignedAgentID, &t.Priority, &status, &mode, &t.IdempotencyKey,
		&t.CreatedAt, &t.UpdatedAt, &t.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Status = domain.TaskStatus(status)
	t.ExecutionMode = domain.ExecutionMode(mode)
	_ = json.Unmarshal(input, &t.Input)
	if t.Input == nil {
		t.Input = map[string]any{}
	}
	return &t, nil
}

// --- Runs ---

type runExec interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func insertRun(ctx context.Context, q runExec, r *domain.TaskRun) error {
	snap, _ := json.Marshal(r.InputSnapshot)
	usage, _ := json.Marshal(r.Usage)
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	if r.Status == "" {
		r.Status = domain.RunQueued
	}
	if r.Attempt <= 0 {
		r.Attempt = 1
	}
	_, err := q.Exec(ctx, `
		INSERT INTO task_runs (id, workspace_id, task_id, agent_id, agent_version_id,
			parent_run_id, workflow_run_id, run_no, status, attempt, input_snapshot,
			result_summary, error_code, trace_id, usage, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		r.ID, r.WorkspaceID, r.TaskID, r.AgentID, r.AgentVersionID,
		r.ParentRunID, r.WorkflowRunID, r.RunNo, string(r.Status), r.Attempt, snap,
		r.ResultSummary, r.ErrorCode, r.TraceID, usage, r.IdempotencyKey)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) CreateRun(ctx context.Context, r *domain.TaskRun) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := insertRun(ctx, tx, r); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tasks SET status = 'queued', completed_at = NULL, updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, r.WorkspaceID, r.TaskID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.TaskRun, error) {
	row := s.pool.QueryRow(ctx, runSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanRun(row)
}

func (s *Store) GetRunByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.TaskRun, error) {
	row := s.pool.QueryRow(ctx, runSelect+` WHERE workspace_id = $1 AND idempotency_key = $2`, workspaceID, key)
	return scanRun(row)
}

func (s *Store) ListRunsByTask(ctx context.Context, workspaceID, taskID uuid.UUID) ([]domain.TaskRun, error) {
	rows, err := s.pool.Query(ctx, runSelect+`
		WHERE workspace_id = $1 AND task_id = $2 ORDER BY run_no ASC`, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TaskRun
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) ListRunsByTaskPaged(ctx context.Context, workspaceID, taskID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.TaskRun], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM task_runs WHERE workspace_id=$1 AND task_id=$2`,
		workspaceID, taskID).Scan(&total); err != nil {
		return domain.PageResult[domain.TaskRun]{}, err
	}
	rows, err := s.pool.Query(ctx, runSelect+`
		WHERE workspace_id = $1 AND task_id = $2 ORDER BY run_no ASC LIMIT $3 OFFSET $4`,
		workspaceID, taskID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.TaskRun]{}, err
	}
	defer rows.Close()
	var out []domain.TaskRun
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return domain.PageResult[domain.TaskRun]{}, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.TaskRun]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

const runColumns = `
	id, workspace_id, task_id, agent_id, agent_version_id, parent_run_id,
	workflow_run_id, run_no, status, started_at, finished_at, lease_owner,
	lease_expires_at, attempt, input_snapshot, result_summary, error_code,
	error_detail_redacted, provider_request_id, trace_id, usage,
	idempotency_key, cancel_requested_at, cancel_requested_by, created_at, updated_at,
	account_id`

const runSelect = `SELECT ` + runColumns + `
	FROM task_runs`

func scanRun(row rowScanner) (*domain.TaskRun, error) {
	var r domain.TaskRun
	var status string
	var snap, usage []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.TaskID, &r.AgentID, &r.AgentVersionID,
		&r.ParentRunID, &r.WorkflowRunID, &r.RunNo, &status, &r.StartedAt, &r.FinishedAt,
		&r.LeaseOwner, &r.LeaseExpiresAt, &r.Attempt, &snap, &r.ResultSummary,
		&r.ErrorCode, &r.ErrorDetailRedacted, &r.ProviderRequestID, &r.TraceID, &usage,
		&r.IdempotencyKey, &r.CancelRequestedAt, &r.CancelRequestedBy, &r.CreatedAt, &r.UpdatedAt,
		&r.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = domain.RunStatus(status)
	_ = json.Unmarshal(snap, &r.InputSnapshot)
	_ = json.Unmarshal(usage, &r.Usage)
	return &r, nil
}

// --- Lease claim & transitions ---

func (s *Store) ClaimRun(ctx context.Context, owner string, leaseTTL time.Duration) (*domain.TaskRun, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE task_runs
		SET lease_owner = $1,
		    lease_expires_at = now() + (($2::double precision) * interval '1 second'),
		    status = CASE WHEN status = 'queued' THEN 'validating'::text ELSE status END,
		    attempt = CASE WHEN status = 'queued' THEN attempt ELSE attempt + 1 END,
		    started_at = COALESCE(started_at, now()),
		    updated_at = now()
		WHERE id = (
			SELECT id FROM task_runs
			WHERE status = 'queued'
			   OR (status IN ('validating','running','streaming')
			       AND (lease_owner IS NULL OR lease_expires_at < now()))
			ORDER BY CASE WHEN status = 'queued' THEN 1 ELSE 0 END, created_at ASC, id ASC -- expired-lease reclaim first: a validating orphan ahead of a queued run would otherwise head-of-line block the FIFO queue when the queued run hits the per-agent concurrency cap
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING `+runColumns,
		owner, leaseTTL.Seconds())
	r, err := scanRun(row)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}
	return r, err
}

// SetRunAccount records the executing account (M8-B), lease-guarded.
func (s *Store) SetRunAccount(ctx context.Context, workspaceID, runID uuid.UUID, owner string, accountID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE task_runs
		SET account_id = $4, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND lease_owner = $3`,
		workspaceID, runID, owner, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) HeartbeatRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string, leaseTTL time.Duration) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE task_runs
		SET lease_expires_at = now() + (($4::double precision) * interval '1 second'), updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND lease_owner = $3`, workspaceID, runID, owner, leaseTTL.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) ReleaseRunLease(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE task_runs
		SET lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND lease_owner = $3`, workspaceID, runID, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) RequeueRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE task_runs
		SET status = 'queued', lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND lease_owner = $3`, workspaceID, runID, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) CountRunningRunsForAgent(ctx context.Context, workspaceID, agentID, excludeRunID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM task_runs
		WHERE workspace_id = $1 AND agent_id = $2 AND id <> $3
		  AND status IN ('validating','running','streaming','waiting_approval')`,
		workspaceID, agentID, excludeRunID).Scan(&n)
	return n, err
}

func (s *Store) TransitionRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string, tr ports.RunTransition) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	usage, _ := json.Marshal(tr.Usage)
	snap, _ := json.Marshal(tr.InputSnapshot)
	if tr.Usage == nil {
		usage = nil
	}
	if tr.InputSnapshot == nil {
		snap = nil
	}
	terminal := tr.Status.IsTerminal()
	var taskID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE task_runs
		SET status = $3,
		    error_code = COALESCE($4, error_code),
		    error_detail_redacted = COALESCE($5, error_detail_redacted),
		    result_summary = COALESCE($6, result_summary),
		    provider_request_id = COALESCE($7, provider_request_id),
		    usage = COALESCE($8, usage),
		    input_snapshot = COALESCE($9, input_snapshot),
		    finished_at = CASE WHEN $10 THEN now() ELSE finished_at END,
		    lease_owner = CASE WHEN $10 THEN NULL ELSE lease_owner END,
		    lease_expires_at = CASE WHEN $10 THEN NULL ELSE lease_expires_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND lease_owner = $11
		RETURNING task_id`,
		workspaceID, runID, string(tr.Status), tr.ErrorCode, tr.ErrorDetailRedacted,
		tr.ResultSummary, tr.ProviderRequestID, usage, snap, terminal, owner).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}

	// Keep the parent task status in sync with its run.
	if _, err := tx.Exec(ctx, `
		UPDATE tasks
		SET status = CASE
		        WHEN $3 = 'succeeded' THEN 'succeeded'
		        WHEN $3 = 'failed' THEN 'failed'
		        WHEN $3 = 'cancelled' THEN 'cancelled'
		        WHEN $3 = 'waiting_approval' THEN 'waiting_approval'
		        WHEN $3 IN ('running','streaming') AND status = 'queued' THEN 'running'
		        ELSE status
		    END,
		    completed_at = CASE WHEN $4 THEN now() ELSE completed_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, taskID, string(tr.Status), terminal); err != nil {
		return err
	}

	// Outbox row in the same transaction as the state change.
	payload, _ := json.Marshal(map[string]any{
		"status": string(tr.Status), "task_id": taskID.String(),
		"run_id": runID.String(), "owner": owner,
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ('task_run', $1, $2, $3)`,
		runID, "run."+string(tr.Status), payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Run events ---

func (s *Store) AppendRunEvent(ctx context.Context, workspaceID, runID uuid.UUID, sequenceNo int64, eventType string, payload map[string]any) (bool, error) {
	b, _ := json.Marshal(payload)
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO run_events (workspace_id, run_id, sequence_no, event_type, payload)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (run_id, sequence_no) DO NOTHING`,
		workspaceID, runID, sequenceNo, eventType, b)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) ListRunEvents(ctx context.Context, workspaceID, runID uuid.UUID) ([]domain.RunEvent, error) {
	return s.listRunEvents(ctx, workspaceID, runID, 0)
}

func (s *Store) ListRunEventsAfter(ctx context.Context, workspaceID, runID uuid.UUID, after int64) ([]domain.RunEvent, error) {
	return s.listRunEvents(ctx, workspaceID, runID, after)
}

func (s *Store) listRunEvents(ctx context.Context, workspaceID, runID uuid.UUID, after int64) ([]domain.RunEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, run_id, sequence_no, event_type, payload, created_at
		FROM run_events
		WHERE workspace_id = $1 AND run_id = $2 AND sequence_no > $3
		ORDER BY sequence_no ASC`, workspaceID, runID, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.RunID, &ev.SequenceNo, &ev.EventType, &payload, &ev.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// --- Agent-scoped read models (EP-08) ---

func clampAgentReadLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func (s *Store) ListTasksByAgent(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]domain.Task, error) {
	rows, err := s.pool.Query(ctx, taskSelect+`
		WHERE workspace_id = $1
		  AND EXISTS (SELECT 1 FROM task_runs r WHERE r.task_id = tasks.id AND r.agent_id = $2)
		ORDER BY created_at DESC
		LIMIT $3`, workspaceID, agentID, clampAgentReadLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListAgentRunEvents(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]domain.RunEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.workspace_id, e.run_id, e.sequence_no, e.event_type, e.payload, e.created_at
		FROM run_events e
		JOIN task_runs r ON r.id = e.run_id
		WHERE e.workspace_id = $1 AND r.agent_id = $2
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT $3`, workspaceID, agentID, clampAgentReadLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.RunID, &ev.SequenceNo, &ev.EventType, &payload, &ev.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) ListTasksByAgentPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Task], error) {
	page = page.Normalized()
	const where = `
		WHERE workspace_id = $1
		  AND EXISTS (SELECT 1 FROM task_runs r WHERE r.task_id = tasks.id AND r.agent_id = $2)`
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM tasks "+where, workspaceID, agentID).Scan(&total); err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	rows, err := s.pool.Query(ctx, taskSelect+where+`
		ORDER BY created_at DESC
		LIMIT $3 OFFSET $4`, workspaceID, agentID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	defer rows.Close()
	var out []domain.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return domain.PageResult[domain.Task]{}, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Task]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) ListAgentRunEventsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error) {
	page = page.Normalized()
	const from = `
		FROM run_events e
		JOIN task_runs r ON r.id = e.run_id
		WHERE e.workspace_id = $1 AND r.agent_id = $2`
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) "+from, workspaceID, agentID).Scan(&total); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.workspace_id, e.run_id, e.sequence_no, e.event_type, e.payload, e.created_at`+from+`
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT $3 OFFSET $4`, workspaceID, agentID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.RunID, &ev.SequenceNo, &ev.EventType, &payload, &ev.CreatedAt); err != nil {
			return domain.PageResult[domain.RunEvent]{}, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.RunEvent]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) AgentRunMetrics(ctx context.Context, workspaceID, agentID uuid.UUID) (*domain.AgentRunMetrics, error) {
	m := &domain.AgentRunMetrics{ByStatus: map[string]int{}}
	rows, err := s.pool.Query(ctx, `
		SELECT status, count(*) FROM task_runs
		WHERE workspace_id = $1 AND agent_id = $2
		GROUP BY status`, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		m.ByStatus[status] = n
		m.TotalRuns += n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var lastRunAt *time.Time
	if err := s.pool.QueryRow(ctx, `
		SELECT count(DISTINCT task_id), max(created_at)
		FROM task_runs
		WHERE workspace_id = $1 AND agent_id = $2`, workspaceID, agentID).Scan(&m.TasksCount, &lastRunAt); err != nil {
		return nil, err
	}
	m.LastRunAt = lastRunAt
	return m, nil
}

// --- Cancellation (S403) ---

func (s *Store) RequestCancel(ctx context.Context, workspaceID, runID, userID uuid.UUID) (*domain.TaskRun, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE task_runs
		SET cancel_requested_at = COALESCE(cancel_requested_at, now()),
		    cancel_requested_by = COALESCE(cancel_requested_by, $3),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2
		RETURNING `+runColumns, workspaceID, runID, userID)
	return scanRun(row)
}

func (s *Store) CancelQueuedRun(ctx context.Context, workspaceID, runID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var taskID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE task_runs
		SET status = 'cancelled', finished_at = now(),
		    lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status = 'queued'
		RETURNING task_id`, workspaceID, runID).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tasks
		SET status = 'cancelled', completed_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, taskID); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"status": "cancelled", "task_id": taskID.String(), "run_id": runID.String(),
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ('task_run', $1, 'run.cancelled', $2)`, runID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Approval parking (EP-05) ---

// guardedRunTransition moves a run from one status to another in a single
// tx with parent-task sync and an outbox row. owner, when non-nil, guards
// the update to the current lease holder.
func (s *Store) guardedRunTransition(ctx context.Context, workspaceID, runID uuid.UUID, fromStatus, toStatus, taskStatus string, owner *string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	terminal := toStatus == string(domain.RunSucceeded) || toStatus == string(domain.RunFailed) || toStatus == string(domain.RunCancelled)
	var taskID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE task_runs
		SET status = $3,
		    finished_at = CASE WHEN $4 THEN now() ELSE finished_at END,
		    lease_owner = CASE WHEN $5 THEN NULL ELSE lease_owner END,
		    lease_expires_at = CASE WHEN $5 THEN NULL ELSE lease_expires_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status = $6
		  AND ($7::text IS NULL OR lease_owner = $7)
		RETURNING task_id`,
		workspaceID, runID, toStatus, terminal, true, fromStatus, owner).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tasks
		SET status = $3,
		    completed_at = CASE WHEN $4 THEN now() WHEN $3 = 'queued' THEN NULL ELSE completed_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, taskID, taskStatus, terminal); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"status": toStatus, "task_id": taskID.String(), "run_id": runID.String(),
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ('task_run', $1, $2, $3)`, runID, "run."+toStatus, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ParkRunForApproval(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error {
	// Parked from validating (gate before start) or running/streaming
	// (tool approval): lease-guarded per source status via two attempts.
	for _, from := range []domain.RunStatus{domain.RunValidating, domain.RunRunning, domain.RunStreaming} {
		err := s.guardedRunTransition(ctx, workspaceID, runID, string(from), string(domain.RunWaitingApproval), string(domain.TaskWaitingApproval), &owner)
		if err == nil {
			return nil
		}
		if !errors.Is(err, domain.ErrConflict) {
			return err
		}
	}
	return domain.ErrConflict
}

func (s *Store) ResumeRunFromApproval(ctx context.Context, workspaceID, runID uuid.UUID) error {
	return s.guardedRunTransition(ctx, workspaceID, runID, string(domain.RunWaitingApproval), string(domain.RunQueued), string(domain.TaskQueued), nil)
}

func (s *Store) CancelWaitingRun(ctx context.Context, workspaceID, runID uuid.UUID) error {
	return s.guardedRunTransition(ctx, workspaceID, runID, string(domain.RunWaitingApproval), string(domain.RunCancelled), string(domain.TaskCancelled), nil)
}

// DrainOutbox publishes due pending outbox rows and purges old terminal
// rows so the table cannot grow unbounded. Publishing here only records
// that the transition was observed by the worker loop; consumers read
// run state/events from task_runs/run_events, and the work queue itself
// is the claim lease on task_runs.
func (s *Store) DrainOutbox(ctx context.Context, retention time.Duration) (int64, int64, error) {
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE outbox_events
		SET status = 'published', published_at = now(), attempts = attempts + 1,
		    locked_until = NULL
		WHERE status = 'pending' AND available_at <= now()`)
	if err != nil {
		return 0, 0, err
	}
	published := tag.RowsAffected()
	tag, err = s.pool.Exec(ctx, `
		DELETE FROM outbox_events
		WHERE status IN ('published', 'failed')
		  AND created_at < now() - (($1::double precision) * interval '1 second')`,
		retention.Seconds())
	if err != nil {
		return published, 0, err
	}
	return published, tag.RowsAffected(), nil
}

var _ ports.RuntimeRepository = (*Store)(nil)
