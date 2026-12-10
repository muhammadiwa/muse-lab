-- +migrate Up
-- Room file attachments: bytes live in the local file store keyed by
-- (workspace_id, id); this table is the ACL and metadata record. A file
-- starts unattached (message_id NULL) at upload and is linked to exactly
-- one room message when that message is posted.
CREATE TABLE room_files (
    id             uuid PRIMARY KEY,
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    room_id        uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    message_id     uuid NULL REFERENCES messages(id) ON DELETE SET NULL,
    uploader_user_id uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    original_name  text NOT NULL,
    stored_name    text NOT NULL,
    mime_type      text NOT NULL,
    size_bytes     bigint NOT NULL CHECK (size_bytes >= 0),
    checksum_sha256 text NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_room_files_room ON room_files (workspace_id, room_id, created_at);
CREATE INDEX idx_room_files_message ON room_files (message_id);

-- +migrate Down
DROP TABLE room_files;
