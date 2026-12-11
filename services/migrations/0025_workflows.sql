-- +migrate Up
-- Workflow foundation (FINAL_DATABASE_DESIGN 2.9, COMPLETE_IMPLEMENTATION_PLAN
-- M6-01/M6-02): workflows, immutable versions with a JSONB definition, and
-- mirrored node/edge rows derived from that definition. Runs are queued by
-- the API; node execution is the M6-03 engine story.
CREATE TABLE workflows (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    description  text NULL,
    status       text NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft', 'published', 'paused', 'archived')),
    created_by   uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz NULL
);

CREATE INDEX idx_workflows_workspace ON workflows (workspace_id, created_at);

CREATE TABLE workflow_versions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id     uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    version_no      int NOT NULL,
    definition      jsonb NOT NULL,
    definition_hash text NOT NULL,
    published_at    timestamptz NULL,
    created_by      uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, version_no)
);

CREATE INDEX idx_workflow_versions_workflow ON workflow_versions (workflow_id, version_no DESC);

CREATE TABLE workflow_nodes (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_version_id uuid NOT NULL REFERENCES workflow_versions(id) ON DELETE CASCADE,
    node_key            text NOT NULL,
    node_type           text NOT NULL
                        CHECK (node_type IN ('start', 'agent_task', 'mcp_tool', 'condition', 'approval', 'delay', 'transform', 'notify', 'end')),
    config              jsonb NOT NULL DEFAULT '{}'::jsonb,
    position            jsonb NULL,
    UNIQUE (workflow_version_id, node_key)
);

CREATE TABLE workflow_edges (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_version_id uuid NOT NULL REFERENCES workflow_versions(id) ON DELETE CASCADE,
    source_node_id      uuid NOT NULL REFERENCES workflow_nodes(id) ON DELETE CASCADE,
    target_node_id      uuid NOT NULL REFERENCES workflow_nodes(id) ON DELETE CASCADE
);

CREATE INDEX idx_workflow_edges_version ON workflow_edges (workflow_version_id);

CREATE TABLE workflow_runs (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id             uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id              uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    workflow_version_id      uuid NOT NULL REFERENCES workflow_versions(id) ON DELETE CASCADE,
    status                   text NOT NULL DEFAULT 'queued'
                             CHECK (status IN ('queued', 'running', 'waiting_approval', 'succeeded', 'failed', 'cancelled')),
    trigger_type             text NOT NULL DEFAULT 'manual'
                             CHECK (trigger_type IN ('manual', 'schedule', 'webhook')),
    trigger_payload_redacted jsonb NULL,
    started_at               timestamptz NULL,
    finished_at              timestamptz NULL,
    trace_id                 uuid NOT NULL,
    created_at               timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_workflow_runs_workflow ON workflow_runs (workflow_id, created_at DESC);

-- +migrate Down
DROP TABLE IF EXISTS workflow_runs;
DROP TABLE IF EXISTS workflow_edges;
DROP TABLE IF EXISTS workflow_nodes;
DROP TABLE IF EXISTS workflow_versions;
DROP TABLE IF EXISTS workflows;
