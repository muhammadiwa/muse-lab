# Project Context — Muse Creative Lab

> Dokumen ini adalah base knowledge proyek hasil analisa menyeluruh kode dan seluruh dokumen per 9 Desember 2026.
> Status analisa didasarkan pada **working tree**, bukan hanya commit terakhir.
> Working tree saat analisa **belum bersih**: 25 file termodifikasi dan adapter Muse nyata
> (`internal/adapters/providers/muse/`) masih untracked. Commit HEAD saat analisa: `2d37cb8`.
> Semua status dibedakan tegas antara **TERIMPLEMENTASI** (ada di kode) dan **RENCANA** (ada di dokumen, belum di kode).

## 1. Aplikasi ini apa

Muse Creative Lab adalah **control plane untuk mengelola tim AI agent berbasis akun Muse** dalam satu dashboard.

Dari satu panel, pengguna dapat:

- Menghubungkan akun Muse miliknya sendiri yang terotorisasi.
- Membuat agent/persona dengan instruksi, provider, model, batas konkurensi, dan kebijakan tool.
- Mengikat agent ke akun provider sebagai primary atau fallback.
- Membentuk Agent Room untuk kolaborasi antar-agent.
- Memberi task, menjalankan workflow, dan memantau run secara realtime.
- Menghubungkan MCP server melalui gateway dengan allowlist.
- Memantau activity, audit, usage, dan kesehatan koneksi.

Produk ini terinspirasi oleh pola UI "AI Agent Team Tableau" dan hasil reverse engineering statis repositori
referensi `sam666-byte/multi-agent-account-manager-refork-id-vpn` (aplikasi Rust/library `protocol_muse.rs`).

Batasan produk yang eksplisit dan wajib dipertahankan:

- Tidak membuat atau menjual akun layanan pihak ketiga.
- Tidak mengotomasi pembuatan akun massal.
- Tidak mengakali autentikasi, rate-limit, ban, CAPTCHA, atau fingerprint check provider.
- Tidak menjalankan kode arbitrer dari prompt agent di host.
- Proxy dan IP rotation tidak dipakai sebagai cara menghindari enforcement provider (ADR-007).
- Scope berjalan saat ini: **single-user, single-workspace** (PRD §2). Tabel role Owner/Admin/Operator/Viewer
  dipertahankan sebagai referensi arsitektur masa depan, bukan fitur aktif.

## 2. Status pengembangan saat ini

Status resmi di root `README.md`: **Stage 2 — M0 (Foundation) dalam pengembangan**.

Kondisi nyata di kode per analisa ini:

| Area | Status nyata |
|---|---|
| M0 Foundation (auth, workspace, migrasi, CI, Docker, app shell) | Selesai di kode, termasuk redesign UI auth dan QA Playwright 8/8 |
| M1 Core registry (account, agent, vault, dashboard) | Selesai di kode, backend + frontend + E2E |
| Adapter Muse nyata (Connect + HealthCheck + quota) | Ada di working tree, **belum ter-commit** |
| Execute chat Muse nyata via Noise WebSocket | Belum ada. `Execute` dan `Cancel` mengembalikan error eksplisit |
| M2 Rooms, tasks, queue, worker, realtime | Belum dimulai di kode |
| M3 Orchestration multi-agent, A2A, approval | Belum dimulai di kode |
| M4 MCP Gateway | Terimplementasi parsial di kode: katalog server/tool, probe, discovery, secret vault per server, test sandbox, bindings, invocation logs, Policy Gateway (transport client hanya streamable_http/http) |
| M5 Muse integration penuh | Sebagian: lifecycle akun nyata jalan, chat execution belum |
| M6 Workflow, logs/monitor UI, usage, backup | Belum di kode (audit dasar sudah ada sejak M0/M1) |
| M7 Hardening dan production readiness | Belum |

Ukuran kode saat analisa: backend Go ±4.958 baris, frontend TS/TSX ±2.478 baris, 37 file dokumen Markdown.

Fokus commit terakhir adalah konversi UI Dashboard, Accounts, dan Agents secara faithful dari desain Stitch
di `docs/qa/stitch/`, ditambah lifecycle akun lengkap sinkron frontend-backend dan refresh token rotation.

## 3. Stack dan arsitektur

### Stack aktual

| Layer | Teknologi |
|---|---|
| Frontend | React 18.3 + TypeScript 5.6 strict + Vite 5.4 + Tailwind CSS 3.4 + React Router 7.18 + lucide-react |
| E2E frontend | Playwright (3 spec: auth, accounts, m1) |
| Backend | Go 1.23, modular monolith, `go-chi/chi/v5` |
| Database | PostgreSQL via `jackc/pgx/v5` pool, migrasi SQL embedded jalan otomatis saat API boot |
| Auth backend | Argon2 password hasher, HMAC token manager (access 15 menit, refresh 168 jam, rotasi) |
| Secret vault | Envelope encryption, ciphertext + wrapped key di PostgreSQL, KEK dari file di luar DB |
| Redis | Dideklarasikan di `.env.example` dan compose, **belum dipakai kode Go** (rencana M2) |
| Deploy lokal | Docker Compose (`deploy/docker/compose.yaml`): postgres 16, redis 7, api (multi-stage, non-root) |
| CI | GitHub Actions: gofmt check + `go vet` + `go test`, frontend `npm ci` + build |

UI library disebut shadcn/ui di dokumen, tetapi aktual memakai komponen kustom di `apps/web/src/components/ui.tsx`.
Tidak ada dependensi shadcn di `package.json`.

### Arsitektur backend (clean architecture)

```text
apps/web (React SPA)
  -> HTTP REST /api/v1 (+ rencana WebSocket)
internal/transport/http   controllers + DTO + middleware (auth, CORS, request id, logger, recoverer)
  -> internal/application use cases (auth, workspace, account, agent, dashboard) + audit service
    -> internal/ports     interface repository, provider, vault, token manager
      -> internal/adapters/postgres        implementasi pgx
      -> internal/adapters/security        Argon2 + HMAC token
      -> internal/adapters/vault           envelope encryption
      -> internal/adapters/providers/mock  provider deterministik untuk M0-M4
      -> internal/adapters/providers/muse  provider Muse nyata (sebagian)
internal/domain           entitas + error domain, tanpa dependensi framework
services/api/main.go      composition root: config -> pool -> migrasi -> wiring semua use case -> HTTP server
services/migrations       SQL 0001-0012, embedded via embed.go
```

Prinsip arsitektur yang menjadi undang-undang (ADR dan PRD):

1. **Account bukan Agent.** Akun adalah identitas koneksi provider. Agent adalah entitas kerja/persona.
   Keduanya dihubungkan lewat binding eksplisit primary/fallback.
2. **Room bukan Process.** Room adalah ruang kolaborasi. Eksekusi dilakukan task/run yang durable dan dapat dipulihkan.
3. **Orchestrator adalah control plane.** Semua dispatch, policy, approval, retry, dan audit melewati backend.
4. **Provider adalah adapter.** Interface `ports.ProviderAdapter`:
   `ProviderKey, Capabilities, Connect, HealthCheck, Execute, Cancel, Disconnect`.
   Domain tidak boleh tahu provider konkret.
5. **MCP deny-by-default.** Tool baru tidak otomatis bisa dipakai. Admin harus allowlist + scope + timeout.
6. **Secret tidak pernah plaintext.** Credential terenkripsi at-rest, tidak pernah dikembalikan ke frontend,
   tidak pernah masuk log. Frontend hanya menerima metadata termask (masked hint).
7. **Kemampuan adapter harus jujur.** `Capabilities` melaporkan apa adanya. Operasi yang tidak didukung
   mengembalikan error eksplisit, tidak dipalsukan.
8. **Semua resource tenant-scoped** memakai `workspace_id`. Mutasi sensitif menghasilkan audit event.

## 4. Struktur repo

```text
apps/web/
  src/pages/        Dashboard, Agents, AgentWizard, Accounts, Mcp, McpDetail, McpServerForm (nyata)
                    Login, Register (nyata), StaticPages (forgot/terms/privacy/oauth-info)
                    ComingSoon = placeholder jujur untuk modul yang belum dibangun
  src/components/   AppShell, AuthLayout, BrandLogo, ui.tsx
  src/lib/          api.ts (HTTP client + auto-refresh), auth.ts (token), session.tsx (workspace context)
  e2e/              auth.spec.ts, accounts.spec.ts, m1.spec.ts, helpers.ts
services/
  api/main.go       satu-satunya entrypoint backend saat ini
  migrations/       0001-0012 SQL + embed.go (worker BELUM ada, rencana M2)
internal/
  domain/           accounts.go, agents.go, domain.go (+ test)
  ports/            9 interface: user/workspace/account/agent/secret/audit/dashboard repo, auth, provider
  application/      auth, workspace, account, agent, dashboard use cases + audit service + context
  adapters/postgres 10 file: store, db pool, migrate, repository per domain, dashboard query
  adapters/security jwt.go + password.go (Argon2) + tests
  adapters/vault    envelope.go + test
  adapters/providers/mock/mock.go
  adapters/providers/muse/  muse.go nyata + muse_test.go (belum ter-commit)
  transport/http    router.go + controller/DTO per fitur + middleware + errors
  config/           config.go (env + .env loader + resolusi master key)
  observability/    log.go (slog)
deploy/docker/      compose.yaml, Dockerfile.api
docs/
  PROJECT_CONTEXT.md            dokumen ini
  qa/auth/QA_REPORT.md          QA redesign UI auth (8/8 passed, 7 Des 2026)
  qa/stitch/                    ekspor desain Stitch HTML/PNG: dashboard, accounts, agents, wizard
  review-and-implementation/    19 dokumen audit + spec final Stage 1
muse-creative-lab-technical-docs/
                                16 dokumen baseline sumber kebenaran awal (01-12 + research report)
.github/workflows/ci.yml        backend + frontend jobs
```

## 5. Fitur per modul: spec vs kode

| Modul | Backend | Frontend | Status |
|---|---|---|---|
| Auth (register, login, refresh rotation) | Ada: `/auth/register`, `/auth/login`, `/auth/refresh` | Login/Register nyata, auto-refresh otomatis di `lib/api.ts` | TERIMPLEMENTASI |
| Forgot password, OAuth Google/GitHub | Tidak ada endpoint | Halaman statis info; tombol OAuth sengaja tidak dipasang agar tidak ada kontrol mati | SEBAGIAN (statis) |
| Workspace | Ada: list, create, get. Tabel `workspace_members` ada, endpoint members belum | UX single-workspace via `session.tsx` + header `X-Workspace-ID` | TERIMPLEMENTASI (single-workspace) |
| Dashboard | Ada: `/dashboard/summary`, `/activity` (KPI hitungan, presence, akun, activity feed) | Dashboard nyata hasil konversi Stitch 01 | TERIMPLEMENTASI |
| Accounts (Muse) | Ada lengkap: connect, get, list, delete, health-check, reconnect, disable, disconnect, rotate, usage, bindings | Halaman Accounts nyata hasil konversi Stitch 02, lifecycle lengkap | TERIMPLEMENTASI |
| Mock provider | Ada penuh: Connect, HealthCheck, Execute streaming canned, Cancel | Dipakai hardcoded `provider_key: "mock"` di wizard agent | TERIMPLEMENTASI |
| Muse provider nyata | Connect/health/usage nyata via REST + RSC (lihat §7). Execute/Cancel = error not yet implemented | Belum bisa dipilih di UI wizard | SEBAGIAN (M5 parsial, belum ter-commit) |
| Agents + versions | Ada: CRUD dasar, create/list version immutable, publish, status | Agents + AgentWizard nyata (Stitch 03/03c) | TERIMPLEMENTASI |
| Account binding agent | Ada: `PUT /agents/{id}/accounts` primary/fallback + priority | Ada di halaman Agents dan wizard | TERIMPLEMENTASI |
| Persona | Field di `agent_versions` (`persona_name`, `system_instruction`) | Form wizard | TERIMPLEMENTASI (tanpa tabel persona terpisah, OD-09) |
| Skills per agent | Tabel `agent_skills` ada (migrasi 0011). Endpoint dan UI belum ada | Belum | SEBAGIAN (model data saja) |
| Secret vault envelope | Ada: encrypt/decrypt, ciphertext di DB, masked hint ke FE | Tidak pernah tampil secret | TERIMPLEMENTASI |
| Audit | Ada: tabel `audit_logs`, AuditService, feed `/activity` | Halaman `/audit` masih ComingSoon | SEBAGIAN |
| Rooms, messages, conversations | Belum ada tabel/endpoint | `/conversations` ComingSoon | RENCANA M2 |
| Tasks, runs, queue, worker, outbox | Belum ada. Tidak ada `services/worker`, tidak ada pemakaian Redis | Belum | RENCANA M2 |
| Realtime WebSocket streaming | Belum ada (tidak ada route WS, tidak ada ticket) | Belum | RENCANA M2 |
| Orchestration multi-agent, A2A relay, mention routing | Belum ada runtime. Hanya interface provider + mock Execute | Belum | RENCANA M3 |
| Approval center / human-in-the-loop | Belum ada (tabel dan endpoint direncanakan polymorphic) | Belum | RENCANA M3 |
| MCP Gateway | Ada: route katalog/probe/discovery/secret/test/bindings/invocations, MCP client Streamable HTTP, Policy Gateway dengan approval | Halaman MCP nyata (`/mcp`, `/mcp/new`, `/mcp/:id`) | TERIMPLEMENTASI PARSIAL |
| Muse Gateway / orchestrator UI | Belum | `/gateway` ComingSoon | RENCANA M2-M3 |
| Workflow dan automation | Belum ada | `/workflows` ComingSoon | RENCANA M6 |
| Logs & monitor UI, usage dashboard | Backend activity/usage dasar ada | `/analytics` ComingSoon | RENCANA M6 |
| Files / knowledge base | Belum ada. Object storage masih open decision (default: MinIO dev) | `/knowledge` ComingSoon | RENCANA M6 |
| Notifications | Belum ada. Rencana MVP: in-app only | Belum | RENCANA M6 |
| Settings | Workspace dasar via API | `/settings` ComingSoon | RENCANA bertahap |

Hal penting: halaman ComingSoon adalah placeholder yang jujur. Modul itu belum dibangun,
bukan modul rusak. Jangan klaim fitur M2-M6 sudah berfungsi sebelum kode dan test-nya ada.

## 6. Data model

### Terimplementasi (migrasi 0001-0012)

| Migrasi | Isi |
|---|---|
| 0001 | extensions |
| 0002 | users |
| 0003 | workspaces |
| 0004 | workspace_members |
| 0005 | secret_references |
| 0006 | audit_logs |
| 0007 | secret_envelope (ciphertext + wrapped key) |
| 0008 | muse_accounts |
| 0009 | agents |
| 0010 | agent_versions |
| 0011 | agent_skills |
| 0012 | agent_account_bindings |

Migrasi jalan otomatis saat API boot (`postgres.RunMigrations` dari `services/api/main.go`).

Catatan drift dokumen: `COMPLETE_IMPLEMENTATION_PLAN.md` menulis M0 = 0001-0005 dan M1 = 0006-0011,
sedangkan aktual M1 berakhir di 0012. Ikuti file migrasi sebagai kebenaran.

### Rencana (FINAL_DATABASE_DESIGN.md, belum di kode)

Kelompok tabel lanjutan: rooms + room_members + messages, tasks + task_runs + run_events,
approvals polymorphic, MCP (servers, tools, bindings, invocations), workflows (+ runs),
outbox events untuk durable queue, files, notifications, usage/observability pendukung.
Semua tabel baru wajib tenant-safe (`workspace_id` + constraint komposit) sesuai pola yang sudah ada.

## 7. API yang terimplementasi dan integrasi provider

### Route aktual (`internal/transport/http/router.go`, 29 route)

Publik: `GET /healthz`, `GET /readyz` (ping PostgreSQL),
`POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/refresh`.

Terproteksi (middleware auth Bearer + header `X-Workspace-ID`):

- `GET /me`
- `GET/POST /workspaces`, `GET /workspaces/{workspaceId}`
- Accounts: `GET /accounts`, `POST /accounts/connect`, `GET/DELETE /accounts/{accountId}`,
  `POST .../health-check`, `.../reconnect`, `.../disable`, `.../disconnect`, `.../rotate`,
  `GET .../usage`, `GET .../bindings`
- Agents: `GET/POST /agents`, `GET /agents/{agentId}`,
  `POST/GET /agents/{agentId}/versions`, `POST /agents/{agentId}/publish`,
  `PUT /agents/{agentId}/accounts`
- `GET /dashboard/summary`, `GET /activity`

Error contract frontend-backend: `{ "error": { "code": "...", "message": "..." } }` dibaca sebagai `ApiError`.
Spec API final yang lebih luas (rooms, tasks, MCP, approvals, files, workflow-runs, ws ticket)
ada di `FINAL_API_SPECIFICATION.md` dan **belum** diimplementasikan.

### Provider mock (`internal/adapters/providers/mock/mock.go`)

Deterministik untuk M0-M4. Connect menghitung hash credential, HealthCheck selalu sehat dengan kuota
contoh 42%, Execute men-stream balasan canned per kata:
`[Persona] Saya menerima tugas: <prompt>`, Cancel dan Disconnect no-op sukses.
Capabilities jujur: stream=true, cancel=true, health=true, konkurensi hint = 4.

### Provider Muse nyata (`internal/adapters/providers/muse/muse.go`, belum ter-commit)

Sudah jalan:

- `Connect`: validasi cookie user ke `POST https://muse.ai/api/auth/check`. Status 401/403 atau
  `ok=false` ditolak sebagai unauthenticated. Identitas (email/handle) diambil dari response,
  atau fallback scraping halaman `/` dan React Server Action profile.
- `HealthCheck`: auth check yang sama, lalu quota best-effort dari RSC `fetchSubscriptionAction`
  (action ID default hardcoded, bisa di-discovery ulang dari bundle JS `/_next/static/*.js`).
  Hasil parse: persen terpakai + teks kuota. Gagal parse tidak menggagalkan health check.
- `Disconnect`: no-op sukses (akun lokal dinonaktifkan di layer application/repository).

Belum jalan (error eksplisit, Capabilities melaporkan false):

- `Execute`: `"muse: chat execution via Noise WS not yet implemented"`.
- `Cancel`: `"muse: cancel not yet implemented"`.

Rencana Execute sesuai `MUSE_INTEGRATION_FEASIBILITY.md` (OD-01 RESOLVED): cookie login web
`muse.ai` tidak punya API publik/OAuth. Backend harus menjadi protocol client:

1. `POST /api/hatch/vm/wake`, `POST /api/hatch/lease-vm`, `POST /api/hatch/token`
   untuk mendapat `vmId`, `gatewayUrl`, `auth_token`, `notary_token`.
2. WebSocket `wss://hatch.metaaivm.com/v1/noise` + handshake `Noise_XX_25519_AESGCM_SHA256`
   (3 pesan, stateless transport mode setelahnya).
3. Protobuf framing manual: `ServiceRequest/ServiceFrame/AppRequest`, chunk 65489 byte
   dibungkus `NoiseFrame` lalu dienkripsi Noise. Multiplexing per `stream_id`.
4. RPC daemon: `/chat/subscribe` (`delta_stream`), `/chat/stream` (items: lampiran + teks),
   `/fs/write` untuk lampiran, sentinel `/approvals/{id}/decide`.
5. Event stream JSON lines: `delta.message_start`, `delta.text_append`, `delta.message_done`, `agent.status`.

Risiko yang wajib dilaporkan lewat Capabilities: protokol internal/undocumented, bisa berubah
sewaktu-waktu oleh provider. Konteks CVM (Confidential VM) butuh WebView, ditunda (OD-03 default b).

Catatan wiring: `main.go` membuat kedua adapter (muse + mock) dan memberikannya ke AccountUseCase.
Env `MUSE_ADAPTER_MODE` ada di `.env.example` tetapi **belum dibaca** `config.Load()`.

## 8. Flow kerja

### Flow terimplementasi

1. **Onboarding.** Register -> login -> workspace aktif dipilih (`session.tsx` menyimpan workspace id,
   dikirim sebagai `X-Workspace-ID`) -> hubungkan akun -> buat agent -> dashboard menampilkan KPI dan presence.
2. **Sesi frontend.** Setiap request membawa `Authorization: Bearer <access token>` + `X-Workspace-ID`.
   Respons 401 di luar endpoint auth memicu **satu** refresh bersamaan (single-flight):
   `POST /auth/refresh` menukar refresh token dengan pasangan access+refresh baru (rotasi),
   lalu request asli diulang sekali. Refresh gagal = token dibersihkan dan redirect ke `/login`.
3. **Connect akun.** Frontend mengirim `{ label, credential }` (cookie untuk Muse).
   Adapter memvalidasi credential ke provider. Credential dienkripsi envelope vault,
   ciphertext + wrapped key disimpan di PostgreSQL. Frontend hanya menerima metadata:
   label, display identity, status koneksi, masked hint, quota bila terparsasi. Audit event dicatat.
4. **Lifecycle akun.** Health-check mendekripsi credential secara transient lewat context
   (tidak pernah dilog), memanggil adapter, memperbarui status + quota terakhir.
   Reconnect/rotate memakai credential baru; disable/disconnect/delete mengubah status lokal.
5. **Agent.** Buat agent (slug, nama, deskripsi, role) -> buat version baru
   (persona name, system instruction, provider key, model key) -> publish version
   -> bind akun primary/fallback dengan priority via `PUT /agents/{id}/accounts`.
   Perubahan konfigurasi selalu menghasilkan version baru; run masa depan wajib menyimpan `agent_version_id`.
6. **Dashboard.** `GET /dashboard/summary` menghitung KPI dari DB (agent aktif/total,
   akun terhubung/sehat), presence agent (status, akun terikat), dan daftar akun.
   `GET /activity` adalah feed audit terbaru yang juga dipakai halaman Accounts untuk riwayat per akun.

### Flow yang direncanakan (belum di kode, M2-M5)

1. **Task durable (M2).** User mengirim task di room -> task + run + outbox tersimpan dulu di PostgreSQL
   (persist before dispatch) -> worker mengklaim dengan lease/visibility timeout + heartbeat ->
   context builder menyusun prompt dengan token budget dan marking untrusted untuk tool/file ->
   provider Execute stream -> setiap event disimpan sebagai run_event dan disiarkan via WebSocket ->
   settlement: done/failed/cancelled. Restart worker tidak boleh menghilangkan run (at-least-once + idempotency),
   handler wajib idempotent, dedupe per event.
2. **Multi-agent (M3).** Mode dispatch: parallel, sequential/review chain, A2A relay dengan hop limit,
   TTL, correlation id, dan anti-loop. Mention `@agent`/`@team` di-resolve ke target.
   Aksi sensitif berhenti di approval manusia (polymorphic: bisa menempel ke task, run, tool call, workflow).
3. **MCP (M4).** Agent meminta tool -> gateway memeriksa allowlist workspace/agent/workflow,
   scope, timeout, egress/SSRF policy (validasi URL, DNS, redirect, resolusi IP privat, rebinding) ->
   eksekusi di worker terkontrol -> output disanitasi dan dibatasi ukurannya -> invokasi diaudit.
4. **Workflow (M6).** DAG divalidasi saat publish (tidak boleh cycle, referensi agent/tool harus valid).
   Node: agent task, MCP tool, condition, delay, approval, transform, notify.
   Trigger manual/schedule/webhook internal. Run history menyimpan input/output per node.

## 9. Keamanan dan prinsip yang tidak boleh dilanggar

Sumber: `06_SECURITY_AND_PRIVACY.md`, `SECURITY_REVIEW.md`, `FINAL_SYSTEM_ARCHITECTURE.md` §10, ADR-002/006/007/009.

- Credential/secret/cookie hanya ciphertext di DB (envelope encryption). KEK dari
  `SECRET_MASTER_KEY_FILE` di luar DB; fallback env `SECRET_MASTER_KEY`; khusus `APP_ENV=local|test`
  ada fallback turunan dev (`muse-local-dev-only-kek`) di `config.MasterKey()` — jangan gunakan di production.
- Secret tidak pernah muncul di API response, log, browser storage, atau pesan error.
  Credential hanya hidup transient di context provider call (`ports.WithProviderCredential`).
- Semua query repository wajib menerima `workspace_id`. Test negatif cross-tenant adalah gate wajib.
- `AUTH_SECRET` minimal 32 karakter, wajib di luar local/test. Fallback dev lokal ada di `config.Load()`.
- MCP server remote dianggap untrusted: SSRF, DNS rebinding, redirect, dan output tool adalah trust boundary.
- Prompt injection via tool output dan file harus ditandai untrusted oleh context builder.
- Semua mutasi sensitif menghasilkan audit event. Observability wajib redaction credential/token/cookie/PII.
- Tidak ada mekanisme evasion: tidak ada bypass rate-limit/ban/CAPTCHA/fingerprint, tidak ada IP rotation.
- `MUSE_ADAPTER_MODE=mock` adalah mode aman default di `.env.example` untuk development tanpa akun nyata.

## 10. Testing dan CI

Backend (Go test):

- Unit: `internal/domain/domain_test.go`, `security/jwt_test.go`, `security/password_test.go`,
  `vault/envelope_test.go`, `providers/muse/muse_test.go`.
- Integrasi: `internal/application/accounts_integration_test.go` (butuh DB test `muse_lab_test`).

Frontend (Playwright E2E di `apps/web/e2e/`):

- `auth.spec.ts`: 8 test redesign auth, **8/8 passed** per `docs/qa/auth/QA_REPORT.md`
  (viewport desktop/mobile identik, tanpa overflow horizontal, login/register API nyata,
  toggle password, navigasi forgot/terms).
- `accounts.spec.ts`: lifecycle akun end-to-end.
- `m1.spec.ts`: alur M1.
- Catatan commit `aa08ea4`: stack E2E terisolasi memakai port 8081/5174 dan DB `muse_lab_test`
  agar tidak mengganggu stack dev 8080/5173.

CI (`.github/workflows/ci.yml`): backend job menjalankan cek `gofmt`, `go vet ./...`, `go test ./...`;
frontend job menjalankan `npm ci` dan `npm run build` di Node 22.
E2E Playwright **belum** menjadi job CI. Script `npm run lint` ada di `package.json` tetapi eslint
tidak terdaftar di devDependencies, jadi script itu saat ini tidak bisa dianggap gate yang berfungsi.

Strategi target ada di `COMPLETE_TEST_STRATEGY.md` (pyramid unit/integration/E2E/security/concurrency/perf
dan release gates). Skor testing pada review Stage 1 adalah 63/100, terendah di antara semua area;
dokumen strategi baru menaikkannya secara rencana, bukan otomatis secara bukti.

## 11. Menjalankan secara lokal

```text
# 1. Salin .env.example menjadi .env lalu sesuaikan (DATABASE_URL, AUTH_SECRET, SECRET_MASTER_KEY_FILE)
# 2. Infrastruktur: docker compose -f deploy/docker/compose.yaml up -d postgres redis
#    (atau `docker compose up postgres redis` dari dalam deploy/docker)
# 3. Backend: go run ./services/api        -> http://localhost:8080 (migrasi jalan otomatis saat boot)
#    Alternatif hot reload lokal: air (config .air.toml, file ini gitignored)
# 4. Frontend: npm --prefix apps/web run dev -> http://localhost:5173
# 5. Test: go test ./...  |  npm --prefix apps/web run build  |  npm --prefix apps/web run test:e2e
```

Env penting: `DATABASE_URL`, `REDIS_URL` (belum dipakai kode), `AUTH_SECRET` (>=32 karakter),
`AUTH_ISSUER`, TTL access/refresh, `SECRET_MASTER_KEY_FILE`, `MUSE_ADAPTER_MODE` (belum dibaca kode),
`VITE_API_BASE_URL` (default dev: `http://localhost:8080/api/v1`).

## 12. Keputusan penting

ADR di `12_ADR.md` (semua Accepted): 001 modular monolith + worker terpisah; 002 PostgreSQL sumber
kebenaran, Redis hanya koordinasi; 003 akun terpisah dari agent; 004 eksekusi task durable;
005 batas adapter provider; 006 MCP deny-by-default; 007 larangan evasion enforcement provider;
008 React + TypeScript + Tailwind; 009 abstraksi secret vault.

Open decisions (`OPEN_DECISIONS.md`):

- **OD-01 RESOLVED**: autentikasi Muse = cookie login web `muse.ai` -> protokol Hatch/Noise.
  Tidak ada API publik. Konsekuensi: M5 adalah implementasi nyata di backend Go, dengan risiko protokol berubah.
- **OD-02 RESOLVED**: envelope encryption, ciphertext di PostgreSQL, KEK di luar DB.
- OD-03 browser automation: default ditunda; hanya akun CVM yang suatu hari butuh WebView + security review terpisah.
- OD-04 object storage: default MinIO untuk dev, S3-compatible untuk production.
- OD-05 scope 8 modul pendukung: semua masuk roadmap bertahap, tidak dihapus.
- OD-06 retensi prompt/response: default 30 hari, configurable per workspace.
- OD-07 JSON Schema MCP: draft 2020-12.
- OD-08 workflow builder MVP: form/step editor; visual canvas P2.
- OD-09 persona: field di `agent_versions` untuk MVP (sudah diikuti kode).
- OD-10 notifikasi MVP: in-app only.
- OD-11 estimasi cost usage: provider-reported bila ada, estimate sebagai fallback.
- OD-12 Slack/Discord: tidak ada di MVP. OD-13 multi-region: out of scope.

Prinsip selama review Stage 1 yang dipertahankan di semua dokumen final:
Account bukan Agent. Room bukan Process. Orchestrator adalah Control Plane.
MCP adalah Tool Access Layer. Provider adalah Adapter. Setiap task recoverable,
setiap tool call terautorisasi, setiap secret terproteksi, setiap aksi teraudit.

## 13. Peta semua dokumen (37 file Markdown)

Metode analisa dokumen ini: heading seluruh 37 file dipetakan, isi dibaca penuh untuk dokumen kunci
(PRD, arsitektur, roadmap, ADR, final review, open decisions, feasibility Muse, implementation plan,
QA report, root README), dokumen final per area dibaca pada katalog dan temuannya.

### Sumber kebenaran baseline (`muse-creative-lab-technical-docs/`, 16 file)

- `README.md` + `INDEX.md`: indeks dan prinsip utama baseline v1.0.0 berbahasa Indonesia.
- `01_PRODUCT_REQUIREMENTS.md`: PRD lengkap 11 area fitur, journey A/B/C, acceptance, out of scope.
- `02_SYSTEM_ARCHITECTURE.md`: modular monolith, diagram konteks/topologi, state machine, lokal modul.
- `03_DATABASE_DESIGN.md`: desain DB awal (ditajamkan `FINAL_DATABASE_DESIGN.md`).
- `04_API_AND_EVENTS.md`: katalog API awal (ditajamkan `FINAL_API_SPECIFICATION.md`).
- `05_AGENT_ORCHESTRATION.md`: runtime lifecycle, mode parallel/review/A2A, mention routing, MCP, workflow.
- `06_SECURITY_AND_PRIVACY.md`: STRIDE, vault, SSRF, prompt injection, audit/privacy checklist.
- `07_DESIGN.md`: design system, tokens, shell, 10 spesifikasi layar.
- `Design.md`: **duplikat persis `07_DESIGN.md`** (temuan review, skor UI/UX turun karenanya).
- `08_OPERATIONS_AND_DEPLOYMENT.md`: environment, Docker Compose, observability, backup, runbook.
- `09_QA_TEST_PLAN.md`: strategi QA awal (ditajamkan `COMPLETE_TEST_STRATEGY.md`).
- `10_IMPLEMENTATION_ROADMAP.md`: milestone M0-M7, backlog P0/P1/P2, definition of done.
- `11_AI_CODING_GUIDE.md`: kontrak implementasi untuk AI coding agent (aturan yang tidak boleh dilanggar).
- `12_ADR.md`: ADR-001 sampai ADR-009.
- `REFERENCE_REPO_RESEARCH_REPORT.md`: audit statis repo referensi Rust (760 baris):
  arsitektur multi-agent, routing VPN/proxy dan kelemahannya, katalog fitur, rekomendasi aplikasi baru.
  Repo referensi memakai proxy/IP rotation; aplikasi ini secara sadar **menolak** mengadopsi bagian itu (ADR-007).

### Audit dan spec final Stage 1 (`docs/review-and-implementation/`, 19 file)

- `FINAL_REVIEW_SUMMARY.md`: kesiapan rata-rata 78/100 per area (orchestration 92, architecture 88,
  security 86, MCP 90; testing 63 terendah). Syarat lanjut Stage 2 dan daftar risiko teratas.
- `FINAL_SYSTEM_ARCHITECTURE.md`: prinsip desain final, sequence submit-stream-persist, state machine
  final, jalur skalabilitas, keputusan tambahan review.
- `FINAL_DATABASE_DESIGN.md`: skema final 666 baris (approval polymorphic, skill versioned,
  kolom outbox, egress policy, tenant-safe constraints, strategi migrasi, retensi).
- `FINAL_API_SPECIFICATION.md`: katalog endpoint final 12 kelompok, error contract, WebSocket ticket
  dan envelope, idempotency, aturan validasi per endpoint.
- `COMPLETE_IMPLEMENTATION_PLAN.md`: breakdown M0-M7 ber-Task ID (`M0-01` dst), dependensi, exit criteria.
- `COMPLETE_TEST_STRATEGY.md`: pyramid, coverage minimum per layer, security/concurrency/perf test, release gates.
- `AI_CODING_EXECUTION_PLAN.md`: urutan eksekusi dan sinyal berhenti (do not proceed) untuk coding agent.
- `MASTER_AUDIT_REPORT.md`: audit A1-A7 (requirement, arsitektur, DB, API, orchestration, MCP, STRIDE).
- `DOCUMENT_GAP_ANALYSIS.md`: gap utama, konflik antar dokumen, API tanpa consumer, rekomendasi perbaikan.
- `FEATURE_ADOPTION_ANALYSIS.md` (+ Part 2, Part 3): mekanisme repo referensi yang diadopsi F1-F25
  (model akun, room, mention routing, dispatch, context builder, auto-routing akun, streaming/approval,
  redaction, cookie capture, direct chat, error classification) dan yang sengaja ditolak F10.
- `REFERENCE_REVERSE_ENGINEERING_CONSOLIDATED.md`: tabel induk satu sumber kebenaran semua mekanisme
  teridentifikasi, konstanta awal adopsi, temuan keamanan untuk approval system.
- `MUSE_INTEGRATION_FEASIBILITY.md`: spec reverse engineering Hatch/Noise (ringkasan di §7 dokumen ini),
  peta port Rust -> Go, risiko dan batas compliance.
- `AGENT_RUNTIME_IMPLEMENTATION.md`: identitas agent, provider abstraction, lifecycle, concurrency +
  account affinity, retry/timeout/cancel, persistensi observability.
- `MCP_GATEWAY_IMPLEMENTATION.md`: komponen gateway, permission model, egress/SSRF, credential, audit invokasi.
- `SECURITY_REVIEW.md`: threat model STRIDE per aset, mitigasi risiko teratas, acceptance gates keamanan.
- `OPEN_DECISIONS.md`: OD-01 sampai OD-13 beserta default yang direkomendasikan (ringkasan di §12).
- `TRACEABILITY_MATRIX.md`: matriks requirement -> task -> test dan security requirement -> control -> test.

### Lainnya

- `README.md` (root): definisi produk, stack, struktur, cara jalan lokal, kontrak tenant/secret/audit/MCP.
- `docs/qa/auth/QA_REPORT.md`: bukti QA redesign UI auth 8/8 passed (matrix viewport dan file yang diubah).
- `docs/qa/stitch/`: sumber desain visual HTML/PNG (bukan Markdown) untuk konversi Dashboard/Accounts/Agents.
- `docs/PROJECT_CONTEXT.md`: dokumen ini.

## 14. Gap, drift dokumen, dan risiko saat ini

1. **Pekerjaan belum ter-commit.** Adapter Muse nyata (`internal/adapters/providers/muse/`) untracked dan
   25 file lain termodifikasi di working tree. Base knowledge ini membaca working tree.
   Commit pekerjaan ini sebelum menjalankannya di tempat lain.
2. **Chat Muse nyata belum ada.** `Execute`/`Cancel` adapter Muse masih error. Alur task end-to-end
   dengan provider nyata belum bisa terjadi; yang jalan hanya connect + health + usage.
3. **M2 adalah lompatan terbesar.** Rooms, messages, tasks, runs, outbox, worker, Redis, WebSocket,
   dan approval belum ada sama sekali di kode maupun migrasi. Seluruh §8 flow rencana bergantung pada ini.
4. **Ketegangan compliance terdokumentasi.** Baseline technical-docs melarang mengandalkan private endpoint,
   tetapi OD-01 RESOLVED memilih protokol Hatch internal hasil reverse engineering.
   Mitigasi yang disepakati: hanya untuk akun milik user sendiri, login normal, tidak ada evasion,
   keterbatasan dilaporkan eksplisit lewat Capabilities, dan risiko perubahan protokol diterima sadar.
5. **Drift kecil dokumen vs kode.** Penomoran migrasi di implementation plan (berakhir 0011) vs aktual 0012;
   `Design.md` duplikat `07_DESIGN.md`; README struktur menyebut `services/worker` seolah ada (aktual: rencana M2);
   `.env.example` menyebut `MUSE_ADAPTER_MODE` dan `REDIS_URL` yang belum dibaca/dipakai kode Go.
6. **Gate kualitas belum penuh.** E2E belum masuk CI, script lint frontend tidak berfungsi (eslint tidak terpasang),
   coverage terukur tidak tercatat. Skor kesiapan dokumen 78/100 bukan skor kode.
7. **Fallback dev di kode.** `AUTH_SECRET` dan KEK master key punya fallback khusus local/test di `config.go`.
   Aman untuk development lokal, berbahaya bila terbawa ke deployment non-local — validasi `APP_ENV` non-lokal
   sudah memaksa nilai eksplisit, pertahankan itu.
8. **Belum ada bukti load/security test.** Target non-fungsional PRD (p95 CRUD < 500 ms internal,
   realtime < 2 detik, 4 agent paralel awal, recovery setelah restart) masih target dokumen.

## 15. Konvensi kerja untuk pengembangan berikutnya

- Backend: ikuti layering yang ada. Domain murni -> ports (interface) -> application (use case + audit)
  -> adapters (postgres/security/vault/providers) -> transport/http (controller tipis + DTO per fitur).
  Jangan menambah handler raksasa; nama file mengikuti pola `*_controller.go`, `*_dto.go`, `*_repository.go`, `*_usecase.go`.
- Setiap repository method menerima workspace; setiap mutasi sensitif menulis audit; secret hanya lewat vault.
- Provider baru wajib lewat `ports.ProviderAdapter` dengan Capabilities jujur di hari pertama.
- Frontend: halaman nyata harus memanggil API nyata lewat `lib/api.ts`. Modul yang belum tersedia
  memakai ComingSoon (kontrol mati dilarang). Desain visual mengikuti `07_DESIGN.md` dan artefak Stitch.
- Migrasi baru: nomor urut berikutnya setelah 0012, SQL embedded, rollback direncanakan lewat migrasi baru
  (strategi mengikuti `FINAL_DATABASE_DESIGN.md`), dan jalankan di DB kosong untuk verifikasi.
- Setiap milestone selesai wajib: test sesuai risiko (unit/integration/E2E Playwright), tanpa secret di log,
  dokumentasi dan runbook diperbarui, tidak ada defect P0/P1 terbuka (definition of done roadmap).
- Urutan milestone berikutnya yang benar: commit pekerjaan M5 parsial yang tertunda -> M2 (rooms, messages,
  tasks, outbox, worker, Redis, WebSocket) dengan mock provider -> M3 orchestration + approval ->
  M4 MCP gateway -> selesaikan Execute Muse nyata pada M5.

## 16. Profil akun Muse: nama dan avatar asli (2026-12-09)

- Identitas akun tetap `viewer_id` dari `/api/auth/check`. Nama tampilan dan avatar adalah nama persona
  agen yang dirender muse.ai (mis. "Kacung" + status Connected), bukan nama pemegang akun.
- Tidak ada REST/RSC/tRPC endpoint untuk data ini; data hanya ada di client state browser yang di-feed
  daemon Noise. Karena itu adapter menjalankan fetcher browser: `apps/web/profile-fetch.mjs` (Playwright,
  cookie dari stdin, satu baris JSON keluar, selalu exit 0) dipanggil `FetchProfile` di
  `internal/adapters/providers/muse/profile_fetch.go` (timeout 90 detik, hanya untuk baseURL produksi
  `https://muse.ai`, dimatikan dengan `MUSE_PROFILE_FETCH=off`).
- Nama diambil dari atribut `title` span nama di `[data-hatch-avatar-stage]`. Avatar BUKAN img di stage
  itu (div kosong); avatar dirender panel profil sebagai `<img>` blob persegi (natural 256x256, dipakai
  dua img: thumbnail nav 22px + profil 36px). Fetcher memilih grup src blob/data persegi yang paling
  sering dipakai (mengecualikan blob non-persegi seperti "Space preview"), lalu fetch blob -> data URL
  (batas 480000 karakter). Data URL disimpan di kolom `muse_accounts.avatar_url` (migrasi 0013).
- Aturan label: label ketik manual tidak pernah ditimpa. Label kosong saat connect (cookie-only) atau
  label auto sebelumnya diisi nama profil. Avatar selalu refresh bila ter-fetch. Fetch profil bersifat
  best-effort dan tidak pernah menggagalkan connect/health-check.
- Verifikasi live 2026-12-09: POST health-check akun `test-1` mengembalikan dan menyimpan avatar
  `data:image/webp` (32031 karakter), label manual `test-1` tetap, identity `viewer_id` tetap, kuota
  "2% used". GET akun dan isi DB sesuai.
- Risiko: fetcher butuh Node + Playwright Chromium di host API (image Docker runtime saat ini tidak
  memilikinya, di sana nama/avatar diam-diam kosong); selector stage dan heuristik blob adalah kontrak
  scraping yang rapuh terhadap perubahan UI muse.ai.

## 17. Label selalu dari akun + email akun (2026-12-09, supersede aturan label di bagian 16)

- Label manual dihapus total. Form tambah akun hanya cookie. Backend tidak menerima label
  (`ConnectAccountInput.Label`, `ports.ConnectInput.Label`, dan field DTO sudah dicabut). Label awal
  saat connect = display identity / fallback "Akun <provider>", lalu health-check menimpanya dengan
  nama profil setiap kali ter-fetch. Akun lama `test-1` berubah menjadi "Kacung" pada health-check
  pertama setelah perubahan ini.
- Email akun tersimpan di kolom baru `muse_accounts.email` (migrasi 0014), diekspos sebagai `email`
  di DTO akun dan ditampilkan sebelum `display_identity` di tabel Accounts.
- Sumber email bukan auth/check (terkonfirmasi hanya ok/access_token/session_binding_id/viewer_id/
  outcome), bukan cookie (opaque terenkripsi), bukan DOM/storage/RSC muse.ai. Sumbernya payload
  pemilih akun di Meta Accounts Center (`accountscenter.meta.com`): halaman itu menampilkan email
  termasker, tetapi HTML-nya memuat objek per akun dengan `contact_point` penuh. Fetcher membuka
  halaman itu sebagai fase kedua (cookie yang sama juga dipasang untuk domain meta/facebook).
- Aturan pilih email di `pickEmail` (profile-fetch.mjs): saring domain provider
  (meta.com/facebook.com/muse.ai/hark.com/cue.im), prefiks buruk (support@, noreply@, dst.), dan
  pola akun tes `+pc<angka>@`. Bila tepat satu kandidat tertaut Facebook
  (`feta_linked_profile_data[].identity_type == "EntFacebookPerson"`, cocok dengan identity numerik
  `viewer_id`), pilih itu; bila hanya satu kandidat tersisa, pilih itu; selain itu kosong (tidak
  ditebak). Verifikasi live akun `test-1`: email terpilih = alamat Gmail akun (payload juga memuat
  akun Meta lain dan akun tes @meta.com yang tersaring).
- Risiko tambahan: fase email menambah ~10 detik per health-check (batas timeout Go tetap 90 detik);
  struktur payload Accounts Center bisa berubah sewaktu-waktu; di Docker tanpa Node/Playwright email
  juga kosong diam-diam.

## 18. Revisi: avatar dihapus, aturan email dikoreksi, kolom Pemakaian dilebur (2026-12-09)

- Avatar dihapus total atas permintaan pemilik: tidak ada lagi field `avatar_url` di DTO/domain/repo,
  kolom DB di-drop migrasi 0015, fetcher tidak lagi mengekstrak/mengirim avatar, UI memakai inisial
  label saja. Respons akun juga lebih kecil (tidak ada lagi data URL 40KB per akun).
- Aturan email bagian 17 SALAH dan sudah diganti. Aturan lama (pilih akun tertaut Facebook
  `EntFacebookPerson`) mengambil alamat Gmail akun lain di perangkat yang sama. Bukti lapangan:
  Accounts Center yang login di browser pemilik menunjukkan akun Meta `.forum` sebagai akun aktif
  (foto profilnya avatar persona Muse), dan itulah pemilik akun Muse. Pencocokan hash piksel foto
  profil payload terbukti tidak bisa dipakai (foto payload hanya inisial/siluet generik).
  Aturan sekarang = aturan aplikasi referensi: kandidat `contact_point` valid pertama dalam urutan
  payload setelah filter provider/prefiks-buruk/akun-tes. Verifikasi live: email berubah dari Gmail
  lama ke alamat `.forum` yang benar, label tetap "Kacung".
- Tabel Accounts: kolom "Pemakaian" dihapus (duplikat kolom "Kuota"). Bar persen pindah ke sel
  Kuota, dan sel yang sama kini juga menampilkan Additional tokens (`extra_label`/`extra_value`,
  mis. "0% used (1B tokens left)") bila provider melaporkannya. KPI "Total Pemakaian" diganti nama
  menjadi "Rata-rata Kuota".
