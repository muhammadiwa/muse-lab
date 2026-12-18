-- +migrate Up
-- Workflow completion: MCP/adapter/condition step kinds with per-step
-- config, canvas positions, retry backoff + on-error escalation, branch
-- results and loop iterations on run steps, GitHub webhook trigger
-- (HMAC secret envelope-encrypted in the vault via secret_references),
-- and tool invocations linkable to a workflow run step.

ALTER TABLE workflows
    DROP CONSTRAINT workflows_trigger_type_check,
    ADD CONSTRAINT workflows_trigger_type_check
        CHECK (trigger_type IN ('manual','schedule','webhook','github')),
    ADD COLUMN github_events jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN github_secret_ref_id uuid NULL REFERENCES secret_references(id) ON DELETE SET NULL,
    ADD COLUMN github_secret_hint text NULL;

ALTER TABLE workflow_steps
    DROP CONSTRAINT workflow_steps_kind_check,
    ADD CONSTRAINT workflow_steps_kind_check
        CHECK (kind IN ('agent','approval','mcp','adapter','condition')),
    DROP CONSTRAINT workflow_steps_on_error_check,
    ADD CONSTRAINT workflow_steps_on_error_check
        CHECK (on_error IN ('stop','continue','escalate')),
    ADD COLUMN config jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN pos_x double precision NOT NULL DEFAULT 0,
    ADD COLUMN pos_y double precision NOT NULL DEFAULT 0,
    ADD COLUMN retry_backoff_seconds int NOT NULL DEFAULT 0
        CHECK (retry_backoff_seconds BETWEEN 0 AND 3600),
    ADD COLUMN escalate_to text NULL;

ALTER TABLE workflow_runs
    DROP CONSTRAINT workflow_runs_trigger_source_check,
    ADD CONSTRAINT workflow_runs_trigger_source_check
        CHECK (trigger_source IN ('manual','schedule','webhook','test','github'));

ALTER TABLE workflow_run_steps
    DROP CONSTRAINT workflow_run_steps_kind_check,
    ADD CONSTRAINT workflow_run_steps_kind_check
        CHECK (kind IN ('agent','approval','mcp','adapter','condition')),
    DROP CONSTRAINT workflow_run_steps_on_error_check,
    ADD CONSTRAINT workflow_run_steps_on_error_check
        CHECK (on_error IN ('stop','continue','escalate')),
    ADD COLUMN config jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN retry_backoff_seconds int NOT NULL DEFAULT 0,
    ADD COLUMN escalate_to text NULL,
    ADD COLUMN branch_result boolean NULL,
    ADD COLUMN iteration int NOT NULL DEFAULT 0,
    ADD COLUMN next_attempt_at timestamptz NULL,
    ADD COLUMN last_backoff_seconds int NOT NULL DEFAULT 0;

ALTER TABLE tool_invocations
    ADD COLUMN workflow_run_step_id uuid NULL
        REFERENCES workflow_run_steps(id) ON DELETE SET NULL;

CREATE INDEX idx_tool_invocations_workflow_step
    ON tool_invocations (workflow_run_step_id, created_at)
    WHERE workflow_run_step_id IS NOT NULL;

-- +migrate Down
DROP INDEX idx_tool_invocations_workflow_step;
ALTER TABLE tool_invocations DROP COLUMN workflow_run_step_id;
ALTER TABLE workflow_run_steps
    DROP COLUMN last_backoff_seconds,
    DROP COLUMN next_attempt_at,
    DROP COLUMN iteration,
    DROP COLUMN branch_result,
    DROP COLUMN escalate_to,
    DROP COLUMN retry_backoff_seconds,
    DROP COLUMN config,
    DROP CONSTRAINT workflow_run_steps_on_error_check,
    ADD CONSTRAINT workflow_run_steps_on_error_check
        CHECK (on_error IN ('stop','continue')),
    DROP CONSTRAINT workflow_run_steps_kind_check,
    ADD CONSTRAINT workflow_run_steps_kind_check
        CHECK (kind IN ('agent','approval'));
ALTER TABLE workflow_runs
    DROP CONSTRAINT workflow_runs_trigger_source_check,
    ADD CONSTRAINT workflow_runs_trigger_source_check
        CHECK (trigger_source IN ('manual','schedule','webhook','test'));
ALTER TABLE workflow_steps
    DROP COLUMN escalate_to,
    DROP COLUMN retry_backoff_seconds,
    DROP COLUMN pos_y,
    DROP COLUMN pos_x,
    DROP COLUMN config,
    DROP CONSTRAINT workflow_steps_on_error_check,
    ADD CONSTRAINT workflow_steps_on_error_check
        CHECK (on_error IN ('stop','continue')),
    DROP CONSTRAINT workflow_steps_kind_check,
    ADD CONSTRAINT workflow_steps_kind_check
        CHECK (kind IN ('agent','approval'));
ALTER TABLE workflows
    DROP COLUMN github_secret_hint,
    DROP COLUMN github_secret_ref_id,
    DROP COLUMN github_events,
    DROP CONSTRAINT workflows_trigger_type_check,
    ADD CONSTRAINT workflows_trigger_type_check
        CHECK (trigger_type IN ('manual','schedule','webhook'));
