# 04 — API & Realtime Events

## 1. API conventions

Base path `/api/v1`. HTTPS wajib di luar local development. JSON request/response. UUID untuk resource ID. Timestamp RFC3339 UTC. Pagination cursor-based untuk messages/logs/events dan page-based untuk daftar kecil.

Header umum:
- `Authorization: Bearer <access-token>`
- `X-Workspace-ID: <uuid>`
- `Idempotency-Key: <opaque-key>` untuk operasi create/run yang dapat diulang
- `X-Request-ID` optional dari client; server menghasilkan jika tidak ada

Response error:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request tidak valid",
    "details": [{"field":"name","reason":"required"}],
    "request_id": "uuid"
  }
}
```

Jangan pernah memasukkan token, cookie, raw secret, stack trace, atau isi prompt sensitif pada error response.

## 2. Endpoint katalog

### Workspace & identity
- `GET /me`
- `GET /workspaces`
- `POST /workspaces`
- `GET /workspaces/{workspaceId}`
- `PATCH /workspaces/{workspaceId}`
- `GET /workspaces/{workspaceId}/members`
- `POST /workspaces/{workspaceId}/members`
- `PATCH /workspaces/{workspaceId}/members/{userId}`
- `DELETE /workspaces/{workspaceId}/members/{userId}`

### Dashboard
- `GET /dashboard/summary?from=&to=`
- `GET /dashboard/agent-presence`
- `GET /dashboard/recent-activity`
- `GET /dashboard/health`

### Accounts
- `GET /accounts`
- `POST /accounts/connect` (menghasilkan authorization flow resmi)
- `GET /accounts/{id}`
- `POST /accounts/{id}/health-check`
- `POST /accounts/{id}/reconnect`
- `POST /accounts/{id}/disable`
- `POST /accounts/{id}/disconnect`
- `GET /accounts/{id}/usage`
- `GET /accounts/{id}/bindings`

### Agents
- `GET /agents`, `POST /agents`
- `GET /agents/{id}`, `PATCH /agents/{id}`, `DELETE /agents/{id}` (soft archive)
- `POST /agents/{id}/clone`
- `GET /agents/{id}/versions`
- `POST /agents/{id}/versions`
- `POST /agents/{id}/publish`
- `POST /agents/{id}/test` (sandbox/dry-run)
- `POST /agents/{id}/heartbeat` (service identity only)
- `GET /agents/{id}/tasks`, `/logs`, `/metrics`
- `PUT /agents/{id}/accounts`
- `PUT /agents/{id}/skills`
- `PUT /agents/{id}/tools`

### Rooms & messages
- `GET /rooms`, `POST /rooms`
- `GET /rooms/{id}`, `PATCH /rooms/{id}`, `DELETE /rooms/{id}`
- `PUT /rooms/{id}/members`
- `GET /rooms/{id}/messages?cursor=&limit=`
- `POST /rooms/{id}/messages`
- `POST /rooms/{id}/messages/{messageId}/reply`
- `GET /rooms/{id}/activity`

### Tasks & runs
- `GET /tasks`, `POST /tasks`
- `GET /tasks/{id}`, `PATCH /tasks/{id}`
- `POST /tasks/{id}/run`
- `POST /tasks/{id}/cancel`
- `POST /tasks/{id}/retry` (creates a new run)
- `GET /tasks/{id}/runs`
- `GET /runs/{runId}`, `GET /runs/{runId}/events`
- `POST /runs/{runId}/cancel`
- `POST /runs/{runId}/approve` (approval id and decision)

### MCP
- `GET /mcp/servers`, `POST /mcp/servers`
- `GET /mcp/servers/{id}`, `PATCH /mcp/servers/{id}`, `DELETE /mcp/servers/{id}` (arsip)
- `POST /mcp/servers/{id}/probe`
- `POST /mcp/servers/{id}/discover`, `POST /mcp/servers/{id}/discover/apply`
- `PUT /mcp/servers/{id}/secret`
- `GET /mcp/servers/{id}/tools`, `POST /mcp/servers/{id}/tools` (manual)
- `PATCH /mcp/tools/{toolId}`
- `POST /mcp/servers/{id}/tools/{toolId}/test` (sandbox; high/critical butuh confirm)
- `GET /mcp/tools/{toolId}/bindings`
- `GET /mcp/invocations`

Eksekusi tool hanya lewat Policy Gateway saat run agent memohon tool; tidak ada endpoint invoke HTTP langsung. Kontrak field lengkap ada di `FINAL_API_SPECIFICATION.md` seksi 2.9.

### Gateway / workflow
- `GET /gateway/health`
- `GET /gateway/routes`
- `GET /gateway/metrics`
- `GET /workflows`, `POST /workflows`
- `GET /workflows/{id}`, `PATCH /workflows/{id}`
- `POST /workflows/{id}/validate`
- `POST /workflows/{id}/publish`
- `POST /workflows/{id}/run`
- `POST /workflow-runs/{id}/cancel`
- `GET /workflow-runs/{id}`

### Logs, usage, settings
- `GET /logs`, `GET /audit-logs`, `GET /notifications`
- `PATCH /notifications/{id}/read`
- `GET /usage/summary`, `GET /usage/records`
- `GET /settings`, `PATCH /settings`
- `POST /backup/export`, `POST /backup/restore/validate`, `POST /backup/restore`

## 3. WebSocket

Endpoint `/api/v1/ws`. Client authenticates during handshake or short-lived ticket exchange; do not place long-lived token in URL query. Subscribe only to authorized workspace/resource channels.

Event envelope:

```json
{
  "id": "uuid",
  "type": "run.event.created",
  "workspace_id": "uuid",
  "resource": {"type":"run","id":"uuid"},
  "sequence": 17,
  "occurred_at": "2026-12-07T06:00:00Z",
  "correlation_id": "uuid",
  "data": {"status":"running","message":"Agent mulai bekerja"}
}
```

Event types:
- `agent.status.changed`, `agent.heartbeat`
- `account.connection.changed`, `account.health.changed`, `account.usage.updated`
- `room.message.created`, `room.member.changed`
- `task.created`, `task.status.changed`
- `run.started`, `run.progress`, `run.output.delta`, `run.completed`, `run.failed`, `run.cancelled`
- `approval.requested`, `approval.decided`
- `mcp.server.health.changed`, `mcp.invocation.completed`
- `workflow.run.status.changed`, `notification.created`

## 4. Idempotency & delivery

- `POST /tasks`, `/run`, `/workflow-runs` harus menerima Idempotency-Key.
- Simpan key, workspace, request hash, response reference, expiry.
- Jika key sama + payload sama, kembalikan resource existing; jika payload berbeda, 409.
- WebSocket event dapat dikirim ulang; client deduplicate berdasarkan `id`/`sequence`.
- Client harus bisa reconnect dan meminta events setelah cursor terakhir.

## 5. HTTP status

`200` read/update, `201` create, `202` accepted asynchronous operation, `204` delete/no body, `400` malformed, `401` unauthenticated, `403` forbidden, `404` absent/out-of-scope, `409` conflict/idempotency, `422` validation/policy failure, `429` internal throttling, `500` unexpected, `503` dependency unavailable.

## 6. API security rules

- Validate request size, schema, content type, and workspace membership.
- Use allowlisted sort/filter fields; never interpolate SQL identifiers.
- Rate limit auth, connect, run, tool invocation, export endpoints.
- CORS allowlist exact UI origins.
- CSRF protection if cookie-based auth.
- WebSocket authorization on every subscription.
- Redact secrets in request/response logs.
