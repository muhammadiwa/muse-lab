-- +migrate Up
-- Gateway / Knowledge / Settings pages (Stitch 04/08/08b/10).
-- Knowledge is local full-text search (PostgreSQL tsvector), not semantic
-- embedding: no external embedding credential exists, so the UI labels it
-- honestly as full-text. Workspace preferences live in workspaces.settings
-- (jsonb) plus the existing name/timezone/locale columns.
-- users.token_version makes "revoke all sessions" real: bumping it
-- invalidates every outstanding access/refresh token for that user.

ALTER TABLE users ADD COLUMN token_version int NOT NULL DEFAULT 0;

CREATE TABLE knowledge_sources (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name           text NOT NULL,
    source_type    text NOT NULL DEFAULT 'document'
                   CHECK (source_type IN ('document','playbook','dataset','sop')),
    collection     text NOT NULL DEFAULT 'Dokumen & Specs',
    description    text NOT NULL DEFAULT '',
    content        text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'indexed'
                   CHECK (status IN ('indexed','archived')),
    query_hits     bigint NOT NULL DEFAULT 0,
    last_indexed_at timestamptz NULL,
    created_by     uuid NULL REFERENCES users(id) ON DELETE SET NULL,
    archived_at    timestamptz NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_knowledge_sources_workspace
    ON knowledge_sources (workspace_id, status, updated_at DESC);

CREATE TABLE knowledge_chunks (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id      uuid NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    chunk_index    int NOT NULL,
    heading        text NOT NULL DEFAULT '',
    content        text NOT NULL,
    token_estimate int NOT NULL DEFAULT 0,
    search         tsvector GENERATED ALWAYS AS
                   (to_tsvector('simple', coalesce(heading, '') || ' ' || content)) STORED,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_knowledge_chunks_index UNIQUE (source_id, chunk_index)
);
CREATE INDEX idx_knowledge_chunks_search ON knowledge_chunks USING gin (search);
CREATE INDEX idx_knowledge_chunks_source ON knowledge_chunks (source_id, chunk_index);

CREATE TABLE knowledge_source_agents (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id    uuid NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    agent_id     uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, agent_id)
);
CREATE INDEX idx_knowledge_source_agents_agent
    ON knowledge_source_agents (workspace_id, agent_id);

-- One row per executed retrieval (test query or agent run) so average
-- retrieval latency is measured, never invented.
CREATE TABLE knowledge_queries (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id    uuid NULL REFERENCES knowledge_sources(id) ON DELETE SET NULL,
    agent_id     uuid NULL REFERENCES agents(id) ON DELETE SET NULL,
    query        text NOT NULL,
    hit_count    int NOT NULL DEFAULT 0,
    duration_ms  double precision NOT NULL DEFAULT 0,
    origin       text NOT NULL DEFAULT 'test'
                 CHECK (origin IN ('test','agent_run')),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_knowledge_queries_workspace
    ON knowledge_queries (workspace_id, created_at DESC);

-- One row per source that produced a hit, for honest 24h hit counts.
CREATE TABLE knowledge_query_hits (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source_id    uuid NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_knowledge_query_hits_source
    ON knowledge_query_hits (source_id, created_at DESC);

-- +migrate Down
DROP TABLE knowledge_query_hits;
DROP TABLE knowledge_queries;
DROP TABLE knowledge_source_agents;
DROP TABLE knowledge_chunks;
DROP TABLE knowledge_sources;
ALTER TABLE users DROP COLUMN token_version;
