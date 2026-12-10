-- +migrate Up
-- Provider thread bindings: one gateway node lane per
-- (workspace, room, agent, account). The node_id is a client-chosen
-- chat node identifier reused across streams of the same lane; a failed
-- stream invalidates the binding and the next run starts a fresh node.
CREATE TABLE room_thread_bindings (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id      uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    agent_id     uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    account_id   uuid NOT NULL REFERENCES muse_accounts(id) ON DELETE CASCADE,
    node_id      text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, room_id, agent_id, account_id)
);

-- +migrate Down
DROP TABLE room_thread_bindings;
