# 02 — System Architecture

## 1. Architectural style

Gunakan **modular monolith** untuk control plane pada MVP, ditambah worker process terpisah. Hindari microservices sejak hari pertama. Domain boundary harus jelas agar komponen tertentu dapat dipisah ketika kebutuhan skala terbukti.

- Frontend SPA: React + TypeScript.
- API/control plane: Go HTTP service.
- Worker: Go worker pool untuk task/workflow dispatch.
- Durable state: PostgreSQL.
- Ephemeral coordination/cache: Redis.
- Object storage: S3-compatible (opsional MVP; MinIO lokal).
- Realtime: WebSocket dari API, event internal melalui Redis Streams atau PostgreSQL outbox.
- Provider adapters: interface internal dengan implementasi Muse adapter dan mock adapter.
- MCP gateway: modul terisolasi dengan allowlist/egress controls.

## 2. Context diagram

```mermaid
flowchart LR
  U[Owner / Operator] --> UI[React Web App]
  UI <-->|HTTPS + WebSocket| API[Go API / Control Plane]
  API --> PG[(PostgreSQL)]
  API --> R[(Redis)]
  API --> V[Secret Vault]
  API --> OBJ[(Object Storage)]
  API --> ORCH[Orchestrator]
  ORCH --> Q[Durable Task Queue]
  Q --> W[Worker Pool]
  W --> PA[Provider Adapter]
  W --> MCP[MCP Gateway]
  PA --> M[Muse / Supported Provider]
  MCP --> EXT[Approved MCP Servers]
  API --> OBS[Telemetry / Logs]
  W --> OBS
```

## 3. Logical modules

### 3.1 Identity & Workspace
- Authentication, session, MFA-ready, RBAC, workspace membership.
- Tenant context wajib dipasang pada request dan transaction.
- Semua repository method menerima `workspaceID`; jangan membuat query global tanpa alasan eksplisit.

### 3.2 Account Registry
- Menyimpan provider, display label, external identity metadata, connection state, health status.
- Secret reference saja; secret value berada di vault.
- Account adapter bertanggung jawab atas supported auth lifecycle dan health check.

### 3.3 Agent Registry
- Agent config dan version.
- Persona/instruction, skills, model/provider selection, allowed accounts, tools, concurrency.
- Publish agent version secara immutable; run menyimpan `agent_version_id`.

### 3.4 Room & Messaging
- Membership, messages, threads, attachments.
- Room message menjadi input orchestrator hanya setelah policy validation.
- Chat history tidak otomatis seluruhnya masuk prompt; gunakan context builder dengan token budget dan ACL.

### 3.5 Task & Orchestration
- Task lifecycle, run lifecycle, steps, attempts, approvals.
- Queue menggunakan durable DB outbox/Redis Streams; jangan mengandalkan in-memory goroutine sebagai satu-satunya sumber state.
- Worker claim menggunakan lease/visibility timeout dan heartbeat.

### 3.6 MCP Gateway
- Registry server dan discovered tool catalog.
- Tool permission diset pada workspace, agent, dan workflow.
- Tool invocation dieksekusi melalui sandbox/egress-controlled worker.
- MCP server remote dianggap untrusted; validasi endpoint, DNS/IP, redirect, TLS, schema, output size.

### 3.7 Provider Adapter

Interface konseptual:

```go
type ProviderAdapter interface {
  ProviderKey() string
  Capabilities(ctx context.Context) (Capabilities, error)
  Connect(ctx context.Context, input ConnectInput) (ConnectionMetadata, SecretMaterial, error)
  HealthCheck(ctx context.Context, account Account) (HealthResult, error)
  Execute(ctx context.Context, req ExecuteRequest) (ExecutionStream, error)
  Cancel(ctx context.Context, executionID string) error
  Disconnect(ctx context.Context, account Account) error
}
```

Adapter harus menggunakan metode resmi/diizinkan provider. Jika tidak ada API resmi atau integrasi yang diperbolehkan, tandai sebagai unsupported/manual interaction; jangan mengandalkan endpoint privat atau scraping yang melanggar ketentuan.

## 4. Runtime topology

```mermaid
flowchart TB
  subgraph Browser[User Browser]
    FE[React UI]
  end
  subgraph App[Docker Compose / Single Host]
    API[api]
    WORKER[worker]
    MCPGW[mcp-gateway module]
    REDIS[(redis)]
    PG[(postgres)]
    OBJ[(minio optional)]
    OTEL[otel collector]
  end
  subgraph External[External Systems]
    MUSE[Muse supported integration]
    MCP1[Approved MCP endpoint]
    SMTP[Notification provider]
  end
  FE --> API
  API --> PG
  API --> REDIS
  API --> OBJ
  API --> OTEL
  REDIS --> WORKER
  WORKER --> PG
  WORKER --> MCPGW
  WORKER --> MUSE
  MCPGW --> MCP1
  API --> SMTP
  WORKER --> OTEL
```

## 5. Core execution sequence

```mermaid
sequenceDiagram
  actor User
  participant UI
  participant API
  participant DB as PostgreSQL
  participant Q as Queue/Outbox
  participant Worker
  participant Adapter
  participant Provider
  User->>UI: Submit task in room
  UI->>API: POST /tasks (Idempotency-Key)
  API->>DB: Validate scope, persist task + run + outbox
  API-->>UI: 202 Accepted (task/run IDs)
  Q->>Worker: Deliver run event
  Worker->>DB: Claim run lease
  Worker->>Adapter: Execute request
  Adapter->>Provider: Supported provider call
  Provider-->>Adapter: Stream/result
  Adapter-->>Worker: Normalized events
  Worker->>DB: Persist messages, step status, usage
  Worker-->>UI: Event via API WebSocket
  Worker->>DB: Mark run completed/failed
```

## 6. State machines

### Account
`pending_auth → connected → degraded → reconnect_required → disconnected → archived`

Allowed transitions must be explicit. `connected` requires successful health check; do not infer from presence of a token.

### Agent
`draft → ready → idle ↔ busy`; health failure may move to `degraded` or `error`; admin can `disabled`; archived is terminal except restore.

### Task
`draft → queued → running → (waiting_approval | succeeded | failed | cancelled)`; failed may be retried into a new run or attempt. Task state and run state are separate.

### Workflow
`draft → published → paused → archived`. A published version is immutable; edits create a new draft version.

## 7. Concurrency and reliability

- Workspace-level and agent-level concurrency limit.
- Account-level concurrency limit to avoid concurrent session conflicts.
- Worker claim via atomic lease; lease renew every configured interval.
- At-least-once queue delivery; every handler idempotent.
- Retry only transient errors; exponential backoff with jitter and max attempts.
- Respect provider Retry-After and documented quotas; do not rotate accounts to evade enforcement.
- Cancellation uses context cancellation and persisted cancellation request.
- Dead-letter state for exhausted attempts; operator can inspect and replay safely.
- Use transactional outbox for DB-to-queue event consistency.

## 8. Data flow and context policy

1. Resolve room/task ACL.
2. Load agent immutable version.
3. Load only permitted room context and file references.
4. Apply prompt template and token/context budget.
5. Resolve approved account/provider.
6. Resolve tool allowlist and approval policy.
7. Execute with trace ID and persist incremental events.
8. Redact secrets before logs/events/UI.

## 9. Scalability path

- MVP: one API, one worker, Postgres, Redis.
- Phase 2: horizontal workers partitioned by provider/account; add queue metrics and rate controls.
- Phase 3: isolate MCP execution pool and browser/session runtime if legitimately required.
- Phase 4: split notification, file processing, and analytics only after profiling.

## 10. Architecture constraints

- Do not place provider-specific parsing in handlers or UI.
- Do not let agents call arbitrary URLs or shell commands.
- No secret in DB JSON, event payload, frontend state, logs, or analytics.
- Every entity table is workspace-scoped except global immutable reference tables.
- Avoid storing full prompts/responses indefinitely by default; configure retention.
- Never expose raw provider session internals to other agents.
