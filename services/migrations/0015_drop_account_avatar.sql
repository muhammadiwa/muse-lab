-- +migrate Up
ALTER TABLE muse_accounts DROP COLUMN IF EXISTS avatar_url;

-- +migrate Down
ALTER TABLE muse_accounts ADD COLUMN avatar_url text;
