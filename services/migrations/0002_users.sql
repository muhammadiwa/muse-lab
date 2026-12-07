-- +migrate Up
CREATE TABLE users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email          citext NOT NULL UNIQUE,
    display_name   text   NOT NULL,
    password_hash  text,
    mfa_enabled    boolean NOT NULL DEFAULT false,
    status         text   NOT NULL DEFAULT 'active'
                          CHECK (status IN ('active','locked','disabled')),
    last_login_at  timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- +migrate Down
DROP TABLE users;