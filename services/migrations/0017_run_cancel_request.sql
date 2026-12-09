-- +migrate Up
-- Crash-safe cancellation (S403): the request is persisted before any
-- context is cancelled, so a worker restart still sees it and the run
-- ends cancelled instead of silently resuming.
ALTER TABLE task_runs
    ADD COLUMN cancel_requested_at timestamptz NULL,
    ADD COLUMN cancel_requested_by uuid NULL REFERENCES users(id) ON DELETE SET NULL;

-- +migrate Down
ALTER TABLE task_runs
    DROP COLUMN cancel_requested_by,
    DROP COLUMN cancel_requested_at;
