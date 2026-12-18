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

// --- WorkflowRepository (M6 + Stitch alignment) ---

const workflowSelect = `
	SELECT w.id, w.workspace_id, w.slug, w.name, w.description, w.status,
	       w.created_by, w.archived_at, w.created_at, w.updated_at,
	       (SELECT count(*) FROM workflow_runs r WHERE r.workflow_id = w.id),
	       (SELECT max(r.created_at) FROM workflow_runs r WHERE r.workflow_id = w.id),
	       (SELECT count(*) FROM workflow_runs r WHERE r.workflow_id = w.id AND r.status = 'succeeded'),
	       (SELECT count(*) FROM workflow_runs r WHERE r.workflow_id = w.id AND r.status = 'failed'),
	       (SELECT r.status FROM workflow_runs r WHERE r.workflow_id = w.id ORDER BY r.created_at DESC LIMIT 1),
	       w.version, w.trigger_type, w.schedule_kind, w.schedule_time,
	       w.schedule_interval_minutes, w.schedule_timezone, w.next_run_at,
	       w.last_triggered_at, w.webhook_secret_hash, w.webhook_secret_hint,
	       w.github_events, w.github_secret_ref_id, w.github_secret_hint,
	       w.published_version, w.published_name, w.published_steps
	FROM workflows w`

func scanWorkflow(row rowScanner) (*domain.Workflow, error) {
	var w domain.Workflow
	var status, triggerType string
	var githubEvents, publishedSteps []byte
	err := row.Scan(&w.ID, &w.WorkspaceID, &w.Slug, &w.Name, &w.Description, &status,
		&w.CreatedBy, &w.ArchivedAt, &w.CreatedAt, &w.UpdatedAt, &w.RunCount, &w.LastRunAt,
		&w.RunsSucceeded, &w.RunsFailed, &w.LastRunStatus,
		&w.Version, &triggerType, &w.ScheduleKind, &w.ScheduleTime,
		&w.ScheduleIntervalMinutes, &w.ScheduleTimezone, &w.NextRunAt,
		&w.LastTriggeredAt, &w.WebhookSecretHash, &w.WebhookSecretHint,
		&githubEvents, &w.GitHubSecretRefID, &w.GitHubSecretHint,
		&w.PublishedVersion, &w.PublishedName, &publishedSteps)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(githubEvents, &w.GitHubEvents)
	if len(publishedSteps) > 0 {
		_ = json.Unmarshal(publishedSteps, &w.PublishedSteps)
		for i := range w.PublishedSteps {
			if w.PublishedSteps[i].DependsOn == nil {
				w.PublishedSteps[i].DependsOn = []string{}
			}
			if w.PublishedSteps[i].Config == nil {
				w.PublishedSteps[i].Config = map[string]any{}
			}
		}
	}
	if w.GitHubEvents == nil {
		w.GitHubEvents = []string{}
	}
	w.Status = domain.WorkflowStatus(status)
	w.TriggerType = domain.WorkflowTriggerType(triggerType)
	if w.TriggerType == "" {
		w.TriggerType = domain.WorkflowTriggerManual
	}
	if w.ScheduleTimezone == "" {
		w.ScheduleTimezone = "Asia/Jakarta"
	}
	return &w, nil
}

// primaryAccountLabel is the display label of an agent's primary bound
// account ("" when unbound). Used by the builder/inspector properties.
const primaryAccountLabel = `COALESCE((
	SELECT acc.label FROM agent_account_bindings b
	JOIN muse_accounts acc ON acc.id = b.account_id
	WHERE b.agent_id = st.agent_id AND b.binding_role = 'primary' AND b.enabled
	ORDER BY b.priority ASC LIMIT 1), '')`

func (s *Store) loadWorkflowSteps(ctx context.Context, workspaceID, workflowID uuid.UUID) ([]domain.WorkflowStep, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.workspace_id, st.workflow_id, st.step_key, st.position, st.name,
		       st.kind, st.agent_id, COALESCE(a.display_name, ''), `+primaryAccountLabel+`,
		       st.prompt_template, st.depends_on, st.timeout_seconds, st.max_retry,
		       st.on_error, st.output_artifact, st.config, st.pos_x, st.pos_y,
		       st.retry_backoff_seconds, st.escalate_to, st.created_at, st.updated_at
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
		var deps, config []byte
		var kind, onError string
		if err := rows.Scan(&st.ID, &st.WorkspaceID, &st.WorkflowID, &st.StepKey, &st.Position,
			&st.Name, &kind, &st.AgentID, &st.AgentName, &st.AccountLabel,
			&st.PromptTemplate, &deps, &st.TimeoutSeconds, &st.MaxRetry,
			&onError, &st.OutputArtifact, &config, &st.PosX, &st.PosY,
			&st.RetryBackoffSeconds, &st.EscalateTo, &st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		st.Kind = domain.WorkflowStepKind(kind)
		st.OnError = domain.WorkflowOnError(onError)
		_ = json.Unmarshal(deps, &st.DependsOn)
		if st.DependsOn == nil {
			st.DependsOn = []string{}
		}
		_ = json.Unmarshal(config, &st.Config)
		if st.Config == nil {
			st.Config = map[string]any{}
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
		if st.Kind == "" {
			st.Kind = domain.WorkflowStepAgent
		}
		if st.OnError == "" {
			st.OnError = domain.WorkflowOnErrorStop
		}
		deps, _ := json.Marshal(st.DependsOn)
		config, _ := json.Marshal(st.Config)
		if len(config) == 0 || string(config) == "null" {
			config = []byte("{}")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_steps (id, workspace_id, workflow_id, step_key, position, name,
			    kind, agent_id, prompt_template, depends_on, timeout_seconds, max_retry,
			    on_error, output_artifact, config, pos_x, pos_y, retry_backoff_seconds, escalate_to)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
			st.ID, st.WorkspaceID, st.WorkflowID, st.StepKey, st.Position, st.Name,
			string(st.Kind), st.AgentID, st.PromptTemplate, deps, st.TimeoutSeconds,
			st.MaxRetry, string(st.OnError), st.OutputArtifact, config, st.PosX, st.PosY,
			st.RetryBackoffSeconds, st.EscalateTo); err != nil {
			if isUniqueViolation(err) || isForeignKeyViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return nil
}

// insertWorkflowRevision snapshots the definition at its current version.
func insertWorkflowRevision(ctx context.Context, tx pgx.Tx, w *domain.Workflow) error {
	type revStep struct {
		StepKey   string   `json:"step_key"`
		Name      string   `json:"name"`
		Kind      string   `json:"kind"`
		DependsOn []string `json:"depends_on"`
	}
	steps := make([]revStep, 0, len(w.Steps))
	for _, st := range w.Steps {
		steps = append(steps, revStep{StepKey: st.StepKey, Name: st.Name,
			Kind: string(st.Kind), DependsOn: st.DependsOn})
	}
	raw, _ := json.Marshal(steps)
	_, err := tx.Exec(ctx, `
		INSERT INTO workflow_revisions (id, workspace_id, workflow_id, version, name, steps, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (workflow_id, version) DO NOTHING`,
		uuid.New(), w.WorkspaceID, w.ID, w.Version, w.Name, raw, w.CreatedBy)
	return err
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
	if w.Version == 0 {
		w.Version = 1
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflows (id, workspace_id, slug, name, description, status, created_by, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		w.ID, w.WorkspaceID, w.Slug, w.Name, w.Description, string(w.Status), w.CreatedBy, w.Version); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrConflict
		}
		return err
	}
	if err := insertWorkflowSteps(ctx, tx, w); err != nil {
		return err
	}
	if err := insertWorkflowRevision(ctx, tx, w); err != nil {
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
	if err := s.loadWorkflowCanvasData(ctx, w); err != nil {
		return nil, err
	}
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
	if err := s.loadWorkflowCanvasData(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Store) GetWorkflowByID(ctx context.Context, id uuid.UUID) (*domain.Workflow, error) {
	w, err := scanWorkflow(s.pool.QueryRow(ctx, workflowSelect+` WHERE w.id = $1`, id))
	if err != nil {
		return nil, err
	}
	steps, err := s.loadWorkflowSteps(ctx, w.WorkspaceID, w.ID)
	if err != nil {
		return nil, err
	}
	w.Steps = steps
	if err := s.loadWorkflowCanvasData(ctx, w); err != nil {
		return nil, err
	}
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
	var version int
	err = tx.QueryRow(ctx, `
		UPDATE workflows SET slug = $3, name = $4, description = $5,
		    version = version + 1, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL
		RETURNING version`,
		w.WorkspaceID, w.ID, w.Slug, w.Name, w.Description).Scan(&version)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	w.Version = version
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
	if err := insertWorkflowRevision(ctx, tx, w); err != nil {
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

// PublishWorkflow snapshots the current draft definition as the live
// published definition and marks the workflow published, atomically.
// Re-publishing an edited published workflow replaces the snapshot;
// until then trigger/manual runs keep executing the previous snapshot.
func (s *Store) PublishWorkflow(ctx context.Context, w *domain.Workflow) error {
	steps, err := json.Marshal(w.Steps)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows
		SET status = 'published', published_version = $3, published_name = $4,
		    published_steps = $5, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		w.WorkspaceID, w.ID, w.Version, w.Name, steps)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateWorkflowTrigger(ctx context.Context, workspaceID, id uuid.UUID, up ports.WorkflowTriggerUpdate) error {
	tz := up.ScheduleTimezone
	if tz == "" {
		tz = "Asia/Jakarta"
	}
	githubEvents, _ := json.Marshal(up.GitHubEvents)
	if len(githubEvents) == 0 || string(githubEvents) == "null" {
		githubEvents = []byte("[]")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows
		SET trigger_type = $3, schedule_kind = $4, schedule_time = $5,
		    schedule_interval_minutes = $6, schedule_timezone = $7,
		    next_run_at = $8,
		    webhook_secret_hash = CASE
		        WHEN $3 <> 'webhook' THEN NULL
		        WHEN $9 THEN $10 ELSE webhook_secret_hash END,
		    webhook_secret_hint = CASE
		        WHEN $3 <> 'webhook' THEN NULL
		        WHEN $9 THEN $11 ELSE webhook_secret_hint END,
		    github_events = CASE WHEN $3 = 'github' THEN $12::jsonb ELSE '[]'::jsonb END,
		    github_secret_ref_id = CASE
		        WHEN $3 <> 'github' THEN NULL
		        WHEN $13 THEN $14 ELSE github_secret_ref_id END,
		    github_secret_hint = CASE
		        WHEN $3 <> 'github' THEN NULL
		        WHEN $13 THEN $15 ELSE github_secret_hint END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, string(up.TriggerType), up.ScheduleKind, up.ScheduleTime,
		up.ScheduleIntervalMinutes, tz, up.NextRunAt,
		up.SetWebhookSecret, up.WebhookSecretHash, up.WebhookSecretHint,
		githubEvents, up.SetGitHubSecret, up.GitHubSecretRefID, up.GitHubSecretHint)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateWorkflowStepPositions persists canvas drag positions only; it
// deliberately does not bump version or snapshot a revision.
func (s *Store) UpdateWorkflowStepPositions(ctx context.Context, workspaceID, id uuid.UUID, positions []ports.WorkflowStepPosition) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflows WHERE workspace_id=$1 AND id=$2 AND archived_at IS NULL)`,
		workspaceID, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	for _, pos := range positions {
		if _, err := tx.Exec(ctx, `
			UPDATE workflow_steps SET pos_x = $3, pos_y = $4, updated_at = now()
			WHERE workspace_id = $1 AND workflow_id = $2 AND step_key = $5`,
			workspaceID, id, pos.PosX, pos.PosY, pos.StepKey); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListDueScheduledWorkflows(ctx context.Context, now time.Time, limit int) ([]domain.Workflow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, workflowSelect+`
		WHERE w.trigger_type = 'schedule' AND w.status = 'published'
		  AND w.archived_at IS NULL AND w.next_run_at IS NOT NULL AND w.next_run_at <= $1
		ORDER BY w.next_run_at ASC LIMIT $2`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Workflow{}
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

func (s *Store) ClaimScheduledWorkflow(ctx context.Context, id uuid.UUID, expected, next time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows SET next_run_at = $3, last_triggered_at = now(), updated_at = now()
		WHERE id = $1 AND next_run_at = $2 AND trigger_type = 'schedule' AND status = 'published'`,
		id, expected, next)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) ListWorkflowRevisions(ctx context.Context, workspaceID, workflowID uuid.UUID, limit int) ([]domain.WorkflowRevision, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, workflow_id, version, name,
		       jsonb_array_length(steps), created_by, created_at
		FROM workflow_revisions
		WHERE workspace_id = $1 AND workflow_id = $2
		ORDER BY version DESC LIMIT $3`, workspaceID, workflowID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkflowRevision{}
	for rows.Next() {
		var r domain.WorkflowRevision
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.WorkflowID, &r.Version, &r.Name,
			&r.StepCount, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const workflowRunSelect = `
	SELECT r.id, r.workspace_id, r.workflow_id, COALESCE(w.name, ''), r.status, r.trigger_source, r.input,
	       r.partial_from_step_key,
	       r.error_code, r.retry_of_id, r.created_by, r.started_at, r.finished_at, r.idempotency_key,
	       r.created_at, r.updated_at
	FROM workflow_runs r
	LEFT JOIN workflows w ON w.id = r.workflow_id`

func scanWorkflowRun(row rowScanner) (*domain.WorkflowRun, error) {
	var r domain.WorkflowRun
	var status string
	var input []byte
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.WorkflowID, &r.WorkflowName, &status, &r.TriggerSource, &input,
		&r.PartialFromStepKey,
		&r.ErrorCode, &r.RetryOfID, &r.CreatedBy, &r.StartedAt, &r.FinishedAt, &r.IdempotencyKey,
		&r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = domain.WorkflowRunStatus(status)
	if r.TriggerSource == "" {
		r.TriggerSource = "manual"
	}
	r.Input = map[string]any{}
	_ = json.Unmarshal(input, &r.Input)
	return &r, nil
}

func (s *Store) loadWorkflowRunSteps(ctx context.Context, workspaceID, runID uuid.UUID) ([]domain.WorkflowRunStep, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.workspace_id, st.workflow_run_id, st.step_key, st.position, st.name,
		       st.kind, st.agent_id, COALESCE(a.display_name, ''), `+primaryAccountLabel+`,
		       st.prompt_template, st.depends_on, st.timeout_seconds, st.max_retry,
		       st.on_error, st.output_artifact, st.config, st.retry_backoff_seconds,
		       st.escalate_to, st.status, st.attempt, st.data_source, st.approval_id,
		       st.task_id, st.task_run_id, st.result_summary, st.error_code,
		       st.branch_result, st.iteration, st.next_attempt_at, st.last_backoff_seconds,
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
		var deps, config []byte
		var status, kind, onError string
		var dataSource *string
		if err := rows.Scan(&st.ID, &st.WorkspaceID, &st.WorkflowRunID, &st.StepKey, &st.Position,
			&st.Name, &kind, &st.AgentID, &st.AgentName, &st.AccountLabel,
			&st.PromptTemplate, &deps, &st.TimeoutSeconds, &st.MaxRetry,
			&onError, &st.OutputArtifact, &config, &st.RetryBackoffSeconds,
			&st.EscalateTo, &status, &st.Attempt, &dataSource, &st.ApprovalID,
			&st.TaskID, &st.TaskRunID, &st.ResultSummary, &st.ErrorCode,
			&st.BranchResult, &st.Iteration, &st.NextAttemptAt, &st.LastBackoffSeconds,
			&st.StartedAt, &st.FinishedAt, &st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		if dataSource != nil {
			st.DataSource = *dataSource
		}
		st.Status = domain.WorkflowRunStepStatus(status)
		st.Kind = domain.WorkflowStepKind(kind)
		st.OnError = domain.WorkflowOnError(onError)
		_ = json.Unmarshal(deps, &st.DependsOn)
		if st.DependsOn == nil {
			st.DependsOn = []string{}
		}
		_ = json.Unmarshal(config, &st.Config)
		if st.Config == nil {
			st.Config = map[string]any{}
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
	if err := insertWorkflowRunTx(ctx, tx, r); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CreateWorkflowRunRetry claims the single retry slot of a failed or
// cancelled run: an advisory transaction lock keyed by the original run
// serializes concurrent retries (double click, two processes), and the
// existence check plus insert happen in the same transaction, so a run
// can never be retried twice. Retry the retry run instead.
func (s *Store) CreateWorkflowRunRetry(ctx context.Context, r *domain.WorkflowRun) error {
	if r.RetryOfID == nil {
		return domain.ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`,
		"workflow-run-retry:"+r.RetryOfID.String()); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM workflow_runs
		              WHERE workspace_id = $1 AND retry_of_id = $2)`,
		r.WorkspaceID, *r.RetryOfID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return domain.ErrConflict
	}
	if err := insertWorkflowRunTx(ctx, tx, r); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// insertWorkflowRunTx inserts one run and its step snapshot.
func insertWorkflowRunTx(ctx context.Context, tx pgx.Tx, r *domain.WorkflowRun) error {
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	if r.Status == "" {
		r.Status = domain.WorkflowRunQueued
	}
	if r.TriggerSource == "" {
		r.TriggerSource = "manual"
	}
	input, _ := json.Marshal(r.Input)
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflow_runs (id, workspace_id, workflow_id, status, trigger_source, input, partial_from_step_key, retry_of_id, created_by, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		r.ID, r.WorkspaceID, r.WorkflowID, string(r.Status), r.TriggerSource, input, r.PartialFromStepKey, r.RetryOfID, r.CreatedBy, r.IdempotencyKey); err != nil {
		if isForeignKeyViolation(err) || isUniqueViolation(err) {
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
		if st.Kind == "" {
			st.Kind = domain.WorkflowStepAgent
		}
		if st.OnError == "" {
			st.OnError = domain.WorkflowOnErrorStop
		}
		deps, _ := json.Marshal(st.DependsOn)
		config, _ := json.Marshal(st.Config)
		if len(config) == 0 || string(config) == "null" {
			config = []byte("{}")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_run_steps (id, workspace_id, workflow_run_id, step_key, position, name,
			    kind, agent_id, prompt_template, depends_on, timeout_seconds, max_retry, on_error,
			    output_artifact, config, retry_backoff_seconds, escalate_to, status, attempt, data_source,
			    approval_id, task_id, task_run_id, result_summary,
			    error_code, branch_result, iteration, next_attempt_at, last_backoff_seconds,
			    started_at, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31)`,
			st.ID, st.WorkspaceID, st.WorkflowRunID, st.StepKey, st.Position, st.Name,
			string(st.Kind), st.AgentID, st.PromptTemplate, deps, st.TimeoutSeconds, st.MaxRetry,
			string(st.OnError), st.OutputArtifact, config, st.RetryBackoffSeconds, st.EscalateTo,
			string(st.Status), st.Attempt, dataSourceArg(st.DataSource), st.ApprovalID,
			st.TaskID, st.TaskRunID, st.ResultSummary, st.ErrorCode,
			st.BranchResult, st.Iteration, st.NextAttemptAt, st.LastBackoffSeconds,
			st.StartedAt, st.FinishedAt); err != nil {
			if isUniqueViolation(err) || isForeignKeyViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return nil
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

// GetWorkflowRunByIdempotencyKey finds the run a previous submission
// with the same idempotency key created (dedupe lookup).
func (s *Store) GetWorkflowRunByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.WorkflowRun, error) {
	r, err := scanWorkflowRun(s.pool.QueryRow(ctx, workflowRunSelect+` WHERE r.workspace_id = $1 AND r.idempotency_key = $2`, workspaceID, key))
	if err != nil {
		return nil, err
	}
	steps, err := s.loadWorkflowRunSteps(ctx, workspaceID, r.ID)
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
		    task_id = CASE WHEN $10 OR $18 THEN NULL ELSE COALESCE($4, task_id) END,
		    task_run_id = CASE WHEN $10 OR $18 THEN NULL ELSE COALESCE($5, task_run_id) END,
		    approval_id = CASE WHEN $10 OR $18 THEN NULL ELSE COALESCE($11, approval_id) END,
		    attempt = CASE WHEN $18 THEN 0 ELSE COALESCE($12, attempt) END,
		    result_summary = CASE WHEN $18 THEN NULL ELSE COALESCE($6, result_summary) END,
		    error_code = CASE WHEN $18 THEN NULL ELSE COALESCE($7, error_code) END,
		    branch_result = CASE WHEN $18 THEN NULL ELSE COALESCE($13, branch_result) END,
		    iteration = COALESCE($14, iteration),
		    next_attempt_at = CASE WHEN $16 OR $18 THEN NULL
		                           ELSE COALESCE($15, next_attempt_at) END,
		    last_backoff_seconds = COALESCE($17, last_backoff_seconds),
		    started_at = CASE WHEN $10 OR $18 THEN NULL
		                      WHEN $8 AND started_at IS NULL THEN now() ELSE started_at END,
		    finished_at = CASE WHEN $10 OR $18 THEN NULL
		                       WHEN $9 THEN now() ELSE finished_at END,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`,
		workspaceID, stepID, string(up.Status), up.TaskID, up.TaskRunID,
		up.ResultSummary, up.ErrorCode, up.MarkStarted, up.MarkFinished,
		up.ClearTask, up.ApprovalID, up.Attempt, up.BranchResult, up.Iteration,
		up.NextAttemptAt, up.ClearNextAttempt, up.LastBackoffSeconds, up.ResetForLoop)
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

// WorkflowRunMetrics derives real metrics: token counts only from
// provider-reported usage keys (total_tokens, or input+output token
// pairs — mock "units" deliberately do not count as tokens), and MCP
// tool invocations joined through the step task runs of this run.
func (s *Store) WorkflowRunMetrics(ctx context.Context, workspaceID, runID uuid.UUID) (*ports.WorkflowRunMetrics, error) {
	out := &ports.WorkflowRunMetrics{TokensByStep: map[string]int64{}, ToolCalls: []domain.WorkflowToolCall{}}
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(t.input->>'workflow_step_key', ''), tr.usage
		FROM task_runs tr
		JOIN tasks t ON t.id = tr.task_id
		WHERE tr.workspace_id = $1 AND tr.workflow_run_id = $2`, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var stepKey string
		var usageRaw []byte
		if err := rows.Scan(&stepKey, &usageRaw); err != nil {
			rows.Close()
			return nil, err
		}
		if stepKey == "" || len(usageRaw) == 0 {
			continue
		}
		var usage map[string]any
		if json.Unmarshal(usageRaw, &usage) != nil {
			continue
		}
		if tokens, ok := tokensFromUsage(usage); ok {
			out.TokensByStep[stepKey] += tokens
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	invRows, err := s.pool.Query(ctx, `
		SELECT ti.id, COALESCE(wrs.step_key, t.input->>'workflow_step_key', ''),
		       ti.tool_name, ti.status, ti.duration_ms, ti.error_code,
		       ti.input_redacted, ti.created_at, ti.finished_at
		FROM tool_invocations ti
		LEFT JOIN task_runs tr ON tr.id = ti.run_id
		LEFT JOIN tasks t ON t.id = tr.task_id
		LEFT JOIN workflow_run_steps wrs ON wrs.id = ti.workflow_run_step_id
		WHERE ti.workspace_id = $1
		  AND (tr.workflow_run_id = $2 OR wrs.workflow_run_id = $2)
		ORDER BY ti.created_at ASC`, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	defer invRows.Close()
	for invRows.Next() {
		var call domain.WorkflowToolCall
		var inputRaw []byte
		if err := invRows.Scan(&call.ID, &call.StepKey, &call.ToolName, &call.Status,
			&call.DurationMs, &call.ErrorCode, &inputRaw, &call.CreatedAt, &call.FinishedAt); err != nil {
			return nil, err
		}
		if len(inputRaw) > 0 {
			_ = json.Unmarshal(inputRaw, &call.Input)
		}
		out.ToolCalls = append(out.ToolCalls, call)
	}
	return out, invRows.Err()
}

// tokensFromUsage extracts a token total from provider usage. Only
// explicit token keys count; anything else means "not reported".
func tokensFromUsage(usage map[string]any) (int64, bool) {
	num := func(key string) (int64, bool) {
		v, ok := usage[key]
		if !ok {
			return 0, false
		}
		f, ok := v.(float64)
		if !ok || f < 0 {
			return 0, false
		}
		return int64(f), true
	}
	if total, ok := num("total_tokens"); ok {
		return total, true
	}
	for _, pair := range [][2]string{
		{"input_tokens", "output_tokens"},
		{"prompt_tokens", "completion_tokens"},
	} {
		in, inOK := num(pair[0])
		out, outOK := num(pair[1])
		if inOK && outOK {
			return in + out, true
		}
	}
	return 0, false
}

// dataSourceArg maps the empty data source to SQL NULL.
func dataSourceArg(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// loadWorkflowCanvasData attaches sticky notes and pinned data to a
// workflow definition (builder canvas state, n8n parity).
func (s *Store) loadWorkflowCanvasData(ctx context.Context, w *domain.Workflow) error {
	w.StickyNotes = []domain.WorkflowStickyNote{}
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, workflow_id, text, color, pos_x, pos_y, width, height,
		       created_at, updated_at
		FROM workflow_sticky_notes
		WHERE workspace_id = $1 AND workflow_id = $2
		ORDER BY sort_order ASC, created_at ASC, id ASC`, w.WorkspaceID, w.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n domain.WorkflowStickyNote
		if err := rows.Scan(&n.ID, &n.WorkspaceID, &n.WorkflowID, &n.Text, &n.Color,
			&n.PosX, &n.PosY, &n.Width, &n.Height, &n.CreatedAt, &n.UpdatedAt); err != nil {
			rows.Close()
			return err
		}
		w.StickyNotes = append(w.StickyNotes, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	w.PinnedData = []domain.WorkflowPinnedData{}
	pinRows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, workflow_id, step_key, data, source, source_run_id,
		       created_by, created_at, updated_at
		FROM workflow_pinned_data
		WHERE workspace_id = $1 AND workflow_id = $2
		ORDER BY step_key ASC`, w.WorkspaceID, w.ID)
	if err != nil {
		return err
	}
	defer pinRows.Close()
	for pinRows.Next() {
		var pin domain.WorkflowPinnedData
		var raw []byte
		if err := pinRows.Scan(&pin.ID, &pin.WorkspaceID, &pin.WorkflowID, &pin.StepKey,
			&raw, &pin.Source, &pin.SourceRunID, &pin.CreatedBy,
			&pin.CreatedAt, &pin.UpdatedAt); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &pin.Data)
		w.PinnedData = append(w.PinnedData, pin)
	}
	return pinRows.Err()
}

// ReplaceWorkflowStickyNotes replaces all canvas notes of one workflow
// in a single transaction; note IDs come from the client so undo/redo
// snapshots keep stable identities.
func (s *Store) ReplaceWorkflowStickyNotes(ctx context.Context, workspaceID, workflowID uuid.UUID, notes []domain.WorkflowStickyNote) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflows WHERE workspace_id=$1 AND id=$2 AND archived_at IS NULL)`,
		workspaceID, workflowID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workflow_sticky_notes WHERE workspace_id = $1 AND workflow_id = $2`,
		workspaceID, workflowID); err != nil {
		return err
	}
	for i := range notes {
		n := &notes[i]
		if n.ID == uuid.Nil {
			n.ID = uuid.New()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO workflow_sticky_notes (id, workspace_id, workflow_id, text, color,
			    pos_x, pos_y, width, height, sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			ON CONFLICT (id) DO UPDATE SET text = EXCLUDED.text, color = EXCLUDED.color,
			    pos_x = EXCLUDED.pos_x, pos_y = EXCLUDED.pos_y,
			    width = EXCLUDED.width, height = EXCLUDED.height,
			    sort_order = EXCLUDED.sort_order, updated_at = now()
			WHERE workflow_sticky_notes.workspace_id = EXCLUDED.workspace_id
			  AND workflow_sticky_notes.workflow_id = EXCLUDED.workflow_id`,
			n.ID, workspaceID, workflowID, n.Text, n.Color,
			n.PosX, n.PosY, n.Width, n.Height, i); err != nil {
			if isUniqueViolation(err) || isForeignKeyViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) UpsertWorkflowPinnedData(ctx context.Context, pin *domain.WorkflowPinnedData) error {
	if pin.ID == uuid.Nil {
		pin.ID = uuid.New()
	}
	raw, err := json.Marshal(pin.Data)
	if err != nil {
		return domain.ErrInvalidInput
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflows WHERE workspace_id=$1 AND id=$2 AND archived_at IS NULL)`,
		pin.WorkspaceID, pin.WorkflowID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO workflow_pinned_data (id, workspace_id, workflow_id, step_key, data,
		    source, source_run_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (workflow_id, step_key) DO UPDATE SET
		    data = EXCLUDED.data, source = EXCLUDED.source,
		    source_run_id = EXCLUDED.source_run_id, created_by = EXCLUDED.created_by,
		    updated_at = now()`,
		pin.ID, pin.WorkspaceID, pin.WorkflowID, pin.StepKey, raw,
		pin.Source, pin.SourceRunID, pin.CreatedBy)
	if isForeignKeyViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) DeleteWorkflowPinnedData(ctx context.Context, workspaceID, workflowID uuid.UUID, stepKey string) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM workflow_pinned_data
		WHERE workspace_id = $1 AND workflow_id = $2 AND step_key = $3`,
		workspaceID, workflowID, stepKey)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// LatestWorkflowStepResults returns the newest succeeded result per step
// key across all runs of the workflow (partial execution + pin source).
func (s *Store) LatestWorkflowStepResults(ctx context.Context, workspaceID, workflowID uuid.UUID) (map[string]ports.LatestWorkflowStepResult, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (st.step_key)
		       st.step_key, COALESCE(st.result_summary, ''), st.branch_result,
		       st.workflow_run_id, st.finished_at
		FROM workflow_run_steps st
		JOIN workflow_runs r ON r.id = st.workflow_run_id
		WHERE st.workspace_id = $1 AND r.workflow_id = $2 AND st.status = 'succeeded'
		ORDER BY st.step_key, r.created_at DESC, st.finished_at DESC NULLS LAST`,
		workspaceID, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ports.LatestWorkflowStepResult{}
	for rows.Next() {
		var res ports.LatestWorkflowStepResult
		if err := rows.Scan(&res.StepKey, &res.Result, &res.BranchResult,
			&res.RunID, &res.FinishedAt); err != nil {
			return nil, err
		}
		out[res.StepKey] = res
	}
	return out, rows.Err()
}

var _ ports.WorkflowRepository = (*Store)(nil)
