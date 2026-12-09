-- +migrate Up
CREATE TABLE approvals (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    resource_type         text NOT NULL CHECK (resource_type IN ('run','tool_invocation','workflow_run')),
    resource_id           uuid NOT NULL,
    requested_by_agent_id uuid NULL REFERENCES agents(id) ON DELETE SET NULL,
    action_summary        text NOT NULL,
    risk_level            text NOT NULL DEFAULT 'medium'
                          CHECK (risk_level IN ('low','medium','high','critical')),
    status                text NOT NULL DEFAULT 'pending'
                          CHECK (status IN ('pending','approved','rejected','expired','cancelled')),
    decided_by            uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    decision_note         text NULL,
    expires_at            timestamptz NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    decided_at            timestamptz NULL,
    updated_at            timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_approvals_workspace_status ON approvals (workspace_id, status);
CREATE INDEX idx_approvals_resource ON approvals (resource_type, resource_id);

CREATE TABLE mcp_servers (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name          text NOT NULL,
    transport     text NOT NULL CHECK (transport IN ('http','sse','streamable_http','stdio')),
    endpoint      text NULL,
    secret_ref_id uuid NULL REFERENCES secret_references(id) ON DELETE SET NULL,
    status        text NOT NULL DEFAULT 'draft'
                  CHECK (status IN ('draft','connected','degraded','disabled','error')),
    timeout_ms    int NOT NULL DEFAULT 15000,
    egress_policy jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by    uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    archived_at   timestamptz NULL,
    CONSTRAINT uq_mcp_servers_workspace_name UNIQUE (workspace_id, name)
);

CREATE INDEX idx_mcp_servers_workspace ON mcp_servers (workspace_id, created_at);

CREATE TABLE mcp_tools (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    server_id     uuid NOT NULL REFERENCES mcp_servers(id) ON DELETE CASCADE,
    tool_name     text NOT NULL,
    description   text NULL,
    input_schema  jsonb NULL,
    output_schema jsonb NULL,
    discovered_at timestamptz NULL,
    enabled       boolean NOT NULL DEFAULT false,
    risk_level    text NOT NULL DEFAULT 'medium'
                  CHECK (risk_level IN ('low','medium','high','critical')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_mcp_tools_server_name UNIQUE (server_id, tool_name)
);

CREATE INDEX idx_mcp_tools_workspace ON mcp_tools (workspace_id, server_id);

CREATE TABLE agent_tool_bindings (
    workspace_id     uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_version_id uuid NOT NULL REFERENCES agent_versions(id) ON DELETE CASCADE,
    tool_id          uuid NOT NULL REFERENCES mcp_tools(id) ON DELETE CASCADE,
    enabled          boolean NOT NULL DEFAULT true,
    approval_mode    text NOT NULL DEFAULT 'never'
                     CHECK (approval_mode IN ('never','auto','always')),
    limits           jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_version_id, tool_id)
);

CREATE INDEX idx_agent_tool_bindings_workspace
    ON agent_tool_bindings (workspace_id, agent_version_id);

-- tool_id is nullable (deviation from FINAL_DATABASE_DESIGN) so denied
-- calls against unknown tools still produce a violation record.
-- tool_call_id + the unique index give idempotency per run dispatch.
CREATE TABLE tool_invocations (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id         uuid NULL REFERENCES task_runs(id) ON DELETE CASCADE,
    agent_id       uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    tool_id        uuid NULL REFERENCES mcp_tools(id) ON DELETE SET NULL,
    tool_name      text NOT NULL,
    tool_call_id   text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','approved','running','succeeded','failed','denied','timed_out')),
    input_redacted jsonb NULL,
    output_redacted jsonb NULL,
    duration_ms    bigint NULL,
    error_code     text NULL,
    violation      boolean NOT NULL DEFAULT false,
    approval_id    uuid NULL REFERENCES approvals(id) ON DELETE SET NULL,
    trace_id       uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    finished_at    timestamptz NULL
);

CREATE UNIQUE INDEX uq_tool_invocations_run_call
    ON tool_invocations (run_id, tool_call_id)
    WHERE run_id IS NOT NULL AND tool_call_id <> '';

CREATE INDEX idx_tool_invocations_run ON tool_invocations (run_id, created_at);
CREATE INDEX idx_tool_invocations_workspace ON tool_invocations (workspace_id, created_at);

-- +migrate Down
DROP TABLE tool_invocations;
DROP TABLE agent_tool_bindings;
DROP TABLE mcp_tools;
DROP TABLE mcp_servers;
DROP TABLE approvals;
