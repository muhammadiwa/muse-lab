-- +migrate Up
-- M7 single-account security: server-side logout (revoked token denylist),
-- refresh-token rotation reuse detection, and TOTP MFA (RFC 6238, no
-- external service). The TOTP secret is envelope-encrypted with the vault
-- KEK exactly like provider secrets; recovery codes are stored only as
-- SHA-256 hashes and are single-use.

CREATE TABLE revoked_tokens (
    jti        text PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason     text NOT NULL CHECK (reason IN ('logout','rotated','password_change')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_revoked_tokens_user ON revoked_tokens (user_id, expires_at);
CREATE INDEX idx_revoked_tokens_expiry ON revoked_tokens (expires_at);

ALTER TABLE users
    ADD COLUMN mfa_secret_ciphertext bytea NULL,
    ADD COLUMN mfa_secret_wrapped_key bytea NULL,
    ADD COLUMN mfa_pending_ciphertext bytea NULL,
    ADD COLUMN mfa_pending_wrapped_key bytea NULL;

CREATE TABLE mfa_recovery_codes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  text NOT NULL,
    used_at    timestamptz NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_mfa_recovery_code UNIQUE (user_id, code_hash)
);
CREATE INDEX idx_mfa_recovery_user ON mfa_recovery_codes (user_id) WHERE used_at IS NULL;

-- +migrate Down
DROP TABLE mfa_recovery_codes;
ALTER TABLE users
    DROP COLUMN mfa_pending_wrapped_key,
    DROP COLUMN mfa_pending_ciphertext,
    DROP COLUMN mfa_secret_wrapped_key,
    DROP COLUMN mfa_secret_ciphertext;
DROP TABLE revoked_tokens;
