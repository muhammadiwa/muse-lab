package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- WorkflowRepository (M6) ---

const workflowSelect = `
	SELECT w.id, w.workspace_id, w.slug, w.name, w.description, w.status,
	       w.created_by, w.archived_at, w.created_at, w.updated_at,
	       (SELECT count(*) FROM workflow_runs r WHERE r.workflow_id = w.id),
	       (SELECT max(r.created_at) FROM workflow_runs r WHERE r.workflow_id = w.id)
	FROM workflows w`

func scanWorkflow(row rowScanner) (*domain.Workflow, error) {
	var w domain.Workflow
	var status string
	err := row.Scan(&w.ID, &w.WorkspaceID, &w.Slug, &w.Name, &w.Description, &status,
		&w.CreatedBy, &w.ArchivedAt, &w.CreatedAt, &w.UpdatedAt, &w.RunCount, &w.LastRunAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	w.Status = domain.WorkflowStatus(status)
	return &w, nil
}

func (s *Store) loadWorkflowSteps(ctx context.Context, workspaceID, workflowID uuid.UUID) ([]domain.WorkflowStep, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.workspace_id, st.workflow_id, st.step_key, st.position, st.name,
		       st.agent_id, COALESCE(a.display_name, ''), st.prompt_template, st.depends_on,
		       st.created_at, st.updated_at
		FROM workflow_steps st
		LEFT JOIN agents a ON a.id = st.agent_id
		WHERE st.workspace_id = $1 AND st.workflow_id = $2
		ORDER BY st.position ASC`, workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkflowStep{}
	for rows.Next() {
		var st domain.WorkflowStep
		var deps []byte
		if err := rows.Scan(&st.ID, &st.WorkspaceID, &st.WorkflowID, &st.StepKey, &st.Position,
			&st.Name, &st.AgentID, &st.AgentName, &st.PromptTemplate, &deps,
			&st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(deps, &st.DependsOn)
		if st.DependsOn == nil {
			st.DependsOn = []string{}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func insertWorkflowSteps(ctx context.Context, tx pgx.Tx, w *domain.Workflow) error {
	for i := range w.Steps {
		st := &w.Steps[i]
		if st.ID == uuid.Nil {
			st.ID = uuid.New()
		}
		st.WorkspaceID = w.WorkspaceID
		st.WorkflowID = w.ID
		deps, _ := json.Marshal(st.DependsOn)
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_steps (id, workspace_id, workflow_id, step_key, position, name, agent_id, prompt_template, depends_on)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			st.ID, st.WorkspaceID, st.WorkflowID, st.StepKey, st.Position, st.Name,
			st.AgentID, st.PromptTemplate, deps); err != nil {
			if isUniqueViolation(err) || isForeignKeyViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return nil
}

func (s *Store) CreateWorkflow(ctx context.Context, w *domain.Workflow) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	w.CreatedAt = time.Now()
	w.UpdatedAt = w.CreatedAt
	if w.Status == "" {
		w.Status = domain.WorkflowDraft
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflows (id, workspace_id, slug, name, description, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		w.ID, w.WorkspaceID, w.Slug, w.Name, w.Description, string(w.Status), w.CreatedBy); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if err := insertWorkflowSteps(ctx, tx, w); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error) {
	w, err := scanWorkflow(s.pool.QueryRow(ctx, workflowSelect+` WHERE w.workspace_id = $1 AND w.id = $2`, workspaceID, id))
	if err != nil {
		return nil, err
	}
	steps, err := s.loadWorkflowSteps(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	w.Steps = steps
	return w, nil
}

func (s *Store) GetWorkflowBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*domain.Workflow, error) {
	w, err := scanWorkflow(s.pool.QueryRow(ctx, workflowSelect+` WHERE w.workspace_id = $1 AND w.slug = $2`, workspaceID, slug))
	if err != nil {
		return nil, err
	}
	steps, err := s.loadWorkflowSteps(ctx, workspaceID, w.ID)
	if err != nil {
		return nil, err
	}
	w.Steps = steps
	return w, nil
}

func (s *Store) ListWorkflowsPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error) {
	page = page.Normalized()
	where := "w.workspace_id = $1 AND w.archived_at IS NULL"
	args := []any{workspaceID}
	if status != "" {
		args = append(args, status)
		where += " AND w.status = $2"
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM workflows w WHERE "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := s.pool.Query(ctx, workflowSelect+" WHERE "+where+" ORDER BY w.created_at ASC LIMIT $"+itoa(len(args)-1)+" OFFSET $"+itoa(len(args)), args...)
	if err != nil {
		return domain.PageResult[domain.Workflow]{}, err
	}
	defer rows.Close()
	out := []domain.Workflow{}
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
	for i := range out {
		steps, err := s.loadWorkflowSteps(ctx, workspaceID, out[i].ID)
		if err != nil {
			return domain.PageResult[domain.Workflow]{}, err
		}
		out[i].Steps = steps
	}
	return domain.NewPageResult(out, page, total), nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func (s *Store) UpdateWorkflow(ctx context.Context, w *domain.Workflow) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE workflows SET slug = $3, name = $4, description = $5, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		w.WorkspaceID, w.ID, w.Slug, w.Name, w.Description)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workflow_steps WHERE workspace_id = $1 AND workflow_id = $2`,
		w.WorkspaceID, w.ID); err != nil {
		return err
	}
	for i := range w.Steps {
		w.Steps[i].ID = uuid.New()
	}
	if err := insertWorkflowSteps(ctx, tx, w); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetWorkflowStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowStatus) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows
		SET status = $3,
		    archived_at = CASE WHEN $3 = 'archived' THEN now() ELSE archived_at END,
		    updated_at = now()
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

const workflowRunSelect = `
	SELECT r.id, r.workspace_id, r.workflow_id, COALESCE(w.name, ''), r.status, r.input,
	       r.error_code, r.retry_of_id, r.created_by, r.started_at, r.finished_at,
	       r.created_at, r.updated_at
	FROM workflow_runs r
	LEFT JOIN workflows w ON w.id = r.workflow_id`

func scanWorkflowRun(row rowScanner) (*domain.WorkflowRun, error) {
	var r domain.WorkflowRun
	var status string
	var input []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.WorkflowID, &r.WorkflowName, &status, &input,
		&r.ErrorCode, &r.RetryOfID, &r.CreatedBy, &r.StartedAt, &r.FinishedAt,
		&r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = domain.WorkflowRunStatus(status)
	r.Input = map[string]any{}
	_ = json.Unmarshal(input, &r.Input)
	return &r, nil
}

func (s *Store) loadWorkflowRunSteps(ctx context.Context, workspaceID, runID uuid.UUID) ([]domain.WorkflowRunStep, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.workspace_id, st.workflow_run_id, st.step_key, st.position, st.name,
		       st.agent_id, COALESCE(a.display_name, ''), st.prompt_template, st.depends_on,
		       st.status, st.task_id, st.task_run_id, st.result_summary, st.error_code,
		       st.started_at, st.finished_at, st.created_at, st.updated_at
		FROM workflow_run_steps st
		LEFT JOIN agents a ON a.id = st.agent_id
		WHERE st.workspace_id = $1 AND st.workflow_run_id = $2
		ORDER BY st.position ASC`, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkflowRunStep{}
	for rows.Next() {
		var st domain.WorkflowRunStep
		var deps []byte
		var status string
		if err := rows.Scan(&st.ID, &st.WorkspaceID, &st.WorkflowRunID, &st.StepKey, &st.Position,
			&st.Name, &st.AgentID, &st.AgentName, &st.PromptTemplate, &deps, &status,
			&st.TaskID, &st.TaskRunID, &st.ResultSummary, &st.ErrorCode,
			&st.StartedAt, &st.FinishedAt, &st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		st.Status = domain.WorkflowRunStepStatus(status)
		_ = json.Unmarshal(deps, &st.DependsOn)
		if st.DependsOn == nil {
			st.DependsOn = []string{}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	if r.Status == "" {
		r.Status = domain.WorkflowRunQueued
	}
	input, _ := json.Marshal(r.Input)
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflow_runs (id, workspace_id, workflow_id, status, input, retry_of_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		r.ID, r.WorkspaceID, r.WorkflowID, string(r.Status), input, r.RetryOfID, r.CreatedBy); err != nil {
		if isForeignKeyViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	for i := range r.Steps {
		st := &r.Steps[i]
		if st.ID == uuid.Nil {
			st.ID = uuid.New()
		}
		st.WorkspaceID = r.WorkspaceID
		st.WorkflowRunID = r.ID
		if st.Status == "" {
			st.Status = domain.WorkflowStepPending
		}
		deps, _ := json.Marshal(st.DependsOn)
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_run_steps (id, workspace_id, workflow_run_id, step_key, position, name,
			    agent_id, prompt_template, depends_on, status, task_id, task_run_id, result_summary, error_code,
			    started_at, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			st.ID, st.WorkspaceID, st.WorkflowRunID, st.StepKey, st.Position, st.Name,
			st.AgentID, st.PromptTemplate, deps, string(st.Status), st.TaskID, st.TaskRunID,
			st.ResultSummary, st.ErrorCode, st.StartedAt, st.FinishedAt); err != nil {
			if isUniqueViolation(err) || isForeignKeyViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error) {
	r, err := scanWorkflowRun(s.pool.QueryRow(ctx, workflowRunSelect+` WHERE r.workspace_id = $1 AND r.id = $2`, workspaceID, id))
	if err != nil {
		return nil, err
	}
	steps, err := s.loadWorkflowRunSteps(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	r.Steps = steps
	return r, nil
}

func (s *Store) ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM workflow_runs WHERE workspace_id = $1 AND workflow_id = $2`,
		workspaceID, workflowID).Scan(&total); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	rows, err := s.pool.Query(ctx, workflowRunSelect+`
		WHERE r.workspace_id = $1 AND r.workflow_id = $2
		ORDER BY r.created_at DESC LIMIT $3 OFFSET $4`,
		workspaceID, workflowID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	defer rows.Close()
	out := []domain.WorkflowRun{}
	for rows.Next() {
		r, err := scanWorkflowRun(rows)
		if err != nil {
			return domain.PageResult[domain.WorkflowRun]{}, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.WorkflowRun]{}, err
	}
	for i := range out {
		steps, err := s.loadWorkflowRunSteps(ctx, workspaceID, out[i].ID)
		if err != nil {
			return domain.PageResult[domain.WorkflowRun]{}, err
		}
		out[i].Steps = steps
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) ListActiveWorkflowRuns(ctx context.Context, limit int) ([]domain.WorkflowRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, workflowRunSelect+`
		WHERE r.status IN ('queued','running')
		ORDER BY r.created_at ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkflowRun{}
	for rows.Next() {
		r, err := scanWorkflowRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, errorCode *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = $3,
		    error_code = COALESCE($4, error_code),
		    started_at = CASE WHEN $3 = 'running' AND started_at IS NULL THEN now() ELSE started_at END,
		    finished_at = CASE WHEN $3 IN ('succeeded','failed','cancelled') THEN now() ELSE finished_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`,
		workspaceID, id, string(status), errorCode)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateWorkflowRunStep(ctx context.Context, workspaceID, stepID uuid.UUID, up ports.WorkflowRunStepUpdate) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_run_steps
		SET status = $3,
		    task_id = COALESCE($4, task_id),
		    task_run_id = COALESCE($5, task_run_id),
		    result_summary = COALESCE($6, result_summary),
		    error_code = COALESCE($7, error_code),
		    started_at = CASE WHEN $8 AND started_at IS NULL THEN now() ELSE started_at END,
		    finished_at = CASE WHEN $9 THEN now() ELSE finished_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`,
		workspaceID, stepID, string(up.Status), up.TaskID, up.TaskRunID,
		up.ResultSummary, up.ErrorCode, up.MarkStarted, up.MarkFinished)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) LinkTaskRunWorkflow(ctx context.Context, workspaceID, taskRunID, workflowRunID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE task_runs SET workflow_run_id = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, taskRunID, workflowRunID)
	return err
}

var _ ports.WorkflowRepository = (*Store)(nil)
