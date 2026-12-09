-- +migrate Up
ALTER TABLE muse_accounts ADD COLUMN email text;

-- +migrate Down
ALTER TABLE muse_accounts DROP COLUMN email;
