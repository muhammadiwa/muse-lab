-- +migrate Up
CREATE TABLE audit_logs (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workspace_id     uuid,
    actor_type       text NOT NULL CHECK (actor_type IN ('user','agent','service')),
    actor_id         text NOT NULL,
    action           text NOT NULL,
    resource_type    text NOT NULL,
    resource_id      text NOT NULL,
    result           text NOT NULL CHECK (result IN ('success','failed','denied')),
    trace_id         text,
    metadata_redacted jsonb NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_audit_logs_workspace_created ON audit_logs (workspace_id, created_at DESC);

-- +migrate Down
DROP TABLE audit_logs;