# FINAL SYSTEM ARCHITECTURE — Muse Creative Lab

Arsitektur final hasil review. Baseline: **modular monolith** (ADR-001) + worker process terpisah. Tidak ada microservices sampai ada bukti kebutuhan. Seluruh keputusan merujuk pada ADR-001..ADR-011.

---

## 1. Prinsip desain (diprogram ulang dari dokumen)

> **Account bukan Agent. Room bukan Process. Orchestrator adalah Control Plane. MCP adalah Tool Access Layer. Provider adalah Adapter.**

1. Semua durable state di PostgreSQL; Redis hanya coordination/cache/stream.
2. Tenant isolation di setiap lapisan: repository menerima `workspaceID`, RLS opsional defense-in-depth.
3. Domain, application, adapter, transport dipisah; handler tipis.
4. Provider behavior terisolasi di balik `ProviderAdapter`; mock wajib untuk tes.
5. MCP deny-by-default; discovery ≠ grant.
6. Semua background work durable, idempotent, cancellable, timeout-bound; transactional outbox.
7. Secret hanya di vault; tidak di DB/JSON/log/frontend.

---

## 2. Diagram konteks

```mermaid
flowchart LR
  subgraph Users["Human Users"]
    OWNER[Owner / Admin / Operator / Viewer]
  end
  subgraph System["Muse Creative Lab — Control Plane"]
    WEB[React Web App]
    API[Go API / Control Plane]
    WORKER[Go Worker Pool]
    MCPGW[MCP Gateway]
    ORCH[Orchestrator]
    VAULT[Secret Vault]
    PG[(PostgreSQL)]
    RD[(Redis)]
    OBJ[(Object Storage)]
    OTL[OpenTelemetry]
  end
  subgraph External["External"]
    MUSE[Muse / Supported Provider]
    MCP1[Approved MCP Servers]
    SMTP[Email / Webhook]
  end

  OWNER --> WEB
  WEB <-->|HTTPS + WebSocket| API
  API --> PG
  API --> RD
  API --> VAULT
  API --> OBJ
  API --> ORCH
  ORCH --> PG
  ORCH --> WORKER
  WORKER --> PG
  WORKER --> MCPGW
  WORKER -->|ProviderAdapter| MUSE
  MCPGW --> MCP1
  API --> SMTP
  API --> OTL
  WORKER --> OTL
  MCPGW --> OTL
```

---

## 3. Komponen dan tanggung jawab

| # | Komponen | Tanggung jawab | Boundary |
|---|---|---|---|
| 1 | Frontend Application | React SPA; render, interaksi, WS subscribe | Tidak ada business rule |
| 2 | Backend API / Transport HTTP | Handler, DTO, middleware, auth, tenant ctx | tipis; delegasi ke application |
| 3 | Authentication & Authorization | Login, session, MFA, RBAC, resource permission | module `auth` |
| 4 | Agent Registry | CRUD + immutable version agent | module `agents` |
| 5 | Agent Runtime | Eksekusi run: claim, build context, invoke adapter, stream | module `runtime` |
| 6 | Agent Orchestrator | Dispatch parallel/sequential/review/A2A; policy; approval | module `orchestration` |
| 7 | Account Manager | Provider connection lifecycle + health | module `accounts` |
| 8 | Provider Adapter | Interface + Muse/mock implementation | `providers/muse`, `providers/mock` |
| 9 | Session Manager | Isolasi sesi provider (deferred; ADR-011) | `providers/session` (opsional) |
| 10 | Task Queue | Durable queue via outbox/Redis Streams | `ports.Queue` |
| 11 | Worker Pool | Claim lease, jalankan run, heartbeat | `worker` |
| 12 | A2A Message Router | Routing/delegation antar-agent; hop/TTL/dedupe | `orchestration/a2a` |
| 13 | MCP Gateway | Registry server + tool, policy, invocation | `mcp/gateway` |
| 14 | Tool Broker | Eksekusi tool hasil authorization | bagian dari MCP Gateway |
| 15 | Workflow Engine | DAG validate + run | `workflows` |
| 16 | Secret Vault | Enkripsi + ref + rotation | `secrets` |
| 17 | Realtime Gateway | WebSocket + subscription authorization | `transport/ws` |
| 18 | Event Bus | Transactional outbox + redis stream delivery | `outbox` (ADR-010) |
| 19 | Monitoring Service | Log/metrics/trace (OTel) + redaction | `observability` |

---

## 4. Layering backend (modular monolith)

```
transport/http   →  application (usecase)  →  domain  ←  ports
transport/ws                                   ↑
                                               adapters (postgres, redis, vault, muse, mock, mcp, storage)
```

- `domain`: entitas, value object, state machine, domain error.
- `application`: use case, orchestration, transaction boundary.
- `ports`: interface repository, queue, vault, provider, event publisher, audit.
- `adapters`: implementasi konkret.
- `transport`: HTTP handler + WS (tipis).

Aturan arah dependensi:
- `domain` tidak import lapisan lain.
- `application` import `domain` + `ports`.
- `adapters` import `ports` + `domain`.
- `transport` import `application`.

---

## 5. Struktur repositori final

```text
muse-creative-lab/
├── apps/
│   └── web/                         # React + Vite + Tailwind + shadcn/ui
│       ├── src/
│       │   ├── app/                 # router, providers, query client
│       │   ├── features/            # agents, accounts, rooms, mcp, gateway,
│       │   │                        #   workflows, monitoring, settings
│       │   ├── components/          # design system shared
│       │   ├── lib/                 # api client, ws client, utils
│       │   └── styles/
├── services/
│   ├── api/                         # entrypoint Go API
│   ├── worker/                      # entrypoint Go worker
│   └── migrations/                  # SQL migration (golang-migrate/Atlas)
├── internal/
│   ├── domain/                      # entities, value objects, state machines
│   │   ├── workspace/ accounts/ agents/ rooms/ tasks/ runs/
│   │   ├── workflow/ mcp/ secrets/ audit/ notifications/ usage/
│   ├── application/                 # use cases per module
│   ├── ports/                       # interface (repo, queue, vault, provider, publisher)
│   ├── adapters/
│   │   ├── postgres/ redis/ vault/ objectstorage/
│   │   ├── providers/ (muse/, mock/)
│   │   └── mcp/
│   ├── transport/
│   │   ├── http/ (handlers, dto, middleware)
│   │   └── ws/
│   └── observability/
├── packages/
│   └── api-client/                  # generated typed client (OpenAPI OR codegen)
├── deploy/
│   ├── docker/ (compose.yaml)
│   └── reverse-proxy/
├── docs/
│   ├── review-and-implementation/
│   └── (dokumen sumber)
└── .env.example
```

---

## 6. Sequence: submit task → stream → persist

```mermaid
sequenceDiagram
  actor U as User
  participant UI as React
  participant API as Go API
  participant DB as PostgreSQL
  participant OUT as Outbox/Redis
  participant W as Worker
  participant AD as ProviderAdapter
  participant P as Provider/Mock

  U->>UI: Submit task (mode/mention)
  UI->>API: POST /tasks (Idempotency-Key)
  API->>DB: Cek workspace/scope + persist task + run + outbox (tx)
  API-->>UI: 202 Accepted
  OUT->>W: Run event
  W->>DB: Claim lease (atomic)
  W->>AD: Execute(agentVersion, context, tools)
  AD->>P: Supported call (agent persona as system prompt)
  P-->>AD: stream
  AD-->>W: normalized events
  W->>DB: persist message/event/usage; emit outbox
  W-->>UI: WS run.progress / output.delta
  W->>DB: finalize (completed/failed), release lease
```

---

## 7. State machine final

### Agent
`draft → ready → idle ⇄ busy`; +`degraded`/`error` (health), `disabled` (admin), `archived` (terminal→restore).

### Task vs Run (terpisah)
- Task: `draft → queued → running → (waiting_approval | succeeded | failed | cancelled)`
- Run: `queued → validating → (running ⇄ streaming) → (succeeded | failed | cancelled)`; `failed → queued` (retry new attempt).

### Account
`pending_auth → connected ⇄ degraded → reconnect_required → disconnected → archived`.

### Workflow
`draft → published → paused → archived` (published immutable).

---

## 8. Scalability path

| Fase | Target | Aksi |
|---|---|---|
| MVP | 1 API, 1 worker, PG+Redis | baseline |
| Fase 2 | horizontal worker per provider/account | queue metrics + rate controls |
| Fase 3 | isolasi MCP execution pool + session runtime | hanya bila legal/perlu |
| Fase 4 | split notification/file/analytics | setelah profiling |

---

## 9. Keputusan arsitektur yang ditambahkan selama review

- **ADR-010** — Transactional outbox sebagai event backbone (bukan message broker terpisah). Alasan: konsistensi DB↔event, cukup untuk MVP, `run_events` append-only untuk replay.
- **ADR-011** — MVP memakai provider API adapter; browser/session isolation **ditangguhkan** hingga ada kebutuhan legal/teknis yang divalidasi terpisah.

---

## 10. Aturan non-fungsional (ditegaskan ulang)

- p95 CRUD < 500 ms; realtime event p95 < 2 s (di luar provider delay).
- At-least-once + idempotency untuk semua handler worker.
- TLS wajib; redaction semua jalur observasi.
- Tenant scope wajib di query; test cross-tenant negatif.