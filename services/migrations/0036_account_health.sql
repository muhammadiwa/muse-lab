-- +migrate Up
-- M8-B: periodic account health-check + cooldown/failover.
-- muse_accounts gains the scheduler state (next_check_at), the cooldown
-- window the selector must honor, and failure bookkeeping. task_runs gains
-- account_id: the account that actually executed (or last attempted) the
-- run, so failover and the approval sentinel use the real account instead
-- of re-resolving a possibly different one.

ALTER TABLE muse_accounts
    ADD COLUMN next_check_at timestamptz NULL,
    ADD COLUMN cooldown_until timestamptz NULL,
    ADD COLUMN consecutive_failures int NOT NULL DEFAULT 0,
    ADD COLUMN last_health_error text NULL;

-- Stagger the first sweep so existing accounts are not all checked at once.
UPDATE muse_accounts
SET next_check_at = now() + (abs(hashtext(id::text)) % 300) * interval '1 second'
WHERE connection_status IN ('connected', 'degraded', 'reconnect_required')
  AND archived_at IS NULL;

CREATE INDEX idx_muse_accounts_health_due
    ON muse_accounts (next_check_at)
    WHERE archived_at IS NULL
      AND connection_status IN ('connected', 'degraded', 'reconnect_required');

ALTER TABLE task_runs
    ADD COLUMN account_id uuid NULL REFERENCES muse_accounts(id) ON DELETE SET NULL;
CREATE INDEX idx_task_runs_account ON task_runs (account_id);

-- +migrate Down
DROP INDEX idx_task_runs_account;
ALTER TABLE task_runs DROP COLUMN account_id;
DROP INDEX idx_muse_accounts_health_due;
ALTER TABLE muse_accounts
    DROP COLUMN last_health_error,
    DROP COLUMN consecutive_failures,
    DROP COLUMN cooldown_until,
    DROP COLUMN next_check_at;
