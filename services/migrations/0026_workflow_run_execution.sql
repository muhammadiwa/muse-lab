-- +migrate Up
-- Workflow engine execution state (M6-03): the claiming worker persists
-- progress per node so approval parks and delay waits survive restarts,
-- and a failed run can retry from the failed node.
ALTER TABLE workflow_runs
    ADD COLUMN created_by uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN current_node_key text NULL,
    ADD COLUMN node_results jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN next_run_at timestamptz NULL,
    ADD COLUMN attempt int NOT NULL DEFAULT 0;

CREATE INDEX idx_workflow_runs_claimable
    ON workflow_runs (status, next_run_at, created_at);

-- +migrate Down
DROP INDEX IF EXISTS idx_workflow_runs_claimable;
ALTER TABLE workflow_runs
    DROP COLUMN attempt,
    DROP COLUMN next_run_at,
    DROP COLUMN node_results,
    DROP COLUMN current_node_key,
    DROP COLUMN created_by;
