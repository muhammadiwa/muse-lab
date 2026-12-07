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

Legenda permission: **O**wner, **A**dmin, **Op**erator, **V**iewer, **S**ervice identity.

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

| Method | URL | Permission | Tabel | Idempotency |
|---|---|---|---|---|
| GET | `/accounts` | member | muse_accounts | — |
| POST | `/accounts/connect` | Owner/Admin | muse_accounts+secret_references | ✅ |
| GET | `/accounts/{id}` | member | muse_accounts | — |
| POST | `/accounts/{id}/health-check` | Owner/Admin | muse_accounts | — |
| POST | `/accounts/{id}/reconnect` | Owner/Admin | muse_accounts | ✅ |
| POST | `/accounts/{id}/disable` | Owner/Admin | muse_accounts | — |
| POST | `/accounts/{id}/disconnect` | Owner/Admin | muse_accounts | ✅ |
| GET | `/accounts/{id}/usage` | member | usage_records | — |
| GET | `/accounts/{id}/bindings` | member | agent_account_bindings | —

Request `POST /accounts/connect`:
```json
{ "provider_key": "muse", "label": "Akun Utama", "redirect_url": "http://localhost:8080/api/v1/accounts/callback" }
```
Response `202` → mengembalikan auth URL resmi atau status `unsupported` bila provider tidak memiliki jalur OAuth yang sah.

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

| Method | URL | Permission | Tabel |
|---|---|---|---|
| GET | `/mcp/servers` | member | mcp_servers |
| POST | `/mcp/servers` | Owner/Admin | mcp_servers | ✅ |
| GET | `/mcp/servers/{id}` | member | mcp_servers |
| PATCH | `/mcp/servers/{id}` | Owner/Admin | mcp_servers |
| DELETE | `/mcp/servers/{id}` | Owner/Admin | mcp_servers |
| POST | `/mcp/servers/{id}/test` | Owner/Admin | mcp_servers | ✅ |
| POST | `/mcp/servers/{id}/discover` | Owner/Admin | mcp_tools | ✅ |
| GET | `/mcp/servers/{id}/tools` | member | mcp_tools |
| PATCH | `/mcp/tools/{toolId}` | Owner/Admin | mcp_tools |
| POST | `/mcp/tools/{toolId}/invoke` | Operator/Admin (policy enforced) | tool_invocations | ✅ |
| GET | `/mcp/invocations` | member | tool_invocations |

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
| GET | `/workflows` | member | workflows | — |
| POST | `/workflows` | Owner/Admin/Operator | workflows | ✅ |
| GET | `/workflows/{id}` | member | workflows | — |
| PATCH | `/workflows/{id}` | Owner/Admin | workflows | — |
| POST | `/workflows/{id}/validate` | Owner/Admin | workflow_versions | — |
| POST | `/workflows/{id}/publish` | Owner/Admin | workflow_versions | — |
| POST | `/workflows/{id}/run` | Operator/Admin | workflow_runs | ✅ |
| GET | `/workflows/{id}/runs` | member | workflow_runs | ✅ (ditambahkan) |
| POST | `/workflow-runs/{id}/cancel` | Operator/Admin | workflow_runs | — |
| GET | `/workflow-runs/{id}` | member | workflow_runs | — |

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
| GET | `/vault/secrets` | Owner/Admin | secret_references (masked) |
| POST | `/vault/secrets/{id}/rotate` | Owner/Admin | secret_references | ✅ |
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

- Berlaku untuk: `POST /workspaces`, `POST /tasks`, `POST /tasks/{id}/run`, `POST /tasks/{id}/retry`, `POST /accounts/connect`, `POST /accounts/{id}/reconnect`, `POST /mcp/tools/{toolId}/invoke`, `POST /workflows/{id}/run`, `POST /restore`.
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