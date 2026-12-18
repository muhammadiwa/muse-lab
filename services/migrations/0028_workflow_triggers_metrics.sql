-- +migrate Up
-- Workflow Stitch alignment: triggers (schedule/webhook), per-step
-- properties (kind/timeout/max_retry/on_error/output artifact), run
-- trigger source, step attempts + approval gate link, workflow version
-- revisions. Token/tool-call metrics are derived from the existing
-- task_runs.usage and tool_invocations rows, so no metric columns here.

ALTER TABLE workflows
    ADD COLUMN trigger_type text NOT NULL DEFAULT 'manual'
        CHECK (trigger_type IN ('manual','schedule','webhook')),
    ADD COLUMN schedule_kind text NULL
        CHECK (schedule_kind IN ('daily','interval')),
    ADD COLUMN schedule_time text NULL,
    ADD COLUMN schedule_interval_minutes int NULL
        CHECK (schedule_interval_minutes IS NULL OR schedule_interval_minutes BETWEEN 1 AND 10080),
    ADD COLUMN schedule_timezone text NOT NULL DEFAULT 'Asia/Jakarta',
    ADD COLUMN next_run_at timestamptz NULL,
    ADD COLUMN last_triggered_at timestamptz NULL,
    ADD COLUMN webhook_secret_hash text NULL,
    ADD COLUMN webhook_secret_hint text NULL,
    ADD COLUMN version int NOT NULL DEFAULT 1;

CREATE INDEX idx_workflows_schedule_due
    ON workflows (next_run_at)
    WHERE trigger_type = 'schedule' AND status = 'published' AND archived_at IS NULL;

ALTER TABLE workflow_steps
    ADD COLUMN kind text NOT NULL DEFAULT 'agent'
        CHECK (kind IN ('agent','approval')),
    ADD COLUMN timeout_seconds int NOT NULL DEFAULT 0
        CHECK (timeout_seconds BETWEEN 0 AND 86400),
    ADD COLUMN max_retry int NOT NULL DEFAULT 0
        CHECK (max_retry BETWEEN 0 AND 10),
    ADD COLUMN on_error text NOT NULL DEFAULT 'stop'
        CHECK (on_error IN ('stop','continue')),
    ADD COLUMN output_artifact text NULL;
ALTER TABLE workflow_steps ALTER COLUMN agent_id DROP NOT NULL;

ALTER TABLE workflow_runs
    ADD COLUMN trigger_source text NOT NULL DEFAULT 'manual'
        CHECK (trigger_source IN ('manual','schedule','webhook','test'));

ALTER TABLE workflow_run_steps
    ADD COLUMN kind text NOT NULL DEFAULT 'agent'
        CHECK (kind IN ('agent','approval')),
    ADD COLUMN timeout_seconds int NOT NULL DEFAULT 0,
    ADD COLUMN max_retry int NOT NULL DEFAULT 0,
    ADD COLUMN on_error text NOT NULL DEFAULT 'stop'
        CHECK (on_error IN ('stop','continue')),
    ADD COLUMN output_artifact text NULL,
    ADD COLUMN attempt int NOT NULL DEFAULT 0,
    ADD COLUMN approval_id uuid NULL REFERENCES approvals(id) ON DELETE SET NULL;
ALTER TABLE workflow_run_steps ALTER COLUMN agent_id DROP NOT NULL;

CREATE TABLE workflow_revisions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id  uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    version      int NOT NULL,
    name         text NOT NULL,
    steps        jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_by   uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_workflow_revisions_version UNIQUE (workflow_id, version)
);

CREATE INDEX idx_workflow_revisions_workflow
    ON workflow_revisions (workflow_id, version DESC);

-- +migrate Down
DROP TABLE workflow_revisions;
ALTER TABLE workflow_run_steps
    DROP COLUMN approval_id,
    DROP COLUMN attempt,
    DROP COLUMN output_artifact,
    DROP COLUMN on_error,
    DROP COLUMN max_retry,
    DROP COLUMN timeout_seconds,
    DROP COLUMN kind;
ALTER TABLE workflow_run_steps ALTER COLUMN agent_id SET NOT NULL;
ALTER TABLE workflow_runs DROP COLUMN trigger_source;
ALTER TABLE workflow_steps
    DROP COLUMN output_artifact,
    DROP COLUMN on_error,
    DROP COLUMN max_retry,
    DROP COLUMN timeout_seconds,
    DROP COLUMN kind;
ALTER TABLE workflow_steps ALTER COLUMN agent_id SET NOT NULL;
DROP INDEX idx_workflows_schedule_due;
ALTER TABLE workflows
    DROP COLUMN version,
    DROP COLUMN webhook_secret_hint,
    DROP COLUMN webhook_secret_hash,
    DROP COLUMN last_triggered_at,
    DROP COLUMN next_run_at,
    DROP COLUMN schedule_timezone,
    DROP COLUMN schedule_interval_minutes,
    DROP COLUMN schedule_time,
    DROP COLUMN schedule_kind,
    DROP COLUMN trigger_type;
