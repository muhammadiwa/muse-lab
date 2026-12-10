-- +migrate Up
-- Drop the unused persona_description column (audit §12.22): it was
-- never populated by the frontend, never entered the system prompt,
-- and was NULL on every agent version. Dropping it also removes it
-- from the config hash inputs, so hashes recomputed after this
-- migration differ from hashes stored before it.
ALTER TABLE agent_versions DROP COLUMN persona_description;

-- +migrate Down
ALTER TABLE agent_versions ADD COLUMN persona_description text;
