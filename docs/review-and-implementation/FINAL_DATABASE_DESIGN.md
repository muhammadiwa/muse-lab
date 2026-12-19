# FINAL DATABASE DESIGN — Muse Creative Lab

PostgreSQL 16+, UUIDv7 primary key, `timestamptz` UTC, `jsonb` untuk atribut fleksibel saja (bukan pengganti relasi/constraint). Seluruh tabel tenant memiliki `workspace_id`.

Konvensi umum:
- Primary key: `id uuid PK DEFAULT gen_random_uuid()`.
- Timestamps: `created_at`, `updated_at`, opsional `deleted_at`/`archived_at` untuk soft delete.
- `workspace_id` pada semua data tenant; referensi global hanya tabel referensi immutable.
- Taati aturan: **jangan simpan secret di JSONB**.

---

## 1. ERD final

```mermaid
erDiagram
  USERS ||--o{ WORKSPACE_MEMBERS : joins
  WORKSPACES ||--o{ WORKSPACE_MEMBERS : has
  WORKSPACES ||--o{ MUSE_ACCOUNTS : owns
  WORKSPACES ||--o{ AGENTS : owns
  AGENTS ||--o{ AGENT_VERSIONS : versions
  MUSE_ACCOUNTS ||--o{ AGENT_ACCOUNT_BINDINGS : binds
  AGENTS ||--o{ AGENT_ACCOUNT_BINDINGS : uses
  WORKSPACES ||--o{ ROOMS : owns
  ROOMS ||--o{ ROOM_MEMBERS : contains
  AGENTS ||--o{ ROOM_MEMBERS : joins
  ROOMS ||--o{ MESSAGES : contains
  ROOMS ||--o{ TASKS : receives
  AGENTS ||--o{ TASKS : assigned
  TASKS ||--o{ TASK_RUNS : attempts
  AGENTS ||--o{ TASK_RUNS : executes
  AGENT_VERSIONS ||--o{ TASK_RUNS : frozen_version
  TASK_RUNS ||--o{ RUN_EVENTS : emits
  WORKSPACES ||--o{ MCP_SERVERS : configures
  MCP_SERVERS ||--o{ MCP_TOOLS : exposes
  AGENT_VERSIONS ||--o{ AGENT_TOOL_BINDINGS : allowed
  MCP_TOOLS ||--o{ AGENT_TOOL_BINDINGS : grants
  WORKSPACES ||--o{ WORKFLOWS : owns
  WORKFLOWS ||--o{ WORKFLOW_VERSIONS : versions
  WORKFLOW_VERSIONS ||--o{ WORKFLOW_NODES : contains
  WORKFLOW_VERSIONS ||--o{ WORKFLOW_EDGES : connects
  WORKFLOW_VERSIONS ||--o{ WORKFLOW_RUNS : runs
  TASK_RUNS ||--o{ APPROVALS : requests
  WORKSPACES ||--o{ AGENT_SKILLS : owns
  AGENT_VERSIONS ||--o{ AGENT_VERSION_SKILLS : includes
  AGENT_SKILLS ||--o{ AGENT_VERSION_SKILLS : versioned
  WORKSPACES ||--o{ SECRET_REFERENCES : owns
  WORKSPACES ||--o{ AUDIT_LOGS : records
  WORKSPACES ||--o{ NOTIFICATIONS : receives
  WORKSPACES ||--o{ FILES : stores
  WORKSPACES ||--o{ USAGE_RECORDS : tracks
  WORKSPACES ||--o{ OUTBOX_EVENTS : publishes
  MCP_TOOLS ||--o{ TOOL_INVOCATIONS : invoked
  TASK_RUNS ||--o{ TOOL_INVOCATIONS : within
```

---

## 2. Spesifikasi tabel

### 2.1 Identity & workspace

#### `users`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| email | citext | UNIQUE NOT NULL |
| display_name | text | NOT NULL |
| password_hash | text | NULL (Argon2id; NULL untuk SSO) |
| mfa_enabled | boolean | NOT NULL DEFAULT false |
| mfa_secret_ref | uuid | NULL FK secret_references |
| status | text | CHECK IN (active, locked, disabled) |
| created_at/updated_at/last_login_at | timestamptz | |

#### `workspaces`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| name | text | NOT NULL |
| slug | citext | UNIQUE NOT NULL |
| timezone | text | DEFAULT 'UTC' |
| locale | text | DEFAULT 'id-ID' |
| settings | jsonb | NOT NULL DEFAULT '{}' |
| created_by | uuid | FK users |
| created_at/updated_at/archived_at | timestamptz | |

#### `workspace_members`
| Kolom | Tipe | Constraint |
|---|---|---|
| workspace_id | uuid | FK, PK part |
| user_id | uuid | FK, PK part |
| role | text | CHECK IN (owner, admin, operator, viewer) |
| permissions_override | jsonb | NULL |
| status | text | CHECK IN (active, disabled) |
| joined_at | timestamptz | |

- PK `(workspace_id, user_id)`; index `(user_id, status)`.

---

### 2.2 Secret vault (envelope encryption — ciphertext disimpan di DB)

Keputusan: **semua data (termasuk secret/cookie) tersimpan di PostgreSQL, tanpa plaintext.** Nilai secret disimpan sebagai ciphertext envelope encryption (AES-256-GCM); Key Encryption Key (KEK/master key) berada di luar DB (`SECRET_MASTER_KEY_FILE` / secret manager), tidak pernah di-commit.

#### `secret_references`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| provider | text | NOT NULL |
| vault_key | text | NOT NULL |
| secret_type | text | NOT NULL (`muse_cookie`, `mcp_credential`, `provider_token`, dst.) |
| encrypted_ciphertext | bytea | NOT NULL (AES-256-GCM; nonce di-prefix) |
| kek_fingerprint | text | NOT NULL (identitas versi KEK) |
| masked_hint | text | NULL (tampilan aman) |
| rotation_due_at | timestamptz | NULL |
| created_by | uuid | FK NULL |
| created_at/updated_at/revoked_at | timestamptz | |

- UNIQUE `(workspace_id, vault_key)` (menghindari konflik namespace lintas tenant — G-12).
- `encrypted_ciphertext` adalah **satu-satunya** bentuk nilai secret di DB; **tidak ada** kolom plaintext.
- Envelope: data key acak per record → encrypt secret pakai data key (AES-GCM); encrypt data key pakai KEK; simpan wrapped-data-key bersama ciphertext (atau kolom `wrapped_data_key bytea`).
- `kek_fingerprint` memungkinkan rotasi KEK tanpa mendekripsi seluruh tabel (re-wrap bertahap).
- Cookie login Muse masuk sini dengan `secret_type='muse_cookie'`; tidak pernah ke frontend/log/trace/event.

---

### 2.3 Account

#### `muse_accounts`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| provider_key | text | NOT NULL |
| label | text | NOT NULL |
| external_subject_hash | text | NULL |
| display_identity | text | NULL |
| secret_ref_id | uuid | NULL FK secret_references |
| connection_status | text | CHECK IN (pending_auth, connected, degraded, reconnect_required, disconnected, archived) |
| egress_policy | jsonb | NOT NULL DEFAULT '{}' (G-02) |
| health_checked_at | timestamptz | NULL |
| last_error_code | text | NULL |
| last_error_at | timestamptz | NULL |
| quota_snapshot | jsonb | NULL |
| created_by | uuid | FK NULL |
| created_at/updated_at/archived_at | timestamptz | |

- Partial unique index: `(workspace_id, provider_key, external_subject_hash)` WHERE `external_subject_hash IS NOT NULL`.
- `egress_policy` berisi: `{ pinned, fail_closed, allowed_countries, expected_asn, note }` — hanya metadata routing sah, bukan evasion.

#### `agent_account_bindings`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| agent_id | uuid | FK NOT NULL |
| account_id | uuid | FK NOT NULL |
| binding_role | text | CHECK IN (primary, fallback) |
| priority | int | NOT NULL DEFAULT 0 |
| enabled | boolean | NOT NULL DEFAULT true |
| created_at | timestamptz | |

- UNIQUE `(agent_id, account_id)`.
- Constraint tambahan (definisi deterministik — G-08): partial unique index `(agent_id) WHERE binding_role='primary' AND enabled` memastikan maks 1 primary aktif per agent.

---

### 2.4 Agent & versi

#### `agents`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| slug | citext | NOT NULL |
| display_name | text | NOT NULL |
| description | text | NULL |
| avatar_key | text | NULL |
| role_key | text | NULL |
| status | text | CHECK IN (draft, ready, idle, busy, degraded, error, disabled, archived) |
| active_version_id | uuid | NULL FK agent_versions |
| created_by | uuid | FK NULL |
| created_at/updated_at/archived_at | timestamptz | |

- UNIQUE `(workspace_id, slug)`.

#### `agent_versions` (immutable setelah publish)
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| agent_id | uuid | FK NOT NULL |
| version_no | int | NOT NULL |
| persona_name | text | NOT NULL |
| system_instruction | text | NOT NULL |
| provider_key | text | NOT NULL |
| model_key | text | NOT NULL |
| temperature | numeric | NULL |
| max_output_tokens | int | NULL |
| timeout_seconds | int | NOT NULL DEFAULT 900 |
| max_concurrency | int | NOT NULL DEFAULT 1 |
| fallback_policy | jsonb | NOT NULL DEFAULT '{}' |
| tool_policy | jsonb | NOT NULL DEFAULT '{}' |
| context_policy | jsonb | NOT NULL DEFAULT '{}' |
| egress_policy_ref | jsonb | NULL (G-02) |
| config_hash | text | NOT NULL |
| created_by | uuid | FK NULL |
| created_at | timestamptz | |

- UNIQUE `(agent_id, version_no)`.
- `config_hash = SHA-256` atas kombinasi field konfigurasi (deteksi perubahan identik).

#### `agent_skills` (P1; instruksi/data, bukan kode)
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| name | text | NOT NULL |
| slug | citext | NOT NULL |
| description | text | NULL |
| content_ref | text | NOT NULL (objek key / non-executable) |
| version | int | NOT NULL DEFAULT 1 |
| status | text | CHECK IN (draft, active, archived) |
| created_at/updated_at | timestamptz | |

- UNIQUE `(workspace_id, slug)`.

#### `agent_version_skills` (M2M versioned — G-01)
| Kolom | Tipe | Constraint |
|---|---|---|
| agent_version_id | uuid | FK, PK part |
| skill_id | uuid | FK, PK part |
| enabled | boolean | NOT NULL DEFAULT true |
| config | jsonb | NOT NULL DEFAULT '{}' |

- PK `(agent_version_id, skill_id)` → skill terikat versi (immutable).

---

### 2.5 Room & messaging

#### `rooms`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| name | text | NOT NULL |
| slug | citext | NOT NULL |
| description | text | NULL |
| room_type | text | NULL (template key) |
| visibility | text | CHECK IN (private, workspace) |
| status | text | CHECK IN (active, paused, archived) |
| settings | jsonb | NOT NULL DEFAULT '{}' |
| created_by | uuid | FK NULL |
| created_at/updated_at/archived_at | timestamptz | |

#### `room_members`
| Kolom | Tipe | Constraint |
|---|---|---|
| workspace_id | uuid | FK, PK part |
| room_id | uuid | FK, PK part |
| agent_id | uuid | FK, PK part |
| member_role | text | NULL |
| joined_at | timestamptz | |
| is_active | boolean | NOT NULL DEFAULT true |

- PK `(room_id, agent_id)`; composite FK tenant-safe `(workspace_id, room_id)`, `(workspace_id, agent_id)`.

#### `messages`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| room_id | uuid | FK NOT NULL |
| thread_id | uuid | NULL |
| sender_type | text | CHECK IN (user, agent, system, tool) |
| sender_user_id | uuid | NULL FK users |
| sender_agent_id | uuid | NULL FK agents |
| content | text | NOT NULL |
| content_format | text | DEFAULT 'text' |
| status | text | CHECK IN (queued, sent, streaming, completed, failed) |
| metadata | jsonb | NULL (targets mention, korrelation) |
| correlation_id | uuid | NOT NULL |
| created_at/edited_at/redacted_at | timestamptz | |

- Index `(room_id, created_at DESC)`, `(correlation_id)`.
- Unique partial `(correlation_id) WHERE correlation_id IS NOT NULL` untuk dedup (G-07).

---

### 2.6 Task, run, event

#### `tasks`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| room_id | uuid | NULL FK rooms |
| title | text | NOT NULL |
| description | text | NULL |
| input | jsonb | NULL |
| created_by | uuid | FK NULL |
| assigned_agent_id | uuid | NULL FK agents |
| priority | smallint | NOT NULL DEFAULT 0 |
| status | text | CHECK IN (draft, queued, running, waiting_approval, succeeded, failed, cancelled) |
| execution_mode | text | CHECK IN (single, parallel, sequential_review, a2a_relay) |
| due_at | timestamptz | NULL |
| idempotency_key | text | NULL |
| created_at/updated_at/completed_at | timestamptz | |

- UNIQUE `(workspace_id, idempotency_key)` WHERE key NOT NULL.
- Index `(workspace_id, status, priority, created_at)`.

#### `task_runs`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| task_id | uuid | FK NOT NULL |
| agent_id | uuid | FK NOT NULL |
| agent_version_id | uuid | FK NOT NULL (frozen) |
| parent_run_id | uuid | NULL FK task_runs (A2A/child — G-05) |
| workflow_run_id | uuid | NULL FK workflow_runs (G-05) |
| run_no | int | NOT NULL |
| status | text | CHECK IN (queued, validating, running, streaming, waiting_approval, succeeded, failed, cancelled) |
| started_at/finished_at | timestamptz | |
| lease_owner | text | NULL |
| lease_expires_at | timestamptz | NULL |
| attempt | int | NOT NULL DEFAULT 1 |
| input_snapshot | jsonb | NULL |
| result_summary | text | NULL |
| error_code | text | NULL |
| error_detail_redacted | text | NULL |
| provider_request_id | text | NULL |
| trace_id | uuid | NOT NULL |
| usage | jsonb | NULL |
| created_at/updated_at | timestamptz | |

- UNIQUE `(task_id, run_no)`; index `(status, lease_expires_at)` untuk recovery.

#### `run_events` (append-only)
| Kolom | Tipe | Constraint |
|---|---|---|
| id | bigserial | PK |
| workspace_id | uuid | FK NOT NULL |
| run_id | uuid | FK NOT NULL |
| sequence_no | bigint | NOT NULL |
| event_type | text | NOT NULL |
| payload | jsonb | NOT NULL |
| created_at | timestamptz | NOT NULL |

- UNIQUE `(run_id, sequence_no)`; index `(workspace_id, created_at)`.

---

### 2.7 Approval (polymorphic — G-03)

#### `approvals`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| resource_type | text | CHECK IN (run, tool_invocation, workflow_run) NOT NULL |
| resource_id | uuid | NOT NULL |
| requested_by_agent_id | uuid | NULL FK agents |
| action_summary | text | NOT NULL |
| risk_level | text | CHECK IN (low, medium, high, critical) |
| status | text | CHECK IN (pending, approved, rejected, expired, cancelled) |
| decided_by | uuid | NULL FK users |
| decision_note | text | NULL |
| expires_at | timestamptz | NULL |
| created_at/decided_at | timestamptz | |

- Index `(workspace_id, status)`, `(resource_type, resource_id)`.

---

### 2.8 MCP

#### `mcp_servers`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| name | text | NOT NULL |
| transport | text | CHECK IN (http, sse, streamable_http, stdio); klien hanya menjalankan streamable_http dan http |
| endpoint | text | NULL; kredensial userinfo ditolak oleh aplikasi |
| secret_ref_id | uuid | NULL FK secret_references |
| status | text | CHECK IN (draft, connected, degraded, disabled, error) |
| timeout_ms | int | NOT NULL DEFAULT 15000 |
| egress_policy | jsonb | NOT NULL DEFAULT '{}' (hanya kunci allowed_hosts, allow_local, auth_mode, auth_header) |
| last_probe_at | timestamptz | NULL (migrasi 0024) |
| last_probe_error | text | NULL (migrasi 0024) |
| created_by | uuid | FK NULL |
| created_at/updated_at/archived_at | timestamptz | |

#### `mcp_tools`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| server_id | uuid | FK NOT NULL |
| tool_name | text | NOT NULL |
| description | text | NULL |
| input_schema | jsonb | NULL |
| output_schema | jsonb | NULL |
| discovered_at | timestamptz | NULL |
| enabled | boolean | NOT NULL DEFAULT false (deny-by-default) |
| risk_level | text | CHECK IN (low, medium, high, critical) DEFAULT 'medium' |

- UNIQUE `(server_id, tool_name)`.

#### `agent_tool_bindings`
| Kolom | Tipe | Constraint |
|---|---|---|
| workspace_id | uuid | FK, PK part |
| agent_version_id | uuid | FK, PK part (versioned — konsisten immutability) |
| tool_id | uuid | FK, PK part |
| enabled | boolean | NOT NULL DEFAULT true |
| approval_mode | text | CHECK IN (never, auto, always) DEFAULT 'never' |
| limits | jsonb | NOT NULL DEFAULT '{}' (max_calls, max_output) |

- PK `(agent_version_id, tool_id)`.

#### `tool_invocations`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| run_id | uuid | NULL FK task_runs |
| agent_id | uuid | NULL FK agents (NULL untuk test manual; migrasi 0024) |
| tool_id | uuid | NULL FK mcp_tools ON DELETE SET NULL |
| tool_call_id | text | NOT NULL DEFAULT '' |
| status | text | CHECK IN (pending, approved, running, succeeded, failed, denied, timed_out) |
| input_redacted | jsonb | NULL |
| output_redacted | jsonb | NULL |
| duration_ms | int | NULL |
| error_code | text | NULL |
| violation | boolean | NOT NULL DEFAULT false |
| approval_id | uuid | NULL FK approvals ON DELETE SET NULL |
| trace_id | uuid | NOT NULL |
| created_at | timestamptz | |
| finished_at | timestamptz | NULL |

---

### 2.9 Workflow

> **Catatan implementasi (merge 2026-12-19):** tabel di bawah adalah desain
> fondasi awal. Skema yang benar-benar dimigrasikan dan berjalan adalah
> `workflows` (status `draft`/`published`/`archived`, tanpa `paused`;
> snapshot live `published_steps`/`published_version`/`published_name` dari
> migrasi 0034), `workflow_steps`, `workflow_runs` (status
> `queued`/`running`/`succeeded`/`failed`/`cancelled`, tanpa
> `waiting_approval`/`workflow_version_id`/`trace_id`; ada `input`,
> `error_code`, `retry_of_id`, `trigger_source`, `idempotency_key`), dan
> `workflow_run_steps`, ditambah `workflow_revisions`,
> `workflow_sticky_notes`, `workflow_pinned_data` (migrasi 0025,
> 0028–0031, 0034). Tabel `workflow_versions`/`workflow_nodes`/
> `workflow_edges` dari desain ini — yang sempat diimplementasikan di
> branch remote — tidak dimigrasikan; jangan membuat migrasi baru
> berdasarkan seksi ini tanpa memeriksa `services/migrations/`.

#### `workflows`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| name | text | NOT NULL |
| description | text | NULL |
| status | text | CHECK IN (draft, published, paused, archived) |
| created_by | uuid | FK NULL |
| created_at/updated_at/archived_at | timestamptz | |

#### `workflow_versions`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| workflow_id | uuid | FK NOT NULL |
| version_no | int | NOT NULL |
| definition | jsonb | NOT NULL |
| definition_hash | text | NOT NULL |
| published_at | timestamptz | NULL |
| created_by | uuid | FK NULL |
| created_at | timestamptz | |

- UNIQUE `(workflow_id, version_no)`.

#### `workflow_nodes`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workflow_version_id | uuid | FK NOT NULL |
| node_key | text | NOT NULL |
| node_type | text | CHECK IN (start, agent_task, mcp_tool, condition, approval, delay, transform, notify, end) |
| config | jsonb | NOT NULL |
| position | jsonb | NULL |

- UNIQUE `(workflow_version_id, node_key)`.

#### `workflow_edges`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workflow_version_id | uuid | FK NOT NULL |
| source_node_id | uuid | FK workflow_nodes |
| target_node_id | uuid | FK workflow_nodes |
| condition | jsonb | NULL |

#### `workflow_runs`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| workflow_id | uuid | FK NOT NULL |
| workflow_version_id | uuid | FK NOT NULL |
| status | text | CHECK IN (queued, running, waiting_approval, succeeded, failed, cancelled) |
| trigger_type | text | CHECK IN (manual, schedule, webhook) |
| trigger_payload_redacted | jsonb | NULL |
| started_at/finished_at | timestamptz | |
| trace_id | uuid | NOT NULL |

---

### 2.10 Observability & pendukung

#### `audit_logs` (append-only)
| Kolom | Tipe | Constraint |
|---|---|---|
| id | bigint | PK |
| workspace_id | uuid | FK NOT NULL |
| actor_type | text | CHECK IN (user, agent, service) |
| actor_id | uuid | NOT NULL |
| action | text | NOT NULL |
| resource_type | text | NOT NULL |
| resource_id | uuid | NOT NULL |
| result | text | CHECK IN (success, failed, denied) |
| ip_meta | jsonb | NULL (sesuai policy) |
| trace_id | uuid | NULL |
| metadata_redacted | jsonb | NULL |
| created_at | timestamptz | NOT NULL |

- Index `(workspace_id, created_at DESC)`.

#### `notifications`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| recipient_type | text | CHECK IN (user, service) |
| recipient_id | uuid | NOT NULL |
| type | text | NOT NULL |
| title | text | NOT NULL |
| body | text | NULL |
| read_at | timestamptz | NULL |
| created_at | timestamptz | |

- Index `(workspace_id, recipient_id, read_at)`.

#### `files`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | uuid | PK |
| workspace_id | uuid | FK NOT NULL |
| object_key | text | NOT NULL |
| filename | text | NOT NULL |
| content_type | text | NULL |
| size_bytes | bigint | NOT NULL |
| checksum_sha256 | text | NOT NULL |
| uploaded_by | uuid | FK NULL |
| classification | text | DEFAULT 'internal' |
| created_at/deleted_at | timestamptz | |

#### `usage_records`
| Kolom | Tipe | Constraint |
|---|---|---|
| id | bigint | PK |
| workspace_id | uuid | FK NOT NULL |
| account_id | uuid | NULL FK |
| agent_id | uuid | NULL FK |
| run_id | uuid | NULL FK |
| provider | text | NOT NULL |
| model | text | NOT NULL |
| input_units | bigint | NULL |
| output_units | bigint | NULL |
| estimated_cost | numeric | NULL |
| currency | text | DEFAULT 'USD' |
| source | text | CHECK IN (provider, estimate) |
| recorded_at | timestamptz | |

#### `outbox_events` (durable publisher — G-11)
| Kolom | Tipe | Constraint |
|---|---|---|
| id | bigserial | PK |
| aggregate_type | text | NOT NULL |
| aggregate_id | uuid | NOT NULL |
| event_type | text | NOT NULL |
| payload | jsonb | NOT NULL |
| status | text | CHECK IN (pending, published, failed) DEFAULT 'pending' |
| available_at | timestamptz | NOT NULL DEFAULT now() |
| locked_until | timestamptz | NULL |
| attempts | int | NOT NULL DEFAULT 0 |
| published_at | timestamptz | NULL |
| created_at | timestamptz | NOT NULL |

- Index `(status, available_at)` untuk polling publisher.

---

## 3. Tenant-safe constraints

- Composite FK `(workspace_id, <entity_id>)` pada relasi lintas tabel bila memungkinkan.
- PostgreSQL RLS sebagai defense-in-depth: set `app.workspace_id` per transaksi; selalu terapkan scope di query, jangan andalkan RLS semata.
- Tidak ada credential di JSONB (`settings`, `metadata`, `input`, `payload`).

---

## 4. Migration plan

Urutan migrasi (dependency order):

1. `0001_extensions` — pgcrypto (gen_random_uuid), citext.
2. `0002_users`
3. `0003_workspaces`
4. `0004_workspace_members`
5. `0005_secret_references`
6. `0006_muse_accounts`
7. `0007_agents`
8. `0008_agent_versions`
9. `0009_agent_skills`
10. `0010_agent_version_skills`
11. `0011_agent_account_bindings`
12. `0012_rooms`
13. `0013_room_members`
14. `0014_messages`
15. `0015_tasks`
16. `0016_task_runs` (depends on agent_versions, workflow_runs — creating workflow first)
17. `0017_workflows` / `0018_workflow_versions` / `0019_workflow_nodes` / `0020_workflow_edges` / `0021_workflow_runs`
18. `0016_task_runs` (setelah workflow_runs ada)
19. `0022_run_events`
20. `0023_approvals`
21. `0024_mcp_servers` / `0025_mcp_tools` / `0026_agent_tool_bindings` / `0027_tool_invocations`
22. `0028_audit_logs` / `0029_notifications` / `0030_files` / `0031_usage_records`
23. `0032_outbox_events`
24. `0033_indexes_final` (index tambahan/parsial)
25. `0034_seed_templates` (data referensi non-secret: template agent/room)

**Catatan urutan:** `task_runs` memiliki FK ke `workflow_runs`, sehingga `workflow_runs` harus dibuat lebih dulu. Sesuaikan numbering final di tool migrasi.

### Strategi
- Additive-first → backfill → deploy code → drop kolom lama di release berikutnya (expand/contract).
- Test migrasi pada PostgreSQL kosong dan pada schema versi sebelumnya.
- Seed hanya `template tables` non-secret.
- Rollback: tiap migrasi `up` memiliki `down`; rollback deploy = kembali ke versi migrasi sebelumnya tanpa kehilangan data baru (gunakan soft delete, hindari drop kolom segera).

---

## 5. Indexing summary

| Tabel | Index | Tujuan |
|---|---|---|
| workspace_members | `(user_id, status)` | lookup membership |
| messages | `(room_id, created_at DESC)` | timeline |
| messages | `(correlation_id)` unique | dedup |
| tasks | `(workspace_id, status, priority, created_at)` | inbox |
| task_runs | `(status, lease_expires_at)` | worker recovery |
| run_events | `(run_id, sequence_no)` unique | replay/order |
| approvals | `(workspace_id, status)`, `(resource_type, resource_id)` | center |
| audit_logs | `(workspace_id, created_at DESC)` | audit |
| outbox_events | `(status, available_at)` | publisher |
| muse_accounts | partial unique provider/subject | dedup identity |
| agent_account_bindings | partial unique primary | deterministik |

Semua FK yang di-join sering diberi index. GIN hanya untuk JSONB yang benar-benar difilter; hindari index berlebih.

---

## 6. Retention & archival

- `audit_logs`: retention configurable per workspace; user biasa tidak bisa hapus.
- `messages`/`run_events`: default retention terbatas; konfigurable.
- `secret_references`: revoke + delete dari vault saat unlink; tombstone tanpa secret.
- `files`: soft delete → lifecycle purge.
- Partisi `run_events`, `audit_logs`, `usage_records` saat volume membenarkan (M7).