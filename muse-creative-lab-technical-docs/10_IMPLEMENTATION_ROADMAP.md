# 10 — Implementation Roadmap & Backlog

## 1. Delivery strategy

Build vertical slices: tiap milestone menghasilkan alur end-to-end yang dapat dijalankan. Jangan membangun seluruh UI dahulu lalu backend belakangan. Gunakan mock provider agar domain dan orchestration dapat diuji tanpa ketergantungan layanan eksternal.

## 2. Milestones

### M0 — Foundation
- Monorepo, lint/format/test CI.
- React app shell + Go API.
- PostgreSQL migrations + Redis.
- Auth, workspace, RBAC, audit foundation.
- Docker Compose local.
**Exit:** user dapat login, membuat workspace, dan melihat shell dashboard.

### M1 — Core registry
- Account registry + mock provider adapter.
- Agent CRUD + immutable versions.
- Secret vault abstraction.
- Dashboard KPI + status.
**Exit:** agent dapat dibuat dan di-bind ke mock account tanpa secret leakage.

### M2 — Rooms & tasks
- Room CRUD/membership.
- Messages and chat UI.
- Task/run state machine.
- Durable outbox/worker lease.
- WebSocket event streaming.
**Exit:** user submit task; mock agent stream result; restart worker tidak menghilangkan run.

### M3 — Multi-agent orchestration
- Parallel, sequential review, A2A relay.
- Mention routing, hop/TTL, dedupe.
- Context builder and shared room summary.
- Approval center.
**Exit:** empat agent mock berkolaborasi dalam satu room dengan traceable child runs.

### M4 — MCP Gateway ✅ (jalur streamable_http)
- MCP server registry/discovery. ✅
- Tool allowlist, binding, invocation logs. ✅
- Egress/SSRF policy, timeout, output cap. ✅
- Human approval for sensitive tools. ✅
**Exit:** agent hanya dapat memanggil tool yang secara eksplisit diizinkan. ✅ Terpenuhi untuk transport streamable_http/http; transport `sse`/`stdio` dan discovery resources/prompts tidak dijalankan klien.

### M5 — Muse integration
- Confirm supported integration/auth method and provider terms.
- Implement provider adapter behind interface.
- Health check, reconnect, usage where available.
- Account binding and safe concurrency.
**Exit:** supported connection path works with test account and documented limitations.

### M6 — Workflow & operations
- Workflow editor/list, DAG validation, run history.
- Logs/monitor, usage, notifications.
- Backup/restore, retention.
**Exit:** operator can create, publish, run, inspect, cancel, and retry workflow.

### M7 — Hardening & scale
- Security review, penetration test, load test.
- Worker horizontal scale, queue tuning.
- Backup recovery drill, deployment automation.
- Accessibility and visual regression.
**Exit:** production readiness checklist complete.

## 3. Prioritized backlog

### P0 — Must have
- Workspace isolation/RBAC.
- Agent CRUD/versioning.
- Account registry and secret abstraction.
- Room/chat/task/run.
- Durable queue/outbox and worker recovery.
- Realtime events.
- Audit log and secret redaction.
- MCP allowlist/security baseline before enabling tools.

### P1 — Should have
- Parallel/review/A2A orchestration.
- Workflow engine.
- Approval center.
- Usage and health dashboard.
- Backup/restore.
- Notifications.

### P2 — Could have
- Advanced visual workflow canvas.
- Knowledge base/RAG.
- Advanced provider routing.
- Desktop wrapper / native isolated session runtime.
- Team-level templates and marketplace.

## 4. Suggested sprint sequencing

- Sprint 1: M0 foundation + design tokens + app shell.
- Sprint 2: auth/workspace/agent registry.
- Sprint 3: mock account + agent version + dashboard.
- Sprint 4: room/chat/task/worker.
- Sprint 5: realtime + task recovery + QA.
- Sprint 6: multi-agent orchestration and approval.
- Sprint 7: MCP gateway security baseline.
- Sprint 8: Muse adapter feasibility and integration.
- Sprint 9: workflow, monitoring, backup.
- Sprint 10: hardening, performance, release.

Sprint duration must be adjusted based on team size and provider access; these are sequencing suggestions, not delivery guarantees.

## 5. Definition of Done

- Requirement and acceptance criteria met.
- API schema and migration included.
- Unit/integration/E2E tests appropriate to risk.
- Authorization and tenant scoping tested.
- Logs/metrics/traces added without secrets.
- Loading/empty/error/success UI implemented.
- Documentation and runbook updated.
- Code reviewed; no unresolved P0/P1 defect.
