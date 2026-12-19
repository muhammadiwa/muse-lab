# Project Context — Muse Creative Lab

> **Sumber kebenaran status implementasi per 18 Desember 2026.**
> Dokumen ini diselaraskan dengan kode pada branch `main` setelah audit docs-vs-kode.
> Status dibedakan tegas antara **TERIMPLEMENTASI**, **SEBAGIAN**, **STUB**, dan **BELUM ADA**.
> Dokumen baseline/audit Stage 1 tetap berguna sebagai catatan desain dan sejarah; bila statusnya
> berbeda dari dokumen ini, gunakan dokumen ini dan kode sebagai acuan kondisi saat ini.

## 1. Aplikasi ini apa

Muse Creative Lab adalah **control plane untuk mengelola tim AI agent berbasis akun Muse** dalam satu dashboard.

Dari satu panel, pengguna dapat:

- Menghubungkan akun Muse miliknya sendiri yang terotorisasi.
- Membuat agent/persona berversi dengan instruksi, skills, binding akun, dan kebijakan tool.
- Membentuk Agent Room untuk kolaborasi antar-agent.
- Menjalankan task/run durable dengan mode parallel, sequential review, dan relay A2A.
- Menghubungkan MCP server melalui gateway deny-by-default dengan approval manusia.
- Memantau dashboard, activity, usage dasar, dan kesehatan koneksi.

Scope berjalan saat ini adalah **single-user, single-workspace secara UX**. Resource backend utama
tenant-scoped dengan `workspace_id`. RBAC/manajemen member tidak dibangun atas keputusan pemilik (single account, single user) dan bukan blocker.

Batasan produk yang wajib dipertahankan:

- Tidak membuat atau menjual akun layanan pihak ketiga.
- Tidak mengotomasi pembuatan akun massal.
- Tidak mengakali autentikasi, rate-limit, ban, CAPTCHA, atau fingerprint check provider.
- Tidak menjalankan kode arbitrer dari prompt agent di host.
- Proxy dan IP rotation tidak dipakai sebagai cara menghindari enforcement provider (ADR-007).

## 2. Status pengembangan saat ini

Audit 17 Desember 2026 mencatat progres sekitar **64%** (96,5/150) sebelum M6. Audit ulang
18 Desember 2026 dengan metode dan denominator yang sama mencatat **≈84%** (126/150);
fase **M0–M6 pada dasarnya selesai** dan **M7 hardening selesai tanpa RBAC**
(single-user; lihat baris M7 di tabel). Audit gap pasca-M7 (18 Des 2026 malam,
metode sama, 2 item RBAC/member dikeluarkan sebagai tidak berlaku) mencatat
**≈89% (132/148)**; dengan denominator lama 150 angkanya 88%.
Merge dengan `origin/main` (`c85237c`, 10 commit workflow 11–12 Des) selesai
lokal 19 Desember 2026 (merge commit `99dd739`): implementasi lokal M6–M8C
jadi sumber kebenaran, desain workflow remote yang bertentangan tidak
dipakai dan dicatat di `FINAL_API_SPECIFICATION` §2.11/§4 serta
`FINAL_DATABASE_DESIGN` §2.9. Hasil merge **belum di-push** — menunggu
push Juragan dari bundle `muse-lab-merged.bundle` (basis `c85237c`),
jadi CI GitHub belum terverifikasi, dan TLS/domain nyata belum teruji
(VM dev tanpa Docker).

| Area | Status nyata |
|---|---|
| M0 Foundation | **Selesai pada dasarnya**: auth lokal, workspace, migrasi, CI dasar, Docker API/PostgreSQL, app shell. OAuth belum ada; RBAC tidak berlaku (single-user). |
| M1 Core registry | **Selesai pada dasarnya**: akun, agent berversi, vault, dashboard, binding. |
| M2 Rooms, tasks, runtime | **Selesai pada dasarnya**: rooms/messages, task/run, worker in-process (antrean = claim lease `task_runs`; outbox = log audit transaksional yang di-drain/dipurge berkala), event run, WebSocket ticket, UI tasks/runs (`/tasks`). Pemakaian WS streaming di halaman belum lengkap (room memakai polling). |
| M3 Orchestration | **Selesai pada dasarnya**: mention/`@team`, parallel + aggregator, sequential review, relay A2A durable, approval, approval center terpusat (`/approvals`). |
| M4 MCP Gateway | **Selesai untuk jalur streamable_http/http**: registry, probe, discovery, binding, policy gateway, approval, secret per server, invocation logs, dan UI `/mcp`, `/mcp/new`, `/mcp/:serverId`. Transport `sse`/`stdio` serta discovery resources/prompts tidak dijalankan klien. |
| M5 Muse integration | **Selesai pada dasarnya untuk jalur yang dibangun**: lifecycle akun, health/kuota best-effort, eksekusi chat non-CVM melalui adapter Muse, deteksi CVM, failover, batas konkurensi. Integrasi memakai cookie dan protokol internal yang dapat berubah; akun CVM diarahkan ke web resmi. |
| M6 Workflow & operations | **Selesai pada dasarnya**: workflow engine (step berurutan + DAG `depends_on`, publish, run/cancel/retry, riwayat per step), analytics dari data nyata, notifikasi in-app dari event nyata + fondasi Web Push (subscription tersimpan; pengiriman belum aktif karena pengirim belum diimplementasikan, kunci VAPID saja tidak cukup), backup terenkripsi + restore merge, retensi notifikasi. Gateway/knowledge/settings terimplementasi setelah M6 (18 Des, Stitch 04/08/08b/10); tidak ada halaman placeholder. |
| M7 Hardening | **Selesai tanpa RBAC** (single-user): fail-fast secret/APP_ENV, rate limit publik, Caddy TLS compose produksi, backup DR + terjadwal + restore drill, idempotency trigger/run, policy binding agent node MCP, draft-vs-live workflow, logout server-side + MFA TOTP + reset CLI, security/load test dasar. Batas: Docker/TLS domain nyata belum teruji; bukan penetration test penuh; accessibility/visual regression menyeluruh di luar lingkup. |

| Mobile (<768px) | **Terimplementasi (18 Des 2026)**: bottom nav fixed 5 item (Home/Agent/Room/Gateway/Lainnya) + sheet semua route, top bar mobile dengan badge notifikasi unread dan badge approval pending nyata, rebuild 7 layar utama (dashboard, rooms list+chat, agents, gateway, accounts, MCP tools, MCP detail) dari API yang sama dengan desktop — kartu/list menggantikan tabel lebar, muat bertahap menggantikan paginasi bernomor, target sentuh ≥44px, approval dashboard masuk tinjau detail (bukan approve langsung), sheet detail invocation MCP hanya terbuka saat log diketuk. Halaman lain usable di 390px (kartu workflow/knowledge/audit/task/skill, pinch-zoom canvas builder). Desktop tidak berubah perilakunya. Verifikasi: lint 0 error, build lulus, e2e `mobile.spec.ts` 390x844 lulus (seed data nyata: agent/akun mock, room+pesan, workflow approval gate, MCP fake + invocation; cek overflow `scrollWidth` + console error kosong). Screenshot 39–47 di folder `ui-screenshots` riset. Catatan jujur: workspace dev saat screenshot mempunyai 0 room sehingga daftar room tampil empty state; chat populated terbukti lewat e2e terisolasi. **Perbaikan audit responsivitas (18 Des 2026, audit A statis + B runtime 32 halaman × 5 lebar)**: zona tablet 768–1023 sidebar ikon-saja 72px (penuh ≥1024), header judul+aksi bertumpuk <lg, grid lebar (MCP detail, embedded builder, dashboard 12-kolom, wizard) hanya xl dengan `minmax(0,1fr)` — tidak ada lagi panel terpotong clip diam-diam; teks Policy gateway tidak terjepit di 390; 7 tabel mentah mobile (Analytics/Settings/Backup/AgentDetail) jadi list + grafik analytics diagregasi adaptif >14 hari; builder mobile canvas-dulu (library dilipat, minimap mati default <768 + toggle, area sentuh node diperbesar, tambah-node terlihat di sentuh); panel Info room jadi bottom sheet mobile; EmbeddedBuilder tertutup default di mobile (tombol Panel + tutup); target sentuh 44px diperluas (link kembali, mata password, checkbox, select/input font 16px anti-zoom iOS, aksi pesan/modal); paritas Hapus knowledge di mobile; route tak dikenal saat login menampilkan halaman 404. Verifikasi: e2e baru `responsive.spec.ts` mengunjungi semua route di 390 & 768 dengan cek bounding-box clip/crush (bukan scrollWidth yang buta oleh `overflow-x: clip`) + assertion spesifik temuan audit; regresi mobile/auth/m6/workflow-stitch/gateway-knowledge-settings lulus; screenshot 48–62. Sisa jujur: target canvas builder (port/hapus node) tetap kecil secara visual demi kepadatan graph — area sentuhnya diperbesar lewat pseudo-element ±40–44px; pinch-zoom canvas di mobile digantikan scroll halaman vertikal + tombol zoom toolbar. |

Tidak ada lagi route placeholder: `/gateway`, `/knowledge` (+ `/knowledge/:id`), dan `/settings` terimplementasi penuh (18 Des 2026, Stitch 04/08/08b/10).
Route nyata baru M6: `/workflows`, `/workflows/:id`, `/analytics`, `/notifications`, `/backup`. Route workflow Stitch (18 Des 2026): `/workflows/:id/builder`, `/workflows/:id/runs/:runId`.

## 3. Stack dan arsitektur

| Layer | Teknologi aktual |
|---|---|
| Frontend | React 18 + TypeScript + Vite 5 + Tailwind CSS 3 + React Router 7 + lucide-react |
| Komponen UI | Komponen kustom `apps/web/src/components/ui.tsx`; tidak ada dependensi shadcn/ui |
| E2E frontend | Playwright, 13 spec: auth, accounts, m1, mcp, rooms, ops-pages, m6, workflow-stitch, workflow-nodes, workflow-builder-n8n, workflow-canvas-data, workflow-edit-modal, gateway-knowledge-settings |
| Backend | Go 1.23 modular monolith, `go-chi/chi/v5`, REST `/api/v1` + WebSocket |
| Runtime | Worker durable **in-process** di `services/api`; tidak ada `services/worker` terpisah |
| Database | PostgreSQL via pgx; 34 migrasi SQL embedded, migrasi otomatis saat API boot |
| Auth | Argon2id, HMAC access token 15 menit, refresh token 168 jam dengan rotasi |
| Secret vault | Envelope encryption AES-256-GCM; ciphertext + wrapped key di PostgreSQL, KEK dari env/file di luar DB |
| Lampiran room | Filesystem lokal default atau Cloudflare R2 privat melalui `FILE_STORAGE_BACKEND` |
| Redis | **Tidak ada**: sudah dikeluarkan dari compose dan `.env.example`, tidak dipakai kode; antrean durable memakai claim lease `task_runs` di PostgreSQL, outbox hanya log audit transaksional |
| Deploy lokal | Dockerfile API + Dockerfile frontend (nginx) + compose PostgreSQL/API/frontend; produksi: compose.prod.yaml + Caddy TLS (belum teruji di domain nyata) |
| CI | Workflow `.github/workflows/ci.yml` menjalankan gofmt + `go vet` + `go test` dengan service PostgreSQL (test integrasi DB), frontend `npm ci` + lint + build, dan job e2e Playwright. Status run GitHub Actions **belum terverifikasi** (merge lokal selesai 19 Des 2026, belum ter-push) |

Arsitektur backend:

```text
apps/web (React SPA)
  -> HTTP REST /api/v1 + WebSocket bertiket
internal/transport/http   controller + DTO + middleware
  -> internal/application use case, runtime worker, orchestration, tool gateway
    -> internal/ports     interface repository/provider/vault/tool/file store
      -> internal/adapters/postgres
      -> internal/adapters/security
      -> internal/adapters/vault
      -> internal/adapters/providers/mock
      -> internal/adapters/providers/muse
      -> internal/adapters/mcpclient
      -> internal/adapters/filestore
internal/domain           entitas dan aturan domain
services/api/main.go      composition root + worker in-process
services/migrations       0001-0032 SQL embedded
```

Prinsip arsitektur:

1. **Account bukan Agent.** Akun adalah identitas koneksi provider; agent adalah entitas kerja/persona. Keduanya dihubungkan lewat binding eksplisit.
2. **Room bukan Process.** Room adalah ruang kolaborasi; eksekusi dilakukan task/run durable.
3. **Orchestrator adalah control plane.** Dispatch, policy, approval, retry, dan audit melewati backend.
4. **Provider adalah adapter.** Domain tidak mengenal provider konkret; kemampuan adapter dilaporkan jujur.
5. **MCP deny-by-default.** Tool baru tidak otomatis dapat dipakai agent.
6. **Secret tidak pernah plaintext.** Credential terenkripsi at-rest, tidak dikembalikan ke frontend, dan tidak masuk log.
7. **Resource tenant-scoped.** Query utama memakai `workspace_id`; mutasi sensitif menghasilkan audit event.

## 4. Struktur repo

```text
apps/web/
  src/pages/        Dashboard, Agents, AgentWizard, AgentDetail, Accounts,
                    RoomsNew, RoomDetail, Mcp, McpDetail, McpServerForm,
                    Skills, Tasks, Approvals, Audit, Workflows, WorkflowDetail,
                    Analytics, Notifications, Backup,
                    Login, Register, StaticPages, Gateway, Knowledge, KnowledgeDetail, Settings
  src/components/   AppShell, AuthLayout, BrandLogo, ui.tsx
  src/lib/          api.ts, auth.ts, session.tsx, ws.ts
  e2e/              13 spec Playwright + fixture fake MCP
services/
  api/main.go       entrypoint API dan worker in-process
  migrations/       0001-0032 SQL + embed.go
internal/
  domain/           entitas akun, agent, room, runtime, approval/MCP
  ports/            interface repository dan layanan
  application/      use case, runtime, orchestration, MCP/tool gateway
  adapters/         postgres, security, vault, providers, mcpclient, filestore
  transport/http/   router, controller, DTO, middleware, WebSocket
  config/           konfigurasi env dan master key
  observability/    logger slog
deploy/docker/      compose.yaml, Dockerfile.api, Dockerfile.web, nginx.web.conf
docs/               konteks proyek, QA, audit, dan perencanaan
muse-creative-lab-technical-docs/
                    baseline teknis dan roadmap
```

## 5. Fitur per modul: kondisi kode

| Modul | Kondisi | Catatan |
|---|---|---|
| Auth | **TERIMPLEMENTASI (single-user)** | Register/login/refresh/me, logout server-side (denylist JTI), rotasi refresh + reuse detection, MFA TOTP + recovery code, reset password CLI operator. OAuth/login sosial tidak ada (by-design single-user). |
| Workspace | **TERIMPLEMENTASI (single-user)** | List/create/get ada; UX mengambil workspace pertama. Kelola member/RBAC tidak berlaku (single account, single user). |
| Dashboard/activity | **TERIMPLEMENTASI** | KPI, presence, akun, dan activity feed dari backend. |
| Accounts | **TERIMPLEMENTASI** | Connect, health-check, reconnect, disconnect, delete, usage, bindings, kuota best-effort. |
| Agents/persona/skills | **TERIMPLEMENTASI** | Agent berversi, publish, clone/archive, binding akun/skill/tool, test, heartbeat, metrics/logs/tasks, dan UI katalog skills (`/skills`, buat/edit/arsip) terimplementasi. |
| Rooms/orchestration | **TERIMPLEMENTASI** | Room/members/messages/reply/files/relay, mention, `@team`, parallel, sequential review, shared context, approval di room. |
| Tasks/runs/runtime | **SEBAGIAN** | Backend durable lengkap dan halaman tasks/runs (`/tasks`) ada; `lib/ws.ts:streamRun` belum dipakai halaman, room memakai polling. |
| Approvals | **TERIMPLEMENTASI** | API, approval di room/MCP, dan approval center terpusat (`/approvals`) terimplementasi. |
| MCP | **TERIMPLEMENTASI untuk streamable_http/http** | Backend dan UI list/form/detail terhubung. `sse`/`stdio`, resources/prompts discovery, dan event WS MCP belum tersedia/terbukti. |
| Vault | **SEBAGIAN** | Envelope vault internal selesai; permukaan mandiri `/vault/secrets` tidak ada. |
| Audit | **SEBAGIAN** | Penulisan audit, `GET /activity`, dan halaman `/audit` ada; ekspor/retensi audit belum ada. |
| Gateway UI | **TERIMPLEMENTASI** | `/gateway` (Stitch 04): kartu metrik nyata (latensi/error rate `—` bila belum terukur), diagram arsitektur dengan angka komponen nyata, tab Agent Registry/Sessions/MCP Connections, panel policy gateway yang ditegakkan (deny-by-default, approval destruktif, egress) menggantikan routing rules pajangan. Agregat `GET /gateway/overview`. |
| Workflows | **TERIMPLEMENTASI** | CRUD + publish/unpublish/archive, DAG validation, fan-out paralel di atas task/run, cancel, retry dari step gagal, trigger schedule/webhook/GitHub (HMAC-SHA256, secret di vault, filter event), node MCP/adapter/condition (branch + QA loop maks iterasi), properti step timeout/max-retry/backoff terjadwal/on-error stop-continue-eskalasi/artifact, approval gate (termasuk tool MCP high/critical), template pipeline konten, metrik execution nyata. UI Stitch 07/07b/07c: list + panel builder, execution detail, canvas visual kelas n8n (pan, zoom ke kursor, grid titik, minimap, fit-view, snap-to-grid, multi-select/marquee, duplikat, undo/redo, node picker berpencarian, tombol + di port, status run + durasi di node, badge cabang, animasi aliran saat run, panel data input/output run nyata, rename inline, pintasan keyboard, empty state, sticky notes berwarna tersimpan per workflow + ikut undo/redo, pin data node (run terakhir/JSON manual, engine mensubstitusi tanpa eksekusi dan mencatat data_source=pinned di run), partial execution dari node tengah (upstream data pin/hasil run terakhir dengan data_source=reused, penolakan jelas bila data upstream belum ada), expression editor autocomplete + pratinjau data nyata + validasi sintaks untuk prompt/kondisi/mapping) tanpa label "Segera". |
| Analytics | **TERIMPLEMENTASI** | `GET /analytics/summary?days=` agregat live (akun/kuota, agent, run + seri harian, workflow, MCP, approvals) + halaman `/analytics` (kartu, grafik SVG, tabel). |
| Knowledge/settings | **TERIMPLEMENTASI** | Knowledge (Stitch 08/08b): sumber dokumen/playbook/SOP/dataset (teks/markdown/file teks), chunking + indeks full-text PostgreSQL (label jujur, bukan embedding), assigned agents, inspector test query berskor relevansi, detail chunk/query hits/re-index, arsip/hapus, dan retrieval chunk ke run agent/workflow yang ditugaskan. Settings (Stitch 10): tab Umum/Akun Muse/Gateway/MCP/Keamanan; nama workspace, zona waktu (menjadwal ulang trigger harian workflow), strategi multi akun manual/prioritas kuota, approval MCP destruktif, alert kuota ber-notifikasi, retensi notifikasi, status VAPID, profil + ganti password, revoke all sessions (token_version + putuskan akun Muse); token masking terkunci sebagai perilaku sistem; bahasa preferensi tersimpan. |
| Notifications | **TERIMPLEMENTASI (in-app)** | Tabel + API + halaman + badge unread; event approval/run/workflow/akun/backup; dedupe per user; retensi purge notifikasi terbaca. Web Push: subscription tersimpan, pengiriman belum aktif karena pengirim belum diimplementasikan (kunci VAPID saja tidak cukup; status API melaporkan `sending_active: false`). |
| Backup/restore | **TERIMPLEMENTASI (DR v2)** | Ekspor AES-256-GCM + Argon2id mencakup definisi, pengaturan, draft-vs-live, riwayat knowledge/rooms/runs/audit + byte file room (batas total 16 MiB, kelebihan dinamai di laporan); impor merge-upsert, tidak pernah menghapus, dedupe riwayat, run aktif diparkir terminal; secret vault tidak diekspor; backup terjadwal + retensi; restore drill teruji; halaman `/backup`. |
| MFA/rate limit | **TERIMPLEMENTASI** | MFA TOTP + recovery code, rate limit publik per IP + akun/endpoint. RBAC tidak berlaku (single account, single user). |

## 6. Data model

Migrasi aktual adalah **0001–0034** (0033 sesi/MFA, 0034 draft-vs-live + idempotency run):

- Identitas/workspace: `users`, `workspaces`, `workspace_members`.
- Secret/audit: `secret_references`, `audit_logs`.
- Akun: `muse_accounts` termasuk email; kolom avatar lama telah di-drop.
- Agent: `agents`, `agent_versions`, `agent_skills`, `agent_version_skills`, `agent_account_bindings`.
- Runtime: `tasks`, `task_runs`, `run_events`, `outbox_events`.
- Approval/MCP: `approvals`, `mcp_servers`, `mcp_tools`, `agent_tool_bindings`, `tool_invocations`.
- Rooms: `rooms`, `room_members`, `messages`, `room_relays`, `room_files`, `room_thread_bindings`.

M6 menambah `workflows`, `workflow_steps`, `workflow_runs`, `workflow_run_steps` (0025),
`notifications`, `push_subscriptions` (0026), dan `backup_runs` (0027). Penyelarasan Stitch
menambah kolom trigger/properti step/attempt/approval + `workflow_revisions` (0028), node
MCP/adapter/condition + trigger GitHub (0029), dan data canvas n8n-parity (0030:
`workflow_sticky_notes`, `workflow_pinned_data`, `workflow_runs.partial_from_step_key`,
`workflow_run_steps.data_source`, urutan catatan 0031), dan gateway/knowledge/settings (0032: `knowledge_sources`, `knowledge_chunks`, `knowledge_source_agents`, `knowledge_queries`, `knowledge_query_hits`, `users.token_version`, preferensi workspace di `workspaces.settings` jsonb); analytics adalah read model agregat tanpa tabel. Tidak ada tabel media library.
Ikuti berkas migrasi sebagai kebenaran bila dokumen desain lama menyebut nomor berbeda.

## 7. API dan integrasi provider

Backend mendaftarkan route HTTP termasuk health check. Kelompok utamanya:

- Health: `GET /healthz`, `GET /readyz`.
- Auth: register, login, refresh, `GET /me`.
- Workspaces: list, create, get.
- Accounts: 9 route lifecycle, usage, dan bindings.
- Agents: 21 route CRUD, versi, publish, binding, status, heartbeat, tasks, logs, metrics.
- Tasks/runs/WebSocket: task, run, orchestration, events, cancel/retry, WS ticket dan upgrade.
- Approvals: list, get, decide.
- MCP: 16 route server/tool/probe/discover/apply/secret/test/bindings/invocations, termasuk binding tool agent.
- Rooms: 13 route room/members/messages/reply/files/activity/relay.
- Skills: CRUD katalog.
- Dashboard/activity: summary dan feed audit.
- Workflows (M6 + Stitch + canvas n8n-parity): CRUD, publish/unpublish, validate, test-run, partial-run, sticky-notes, pins (manual/from-last-run/unpin), trigger (schedule/webhook/GitHub), template, revisions, positions, start/list run, get/cancel/retry workflow run, webhook publik `POST /hooks/workflows/{id}` (secret header) dan `POST /hooks/github/{id}` (HMAC).
- Analytics (M6): `GET /analytics/summary?days=`.
- Notifications (M6): list/unread-count/mark-read/read-all/retention purge, status + subscribe/unsubscribe Web Push.
- Backup (M6): export (file terenkripsi), import merge, history.

Endpoint yang **tidak ada** walaupun pernah dijanjikan dokumen lama: `GET /personas`,
vault generik `/vault/secrets/*`, logout/reset/OAuth, dan ekspor audit. Settings (`/settings`), knowledge (`/knowledge`), gateway (`/gateway`), skills/tasks/approvals/audit UI, dan canvas workflow builder sudah ada.
Persona adalah field pada `agent_versions`.

Provider mock hanya terdaftar saat `APP_ENV=local|test` atau `ALLOW_MOCK_PROVIDER=1`; di luar itu `provider_key=mock` ditolak. Default versi agent adalah provider `muse`. Adapter Muse menangani connect/health/kuota
dan eksekusi chat non-CVM melalui jalur cookie + gateway internal. Jalur ini bergantung pada
protokol yang tidak didokumentasikan publik dan dapat berubah; deteksi CVM mengarahkan akun ke
web resmi. Batas konkurensi dan kill switch eksekusi tersedia di konfigurasi runtime.

## 8. Flow kerja terimplementasi

1. **Onboarding:** register → login → workspace aktif → hubungkan akun → buat/publish agent → bind akun/tool/skill → dashboard.
2. **Sesi frontend:** request membawa bearer token dan `X-Workspace-ID`; respons 401 memicu satu refresh bersamaan, lalu request diulang sekali. Refresh gagal membersihkan token dan mengarahkan ke login.
3. **Connect akun:** credential divalidasi provider, dienkripsi envelope vault, dan hanya metadata/masked hint yang kembali ke frontend. Audit event dicatat.
4. **Agent:** perubahan konfigurasi menghasilkan versi baru; run membekukan `agent_version_id`.
5. **Room dispatch:** mention/`@team`/auto-channel memilih target; task/run dipersist sebelum dispatch; antrean kerja nyata adalah claim lease pada `task_runs` yang diklaim worker in-process dengan heartbeat, reclaim, dan dead-letter. `outbox_events` adalah log audit transaksional transisi run, di-drain (pending→published) dan dipurge (>7 hari) berkala oleh worker.
6. **Orchestration:** mode parallel membuat child run dan aggregator; sequential review meneruskan hasil tersanitasi; relay A2A menerapkan dedupe, hop/TTL, anti-loop, dan penolakan durable.
7. **MCP:** tool harus terikat ke versi agent dan lolos policy gateway. Tool berisiko dapat berhenti pada approval; keputusan approve melanjutkan eksekusi tepat sekali, reject/expired membatalkan.
8. **Lampiran room:** byte disimpan lokal atau R2 privat dan hanya disajikan melalui endpoint terautentikasi dengan scope workspace+room.

9. **Workflow (M6 + Stitch):** definisi step divalidasi DAG, publish menjadi gate, run men-snapshot
   step dan mengeksekusi setiap step siap sebagai task/run biasa (fan-out paralel; template
   `{{input}}`/`{{previous_result}}`/`{{step.<key>.result}}`); timeout/max-retry/on-error dan
   approval gate ditegakkan engine; trigger schedule dijalankan scheduler in-process dan webhook
   hanya untuk workflow published dengan secret ter-hash; reconciler memajukan run dari state
   persisten; retry membawa step sukses. Metrik token hanya dari usage provider yang benar-benar
   melaporkan token; MCP tool call dari `tool_invocations` yang terhubung ke task run step.
10. **Notifikasi (M6):** event approval/run/workflow/akun/backup menulis notifikasi per member
    dengan dedupe key; badge unread di shell; retensi memurge notifikasi terbaca lama.
11. **Backup (M6):** ekspor mengenkripsi definisi workspace (tanpa secret vault) dengan kunci
    Argon2id dari password; impor merge-upsert dan tidak pernah menghapus.

Settings workspace, knowledge base, dan gateway terimplementasi (18 Des 2026, Stitch 04/08/08b/10).

## 9. Keamanan dan prinsip yang tidak boleh dilanggar

- Credential/secret/cookie hanya ciphertext di DB. KEK berasal dari `SECRET_MASTER_KEY_FILE` atau `SECRET_MASTER_KEY`; fallback dev hanya untuk `APP_ENV=local|test`.
- Secret tidak muncul di API response, log, browser storage, event, atau pesan error.
- Query repository utama wajib menerima `workspace_id`; test negatif cross-tenant adalah gate penting.
- `AUTH_SECRET` minimal 32 karakter dan wajib eksplisit di luar local/test.
- MCP server remote dianggap untrusted: egress/SSRF, DNS rebinding, redirect, schema, timeout, dan ukuran output adalah trust boundary.
- Output tool/file/pesan diperlakukan sebagai untrusted oleh context builder.
- Mutasi sensitif menghasilkan audit event; observability wajib redaksi credential/token/cookie.
- Tidak ada bypass rate-limit/ban/CAPTCHA/fingerprint dan tidak ada IP rotation untuk evasion.
- Runtime mempunyai MFA TOTP dan rate limit endpoint publik; RBAC tidak dibangun (single-user).

## 10. Testing dan CI

- Backend mempunyai 52 berkas test Go dengan 165 fungsi test. Test integrasi DB di-skip bila `TEST_DATABASE_URL` tidak diset; test live Muse di-skip tanpa environment dan akun khusus.
- Frontend mempunyai 13 spec Playwright: auth, accounts, m1, mcp, rooms, ops-pages, m6, workflow-stitch, workflow-nodes, workflow-builder-n8n, workflow-canvas-data, workflow-edit-modal, gateway-knowledge-settings. Spec M6 menjalankan workflow create/publish/run/inspect, analytics, notifikasi, dan backup export/import; spec workflow-stitch menjalankan layar 07/07b/07c, trigger webhook/schedule, dan metrik jujur di stack terisolasi.
- CI (`.github/workflows/ci.yml`) menjalankan gofmt, `go vet`, `go test` dengan service PostgreSQL (termasuk test integrasi DB), frontend `npm ci` + lint + build, dan job e2e Playwright dengan PostgreSQL.
- Status run GitHub Actions belum terverifikasi: merge dengan origin/main selesai lokal (19 Des 2026) tetapi belum ter-push, jadi jangan mengklaim CI hijau di GitHub.
- Tidak ada unit test frontend terpisah di luar e2e.
- Target performa, load test, dan security release gate belum mempunyai bukti pengujian.

## 11. Menjalankan secara lokal

```text
# 1. Jalankan PostgreSQL, misalnya:
docker compose -f deploy/docker/compose.yaml up -d postgres

# 2. Salin .env.example menjadi .env dan sesuaikan DATABASE_URL.
#    Non-lokal wajib AUTH_SECRET kuat dan SECRET_MASTER_KEY(_FILE).

# 3. Backend dari root repo:
go run ./services/api
# API: http://localhost:8080; migrasi otomatis saat boot

# 4. Frontend:
npm --prefix apps/web ci
npm --prefix apps/web run dev
# Web: http://localhost:5173; /api/v1 di-proxy ke API lokal
```

`.env.example` masih memuat `MUSE_ADAPTER_MODE` yang belum dibaca kode; Redis sudah dikeluarkan dari compose dan `.env.example`. Variabel lampiran yang dibaca kode adalah `FILE_STORAGE_BACKEND`,
`FILE_STORAGE_DIR`, dan `R2_*` bila backend R2 dipilih. Redis tidak diperlukan untuk menjalankan
implementasi saat ini.

## 12. Keputusan penting dan yang masih terbuka

ADR-001 sampai ADR-009 di `12_ADR.md` berstatus Accepted. Implementasi aktual berbeda pada
dua hal yang harus dibaca apa adanya: worker berjalan in-process (bukan proses terpisah) dan
Redis tidak dipakai dan sudah dikeluarkan dari compose/`.env.example`. ADR-010/011 dirujuk dokumen review tetapi belum masuk berkas ADR utama.

Keputusan yang sudah dijalankan:

- OD-01: autentikasi Muse memakai cookie login web dan jalur gateway internal; tidak ada API publik yang dipakai.
- OD-02: envelope encryption dengan ciphertext di PostgreSQL dan KEK di luar DB.
- OD-09: persona adalah field versi agent, bukan tabel terpisah.

Yang masih terbuka/belum selesai antara lain fallback browser untuk akun CVM, object storage
knowledge/files, retensi prompt/response, cakupan JSON Schema MCP, workflow builder,
notifikasi dan estimasi cost. Lihat
`docs/review-and-implementation/OPEN_DECISIONS.md` untuk catatan keputusan awal, tetapi
periksa kode sebelum menganggap default di dokumen itu sudah diterapkan.

## 13. Peta dokumen

- `README.md`: ringkasan produk, status, stack, dan cara menjalankan.
- `docs/PROJECT_CONTEXT.md`: sumber kebenaran status implementasi saat ini.
- `muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md`: status milestone M0–M7.
- `muse-creative-lab-technical-docs/`: baseline PRD, arsitektur, database, API, orchestration, keamanan, desain, operasi, QA, roadmap, panduan AI coding, ADR, dan riset referensi.
- `docs/review-and-implementation/`: audit Stage 1, spec final, feasibility, security review, open decisions, dan traceability.
- `docs/AGENT_IMPLEMENTATION_PLAN.md`: catatan epic dan polish implementasi; baca bagian terakhir bila ada supersesi.
- `docs/PLAN_ADOPSI_REA_1_4.md`: plan implementasi M8 — **M8-A (pencarian/ekspor) dan M8-B (health-check+failover) selesai 18 Desember 2026, M8-C (proxy/egress per akun fail-closed) selesai 19 Desember 2026**; M8-D profil browser login manusia masih direncanakan.
- `docs/qa/`: laporan QA auth dan artefak/prompt desain Stitch.

Dokumen lama dapat memuat status, endpoint, nomor migrasi, atau design token yang sudah
disupersede. Jangan memakai klaim status dari dokumen lama tanpa mencocokkannya dengan kode.

## 14. Gap dan risiko saat ini

1. **Permukaan UI:** skills/tasks/approvals/audit UI, gateway, knowledge, settings, dan canvas workflow builder sudah ada; yang belum lengkap adalah WS streaming di halaman (room memakai polling) dan ekspor/retensi audit.
2. **Sisa di luar M6:** pengiriman Web Push (pengirim belum diimplementasikan; kunci VAPID saja tidak cukup). Settings dan knowledge base sudah terimplementasi. Workflow selesai penuh (drag-and-drop, branching/QA loop, node MCP/adapter, trigger GitHub, backoff, eskalasi); token usage hanya terisi bila provider Muse melaporkan field token eksplisit — protokol gateway yang teramati tidak mengirimnya, jadi tidak ada angka karangan.
3. **Hardening M7 selesai tanpa RBAC** (single-user). Sisa jujur: Docker/TLS domain nyata belum teruji, security test bersifat dasar (bukan penetration test penuh), accessibility/visual regression menyeluruh belum.
4. **CI belum terverifikasi di GitHub:** workflow CI sudah menjalankan test integrasi DB, lint, build, dan e2e, tetapi run GitHub Actions belum terbukti karena hasil merge lokal belum ter-push (menunggu push Juragan dari bundle).
5. **Deploy produksi tersedia sebagai konfigurasi:** `deploy/docker/compose.prod.yaml` (Caddy TLS, hanya 80/443 publik) + `docs/DEPLOY_PRODUCTION.md`; belum dijalankan dengan Docker/domain nyata di VM dev.
6. **Lisensi:** repo mempunyai `LICENSE` Apache-2.0.
7. **Integrasi Muse rapuh terhadap perubahan provider:** cookie dan protokol internal dapat berubah; akun CVM tidak dieksekusi melalui jalur ini.
8. **Konfigurasi contoh:** `.env.example` dan `deploy/docker/.env.prod.example` diselaraskan dengan variabel yang dibaca kode pada M7.
9. **Adopsi REA 1–4 sebagian:** M8-A selesai (FTS messages/task_runs/tasks/workflow steps migrasi 0035, ⌘K nyata + deep-link, ekspor Markdown room/task/workflow + redaksi secret + audit `conversation.exported`; jawaban agent terindeks dari `result_summary` maks 20.000 karakter) dan M8-B selesai (health-check berkala ringan/penuh migrasi 0036, degraded+cooldown eksponensial, selector hormat cooldown/kuota, failover tengah run hanya sebelum teks ter-emit tercatat di run_events+audit, ADR-010; interval + cap failover di Pengaturan). M8-C selesai 19 Desember 2026 (egress_policy hidup tanpa migrasi baru; kredensial proxy di vault; ctx provider membawa akun+egress sebagai fondasi M8-D; HTTP/WebSocket Noise kedua kandidat/approval sentinel/health-check/profile-fetch fail-closed lewat proxy akun; HTTP_PROXY env tidak lagi berlaku untuk trafik akun; Uji Egress IP keluar nyata; UI tab Egress + badge; backup metadata tanpa kredensial). Belum: M8-D profil browser login manusia (hari ini tempel cookie). Plan: `docs/PLAN_ADOPSI_REA_1_4.md`.

## 15. Konvensi kerja berikutnya

- Ikuti layering domain → ports → application → adapters → transport/http.
- Repository menerima workspace; mutasi sensitif menulis audit; secret hanya melalui vault.
- Provider baru wajib melalui adapter boundary dengan Capabilities jujur.
- Halaman nyata harus memanggil API nyata melalui `lib/api.ts`; tidak ada halaman placeholder — kontrol yang tampil harus berfungsi nyata atau tidak ditampilkan.
- Migrasi baru memakai nomor berikutnya setelah 0036 dan harus diverifikasi pada database kosong.
- Setiap milestone selesai wajib mempunyai test sesuai risiko, tanpa secret di log, dan dokumentasi status diperbarui.
- Urutan pekerjaan berikutnya yang masuk akal: push + verifikasi CI, verifikasi deploy Docker/TLS di server nyata, lalu M8-D profil browser (diawali spike, mewarisi egress M8-C) sesuai `docs/PLAN_ADOPSI_REA_1_4.md`; M8-A/B/C sudah selesai. Pengirim Web Push dan RAG semantik tunda ber-pemicu; workflow masuk room diparkir.

---

## Catatan sejarah akun Muse

Bagian 16–18 di bawah adalah catatan lapangan bertanggal 9 Desember 2026. Bagian 18
menyupersede aturan avatar dan email pada bagian sebelumnya; jangan memakai bagian 16–17
sebagai aturan aktif tanpa membaca bagian 18.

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
