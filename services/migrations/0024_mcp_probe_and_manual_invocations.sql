-- +migrate Up
ALTER TABLE mcp_servers
    ADD COLUMN last_probe_at timestamptz NULL,
    ADD COLUMN last_probe_error text NULL;

-- Manual tool tests from the MCP detail page have no agent run. Allow
-- invocation rows without an agent so test calls are recorded honestly
-- instead of being attributed to a fake agent.
ALTER TABLE tool_invocations ALTER COLUMN agent_id DROP NOT NULL;

-- +migrate Down
DELETE FROM tool_invocations WHERE agent_id IS NULL;
ALTER TABLE tool_invocations ALTER COLUMN agent_id SET NOT NULL;
ALTER TABLE mcp_servers
    DROP COLUMN last_probe_error,
    DROP COLUMN last_probe_at;
