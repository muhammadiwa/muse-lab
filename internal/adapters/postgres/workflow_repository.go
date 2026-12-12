package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

const workflowSelect = `SELECT id, workspace_id, name, description, status, created_by, created_at, updated_at, archived_at FROM workflows`

func scanWorkflow(row rowScanner) (*domain.Workflow, error) {
	var w domain.Workflow
	var status string
	err := row.Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.Description, &status, &w.CreatedBy, &w.CreatedAt, &w.UpdatedAt, &w.ArchivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	w.Status = domain.WorkflowStatus(status)
	return &w, nil
}

func (s *Store) CreateWorkflow(ctx context.Context, w *domain.Workflow) error {
	w.CreatedAt = time.Now()
	w.UpdatedAt = w.CreatedAt
	if w.Status == "" {
		w.Status = domain.WorkflowDraft
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO workflows (id, workspace_id, name, description, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		w.ID, w.WorkspaceID, w.Name, w.Description, string(w.Status), w.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error) {
	row := s.pool.QueryRow(ctx, workflowSelect+` WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	return scanWorkflow(row)
}

func (s *Store) GetWorkflowAny(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error) {
	row := s.pool.QueryRow(ctx, workflowSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanWorkflow(row)
}

func (s *Store) ListWorkflowsPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error) {
	page = page.Normalized()
	where := "WHERE workspace_id = $1 AND archived_at IS NULL"
	args := []any{workspaceID}
	if status == "archived" {
		where = "WHERE workspace_id = $1"
	}
	if status != "" {
		args = append(args, status)
		where += fmt.Sprintf(" AND status = $%d", len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM workflows "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := workflowSelect + " " + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	defer rows.Close()
	var out []domain.Workflow
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return domain.PageResult[domain.Workflow]{}, err
		}
		out = append(out, *w)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) UpdateWorkflow(ctx context.Context, workspaceID, id uuid.UUID, name, description, status *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows
		SET name = COALESCE($3, name),
		    description = COALESCE($4, description),
		    status = COALESCE($5, status),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, name, description, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveWorkflow(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows SET status = 'archived', archived_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) SetWorkflowStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowStatus) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows SET status = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, string(status))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- Workflow versions ---

const workflowVersionSelect = `SELECT id, workspace_id, workflow_id, version_no, definition, definition_hash, published_at, created_by, created_at FROM workflow_versions`

func scanWorkflowVersion(row rowScanner) (*domain.WorkflowVersion, error) {
	var v domain.WorkflowVersion
	var raw []byte
	err := row.Scan(&v.ID, &v.WorkspaceID, &v.WorkflowID, &v.VersionNo, &raw, &v.DefinitionHash, &v.PublishedAt, &v.CreatedBy, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &v.Definition); err != nil {
			return nil, err
		}
	}
	if v.Definition.Nodes == nil {
		v.Definition.Nodes = []domain.WorkflowNodeDef{}
	}
	if v.Definition.Edges == nil {
		v.Definition.Edges = []domain.WorkflowEdgeDef{}
	}
	return &v, nil
}

// insertNodesEdges mirrors a definition into workflow_nodes/workflow_edges
// inside tx. Existing rows for the version are replaced.
func insertNodesEdges(ctx context.Context, tx pgx.Tx, versionID uuid.UUID, def domain.WorkflowDefinition) error {
	if _, err := tx.Exec(ctx, `DELETE FROM workflow_nodes WHERE workflow_version_id = $1`, versionID); err != nil {
		return err
	}
	nodeIDs := make(map[string]uuid.UUID, len(def.Nodes))
	for _, n := range def.Nodes {
		id := uuid.New()
		nodeIDs[n.Key] = id
		cfg, _ := json.Marshal(n.Config)
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_nodes (id, workflow_version_id, node_key, node_type, config)
			VALUES ($1,$2,$3,$4,$5)`, id, versionID, n.Key, n.Type, cfg); err != nil {
			return err
		}
	}
	for _, e := range def.Edges {
		src, ok1 := nodeIDs[e.Source]
		dst, ok2 := nodeIDs[e.Target]
		if !ok1 || !ok2 {
			return domain.ErrInvalidInput
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_edges (workflow_version_id, source_node_id, target_node_id)
			VALUES ($1,$2,$3)`, versionID, src, dst); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateWorkflowVersion(ctx context.Context, v *domain.WorkflowVersion) error {
	v.CreatedAt = time.Now()
	def, _ := json.Marshal(v.Definition)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflow_versions (id, workspace_id, workflow_id, version_no, definition, definition_hash, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		v.ID, v.WorkspaceID, v.WorkflowID, v.VersionNo, def, v.DefinitionHash, v.CreatedBy); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if err := insertNodesEdges(ctx, tx, v.ID, v.Definition); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetWorkflowVersion(ctx context.Context, workspaceID, versionID uuid.UUID) (*domain.WorkflowVersion, error) {
	row := s.pool.QueryRow(ctx, workflowVersionSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, versionID)
	return scanWorkflowVersion(row)
}

func (s *Store) GetLatestWorkflowVersion(ctx context.Context, workspaceID, workflowID uuid.UUID) (*domain.WorkflowVersion, error) {
	row := s.pool.QueryRow(ctx, workflowVersionSelect+` WHERE workspace_id = $1 AND workflow_id = $2 ORDER BY version_no DESC LIMIT 1`, workspaceID, workflowID)
	return scanWorkflowVersion(row)
}

func (s *Store) GetPublishedWorkflowVersion(ctx context.Context, workspaceID, workflowID uuid.UUID) (*domain.WorkflowVersion, error) {
	row := s.pool.QueryRow(ctx, workflowVersionSelect+` WHERE workspace_id = $1 AND workflow_id = $2 AND published_at IS NOT NULL ORDER BY version_no DESC LIMIT 1`, workspaceID, workflowID)
	return scanWorkflowVersion(row)
}

func (s *Store) UpdateWorkflowVersionDefinition(ctx context.Context, workspaceID, versionID uuid.UUID, definition domain.WorkflowDefinition, hash, expectedHash string) error {
	def, _ := json.Marshal(definition)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE workflow_versions SET definition = $3, definition_hash = $4
		WHERE workspace_id = $1 AND id = $2 AND published_at IS NULL AND definition_hash = $5`,
		workspaceID, versionID, def, hash, expectedHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	if err := insertNodesEdges(ctx, tx, versionID, definition); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CreateWorkflowWithVersion(ctx context.Context, w *domain.Workflow, v *domain.WorkflowVersion) error {
	now := time.Now()
	w.CreatedAt = now
	w.UpdatedAt = now
	if w.Status == "" {
		w.Status = domain.WorkflowDraft
	}
	v.CreatedAt = now
	def, _ := json.Marshal(v.Definition)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflows (id, workspace_id, name, description, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		w.ID, w.WorkspaceID, w.Name, w.Description, string(w.Status), w.CreatedBy); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflow_versions (id, workspace_id, workflow_id, version_no, definition, definition_hash, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		v.ID, v.WorkspaceID, v.WorkflowID, v.VersionNo, def, v.DefinitionHash, v.CreatedBy); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if err := insertNodesEdges(ctx, tx, v.ID, v.Definition); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) PublishWorkflowAtomic(ctx context.Context, workspaceID, versionID, workflowID uuid.UUID, expectedHash string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE workflow_versions SET published_at = now()
		WHERE workspace_id = $1 AND id = $2 AND published_at IS NULL AND definition_hash = $3`,
		workspaceID, versionID, expectedHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	if _, err := tx.Exec(ctx, `
		UPDATE workflows SET status = 'published', updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, workflowID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) PublishWorkflowVersion(ctx context.Context, workspaceID, versionID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_versions SET published_at = now()
		WHERE workspace_id = $1 AND id = $2 AND published_at IS NULL`,
		workspaceID, versionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

// --- Workflow runs ---

const workflowRunSelect = `SELECT id, workspace_id, workflow_id, workflow_version_id, status, trigger_type, started_at, finished_at, trace_id, created_at, created_by, current_node_key, node_results, next_run_at, attempt FROM workflow_runs`

func scanWorkflowRun(row rowScanner) (*domain.WorkflowRun, error) {
	var r domain.WorkflowRun
	var status string
	var rawResults []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.WorkflowID, &r.VersionID, &status, &r.TriggerType, &r.StartedAt, &r.FinishedAt, &r.TraceID, &r.CreatedAt, &r.CreatedBy, &r.CurrentNodeKey, &rawResults, &r.NextRunAt, &r.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = domain.WorkflowRunStatus(status)
	if len(rawResults) > 0 {
		if err := json.Unmarshal(rawResults, &r.NodeResults); err != nil {
			return nil, err
		}
	}
	if r.NodeResults == nil {
		r.NodeResults = []domain.WorkflowNodeResult{}
	}
	return &r, nil
}

func (s *Store) CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error {
	r.CreatedAt = time.Now()
	if r.Status == "" {
		r.Status = domain.WorkflowRunQueued
	}
	if r.TriggerType == "" {
		r.TriggerType = "manual"
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO workflow_runs (id, workspace_id, workflow_id, workflow_version_id, status, trigger_type, trace_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		r.ID, r.WorkspaceID, r.WorkflowID, r.VersionID, string(r.Status), r.TriggerType, r.TraceID, r.CreatedBy)
	return err
}

func (s *Store) GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error) {
	row := s.pool.QueryRow(ctx, workflowRunSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanWorkflowRun(row)
}

func (s *Store) ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error) {
	page = page.Normalized()
	where := "WHERE workspace_id = $1 AND workflow_id = $2"
	args := []any{workspaceID, workflowID}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM workflow_runs "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := workflowRunSelect + " " + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	defer rows.Close()
	var out []domain.WorkflowRun
	for rows.Next() {
		run, err := scanWorkflowRun(rows)
		if err != nil {
			return domain.PageResult[domain.WorkflowRun]{}, err
		}
		out = append(out, *run)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

// ClaimNextWorkflowRun atomically claims the oldest claimable run:
// queued runs, running runs whose delay has elapsed, and running runs
// abandoned by a dead worker (started_at older than the stale window).
// The claim bumps attempt and stamps started_at on first claim.
func (s *Store) ClaimNextWorkflowRun(ctx context.Context) (*domain.WorkflowRun, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE workflow_runs
		SET status = 'running',
		    attempt = attempt + (CASE WHEN status = 'queued' THEN 1
		                              WHEN status = 'running' AND next_run_at IS NULL THEN 1
		                              ELSE 0 END),
		    started_at = COALESCE(started_at, now())
		WHERE id = (
			SELECT r.id FROM workflow_runs r
			JOIN workflows w ON w.id = r.workflow_id
			WHERE w.status NOT IN ('paused', 'archived') AND w.archived_at IS NULL
			  AND (r.status = 'queued'
			   OR (r.status = 'running' AND r.next_run_at IS NOT NULL AND r.next_run_at <= now())
			   OR (r.status = 'running' AND r.next_run_at IS NULL AND r.started_at < now() - interval '10 minutes'))
			ORDER BY r.created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, workspace_id, workflow_id, workflow_version_id, status, trigger_type, started_at, finished_at, trace_id, created_at, created_by, current_node_key, node_results, next_run_at, attempt`)
	return scanWorkflowRun(row)
}

func (s *Store) UpdateWorkflowRunState(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, currentNodeKey *string, results []domain.WorkflowNodeResult, nextRunAt *time.Time, expectedAttempt int) error {
	raw, _ := json.Marshal(results)
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = $3,
		    current_node_key = $4,
		    node_results = $5,
		    next_run_at = $6,
		    finished_at = CASE WHEN $3 IN ('succeeded', 'failed', 'cancelled') THEN now() ELSE finished_at END
		WHERE workspace_id = $1 AND id = $2
		  AND attempt = $7
		  AND status IN ('queued', 'running', 'waiting_approval')`,
		workspaceID, id, string(status), currentNodeKey, raw, nextRunAt, expectedAttempt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) HeartbeatWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID, expectedAttempt int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs SET started_at = now()
		WHERE workspace_id = $1 AND id = $2 AND attempt = $3 AND status = 'running'`,
		workspaceID, id, expectedAttempt)
	return err
}

func (s *Store) RetryWorkflowRun(ctx context.Context, workspaceID, id, userID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = 'queued', next_run_at = NULL, finished_at = NULL,
		    attempt = 0, started_at = NULL,
		    created_by = COALESCE(created_by, $3)
		WHERE workspace_id = $1 AND id = $2 AND status = 'failed'`,
		workspaceID, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) ResumeWorkflowRunAfterApproval(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs SET status = 'queued', next_run_at = NULL
		WHERE workspace_id = $1 AND id = $2 AND status = 'waiting_approval'`,
		workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) CancelWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs SET status = 'cancelled', finished_at = now(), next_run_at = NULL
		WHERE workspace_id = $1 AND id = $2 AND status IN ('queued', 'running', 'waiting_approval')`,
		workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}
