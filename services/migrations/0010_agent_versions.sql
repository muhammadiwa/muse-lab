-- +migrate Up
CREATE TABLE agent_versions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id          uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    version_no        int  NOT NULL,
    persona_name      text NOT NULL,
    persona_description text,
    system_instruction text NOT NULL,
    provider_key      text NOT NULL,
    model_key         text NOT NULL,
    temperature       numeric,
    max_output_tokens int,
    timeout_seconds   int NOT NULL DEFAULT 900,
    max_concurrency   int NOT NULL DEFAULT 1,
    fallback_policy   jsonb NOT NULL DEFAULT '{}',
    tool_policy       jsonb NOT NULL DEFAULT '{}',
    context_policy    jsonb NOT NULL DEFAULT '{}',
    config_hash       text NOT NULL,
    created_by        uuid REFERENCES users(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_agent_versions_no UNIQUE (agent_id, version_no)
);

ALTER TABLE agents
    ADD CONSTRAINT fk_agents_active_version
    FOREIGN KEY (active_version_id) REFERENCES agent_versions(id);

CREATE INDEX idx_agent_versions_workspace ON agent_versions (workspace_id, agent_id);

-- +migrate Down
ALTER TABLE agents DROP CONSTRAINT fk_agents_active_version;
DROP TABLE agent_versions;