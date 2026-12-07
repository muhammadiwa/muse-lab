# 03 — Database Design

## 1. Database choice

PostgreSQL 16+ sebagai primary relational database. Redis hanya untuk cache, short-lived coordination, rate counters, dan stream transport; bukan sumber kebenaran utama. File binary disimpan di S3-compatible object storage, sedangkan PostgreSQL menyimpan metadata, ACL, checksum, dan object key.

Gunakan UUIDv7/UUID sebagai primary key, `timestamptz` UTC, `jsonb` hanya untuk atribut fleksibel yang tidak menggantikan relasi/constraint. Semua tabel tenant-scoped memiliki `workspace_id`.

## 2. ERD konseptual

```mermaid
erDiagram
 WORKSPACES ||--o{ WORKSPACE_MEMBERS : has
 USERS ||--o{ WORKSPACE_MEMBERS : joins
 WORKSPACES ||--o{ MUSE_ACCOUNTS : owns
 WORKSPACES ||--o{ AGENTS : owns
 AGENTS ||--o{ AGENT_VERSIONS : versions
 MUSE_ACCOUNTS ||--o{ AGENT_ACCOUNT_BINDINGS : binds
 AGENTS ||--o{ AGENT_ACCOUNT_BINDINGS : uses
 WORKSPACES ||--o{ ROOMS : owns
 ROOMS ||--o{ ROOM_MEMBERS : contains
 AGENTS ||--o{ ROOM_MEMBERS : joins
 ROOMS ||--o{ MESSAGES : contains
 TASKS ||--o{ TASK_RUNS : attempts
 AGENTS ||--o{ TASK_RUNS : executes
 ROOMS ||--o{ TASKS : receives
 WORKSPACES ||--o{ MCP_SERVERS : configures
 MCP_SERVERS ||--o{ MCP_TOOLS : exposes
 AGENTS ||--o{ AGENT_TOOL_BINDINGS : grants
 MCP_TOOLS ||--o{ AGENT_TOOL_BINDINGS : allowed
 WORKSPACES ||--o{ WORKFLOWS : owns
 WORKFLOWS ||--o{ WORKFLOW_VERSIONS : versions
 WORKFLOW_VERSIONS ||--o{ WORKFLOW_NODES : contains
 TASK_RUNS ||--o{ RUN_EVENTS : emits
 WORKSPACES ||--o{ AUDIT_LOGS : records
```

## 3. Tabel inti

### 3.1 `users`
- `id uuid PK`
- `email citext UNIQUE NOT NULL`
- `display_name text NOT NULL`
- `password_hash text NULL` (jika local auth; gunakan Argon2id)
- `mfa_enabled boolean NOT NULL DEFAULT false`
- `status text CHECK(active, locked, disabled)`
- `created_at`, `updated_at`, `last_login_at timestamptz`

### 3.2 `workspaces`
- `id uuid PK`, `name text`, `slug citext UNIQUE`, `timezone text`, `locale text`
- `settings jsonb NOT NULL DEFAULT '{}'`
- `created_by uuid FK users`, timestamps, `archived_at`

### 3.3 `workspace_members`
- `workspace_id uuid FK`, `user_id uuid FK`, `role text CHECK(owner, admin, operator, viewer)`
- `permissions_override jsonb NULL`, `joined_at`, `status`
- PK `(workspace_id,user_id)`; index `(user_id,status)`.

### 3.4 `secret_references`
- `id uuid PK`, `workspace_id uuid FK`, `provider text`, `vault_key text UNIQUE`
- `secret_type text`, `masked_hint text`, `rotation_due_at`, `created_by`, timestamps, `revoked_at`
- Tidak menyimpan plaintext secret. Vault key tidak boleh menjadi URL publik.

### 3.5 `muse_accounts`
- `id uuid PK`, `workspace_id uuid FK`, `provider_key text`, `label text`
- `external_subject_hash text NULL`, `display_identity text NULL`
- `secret_ref_id uuid FK secret_references NULL`
- `connection_status text CHECK(pending_auth,connected,degraded,reconnect_required,disconnected,archived)`
- `health_checked_at`, `last_error_code`, `last_error_at`, `quota_snapshot jsonb NULL`
- `created_by`, timestamps, `archived_at`
- Unique partial index untuk identity provider yang sama bila external subject tersedia.

### 3.6 `agents`
- `id uuid PK`, `workspace_id uuid FK`, `slug citext`, `display_name text`, `description text`
- `avatar_key text NULL`, `role_key text`, `status text`
- `active_version_id uuid NULL`, `created_by`, timestamps, `archived_at`
- Unique `(workspace_id,slug)`.

### 3.7 `agent_versions`
- `id uuid PK`, `workspace_id uuid FK`, `agent_id uuid FK`, `version_no int`
- `persona_name text`, `persona_description text`, `system_instruction text`
- `provider_key text`, `model_key text`, `temperature numeric NULL`, `max_output_tokens int NULL`
- `timeout_seconds int`, `max_concurrency int`, `fallback_policy jsonb`
- `tool_policy jsonb`, `context_policy jsonb`, `config_hash text`
- `created_by`, `created_at`; UNIQUE `(agent_id,version_no)`.
- Version immutable setelah publish.

### 3.8 `agent_account_bindings`
- `id uuid PK`, `workspace_id`, `agent_id`, `account_id`
- `binding_role text CHECK(primary,fallback)`, `priority int`, `enabled boolean`
- `created_at`; unique `(agent_id,account_id)`; FK composite tenant-safe.

### 3.9 `agent_skills` dan `agent_skill_bindings`
- `agent_skills`: `id`, `workspace_id`, `name`, `slug`, `description`, `content_ref`, `version`, `status`, timestamps.
- `agent_skill_bindings`: `agent_id`, `skill_id`, `enabled`, `config jsonb`; unique `(agent_id,skill_id)`.
- Skill adalah instruksi/data, bukan executable code.

### 3.10 `rooms`
- `id uuid PK`, `workspace_id`, `name`, `slug`, `description`, `room_type`, `visibility`
- `status text CHECK(active,paused,archived)`, `created_by`, timestamps.

### 3.11 `room_members`
- `workspace_id`, `room_id`, `agent_id`, `member_role`, `joined_at`, `is_active`
- PK `(room_id,agent_id)`; unique tenant constraints.

### 3.12 `messages`
- `id uuid PK`, `workspace_id`, `room_id`, `thread_id uuid NULL`
- `sender_type CHECK(user,agent,system,tool)`, `sender_user_id NULL`, `sender_agent_id NULL`
- `content text`, `content_format`, `status`, `metadata jsonb`, `correlation_id uuid`
- `created_at`, `edited_at`, `redacted_at`
- Index `(room_id,created_at DESC)`, `(correlation_id)`.
- Tool output sensitif harus direduksi sebelum masuk content.

### 3.13 `tasks`
- `id uuid PK`, `workspace_id`, `room_id NULL`, `title`, `description`, `input jsonb`
- `created_by`, `assigned_agent_id NULL`, `priority smallint`, `status`, `due_at`
- `idempotency_key text`, timestamps, `completed_at`
- Unique `(workspace_id,idempotency_key)` ketika key tidak null.

### 3.14 `task_runs`
- `id uuid PK`, `workspace_id`, `task_id`, `agent_id`, `agent_version_id`
- `run_no int`, `status`, `started_at`, `finished_at`, `lease_owner`, `lease_expires_at`
- `attempt int`, `input_snapshot jsonb`, `result_summary text`, `error_code`, `error_detail_redacted`
- `provider_request_id`, `trace_id`, `usage jsonb`
- Unique `(task_id,run_no)`; index `(status,lease_expires_at)`.

### 3.15 `run_events`
- `id bigserial PK`, `workspace_id`, `run_id`, `sequence_no bigint`, `event_type`, `payload jsonb`, `created_at`
- Unique `(run_id,sequence_no)`; append-only.

### 3.16 `approvals`
- `id uuid PK`, `workspace_id`, `run_id`, `requested_by_agent_id`, `action_summary`, `risk_level`
- `status CHECK(pending,approved,rejected,expired,cancelled)`, `decided_by`, `decision_note`, `expires_at`, timestamps.

### 3.17 MCP

`mcp_servers`: id, workspace_id, name, transport, endpoint, secret_ref_id, status, timeout_ms, egress_policy jsonb, created_by, timestamps.  
`mcp_tools`: id, workspace_id, server_id, tool_name, description, input_schema jsonb, output_schema jsonb, discovered_at, enabled. Unique `(server_id,tool_name)`.  
`agent_tool_bindings`: workspace_id, agent_id, tool_id, enabled, approval_mode, limits jsonb.  
`tool_invocations`: id, workspace_id, run_id, agent_id, tool_id, status, input_redacted jsonb, output_redacted jsonb, duration_ms, error_code, trace_id, timestamps.

### 3.18 Workflow

`workflows`: id, workspace_id, name, description, status, created_by, timestamps.  
`workflow_versions`: id, workflow_id, version_no, definition jsonb, definition_hash, published_at, created_by.  
`workflow_nodes`: id, workflow_version_id, node_key, node_type, config jsonb, position jsonb.  
`workflow_edges`: id, workflow_version_id, source_node_id, target_node_id, condition jsonb.  
`workflow_runs`: id, workspace_id, workflow_version_id, status, trigger_type, trigger_payload_redacted, started_at, finished_at, trace_id.

### 3.19 Observability & files

- `audit_logs`: append-only actor, action, resource type/id, result, IP metadata as policy permits, trace id, redacted metadata, timestamp.
- `notifications`: workspace, recipient, type, title, body, read_at, created_at.
- `files`: workspace, object_key, filename, content_type, size_bytes, checksum_sha256, uploaded_by, classification, created_at, deleted_at.
- `usage_records`: workspace, account/agent/run, provider, model, input/output units, estimated_cost, currency, source, recorded_at.
- `outbox_events`: id, aggregate_type/id, event_type, payload, published_at, attempts, created_at.

## 4. Tenant-safe constraints

- Gunakan composite FK seperti `(workspace_id, agent_id)` bila memungkinkan agar relasi lintas tenant mustahil di tingkat DB.
- Pertimbangkan PostgreSQL Row Level Security untuk lapisan defense-in-depth. Set `app.workspace_id` per transaction; jangan memakai pooled connection tanpa reset context.
- Semua query API tetap wajib menerapkan tenant scope; RLS bukan alasan mengabaikan authorization.
- Jangan menyimpan credential di JSONB `settings`, `metadata`, `input`, atau `payload`.

## 5. Indexing

- Semua FK yang sering di-join memiliki index.
- `messages(room_id, created_at DESC)`.
- `task_runs(status, lease_expires_at)` untuk worker recovery.
- `tasks(workspace_id,status,priority,created_at)` untuk inbox.
- `audit_logs(workspace_id,created_at DESC)`.
- `run_events(run_id,sequence_no)`.
- GIN hanya untuk JSONB yang benar-benar difilter; jangan menambah index berlebihan.

## 6. Retention dan archival

- Audit/security event: retention dapat dikonfigurasi workspace/policy; jangan dihapus oleh user biasa.
- Message/run payload: default retention terbatas dan dapat disesuaikan.
- Secret: revoke dan delete dari vault saat account unlink; simpan tombstone metadata tanpa secret.
- File: soft delete, lalu lifecycle purge sesuai retention.
- Partisi tabel append-heavy (`run_events`, `audit_logs`, `usage_records`) ketika volume membenarkan.

## 7. Migration strategy

- Gunakan migration versioned (golang-migrate atau Atlas).
- Migration harus additive terlebih dahulu; backfill; deploy code; baru drop kolom lama pada release berikutnya.
- Seed hanya data template agent/room non-secret.
- Migration test dijalankan terhadap PostgreSQL versi yang sama dengan deployment.
