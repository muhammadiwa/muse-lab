-- +migrate Up
CREATE TABLE agent_account_bindings (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id     uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    account_id   uuid NOT NULL REFERENCES muse_accounts(id) ON DELETE CASCADE,
    binding_role text NOT NULL DEFAULT 'primary'
                 CHECK (binding_role IN ('primary','fallback')),
    priority     int NOT NULL DEFAULT 0,
    enabled      boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_bindings_agent_account UNIQUE (agent_id, account_id)
);

-- Max one enabled primary binding per agent.
CREATE UNIQUE INDEX uq_bindings_one_primary
    ON agent_account_bindings (agent_id)
    WHERE binding_role = 'primary' AND enabled;

CREATE INDEX idx_bindings_workspace ON agent_account_bindings (workspace_id, agent_id);

-- +migrate Down
DROP TABLE agent_account_bindings;