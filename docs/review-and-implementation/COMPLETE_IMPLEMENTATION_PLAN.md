# COMPLETE IMPLEMENTATION PLAN — Muse Creative Lab

Roadmap lengkap M0–M7, epic, user story, task breakdown (dengan Task ID), dependency, acceptance criteria, dan exit criteria. Task diurutkan kecil dan dapat diverifikasi AI Coding Agent.

Konvensi Task ID: `M<milestone>-<seq>`. Priority: P0/P1/P2.

---

## Ringkasan milestone

| Milestone | Scope | Exit outcome |
|---|---|---|
| M0 | Foundation: repo, CI/CD, Docker, DB, auth | login + create workspace + shell dashboard |
| M1 | Workspace, RBAC, Agent Registry, Account Registry, Vault | buat agent + bind mock account tanpa secret leakage |
| M2 | Room, Chat, Task, Queue, Worker, Realtime | submit task; mock stream; restart worker tak hilangkan run |
| M3 | Multi-agent orchestration, A2A, parallel, review, approval | 4 agent mock kolaborasi traceable |
| M4 | MCP Gateway, Tool Registry, Policy Engine | agent hanya panggil tool yang diizinkan |
| M5 | Muse Provider Adapter, session isolation, account health | supported path works + documented limitations |
| M6 | Workflow, automation, logs, monitoring, usage | operator create/publish/run/inspect/cancel/retry |
| M7 | Security hardening, performance, backup, production readiness | production checklist complete |

---

## M0 — Foundation

**Objective:** pondasi monorepo + autentikasi + database.
**Dependencies:** tidak ada.

Epic: "Bootstrap platform dan identity foundation".

User stories:
- Sebagai developer, saya dapat menjalankan stack secara lokal satu perintah (docker compose).
- Sebagai user, saya dapat register/login dan membuat workspace pertama.

Technical tasks:

| Task ID | Nama | Deskripsi | Priority | Dependency | Output | Files |
|---|---|---|---|---|---|---|
| M0-01 | Monorepo bootstrap | Inisialisasi struktur apps/web, services/api, services/worker, internal, packages, deploy, docs | P0 | — | Struktur direktori + README run | `*` |
| M0-02 | CI/CD dasar | Lint/format/test pipeline (Go + React) | P0 | M0-01 | `.github/workflows/ci.yml` | CI |
| M0-03 | Docker Compose | postgres, redis, api, worker, web, (minio opsional) | P0 | M0-02 | `deploy/docker/compose.yaml` | deploy |
| M0-04 | Migration foundation | golang-migrate + migrasi `0001–0005` (ext, users, workspaces, members, secret_references) | P0 | M0-01 | migrasi runnable | services/migrations |
| M0-05 | Auth (register/login) | Argon2id, JWT access+refresh, session | P0 | M0-04 | endpoint auth | internal/auth |
| M0-06 | RBAC foundation | middleware tenant ctx + role check + audit | P0 | M0-05 | middleware | internal/auth |
| M0-07 | React app shell | Tailwind + shadcn/ui + sidebar + design tokens | P0 | M0-01 | shell render | apps/web |
| M0-08 | Login page + workspace create UI | flow onboarding | P0 | M0-05/M0-07 | UI login + create ws | apps/web |
| M0-09 | Audit foundation | audit_logs writer + middleware mutasi | P0 | M0-06 | audit events | internal/audit |

DB migrations: `0001`–`0005` + partial `0032` (outbox) dapat ditunda ke M2.
API: `/auth/*`, `/me`, `/workspaces`, `/workspaces/{id}`, `/workspaces/{id}/members`.
Frontend: login page, app shell, workspace create, dashboard placeholder.
Tests: unit (auth hash, RBAC), integration (migration + create workspace), E2E (login → workspace).

**Acceptance criteria (M0):**
- User dapat register/login/logout.
- User dapat membuat workspace pertama.
- Dashboard shell tampil dengan sidebar navigation.
- CI hijau; `docker compose up` menjalankan stack.
- Tidak ada secret hardcoded; `.env.example` placeholder.

**Exit criteria:** Semua AC + P0 defect 0 + migrasi tervalidasi di DB kosong.

---

## M1 — Core registry

**Objective:** account registry + agent registry + vault + dashboard.
**Dependencies:** M0.

Epic: "Kelola akun dan agent dengan secret yang aman".

User stories:
- Sebagai admin, saya dapat menambah akun Muse (mock) dan melihat health.
- Sebagai admin, saya dapat membuat/version/publish agent.
- Sebagai viewer, saya melihat dashboard KPI & status.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M1-01 | Migrasi `0006–0011` (accounts, agents, agent_versions, skills, bindings) | P0 | M0-04 | migrasi |
| M1-02 | Vault abstraction + `local-envelope` adapter | P0 | M1-01 | interfaces + adapter |
| M1-03 | Account registry service (CRUD + health + secret ref) | P0 | M1-02 | application/accounts |
| M1-04 | Mock provider adapter | P0 | M1-03 | adapters/providers/mock |
| M1-05 | Agent registry + immutable version + publish | P0 | M1-01 | application/agents |
| M1-06 | Account↔Agent binding service | P0 | M1-03/M1-05 | application/accounts binding |
| M1-07 | Dashboard summary/presence endpoint | P1 | M1-05 | aplikasi dashboard |
| M1-08 | UI: account wizard + health | P0 | M1-03 | apps/web features/accounts |
| M1-09 | UI: agent CRUD wizard (identity→persona→account→tools) | P0 | M1-05 | apps/web features/agents |
| M1-10 | UI: dashboard KPI + agent presence | P0 | M1-07 | apps/web features/dashboard |

DB: `0006`–`0011`.
API: `/accounts/*`, `/agents/*`, `/agents/{id}/versions`, `/dashboard/*`.
Frontend: Multi-Account page, Agent Management page, Dashboard.

**Acceptance criteria (M1):**
- Agent dibuat + versioned + published; perubahan menghasilkan versi baru.
- Akun mock terhubung; secret hanya `secret_references` (tidak pernah ke UI).
- Dashboard menampilkan KPI + presence (data backend, bukan mock).
- Binding account primary/fallback deterministik.

**Exit criteria:** AC + cross-tenant test (QA-001/002) + secret leak test (QA-015) pass.

---

## M2 — Rooms, tasks, queue, workers, realtime

**Objective:** kolaborasi room + eksekusi task durable + realtime.
**Dependencies:** M1.

Epic: "Ruang kolaborasi dan eksekusi durable".

User stories:
- Sebagai operator, saya membuat room dan menambahkan agent.
- Sebagai operator, saya submit task dan melihat streaming hasil.
- Sebagai engineer, restart worker tidak menghilangkan run.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M2-01 | Migrasi `0012–0016`,`0017–0022` (rooms, messages, tasks, runs, events) | P0 | M1-01 | migrasi |
| M2-02 | Outbox publisher + consumer (`outbox_events`) | P0 | M2-01 | adapters/outbox |
| M2-03 | Task/Run state machine (domain) | P0 | M2-01 | domain/tasks |
| M2-04 | Worker pool + lease claim/renew/recovery | P0 | M2-02/M2-03 | worker |
| M2-05 | Room + message service + mention resolver | P0 | M2-01 | application/rooms |
| M2-06 | WebSocket gateway + ticket (`/ws/ticket`) | P0 | M2-02 | transport/ws |
| M2-07 | UI: room list/create + chat + composer | P0 | M2-05 | features/rooms |
| M2-08 | UI: task create + run progress streaming | P0 | M2-06 | features/rooms chat |
| M2-09 | Cancel + retry + lease recovery UI state | P1 | M2-04 | features/rooms |

DB: `0012`–`0022`.
API: `/rooms/*`, `/messages`, `/tasks/*`, `/runs/*`, `/ws`.
Frontend: Agent Room (chat/tasks), streaming indicator.

**Acceptance criteria (M2):**
- Submit task → mock agent stream → hasil tersimpan & tampil.
- Restart worker: run dipulihkan tanpa duplicate side effect (QA-005/006).
- WebSocket reconnect tanpa duplicate UI item (QA-020).
- Mention resolusi tervalidasi (bukan string mentah).

**Exit criteria:** AC + concurrency test dispatch duplicate + recovery pass.

---

## M3 — Multi-agent orchestration, A2A, approval

**Objective:** kolaborasi multi-agent + human-in-the-loop.
**Dependencies:** M2.

Epic: "Multi-agent orchestration".

User stories:
- Sebagai operator, saya dispatch task ke beberapa agent (parallel/review/A2A).
- Sebagai operator, saya approve/reject tindakan sensitif.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M3-01 | Migrasi `0023` approvals (polymorphic) | P0 | M2-01 | migrasi |
| M3-02 | Orchestrator: parallel/sequential/review dispatch | P0 | M2-03 | application/orchestration |
| M3-03 | A2A router: envelope + hop/TTL/dedupe/loop | P0 | M3-02 | application/orchestration/a2a |
| M3-04 | Context builder (ACL + budget + summary) | P0 | M2-05 | application/runtime |
| M3-05 | Approval center service | P0 | M3-01 | application/approvals |
| M3-06 | Execution tracer (run_events) | P0 | M2-04 | application/runtime |
| M3-07 | UI: execution mode selector + A2A display | P0 | M3-02 | features/rooms |
| M3-08 | UI: approval center + approval cards | P0 | M3-05 | features/approvals |

DB: `0023`.
API: `/approvals/*`, mode field di `POST /tasks`, `/runs/{id}/approve`.
Frontend: execution mode, distinct A2A visual, Approval Center.

**Acceptance criteria (M3):**
- 4 agent mock berkolaborasi traceable child runs (Scenario 5).
- A2A melawan hop/TTL/loop (QA-011/012).
- Approval pending → decide → execution mengikuti keputusan (Scenario 9).

**Exit criteria:** AC + Scenario 5/9 E2E hijau.

---

## M4 — MCP Gateway

**Objective:** tool access layer + policy.
**Dependencies:** M3.

Epic: "Integrasi MCP dengan policy".

User stories:
- Sebagai admin, saya register server + discover tools + allowlist.
- Sebagai viewer, agent hanya panggil tool yang diizinkan.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M4-01 | Migrasi `0018` (mcp servers/tools/bindings/invocations) + `0024` (probe fields, agent_id nullable) | P0 | M3-01 | migrasi | ✅ Selesai (0018 di EP-05; 0024 di lanjutan MCP) |
| M4-02 | MCP client + discovery (streamable_http saja) | P0 | M4-01 | adapters/mcpclient | ✅ Selesai |
| M4-03 | Tool policy engine (deny-by-default + limits) | P0 | M4-01 | application/tool_gateway.go | ✅ Selesai (EP-05 + hardening lanjutan) |
| M4-04 | Egress/SSRF validator | P0 | M4-02 | application/tool_gateway.go + adapters/mcpclient | ✅ Selesai |
| M4-05 | Tool broker (execute + redact + audit) | P0 | M4-03/M4-04 | application/tool_gateway.go | ✅ Selesai |
| M4-06 | UI: MCP server wizard + tool allowlist + policies | P0 | M4-02 | pages/Mcp*.tsx | ✅ Selesai |
| M4-07 | UI: invocation logs | P1 | M4-05 | pages/Mcp.tsx | ✅ Selesai |

DB: `0018` + `0024`.
API: `/mcp/*` (kontrak di FINAL_API_SPECIFICATION.md seksi 2.9).
Frontend: MCP Tools page (servers/tools/invocations/policies).

**Acceptance criteria (M4):**
- Discovery tidak otomatis grant (tool `enabled=false` default).
- Agent hanya panggil tool allowlist (QA-008).
- SSRF/rebinding diblokir (QA-009).
- Invocation tercatat + output diredaksi.

**Exit criteria:** AC + security test MCP pass. ✅ Terpenuhi untuk jalur streamable_http (unit + integrasi BE dan E2E MCP hijau). Transport `sse`/`stdio` dan discovery resources/prompts di luar exit criteria ini karena tidak dijalankan klien.

---

## M5 — Muse provider adapter

**Objective:** integrasi Muse via jalur resmi, session isolation, account health.
**Dependencies:** M4 (boundary siap), tapi dapat paralel feasibility.

Epic: "Integrasi provider Muse (feasibility gate)".

User stories:
- Sebagai admin, saya hubungkan akun Muse via jalur resmi dan lihat health.
- Sebagai admin, saya memahami batasan integrasi yang didukung.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M5-01 | Feasibility: konfirmasi auth method + provider terms | P0 | M4 | dokumen integrasi |
| M5-02 | MuseProviderAdapter (behind interface) | P0 | M5-01 | adapters/providers/muse |
| M5-03 | Health check + reconnect yang didukung | P0 | M5-02 | application/accounts |
| M5-04 | Account binding + concurrency safe | P0 | M5-03 | application/accounts |
| M5-05 | UI: connect flow official + status | P0 | M5-02 | features/accounts |

DB: reuse `muse_accounts` (+ `quota_snapshot`).
API: `/accounts/connect` (official), `/accounts/{id}/health-check`.
Frontend: Multi-Account connect flow.

**Acceptance criteria (M5):**
- Jalur koneksi resmi bekerja dengan test account.
- Batasan didokumentasikan (operasi unsupported = `unsupported`).
- Tidak ada endpoint privat / teknik evasi.

**Exit criteria:** AC + compliance review; bila provider tidak mendukung → milestone ditutup dengan dokumentasi keterbatasan (bukan dipaksa jadi).

---

## M6 — Workflow, logs, monitoring, usage

**Objective:** automatisasi + observability + usage.
**Dependencies:** M3/M4.

Epic: "Workflow dan operations".

User stories:
- Sebagai operator, saya create/publish/run/inspect/cancel/retry workflow.
- Sebagai viewer, saya lihat logs, metrics, usage.

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M6-01 | Migrasi `0017–0021` workflow + `0028–0031` observability | P0 | M4 | migrasi |
| M6-02 | Workflow DAG validator + versioning | P0 | M6-01 | application/workflows |
| M6-03 | Workflow engine (node types + run) | P0 | M6-02 | application/workflows/engine |
| M6-04 | Logs & monitoring endpoints | P0 | M6-01 | application/observability |
| M6-05 | Usage aggregation + notifications | P1 | M6-01 | application/usage |
| M6-06 | UI: workflow builder (step-based) + run history | P0 | M6-03 | features/workflows |
| M6-07 | UI: logs & monitor page | P0 | M6-04 | features/monitoring |
| M6-08 | Backup/restore + retention | P1 | M6-01 | application/backup |

DB: `0017–0021`, `0028–0031`.
API: `/workflows/*`, `/workflow-runs/*`, `/logs`, `/usage/*`, `/backup/*`, `/notifications/*`.
Frontend: Workflow page, Logs & Monitor.

**Acceptance criteria (M6):**
- Workflow DAG invalid ditolak saat publish (QA-018).
- Operator create/publish/run/inspect/cancel/retry.
- Logs/trace dapat dibuka dengan redaction.

**Exit criteria:** AC + retry from failed node + workflow run history.

---

## M7 — Hardening & production readiness

**Objective:** keamanan, performa, backup, production.
**Dependencies:** semua sebelumnya.

Epic: "Hardening, scale, release".

Technical tasks:

| Task ID | Nama | Priority | Dependency | Output |
|---|---|---|---|---|
| M7-01 | Security review + penetration test | P0 | M6 | laporan |
| M7-02 | Load/perf test (L1–L5) + tuning | P0 | M6 | laporan kapasitas |
| M7-03 | Worker horizontal scale + queue tuning | P0 | M7-02 | konfigurasi |
| M7-04 | Backup recovery drill | P0 | M6-08 | runbook terverifikasi |
| M7-05 | Accessibility + visual regression | P1 | M6 | laporan |
| M7-06 | Deployment automation + observability dashboards | P0 | M6 | deploy + dashboard |
| M7-07 | Production readiness checklist sign-off | P0 | M7-01..06 | checklist |

DB: partisi tabel append-heavy saat volume terukur.
API: tidak ada endpoint baru; review contract.
Frontend: accessibility fix.

**Acceptance criteria (M7):**
- Security checklist pass (SECURITY_REVIEW §7).
- Backup restore tested (QA-017).
- Kapasitas terukur dengan angka nyata (bukan klaim).

**Exit criteria:** production readiness checklist complete + P0/P1 closed + release gates hijau.

---

## Definisi of Done (global)

- AC terpenuhi; schema migration disertakan.
- Unit/integration/E2E sesuai risiko dijalankan & hasil nyata.
- Tenant scoping + authorization diuji.
- Log/metric/trace tanpa secret.
- UI loading/empty/error/success state ada.
- Dokumentasi + runbook diperbarui.
- No unresolved P0/P1; code reviewed.

## Milestone gate

Jangan lanjut ke milestone berikut bila: AC belum terpenuhi, P0 ada, migrasi belum tervalidasi, security test kritis gagal, regression gagal, dokumentasi belum diperbarui.