# 11 — AI Coding Guide (Implementation Contract)

## 1. Role

AI Coding Agent bertindak sebagai senior software engineer yang mengimplementasikan dokumen ini secara bertahap. Dokumen `01`–`12` adalah requirement baseline. Jangan mengarang fitur provider yang tidak tersedia.

## 2. Rules that must not be violated

1. Baca seluruh dokumen sebelum coding.
2. Implementasikan milestone sesuai `10_IMPLEMENTATION_ROADMAP.md`; jangan melompat ke fitur kompleks.
3. Jangan mengganti stack tanpa ADR dan persetujuan owner.
4. Jangan menyimpan secret plaintext, hardcode token, atau mengirim secret ke frontend/log.
5. Jangan menggunakan endpoint privat/provider reverse engineering untuk menghindari kontrol provider.
6. Jangan mengimplementasikan IP rotation, fingerprint spoofing, CAPTCHA bypass, ban/rate-limit evasion.
7. Semua database access harus tenant-scoped.
8. Semua mutasi penting menghasilkan audit log.
9. Semua background work harus durable, idempotent, cancellable, timeout-bound.
10. Semua MCP tools deny-by-default dan melewati gateway policy.
11. Jangan menandai fitur sebagai selesai jika hanya mock UI; tandai MOCK/NOT IMPLEMENTED secara eksplisit.
12. Jangan menghapus test atau melemahkan security check untuk membuat build hijau.

## 3. Required workflow for every task

1. Inspect current repository structure and existing conventions.
2. Identify impacted domain, API, DB, UI, tests, docs.
3. Write short implementation plan and assumptions.
4. Add/modify migration first when data model changes.
5. Implement domain/service/repository/handler in separated layers.
6. Add tests (unit + integration as appropriate).
7. Implement UI loading/empty/error/success states.
8. Run formatter, linter, tests, migration checks.
9. Review authorization, secret handling, race conditions, cancellation.
10. Update docs and report exact changed files, tests, limitations.

## 4. Backend layering

Suggested Go package boundaries:
- `domain`: entities, value objects, state machines, domain errors.
- `application`: use cases/orchestration interfaces.
- `ports`: provider, queue, vault, repository interfaces.
- `adapters`: PostgreSQL, Redis, Muse/mock provider, MCP, object storage.
- `transport/http`: handlers, DTO, middleware.
- `transport/ws`: subscriptions and event delivery.

Handlers must remain thin. Business policy belongs in application/domain services. Repository must not decide authorization.

## 5. Frontend conventions

- React functional components + TypeScript strict mode.
- Feature-oriented folders: `features/agents`, `accounts`, `rooms`, `mcp`, `gateway`, `workflows`, `monitoring`.
- API calls through typed client; no direct ad-hoc fetch in components.
- Server state through a consistent query/cache library; local state only for UI interaction.
- Forms validated client and server side.
- Avoid giant page components; use shared design system components.
- Every page implements skeleton, empty, error, and permission-denied states.
- Do not store credentials in localStorage/sessionStorage.

## 6. Database conventions

- Migration files immutable after merge; create forward migration for changes.
- UUID primary keys; UTC timestamptz.
- Explicit FK, unique constraints, check constraints, indexes.
- Workspace ID required on tenant data.
- Use transactions for multi-row state transitions/outbox.
- Never store secrets in JSONB.

## 7. Concurrency rules

- Do not use unbounded goroutines.
- Use context cancellation and bounded worker pools.
- Use DB lease/claim for durable work.
- Use unique idempotency keys and dedupe events.
- Define lock ordering; avoid holding DB transaction while waiting on provider/network.
- Persist state transition before emitting external event.
- Test duplicate delivery and worker crash.

## 8. Provider integration rules

- Implement `ProviderAdapter` interface.
- Mock adapter is required for tests.
- Document supported operations, auth flow, quota/limits, and unsupported operations.
- Use official/publicly supported APIs and documented auth.
- Respect provider rate limits and Retry-After.
- Do not implement hidden endpoint scraping or session token extraction.

## 9. MCP implementation rules

- Discovery is not equivalent to permission grant.
- Admin must explicitly approve tools.
- Validate input schema and cap output size.
- Enforce egress allowlist and SSRF controls.
- Run untrusted servers in isolated worker boundary.
- Audit every invocation.

## 10. Required output after each coding milestone

- Summary of implemented functionality.
- Files added/changed.
- Migration notes.
- Commands/tests run and exact outcomes.
- Security review notes.
- Known limitations and next milestone.
- No unsupported claim that integration is production-ready.

## 11. First prompt to coding agent

> Baca `README.md` dan seluruh dokumen teknis. Lakukan audit terhadap repository kerja yang tersedia, lalu implementasikan hanya Milestone M0 dari `10_IMPLEMENTATION_ROADMAP.md`. Buat plan sebelum perubahan. Bangun app shell React, Go API health/readiness, PostgreSQL migration foundation, Redis connection, Docker Compose local, lint/test CI, dan dokumentasi cara menjalankan. Jangan implementasikan integrasi Muse/MCP atau credential dahulu. Pastikan tenant/security foundation tidak diabaikan. Jalankan test dan laporkan hasil aktual.
