-- +migrate Up
CREATE TABLE workspaces (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text   NOT NULL,
    slug         citext NOT NULL UNIQUE,
    timezone     text   NOT NULL DEFAULT 'UTC',
    locale       text   NOT NULL DEFAULT 'id-ID',
    settings     jsonb  NOT NULL DEFAULT '{}',
    created_by   uuid REFERENCES users(id),
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- +migrate Down
DROP TABLE workspaces;