# 10 — Implementation Roadmap & Backlog

## 1. Delivery strategy

Build vertical slices: tiap milestone menghasilkan alur end-to-end yang dapat dijalankan. Jangan membangun seluruh UI dahulu lalu backend belakangan. Gunakan mock provider agar domain dan orchestration dapat diuji tanpa ketergantungan layanan eksternal.

## 2. Milestones

> **Status per 18 Desember 2026:** M0–M6 pada dasarnya selesai untuk cakupan yang benar-benar
> dibangun; M7 hardening selesai tanpa RBAC (single-user); mobile/responsif selesai.
> M8-A dan M8-B selesai 18 Desember 2026; M8-C selesai 19 Desember 2026; M8-D masih direncanakan.
> Detail batasan dan permukaan yang belum utuh ada di `docs/PROJECT_CONTEXT.md`.

### M0 — Foundation ✅ (pada dasarnya selesai)
- Monorepo, lint/format/test CI.
- React app shell + Go API.
- PostgreSQL migrations + Redis.
- Auth, workspace, audit foundation. (RBAC tidak berlaku: single account, single user.)
- Docker Compose local.
**Exit:** user dapat login, membuat workspace, dan melihat shell dashboard. ✅ Terpenuhi untuk scope single-user/single-workspace UX saat ini.

### M1 — Core registry ✅ (pada dasarnya selesai)
- Account registry + mock provider adapter.
- Agent CRUD + immutable versions.
- Secret vault abstraction.
- Dashboard KPI + status.
**Exit:** agent dapat dibuat dan di-bind ke account tanpa secret leakage. ✅ Terpenuhi.

### M2 — Rooms & tasks ✅ (pada dasarnya selesai)
- Room CRUD/membership.
- Messages and chat UI.
- Task/run state machine.
- Durable outbox/worker lease.
- WebSocket event streaming.
**Exit:** user submit task; agent menghasilkan result; restart worker tidak menghilangkan run. ✅ Terpenuhi pada backend durable; UI tasks/runs khusus dan pemakaian WS streaming di halaman belum lengkap. Worker berjalan in-process, bukan proses terpisah.

### M3 — Multi-agent orchestration ✅ (pada dasarnya selesai)
- Parallel, sequential review, A2A relay.
- Mention routing, hop/TTL, dedupe.
- Context builder and shared room summary.
- Approval center.
**Exit:** agent berkolaborasi dalam satu room dengan traceable child runs. ✅ Terpenuhi untuk mention/`@team`, parallel, sequential review, relay A2A, dan approval di room; approval center terpusat belum ada.

### M4 — MCP Gateway ✅ (jalur streamable_http)
- MCP server registry/discovery. ✅
- Tool allowlist, binding, invocation logs. ✅
- Egress/SSRF policy, timeout, output cap. ✅
- Human approval for sensitive tools. ✅
**Exit:** agent hanya dapat memanggil tool yang secara eksplisit diizinkan. ✅ Terpenuhi untuk transport streamable_http/http; transport `sse`/`stdio` dan discovery resources/prompts tidak dijalankan klien.

### M5 — Muse integration ✅ (jalur non-CVM yang dibangun)
- Integration/auth method yang dipilih: cookie login web + jalur gateway internal (OD-01). ✅
- Provider adapter behind interface. ✅
- Health check, reconnect, usage/quota best-effort. ✅
- Account binding, failover, safe concurrency, deteksi CVM. ✅
**Exit:** connection path works with documented limitations. ✅ Terpenuhi untuk akun non-CVM; protokol internal dapat berubah dan akun CVM diarahkan ke web resmi.

### M6 — Workflow & operations ✅ (pada dasarnya selesai)
- Workflow editor/list, DAG validation, run history. ✅ Step berurutan dengan `depends_on`
  tervalidasi DAG (topological order), publish gate, eksekusi sebagai task/run yang ada,
  status per step, cancel, retry dari step gagal (step sukses dibawa). Editor berupa form
  step, bukan canvas visual (P2).
- Logs/monitor, usage, notifications. ✅ Analytics dari data DB nyata; notifikasi in-app dari
  event nyata (approval, run/workflow terminal, sesi akun, backup) + badge unread; fondasi
  Web Push (subscription) — pengiriman menunggu kunci VAPID.
- Backup/restore, retention. ✅ Ekspor terenkripsi AES-256-GCM + Argon2id, impor merge-upsert
  tanpa menghapus; secret vault tidak diekspor. Retensi notifikasi terbaca dapat dipurge.
**Exit:** operator can create, publish, run, inspect, cancel, and retry workflow. ✅ Terpenuhi
dan terverifikasi (test integrasi + e2e).

### M7 — Hardening & scale ✅ (selesai 18 Desember 2026, tanpa RBAC)
Keputusan pemilik: single account, single user — RBAC/manajemen member
tidak dibangun dan bukan blocker.
- Fail-fast `APP_ENV`/secret/master key (placeholder/dev ditolak di luar
  local/test, mock ditolak di production), dokumentasi env wajib.
- Rate limit login/register/refresh/webhook/GitHub per IP + per
  akun/endpoint, 429 + `Retry-After`.
- Deploy produksi `deploy/docker/compose.prod.yaml`: Caddy TLS otomatis
  (atau sertifikat sendiri), hanya Caddy membuka 80/443, header
  keamanan, cookie refresh HttpOnly/Secure/SameSite di belakang proxy.
  Panduan: `docs/DEPLOY_PRODUCTION.md`. Terverifikasi konsistensi
  konfigurasi; Docker/domain/TLS nyata belum teruji di VM dev.
- Backup DR v2: knowledge/rooms/runs/audit/workflows + pengaturan +
  draft-vs-live, secret tetap tidak diekspor, restore drill ke workspace
  kosong teruji, backup terjadwal + retensi.
- Idempotency: delivery webhook/GitHub dan submit run manual dobel tidak
  membuat run dobel.
- Node MCP/adapter menghormati policy binding tool agent pemiliknya
  (unbound/disabled ditolak, approval + limit binding ditegakkan).
- Draft-vs-live workflow: edit published tidak mengubah definisi live
  sampai publish ulang; run berjalan tidak berubah.
- Keamanan akun tunggal: logout server-side, rotasi refresh + reuse
  detection, ganti password mencabut sesi lain, MFA TOTP + recovery
  code, reset password CLI operator.
- Security/load test dasar: `scripts/security-load-test.mjs`, laporan
  `docs/qa/security-load-test-m7-2026-12-18.md` (bukan penetration test
  penuh; worker horizontal scale dan accessibility/visual regression
  menyeluruh di luar lingkup M7 ini).
**Exit:** production readiness checklist complete untuk single-user
self-host, dengan batas verifikasi Docker/TLS nyata di atas.

### M8 — Adopsi REA 1–4 🚧 (A+B selesai 18 Desember 2026, C selesai 19 Desember 2026, D direncanakan)
Plan lengkap: `docs/PLAN_ADOPSI_REA_1_4.md`. Keputusan pemilik 18 Des 2026:
empat fitur adopsi dari aplikasi sumber REA ini perlu dibangun, berurutan:
- M8-A ✅ Pencarian isi percakapan + ekspor Markdown (room/task/workflow), migrasi 0035.
- M8-B ✅ Health-check akun berkala + cooldown/failover tengah run, migrasi 0036, ADR-010.
- M8-C ✅ Proxy/egress per akun fail-closed (HTTP CONNECT/SOCKS5, tanpa pool; kredensial di vault, Uji Egress IP keluar nyata, env proxy tidak lagi berlaku untuk trafik akun).
- M8-D Profil browser persisten + login manusia (screencast), menggantikan
  tempel cookie sebagai jalur utama; eksekusi tetap jalur Noise yang ada,
  cookie lama eksperimental di belakang flag. Diawali spike kelayakan.
**Exit:** per fase sesuai exit criteria slice di plan; tidak ada fase yang
dinyatakan selesai tanpa test + dokumen status diperbarui.

## 3. Prioritized backlog

### P0 — Must have
- Workspace isolation. (RBAC tidak berlaku: single account, single user.)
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
