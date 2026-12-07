-- +migrate Up
ALTER TABLE secret_references
    ADD COLUMN wrapped_data_key bytea;

-- Backfill: existing rows (dev only) have no wrapped key; mark for re-wrap.
UPDATE secret_references SET wrapped_data_key = '' WHERE wrapped_data_key IS NULL;
ALTER TABLE secret_references
    ALTER COLUMN wrapped_data_key SET NOT NULL;

-- +migrate Down
ALTER TABLE secret_references DROP COLUMN wrapped_data_key;