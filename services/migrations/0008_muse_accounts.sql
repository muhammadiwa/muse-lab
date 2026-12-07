-- +migrate Up
CREATE TABLE muse_accounts (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    provider_key          text NOT NULL,
    label                 text NOT NULL,
    external_subject_hash text,
    display_identity      text,
    secret_ref_id         uuid REFERENCES secret_references(id),
    connection_status     text NOT NULL DEFAULT 'pending_auth'
                          CHECK (connection_status IN
                            ('pending_auth','connected','degraded','reconnect_required','disconnected','archived')),
    egress_policy         jsonb NOT NULL DEFAULT '{}',
    health_checked_at     timestamptz,
    last_error_code       text,
    last_error_at         timestamptz,
    quota_snapshot        jsonb,
    created_by            uuid REFERENCES users(id),
    archived_at           timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_muse_accounts_workspace ON muse_accounts (workspace_id, connection_status);
CREATE UNIQUE INDEX uq_muse_accounts_subject
    ON muse_accounts (workspace_id, provider_key, external_subject_hash)
    WHERE external_subject_hash IS NOT NULL;

-- +migrate Down
DROP TABLE muse_accounts;