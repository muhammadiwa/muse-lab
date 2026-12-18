-- +migrate Up
-- M7 draft-vs-live workflow + run idempotency.
-- published_steps is the immutable live definition snapshot taken at
-- publish time: editing a published workflow changes only the draft
-- (workflow_steps) until the operator publishes again. Trigger/manual
-- runs execute the snapshot; test/partial runs execute the draft.
-- Existing published workflows are backfilled from their current steps
-- so their live definition does not change across the upgrade.

ALTER TABLE workflows
    ADD COLUMN published_version int NULL,
    ADD COLUMN published_name text NULL,
    ADD COLUMN published_steps jsonb NULL;

UPDATE workflows w
SET published_version = w.version,
    published_name = w.name,
    published_steps = COALESCE((
        SELECT jsonb_agg(jsonb_build_object(
            'id', st.id, 'workspace_id', st.workspace_id, 'workflow_id', st.workflow_id,
            'step_key', st.step_key, 'position', st.position, 'name', st.name,
            'kind', st.kind, 'agent_id', st.agent_id, 'agent_name', '',
            'account_label', '', 'prompt_template', st.prompt_template,
            'depends_on', st.depends_on, 'timeout_seconds', st.timeout_seconds,
            'max_retry', st.max_retry, 'on_error', st.on_error,
            'output_artifact', st.output_artifact, 'config', st.config,
            'pos_x', st.pos_x, 'pos_y', st.pos_y,
            'retry_backoff_seconds', st.retry_backoff_seconds,
            'escalate_to', st.escalate_to,
            'created_at', st.created_at, 'updated_at', st.updated_at
        ) ORDER BY st.position)
        FROM workflow_steps st WHERE st.workflow_id = w.id
    ), '[]'::jsonb)
WHERE w.status = 'published';

-- Idempotency for workflow run submission: webhook/GitHub delivery ids
-- and client Idempotency-Key values dedupe to a single run.
ALTER TABLE workflow_runs ADD COLUMN idempotency_key text NULL;
CREATE UNIQUE INDEX uq_workflow_runs_idempotency
    ON workflow_runs (workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- +migrate Down
DROP INDEX uq_workflow_runs_idempotency;
ALTER TABLE workflow_runs DROP COLUMN idempotency_key;
ALTER TABLE workflows
    DROP COLUMN published_steps,
    DROP COLUMN published_name,
    DROP COLUMN published_version;
