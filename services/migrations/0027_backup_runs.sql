-- +migrate Up
-- M6 backup/restore history (export/import audit trail for the UI).
CREATE TABLE backup_runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_by   uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    kind         text NOT NULL CHECK (kind IN ('export','import')),
    status       text NOT NULL DEFAULT 'succeeded'
                 CHECK (status IN ('succeeded','failed')),
    counts       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_backup_runs_workspace ON backup_runs (workspace_id, created_at DESC);

-- +migrate Down
DROP TABLE backup_runs;
