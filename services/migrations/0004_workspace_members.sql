-- +migrate Up
CREATE TABLE workspace_members (
    workspace_id        uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id             uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role                text NOT NULL
                              CHECK (role IN ('owner','admin','operator','viewer')),
    permissions_override jsonb,
    status              text NOT NULL DEFAULT 'active'
                              CHECK (status IN ('active','disabled')),
    joined_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE INDEX idx_workspace_members_user ON workspace_members (user_id, status);

-- +migrate Down
DROP TABLE workspace_members;