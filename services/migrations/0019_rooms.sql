-- +migrate Up
CREATE TABLE rooms (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name        text NOT NULL,
    slug        text NOT NULL,
    description text NULL,
    room_type   text NULL,
    visibility  text NOT NULL DEFAULT 'private'
                CHECK (visibility IN ('private','workspace')),
    status      text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','paused','archived')),
    settings    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by  uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz NULL
);

-- One live slug per workspace.
CREATE UNIQUE INDEX uq_rooms_workspace_slug
    ON rooms (workspace_id, slug)
    WHERE archived_at IS NULL;

CREATE INDEX idx_rooms_workspace ON rooms (workspace_id, created_at);

-- Agent membership only (FINAL_DATABASE_DESIGN 2.5): users reach rooms
-- through workspace membership; is_active=false means removed.
CREATE TABLE room_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id      uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    agent_id     uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    member_role  text NOT NULL DEFAULT 'member'
                 CHECK (member_role IN ('owner','lead','member','viewer')),
    joined_at    timestamptz NOT NULL DEFAULT now(),
    is_active    boolean NOT NULL DEFAULT true,
    PRIMARY KEY (room_id, agent_id)
);

CREATE INDEX idx_room_members_workspace ON room_members (workspace_id, room_id);

CREATE TABLE messages (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id         uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    thread_id       uuid NULL REFERENCES messages(id) ON DELETE SET NULL,
    sender_type     text NOT NULL CHECK (sender_type IN ('user','agent','system','tool')),
    sender_user_id  uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    sender_agent_id uuid NULL REFERENCES agents(id) ON DELETE SET NULL,
    content         text NOT NULL,
    content_format  text NOT NULL DEFAULT 'text',
    status          text NOT NULL DEFAULT 'sent'
                    CHECK (status IN ('queued','sent','streaming','completed','failed')),
    metadata        jsonb NOT NULL DEFAULT '{}'::jsonb,
    correlation_id  uuid NOT NULL,
    idempotency_key text NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    edited_at       timestamptz NULL,
    redacted_at     timestamptz NULL,
    CONSTRAINT uq_messages_correlation UNIQUE (correlation_id)
);

CREATE UNIQUE INDEX uq_messages_idempotency
    ON messages (workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_messages_room_timeline ON messages (room_id, created_at, id);

-- A2A relay records (S603): dedupe by client message_id per workspace;
-- rejected relays are recorded too, never silently dropped.
CREATE TABLE room_relays (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id           uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    message_id        uuid NOT NULL,
    correlation_id    uuid NOT NULL,
    task_id           uuid NULL REFERENCES tasks(id) ON DELETE SET NULL,
    room_message_id   uuid NULL REFERENCES messages(id) ON DELETE SET NULL,
    run_id            uuid NULL REFERENCES task_runs(id) ON DELETE SET NULL,
    sender_agent_id   uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    recipient_agent_id uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    intent            text NOT NULL DEFAULT 'delegate'
                      CHECK (intent IN ('delegate','inform','review','result')),
    hop_count         int NOT NULL DEFAULT 1,
    max_hops          int NOT NULL DEFAULT 4,
    expires_at        timestamptz NOT NULL,
    payload           jsonb NOT NULL DEFAULT '{}'::jsonb,
    chain             jsonb NOT NULL DEFAULT '[]'::jsonb,
    status            text NOT NULL CHECK (status IN ('dispatched','rejected')),
    reason            text NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_room_relays_message UNIQUE (workspace_id, message_id)
);

CREATE INDEX idx_room_relays_correlation ON room_relays (correlation_id, created_at);

ALTER TABLE tasks
    ADD CONSTRAINT fk_tasks_room
    FOREIGN KEY (room_id) REFERENCES rooms(id) ON DELETE SET NULL;

-- +migrate Down
ALTER TABLE tasks DROP CONSTRAINT fk_tasks_room;
DROP TABLE room_relays;
DROP TABLE messages;
DROP TABLE room_members;
DROP TABLE rooms;
