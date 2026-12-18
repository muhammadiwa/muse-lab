-- +migrate Up
-- n8n-parity canvas data: sticky notes on the builder canvas, pinned
-- node output data (manual JSON or captured from the last run) that the
-- engine substitutes instead of executing the node, partial execution
-- provenance on runs, and per-step data_source recording whether a run
-- step executed, used pinned data, or reused a previous run's result.

CREATE TABLE workflow_sticky_notes (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id  uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    text         text NOT NULL DEFAULT '',
    color        text NOT NULL DEFAULT 'kuning'
                 CHECK (color IN ('kuning','hijau','biru','pink','ungu','abu')),
    pos_x        double precision NOT NULL DEFAULT 0,
    pos_y        double precision NOT NULL DEFAULT 0,
    width        double precision NOT NULL DEFAULT 240,
    height       double precision NOT NULL DEFAULT 160,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_workflow_sticky_notes_workflow
    ON workflow_sticky_notes (workspace_id, workflow_id, created_at);

CREATE TABLE workflow_pinned_data (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id   uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    step_key      text NOT NULL,
    data          jsonb NOT NULL,
    source        text NOT NULL DEFAULT 'manual'
                  CHECK (source IN ('manual','last_run')),
    source_run_id uuid NULL REFERENCES workflow_runs(id) ON DELETE SET NULL,
    created_by    uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_workflow_pinned_data_step UNIQUE (workflow_id, step_key)
);

CREATE INDEX idx_workflow_pinned_data_workflow
    ON workflow_pinned_data (workspace_id, workflow_id);

ALTER TABLE workflow_runs
    DROP CONSTRAINT workflow_runs_trigger_source_check,
    ADD CONSTRAINT workflow_runs_trigger_source_check
        CHECK (trigger_source IN ('manual','schedule','webhook','test','github','partial')),
    ADD COLUMN partial_from_step_key text NULL;

ALTER TABLE workflow_run_steps
    ADD COLUMN data_source text NULL
        CHECK (data_source IN ('pinned','reused'));

-- +migrate Down
ALTER TABLE workflow_run_steps DROP COLUMN data_source;
ALTER TABLE workflow_runs
    DROP COLUMN partial_from_step_key,
    DROP CONSTRAINT workflow_runs_trigger_source_check,
    ADD CONSTRAINT workflow_runs_trigger_source_check
        CHECK (trigger_source IN ('manual','schedule','webhook','test','github'));
DROP TABLE workflow_pinned_data;
DROP TABLE workflow_sticky_notes;
