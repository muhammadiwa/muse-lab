-- +migrate Up
CREATE TABLE agent_skills (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    slug         citext NOT NULL,
    description  text,
    content_ref  text NOT NULL,
    version      int NOT NULL DEFAULT 1,
    status       text NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft','active','archived')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_agent_skills_slug UNIQUE (workspace_id, slug)
);

CREATE TABLE agent_version_skills (
    agent_version_id uuid NOT NULL REFERENCES agent_versions(id) ON DELETE CASCADE,
    skill_id         uuid NOT NULL REFERENCES agent_skills(id) ON DELETE CASCADE,
    enabled          boolean NOT NULL DEFAULT true,
    config           jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (agent_version_id, skill_id)
);

-- +migrate Down
DROP TABLE agent_version_skills;
DROP TABLE agent_skills;