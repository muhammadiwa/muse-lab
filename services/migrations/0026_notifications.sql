-- +migrate Up
-- M6 in-app notifications + Web Push subscription foundation.
CREATE TABLE notifications (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type          text NOT NULL,
    title         text NOT NULL,
    body          text NOT NULL DEFAULT '',
    resource_type text NULL,
    resource_id   text NULL,
    link          text NULL,
    dedupe_key    text NULL,
    read_at       timestamptz NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- One notification per (user, event): reconciler/hook retries never duplicate.
CREATE UNIQUE INDEX uq_notifications_dedupe
    ON notifications (user_id, dedupe_key)
    WHERE dedupe_key IS NOT NULL;

CREATE INDEX idx_notifications_user_unread
    ON notifications (workspace_id, user_id, read_at, created_at DESC);

CREATE TABLE push_subscriptions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    endpoint     text NOT NULL,
    p256dh       text NOT NULL,
    auth         text NOT NULL,
    user_agent   text NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_push_subscriptions_endpoint UNIQUE (endpoint)
);

CREATE INDEX idx_push_subscriptions_user ON push_subscriptions (workspace_id, user_id);

-- +migrate Down
DROP TABLE push_subscriptions;
DROP TABLE notifications;
