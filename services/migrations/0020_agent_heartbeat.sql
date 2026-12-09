-- +migrate Up
ALTER TABLE agents ADD COLUMN last_heartbeat_at timestamptz;

-- +migrate Down
ALTER TABLE agents DROP COLUMN last_heartbeat_at;
