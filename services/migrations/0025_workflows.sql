-- +migrate Up
-- M6 workflow engine: definitions (ordered steps with DAG dependencies),
-- runs, and per-step run state. Step execution reuses tasks/task_runs.
CREATE TABLE workflows (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug         text NOT NULL,
    name         text NOT NULL,
    description  text NULL,
    status       text NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','published','archived')),
    created_by   uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    archived_at  timestamptz NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_workflows_workspace_slug UNIQUE (workspace_id, slug)
);

CREATE INDEX idx_workflows_workspace ON workflows (workspace_id, status, created_at);

CREATE TABLE workflow_steps (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id     uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    step_key        text NOT NULL,
    position        int NOT NULL,
    name            text NOT NULL,
    agent_id        uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    prompt_template text NOT NULL,
    depends_on      jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_workflow_steps_key UNIQUE (workflow_id, step_key),
    CONSTRAINT uq_workflow_steps_position UNIQUE (workflow_id, position)
);

CREATE TABLE workflow_runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_id  uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    status       text NOT NULL DEFAULT 'queued'
                 CHECK (status IN ('queued','running','succeeded','failed','cancelled')),
    input        jsonb NOT NULL DEFAULT '{}'::jsonb,
    error_code   text NULL,
    retry_of_id  uuid NULL REFERENCES workflow_runs(id) ON DELETE SET NULL,
    created_by   uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    started_at   timestamptz NULL,
    finished_at  timestamptz NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_workflow_runs_workflow ON workflow_runs (workspace_id, workflow_id, created_at DESC);
CREATE INDEX idx_workflow_runs_active ON workflow_runs (status, created_at)
    WHERE status IN ('queued','running');

CREATE TABLE workflow_run_steps (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    workflow_run_id uuid NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,
    step_key        text NOT NULL,
    position        int NOT NULL,
    name            text NOT NULL,
    agent_id        uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    prompt_template text NOT NULL,
    depends_on      jsonb NOT NULL DEFAULT '[]'::jsonb,
    status          text NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','running','succeeded','failed','skipped','cancelled')),
    task_id         uuid NULL REFERENCES tasks(id) ON DELETE SET NULL,
    task_run_id     uuid NULL REFERENCES task_runs(id) ON DELETE SET NULL,
    result_summary  text NULL,
    error_code      text NULL,
    started_at      timestamptz NULL,
    finished_at     timestamptz NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_workflow_run_steps_key UNIQUE (workflow_run_id, step_key)
);

CREATE INDEX idx_workflow_run_steps_run ON workflow_run_steps (workflow_run_id, position);

-- task_runs.workflow_run_id existed since 0016 as a bare uuid; bind it now.
ALTER TABLE task_runs
    ADD CONSTRAINT fk_task_runs_workflow_run
    FOREIGN KEY (workflow_run_id) REFERENCES workflow_runs(id) ON DELETE SET NULL;

-- +migrate Down
ALTER TABLE task_runs DROP CONSTRAINT fk_task_runs_workflow_run;
DROP TABLE workflow_run_steps;
DROP TABLE workflow_runs;
DROP TABLE workflow_steps;
DROP TABLE workflows;
