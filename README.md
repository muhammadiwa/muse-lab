# Muse Creative Lab

Multi-Agent Management & Orchestration Platform — control plane untuk mengelola akun Muse, agent/persona, room kolaborasi, task/run durable, MCP tools, approval, dan observability dasar.

> **Status per 19 Desember 2026:** implementasi M0–M6 pada dasarnya selesai (M6: workflow, analytics, notifikasi in-app, backup/restore terenkripsi), dan UI workflow disamakan dengan desain Stitch Juragan (layar 07/07b/07c). M7 hardening selesai tanpa RBAC (keputusan pemilik: single account, single user — RBAC/manajemen member tidak berlaku): fail-fast secret/APP_ENV, rate limit endpoint publik, deploy produksi Caddy TLS (`docs/DEPLOY_PRODUCTION.md`), backup DR lengkap + terjadwal, idempotency trigger/run, policy binding agent di node MCP, draft-vs-live workflow, logout server-side + MFA TOTP + reset password CLI, dan security/load test dasar (`docs/qa/security-load-test-m7-2026-12-18.md`). M8-A pencarian/ekspor percakapan dan M8-B health-check berkala + cooldown/failover selesai 18 Desember 2026; M8-C proxy/egress per akun fail-closed selesai 19 Desember 2026; antrean berikutnya M8-D profil browser login manusia (`docs/PLAN_ADOPSI_REA_1_4.md`). Status rinci dan batasannya ada di [`docs/PROJECT_CONTEXT.md`](docs/PROJECT_CONTEXT.md).

## Yang sudah terhubung

- Auth lokal, workspace, dashboard, dan activity feed.
- Akun Muse: connect, health-check, reconnect, disconnect, delete, usage, bindings, dan kuota best-effort.
- Agent/persona berversi, skills, binding akun/tool, test agent, heartbeat/presence.
- Rooms kolaborasi: mention, `@team`, mode parallel, sequential review, relay A2A durable, lampiran, approval di dalam room.
- Runtime task/run durable dengan worker in-process; antrean kerja nyata adalah claim lease pada `task_runs`, sedangkan `outbox_events` adalah log audit transaksional (di-drain/dipurge berkala oleh worker, retensi 7 hari).
- MCP client/gateway: registry server/tool, probe, discovery preview→apply, binding per versi agent, policy deny-by-default, approval, secret per server, invocation logs. UI tersedia di `/mcp`, `/mcp/new`, dan `/mcp/:serverId`.
- Vault secret envelope encryption dan audit append-only.
- UI katalog skills (`/skills`), tasks/runs (`/tasks`), approvals terpusat (`/approvals`), dan audit log (`/audit`).
- Workflow multi-langkah (M6 + Stitch 07/07b/07c): DAG `depends_on` dengan fan-out paralel, publish gate, trigger schedule (harian/interval, scheduler in-process) + webhook (secret ter-hash) + GitHub (verifikasi HMAC-SHA256, secret terenkripsi di vault, filter event mis. `issues.opened`/`push`, rotasi; hanya workflow published), node agent/approval/MCP Tool/Platform Adapter (Threads/Instagram/Facebook lewat server MCP terdaftar; server belum terdaftar = run gagal dengan pesan jelas)/QA Loop-Branch (kondisi atas hasil/status step sebelumnya, cabang kalah di-skip, loop terbatas maks iterasi), properti step timeout/max-retry/retry-backoff terjadwal/on-error (stop/continue/eskalasi ke node penolong)/output artifact yang ditegakkan engine, approval gate manusia (termasuk tool MCP berisiko high/critical), template pipeline konten 9 agent + QA gate, metrik execution nyata (durasi, token hanya bila provider melaporkan, MCP tool call dari invokasi nyata), dan success rate dari run selesai. UI di `/workflows` (daftar + panel builder), `/workflows/:id`, `/workflows/:id/builder` (canvas visual kelas n8n: pan/zoom ke kursor, minimap, fit-view, snap-to-grid, multi-select, undo/redo, node picker berpencarian, status run di node, panel data eksekusi, drag-and-drop node/port, sticky notes berwarna (edit inline, geser, ubah ukuran, tersimpan per workflow, ikut undo/redo), pin data node (dari output run terakhir atau JSON manual; engine memakai data pin tanpa mengeksekusi node dan mencatatnya di run), partial execution "Jalankan dari Sini" (upstream memakai data pin/hasil run terakhir, hanya node itu + downstream yang jalan), dan expression editor (autocomplete {{input}}/{{previous_result}}/{{step.<key>.result}} + field JSON dari data pin/run terakhir, pratinjau, validasi sintaks sebelum simpan) untuk prompt/kondisi/mapping), `/workflows/:id/runs/:runId` (execution detail).
- Analytics (M6): ringkasan pemakaian dari data DB nyata (akun/kuota, agent, run sukses-gagal + seri harian, workflow, invokasi MCP, approvals) di `/analytics`.
- Notifikasi in-app (M6): dihasilkan dari event nyata (approval pending, run/workflow terminal, sesi akun perlu perhatian, backup), badge unread, tandai dibaca, retensi notifikasi terbaca. Fondasi Web Push (subscription tersimpan) tersedia, tetapi pengiriman push belum aktif: pengirim push belum diimplementasikan, jadi mengisi `VAPID_PUBLIC_KEY`/`VAPID_PRIVATE_KEY` saja tidak membuat push terkirim.
- Backup/restore DR (M6+M7): ekspor terenkripsi AES-256-GCM + Argon2id mencakup definisi, pengaturan, draft-vs-live workflow, dan riwayat lengkap (knowledge, room & pesan, run, approval, audit, byte file room sampai batas total 16 MiB); impor merge-upsert tanpa menghapus, restore drill teruji, backup terjadwal opsional. Secret vault tidak pernah diekspor — akun/server MCP dipulihkan tanpa kredensial dan harus di-reconnect. UI di `/backup`.

- Gateway (`/gateway`), knowledge base (`/knowledge`, pencarian full-text PostgreSQL — bukan embedding semantik), dan settings (`/settings`, semua kontrol tersimpan dan ditegakkan engine) sudah terimplementasi mengikuti desain Stitch 04/08/08b/10; tidak ada lagi halaman placeholder.

## Yang belum tersedia

- OAuth dan pengiriman Web Push (pengirim belum diimplementasikan; kunci VAPID saja tidak cukup) belum dikerjakan. RBAC tidak dibangun atas keputusan pemilik (single account, single user). Deploy produksi Caddy TLS tersedia sebagai konfigurasi terverifikasi konsistensinya; sertifikat/domain nyata belum teruji di VM pengembangan (tanpa Docker). Token usage: protokol gateway Muse yang teramati tidak mengirim hitungan token, jadi kartu Total Tokens hanya terisi bila provider benar-benar melaporkannya (field token eksplisit di payload stream ditangkap dan disimpan ke `task_runs.usage`); tidak ada angka karangan.

## Stack

- **Frontend:** React 18 + TypeScript + Vite + Tailwind CSS + React Router + lucide-react; komponen UI kustom di `apps/web/src/components/ui.tsx` (bukan shadcn/ui).
- **Backend:** Go 1.23 modular monolith, REST API + WebSocket, worker runtime in-process di `services/api`.
- **Database:** PostgreSQL melalui pgx; 34 migrasi SQL embedded dan dijalankan otomatis saat API boot.
- **Keamanan:** Argon2id, JWT access/refresh rotation, envelope encryption AES-256-GCM, redaksi secret, MCP deny-by-default dan egress guard.
- **Penyimpanan lampiran room:** filesystem lokal secara default atau Cloudflare R2 privat bila dikonfigurasi.

## Dokumentasi

- Status implementasi terkini: [`docs/PROJECT_CONTEXT.md`](docs/PROJECT_CONTEXT.md)
- Roadmap milestone: [`muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md`](muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md)
- Plan M8 adopsi REA 1–4 (A+B selesai, C+D direncanakan): [`docs/PLAN_ADOPSI_REA_1_4.md`](docs/PLAN_ADOPSI_REA_1_4.md)
- Baseline teknis: [`muse-creative-lab-technical-docs/`](muse-creative-lab-technical-docs/)
- Audit dan perencanaan: [`docs/review-and-implementation/`](docs/review-and-implementation/)

Dokumen baseline dan audit Stage 1 adalah catatan desain/sejarah. Jika statusnya berbeda dari `docs/PROJECT_CONTEXT.md`, gunakan `PROJECT_CONTEXT.md` dan kode sebagai acuan kondisi saat ini.

## Struktur

```text
apps/web              # React SPA + Playwright e2e
services/api          # Go API + worker runtime in-process
services/migrations   # 34 migrasi SQL embedded
internal/             # domain / application / ports / adapters / transport
deploy/docker         # Dockerfile API/web, nginx, Docker Compose lokal
docs/                 # konteks proyek, QA, audit, dan perencanaan
```

Tidak ada `services/worker` terpisah pada implementasi saat ini.

## Menjalankan secara lokal

Prasyarat: Go 1.23, Node.js 22, dan PostgreSQL 16 (atau Docker).

1. Jalankan PostgreSQL lokal, misalnya:

   ```bash
   docker compose -f deploy/docker/compose.yaml up -d postgres
   ```

2. Salin `.env.example` menjadi `.env`, lalu sesuaikan minimal `DATABASE_URL`. Untuk lingkungan non-lokal, `AUTH_SECRET` minimal 32 karakter serta `SECRET_MASTER_KEY` atau `SECRET_MASTER_KEY_FILE` wajib diisi dengan nilai kuat milik sendiri. Jangan memakai kredensial contoh untuk deployment nyata.

3. Jalankan backend dari root repo:

   ```bash
   go run ./services/api
   ```

   API berjalan di `http://localhost:8080`; migrasi dijalankan otomatis saat boot.

4. Di terminal lain, pasang dependensi dan jalankan frontend:

   ```bash
   npm --prefix apps/web ci
   npm --prefix apps/web run dev
   ```

   Frontend berjalan di `http://localhost:5173` dan mem-proxy `/api/v1` ke API lokal.

Catatan: `.env.example` masih memuat variabel rencana yang belum dibaca kode, yaitu `MUSE_ADAPTER_MODE`. Redis tidak dipakai dan sudah dikeluarkan dari Compose serta `.env.example`; antrean durable memakai claim lease `task_runs` di PostgreSQL (outbox hanya log audit transaksional). Provider mock hanya terdaftar saat `APP_ENV=local|test` atau `ALLOW_MOCK_PROVIDER=1`. Font Poppins/Source Code Pro di-self-host lewat `@fontsource`, tanpa request ke Google Fonts. Variabel penyimpanan lampiran yang dibaca kode adalah `FILE_STORAGE_BACKEND`, `FILE_STORAGE_DIR`, dan `R2_*` bila backend R2 dipilih.

## Menjalankan full stack via Docker Compose

```bash
docker compose -f deploy/docker/compose.yaml up --build
```

Menjalankan PostgreSQL, API (`:8080`), dan frontend nginx (`http://localhost:5173`). Frontend dibangun dengan `VITE_API_BASE_URL=/api/v1` (relatif, same-origin); nginx melayani SPA dan mem-proxy `/api/` ke service `api:8080`, termasuk upgrade WebSocket untuk `/api/v1/ws`. Kredensial di Compose hanya untuk lokal — ganti untuk deployment nyata. Nginx saat ini HTTP saja: untuk produksi taruh di belakang reverse proxy TLS atau tambahkan sertifikat sendiri.

## Verifikasi pengembangan

```bash
go test ./...
npm --prefix apps/web run build
npm --prefix apps/web run test:e2e
```

Test integrasi database memerlukan `TEST_DATABASE_URL`; test live Muse memerlukan akun dan environment khusus. E2E memerlukan stack API, PostgreSQL test, dan frontend yang terisolasi sesuai `apps/web/playwright.config.ts`.

## Kontrak

- Resource utama tenant-scoped dengan `workspace_id`; UX saat ini masih single-workspace.
- Secret/cookie disimpan sebagai ciphertext envelope encryption, tidak pernah plaintext dan tidak dikembalikan ke frontend.
- Mutasi sensitif menghasilkan audit event.
- MCP tools deny-by-default; tool hanya dapat dipanggil bila terikat eksplisit ke versi agent dan lolos policy/approval.
- Kemampuan provider dilaporkan apa adanya; keterbatasan integrasi Muse tidak dipalsukan sebagai fitur selesai.

## Lisensi

Muse Creative Lab dilisensikan di bawah [Apache License 2.0](LICENSE).
