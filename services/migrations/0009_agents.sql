-- +migrate Up
CREATE TABLE agents (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug              citext NOT NULL,
    display_name      text NOT NULL,
    description       text,
    avatar_key        text,
    role_key          text,
    status            text NOT NULL DEFAULT 'draft'
                      CHECK (status IN
                        ('draft','ready','idle','busy','degraded','error','disabled','archived')),
    active_version_id uuid,
    created_by        uuid REFERENCES users(id),
    archived_at       timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_agents_workspace_slug UNIQUE (workspace_id, slug)
);

-- +migrate Down
DROP TABLE agents;