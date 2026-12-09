-- +migrate Up
ALTER TABLE muse_accounts ADD COLUMN avatar_url text;

-- +migrate Down
ALTER TABLE muse_accounts DROP COLUMN avatar_url;
