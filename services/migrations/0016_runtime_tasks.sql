-- +migrate Up
CREATE TABLE tasks (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id           uuid NULL,
    title             text NOT NULL,
    description       text NULL,
    input             jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by        uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    assigned_agent_id uuid NULL REFERENCES agents(id) ON DELETE SET NULL,
    priority          smallint NOT NULL DEFAULT 0,
    status            text NOT NULL DEFAULT 'queued'
                      CHECK (status IN ('draft','queued','running','waiting_approval','succeeded','failed','cancelled')),
    execution_mode    text NOT NULL DEFAULT 'single'
                      CHECK (execution_mode IN ('single','parallel','sequential_review','a2a_relay')),
    due_at            timestamptz NULL,
    idempotency_key   text NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    completed_at      timestamptz NULL
);

-- Idempotent submit: one task per (workspace, key).
CREATE UNIQUE INDEX uq_tasks_idempotency
    ON tasks (workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_tasks_poll
    ON tasks (workspace_id, status, priority, created_at);

CREATE TABLE task_runs (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    task_id               uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_id              uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    agent_version_id      uuid NOT NULL REFERENCES agent_versions(id) ON DELETE CASCADE,
    parent_run_id         uuid NULL REFERENCES task_runs(id) ON DELETE SET NULL,
    workflow_run_id       uuid NULL,
    run_no                int NOT NULL,
    status                text NOT NULL DEFAULT 'queued'
                          CHECK (status IN ('queued','validating','running','streaming','waiting_approval','succeeded','failed','cancelled')),
    started_at            timestamptz NULL,
    finished_at           timestamptz NULL,
    lease_owner           text NULL,
    lease_expires_at      timestamptz NULL,
    attempt               int NOT NULL DEFAULT 1,
    input_snapshot        jsonb NULL,
    result_summary        text NULL,
    error_code            text NULL,
    error_detail_redacted text NULL,
    provider_request_id   text NULL,
    trace_id              uuid NOT NULL,
    usage                 jsonb NULL,
    idempotency_key       text NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_task_runs_no UNIQUE (task_id, run_no)
);

-- Idempotent run start: one run per (workspace, key).
CREATE UNIQUE INDEX uq_task_runs_idempotency
    ON task_runs (workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- Worker claim + lease recovery scans.
CREATE INDEX idx_task_runs_claim
    ON task_runs (status, lease_expires_at);

CREATE INDEX idx_task_runs_workspace
    ON task_runs (workspace_id, created_at);

CREATE TABLE run_events (
    id          bigserial PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id      uuid NOT NULL REFERENCES task_runs(id) ON DELETE CASCADE,
    sequence_no bigint NOT NULL,
    event_type  text NOT NULL,
    payload     jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_run_events_seq UNIQUE (run_id, sequence_no)
);

CREATE INDEX idx_run_events_workspace
    ON run_events (workspace_id, created_at);

-- Durable publisher log: state transitions are written here in the same
-- transaction as the state change; the WS publisher (EP-04) drains them.
CREATE TABLE outbox_events (
    id             bigserial PRIMARY KEY,
    aggregate_type text NOT NULL,
    aggregate_id   uuid NOT NULL,
    event_type     text NOT NULL,
    payload        jsonb NOT NULL,
    status         text NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','published','failed')),
    available_at   timestamptz NOT NULL DEFAULT now(),
    locked_until   timestamptz NULL,
    attempts       int NOT NULL DEFAULT 0,
    published_at   timestamptz NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_outbox_pending
    ON outbox_events (status, available_at);

-- +migrate Down
DROP TABLE outbox_events;
DROP TABLE run_events;
DROP TABLE task_runs;
DROP TABLE tasks;
