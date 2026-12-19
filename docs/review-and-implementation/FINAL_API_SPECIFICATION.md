# FINAL API SPECIFICATION — Muse Creative Lab

Base path `/api/v1`. HTTPS wajib (kecuali local dev). JSON request/response. UUID resource ID. Timestamp RFC3339 UTC. Pagination cursor-based untuk messages/logs/events; page-based untuk daftar kecil.

Header umum:
- `Authorization: Bearer <access-token>`
- `X-Workspace-ID: <uuid>`
- `Idempotency-Key: <opaque-key>` — untuk create/run yang dapat diulang
- `X-Request-ID` (opsional dari client; server generate bila kosong)

---

## 1. Error contract

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request tidak valid",
    "details": [{ "field": "name", "reason": "required" }],
    "request_id": "uuid"
  }
}
```

Aturan: jangan sertakan token, cookie, raw secret, stack trace, atau isi prompt sensitif pada error response.

Kode error standar: `VALIDATION_ERROR`, `UNAUTHENTICATED`, `FORBIDDEN`, `NOT_FOUND`, `CONFLICT`, `POLICY_DENIED`, `IDEMPOTENCY_CONFLICT`, `RATE_LIMITED`, `UPSTREAM_UNAVAILABLE`, `INTERNAL`.

---

## 2. Katalog endpoint

Legenda permission: **O**wner, **A**dmin, **Op**erator, **V**iewer, **S**ervice identity. Penegakan aktual runtime saat ini adalah mode single-user: semua route terproteksi cukup memakai auth Bearer + membership workspace (`auth member`), tanpa cek role RBAC. Label Owner/Admin/Operator/Viewer pada tabel adalah target peran masa depan, bukan penegakan runtime.

### 2.1 Workspace & identity

| Method | URL | Permission | Tabel | Idempotency |
|---|---|---|---|---|
| GET | `/me` | auth | users | — |
| GET | `/workspaces` | auth | workspaces+members | — |
| POST | `/workspaces` | auth | workspaces | ✅ |
| GET | `/workspaces/{workspaceId}` | member | workspaces | — |
| PATCH | `/workspaces/{workspaceId}` | Owner/Admin | workspaces | — |
| GET | `/workspaces/{workspaceId}/members` | Owner/Admin | workspace_members | — |
| POST | `/workspaces/{workspaceId}/members` | Owner/Admin | workspace_members | ✅ |
| PATCH | `/workspaces/{workspaceId}/members/{userId}` | Owner/Admin | workspace_members | — |
| DELETE | `/workspaces/{workspaceId}/members/{userId}` | Owner/Admin | workspace_members | — |
| GET | `/workspaces/{workspaceId}/me` | member | workspace_members | — |

### 2.2 Dashboard

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/dashboard/summary?from=&to=` | member | multi |
| GET | `/dashboard/agent-presence` | member | agents + run/event |
| GET | `/dashboard/recent-activity` | member | audit + run_events |
| GET | `/dashboard/health` | member | multi |

### 2.3 Accounts (Multi-Account Muse)

> **Catatan Model Akses (Updated):** Aplikasi berjalan dalam mode **single-user, single-workspace** tanpa RBAC multi-role (tidak ada pemisahan Owner/Admin/Operator/Viewer). Semua endpoint di bawah cukup terautentikasi sebagai pemilik workspace.

| Method | URL | Permission | Tabel | Idempotency |
|---|---|---|---|---|
| GET | `/accounts` | authenticated (workspace) | muse_accounts | — |
| POST | `/accounts/connect` | authenticated (workspace) | muse_accounts+secret_references | ✅ |
| GET | `/accounts/{id}` | authenticated (workspace) | muse_accounts | — |
| DELETE | `/accounts/{id}` | authenticated (workspace) | muse_accounts (soft archive) | — |
| POST | `/accounts/{id}/health-check` | authenticated (workspace) | muse_accounts | — |
| POST | `/accounts/{id}/reconnect` | authenticated (workspace) | muse_accounts+secret_references | ✅ |
| POST | `/accounts/{id}/disable` | authenticated (workspace) | muse_accounts | — |
| POST | `/accounts/{id}/disconnect` | authenticated (workspace) | muse_accounts | ✅ |
| POST | `/accounts/{id}/rotate` | authenticated (workspace) | muse_accounts+secret_references | — |
| GET | `/accounts/{id}/usage` | authenticated (workspace) | muse_accounts / usage | — |
| GET | `/accounts/{id}/bindings` | authenticated (workspace) | agent_account_bindings + agents | — |

Request `POST /accounts/connect`:
```json
{ "provider_key": "muse", "label": "Akun Utama", "credential": "<muse-session-cookie>" }
```
Response `201` → validasi credential langsung ke provider (`muse` via `https://muse.ai/api/auth/check`, atau `mock` untuk dev/test), simpan ciphertext (envelope encryption) di `secret_references`, lalu jalankan health-check awal.
`POST /accounts/{id}/rotate` juga memvalidasi ulang credential baru ke provider dan memperbarui `connection_status` + `quota`.
`GET /accounts/{id}/bindings` mengembalikan `agent_id`, `agent_name`, `role`, dan `enabled`. `GET /activity` mendukung filter opsional `?resource_id=<uuid>&limit=50`.

### 2.4 Agents

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/agents` | member | agents |
| POST | `/agents` | Owner/Admin | agents | ✅ |
| GET | `/agents/{id}` | member | agents |
| PATCH | `/agents/{id}` | Owner/Admin | agents |
| DELETE | `/agents/{id}` | Owner/Admin (soft archive) | agents |
| POST | `/agents/{id}/clone` | Owner/Admin | agents+agent_versions | ✅ |
| GET | `/agents/{id}/versions` | member | agent_versions |
| POST | `/agents/{id}/versions` | Owner/Admin | agent_versions | ✅ |
| POST | `/agents/{id}/publish` | Owner/Admin | agents+agent_versions |
| POST | `/agents/{id}/test` | Owner/Admin | task_runs (dry-run) | ✅ |
| POST | `/agents/{id}/heartbeat` | Service identity | agents |
| GET | `/agents/{id}/tasks` | member | tasks |
| GET | `/agents/{id}/logs` | member | run_events/audit |
| GET | `/agents/{id}/metrics` | member | usage_records |
| PUT | `/agents/{id}/accounts` | Owner/Admin | agent_account_bindings |
| PUT | `/agents/{id}/skills` | Owner/Admin | agent_version_skills |
| PUT | `/agents/{id}/tools` | Owner/Admin | agent_tool_bindings |

### 2.5 Persona & Skills (ditambahkan — G-05)

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/personas` | member | agent_versions (dedup) — atau tabel `personas` |
| GET | `/skills` | member | agent_skills |
| POST | `/skills` | Owner/Admin | agent_skills | ✅ |
| GET | `/skills/{id}` | member | agent_skills |
| PATCH | `/skills/{id}` | Owner/Admin | agent_skills |
| DELETE | `/skills/{id}` | Owner/Admin | agent_skills |

> Persona MVP dapat direpresentasikan sebagai field di `agent_versions` (tanpa tabel terpisah). Bila dibutuhkan reuse lintas agent, tambahkan tabel `personas` (P1). Untuk MVP, endpoint `/personas` mengembalikan agregat persona dari versi agent yang aktif.

### 2.6 Rooms & messages

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/rooms` | member | rooms |
| POST | `/rooms` | Owner/Admin/Operator | rooms | ✅ |
| GET | `/rooms/{id}` | member | rooms |
| PATCH | `/rooms/{id}` | Owner/Admin | rooms |
| DELETE | `/rooms/{id}` | Owner/Admin | rooms |
| PUT | `/rooms/{id}/members` | Owner/Admin | room_members |
| GET | `/rooms/{id}/messages?cursor=&limit=` | member | messages |
| POST | `/rooms/{id}/messages` | member | messages+outbox | ✅ |
| POST | `/rooms/{id}/messages/{messageId}/reply` | member | messages | ✅ |
| GET | `/rooms/{id}/activity` | member | run_events |

### 2.7 Tasks & runs

| Method | URL | Permission | Tabel | Idempotency |
|---|---|---|---|---|
| GET | `/tasks` | member | tasks | — |
| POST | `/tasks` | Operator/Admin | tasks | ✅ |
| GET | `/tasks/{id}` | member | tasks | — |
| PATCH | `/tasks/{id}` | Operator/Admin | tasks | — |
| POST | `/tasks/{id}/run` | Operator/Admin | task_runs+outbox | ✅ |
| POST | `/tasks/{id}/cancel` | Operator/Admin | tasks+runs | — |
| POST | `/tasks/{id}/retry` | Operator/Admin | task_runs | ✅ |
| GET | `/tasks/{id}/runs` | member | task_runs | — |
| GET | `/runs/{runId}` | member | task_runs | — |
| GET | `/runs/{runId}/events` | member | run_events | — |
| POST | `/runs/{runId}/cancel` | Operator/Admin | task_runs | — |
| POST | `/runs/{runId}/approve` | Operator/Admin | approvals | — |

### 2.8 Approvals (ditambahkan — G-05)

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/approvals?status=&risk=` | Operator/Admin/Viewer | approvals |
| GET | `/approvals/{id}` | member | approvals |
| PATCH | `/approvals/{id}` (approve/reject/note) | Operator/Admin | approvals |

Request `PATCH /approvals/{id}`:
```json
{ "decision": "approved", "note": "Disetujui setelah review" }
```

### 2.9 MCP

Semua route di bawah berada di grup terproteksi (auth Bearer + `X-Workspace-ID`). Eksekusi tool hanya terjadi lewat Policy Gateway saat run agent memohon tool; tidak ada endpoint invoke HTTP langsung. Transport yang dijalankan klien MCP adalah `streamable_http` dan `http` (satu jalur JSON-RPC yang sama). Transport `sse` dan `stdio` ditolak klien: probe membalas `ok:false`, discovery membalas 502 `MCP_UPSTREAM_ERROR`, dan test/gateway gagal sebagai `tool_error`.

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/mcp/servers?page&per_page&status` | member | mcp_servers |
| POST | `/mcp/servers` | auth member | mcp_servers |
| GET | `/mcp/servers/{serverId}` | member | mcp_servers |
| PATCH | `/mcp/servers/{serverId}` | auth member | mcp_servers |
| DELETE | `/mcp/servers/{serverId}` (arsip) | auth member | mcp_servers |
| POST | `/mcp/servers/{serverId}/probe` | auth member | mcp_servers |
| POST | `/mcp/servers/{serverId}/discover` | auth member | mcp_tools |
| POST | `/mcp/servers/{serverId}/discover/apply` | auth member | mcp_tools |
| PUT | `/mcp/servers/{serverId}/secret` | auth member | secret_references |
| GET | `/mcp/servers/{serverId}/tools?page&per_page&enabled` | member | mcp_tools |
| POST | `/mcp/servers/{serverId}/tools` (manual, disabled) | auth member | mcp_tools |
| PATCH | `/mcp/tools/{toolId}` | auth member | mcp_tools |
| POST | `/mcp/servers/{serverId}/tools/{toolId}/test` | auth member | tool_invocations |
| GET | `/mcp/tools/{toolId}/bindings` | member | agent_tool_bindings |
| GET | `/mcp/invocations?run_id&status&page&per_page` | member | tool_invocations |

Binding tool ke versi agent diatur lewat `PUT /agents/{agentId}/versions/{versionId}/tools` (di luar seksi ini). Limit binding yang ditegakkan gateway: `max_calls`, `max_output`, `max_input_bytes`, `timeout_ms`, `allow_private_targets`. Konfirmasi test sandbox adalah self-confirm oleh member terautentikasi, bukan approval aktor kedua dan tidak membuat record `approvals`. Event WebSocket `mcp.server.health.changed`, `mcp.tool.discovered`, dan `mcp.invocation.completed` belum terbukti ter-emisi oleh implementasi saat ini. Endpoint MCP tidak memakai `Idempotency-Key`; proteksi replay hanya berlaku pada invocation gateway lewat `tool_call_id` per run.

Request `POST /mcp/servers` dan `PATCH /mcp/servers/{serverId}` (semua field PATCH opsional):

```json
{
  "name": "Social Publish MCP",
  "transport": "streamable_http",
  "endpoint": "https://mcp.example.com/v1",
  "timeout_ms": 30000,
  "egress_policy": { "allowed_hosts": ["api.example.com"], "allow_local": false },
  "secret": "write-only, opsional",
  "auth_mode": "bearer | custom_header | none",
  "auth_header": "X-Api-Key (hanya untuk custom_header)"
}
```

Response server (`mcpServerResponse`):

```json
{
  "id": "uuid", "workspace_id": "uuid", "name": "Social Publish MCP",
  "transport": "streamable_http", "endpoint": "https://mcp.example.com/v1",
  "secret_ref_id": "uuid (hanya bila secret tersimpan)", "has_secret": true,
  "status": "draft | connected | degraded | error | disabled",
  "timeout_ms": 30000,
  "egress_policy": { "allowed_hosts": ["api.example.com"] },
  "last_probe_at": "RFC3339 (opsional)", "last_probe_error": "string (opsional)",
  "created_at": "RFC3339", "updated_at": "RFC3339"
}
```

Aturan status: probe memiliki `connected` dan `error`. PATCH manual hanya menerima `draft` dan `disabled` (status lain ditolak 422). Probe pada server `disabled` ditolak 409 `CONFLICT`. Gateway menolak eksekusi untuk server `disabled` atau terarsip. `egress_policy` hanya mempertahankan kunci allowlist `allowed_hosts`, `allow_local`, `auth_mode`, `auth_header`; endpoint dengan kredensial userinfo (`scheme://user:pass@host`) ditolak 422.

Probe mengembalikan `{ "server": {...}, "probe": { "ok": true, "latency_ms": 42, "server_name": "...", "protocol_version": "2025-03-26", "error": "" } }` dengan HTTP 200 untuk hasil handshake maupun kegagalan handshake (kegagalan tetap dicatat ke `last_probe_at` dan `last_probe_error`).

Discovery dua tahap. `POST .../discover` tidak menulis apa pun dan membalas `{ "new_tools": [{ "tool_name", "description", "input_schema", "output_schema", "suggested_risk" }], "changed_tools": [{ "tool_name", "fields": ["description", "input_schema"] }], "removed_tools": ["nama"], "discovered_at": "RFC3339" }`. `POST .../discover/apply` dengan body `{ "tools": [{ "tool_name": "...", "risk_level": "low|medium|high|critical" }] }` membuat tool baru dalam keadaan disabled, memperbarui deskripsi dan schema tool yang berubah (enabled dan risk tersimpan tidak berubah), dan menonaktifkan tool katalog yang tidak lagi muncul di server. Respons: `{ "created": 0, "updated": 0, "disabled": 0 }`.

Response tool (`mcpToolResponse`): `{ "id", "workspace_id", "server_id", "tool_name", "description?", "input_schema?", "output_schema?", "enabled", "risk_level", "created_at", "updated_at" }`. `PATCH /mcp/tools/{toolId}` hanya menerima `enabled`, `risk_level`, dan `description`; schema hanya berubah lewat discovery apply. Tool manual selalu masuk disabled.

Test sandbox `POST .../tools/{toolId}/test` dengan body `{ "arguments": { ... }, "confirm": false }` menjalankan `tools/call` asli ke server MCP. Tool berisiko `high` atau `critical` tanpa `confirm:true` ditolak 403 envelope `APPROVAL_REQUIRED`. Respons sukses data (HTTP 200): `{ "status": "succeeded|failed|denied|timed_out", "output?": {}, "error_code?": "...", "error_message?": "...", "duration_ms": 0, "invocation_id": "uuid", "field_errors?": [{ "field": "...", "message": "..." }] }`. Setiap percobaan dicatat sebagai invocation manual (`agent_id` null di response invocation), termasuk kegagalan schema (`schema_invalid`), egress (`egress_blocked`), output (`output_invalid`), timeout (`tool_timeout`), dan penolakan konfirmasi (`approval_required`). Validasi argumen dan output memakai subset JSON Schema backend: required, tipe primitif, panjang string, `pattern`, batas angka, enum, `items`, dan `additionalProperties`; keyword `format` dan `$ref` diabaikan.

Error MCP memakai envelope kanonik `{ "error": { "code": "...", "message": "..." }, "request_id": "..." }`. Kode khusus MCP: `MCP_CLIENT_UNAVAILABLE` (503), `APPROVAL_REQUIRED` (403), `MCP_UPSTREAM_ERROR` (502, pesan generik tanpa detail upstream). Error domain memakai pemetaan standar (`NOT_FOUND` 404, `CONFLICT` 409, `VALIDATION_ERROR` 422).

### 2.10 Gateway

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/gateway/health` | member | — |
| GET | `/gateway/routes` | member | agent_account_bindings |
| GET | `/gateway/metrics` | member | usage_records/run_events |
| POST | `/gateway/worker/drain` | Owner/Admin | — (opsi operasional) |
| POST | `/gateway/route/{bindingId}/pause` | Owner/Admin | agent_account_bindings |

### 2.11 Workflow

| Method | URL | Permission | Tabel | Idempotency |
|---|---|---|---|---|
| GET | `/workflows` | auth member | workflows | — |
| POST | `/workflows` | auth member | workflows+workflow_steps | — |
| POST | `/workflows/from-template` | auth member | workflows+workflow_steps | — |
| GET | `/workflows/{id}` | auth member | workflows+workflow_steps | — |
| PATCH | `/workflows/{id}` | auth member | workflows+workflow_steps | — |
| DELETE | `/workflows/{id}` | auth member | workflows (archive) | — |
| POST | `/workflows/{id}/validate` | auth member | — | — |
| POST | `/workflows/{id}/publish` | auth member | workflows (snapshot live) | — |
| POST | `/workflows/{id}/unpublish` | auth member | workflows | — |
| POST | `/workflows/{id}/test-run` | auth member | workflow_runs (draft) | — |
| POST | `/workflows/{id}/partial-run` | auth member | workflow_runs (draft) | — |
| PUT | `/workflows/{id}/trigger` | auth member | workflows | — |
| PUT | `/workflows/{id}/positions` | auth member | workflow_steps | — |
| PUT | `/workflows/{id}/sticky-notes` | auth member | workflow_sticky_notes | — |
| PUT/DELETE | `/workflows/{id}/pins/{stepKey}` | auth member | workflow_pinned_data | — |
| GET | `/workflows/{id}/revisions` | auth member | workflow_revisions | — |
| POST | `/workflows/{id}/runs` | auth member | workflow_runs | ✅ `Idempotency-Key` header / `idempotency_key` body |
| GET | `/workflows/{id}/runs` | auth member | workflow_runs | — |
| GET | `/workflow-runs/{id}` | auth member | workflow_runs+workflow_run_steps | — |
| POST | `/workflow-runs/{id}/cancel` | auth member | workflow_runs | — |
| POST | `/workflow-runs/{id}/retry` | auth member | workflow_runs | — |
| GET | `/workflow-runs/{id}/export` | auth member | workflow_runs | — |
| POST | `/hooks/workflows/{id}` | secret per-workflow | workflow_runs | ✅ delivery id |
| POST | `/hooks/github/{id}` | GitHub HMAC | workflow_runs | ✅ delivery id |

Catatan implementasi (merge 2026-12-19, menyelaraskan seksi ini dengan kode
yang berjalan; desain fondasi workflow versi lain di branch remote —
`workflow_versions`/`workflow_nodes`/`workflow_edges`, `PUT .../definition`,
`POST .../run`, status `paused`/`waiting_approval`, node
`start`/`delay`/`transform`/`notify`/`end` — tidak dipakai dan tidak
dimigrasikan): definisi adalah baris `workflow_steps` (kind
`agent`/`approval`/`mcp`/`adapter`/`condition`, `depends_on` JSONB untuk
DAG/fan-out/join); publish mengambil snapshot live immutable
(`published_steps`) sehingga edit draft tidak mengubah definisi yang
berjalan sampai publish ulang. Run berstatus
`queued`/`running`/`succeeded`/`failed`/`cancelled`, langkah run di
`workflow_run_steps` (`pending`/`running`/`succeeded`/`failed`/`skipped`/
`cancelled`); reconciler in-process memajukan run mengikuti dependensi,
langkah agent menjadi task/task_run biasa yang ter-link lewat
`task_runs.workflow_run_id`, langkah approval memarkir pada baris
`approvals` nyata (`resource_type=workflow_run`) sampai diputuskan.
`POST .../validate` selalu membalas 200 `{ "valid": bool, "issues": [...] }`;
publish yang tidak valid ditolak 422 `VALIDATION_ERROR` dengan pesan berisi
seluruh issue (bukan kode `workflow_invalid`/`details` per node dari desain
remote; envelope error tetap mendukung `details` dan client web sudah
mem-parse-nya). Retry mengulang run gagal sebagai run baru yang ter-link
`retry_of_id`; run workflow archived ditolak.

### 2.12 Logs, usage, settings, files, notifications, vault

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/logs` | member | run_events/audit |
| GET | `/audit-logs` | Owner/Admin | audit_logs |
| GET | `/notifications` | member | notifications |
| PATCH | `/notifications/{id}/read` | member | notifications |
| PATCH | `/notifications/read-all` | member | notifications (ditambahkan) |
| GET | `/notifications/preferences` | member | workspaces.settings |
| PUT | `/notifications/preferences` | member | workspaces.settings |
| GET | `/usage/summary?group_by=account\|agent\|model` | member | usage_records |
| GET | `/usage/records` | member | usage_records |
| GET | `/settings` | member | workspaces.settings |
| PATCH | `/settings` | Owner/Admin | workspaces.settings |
| PUT | `/mcp/servers/{serverId}/secret` | auth member | secret_references | ✅ |

Vault generik (`/vault/secrets`) tidak tersedia. Secret hanya dikelola per server MCP lewat route di atas dan hanya terekspos sebagai `secret_ref_id` dan `has_secret`.
| POST | `/backup/export` | Owner/Admin | multi |
| POST | `/backup/restore/validate` | Owner/Admin | multi |
| POST | `/backup/restore` | Owner/Admin | multi |
| GET | `/files` | member | files (ditambahkan) |
| POST | `/files/presign` | member | files + object storage | ✅ |
| GET | `/files/{id}` | member | files |
| DELETE | `/files/{id}` | Owner/Admin | files |

---

## 3. WebSocket

### 3.1 Handshake & ticket
1. `POST /ws/ticket` → menghasilkan short-lived `ticket` (satu-kali, TTL pendek ~30s).
2. Client connect `/api/v1/ws?ticket=<ticket>`.
3. Server validasi ticket + workspace membership, menetapkan subscription scope.
4. Jangan letakkan access token long-lived di query URL.

### 3.2 Event envelope

```json
{
  "id": "uuid",
  "type": "run.event.created",
  "workspace_id": "uuid",
  "resource": { "type": "run", "id": "uuid" },
  "sequence": 17,
  "occurred_at": "2026-12-07T06:00:00Z",
  "correlation_id": "uuid",
  "data": { "status": "running" }
}
```

### 3.3 Event types

| Kategori | Event |
|---|---|
| Agent | `agent.status.changed`, `agent.heartbeat` |
| Account | `account.connection.changed`, `account.health.changed`, `account.usage.updated`, `account.binding.changed` |
| Room | `room.message.created`, `room.member.changed` |
| Task | `task.created`, `task.status.changed` |
| Run | `run.started`, `run.progress`, `run.output.delta`, `run.completed`, `run.failed`, `run.cancelled` |
| Approval | `approval.requested`, `approval.decided` |
| MCP | `mcp.server.health.changed`, `mcp.tool.discovered`, `mcp.invocation.completed` |
| Workflow | `workflow.run.status.changed` |
| Notification | `notification.created` |
| Tambahan | `persona.updated`, `skill.updated`, `vault.secret.rotated`, `egress.health.changed`, `usage.threshold.exceeded`, `knowledge.entry.created` |

### 3.4 Delivery guarantee

- Event dapat dikirim ulang; client dedup berdasarkan `id`/`sequence`.
- Reconnect: client mengirim `sequence` terakhir; server reply events setelah cursor.
- Order terjamin per aggregate (`run_id`); lintas aggregate tidak dijamin urut.
- Authorization dicek pada setiap subscription (bukan hanya saat handshake).

---

## 4. Idempotency

- Berlaku untuk: `POST /workspaces`, `POST /tasks`, `POST /tasks/{id}/run`, `POST /tasks/{id}/retry`, `POST /accounts/connect`, `POST /accounts/{id}/reconnect`, `POST /workflows/{id}/runs`, `POST /restore`. (Catatan: `POST /mcp/tools/{toolId}/invoke` tidak pernah diimplementasikan; eksekusi tool hanya lewat Policy Gateway dan test sandbox per-tool tidak memakai Idempotency-Key. Untuk workflow, keputusan review remote yang sempat mengecualikan run dari idempotency sudah digantikan implementasi lokal migrasi 0034: `Idempotency-Key`/`idempotency_key` yang sama pada `POST /workflows/{id}/runs` mengembalikan run existing dengan header `Idempotency-Deduped: true`, dan delivery id webhook/GitHub men-dedupe ke satu run.)
- Implementasi: simpan key + workspace + request hash + response reference + expiry.
- Key sama + payload sama → kembalikan resource existing (200/201). Key sama + payload beda → `409 IDEMPOTENCY_CONFLICT`.

---

## 5. HTTP status codes

`200` read/update, `201` create, `202` accepted async, `204` delete/no body, `400` malformed, `401` unauthenticated, `403` forbidden, `404` absent/out-of-scope, `409` conflict/idempotency, `422` validation/policy, `429` throttled, `500` unexpected, `503` dependency unavailable.

---

## 6. Validation & security rules per endpoint

- Validasi request size, schema, content type, workspace membership.
- Sort/filter field di-allowlist; jangan interpolate SQL identifier.
- Rate limit: auth, connect, run, tool invoke, export.
- CORS allowlist exact origin; CSRF protection untuk cookie auth.
- WebSocket authorization per subscription.
- Redact secret di request/response log.

---

## 7. Versioning

- API versi via path `/api/v1`.
- Perubahan breaking → `/api/v2` + masa deprecation; jangan ubah v1 seamantik diam-diam.
- Event type versioning: tambah field baru bersifat additive; jangan hapus field tanpa masa transisi.