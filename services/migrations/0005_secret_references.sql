-- +migrate Up
CREATE TABLE secret_references (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id          uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    provider              text NOT NULL,
    vault_key             text NOT NULL,
    secret_type           text NOT NULL,
    encrypted_ciphertext  bytea NOT NULL,
    kek_fingerprint       text NOT NULL,
    masked_hint           text,
    rotation_due_at       timestamptz,
    created_by            uuid REFERENCES users(id),
    revoked_at            timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_secret_references_key
    ON secret_references (workspace_id, vault_key);

-- +migrate Down
DROP TABLE secret_references;