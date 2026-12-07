# 01 — Product Requirements Document (PRD)

## 1. Visi produk

Muse Creative Lab adalah workspace untuk membuat, mengonfigurasi, menjalankan, memantau, dan mengoordinasikan tim AI agent. Pengguna menghubungkan akun Muse yang dimiliki/diotorisasi, menetapkan persona dan kemampuan agent, membentuk Agent Room, memberikan task, menghubungkan MCP, lalu memantau hasil serta penggunaan resource dari satu dashboard.

### Nilai produk
- **Centralized control:** satu panel untuk akun, agent, room, tools, workflow, dan monitoring.
- **Composable agents:** agent dapat dipakai di beberapa room dan workflow dengan permission yang jelas.
- **Traceable execution:** setiap task memiliki status, event, output, penggunaan, dan audit trail.
- **Human-in-the-loop:** tindakan berisiko/eksternal dapat membutuhkan persetujuan manusia.
- **Provider-independent:** domain inti tidak terikat pada implementasi satu provider.

## 2. Target pengguna dan peran

| Role | Tanggung jawab | Hak utama |
|---|---|---|
| Owner | Pemilik workspace | Semua konfigurasi, billing/usage, member, secret, delete/export |
| Admin | Administrator operasional | Kelola agent/account/room/MCP/workflow; tidak dapat mengambil alih secret owner |
| Operator | Menjalankan aktivitas | Buat task, jalankan workflow, approve sesuai policy |
| Viewer | Pemantau | Baca dashboard, room, hasil, log yang diizinkan |
| Service identity | Integrasi backend | Scope API tertentu, tanpa akses UI interaktif |

RBAC harus workspace-scoped. Role tidak boleh menjadi satu-satunya kontrol untuk operasi sensitif; gunakan resource-level permission.

## 3. Domain dan terminologi

- **Workspace:** tenant isolasi data dan konfigurasi.
- **Muse Account:** akun/provider connection yang diotorisasi pengguna.
- **Agent:** identitas pekerja virtual dengan persona, instruksi, model/provider, skills, tools, policy.
- **Persona:** nama, deskripsi, system instruction, tone, batasan, dan versi.
- **Agent Room:** ruang kolaborasi berisi agent, percakapan, file, dan task.
- **Task:** unit pekerjaan dengan input, assignee, priority, deadline, status, result.
- **Run:** satu percobaan eksekusi task/workflow.
- **MCP Server:** endpoint tool provider yang dikoneksikan melalui gateway.
- **Workflow:** definisi langkah, kondisi, dependency, retry, dan approval.
- **Gateway:** control-plane API dan router komunikasi ke agent/provider/tools.

## 4. Ruang lingkup fitur

### 4.1 Dashboard utama
- Ringkasan jumlah agent aktif, akun terhubung, task aktif/selesai, room aktif.
- Kartu agent dengan persona, status runtime, jam kerja (opsional), heartbeat terakhir, current task.
- Ringkasan kehadiran/aktivitas berdasarkan heartbeat dan event, bukan klaim kehadiran manusia.
- Aktivitas terbaru, failed runs, approval pending, penggunaan token/kuota.
- Filter rentang waktu, status, room.

### 4.2 Manajemen Agent
- CRUD agent, clone dari template, archive/restore.
- Field: display name, slug, avatar, persona, role, provider/account binding, model, instruction, skills, tool policy, concurrency limit, timeout, fallback.
- Status: draft, ready, idle, busy, degraded, error, disabled, archived.
- Versioning konfigurasi agent; perubahan menghasilkan versi baru.
- Dry-run / test prompt dan preview capability.
- Agent detail: overview, config, skills, tools, task history, logs, metrics.

### 4.3 Multi-Account Muse
- Tambah akun melalui flow otorisasi resmi/provider-supported.
- Label, email/username yang aman ditampilkan, status koneksi, provider, kuota yang tersedia secara sah.
- Health check, reconnect, disable, unlink, rotate active account secara manual/policy.
- Bind satu atau lebih account ke agent sebagai primary/fallback.
- Credential disimpan di vault terenkripsi; UI hanya menampilkan masked metadata.
- Hindari impor cookie atau token yang tidak didukung secara resmi.

### 4.4 Agent Room
- Buat room, deskripsi, tujuan, visibility, member agents, owner.
- Tab Chat, Tasks, Files, Activity, Settings.
- Room templates: Creative Lab, Research Hub, Product Sprint, QA & Review.
- Room-level shared context dan file references dengan versioning.
- Join/leave agent; perubahan membership dicatat.

### 4.5 Komunikasi antar-agent
- User-to-agent dan agent-to-agent message.
- Mention `@agent`, `@team`, atau target spesifik.
- Direct message dan room broadcast.
- Thread/reply, status queued/sent/streaming/completed/failed.
- A2A message envelope memiliki sender, recipient, correlation id, task id, hop count, TTL.
- Batas hop, batas ukuran context, deduplication, dan policy anti-loop.
- Streaming event real-time melalui WebSocket.

### 4.6 MCP integration
- Tambah MCP server dengan transport yang didukung (stdio untuk proses lokal terkontrol, HTTP/SSE/Streamable HTTP sesuai SDK/protokol yang dipakai).
- Discover tools/resources/prompts; admin memilih tool yang boleh digunakan.
- Credential per server/tenant disimpan di vault.
- Tool allowlist, scope, timeout, rate limit, approval requirement, egress policy.
- Test connection, enable/disable, health, last error, tool invocation logs.
- Tool call wajib lewat MCP Gateway; agent tidak mengakses secret server langsung.

### 4.7 Muse Gateway / Orchestrator
- Registry agent/account/provider/MCP.
- Routing berdasarkan agent id, room, capability, health, account binding, policy.
- Dispatch sequential, parallel, review chain, A2A relay.
- Worker pool, queue, concurrency cap, cancellation, timeout, retry dengan backoff.
- Persist state sebelum dispatch dan setelah setiap transition.
- Human approval untuk aksi sensitif.

### 4.8 Workflow & Automation
- Visual/list workflow builder (MVP dapat berupa form/step editor).
- Trigger manual, schedule, webhook internal.
- Node: agent task, MCP tool, condition, delay, approval, transform, notify.
- Dependency graph DAG; cegah cycle saat publish.
- Draft/published/paused/archived; versioning.
- Run history, input/output, retry from failed node, cancel.

### 4.9 Logs & Monitor
- Structured logs per workspace, agent, room, task, run, account, MCP.
- Trace/correlation id end-to-end.
- Agent heartbeat, queue depth, task latency, error rate, provider response time.
- Filter, search, detail event, export sesuai permission.
- Redaction otomatis untuk credential, token, cookie, PII yang tidak diperlukan.

### 4.10 Pengaturan
- General: workspace name, timezone, locale, theme.
- Accounts, Gateway, MCP, Models/Providers, Security, Team, Notifications.
- Secret management, retention, audit policy, export/backup.

### 4.11 Modul pendukung
- Task inbox dan approval center.
- Notification center (in-app; email/webhook opsional).
- Usage/quota dashboard berdasarkan data provider yang tersedia.
- Knowledge/files library dengan metadata, checksum, ACL.
- Backup/restore konfigurasi non-secret dan encrypted secret bundle dengan konfirmasi eksplisit.

## 5. Non-functional requirements

| Area | Target MVP | Catatan |
|---|---|---|
| Availability | 99% pada lingkungan self-hosted yang sehat | Bukan SLA provider eksternal |
| API latency | p95 < 500 ms untuk CRUD internal | Tidak termasuk waktu model/provider |
| Realtime | Event UI p95 < 2 detik | Di luar network/provider delay |
| Concurrency | 4 agent paralel awal; konfigurabel | Uji load sebelum scale |
| Recovery | Task state dapat dipulihkan setelah restart | At-least-once delivery + idempotency |
| Security | TLS, RBAC, encrypted secrets, audit | Security test wajib sebelum release |
| Data isolation | Semua query tenant-scoped | Test cross-tenant negatif |
| Accessibility | Keyboard navigable, contrast memadai | Target WCAG 2.1 AA untuk alur utama |
| Maintainability | Domain modular, adapter boundary | Hindari giant service/file |

## 6. User journeys utama

### Journey A — Onboarding
1. Owner membuat workspace.
2. Owner menghubungkan akun Muse lewat metode yang diizinkan.
3. Sistem melakukan health check dan menyimpan secret ke vault.
4. Owner membuat agent dari template Manager/R&D/Product/QA.
5. Owner mengikat akun dan model ke agent.
6. Dashboard menampilkan status koneksi dan agent readiness.

### Journey B — Kolaborasi room
1. Operator membuat room Creative Lab.
2. Memilih Manager, R&D, Product, QA.
3. Operator mengirim task melalui room.
4. Orchestrator membuat task/run dan dispatch sesuai workflow.
5. Agent mengirim progress/result sebagai event/message.
6. QA review; bila perlu meminta revisi.
7. Hasil final tersimpan dan tampil pada room.

### Journey C — MCP
1. Admin menambahkan MCP server.
2. Gateway melakukan validation dan discovery.
3. Admin mengaktifkan hanya tools yang diperlukan.
4. Agent diberi tool policy terbatas.
5. Tool call dicatat, dieksekusi dengan timeout, hasil disanitasi.

## 7. Acceptance criteria tingkat produk

- Pengguna dapat membuat workspace, agent, account connection metadata, room, task, MCP server, workflow.
- Agent hanya dapat memakai account dan tools yang di-bind serta diizinkan.
- Task tidak hilang ketika worker/backend restart; state dapat direkonsiliasi.
- Pesan dan status run tampil real-time dan tersimpan secara durable.
- Secret tidak pernah muncul pada API response, logs, browser storage, atau error message.
- Pengguna dapat melihat siapa/apa yang menjalankan aksi dan kapan.
- Workflow tidak dapat dipublish jika DAG invalid atau tool/agent reference tidak valid.
- Semua aksi mutasi sensitif menghasilkan audit event.

## 8. Out of scope MVP

- Membuat/menjual akun Muse.
- Mengotomasi pembuatan akun massal.
- Bypass rate limit, ban, CAPTCHA, fingerprint checks, atau provider safeguards.
- Menjalankan kode arbitrer dari prompt agent di host.
- Distributed multi-region orchestration.
- Marketplace publik MCP/agent.
- Browser fingerprint spoofing atau IP rotation untuk menghindari enforcement.
