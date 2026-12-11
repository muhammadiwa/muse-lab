# Rencana Implementasi Fitur Agent — BMAD

Dokumen ini adalah plan implementasi lengkap fitur Agent untuk Muse Creative Lab. Plan ini ditulis sebagai turunan yang dapat diuji dari dokumen target dan bukti kode yang sudah dibuka pada workflow sebelumnya. Setiap klaim tentang kondisi sekarang menunjuk path file sumber. Setiap klaim tentang target menunjuk dokumen desain atau plan yang menjadi sumbernya.

Status dokumen: plan, bukan bukti runtime. Klaim kode di bawah berarti handler sampai repository ter-wire lengkap di badan kode yang dibaca, bukan hasil eksekusi HTTP atau PostgreSQL live.

## 1. Ringkasan eksekutif

Fitur Agent belum selesai. Fondasi registry sudah nyata tetapi eksekusi belum terjangkau dari HTTP.

Yang sudah jalan:

- CRUD terbatas Agent: list, create, dan get tanpa PATCH atau DELETE (`internal/transport/http/router.go:79-85`).
- Versioning immutable append-only dan publish dari draft menjadi ready (`internal/application/agent_usecase.go:126`, `internal/adapters/postgres/agent_repository.go:124`).
- Binding primary dan fallback replace-all dengan validasi workspace dan satu primary aktif (`internal/application/agent_usecase.go:147`, `services/migrations/0012_agent_account_bindings.sql:12-18`).
- Mock `Execute` dan `Cancel` berbadan nyata (`internal/adapters/providers/mock/mock.go:54`, `internal/adapters/providers/mock/mock.go:63`).

Yang belum jalan:

- Tidak ada caller yang memanggil `ProviderAdapter.Execute`, tidak ada route dispatch, stream, atau approval, sehingga mock tidak terjangkau via HTTP (`internal/application/agent_usecase.go:17-25`, `internal/transport/http/router.go:79-85`).
- Muse `Execute` dan `Cancel` masih stub error dan `Capabilities` jujur false (`internal/adapters/providers/muse/muse.go:174-180`, `internal/adapters/providers/muse/muse.go:75-83`).
- Skill hanya ada sebagai migrasi tanpa kode Go (`services/migrations/0011_agent_skills.sql:2-23`).
- Frontend Agent berfungsi untuk list, create wizard, versi baru, publish, dan binding dari modal Agents, tetapi edit existing, pause atau resume, chat eksekusi, streaming, Gateway Node, dan Skill manager belum ada. MCP manager sudah ada: halaman Manajemen MCP, form Tambah Server, dan Detail Server dengan probe, discovery, vault, test live, dan bindings (`apps/web/src/pages/Mcp.tsx`, `apps/web/src/pages/McpDetail.tsx`).

Arti Agent yang menjadi dasar seluruh plan ini ada tiga lapis yang terpisah. Account adalah koneksi atau identitas provider. Agent adalah persona dan konfigurasi kerja yang versioned. Runtime adalah eksekusi sementara satu task atau run (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:6-12`). Satu akun tidak otomatis menjadi satu agent. Binding eksplisit menentukan agent boleh memakai akun mana.

Urutan pengerjaan yang benar adalah menyelesaikan registry dan binding yang versioned, lalu runtime durable dengan mock, lalu streaming dan approval, lalu multi-agent, lalu Muse nyata sebagai feasibility gate. Urutan ini mengikuti milestone M1 sampai M5 pada roadmap (`muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md:17-57`) dan urutan perbaikan DB, lalu API, lalu Orkestrasi, lalu MCP security, lalu Test, lalu Design UI (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:123-131`).

Hasil akhir plan ini:

1. Agent dapat dibuat, diedit melalui versi baru, diarsipkan, diklon, dan diuji tanpa mengubah versi yang sudah dipublish.
2. Setiap eksekusi membekukan satu `agent_version_id` dan satu account binding eksplisit, lalu mencatatnya untuk audit.
3. Task, run, dan event tersimpan durable sehingga restart worker tidak menghilangkan run dan tidak menggandakan side effect.
4. Streaming ternormalisasi tersedia via WebSocket dengan replay berurutan per run.
5. Approval polymorphic menjaga aksi sensitif dan tool MCP deny-by-default.
6. Muse nyata hanya berjalan untuk akun non-CVM lewat jalur protokol yang didokumentasikan, sedangkan akun CVM dilaporkan unsupported secara jujur.

## 2. Kondisi sekarang

### 2.1 Backend — yang nyata dan ter-wire

Endpoint Agent yang terdaftar hanya tujuh dan semuanya berada di grup protected: `GET /agents`, `POST /agents`, `GET /agents/{agentId}`, `POST` dan `GET /agents/{agentId}/versions`, `POST /agents/{agentId}/publish`, dan `PUT /agents/{agentId}/accounts` (`internal/transport/http/router.go:79-85`).

List Agent diperkaya dari binding primary enabled dan `QuotaSnapshot` untuk `AccountLabel` dan `CapacityPercent` (`internal/transport/http/agent_controller.go:14`). Create Agent memvalidasi slug dengan regex dan panjang maksimal 64 serta display name wajib, lalu memulai status `AgentDraft` dan menulis audit `agent.created` (`internal/application/agent_usecase.go:36`).

Create version bersifat append-only. `VersionNo` dihitung dari `len(existing) + 1`. Default yang dipasang adalah `ProviderKey=mock`, `ModelKey=mock-default`, `TimeoutSeconds=900`, `MaxConcurrency=1`, dan `ContextPolicy` berisi `max_messages:30`, lalu `ComputeConfigHash` dihitung (`internal/application/agent_usecase.go:86`). Publish membuka transaksi, memeriksa kepemilikan versi, menetapkan `active_version_id`, dan mengubah status menjadi `ready` (`internal/adapters/postgres/agent_repository.go:124`). Ini adalah satu-satunya transisi status Agent di kode.

Set bindings memvalidasi setiap akun ada di workspace yang sama, role kosong menjadi fallback, lebih dari satu primary dibalas `ErrConflict`, dan `Enabled` selalu true karena input tidak memiliki field enabled (`internal/application/agent_usecase.go:147`). Repository melakukan replace-all dalam satu transaksi dan unique violation menjadi `ErrConflict` (`internal/adapters/postgres/agent_repository.go:183`). Basis data juga menjamin maksimal satu primary aktif lewat partial unique index (`services/migrations/0012_agent_account_bindings.sql:12-18`).

Tabel pendukung sudah ada. Tabel `agents` memiliki status CHECK delapan nilai dan unique slug per workspace (`services/migrations/0009_agents.sql:2-19`). Tabel `agent_versions` memiliki unique `(agent_id, version_no)` dan FK `active_version_id` (`services/migrations/0010_agent_versions.sql:22-27`). Tabel `agent_skills` dan `agent_version_skills` sudah dibuat pada migrasi 0011 (`services/migrations/0011_agent_skills.sql:2-23`).

Kontrak provider ada sebagai interface. `ExecuteRequest` membawa `AgentVersion`, `SystemPrompt`, dan `UserPrompt`. `ExecutionEvent` memiliki kind `meta`, `token`, `tool_call_req`, `tool_result`, `status`, `done`, dan `error` (`internal/ports/provider.go:52-83`).

Mock benar-benar dapat mengeksekusi di level adapter. Prompt kosong menjadi error. Balasan di-chunk 12 karakter menjadi event token, lalu event done membawa usage. Cancel adalah no-op yang mengembalikan nil. Capabilities mock melaporkan stream dan cancel true (`internal/adapters/providers/mock/mock.go:54`).

Muse sebagian nyata pada jalur koneksi. Connect dan HealthCheck berjalan lewat `authCheck` ke `/api/auth/check` dan pengambilan quota (`internal/adapters/providers/muse/muse.go:85-172`). Bagian eksekusi chat belum nyata.

Hanya ada satu test Go bertema Agent, yaitu stabilitas config hash (`internal/domain/domain_test.go:26-37`). Tidak ada test untuk usecase Create, CreateVersion, Publish, SetBindings, controller, maupun repository Agent (`internal/domain/domain_test.go:26-37`).

### 2.2 Backend — yang stub atau belum ada

Muse `Execute` hanya mengembalikan error `not yet implemented` dan `Cancel` hanya mengembalikan error yang sama (`internal/adapters/providers/muse/muse.go:174-180`). Capabilities Muse melaporkan `SupportsStream=false`, `SupportsToolCalls=false`, dan `SupportsCancel=false` dengan hanya health check true (`internal/adapters/providers/muse/muse.go:75-83`).

Tidak ada dispatch eksekusi yang terjangkau HTTP. `AgentUseCase` hanya bergantung pada `AgentRepository`, `AccountRepository`, dan `AuditService` tanpa `ProviderAdapter` (`internal/application/agent_usecase.go:17-25`). Pencarian `.Execute(` di internal kosong selain definisi interface dan badan adapter. Tidak ada route test, execute, stream, SSE, PATCH, DELETE, clone, heartbeat, skills, atau tools (`internal/transport/http/router.go:79-85`).

Skill belum berfungsi selain tabel migrasi. Tidak ada struct domain Skill, method port, usecase, DTO, atau route skill (`services/migrations/0011_agent_skills.sql:2-23`). Interface `AgentRepository` hanya memiliki Create, Get, List Agent, Create, Get, List, Publish Version, dan Replace atau List Bindings tanpa Update, Delete, Clone, atau Heartbeat (`internal/ports/agent_repository.go:12-26`).

Status Agent `idle`, `busy`, `degraded`, `error`, `disabled`, dan `archived` hanya konstanta domain dan CHECK basis data (`internal/domain/agents.go:15-24`). Tidak ada transisi untuk status-status itu selain draft dan ready. API version tidak mengekspos temperature, max output tokens, fallback policy, tool policy, context policy, dan system instruction tidak dikembalikan pada response (`internal/transport/http/agent_dto.go:40-57`).

### 2.3 Frontend — yang berfungsi

Route Agent hanya ada dua, yaitu `/agents` dan `/agents/new`, tanpa route edit atau detail (`apps/web/src/App.tsx:29-30`).

List berfungsi dengan memanggil `/agents` dan `/accounts`, filter client-side untuk all, online, paused, dan draft, pencarian dari query URL, pagination enam item per halaman, dan toggle grid atau table (`apps/web/src/pages/Agents.tsx:32-53`, `apps/web/src/pages/Agents.tsx:99-174`).

Create wizard satu halaman menampilkan stepper Identitas, Akun Muse, Persona, dan MCP & Skill, tetapi semua kartu selalu dirender dalam satu form yang sama (`apps/web/src/pages/AgentWizard.tsx:8`, `apps/web/src/pages/AgentWizard.tsx:85-137`). Create & Connect berurutan membuat agent, version dengan provider dan model mock yang di-hardcode, publish, lalu opsional satu binding primary (`apps/web/src/pages/AgentWizard.tsx:47-62`). Simpan Draft hanya memanggil `POST /agents` tanpa version, publish, atau binding (`apps/web/src/pages/AgentWizard.tsx:34-45`).

Modal versi baru mengirim persona dan system instruction dengan provider dan model mock yang di-hardcode (`apps/web/src/pages/Agents.tsx:186-193`). Publish mengambil versi pertama dari GET versions lalu memanggil publish (`apps/web/src/pages/Agents.tsx:66-74`). Binding multi-akun primary dan fallback berfungsi dari modal Agents dengan `PUT /agents/{id}/accounts`, tetapi priority selalu 0 dan binding lama tidak di-prefill (`apps/web/src/pages/Agents.tsx:76-87`).

### 2.4 Frontend — yang mati atau belum ada

Edit agent existing tidak ada. Pause dan resume disabled dengan label M2. Menu Lainnya disabled. Open chat hanya menavigasi ke `/conversations` yang masih `ComingSoon` milestone M2 (`apps/web/src/pages/Agents.tsx:165-170`, `apps/web/src/App.tsx:32-39`, `apps/web/src/pages/ComingSoon.tsx:5-13`).

Streaming belum ada karena tidak ada halaman chat eksekusi. Gateway Node berupa select disabled. Chip GitHub MCP, Slack MCP, dan Skill Base masih tampilan mati untuk M4 dan P2 (`apps/web/src/pages/AgentWizard.tsx:108-122`).

Tab Agent Terhubung di Accounts hanya membaca `GET /accounts/{id}/bindings` dan menampilkannya read-only. Tidak ada bind atau unbind dari halaman Accounts (`apps/web/src/pages/Accounts.tsx:67-74`). Aksi unlink dan hapus di Accounts memutus sesi akun provider, bukan melepas binding agent ke akun (`apps/web/src/pages/Accounts.tsx:130-133`).

## 3. Flow Agent target dan flow referensi

### 3.1 Prinsip identitas target

Agent adalah persona dan konfigurasi versioned. Account adalah koneksi provider. Runtime adalah satu run. Room adalah konteks kolaborasi dan membership (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:6-12`).

Identitas agent berupa persona, system instruction, dan tool policy diinjeksi sebagai system prompt atau developer message. Identitas account berupa session, cookie, atau auth token dipegang adapter dan vault. Satu account boleh dipakai banyak agent sesuai concurrency policy. Satu agent boleh memiliki banyak account sebagai primary dan fallback. Setiap eksekusi memakai satu pasangan `(account, agent_version)` yang eksplisit dan tercatat (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:9-14`).

Schema final merumuskan ini sebagai `agent_versions` immutable setelah publish, `agent_version_skills` yang terikat per versi, `agent_tool_bindings` per `agent_version_id`, dan `agent_account_bindings` dengan maksimal satu primary aktif (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:188-238`, `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:152-165`). Tidak ada tabel session terpisah. Runtime direpresentasikan sebagai `tasks`, lalu `task_runs`, lalu `run_events` (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:15-55`).

### 3.2 Flow create, version, dan publish target

1. Owner membuat workspace dan menghubungkan akun Muse lewat metode yang diizinkan. Sistem melakukan health check dan menyimpan secret ke vault. Owner membuat agent dari template Manager, R&D, Product, atau QA, lalu mengikat akun dan model ke agent (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:141-147`).
2. Agent dibuat sebagai draft dengan display name, slug, avatar, persona, role, binding, model, instruction, skills, tool policy, concurrency limit, timeout, dan fallback (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:50-56`).
3. Perubahan konfigurasi menghasilkan versi baru. Versi yang sudah dipublish tidak diubah (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:53-54`, `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:188-213`).
4. Publish menetapkan versi aktif. Status Agent yang direncanakan adalah draft, ready, idle, busy, degraded, error, disabled, dan archived (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:53-54`). Status entity Agent berbeda dari lifecycle runtime pada bab 3.4.
5. Dry-run dan test prompt tersedia sebelum publish atau sesudah publish tanpa side effect tool (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:50-56`).

Endpoint target final adalah `GET` dan `POST /agents`, `GET`, `PATCH`, dan `DELETE /agents/{id}`, `POST /agents/{id}/clone`, `GET` dan `POST /agents/{id}/versions`, `POST /agents/{id}/publish`, `POST /agents/{id}/test`, `POST /agents/{id}/heartbeat`, `GET /agents/{id}/tasks`, `logs`, dan `metrics`, serta `PUT /agents/{id}/accounts`, `skills`, dan `tools` (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:86-107`).

### 3.3 Flow bind target

Binding ditambah lewat flow otorisasi resmi. Sistem mendukung health check, reconnect, disable, unlink, rotate manual, dan policy. Satu atau lebih account diikat ke agent sebagai primary dan fallback. Credential disimpan di vault terenkripsi dan UI hanya melihat metadata termask (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:58-64`).

Resolusi binding bersifat deterministik. `workspace_concurrency`, `agent.max_concurrency`, dan `account_concurrency` default 1 untuk provider tanpa sesi paralel menjadi cap. Primary aktif dipilih lebih dahulu. Fallback hanya dipakai sesuai fallback policy dan priority bila primary gagal dengan alasan sah, bukan untuk menghindari quota atau rate limit (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:117-120`).

Secret hanya berupa ciphertext envelope di `secret_references` dengan `secret_type='muse_cookie'`. Kolom plaintext tidak ada. Ciphertext tidak pernah dikirim ke frontend, log, trace, atau event (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:105-124`).

### 3.4 Flow execute, stream, approval, dan cancel target

Lifecycle runtime target adalah Queued, Validating, WaitingApproval bila policy mensyaratkan approval, Running, Streaming, lalu Succeeded, Failed, atau Cancelled. Failed dapat di-retry sebagai attempt baru yang kembali ke Queued (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:47-63`). Dokumen implementasi runtime memakai label yang hampir sama dengan Streaming kembali ke Running berlabel `tool result event` (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:83-99`).

Langkah eksekusi target adalah sebagai berikut.

1. Claim run lease secara atomik dengan heartbeat (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:101-111`).
2. Muat immutable `agent_version`, account binding primary aktif, room membership, dan tool bindings (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:104-105`).
3. Validasi permission, quota, concurrency cap, dan provider health (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:65-74`).
4. Bangun context snapshot dengan ACL dan budget. Muat hanya konteks room dan file reference yang diizinkan. Terapkan `max_messages`, `max_files`, dan `include_room_summary`. Simpan `config_hash` dan input reference untuk audit (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:166-172`).
5. Evaluasi approval policy. Bila perlu approval, run masuk WaitingApproval dan berhenti sebelum eksekusi sensitif (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:101-111`).
6. Panggil adapter dan terima stream event ternormalisasi `meta`, `token`, `tool_call_req`, `tool_result`, `status`, `done`, dan `error` (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:44-59`).
7. Tool call diteruskan ke MCP Gateway dan approval gate. Tool tidak dieksekusi langsung dari prompt (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:108-110`, `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:161-169`).
8. Persist event secara incremental via outbox dengan urutan terjaga per run (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:101-111`).
9. Finalisasi state, release lease, catat usage saat event done, dan update agent presence. Heartbeat bukan klaim kapasitas (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:190`).

Cancel memakai context cancellation dan kontrak `Capabilities.SupportsCancel` pada `ProviderAdapter.Cancel` (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:22-38`). Cancel yang diminta harus dipersisten agar crash-safe. Timeout berlaku per run dan per request (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:178-182`). Retry hanya untuk kegagalan transient dengan exponential backoff, jitter, max attempts default 3, dan Retry-After yang dihormati tanpa rotasi akun atau IP untuk evasi (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:178-182`).

Approval target bersifat polymorphic dengan `resource_type` berupa run, tool invocation, atau workflow run. Statusnya adalah pending, approved, rejected, expired, dan cancelled (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:360-376`). MCP deny-by-default berarti tool harus masuk allowlist agent version, divalidasi schema, dibatasi timeout dan ukuran dan jumlah call, dan diblokir dari localhost, IP privat, link-local, serta metadata endpoint kecuali dinyatakan eksplisit (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:38-40`, `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:161-169`).

Streaming ke client target memakai WebSocket dengan handshake `POST /ws/ticket` sekali pakai berTTL sekitar 30 detik, lalu connect `/api/v1/ws?ticket=`. Envelope membawa `id`, `type`, `workspace_id`, `resource`, `sequence`, `occurred_at`, `correlation_id`, dan `data`. Event run meliputi started, progress, output delta, completed, failed, dan cancelled (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:234-277`). Endpoint run target meliputi `POST /tasks/{id}/run`, `cancel`, dan `retry`, `GET /runs/{runId}`, `GET /runs/{runId}/events`, serta `POST /runs/{runId}/cancel` dan `approve` (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:136-159`).

Mode multi-agent target meliputi parallel dispatch, sequential review, A2A relay, dan mention routing (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:78-124`). Relay A2A membawa `message_id`, `correlation_id`, `task_id`, `room_id`, sender dan recipient agent, intent, hop count, max hops, TTL, dan payload reference. Hop yang melewati batas ditolak. Pesan kedaluwarsa tidak dieksekusi. `message_id` di-dedupe. Agent tidak boleh menaikkan permission penerima. Secret tidak boleh di-relay (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:89-115`).

### 3.5 Flow referensi Muse — jalur protokol lightweight

Referensi menjalankan Muse dalam dua jalur. Jalur pertama adalah protokol lightweight yang dipakai direct chat Muse dan grup bila protokol diizinkan. Jalurnya adalah cookie dari profil webview per akun, lalu `auth_check`, lalu wake dan lease VM serta token dan notary, lalu Noise WebSocket, lalu subscribe delta stream dan chat stream, lalu event `delta.text_append` mengalir sebagai streaming (`src-tauri/src/protocol_muse.rs:136-168`, `src-tauri/src/protocol_muse.rs:2094-2151`).

Detail protokol referensi adalah sebagai berikut.

- Konstanta origin adalah `https://muse.ai`. WebSocket default adalah `wss://hatch.metaaivm.com/v1/noise`. Pattern adalah `Noise_XX_25519_AESGCM_SHA256`. Cache kredensial berTTL 240 detik (`src-tauri/src/protocol_muse.rs:20-28`).
- `auth_check` melakukan POST ke `/api/auth/check` dengan cookie header. Respons 401 atau 403 atau `ok` bukan true menjadi `NeedsAuth`. Error jaringan atau parse menjadi `FallbackWebView` (`src-tauri/src/protocol_muse.rs:136-168`).
- `fetch_gateway_creds` melakukan wake lalu lease VM, membutuhkan status assigned, gateway URL, dan vmId atau vmName (`src-tauri/src/protocol_muse.rs:530-581`). Token gateway diambil dari `/api/hatch/token` (`src-tauri/src/protocol_muse.rs:583-598`).
- Kredensial di-cache per hash SHA256 dari cookie dan proxy selama 240 detik (`src-tauri/src/protocol_muse.rs:800-833`).
- Koneksi Noise memakai `snow` sebagai initiator XX dengan Msg1, Msg2, Msg3, lalu transport mode stateless (`src-tauri/src/protocol_muse.rs:1492-1546`).
- Subscribe memakai `delta_stream:true`. Stream request membawa items, node id UUID baru, dan capabilities delta stream (`src-tauri/src/protocol_muse.rs:2094-2151`).
- Event `delta.text_append` di-append ke teks balasan dan diteruskan ke progress channel dengan throttle (`src-tauri/src/protocol_muse.rs:1656-1679`).
- Approval pada referensi diputuskan lewat koneksi Noise baru ke service sentinel, lalu streaming dilanjutkan (`src-tauri/src/protocol_muse.rs:2154-2245`).

Pemilihan akun pada referensi memakai `AccountKey(provider_id, uuid)` yang menentukan profil webview, cookie, proxy, thread binding, dan transport per akun. Untuk Muse tidak ada konsep memilih agent. Satu akun adalah satu responden dan konteks dibangun manual dengan batas pesan dan snippet yang terpotong (`src-tauri/src/session_manager.rs:11280-11304`). Ini berbeda dari Muse Lab yang memisahkan Agent dari Account secara eksplisit.

### 3.6 Flow referensi Muse — jalur WebView DOM dan hambatan CVM

Jalur kedua adalah WebView DOM yang dipakai grup dan mode non-lightweight. Satu child webview dibuat per akun dengan profile directory `profiles/<uuid>`. Binding profil diverifikasi sebelum cookie dipakai agar akun tidak tertukar (`src-tauri/src/session_manager.rs:7653-7677`, `src-tauri/src/platform.rs:1025-1109`). JS injeksi mengisi composer memakai `execCommand insertText`, lalu mengklik tombol kirim (`src-tauri/src/session_manager.rs:2920-2954`). Hasil di-poll tiap 450 ms dari DOM (`src-tauri/src/session_manager.rs:24415-24492`).

Probe referensi menyadap fetch `/api/auth/check` lewat init script dan menjalankan identity probe berkala untuk status login dan identitas (`src-tauri/src/session_manager.rs:347-399`, `src-tauri/src/session_manager.rs:19662-19696`).

Hambatan keras pada referensi adalah CVM. Noise WebSocket hanya lolos untuk VM non-CVM. `notary_token` berprefix `delegation.` ditolak menjadi `FallbackWebView` dengan pesan CVM harus lewat web (`src-tauri/src/protocol_muse.rs:600-626`). Handshake yang Msg2-nya mengandung substring `confidential` juga ditolak menjadi `FallbackWebView` (`src-tauri/src/protocol_muse.rs:1492-1546`). Pada direct chat referensi, `FallbackWebView` berakhir sebagai Error, bukan pengiriman DOM otomatis. Fallback DOM hanya nyata pada jalur grup (`src-tauri/src/session_manager.rs:12203-12254`, `src-tauri/src/session_manager.rs:23433-23471`).

Yang dapat ditransfer ke Muse Lab adalah pola outcome, rantai cookie ke auth check ke wake dan lease dan token dan notary, cache kredensial 240 detik per hash cookie dan proxy, subscribe delta stream dengan `delta.text_append` sebagai sumber streaming, approval decide dan resume, verifikasi binding profil sebelum memakai cookie akun, dan toggle lightweight sebagai pemisah mode. Yang tidak dapat ditransfer langsung adalah injeksi DOM dan polling WebView karena khusus desktop Tauri dan rapuh terhadap perubahan UI. Implementasi Noise dan protobuf berbasis crate `snow` juga perlu porting setara di Go.

## 4. Gap analysis

Tabel berikut membandingkan target dengan kondisi sekarang. Kolom terakhir menunjuk epic pada bab 6 yang menutup gap tersebut.

| # | Area | Target | Sekarang | Epic |
|---|---|---|---|---|
| G-A1 | CRUD Agent | List, create, get, patch, delete atau archive, clone, heartbeat (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:86-107`) | Hanya list, create, get (`internal/transport/http/router.go:79-85`) | EP-01 |
| G-A2 | Versioning | Immutable per versi dengan skill dan tool terikat per `agent_version_id`, `config_hash` lengkap (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:188-238`) | Append-only dan hash parsial tanpa temperature dan policy (`internal/application/agent_usecase.go:86`, `internal/domain/agents.go:67`) | EP-01 |
| G-A3 | Skill dan Persona | `agent_skills` versioned dan `agent_version_skills` M2M, persona sebagai field versi untuk MVP (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:215-238`) | Hanya migrasi 0011 tanpa kode Go (`services/migrations/0011_agent_skills.sql:2-23`) | EP-01 |
| G-A4 | Binding | Maks 1 primary aktif, fallback deterministik, enabled dapat dikontrol (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:152-165`) | Replace-all jalan, tetapi enabled selalu true dan priority dari UI selalu 0 (`internal/application/agent_usecase.go:147`, `apps/web/src/pages/Agents.tsx:76-87`) | EP-02 |
| G-A5 | Eksekusi | Dispatch via task dan run dengan lease, context snapshot, dan provider behind interface (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:101-111`) | Tidak ada caller Execute dan tidak ada route eksekusi (`internal/application/agent_usecase.go:17-25`) | EP-03 |
| G-A6 | Streaming | Event ternormalisasi persisten di `run_events` dan dipancarkan via WebSocket ticket dengan replay (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:234-277`) | Mock menghasilkan event di memori saja dan tidak ada WebSocket (`internal/adapters/providers/mock/mock.go:54`) | EP-04 |
| G-A7 | Approval | Polymorphic untuk run, tool invocation, dan workflow run (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:360-376`) | Tidak ada tabel, usecase, atau route approval untuk Agent (`internal/transport/http/router.go:79-85`) | EP-05 |
| G-A8 | Tool policy | `agent_tool_bindings` per versi, deny-by-default, limits dan approval mode (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:397-423`) | Selesai di EP-05 (katalog, binding per versi, gateway deny-by-default); probe, discovery, secret vault, dan test live menyusul di lanjutan MCP — lihat Dev Agent Record | EP-05 |
| G-A9 | Multi-agent | Room, mention tervalidasi, A2A dengan hop, TTL, dan dedupe (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:89-124`) | `/conversations` masih ComingSoon M2 (`apps/web/src/App.tsx:32-39`) | EP-06 |
| G-A10 | Muse nyata | Execute dan stream via Noise WS untuk akun non-CVM, CVM unsupported jujur (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:85-105`) | Execute dan Cancel stub, capabilities false (`internal/adapters/providers/muse/muse.go:174-180`) | EP-07 |
| G-A11 | Frontend Agent | Detail dan edit, test atau dry-run, chat dan streaming, skill manager, binding dari Accounts | List dan create jalan, edit dan chat mati, binding Accounts read-only (`apps/web/src/pages/Accounts.tsx:67-74`) | EP-08 |
| G-A12 | Lifecycle status | Transisi draft, ready, idle, busy, degraded, error, disabled, archived terdefinisi (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:53-54`) | Hanya draft dan ready yang pernah di-assign (`internal/domain/agents.go:15-24`) | EP-01, EP-09 |
| G-A13 | Testing | AC teruji lintas tenant, secret leak, restart recovery, dan concurrency (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:96-102`) | Hanya satu test config hash (`internal/domain/domain_test.go:26-37`) | EP-09 dan semua epic |

Gap historis yang dicatat dokumen pendukung selaras dengan tabel ini. Persona dan Skill belum versioned adalah G-01 HIGH. Endpoint Persona, Skill, Approval, dan Vault belum ada adalah G-05 HIGH. Identitas Agent versus Account pada provider call belum didefinisikan adalah G-14. Approvals run-only harus menjadi polymorphic adalah G-03 atau C-01. Semantik binding tumpang tindih adalah DB-08. Batas ledakan MCP belum ada adalah G-17 HIGH (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:12-28`, `docs/review-and-implementation/MASTER_AUDIT_REPORT.md:161-176`).

## 5. Prinsip dan keputusan terbuka

### 5.1 Prinsip yang tidak boleh dilanggar

1. Account bukan Agent, Room bukan Process, dan Runtime adalah satu run. Agent adalah persona dan konfigurasi versioned yang terpisah dari koneksi provider (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:6-12`).
2. `AgentVersion` yang sudah dipublish bersifat immutable. Perubahan menghasilkan versi baru (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:188-213`).
3. Setiap eksekusi memuat satu `agent_version` immutable bersama satu account binding eksplisit dan mencatat keduanya (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:9-14`).
4. Status Agent berbeda dari runtime lifecycle. Draft sampai archived adalah status entity. Queued sampai Cancelled adalah status run (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:53-54`, `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:47-63`).
5. Secret hanya ciphertext envelope. Plaintext tidak pernah ke frontend, log, trace, atau event (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:105-124`).
6. `workspace_id` ada pada semua tabel tenant dan semua query Agent (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:3-9`).
7. MCP deny-by-default. Tool hanya jalan bila terikat ke agent version yang aktif, lolos validasi schema, batas ukuran, timeout, dan jumlah call, serta lolos egress policy (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:161-169`).
8. Cancel memakai context dan `Capabilities.SupportsCancel`. Adapter yang tidak mendukung cancel harus melaporkannya secara jujur (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:22-38`).
9. Streaming adalah event ternormalisasi `ExecutionEvent`, bukan teks mentah provider (`internal/ports/provider.go:52-83`).
10. Integrasi Muse hanya lewat jalur resmi atau didukung. Bila tidak tersedia, statusnya unsupported atau manual, tanpa mengarang endpoint dan tanpa teknik evasi (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:209-212`).

### 5.2 Keputusan yang sudah resolved

OD-01 resolved ke jalur cookie `muse.ai` menuju Hatch Noise WebSocket tanpa API publik. Pattern adalah `Noise_XX_25519_AESGCM_SHA256` dengan protobuf ke `wss://hatch.metaaivm.com/v1/noise`, dan eksekusi wajib berada di backend Go (`docs/review-and-implementation/OPEN_DECISIONS.md:7-13`, `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:9-14`).

OD-02 resolved ke vault envelope di PostgreSQL. Cookie disimpan sebagai ciphertext AES-256-GCM di `secret_references` dengan KEK di luar DB (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:182-189`).

Persona sebagai field di `agent_versions` untuk MVP tanpa tabel personas terpisah adalah default OD-09 (`docs/review-and-implementation/OPEN_DECISIONS.md:17-36`). Tabel personas terpisah hanya P1 bila reuse lintas agent dibutuhkan (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:108-119`).

### 5.4 Keputusan eksekusi EP-01 (dieksekusi 2026-12-09)

- UUID: tetap `gen_random_uuid()` (UUIDv4) sesuai semua migrasi existing. Klaim UUIDv7 di FINAL_DATABASE_DESIGN tidak diterapkan; menggantinya adalah migrasi massal di luar EP-01.
- Body API: didefinisikan sekarang di `internal/transport/http/agent_dto.go` (updateAgent, cloneAgent, skill, updateSkill, setVersionSkills, testAgent). `PUT /agents/{id}/skills` membawa `version_id` eksplisit sesuai opsi S103.
- Lifecycle Agent: state diagram diwujudkan sebagai `AgentStatus.CanTransition` di `internal/domain/agents.go`, teruji unit. Publish memvalidasi transisi ke ready; archive terminal.
- RBAC: tetap satu `authMiddleware` untuk semua endpoint protected. Join permission Owner/Admin per endpoint belum diterapkan di epic mana pun.

### 5.3 Keputusan yang masih terbuka dan harus diselesaikan sebelum epic terkait dimulai

- OD-03 browser automation dan CVM masih terbuka atau ditunda. Akun CVM tidak dapat memakai protokol. Capabilities wajib `supportsChat=false` untuk akun CVM. Fallback WebView hanya boleh lewat security review terpisah (`docs/review-and-implementation/OPEN_DECISIONS.md:7-13`, `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:85-105`).
- Identitas Agent versus Account pada provider call rinci masih menjadi gap G-14 dan audit A5. Prinsipnya sudah tertulis pada bab 3.1, tetapi bentuk injeksi per provider belum dispesifikasikan (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:16-28`, `docs/review-and-implementation/MASTER_AUDIT_REPORT.md:201-220`).
- Request dan response body wajib untuk create, versions, publish, test, emulate, serta PUT accounts, skills, dan tools belum dirinci. Katalog final hanya memberi endpoint, permission, dan idempotency (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:86-107`).
- Transisi lifecycle Agent dari draft sampai archived belum memiliki state diagram atau aturan transisi. Diagram yang ada adalah lifecycle run (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:47-63`).
- Penomoran task M5 berbeda antar dokumen. Plan memakai M5-01 sampai M5-05 generik, sedangkan feasibility memakai M5-01 sampai M5-10 rinci (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:220-250`, `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:234-247`). Plan ini memakai penomoran feasibility yang rinci sebagai acuan EP-07 dan menyebutkannya eksplisit.
- Inkonsistensi permission RBAC pada FINAL_API perlu keputusan. Catatan single-user dan single-workspace tanpa RBAC bertabrakan dengan kolom permission Owner dan Admin pada tabel endpoint (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:60-84`).
- Pilihan UUIDv7 pada klaim konvensi bertabrakan dengan `gen_random_uuid()` sebagai UUIDv4 pada implementasi PK (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:3-9`). Keputusan migrasi harus dipilih sekali sebelum EP-01 menyentuh skema baru.

## 6. Epics

Urutan epic mengikuti milestone M1 sampai M5. M1 adalah registry, versioning, dan binding. M2 adalah task, run, dan stream. M3 adalah multi-agent dan approval. M4 adalah approval tools sensitif. M5 adalah binding Muse nyata dan concurrency yang aman (`muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md:24-57`). Hampir semua task tertulis berprioritas P0 kecuali dashboard M1-07 P1 dan cancel atau retry M2-09 P1. Audit menilai P0 untuk security, tenant, durable, dan MCP baseline, P1 untuk orchestration, workflow, approval, dan backup, serta P2 untuk canvas, knowledge, marketplace, dan desktop (`docs/review-and-implementation/MASTER_AUDIT_REPORT.md:93-105`).

| Epic | Judul | Milestone | Dependensi | Exit outcome |
|---|---|---|---|---|
| EP-01 | Registry Agent Versioned dan Skill Versioned | M1 | Keputusan UUID dan body API | Agent dibuat, diedit via versi baru, diarsipkan, diklon, dan skill terikat per versi |
| EP-02 | Binding Agent-Account Deterministik dan Egress | M1 dan M5 | EP-01 | Satu primary aktif, fallback deterministik, egress policy eksplisit |
| EP-03 | Runtime Durable: Task, Run, Worker, dan Outbox | M2 | EP-01, EP-02 | Submit task mock berjalan, restart worker memulihkan run tanpa duplicate |
| EP-04 | Streaming, Cancel, dan Retry Ternormalisasi | M2 | EP-03 | Event berurutan di `run_events`, WebSocket replay, cancel crash-safe |
| EP-05 | Approval dan Tool Policy MCP Deny-by-Default | M3 dan M4 | EP-03 | Aksi sensitif menunggu approval polymorphic, tool di luar allowlist ditolak |
| EP-06 | Multi-Agent: Room, Mention, dan A2A Relay | M3 | EP-03, EP-04, EP-05 | Empat agent mock kolaborasi traceable sebagai child runs |
| EP-07 | Provider Muse Nyata via Noise WS Non-CVM | M5 | EP-03, EP-04, EP-02, dokumentasi CVM | Execute dan stream nyata untuk akun non-CVM, CVM unsupported jujur |
| EP-08 | Frontend Agent Lengkap | M1 sampai M3 bertahap | API epic terkait | Detail dan edit, test, chat streaming, dan binding dua arah berfungsi |
| EP-09 | Observability, Audit, Usage, dan Hardening QA | M1 sampai M6 | Semua epic | Logs, metrics, usage, audit, dan gate QA per epic terpenuhi |

Urutan wajib adalah EP-01 dan EP-02 lebih dahulu, lalu EP-03, lalu EP-04 dan EP-05 secara bergantian, lalu EP-06, dengan EP-07 berjalan sebagai feasibility paralel setelah EP-03 siap dan EP-08 menyusul tiap API yang stabil. EP-09 bukan epic terakhir yang dikerjakan sekali jalan. EP-09 menempel pada setiap epic sebagai syarat keluar.

## 7. Stories per epic dengan acceptance criteria teruji

Setiap acceptance criteria ditulis sebagai Given, When, Then yang dapat diuji otomatis atau manual terstruktur. Prioritas memakai P0, P1, dan P2 dari dokumen sumber.

### EP-01 — Registry Agent Versioned dan Skill Versioned

Sumber target: M1 exit outcome membuat agent dan bind mock account tanpa secret leakage (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:11-20`). Task P0 yang relevan adalah migrasi agents, agent_versions, skills, dan bindings, registry plus immutable version plus publish, dan binding service (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:65-90`).

#### S101 — Lengkapi CRUD Agent: PATCH, archive, clone (P0)

Given workspace dengan agent ready, When client memanggil `PATCH /agents/{id}` dengan display name baru, Then response mengembalikan agent yang sama dengan display name baru dan slug tidak berubah kecuali diminta eksplisit dengan validasi unik per workspace.

Given agent ready, When client memanggil `DELETE /agents/{id}` sebagai archive, Then `archived_at` terisi, list default tidak menampilkannya, dan get eksplisit mengembalikan status archived.

Given agent sumber dengan versi aktif, When client memanggil `POST /agents/{id}/clone` dengan slug tujuan, Then agent baru dibuat dalam status draft dengan versi yang disalin sebagai draft baru dan tanpa binding yang menunjuk akun yang sudah tidak diizinkan.

Dependensi: keputusan body API pada bab 5.3. Test: unit usecase, integrasi repository dengan testcontainers Postgres, dan tes konflik slug.

#### S102 — Perketat immutable version dan config hash lengkap (P0)

Given versi yang sudah dipublish, When ada upaya memperbarui baris versi itu lewat API atau repository, Then operasi ditolak dan isi versi tidak berubah.

Given dua payload versi identik termasuk temperature, fallback policy, tool policy, context policy, dan egress ref, When hash dihitung dua kali, Then `config_hash` sama. Given satu field policy berubah, When hash dihitung ulang, Then hash berubah. Ini menutup kelemahan hash sekarang yang tidak mencakup temperature dan policy jsonb (`internal/domain/agents.go:67`).

Given dua create version bersamaan untuk agent yang sama, When keduanya selesai, Then `version_no` unik terpenuhi tanpa duplikat dan tanpa error yang bocor sebagai 500 mentah. Ini menutup risiko `len(existing)+1` pada kode sekarang (`internal/application/agent_usecase.go:86`, `services/migrations/0010_agent_versions.sql:22-27`).

#### S103 — Skill versioned CRUD dan binding per versi (P0)

Given workspace tanpa skill, When client membuat skill lewat `POST /skills` dengan content reference non-executable, Then skill tersimpan sebagai draft dan dapat diaktifkan menjadi active.

Given agent version draft, When client menghubungkan skill lewat `PUT /agents/{id}/skills` atau endpoint versi setara, Then relasi `agent_version_skills` tercipta per `agent_version_id` dengan enabled dan config. Given versi dipublish, When daftar skill versi aktif dimuat untuk eksekusi, Then hanya skill dari versi yang membeku yang ikut, bukan skill agent terkini.

Menolak skill executable yang diklaim sebagai konten aman bila content reference bukan reference yang diizinkan. Menutup G-01 dan G-A3 (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:215-238`).

#### S104 — Persona MVP sebagai field versi dan lifecycle Agent terdefinisi (P0)

Given MVP, When persona dibuat, Then persona tersimpan sebagai field pada `agent_versions` dan tidak memerlukan tabel personas terpisah, sesuai OD-09 (`docs/review-and-implementation/OPEN_DECISIONS.md:17-36`).

Given transisi status Agent yang diusulkan, When transisi tidak ada dalam state diagram yang disepakati pada bab 5.3, Then `CanTransition` menolak dan audit mencatat percobaan. Given transisi sah, Then status berubah dan event `agent.status.changed` diteruskan. Status yang harus didefinisikan adalah draft, ready, idle, busy, degraded, error, disabled, dan archived (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:53-54`, `internal/domain/agents.go:15-24`).

#### S105 — Test dan dry-run Agent (P0)

Given agent dengan versi aktif dan binding mock, When `POST /agents/{id}/test` dipanggil dengan prompt uji dan tanpa tool sensitif, Then hasil test mengembalikan event ternormalisasi dan usage mock tanpa membuat task permanen dan tanpa side effect tool.

Given agent tanpa binding aktif, When test dipanggil, Then response adalah validation error yang menjelaskan binding hilang, bukan panic atau stub.

Catatan: detail AC publish, test, dan dry-run pada dokumen sumber dinyatakan kurang detail (`docs/review-and-implementation/MASTER_AUDIT_REPORT.md:72-91`). Story ini sengaja menuliskan AC yang lebih rinci agar dapat diuji, dan kerinciannya harus disahkan pada review epic.

### EP-02 — Binding Agent-Account Deterministik dan Egress

Sumber target: binding primary dan fallback deterministik adalah AC M1 dengan exit cross-tenant QA-001 dan QA-002 serta secret leak QA-015 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:96-102`).

#### S201 — Binding dengan enabled dan priority eksplisit (P0)

Given agent dengan dua akun, When client melakukan `PUT /agents/{id}/accounts` dengan satu primary enabled dan satu fallback enabled dengan priority lebih besar, Then resolusi mengembalikan primary pertama. Given primary dinonaktifkan lewat enabled false, When resolusi dipanggil, Then fallback dengan priority terkecil yang enabled yang dipilih.

Given upaya menetapkan dua primary enabled untuk agent yang sama, When request diproses, Then response adalah conflict dan binding lama tidak berubah. Basis data juga harus menolak melalui partial unique index (`services/migrations/0012_agent_account_bindings.sql:12-18`, `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:152-165`). Ini menutup kelemahan enabled yang selalu true sekarang (`internal/application/agent_usecase.go:147`).

Given account dari workspace lain, When binding dicoba, Then request ditolak sebagai tidak ditemukan atau invalid input tanpa membocorkan keberadaan akun lintas workspace.

#### S202 — Egress policy eksplisit per akun (P0)

Given akun dengan egress policy `fail_closed=true` dan allowed countries kosong, When health check berjalan dari region yang tidak diizinkan, Then status koneksi menjadi degraded dan eksekusi ditolak sebelum provider dipanggil. Given policy mengizinkan region asal, When health check berjalan, Then status menjadi connected.

Field target adalah `egress_policy` berisi pinned, fail_closed, allowed_countries, expected_asn, dan note (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:130-150`). Versi lama belum memiliki kolom ini (`muse-creative-lab-technical-docs/03_DATABASE_DESIGN.md:59-71`).

#### S203 — Rotate dan archive akun tanpa merusak binding (P0)

Given akun terikat sebagai primary, When `POST /accounts/{id}/rotate` berhasil, Then secret reference menunjuk ciphertext baru dan binding tetap menunjuk akun yang sama. Given `DELETE /accounts/{id}`, Then akun ter-archive lunak, binding yang menunjuknya dinonaktifkan, dan resolusi melewati akun tersebut.

Endpoint rotate dan archive adalah tambahan final di atas katalog lama (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:60-84`).

### EP-03 — Runtime Durable: Task, Run, Worker, dan Outbox

Sumber target: M2 exit outcome adalah submit task, mock stream, dan restart worker tidak menghilangkan run (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:11-20`). AC M2 meliputi stream tersimpan, restart worker pulih tanpa duplicate QA-005 dan QA-006, serta WebSocket reconnect tanpa duplicate UI item QA-020 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142`).

#### S301 — Task dan task_runs dengan versi membeku (P0)

Given agent ready dengan binding primary, When `POST /tasks` dan `POST /tasks/{id}/run` dipanggil dengan idempotency key, Then satu task dan satu run tercipta dengan `agent_version_id` yang membeku pada versi aktif saat itu, `trace_id` terisi, dan status awal queued. Given request yang sama diulang dengan idempotency key yang sama, Then run yang sama dikembalikan tanpa run kedua.

Skema target mewajibkan `agent_version_id` NOT NULL sebagai frozen version pada `task_runs`, dengan `parent_run_id` dan `workflow_run_id` opsional dan lease owner serta expiry untuk recovery (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:316-341`). Tabel `tasks` memiliki mode eksekusi single, parallel, sequential_review, dan a2a_relay (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:295-314`).

#### S302 — Worker lease, heartbeat, dan AgentExecutor (P0)

Given run queued, When worker melakukan claim atomik, Then satu worker menjadi owner lease dan worker lain tidak dapat mengklaim run yang sama. Given lease kedaluwarsa tanpa heartbeat, When worker lain mencoba mengambil alih, Then run dapat dipulihkan sesuai attempt policy tanpa mengeksekusi ulang side effect yang sudah persisten.

Given run diklaim, When AgentExecutor berjalan, Then ia memuat immutable version, binding, membership, dan tool bindings, memvalidasi permission, quota, concurrency, dan health, membangun context snapshot, lalu memanggil adapter (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:101-111`).

#### S303 — Dispatch mock end-to-end via HTTP (P0)

Given mock adapter dengan chat nyata, When task mock dijalankan dari HTTP sampai selesai, Then run berakhir succeeded, output tersimpan, dan usage tercatat. Ini menutup fakta bahwa mock sekarang nyata di adapter tetapi tidak terjangkau HTTP karena tidak ada caller (`internal/adapters/providers/mock/mock.go:54`, `internal/application/agent_usecase.go:17-25`).

Given worker dimatikan di tengah run mock dan dinyalakan lagi, When recovery berjalan, Then run dipulihkan tanpa duplicate side effect dan tanpa kehilangan event yang sudah persisten, sesuai QA-005 dan QA-006 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142`).

#### S304 — Context builder dengan ACL dan budget (P0)

Given room dengan pesan yang tidak diizinkan untuk agent, When context dibangun, Then pesan terlarang tidak masuk snapshot dan tidak diajukan ke provider. Given jumlah pesan dan file melebihi policy, When context dibangun, Then truncation mengikuti `max_messages` dan `max_files` dan `config_hash` snapshot disimpan untuk audit (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:166-172`).

### EP-04 — Streaming, Cancel, dan Retry Ternormalisasi

#### S401 — Persist run_events berurutan dan replay (P0)

Given run yang menghasilkan banyak event token, When events dibaca lewat `GET /runs/{runId}/events`, Then urutan `sequence_no` naik tanpa celah yang tidak dijelaskan dan unique `(run_id, sequence_no)` terjaga (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:343-354`).

Given client terputus lalu reconnect setelah sequence N, When WebSocket dibuka kembali, Then client menerima event setelah N tanpa duplikat item UI, sesuai QA-020 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142`).

#### S402 — WebSocket ticket sekali pakai (P0)

Given user terautentikasi, When `POST /ws/ticket` dipanggil, Then ticket sekali pakai berTTL sekitar 30 detik diterbitkan. Given ticket yang sama dipakai kedua kali atau sudah kedaluwarsa, When connect dicoba ke `/api/v1/ws`, Then koneksi ditolak. Token panjang tidak boleh ada di URL (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:234-277`).

Given subscription ke run milik workspace lain, When koneksi terdaftar, Then event lintas workspace tidak pernah terkirim dan otorisasi per subscription gagal secara eksplisit.

#### S403 — Cancel crash-safe dan retry hanya transient (P1 berdasar plan, naik P0 untuk kontrak)

Prioritas sumber untuk cancel dan retry adalah M2-09 P1 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142`). Kontraknya tetap harus P0 sebelum Muse nyata dibuka karena tanpa cancel yang persisten, run yang dibatalkan dapat hidup lagi setelah crash.

Given run streaming pada provider yang mendukung cancel, When `POST /runs/{runId}/cancel` dipanggil, Then request cancel tersimpan persisten, context dibatalkan, adapter `Cancel` dipanggil bila `SupportsCancel=true`, dan status akhir adalah cancelled. Given provider tidak mendukung cancel, When cancel dipanggil, Then status dilaporkan tidak dapat dibatalkan secara kooperatif dan run ditandai sesuai kebijakan yang disepakati, bukan dilaporkan sukses palsu (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:22-38`).

Given kegagalan transient, When retry berjalan, Then attempt baru dibuat dengan backoff dan jitter maksimal 3 sebagai default. Given kegagalan permanent, Then tidak ada retry otomatis. Retry-After dihormati tanpa rotasi akun atau IP untuk evasi (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:178-182`).

### EP-05 — Approval dan Tool Policy MCP Deny-by-Default

Sumber target: M3 AC meliputi approval pending lalu decide lalu eksekusi mengikuti keputusan pada Scenario 9 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:146-179`). M4 adalah MCP Gateway dan human approval untuk sensitive tools (`muse-creative-lab-technical-docs/10_IMPLEMENTATION_ROADMAP.md:24-57`).

#### S501 — Approval polymorphic dan katalog (P0) — SELESAI di EP-05, lihat Dev Agent Record

Given run yang memerlukan approval, When policy mengevaluasinya, Then record approval tercipta dengan `resource_type=run`, status pending, risk level, dan action summary. Given tool invocation sensitif, When tool diminta, Then approval tercipta dengan `resource_type=tool_invocation` atas resource yang sama. Given workflow run, When approval diminta, Then resource type-nya workflow_run (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:360-376`).

Given approval pending, When `PATCH /approvals/{id}` dengan decision approved dipanggil oleh owner workspace, Then run atau tool yang menunggu melanjutkan sesuai keputusan. Given decision rejected atau kedaluwarsa, Then eksekusi yang menunggu dibatalkan. Given approval dari workspace lain, When dicoba diputuskan, Then ditolak.

Katalog target meliputi `GET /approvals` dengan filter status dan risk, `GET /approvals/{id}`, dan `PATCH /approvals/{id}` (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:136-159`).

#### S502 — Tool bindings per versi dan deny-by-default (P0) — SELESAI di EP-05, lihat Dev Agent Record

Given agent version tanpa tool binding untuk tool X, When model meminta tool X, Then request ditolak sebelum gateway memanggil server mana pun. Given tool terikat dengan approval_mode always, When tool diminta, Then approval pending dibuat lebih dahulu. Given approval_mode never pada tool yang allowlisted, When tool diminta, Then tool dapat berjalan dalam limits yang terikat (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:397-423`).

Tool `enabled` default false pada katalog dan binding per `(agent_version_id, tool_id)` adalah bentuk deny-by-default yang dituju (`docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:397-423`, `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:161-169`).

#### S503 — Explosion limit dan egress tool (P0) — SELESAI di EP-05, lihat Dev Agent Record

Given run dengan batas maksimum call tercapai, When tool call berikutnya tiba, Then call ditolak dan tercatat sebagai pelanggaran policy, bukan dijalankan dengan concurrency tambahan. Given target URL mengarah ke localhost, IP privat, link-local, atau metadata endpoint tanpa izin eksplisit, When gateway mencoba memanggilnya, Then call diblokir.

Ini menutup G-17 HIGH tentang tidak adanya explosion limit MCP (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:16-28`).

### EP-06 — Multi-Agent: Room, Mention, dan A2A Relay

Sumber target: M3 objective adalah kolaborasi multi-agent dan human-in-the-loop. Task P0 meliputi orchestrator parallel, sequential, dan review, A2A router dengan hop, TTL, dedupe, dan loop, context builder ACL dan budget, serta execution tracer (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:146-179`).

#### S601 — Room dan membership agent (P0)

Given owner membuat room dengan member Manager, R&D, Product, dan QA, When task dikirim ke room, Then orchestrator membuat task dan child runs per agent penerima dengan atribusi sumber yang traceable. Given agent dikeluarkan dari room, When mention baru masuk, Then agent tersebut tidak lagi menjadi target (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:66-71`, `muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:149-156`).

#### S602 — Mention routing tervalidasi (P0)

Given pesan berisi `@Manager`, When resolver berjalan, Then target disimpan sebagai daftar agent ID tervalidasi pada metadata pesan, bukan string nama mentah. Given mention ambigu, When resolver tidak dapat memilih satu agent, Then UI meminta pemilihan pengguna dan tidak dispatch dari nama yang tidak tervalidasi (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:119-124`, `docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142`).

#### S603 — A2A relay dengan hop, TTL, dedupe, dan loop detection (P0)

Given relay dengan hop_count mencapai max_hops, When relay berikutnya tiba, Then ditolak dan tercatat. Given TTL kedaluwarsa, Then pesan tidak dieksekusi. Given `message_id` yang sama dikirim dua kali, Then eksekusi hanya terjadi sekali. Given rantai correlation kembali ke agent yang sama dalam pola loop, Then relay dihentikan oleh loop detection (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:89-115`, `docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:146-179`).

Given penerima dengan permission lebih rendah dari pengirim, When payload meminta eskalasi permission, Then eskalasi ditolak. Secret tidak boleh ada dalam payload relay.

#### S604 — Parallel, sequential review, dan aggregator (P0)

Given empat agent mock dengan tugas independen, When dispatch parallel berjalan, Then setiap child run memiliki status sendiri, batas concurrency workspace, account, dan provider dihormati, dan aggregator menghasilkan ringkasan dengan atribusi per agent (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:78-87`).

Given sequential review, When stage pertama selesai, Then stage berikutnya menerima hanya hasil yang sudah disanitasi. Given review gagal, Then revisi berjalan dengan iterasi terbatas dan status child tetap traceable per stage (`muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:78-87`).

Exit epic: empat agent mock berkolaborasi secara traceable sebagai child runs pada Scenario 5 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:146-179`).

### EP-07 — Provider Muse Nyata via Noise WS Non-CVM

Sumber target utama adalah feasibility §13 dengan task rinci M5-03 sampai M5-10 (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:234-247`). Plan generik M5 memakai M5-01 sampai M5-05 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:220-250`). Perbedaan penomoran itu dicatat pada bab 5.3 dan tidak boleh disembunyikan.

#### S701 — Auth cookie ke gateway creds dengan klasifikasi outcome (P0)

Given cookie yang valid, When adapter memvalidasi lewat `auth_check` lalu wake dan lease VM dan token dan notary, Then gateway creds diperoleh dan di-cache per hash cookie dan proxy selama 240 detik. Given `auth_check` mengembalikan 401 atau 403, Then outcome adalah NeedsAuth dan akun ditandai reconnect_required. Given jaringan gagal atau lease belum assigned yang dapat dipulihkan, Then outcome dibedakan antara Retryable dan Permanent sesuai klasifikasi error turn (`docs/review-and-implementation/FEATURE_ADOPTION_ANALYSIS_PART3.md:54-66`).

Rantai referensi yang ditiru adalah cookie, auth_check, wake, lease-vm, token, notary, lalu Noise (`src-tauri/src/protocol_muse.rs:136-168`, `src-tauri/src/protocol_muse.rs:530-626`). Cookie diperoleh dari import manual write-only karena browser tidak dapat menangkap cookie cross-origin `muse.ai` akibat CORS dan SameSite (`docs/review-and-implementation/FEATURE_ADOPTION_ANALYSIS_PART3.md:7-21`).

#### S702 — Noise transport dan chat execute dengan streaming (P0)

Given gateway creds non-CVM, When adapter menjalankan handshake Noise XX dan subscribe delta stream lalu chat stream, Then event `delta.text_append` dipetakan menjadi `ExecutionEvent` kind token secara berurutan dan diteruskan ke `run_events` Muse Lab. Given stream diam tanpa teks sampai deadline, Then outcome fallback atau error yang jujur, bukan teks kosong yang dilaporkan sukses (`src-tauri/src/protocol_muse.rs:1492-1546`, `src-tauri/src/protocol_muse.rs:1930-2092`).

Given adapter Muse saat ini masih stub (`internal/adapters/providers/muse/muse.go:174-180`), story ini hanya dapat ditutup setelah handler handshake dan framing protobuf Go tersedia di belakang `ProviderAdapter` dan lolos contract test. Browser tidak dapat melakukan Noise sehingga eksekusi wajib di backend Go (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:9-14`).

#### S703 — Deteksi CVM dan capabilities jujur (P0, gate wajib)

Given `notary_token` berawalan `delegation.`, When creds diambil, Then akun diklasifikasikan CVM, `supportsChat=false`, dan eksekusi protokol ditolak dengan pesan unsupported yang dapat ditindaklanjuti pengguna menuju web resmi. Given payload Msg2 mengandung substring `confidential`, When handshake berjalan, Then klasifikasi dan penolakan yang sama berlaku (`src-tauri/src/protocol_muse.rs:600-626`, `src-tauri/src/protocol_muse.rs:1492-1546`, `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:85-105`).

Given akun CVM, When UI menampilkan status, Then UI tidak menampilkan tombol execute protokol sebagai tersedia. Fallback WebView tidak dibangun sebagai bagian story ini karena OD-03 masih terbuka dan memerlukan security review terpisah (`docs/review-and-implementation/OPEN_DECISIONS.md:7-13`).

#### S704 — Approval resolve dan resume pada jalur Muse (P0)

Given activity approval pada stream Muse, When approval pending terdeteksi, Then run masuk WaitingApproval Muse Lab. Given approver memutuskan allow_once atau deny, When keputusan dikirim lewat service sentinel dan resume dijalankan, Then streaming dilanjutkan hanya bila keputusan mengizinkan dan run dicatat sebagai resumed (`src-tauri/src/protocol_muse.rs:2154-2245`, `src-tauri/src/protocol_muse.rs:1681-1719`).

#### S705 — Health, quota, concurrency-safe binding, dan feature flag (P0)

Given akun Muse terhubung, When health check dan quota RSC berjalan, Then status dan kapasitas tercermin pada list Agent tanpa membocorkan cookie (`internal/adapters/providers/muse/muse.go:124-172`). Given dua run bersamaan menunjuk akun yang sama dengan `account_concurrency=1`, When scheduler berjalan, Then hanya satu run yang memegang akun dalam satu waktu dan run lain menunggu atau dijadwalkan ulang sesuai policy (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:117-120`).

Given protokol berubah atau endpoint `/api/hatch/*` rapuh, When feature flag Muse dinonaktifkan, Then provider Muse dilaporkan unsupported dan mock tetap menjadi jalur M0 sampai M4 yang aman (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:216-230`, `docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:102-106`).

Exit epic memakai bahasa feasibility gate. Jalur resmi bekerja dengan test account, batasan didokumentasikan sebagai unsupported, dan tidak ada endpoint privat atau teknik evasi. Epic boleh ditutup dengan dokumentasi keterbatasan bila provider tidak mendukung, bukan dipaksa menjadi jalan (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:220-250`).

### EP-08 — Frontend Agent Lengkap

#### S801 — Detail Agent, edit via versi baru, pause dan resume (P0)

Given agent pada list, When pengguna membuka detail, Then halaman menampilkan overview, config versi aktif, skills, tools, task history, logs, dan metrics sesuai katalog detail target (`muse-creative-lab-technical-docs/01_PRODUCT_REQUIREMENTS.md:50-56`). Given pengguna mengubah persona atau system instruction di detail, When perubahan disimpan, Then versi draft baru tercipta dan versi aktif tidak berubah sampai publish. Ini menutup ketiadaan route edit sekarang (`apps/web/src/App.tsx:29-30`).

Given agent disabled, When pengguna menekan Resume setelah transisi status pada S104 disahkan, Then status berubah sesuai state diagram dan tombol Pause menjadi tersedia. Sebelum S104 disahkan, tombol Pause dan Resume tetap disabled secara jujur (`apps/web/src/pages/Agents.tsx:165-170`).

#### S802 — Wizard create yang jujur dan dapat dipilih providernya (P0)

Given pengguna membuka `/agents/new`, When memilih provider dan model, Then pilihan tersebut yang dikirim ke API, bukan mock yang di-hardcode (`apps/web/src/pages/Agents.tsx:186-193`, `apps/web/src/pages/AgentWizard.tsx:47-62`). Given Gateway Node tidak tersedia pada milestone ini, Then kontrol ditampilkan sebagai tidak tersedia dengan alasan, bukan sebagai pilihan yang tampak dapat berfungsi (`apps/web/src/pages/AgentWizard.tsx:108-122`).

Given Simpan Draft, Then perilaku yang terlihat pada UI sama dengan perilaku API sesudah S101, yaitu draft agent tercipta dan pengguna kembali ke list dengan status draft yang benar (`apps/web/src/pages/AgentWizard.tsx:34-45`).

#### S803 — Chat eksekusi dan streaming pada Conversations (P0 setelah EP-03 dan EP-04)

Given route Conversations bukan lagi ComingSoon, When pengguna mengirim prompt ke agent, Then UI menampilkan status queued, streaming token berurutan, dan status akhir tanpa duplikat setelah reconnect. Given WebSocket terputus, When reconnect berjalan, Then UI melanjutkan dari sequence terakhir (`apps/web/src/App.tsx:32-39`, `apps/web/src/pages/ComingSoon.tsx:5-13`).

#### S804 — Binding dua arah dari Agents dan Accounts (P0)

Given pengguna membuka tab Agent Terhubung pada detail akun, When memilih bind atau unbind, Then perubahan yang sama tercermin pada modal binding dari sisi Agent dan pada resolusi binding berikut. Given akun tidak lagi terikat, When tab dimuat ulang, Then agent tidak lagi tampil sebagai terhubung (`apps/web/src/pages/Accounts.tsx:67-74`, `apps/web/src/pages/Agents.tsx:76-87`).

#### S805 — Skill dan Persona manager pada wizard dan detail (P1 bertahap)

Given pengguna membuka wizard pada milestone skill tersedia, When memilih skill dari daftar skill aktif workspace, Then pilihan tampil sebagai binding skill pada versi draft yang akan dibuat. Given skill belum tersedia, Then chip ditampilkan sebagai belum tersedia untuk milestone tersebut, bukan sebagai kontrol mati tanpa penjelasan (`apps/web/src/pages/AgentWizard.tsx:108-122`).

### EP-09 — Observability, Audit, Usage, dan Hardening QA

#### S901 — Logs, metrics, tasks, dan agent presence dari backend (P0 sebagian, P1 untuk dashboard ringkas)

Given agent dengan run selesai dan gagal, When `GET /agents/{id}/tasks`, `logs`, dan `metrics` diminta, Then data berasal dari backend per workspace dan bukan angka statis frontend. Given dashboard summary pada M1-07 berprioritas P1, Then dashboard boleh menyusul setelah endpoint tasks dan logs stabil (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:86-107`, `docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:65-90`).

#### S902 — Audit tanpa secret dan usage tercatat (P0)

Given create, publish, binding, eksekusi, approval, dan cancel terjadi, When audit dibaca, Then setiap aksi memiliki actor, workspace, target, dan waktu, dan tidak ada cookie, ciphertext, atau plaintext yang muncul pada log, trace, event, maupun response frontend. Given run selesai, Then usage tercatat dari event done dan dapat direkonsiliasi dengan `run_events` (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:190`, `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:105-124`).

#### S903 — Heartbeat dan presence yang jujur (P1)

Given service identity mengirim heartbeat, When `POST /agents/{id}/heartbeat` diterima, Then presence terakhir diperbarui tanpa mengubah status kapasitas. Given heartbeat berhenti, When presence dibaca setelah timeout yang disepakati, Then agent tidak lagi dilaporkan busy hanya karena heartbeat terakhir. Heartbeat bukan klaim berpikir atau kapasitas tak terbatas (`docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:209-212`).

### Urutan dan dependensi antar story

1. S104 state diagram Agent dan keputusan body API lebih dahulu karena S101, S201, dan S801 bergantung padanya.
2. S101, S102, dan S103 berjalan berurutan dalam EP-01. S105 dapat berjalan paralel setelah S102.
3. S201 dan S202 membangun fondasi EP-02. S203 menyusul setelah rotate akun stabil.
4. S301, S302, S303, dan S304 adalah tulang punggung EP-03 dan tidak boleh dibalik.
5. S401 dan S402 menyelesaikan EP-04 sebelum streaming frontend pada S803 dibuka.
6. S501 lebih dahulu daripada S502 dan S503 karena S502 membutuhkan resource approval. S503 dapat paralel setelah S501.
7. S601 dan S602 sebelum S603 dan S604 dalam EP-06.
8. EP-07 feasibility, yaitu S701 dan S703, dapat dimulai paralel setelah EP-03 pada S303 menjadi hijau memakai mock. S702, S704, dan S705 menunggu EP-04 hijau.
9. EP-08 mengikuti tiap API yang menjadi hijau, bukan dikerjakan sebagai satu big bang di akhir.
10. EP-09 menempel sebagai syarat keluar pada setiap epic, bukan sebagai pekerjaan akhir.

## 8. Strategi eksekusi Muse nyata vs mock

### 8.1 Mock sebagai jalur utama M0 sampai M4

Mock harus menjadi jalur yang lengkap lebih dahulu karena milestone M1 sampai M4 tidak bergantung pada provider nyata. Plan sumber menaruh Muse sebagai feasibility gate dan menyatakan mock menutupi M0 sampai M4 sebagai mitigasi risiko provider tidak menyediakan API resmi (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:102-106`).

Mock sekarang sudah memiliki badan Execute, stream chunk, done dengan usage, Cancel no-op, dan Capabilities yang jujur (`internal/adapters/providers/mock/mock.go:54`). Yang hilang bukan adapter, melainkan caller dan route. EP-03 menutup itu dengan dispatch via task dan run. Karena itu urutan yang benar adalah menyelesaikan EP-03 memakai mock sebelum menilai EP-07.

MVP realistis adalah 2 sampai 4 agent dengan satu room dan mock provider lebih dahulu bila M5 diperlakukan sebagai feasibility gate yang boleh berakhir unsupported (`docs/review-and-implementation/MASTER_AUDIT_REPORT.md:93-105`).

### 8.2 Muse nyata hanya untuk akun non-CVM lewat Noise

Jalur Muse nyata yang disahkan adalah cookie login web `muse.ai` menuju Hatch protocol Noise WebSocket tanpa API publik (`docs/review-and-implementation/OPEN_DECISIONS.md:7-13`). Adapter harus berada di backend Go sebagai protocol client karena browser tidak dapat menjalankan Noise (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:9-14`).

Porting dari referensi Rust ke Go dipetakan pada feasibility §10, termasuk pemetaan fungsi kirim dan stream balasan referensi menjadi `adapter/chat.go` pada `Execute` Muse Lab (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:193-212`). Pola yang ditiru adalah rantai auth, creds, Noise, subscribe, dan stream pada bab 3.5. Pola yang tidak ditiru adalah injeksi DOM dan polling WebView.

Syarat masuk EP-07 adalah EP-03 hijau memakai mock, EP-04 hijau untuk stream dan cancel, EP-02 hijau untuk binding dan egress, dan dokumentasi OD-03 diterima. Tanpa syarat itu, pekerjaan Noise akan membangun protokol di atas runtime yang belum durable.

### 8.3 Klasifikasi outcome yang wajib dibedakan

Adapter Muse harus mengembalikan klasifikasi yang dapat dipetakan ke status run dan status akun, bukan satu error generik. Klasifikasi yang dipakai referensi dan feasibility adalah sebagai berikut.

| Outcome | Makna | Tindakan Muse Lab |
|---|---|---|
| Ok | Stream selesai dengan teks atau event done | Run succeeded, usage tercatat |
| NeedsAuth | Cookie kosong atau `auth_check` 401 atau 403 | Akun menjadi reconnect_required, run gagal dengan alasan auth |
| NeedsApproval | Activity approval terdeteksi pada stream | Run masuk WaitingApproval, resume hanya setelah keputusan |
| FallbackWebView pada referensi | CVM, lease gagal, atau kondisi lain yang tidak dapat diproses protokol | Pada Muse Lab menjadi unsupported untuk CVM, dan retryable atau permanent sesuai sebab untuk sebab lain |
| Retryable | Gagal sementara jaringan atau WS reset atau timeout | Retry dengan backoff dan jitter dalam batas attempt |
| Permanent | Kegagalan yang tidak akan sembuh dengan retry yang sama | Run failed tanpa retry otomatis |

Hasil referensi menunjukkan `ProtocolOutcome` dengan Ok, NeedsAuth, NeedsApproval, dan FallbackWebView sebagai kontrak bersama provider (`src-tauri/src/protocol_client.rs:21-38`). Klasifikasi error turn Muse Lab memakai NeedsAuth, NeedsApproval, Retryable, dan Permanent dengan retry hanya pada Retryable (`docs/review-and-implementation/FEATURE_ADOPTION_ANALYSIS_PART3.md:54-66`).

### 8.4 Penanganan CVM

Akun CVM tidak dapat diotomasi lewat protokol ini. Deteksinya ada dua, yaitu `notary_token` berprefix `delegation.` dan substring `confidential` pada payload Msg2 (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:85-105`). Pada deteksi itu, adapter wajib melaporkan `supportsChat=false` untuk akun tersebut.

Konsekuensi produknya adalah sebagai berikut.

1. UI tidak boleh menampilkan Muse sebagai tersedia untuk akun CVM.
2. Pesan error harus mengarahkan pengguna ke web resmi untuk akun CVM, sejalan dengan perilaku referensi yang menyerah ke `FallbackWebView` dengan pesan CVM harus lewat web (`src-tauri/src/protocol_muse.rs:600-626`).
3. Fallback WebView otomatis di Muse Lab tidak dibangun dalam plan ini. OD-03 masih terbuka dan browser automation memerlukan security review terpisah (`docs/review-and-implementation/OPEN_DECISIONS.md:7-13`, `docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:209-212`).
4. Mekanisme bagaimana halaman web resmi meloloskan atestasi CVM tidak dibaca dari kode referensi dan karena itu tidak diklaim dalam plan ini. Referensi hanya terlihat menyerah ke FallbackWebView untuk kasus itu.

### 8.5 Keputusan go atau no-go

EP-07 memakai gerbang berikut. Bila satu saja gagal, EP-07 ditutup sebagai unsupported terdokumentasi dan pekerjaan berlanjut pada mock dan provider lain, bukan memaksa jalur privat atau evasi.

- Handshake Noise dan framing protobuf Go lolos contract test terhadap fixture yang direkam dari perilaku protokol yang didokumentasikan.
- Akun uji non-CVM menyelesaikan satu turn streaming sampai done dengan usage tercatat.
- Akun uji CVM terdeteksi dan ditolak secara jujur pada kedua sinyal deteksi.
- Cookie tidak pernah muncul pada log, event, trace, maupun response.
- Turn yang dibatalkan berhenti sesuai kontrak cancel atau dilaporkan tidak mendukung cancel secara jujur.
- Risiko protokol undocumented, cookie expiry, dan fragility endpoint `/api/hatch/*` terdokumentasi dengan feature flag dan prosedur rollback (`docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:216-230`).

## 9. Rencana testing per epic

Prinsip pengujian mengikuti DoD global sumber: setiap perubahan membawa migrasi, unit, integrasi, dan E2E yang relevan, tenant scoping teruji, log tanpa secret, UI states tercakup, dan dokumentasi diperbarui (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:323-335`). Gate milestone melarang lanjut bila AC belum terpenuhi, P0 masih ada, migrasi belum terverifikasi, tes keamanan kritis atau regresi gagal, atau dokumentasi belum diperbarui (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:323-335`).

Kondisi sekarang lemah. Hanya ada satu test Go bertema Agent untuk config hash (`internal/domain/domain_test.go:26-37`). Semua rencana di bawah karena itu adalah pekerjaan baru, bukan daftar tes yang sudah ada.

| Epic | Unit | Integrasi Postgres | Kontrak HTTP | E2E atau skenario | Khusus |
|---|---|---|---|---|---|
| EP-01 | Slug, hash lengkap, CanTransition, version_no race | Unique slug, unique version, FK active version, archive filter | PATCH, archive, clone, versions, publish, skills | Wizard create sampai publish | QA-001 dan QA-002 cross-tenant, QA-015 secret leak |
| EP-02 | Resolusi primary dan fallback, egress decision | Partial unique satu primary, replace-all rollback | PUT accounts dengan enabled dan priority | Binding dari UI Agents | Konflik dua primary, akun lintas workspace |
| EP-03 | Lease claim, context truncation, idempotency | Task, run, lease expiry, outbox urutan | POST tasks dan run, GET runs | Submit mock sampai succeeded | QA-005 dan QA-006 restart tanpa duplicate, concurrency duplicate dispatch |
| EP-04 | Klasifikasi retry, cancel state | `run_events` unique sequence | GET events, cancel, retry, WS ticket | Stream UI dan reconnect | QA-020 reconnect tanpa duplikat, cancel setelah restart |
| EP-05 | Policy approval, allowlist, limits | Approval polymorphic, tool bindings per versi | GET dan PATCH approvals, tool invoke | Scenario 9 approval decide lalu lanjut | Tool di luar allowlist, explosion limit, egress privat |
| EP-06 | Hop, TTL, dedupe, loop, mention resolver | Child runs dan parent linkage | Rooms, messages, mention dispatch | Scenario 5 empat agent traceable | QA-011 dan QA-012 hop, TTL, loop |
| EP-07 | Klasifikasi outcome, deteksi CVM, cache creds | Secret hanya ciphertext | Connect, health, execute test account | Satu turn non-CVM sampai done | Contract test Noise offline, CVM delegation, CVM confidential, cookie leak scan |
| EP-08 | Filter, pagination, state UI | Bukan lapisan ini | Mock API contract pada client | Create, edit versi, binding dua arah, chat streaming | Reconnect UI, status disabled jujur |
| EP-09 | Redaction helper | Audit query per workspace | Logs, metrics, tasks endpoint | Dashboard dari data backend | Secret leak corpus pada log dan event |

Ketentuan tambahan per lapisan adalah sebagai berikut.

1. Unit test wajib ada untuk setiap usecase baru pada EP-01, EP-02, EP-03, dan EP-05 karena saat ini tidak ada tes usecase Agent sama sekali (`internal/domain/domain_test.go:26-37`).
2. Integrasi Postgres wajib memakai database asli, bukan mock repository, untuk EP-01 sampai EP-06 karena jaminan utama plan ini berada pada constraint basis data, lease, dan urutan event.
3. Tes kontrak HTTP wajib memeriksa bahwa response version tidak membocorkan system instruction bila memang tidak dirancang untuk dikembalikan, dan bahwa tidak ada field secret pada response apa pun (`internal/transport/http/agent_dto.go:40-57`).
4. Tes E2E wajib mencakup rantai create agent, version, publish, bind, submit task mock, stream, dan hasil tampil. Rantai create workspace, agent, account, room, task, MCP, dan workflow adalah E2E-01 sampai E2E-07 pada traceability (`docs/review-and-implementation/TRACEABILITY_MATRIX.md:50-58`).
5. Tes keamanan wajib mencakup cross-tenant pada setiap endpoint baru, secret leak pada log dan event, approval lintas workspace, dan tool egress ke alamat privat. Ini adalah exit M1 QA-001, QA-002, dan QA-015 (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:96-102`).
6. Tes regresi restart wajib mematikan worker di tengah run pada EP-03 dan mematikan koneksi WebSocket di tengah stream pada EP-04. Klaim durable tanpa tes restart tidak boleh diterima.

## 10. Risiko dan mitigasi

| Risiko | Kemungkinan dan dampak | Mitigasi dalam plan | Sumber |
|---|---|---|---|
| Provider tidak menyediakan API resmi untuk Muse | Probabilitas tinggi, dampak M5 gagal atau tertunda | Posisikan M5 sebagai feasibility gate, mock menutupi M0 sampai M4, EP-07 boleh ditutup unsupported | `docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:102-106` |
| Protokol Hatch berubah karena undocumented | Endpoint dan framing dapat berubah sewaktu-waktu | Contract test, versioning protokol, feature flag, rollback ke mock | `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:216-230` |
| Akun CVM tidak dapat memakai protokol | Sebagian akun uji dapat berstatus CVM | Deteksi dua sinyal, `supportsChat=false`, pesan ke web resmi, tanpa fallback DOM otomatis | `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:85-105` |
| Cookie kedaluwarsa atau session only | Auth dapat gagal di tengah operasi | Klasifikasi NeedsAuth, status reconnect_required, rotate manual, cache creds pendek 240 detik | `src-tauri/src/protocol_muse.rs:20-28`, `docs/review-and-implementation/MUSE_INTEGRATION_FEASIBILITY.md:216-230` |
| Concurrency sesi akun melebihi batas provider | Dua run memakai akun yang sama bersamaan | `account_concurrency` default 1, cap workspace dan agent, scheduler menghormati lease | `docs/review-and-implementation/AGENT_RUNTIME_IMPLEMENTATION.md:117-120` |
| Duplikasi side effect setelah restart worker | Run dieksekusi ulang dari awal | Lease atomik, outbox persisten, idempotency key, attempt policy, QA-005 dan QA-006 | `docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:136-142` |
| Kebocoran secret ke log, event, atau UI | Cookie atau ciphertext muncul di tempat yang salah | Hanya ciphertext di DB, redaction test, secret leak QA-015 sebagai gate | `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:105-124` |
| Ledakan tool call dan anak task | Model memanggil banyak tool atau relay tanpa batas | Explosion limit, max hops, TTL, dedupe, loop detection, fan-out terbatas | `docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:16-28`, `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:89-115` |
| Egress ke alamat internal melalui tool | Server-side request ke localhost atau metadata | Egress allowlist dan blokir alamat privat kecuali eksplisit | `muse-creative-lab-technical-docs/05_AGENT_ORCHESTRATION.md:161-169` |
| Inkonsistensi dokumen sumber | Penomoran M5, permission RBAC, dan UUID saling bertabrakan | Keputusan eksplisit pada bab 5.3 sebelum epic terkait dimulai | `docs/review-and-implementation/FINAL_API_SPECIFICATION.md:60-84`, `docs/review-and-implementation/FINAL_DATABASE_DESIGN.md:3-9` |
| Browser automation tergesa-gesa untuk CVM | Risiko keamanan dan kepatuhan tanpa review | OD-03 tetap terbuka, WebView hanya setelah security review terpisah | `docs/review-and-implementation/OPEN_DECISIONS.md:7-13` |
| Frontend menampilkan fitur yang belum ada | UI terlihat selesai padahal API mati | Kontrol mati diganti label belum tersedia, tombol hanya aktif setelah API hijau | `apps/web/src/pages/AgentWizard.tsx:108-122` |

Risiko operasional teratas yang sudah dicatat sumber adalah provider tanpa API resmi dengan probabilitas tinggi dan dampak M5 gagal atau tertunda, dengan mitigasi feasibility gate dan mock untuk M0 sampai M4. Risiko concurrency sesi akun berada pada probabilitas sedang dengan mitigasi account-level concurrency satu sebagai default (`docs/review-and-implementation/DOCUMENT_GAP_ANALYSIS.md:102-106`).

## 11. Definition of Done

Plan ini selesai dikerjakan bila seluruh butir berikut terpenuhi. Butir global mengikuti DoD sumber (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:323-335`) dan diperluas khusus untuk Agent.

### 11.1 Definition of Done global

1. Semua AC epic yang tercakup lulus pada tes otomatis dan, untuk EP-07 saja, pada satu akun uji manusia yang terdokumentasi.
2. Migrasi basis data tervalidasi pada PostgreSQL bersih dan pada upgrade dari skema saat ini. Migrasi yang gagal tidak boleh diteruskan sebagai selesai.
3. Unit, integrasi, kontrak HTTP, dan E2E untuk epic yang berubah menjadi hijau di CI. Tidak ada tes yang di-skip untuk menutupi kegagalan.
4. Tenant scoping teruji lintas workspace untuk setiap endpoint dan query baru. QA-001 dan QA-002 lulus.
5. Log, trace, event, audit, dan response frontend bebas secret. QA-015 lulus.
6. Semua state UI tercakup, termasuk loading, kosong, error, disabled jujur, dan reconnect. Tidak ada kontrol yang tampak berfungsi padahal mati.
7. Dokumentasi, runbook, dan catatan keterbatasan diperbarui. Keterbatasan CVM dan protokol tertulis pada dokumen yang dibaca pengguna.
8. Tidak ada P0 atau P1 yang belum terselesaikan pada area yang diklaim selesai. P1 yang disengaja ditunda harus tercatat dengan alasan dan pemilik.
9. Gate milestone dipatuhi. Tidak lanjut bila AC belum terpenuhi, P0 masih ada, migrasi belum terverifikasi, tes keamanan kritis atau regresi gagal, atau dokumentasi belum diperbarui (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:323-335`).

### 11.2 Definition of Done khusus Agent per epic

- EP-01 selesai bila CRUD lengkap, versi immutable dengan hash lengkap, skill terikat per versi, dan lifecycle Agent tertulis dan teruji. Exit M1 yang berbunyi agent dibuat, versioned, published, dan terikat tanpa secret leakage harus dapat didemonstrasikan (`docs/review-and-implementation/COMPLETE_IMPLEMENTATION_PLAN.md:96-102`).
- EP-02 selesai bila resolusi binding deterministik pada tes konflik dan tes nonaktif, egress fail-closed teruji, dan rotate tidak merusak binding.
- EP-03 selesai bila submit task mock dari HTTP selesai, restart worker memulihkan run tanpa duplicate pada QA-005 dan QA-006, dan context snapshot menghormati ACL.
- EP-04 selesai bila `run_events` berurutan dapat di-replay, WebSocket ticket sekali pakai teruji, reconnect lulus QA-020, dan cancel yang diminta sebelum restart tetap berlaku sesudah restart.
- EP-05 selesai bila approval pending lalu decide lalu eksekusi mengikuti keputusan pada Scenario 9, tool di luar allowlist ditolak, dan explosion limit menolak call berlebih.
- EP-06 selesai bila empat agent mock berkolaborasi traceable pada Scenario 5, relay melawan hop, TTL, dan loop pada QA-011 dan QA-012, dan mention tidak pernah dispatch dari string mentah.
- EP-07 selesai sebagai salah satu dari dua hasil yang sah. Hasil pertama adalah satu turn Muse nyata non-CVM selesai streaming sampai done dengan usage, approval resume bekerja, dan CVM ditolak jujur. Hasil kedua adalah EP-07 ditutup sebagai unsupported terdokumentasi dengan bukti contract test dan alasan go atau no-go pada bab 8.5. Hasil yang tidak sah adalah klaim Muse jalan berdasarkan stub atau berdasarkan tes yang hanya menjalankan mock.
- EP-08 selesai bila alur create, edit via versi baru, publish, binding dua arah, test, dan chat streaming dapat dilakukan pengguna akhir tanpa menyentuh API secara manual, dan semua kontrol yang belum tersedia berlabel jujur.
- EP-09 selesai bila logs, metrics, tasks, audit, dan usage berasal dari backend per workspace, heartbeat tidak disalahartikan sebagai kapasitas, dan seluruh gate QA pada bab 9 menjadi hijau.

### 11.3 Hal yang secara eksplisit di luar Definition of Done plan ini

- Browser automation dan fallback WebView otomatis untuk akun CVM. Itu adalah OD-03 yang masih terbuka dan membutuhkan security review terpisah, bukan pekerjaan diam-diam di dalam EP-07.
- Tabel personas terpisah. MVP memakai persona sebagai field versi. Tabel terpisah hanya P1 bila reuse lintas agent benar-benar dibutuhkan (`docs/review-and-implementation/FINAL_API_SPECIFICATION.md:108-119`).
- Canvas, knowledge, marketplace, dan desktop. Ketiganya adalah P2 yang dinilai tepat oleh audit dan tidak menjadi syarat selesai fitur Agent (`docs/review-and-implementation/MASTER_AUDIT_REPORT.md:93-105`).

## 12. Status pelaksanaan

### 12.1 EP-01 backend + S201 selesai (2026-12-09)

- S101 selesai: `PATCH /agents/{id}` (slug/display/description/role tervalidasi), `DELETE /agents/{id}` soft-archive (list menyembunyikan, Get eksplisit tetap mengembalikan archived), `POST /agents/{id}/clone` menyalin versi aktif/terbaru sebagai draft versi 1 tanpa binding.
- S102 selesai: `ComputeConfigHash` kini canonical JSON atas seluruh config termasuk temperature, max_output_tokens, dan fallback/tool/context policy. `version_no` = max+1 dengan retry 3 kali pada conflict. Binding skill ke versi published (active) ditolak `ErrConflict`.
- S103 selesai: CRUD `/skills` dengan policy content_ref non-eksekusi (tolak URL, path absolut, `..`, ekstensi script), status draft/active/archived. `PUT /agents/{id}/skills` mengganti binding per versi secara transaksional.
- S104 selesai: `CanTransition` lifecycle Agent + unit test. Persona tetap field versi (tanpa tabel personas).
- S105 selesai: `POST /agents/{id}/test` menjalankan satu turn lewat active version dan binding ter-resolve, mendrain stream `Next` sampai done (cap 500 event, timeout test maks 120 detik), mengembalikan events + usage, audit `agent.tested`, tanpa membuat task. Tanpa binding terpakai: validation error.
- S201 selesai: `enabled`/`priority` pada binding, maksimal satu primary enabled, `ResolveBinding` deterministik (primary enabled, lalu fallback priority terkecil) siap dipakai ulang EP-03.

### 12.2 Yang ditunda atau disupersede

- S203 rotate akun TIDAK dikerjakan. Endpoint rotate/disable sengaja dihapus dari produk atas keputusan penyederhanaan pemilik; jalur ganti cookie resmi adalah Reconnect dengan cookie baru. S203 pada EP-02 dengan ini superseded.
- S202 egress policy ditunda ke EP-07: belum ada sumber data region dari provider (auth/check tidak mengembalikan region), sehingga fail-closed sekarang hanya akan memblokir semua eksekusi tanpa dasar data.
- Frontend EP-08 untuk endpoint EP-01 (PATCH/clone/archive UI, skill manager, test panel) belum dikerjakan dan tetap di EP-08.

### 12.3 Bukti verifikasi

- Unit: `TestAgentVersionConfigHashStable` diperluas (temperature/policy mengubah hash), `TestAgentStatusTransitions` baru. Hijau.
- Integration: `TestAgentEP01Integration` PASS pada DB dev (create/version/publish/patch, skill + policy tolak `.sh`, bind draft vs published conflict, clone tanpa binding, archive tidak tampil di list, resolver S201, test turn mock sampai done + usage).
- HTTP live: skill 201, content_ref buruk 422, bind draft 1 skill, publish, connect mock, test turn menghasilkan teks echo + usage, patch, clone, archive terverifikasi.

### 12.4 EP-03 runtime durable selesai (2026-12-09)

- S301 selesai: migrasi 0016 (`tasks`, `task_runs`, `run_events`, `outbox_events`). `POST /tasks` membekukan `agent_version_id` aktif dan mengisi `trace_id`; `POST /tasks/{id}/run` membuat `run_no` berikutnya. Idempotency key unik per workspace pada tasks dan task_runs; replay mengembalikan run yang sama, termasuk balapan submit konkuren (teruji 8 goroutine menghasilkan tepat satu task/run).
- S302 selesai: worker in-process di `services/api/main.go` melakukan claim atomik `FOR UPDATE SKIP LOCKED` dengan lease 30 detik dan heartbeat 10 detik. Reclaim menaikkan `attempt`; attempt > 3 menjadi dead-letter `attempts_exhausted`. Executor memvalidasi binding ter-resolve (S201), status akun `connected`, kuota < 100%, concurrency cap agent (run dikembalikan ke antrean bila penuh), dan provider terdaftar. Setiap transisi state menulis baris `outbox_events` dalam transaksi yang sama; publisher WebSocket menyusul EP-04.
- S303 selesai: dispatch mock end-to-end dari HTTP sampai `succeeded` dengan output dan usage tersimpan. Event provider dipersist berurutan per run dengan `sequence_no` unik. Worker yang mati di tengah stream dipulihkan lewat lease expiry; executor melewati prefix event yang sudah persisten sehingga tidak ada duplikasi event (QA-005). Shutdown worker melepaskan lease agar run langsung dapat di-reclaim.
- S304 selesai: context builder memfilter pesan berdasarkan `allowed_agent_ids` (ACL), memotong ke `max_messages` terakhir, membatasi `max_files`, dan menyimpan snapshot berisi `config_hash` versi beku beserta hitungan included/excluded/dropped ke `task_runs.input_snapshot`.
- Verifikasi: unit `TestRunStatusTransitions`/`TestBuildContext*` hijau; `TestAgentEP03RuntimeIntegration` PASS pada DB dev (idempotensi sekuensial+konkuren, claim race dua owner, dispatch mock, recovery tanpa duplikasi, attempts exhausted, snapshot ACL, no-binding failed); smoke HTTP live membuat task lewat API dan run berakhir `succeeded` dengan 6 event + usage, replay idempotensi mengembalikan 200.

### 12.5 EP-04 streaming, cancel, retry selesai (2026-12-09)

- S401 selesai: `GET /runs/{runId}/events?after=N` mengembalikan event persisten berurutan setelah cursor; unique `(run_id, sequence_no)` dari migrasi 0016 tetap menjadi pagar urutan. WebSocket me-replay setelah cursor yang sama sehingga reconnect tidak menduplikasi item (QA-020, teruji di `TestWSRunStreamIntegration`).
- S402 selesai: `POST /ws/ticket` menerbitkan ticket sekali pakai 32-byte hex berTTL 30 detik di memori (restart server membatalkan ticket aktif; dapat diterima untuk kredensial seumur 30 detik). Connect `/api/v1/ws?ticket=...&run_id=...&after=N` memvalidasi ticket, mengikat koneksi ke workspace pemilik ticket, dan menolak run di luar workspace dengan 403 sebelum upgrade; ticket bekas atau tanpa ticket ditolak 401. Token panjang tidak pernah muncul di URL. Envelope mengikuti `FINAL_API_SPECIFICATION.md` §3.2; frame terminal bertipe `run.completed`/`run.failed`/`run.cancelled`. Codec RFC6455 minimal di `ws_frame.go` tanpa dependensi eksternal; client hanya mengirim ping/close.
- S403 selesai: migrasi 0017 menambah `cancel_requested_at/by`. `POST /runs/{id}/cancel` mempersist request secara idempotent; run queued langsung `cancelled` dalam satu transaksi (+outbox); run ter-claim diamati worker lewat poll 200ms yang membatalkan context eksekusi dan memanggil adapter `Cancel` bila `SupportsCancel=true`. Provider tanpa dukungan cancel tetap berhenti di batas stream berikutnya karena context dibatalkan, dan response melaporkan `provider_supports_cancel` apa adanya — tidak ada sukses palsu. Retry otomatis hanya untuk kegagalan transient (klasifikasi fail-closed di `retry_policy.go`) dengan backoff eksponensial + jitter maks 3 eksekusi per klaim lease dan `Retry-After` provider dihormati; kegagalan permanent langsung `failed` tanpa retry. `POST /runs/{id}/retry` adalah jalur manual operator untuk run failed dengan `parent_run_id` terhubung dan semantik idempotensi yang sama seperti start-run.
- Perbaikan dari temuan tes: event error persisten tidak dihitung dalam prefix skip saat retry/resume, sehingga stream sukses berikutnya tidak kehilangan token pertama; `done` yang ter-skip (worker mati setelah persist done) menyelesaikan run.
- Verifikasi: unit `TestClassifyProviderError`/`TestRetryBackoff`/`TestWSTicket*`/codec frame (vektor RFC6455 + roundtrip semua bentuk panjang frame) hijau; `TestWSRunStreamIntegration` PASS (handshake asli, live tail, replay `after=2`, reuse ticket 401, run asing 403); seksi EP-04 di `TestAgentEP03RuntimeIntegration` PASS (cancel queued, cancel streaming provider mendukung dan tidak mendukung, transient retry tepat 3 eksekusi dengan backoff terukur, permanent tepat 1 eksekusi, manual retry parent + idempoten); `go test ./...` hijau penuh; smoke BE live: ticket 201, run asing 404, ws tanpa ticket 401.

### 12.6 EP-05 approvals dan tool policy selesai (2026-12-09)

- S501 selesai: migrasi 0018 (`approvals`, `mcp_servers`, `mcp_tools`, `agent_tool_bindings`, `tool_invocations`). `GET /approvals?status=&risk=&resource_type=`, `GET /approvals/{id}`, `PATCH /approvals/{id}` untuk memutuskan. Run yang terparkir `waiting_approval`: approved dikembalikan ke `queued`, rejected/kedaluwarsa dibatalkan; invokasi tool ikut menjadi `denied`/`approved`. Keputusan lintas workspace ditolak sebagai tidak ditemukan. Kedaluwarsa dievaluasi malas (lazy) saat list/get/decide dan saat gate eksekusi — tidak ada sweeper terjadwal di EP-05.
- S501 gate run: `tool_policy.require_run_approval=true` membuat executor memparkir run dari `validating` sebelum eksekusi dengan approval `resource_type=run` (risk dari `tool_policy.approval_risk`, default medium; TTL 24 jam).
- S502 selesai: katalog `POST /mcp/servers` (+GET/PATCH/DELETE archive), `POST /mcp/servers/{id}/tools` (tambahan di luar katalog `FINAL_API_SPECIFICATION.md` karena discover membutuhkan transport MCP nyata yang menyusul), `PATCH /mcp/tools/{id}`. Tool selalu dibuat `enabled=false`. Binding per versi via `PUT /agents/{id}/tools` (mirror skill bindings; versi terpublish immutable). Gateway (`tool_gateway.go`) menolak deny-by-default sebelum handler apa pun dipanggil: tool tak dikenal/nonaktif, server terarsip, tanpa binding/nonaktif semuanya tercatat sebagai violation. `approval_mode`: `never` langsung eksekusi, `always` parkir + approval `tool_invocation`, `auto` hanya untuk risk high/critical. Eksekusi handler hanya lewat registry in-process `ports.ToolHandler` dari binary host — binary produksi saat ini tidak mendaftarkan handler apa pun, sehingga tool terikat tanpa handler berakhir `handler_unavailable` secara jujur, bukan sukses palsu. Resolusi tool tanpa `server_key`: binding versi menjadi disambiguator (allowlist per versi); provider sebaiknya tetap mengisi server key untuk determinisme.
- S503 selesai: batas ledakan dari `tool_policy.max_tool_calls` (default 10) dan binding `limits.max_calls` — panggilan melewati batas `denied` sebagai `explosion_limit` violation yang tercatat. Egress: argumen `url`/`target_url`/`endpoint`/`href`/`uri`/`callback_url` divalidasi sebelum eksekusi; host lokal/privat/link-local/metadata dan nama intranet diblok (DNS tidak teresolusi = blok, fail-closed) kecuali `egress_policy.allow_local` pada server atau `limits.allow_private_targets` pada binding mengizinkan eksplisit. Input/output invokasi disimpan teredaksi (kunci sensitif) dan output dibatasi `limits.max_output` (default 64KB).
- Deviasi skema terdokumentasi: `tool_invocations.tool_id` nullable agar denied untuk tool tak dikenal tetap tercatat, plus `tool_call_id` unik per `(run_id, tool_call_id)` untuk idempotensi resume, dan `finished_at`.
- Lanjutan MCP selesai: klien MCP Streamable HTTP nyata terpasang di `services/api/main.go` (probe `initialize` dengan status/waktu/error tercatat, discovery dua tahap preview lalu apply, secret vault per server dengan mode bearer/custom_header/none, test sandbox `tools/call` dengan konfirmasi risiko dan pencatatan semua kegagalan, bindings per tool). Handler in-process tetap prioritas bila terdaftar; tanpa handler, gateway mengeksekusi lewat klien MCP. Transport yang dijalankan hanya `streamable_http` dan `http`; `sse` dan `stdio` ditolak klien dan tidak lagi ditawarkan form. Gateway kini juga menolak server `disabled`, menegakkan `egress_policy.allowed_hosts` termasuk argumen nested, memvalidasi `output_schema`, memetakan timeout ke `timed_out`, dan memvalidasi ulang invocation approved saat resume. Migrasi 0024 menambah `mcp_servers.last_probe_at/last_probe_error` dan membuat `tool_invocations.agent_id` nullable untuk invocation test manual. Kontrak endpoint dan field lengkap ada di `FINAL_API_SPECIFICATION.md` seksi 2.9.
- Verifikasi: unit egress/redaction/cap/mode approval hijau; seksi EP-05 di `TestAgentEP03RuntimeIntegration` PASS (deny no-binding + redaksi, bound-never sukses, tool disabled, approval always reject→cancelled, approve→sukses tepat 1 eksekusi handler, gate run approve/reject, `explosion_limit` tepat 1 sukses + 1 denied, `egress_blocked` metadata tanpa eksekusi handler, mode auto risk high terparkir, decide lintas workspace `ErrNotFound`); `go test ./...` hijau penuh; smoke BE live: server + tool dibuat (`enabled=false` terbukti), PATCH enable 200, daftar approvals 200, approval asing 404, invocations 200.

### 12.7 EP-06 rooms, mention tervalidasi, dan orkestrasi selesai (2026-12-09)

- S601 selesai: migrasi 0019 (`rooms`, `room_members`, `messages`, `room_relays`). Endpoint `POST/GET/PATCH/DELETE /rooms` (DELETE mengarsipkan), `PUT /rooms/{id}/members` mengganti set member agent (agent yang dikeluarkan menjadi `is_active=false` dan berhenti menjadi target), `POST/GET /rooms/{id}/messages` dengan pagination cursor (`limit`/`cursor`), reply via `POST /rooms/{id}/messages/{messageId}/reply`, dan `GET /rooms/{id}/activity` dari `run_events` milik task room. Membership room hanya agent; pengguna masuk lewat keanggotaan workspace yang sudah ada.
- S602 selesai: mention `@token` diresolve terhadap slug, display name, dan persona name member aktif. Hasil tervalidasi disimpan sebagai daftar agent ID di `metadata.mentioned_agent_ids`; token yang tidak terresolve atau ambigu dicatat di `metadata.mention_unresolved` dan tidak pernah men-dispatch apa pun (pesan berstatus `sent`). `@team` berarti broadcast ke semua member aktif. Target agent eksplisit yang bukan member aktif ditolak (`ErrInvalidInput`). Tanpa mention dan tanpa target eksplisit, pesan di-broadcast ke semua member aktif; balasan mewarisi target parent bila masih aktif. Pemilihan pengguna untuk mention ambigu adalah pekerjaan UI EP-08 — backend tidak pernah dispatch dari nama mentah.
- S603 selesai: `POST /rooms/{id}/relay` untuk A2A. Dedupe berdasarkan `message_id` — pengulangan mengembalikan record asli tanpa eksekusi baru. Penolakan tercatat durable di `room_relays` dengan reason: `hop_limit_exceeded` (`max_hops` default 4, dapat dioverride lewat `settings.max_hops` room), `ttl_expired` (TTL wajib positif dan belum kedaluwarsa), `loop_detected` (rantai correlation kembali ke agent yang sudah ada di rantai, termasuk pengirim sendiri), `permission_escalation` (`requested_permission` pada payload melebihi rank role penerima owner>lead>member>viewer), `secret_in_payload` (payload ditolak dan dibuang, bukan disimpan), `not_room_member`, dan `recipient_not_ready`. Relay yang sah membuat pesan agent plus task child run bermode `a2a_relay`, atau run lanjutan pada task existing dengan parent run terakhir.
- S604 selesai: mode eksekusi `single`, `parallel`, `sequential_review`, dan `a2a_relay`. Parallel membuat satu task dengan child run per target; ringkasan agregator di `GET /tasks/{id}/orchestration` disusun deterministik dari hasil persisten per child run (status, error, ringkasan tereduksi) tanpa panggilan model tambahan. Sequential review merantai run lewat `parent_run_id`: worker menahan stage sampai parent terminal, hasil stage sebelumnya disanitasi (baris bermuatan secret diredaksi, dibatasi 4000 rune) lalu diinjeksi ke prompt stage berikutnya; reviewer gagal memicu revisi stage-1 dengan batas 2 revisi (`maxReviewRevisions`), dan status pesan room mengikuti hasil akhir (`completed`/`failed`). Catatan jujur: batas concurrency scheduler per workspace/account/provider pada AC S604 belum diterapkan pada EP-06 — klaim run tetap per worker, dan atribusi traceable per child run tetap tersedia.
- Verifikasi: unit `sanitizeResultText`/`containsSecretPayload`/`parseMentions`/codec cursor/resolusi mode/rank role hijau; seksi EP-06 di `TestAgentEP03RuntimeIntegration` PASS (room + pencabutan member, mention valid vs unresolved vs target non-member, `@team` empat agent mock + ringkasan orkestrasi, injeksi hasil sequential yang sudah disanitasi sampai pesan `completed`, revisi terbatas tepat 6 run berakhir pesan `failed`, relay dispatch + dedupe + loop/hop/TTL/secret/eskalasi/non-member, pagination cursor + activity + posting ke room terarsip ditolak conflict); `go vet ./...` dan `go test ./...` hijau; smoke BE live: room 201 dengan 2 member, pesan `@team` menghasilkan 2 run `succeeded` dan orkestrasi `all_terminal=true`, mention tak terresolve tanpa task, relay berpayload secret `rejected/secret_in_payload`, halaman pesan pertama membawa `next_cursor`, dan posting setelah arsip ditolak HTTP 409.

### 12.8 EP-08 frontend agent lengkap selesai (2026-12-09)

- S801 selesai: route `/agents/:agentId` (`AgentDetail.tsx`) dengan tab Overview (edit identitas via PATCH dan editor binding akun yang ter-preload dari `GET /agents/{id}/accounts`), Versi & Konfigurasi (daftar versi, konfigurasi lengkap lewat `GET /agents/{id}/versions/{versionId}`, pembuatan versi draft baru yang terprefill dari versi terpilih, publish; versi aktif tidak berubah sampai publish), Skills, Tools, Riwayat Tugas, Log, dan Metrik. Pause/Resume kini fungsional lewat `POST /agents/{id}/status` yang hanya menerima `disabled`/`ready` dan memvalidasi `AgentStatus.CanTransition` menurut S104 — transisi ilegal (mis. draft ke disabled) ditolak `ErrConflict` dan dicatat audit `agent.status.change_denied`; untuk agent draft tombol Pause tetap nonaktif dengan alasan tertulis. Endpoint baca baru untuk detail: `GET /agents/{id}/accounts`, `GET /agents/{id}/versions/{versionId}`, `GET /agents/{id}/tools`, `GET /agents/{id}/skills`, `GET /agents/{id}/tasks`, `GET /agents/{id}/logs`, `GET /agents/{id}/metrics` (read model atas `tasks`/`task_runs`/`run_events`; skills dan tools untuk versi aktif ditampilkan read-only karena versi terpublish immutable).
- S802 selesai: wizard mengirim `provider_key`/`model_key` pilihan pengguna (`mock` atau `muse`) ke `POST /agents/{id}/versions`, bukan hardcode. Kontrol Gateway Node tetap nonaktif dengan teks alasan eksplisit ("belum tersedia pada milestone ini") di form dan preview. Tombol Simpan Draft tetap hanya membuat agent tanpa versi/publish/binding, sesuai perilaku API yang ada.
- S803 selesai: `/conversations` bukan lagi ComingSoon. Pengguna memilih agent berversi aktif, mengirim prompt (`POST /tasks` dengan idempotency key), dan menerima streaming lewat WS ticket single-use (`lib/ws.ts`): saat koneksi putus, klien membuat tiket baru dan melanjutkan dari `after` sequence terakhir yang dilihat pelanggan, tanpa duplikasi; bila reconnect habis, UI beralih ke polling `GET /runs/{id}` sampai terminal. Frame terminal `run.completed`/`run.failed`/`run.cancelled` menutup pesan agent dengan statusnya; tombol Batalkan memanggil `POST /runs/{id}/cancel`. Riwayat tugas agent dimuat dari `GET /agents/{id}/tasks` dan dapat dibuka ulang (run terakhir dimuat dari `GET /tasks/{id}/runs` + `GET /runs/{id}`, lalu streaming dilanjutkan bila belum terminal). Catatan environment: proxy dev di `vite.config.ts` kini `ws: true` — server FE dev yang sedang berjalan harus di-restart agar perubahan konfigurasi ini berlaku.
- S804 selesai: tab "Agent Terhubung" pada detail akun dapat melakukan bind dan lepas binding dari sisi akun melalui replace-set agent (`GET` lalu `PUT /agents/{id}/accounts`), sehingga perubahan tercermin di modal binding halaman Agents (yang kini juga ter-preload binding berjalan) dan di halaman detail agent. Pelanggaran aturan (mis. dua primary) dikembalikan sebagai error backend dan ditampilkan apa adanya.
- S805 selesai: pemilih skill aktif workspace tersedia di wizard (skill terpilih diikat ke versi draft sebelum publish, karena versi aktif immutable) dan di tab Skills halaman detail. Bila belum ada skill aktif, UI menampilkan pesan jujur "belum ada skill aktif" dan tetap dapat mengikat belakangan dari detail, bukan kontrol mati. Persona tetap field versi sesuai S104; tidak ada tabel personas baru.
- Verifikasi: backend — `TestAgentEP08DetailIntegration` PASS (transisi pause/resume, penolakan draft→disabled dan status presence, `ListAgentTasks`/`ListAgentLogs`/`AgentMetrics`, baca lintas workspace `ErrNotFound`); `go vet ./...` dan `go test ./...` hijau. Frontend — `npm run build` hijau (tsc + vite). Playwright E2E nyata PASS terhadap FE dev dan BE live: daftar agent → halaman detail (tab Versi, Riwayat Tugas kosong jujur, Metrik), pause/resume lewat UI, chat Conversations dengan balasan mock yang mengalir sampai `succeeded`, lalu unbind dan rebind dari tab Agent Terhubung akun; screenshot chat dan detail diinspeksi visual. Satu kegagalan awal berasal dari skrip uji sendiri (chat saat agent ter-pause) dan proxy WS dev yang belum aktif; keduanya diperbaiki di sisi uji dan konfigurasi, bukan dengan mengubah perilaku produk.

### 12.9 EP-09 observability, audit, usage, dan hardening selesai (2026-12-09)

- S901 selesai: `GET /agents/{id}/tasks`, `GET /agents/{id}/logs`, dan `GET /agents/{id}/metrics` dari backend per workspace sudah tersedia sejak EP-08 dan terverifikasi ulang pada EP-09; response agent kini juga membawa `presence` terhitung dan `last_heartbeat_at` (lihat S903). Ringkasan dashboard committed (`GET /dashboard/summary`) tetap menjadi sumber angka dashboard; perubahan dashboard lokal yang belum ter-commit di working tree sengaja tidak disentuh pada epic ini.
- S902 selesai: dua celah audit ditutup — pembuatan versi kini tercatat sebagai `agent.version_created` (metadata hanya version_id, version_no, provider_key) dan penggantian binding akun tercatat sebagai `agent.bindings_updated` (signature `SetBindings` kini menerima userID agar aktor tercatat benar; metadata hanya jumlah binding). Aksi lain (create/publish/status/test agent, skill, binding skill/tool, katalog MCP, keputusan approval, siklus task/run termasuk succeeded/failed/cancelled, room/message/relay, akun, workspace, auth) sudah tercatat sebelumnya dan terverifikasi lewat hitungan baris `audit_logs` pada tes integrasi. Penyimpanan audit memakai kolom `metadata_redacted`; tes integrasi menghubungkan akun mock dengan credential sentinel dan memastikan sentinel tidak muncul di `metadata_redacted` mana pun. Usage dari event `done` tercatat di `task_runs.usage`, terekspos sebagai `usage` pada response run, dan terverifikasi tidak kosong setelah run sukses — dapat direkonsiliasi dengan `run_events`.
- S903 selesai: migrasi 0020 menambah `agents.last_heartbeat_at`. `POST /agents/{id}/heartbeat` memperbarui waktu heartbeat terakhir tanpa audit (telemetri frekuensi tinggi; endpoint terproteksi token workspace seperti route protected lain, agent terarsip ditolak `ErrConflict`, agent tak dikenal/lintas workspace `ErrNotFound`). Pembacaan presence adalah fungsi domain murni `Agent.Presence(now)`: status `busy` hanya dilaporkan bila heartbeat berumur tidak lebih dari `HeartbeatFreshWindow` (90 detik) — heartbeat berhenti membuat agent dilaporkan `idle`, bukan busy selamanya; status lain diteruskan apa adanya karena lifecycle dan pause/resume tetap eksplisit. Worker saat ini belum menulis status busy/idle sendiri, jadi heartbeat adalah sinyal presence yang dikirim identitas layanan/agent yang berjalan. Frontend menampilkan `presence` pada daftar agent ("Sesi") dan pill detail beserta waktu heartbeat terakhir bila ada.
- Verifikasi: unit `Agent.Presence` hijau (fresh, tepi batas 90 detik, basi, tanpa heartbeat, status lain pass-through); `TestAgentEP09ObservabilityIntegration` PASS (heartbeat 404/ok/arsip `ErrConflict`, busy basi menjadi idle dan busy segar tetap busy tanpa mengubah status tersimpan, audit `agent.version_created`/`agent.bindings_updated`/`account.connected`/`run.succeeded` ada, sentinel credential tidak bocor ke audit, usage run terisi); `go vet ./...` dan `go test ./...` penuh (dengan database uji) hijau termasuk seluruh tes EP-03 sampai EP-08; `npm run build` hijau; smoke BE live: heartbeat 200 dengan `last_heartbeat_at` dan `presence`, agent tak dikenal 404.
- Penutup plan: EP-01, EP-02, EP-03, EP-04, EP-05, EP-06, EP-08, dan EP-09 selesai terimplementasi dan terverifikasi. EP-07 (provider Muse nyata via Noise WS non-CVM) tetap menjadi gerbang keputusan feasibility tersendiri sesuai §13 — tidak dieksekusi pada rantai ini dan akun CVM tetap dilaporkan unsupported secara jujur sampai keputusan itu diambil.

### 12.10 EP-07 sebagian: gateway creds dan gerbang CVM selesai, transport Noise menunggu keputusan spike live (2026-12-09)

- S701 selesai pada lapisan klasifikasi dan akuisisi kredensial: `FetchGatewayCreds` di adapter muse (`internal/adapters/providers/muse/gateway.go`) memporting alur referensi `fetch_gateway_creds` persis — `auth_check`, `POST /api/hatch/vm/wake`, `lease-vm` berurutan untuk vmType `standard` lalu `hatch_vm`, `POST /api/hatch/token`, dan fallback `POST /api/hatch/noise-notary-token`. Outcome diklasifikasikan eksplisit: `ready`, `needs_auth` (401/403 atau `ok=false`), `retryable` (error transport, 5xx, VM belum assigned), `permanent` (bentuk respons rusak, mis. token kosong), dan `unsupported_cvm`. Kredensial ready di-cache per hash cookie selama 240 detik di memori adapter; token gateway/notary tidak pernah dicatat ke log. Unit test dengan server HTTP palsu membuktikan: jalur ready + cache (cookie berbeda tidak berbagi cache), fallthrough standard ke hatch_vm, lease tak terassign menjadi retryable, token hilang menjadi permanent, dan auth 401 menjadi needs_auth.
- S703 selesai pada gerbang eksekusi: deteksi CVM adalah fungsi murni `IsCVMNotaryToken` (prefix `delegation.`) dan `Msg2Confidential` (substring `confidential` pada payload Msg2), keduanya teruji unit. `Execute` kini menarik credential dari context, menjalankan klasifikasi gateway, dan mengembalikan event error jujur per outcome — `needs_auth`, `unsupported_cvm`, `provider_unavailable` (marker transient sehingga retry worker S403 bekerja sesuai S701), `gateway_error`, `missing_credential` — tidak pernah sukses palsu. `Capabilities` tetap `SupportsStream=false`, sehingga UI tidak menampilkan eksekusi protokol sebagai tersedia untuk akun CVM maupun non-CVM sampai transport ada.
- S702 belum dikerjakan dan tidak diklaim selesai: transport Noise XX (`Noise_XX_25519_AESGCM_SHA256`) di referensi hidup di `protocol_muse.rs` sepanjang 2.294 baris (handshake builder, stateless transport state, framing protobuf, subscribe `/chat/subscribe`, dan loop stream). Porting ke Go berarti mengimplementasikan kerangka Noise sendiri (tidak ada dependensi Noise di `go.mod` saat ini) dan memvalidasinya terhadap gateway nyata. Tanpa akun non-CVM nyata, hasil handshake tidak dapat dibuktikan benar — kegagalan akan tampak identik dengan sukses di unit test offline. Karena itu `Execute` untuk outcome `ready` mengembalikan error event `noise_not_implemented` secara eksplisit. Langkah spike yang tersisa, berurutan: (1) putuskan akun uji non-CVM untuk probing live `FetchGatewayCreds` (menghasilkan outcome ready/unsupported_cvm empiris dari akun terhubung pengguna — panggilan wake/lease adalah efek samping nyata pada akun), (2) implementasikan Noise XX + framing protobuf di Go meniru referensi, (3) validasi handshake live dan petakan `delta.text_append` menjadi event token berurutan.
- S704 (approval resolve pada stream Muse) dan S705 (concurrency scheduler per akun, feature flag) belum dikerjakan karena bergantung pada S702; health check dan quota RSC yang sudah ada tetap jalur provider resmi yang berfungsi. Flag kill-switch eksekusi Muse belum ditambahkan karena transportnya sendiri belum ada — gerbang satu-satunya saat ini adalah ketiadaan transport, yang gagal secara jujur.
- Verifikasi: `go vet ./...` hijau; seluruh tes paket muse hijau termasuk tes gateway baru (`TestFetchGatewayCredsReadyAndCached`, `TestFetchGatewayCredsOutcomes` lima subtes, `TestCVMMarkers`, `TestExecuteGatewayGates`). Tidak ada panggilan jaringan live yang dilakukan pada langkah ini.

### 12.11 EP-07 selesai: transport Noise live terbukti pada akun non-CVM (2026-12-09)

Pembaruan atas §12.10 setelah probing live disetujui pemilik workspace dan dijalankan terhadap akun Muse terhubung pertama ("Kacung"):

- Hasil probe empiris: `FetchGatewayCreds` menghasilkan outcome `ready` dengan `cvm=false` (gateway, auth token, dan notary token hadir) — akun tersebut bukan VM rahasia, sehingga gerbang feasibility S702 terbuka. Host per-VM (`<uuid>.metaaivm.com`) tidak ter-resolve publik dari jaringan server biasa; jalur yang bekerja adalah host gateway default `hatch.metaaivm.com` dengan routing `vm_id`/`auth_token`/`notary_token` pada query URL, persis kandidat kedua pada loop connect referensi.
- S702 selesai: transport Noise diimplementasikan di Go tanpa dependensi baru (`internal/adapters/providers/muse/noise.go`, `noise_conn.go`, `wsclient.go`, `pb.go`, `chat.go`) — initiator `Noise_XX_25519_AESGCM_SHA256` manual (HKDF/HMAC-SHA256, X25519, AES-256-GCM dari `x/crypto` dan stdlib), klien WebSocket RFC6455 minimal (TLS, masking, fragmentasi), framing protobuf terchunk (maks 65489 byte), subscribe `/chat/subscribe`, chat `/chat/stream`, dan pemetaan event NDJSON (`delta.text_append` menjadi token, fallback transkrip `delta.message_done`, penyelesaian settle 2 detik dan `agent.status` idle termasuk `online`) ke `ports.ExecutionStream`. Dua bug handshake nyata ditemukan dan diperbaiki selama validasi live: urutan `DecryptAndHash` (decrypt dengan AD `h` sebelum MixHash) dan transmisi static key terenkripsi pada Msg3 (`-> s, se`) yang sebelumnya terlewat. `Capabilities.SupportsStream` kini `true`.
- Bukti live end-to-end: `TestLiveChatProbe` (gated `MUSE_LIVE_GATEWAY_PROBE=1`) menerima balasan persis `EP07OK` dari gateway nyata; `TestMuseLiveExecutionIntegration` (package application, gated sama) menjalankan tugas melalui worker in-process dengan akun yang sama sampai run `succeeded` dengan ringkasan `EP07OK` dalam 13,6 detik. Kedua tes ter-gated dan mencatat hanya outcome serta teks balasan — tidak pernah cookie/token.
- S704 selesai: approval terverifikasi kini terhubung penuh ke alur EP-05. Stream chat memverifikasi pending approval via sentinel (`unary_json` GET `/approvals`), lalu memancarkan tool call sintetis `muse.approval` (tool_call_id `muse-appr:<id>`) yang ditangani gateway sebagai invocation + approval EP-05 (`tool_invocation`, risiko high) dan memarkir run di `waiting_approval`. Saat pengguna memutuskan di EP-05, `approvalEffects` mendorong keputusan itu ke sentinel melalui `DecideMuseApproval` adapter (`POST /approvals/{id}/decide`, best-effort dengan audit `approval.sentinel_decide_failed` bila gagal, tidak pernah memblokir resume), kemudian run dilanjutkan oleh worker seperti resume tool biasa — pertemuan ulang tool call yang sama ter-resolve idempoten (approved menjadi payload succeeded `decided`, denied menjadi already-resolved). Snapshot tanpa pending tetap diabaikan. Tes integrasi `TestMuseApprovalGateIntegration` membuktikan park → approve → sentinel `allow_once` → resolve, dan park → reject → sentinel `deny` → denied, dengan kredensial terdekripsi yang diteruskan ke decider.
- S705 selesai: kill switch `MUSE_NOISE_EXECUTION=0` (env, default aktif) menolak dial gateway dengan `noise_disabled`. Batas konkurensi Noise kini diterapkan di adapter: limiter per akun (kunci hash kredensial, default 1) plus kap global (default 8), dapat diatur lewat `WithNoiseConcurrency`; slot dilepas saat stream selesai/error atau context eksekusi batal (termasuk saat run terparkir untuk approval), dan kelebihan ditolak jujur dengan `concurrency_limited`. Teruji unit (per-kunci, global, release idempoten) dan pada `Execute` offline.
- Verifikasi: `go vet ./...` hijau; seluruh tes offline hijau (gateway, penanda CVM, gerbang execute termasuk kill switch dan konkurensi, codec protobuf, resolusi URL, prosesor baris chat termasuk emisi approval terverifikasi, gate approval EP-05↔sentinel); `TestMuseApprovalGateIntegration` PASS; probe live chat regresi PASS dengan balasan persis `EP07OK` setelah perubahan limiter dan wiring approval. Dengan ini seluruh epic EP-01 sampai EP-09 selesai tanpa sisa parsial.

### 12.12 Peningkatan UI agent: pagination dan konten list (2026-12-09)

Polish frontend di luar story epic (tetap dalam lingkup fitur agent):

- Komponen `Pagination` reusable di `components/ui.tsx`: teks rentang ("Menampilkan a–b dari n"), nomor halaman dengan ellipsis, Sebelumnya/Berikutnya, dan pemilih ukuran halaman opsional.
- Daftar Agent: pagination kini dengan nomor halaman dan pilihan 6/12/24 per halaman, halaman ter-reset secara otomatis saat filter, pencarian, atau ukuran halaman berubah (bug lama: halaman bisa melampaui hasil filter dan tampak kosong palsu). Kartu dan tabel kini menampilkan heartbeat terakhir dan tanggal dibuat (response agent menambah `created_at`); teks usang "MCP: belum ada (M4)" diganti metadata heartbeat/kreasi yang nyata; pill status memakai `presence` terhitung (S903), bukan status mentah; keadaan kosong dibedakan antara "belum ada agent" dan "tidak cocok dengan filter".
- Halaman detail agent: tab Riwayat Tugas (10 per halaman) dan Log (20 per halaman) kini berpaginasi di sisi klien atas data yang sudah dimuat dari backend (50 tugas / 100 event terakhir), ter-reset saat berpindah agent.
- Verifikasi: `npm run build` hijau; Playwright E2E nyata PASS (8 agent uji: rentang halaman 1, Berikutnya ke halaman 2, ukuran 24 menampilkan semua, ganti filter me-reset halaman, kolom Terakhir Aktif pada tabel) dengan inspeksi screenshot; `go vet` untuk DTO hijau.

### 12.13 Redesign wizard buat agent mengikuti design Stitch 03c (2026-12-10)

Wizard "Buat Agent" ditulis ulang mengikuti konten design asli `docs/qa/stitch/03c-wizard.html` dan spesifikasi `Design.md` 5.2, dengan aturan antislop mode during:

- Pola satu halaman: empat section bertumpuk (1 Identitas & Role, 2 Akun Muse & Provider, 3 Persona, 4 MCP Tools, Skills & Approval) dengan stepper sebagai navigasi anchor yang benar-benar scroll dan mengikuti posisi section saat halaman digulir. Versi lama hanya mengganti highlight stepper tanpa berpindah (kontrol mati).
- Preset role dari design (QA, Manager, R&D, Product, Security, Developer, Analyst, Creative, DevOps, Support) mengisi role_key dan field Role/Jabatan. Avatar karakter 3D dari design tidak dipakai karena asetnya tidak ada dan data agent hanya menyimpan role_key; inisial jujur dipakai sebagai placeholder (R-23).
- Mode approval kini dapat diatur saat pembuatan agent: radio default (Langsung jalan / Tanya untuk aksi sensitif / Selalu tanya) berlaku untuk tool MCP terpilih, dengan override per tool. Ini mencerminkan model backend yang sebenarnya: `approval_mode` melekat pada binding tool per versi. Sebelumnya wizard tidak punya pengaturan approval sama sekali dan hanya menampilkan catatan teks. Tab MCP Tools di halaman detail memakai label yang sama.
- Pemilih Gateway Node yang mati dihapus: tidak ada konsep gateway node di backend (gateway Muse bersifat internal), jadi tidak ada yang bisa dipilih pengguna.
- Alur pembuatan diperkeras: validasi inline per field dengan scroll dan fokus ke field pertama yang salah (atribut `required` HTML dihapus karena memblokir event submit); urutan create agent, versi, binding skill/tool/akun, lalu publish terakhir, sehingga kegagalan di tengah menyisakan draft yang dapat dilanjutkan dari halaman detail alih-alih agent terpublish setengah jadi atau duplikat dari retry. Slug dibuat dari nama agent, bukan lagi field manual maupun timestamp yang tak terlihat.
- Keadaan kosong akun Muse kini menawarkan jalan keluar (tautan ke Multi Account atau lanjut tanpa binding), bukan dropdown kosong tanpa penjelasan.
- Halaman Manajemen Agent diselaraskan dengan `03-agents.html`: judul dan subjudul design, hitungan akun terhubung yang nyata, kartu dengan avatar di kiri nama dan role, bar Kapasitas berlabel "terpakai", baris Sesi/Akun label-kiri nilai-kanan dari state backend nyata. Chip MCP tools dari design tidak ditampilkan karena endpoint list agent tidak memuat data tools per agent; tidak ada data yang dibuat-buat.
- Verifikasi: `npm run build` hijau; Playwright E2E wizard PASS (stepper scroll nyata, validasi inline pada submit kosong, preview approval berubah, agent terbuat lewat UI dengan status published dan tepat satu versi, tanpa duplikat, tanpa overflow horizontal di viewport 390px) dengan inspeksi screenshot.

### 12.14 Wizard 3 step sungguhan tanpa mock dan tanpa nama persona terpisah (2026-12-10)

Koreksi atas 12.13 berdasarkan kajian ulang alur produksi:

- Wizard kini benar-benar bertahap: tepat satu step ter-render dalam satu waktu (1 Identitas, 2 Akun Muse & Persona, 3 MCP, Skill & Approval) dengan tombol Berikutnya/Kembali dan validasi per step. Pola section bertumpuk satu halaman ditinggalkan karena bukan wizard.
- Preset role dihapus; cukup input teks Role/Jabatan bebas.
- Pilihan Provider Eksekusi mock/muse dan input Model key dihapus dari wizard dan dari form versi baru di halaman detail. Produksi hanya memakai provider muse pada akun Muse terikat; adapter muse tidak membaca model_key sama sekali (terverifikasi di kode), dan dispatch runtime mengambil provider dari akun, bukan dari versi. Versi yang dibuat wizard selalu `provider_key: "muse"`, `model_key: "muse-default"` sebagai label internal. Adapter mock di backend tetap ada untuk pengujian internal dan tidak lagi terekspos di UI.
- Field Nama Persona dihapus di wizard dan form versi baru detail. `persona_name` selalu nama agent; yang membedakan persona adalah instruksi persona itu sendiri.
- Bug nyata ditemukan saat verifikasi browser: tombol Berikutnya ikut men-submit form karena tombol footer diganti dari type=button menjadi type=submit pada klik yang sama (submitter tercatat sebagai tombol yang baru dirender). Perbaikan: tidak ada tombol type=submit di footer wizard; aksi akhir adalah tombol biasa, dan submit form lewat Enter dirutekan per step (Berikutnya di step awal, buat agent di step akhir).
- Verifikasi: `npm run build` hijau; Playwright E2E PASS (step lain tersembunyi di tiap step, validasi inline menghalangi Berikutnya, Kembali mempertahankan input, tidak ada kata mock maupun Nama Persona di wizard, agent terpublikasi dengan tepat satu versi provider muse dan persona_name sama dengan nama agent, tanpa overflow horizontal di 390px) dengan inspeksi screenshot tiap step.

### 12.15 Perbaikan angka halaman aktif tidak terlihat (2026-12-10)

Komponen `Pagination` memasang class dasar (`bg-surface`, `text-text-muted`) dan override aktif (`bg-brand-700`, `text-white`) secara bersamaan; urutan di stylesheet yang menentukan pemenang, sehingga angka halaman aktif tampil putih di atas putih. Kelas idle dan aktif kini saling eksklusif, halaman aktif dirender sebagai penanda `aria-current="page"` non-interaktif dengan teks tebal, dan tombol halaman mendapat focus ring. Terverifikasi lewat E2E pagination dan inspeksi screenshot (angka aktif hijau terlihat).

### 12.16 Pagination dipindah ke backend untuk semua list dengan kontrak bersama (2026-12-10)

Seluruh list yang tampil ke pengguna kini berpaginasi di backend dengan satu kontrak bersama BE-FE: query `page` (mulai 1) dan `per_page` (default 20, maksimum 100; parameter `limit` lama diterima sebagai alias), dan setiap response list membawa blok `pagination` berisi `page`, `per_page`, `total_items`, dan `total_pages`. Nilai tidak valid ditolak sebagai invalid input.

- Backend: tipe `PageRequest`, `PageMeta`, dan `PageResult` di domain, helper parse query bersama di transport, dan query `COUNT` plus `LIMIT/OFFSET` di repository postgres. Endpoint yang berpaginasi adalah daftar agent (dengan filter status online/paused/draft dan pencarian nama/slug di server), daftar akun (filter status koneksi, kuota minimum, dan pencarian, plus blok `summary` agregat workspace untuk kartu KPI), workspace milik pengguna, versi agent, binding akun per agent dan per akun, skill katalog, skill dan tool per versi, server dan tool MCP, invocation tool, approval (filter status/risiko/jenis resource yang ada dipertahankan), run per tugas, tugas dan log per agent, room, aktivitas room, dan daftar aktivitas audit di dashboard. Dua pengecualian tetap memakai cursor karena semantiknya memang cursor: pesan room (riwayat chat) dan event per run (replay/resume). Metode repository lama tetap dipertahankan untuk pemanggil internal seperti enrichment dan clone, sedangkan jalur HTTP memakai varian berpaginasi.
- Frontend: komponen `Pagination` yang sama kini digerakkan oleh meta dari backend di Manajemen Agent (filter, hitungan pill, dan pencarian semuanya dari server; hitungan pill diambil dengan `per_page=1` per filter), Manajemen Akun (KPI dari `summary` backend, bukan dari halaman yang sedang tampil), serta tab Riwayat Tugas (10 per halaman) dan Log (20 per halaman) di detail agent. Katalog picker yang memang membutuhkan semua opsi (akun untuk binding, katalog skill dan tool MCP, versi, daftar agent untuk percakapan dan binding dari sisi akun) meminta `per_page=100` dalam satu kali ambil.
- Catatan commit: file dashboard (repository, usecase, controller backend serta halaman Dashboard dan AppShell di frontend) memuat perubahan pagination di atas perubahan WIP lama yang belum tercommit (filter `resource_id` pada activity), sehingga kelima file itu ditinggalkan di working tree sesuai aturan commit terpisah dan belum masuk commit pagination ini. Kode pagination untuk endpoint activity sudah terimplementasi dan terverifikasi di working tree, tetapi baru bisa di-commit bersama keputusan pemilik atas WIP dashboard tersebut.
- Verifikasi: `go build`, `go vet`, dan suite test penuh dengan database hijau termasuk unit test normalisasi pagination; probe HTTP langsung lulus untuk meta di semua endpoint list, filter status dan pencarian agent, summary akun, alias `limit`, dan penolakan halaman tidak valid; Playwright E2E pagination agent lulus dengan data server (pindah halaman, ukuran halaman, reset saat filter, kolom tabel); spot-check browser halaman Accounts, Dashboard, dan Agent tanpa error halaman.

### 12.17 Higiene database dev/test dan pembersihan data sintetis di muse_lab (2026-12-10)

Insiden data mock di database dev terungkap saat pengguna membuka aplikasi: database `muse_lab` ternyata menumpuk artefak uji dari seluruh sesi pengembangan epic, karena integration test internal/application memilih workspace pertama yang ditemukan di database (`LIMIT 1` tanpa urutan) lalu membuat akun provider mock dan agent sintetis di dalamnya, dan beberapa run suite dijalankan dengan `TEST_DATABASE_URL` yang menunjuk ke database dev. Probe HTTP dan E2E manual juga membuat user, workspace, dan agent sintetis di database yang sama lewat API yang sedang berjalan.

Perbaikan yang dilakukan: `TEST_DATABASE_URL` ditambahkan ke `.env` menunjuk `muse_lab_test` (database test dimigrasi penuh sampai 25 tabel), dan seluruh suite dijalankan ulang di sana sampai hijau. Suite EP03 memang dirancang dengan asumsi proses worker API ikut menguras antrian run di database yang sama, jadi verifikasi test yang benar menjalankan satu proses API terhadap database test selama suite berjalan. Database dev dibersihkan secara terukur dalam satu transaksi dengan backup daftar ID di file sementara: 35 user probe `@example.com` beserta workspace-nya dihapus (cascade), lalu di workspace pemilik dihapus 205 akun non-muse (mock/flaky/slowmock/toolmock/permfail/nocancel), 204 agent sintetis, 320 tugas uji (termasuk 13 tugas berjudul percakapan uji yang berulang), 48 approval, 5 room EP06, 45 server MCP ep05, 8 skill EP01 dan 1 skill smoke, 2 agent smoke terarsip, 157 secret yatim, dan 555 baris audit yang menunjuk resource yang sudah dihapus. Data asli pemilik utuh terverifikasi sesudahnya: tepat satu akun muse terhubung, satu agent bernama Babu, satu user dan satu workspace pemilik, serta 16 baris audit asli. Aturan ke depan: test dan probe tidak pernah menunjuk database dev; probe HTTP terisolasi memakai database test atau stack E2E terpisah sesuai konfigurasi Playwright yang ada.

### 12.18 UI Agent Room sesuai design Stitch 05/05b (2026-12-10)

Design live di Stitch MCP (project Muse Agent Orchestrator) ternyata memiliki layar khusus yang tidak ada di export HTML lokal: `05. Conversations (Multi-Agent Room)` dan `05b. Create Multi-Agent Room`. UI Agent Room kini mengikuti keduanya:

- Daftar room tetap kartu berpaginasi backend, kini dilengkapi `member_count` dari backend (dihitung dari anggota aktif per room di handler list/create/get room) sehingga kartu menampilkan jumlah agent asli seperti pola kartu dashboard Stitch.
- Halaman buat room `/rooms/new` mengikuti 05b tiga tahap: Identitas & Tujuan (nama, tujuan, visibilitas), Peserta Muse Agents (picker katalog agent dengan role per anggota), Shared Context & Guardrails (brief awal tersimpan di `settings.brief` dan ditampilkan di panel Info Room, serta batas hop `settings.max_hops` yang memang dibaca backend saat relay). Pilihan mode orkestrasi dan picker Knowledge/RAG dari design tidak diimplementasikan karena backend room tidak memiliki field binding attach seperti itu; mode eksekusi dipilih per pesan di composer.
- Detail room `/rooms/:roomId` mengikuti layout 05 tiga kolom: rail kiri daftar room dengan pencarian dan tombol Buat Room, kolom tengah percakapan (tab Percakapan dan Aktivitas), panel kanan Info Room (slug, visibilitas, status, jumlah agent, brief, batas hop, daftar anggota dengan role dan titik presence asli, tombol Kelola Anggota dan Pengaturan). Menu sidebar Agent Room dan kartu dashboard kini menaut ke `/rooms`.
- Percakapan: polling pesan cursor setiap 4 detik, composer dengan tombol Mention Agent (`@team` dan `@slug` anggota aktif), mode eksekusi per pesan (otomatis/paralel/berurutan+review), balas pesan, dan chip status serta mention tak dikenal dari metadata backend.
- Temuan semantik penting: hasil agent BUKAN pesan room. Worker hanya menyimpan `result_summary` pada run dan mengubah status pesan induk menjadi completed/failed, sehingga UI me-render kartu hasil per child run di bawah pesan pemicunya dari endpoint orkestrasi (status, ringkasan hasil, atau kode error), diperbarui selama run belum terminal. Relay tersedia per pesan agent dan per kartu hasil run, dengan intent, isi pesan relay, penolakan backend yang dipetakan ke bahasa pengguna, dan catatan dedupe satu relay per pesan sumber.
- Aktivitas room berpaginasi backend menampilkan event run. Modal anggota mengganti keanggotaan lewat `PUT members`, modal pengaturan mengubah nama/tujuan/visibilitas/status lewat `PATCH` dan mengarsipkan lewat `DELETE` dengan konfirmasi dua langkah.
- Verifikasi: build frontend dan backend hijau; Playwright E2E rooms lulus di stack test terisolasi dengan dua agent mock terpublikasi dan terikat (buat room dari wizard, mention lewat picker, hasil run tampil, rename dari Pengaturan, tab Aktivitas, relay Delegasi antar-agent tampil sebagai pesan room), dengan inspeksi screenshot create/list/detail/relay.

### 12.19 Penyempurnaan Agent Room dengan adopsi dari multi-agent-manager (2026-12-10)

Aplikasi referensi `D:\Project\multi-agent-manager` (Tauri, `src/main.ts`) mengimplementasikan konsep yang sama dengan nama group chat. Perilaku yang diadopsi ke room kita, disesuaikan dengan semantik backend yang ada:

- Backend: `last_message` pada response room (list/get/create) untuk preview pesan terakhir di kartu daftar dan rail pengalih; cursor `before` pada list pesan room termasuk sentinel `latest` untuk halaman terbaru dan tombol Muat pesan lebih lama, menggantikan batas muat lama.
- Composer: ketik `@` membuka typeahead mention dengan filter, navigasi panah, Enter/Tab untuk memilih, Escape untuk menutup (tombol Mention Agent tetap ada dan membuka menu yang sama); chip target eksplisit per anggota dengan nomor urutan pada mode review dan teks petunjuk routing yang sama polanya dengan referensi (mention inline mengalahkan chip, suffix mode workspace); draft dan pilihan chip tersimpan per room di perangkat.
- Mode orkestrasi workspace (`settings.workflow_mode`: paralel/review berurutan/A2A relay) dapat dipilih saat membuat room dan di Pengaturan, menjadi default mode composer.
- Timeline: pemisah waktu antar pesan (celah lebih dari 30 menit), highlight mention yang ter-resolve di teks pesan dan hasil run, tombol Salin per pesan, pencarian di dalam percakapan termuat, titik belum dibaca per room dari penanda baca lokal perangkat.
- Kartu hasil run: tombol Ulangi untuk run gagal (`POST /runs/{id}/retry`), kotak khusus `needs_auth` dengan tautan reconnect ke Multi Account, dan kotak approval untuk run `waiting_approval` (ringkasan aksi, risiko, kedaluwarsa, tombol Setujui/Tolak via `PATCH /approvals/{id}`; approval dicocokkan dari `resource_id` run atau pengirim agent sebagai fallback). Status turunan anggota (sedang berjalan, perlu login ulang) tampil di panel Info Room.
- Sematkan ke brief: potongan pesan ditambahkan ke `settings.brief` room (konteks bersama) lewat PATCH dengan map settings utuh, tampil di panel Info Room.
- Mobile: panel Info Room tersembunyi secara default di bawah xl dan dibuka lewat tombol Info & Anggota; layout composer ditumpuk agar tidak sempit di lebar menengah. Panel modal bersama kini dibatasi tinggi viewport dan dapat di-scroll agar tombol tutup selalu terjangkau.
- Yang tidak diadopsi pada tahap itu: thread binding sesi web provider, auto-channel berbasis kuota provider, media attachment, template slash, dan skill inline per grup, karena tidak ada padanan datanya di backend kita; skill tetap terikat per versi agent. Kelima keputusan itu dikaji ulang pada §12.20.

Verifikasi: `go test ./...` penuh hijau di DB test dengan worker API aktif; build frontend hijau; Playwright E2E rooms kini 6 test dan semuanya lulus (alur buat room sampai relay, chip target, typeahead keyboard, reply, pin ke brief, pencarian chat, modal orkestrasi, modal anggota, arsip room, muat pesan lama melampaui 50 pesan, dan layout mobile 390px), dengan inspeksi screenshot termasuk mobile. Setiap test memakai user dan workspace unik di DB test agar katalog picker tidak melewati batas 100 agent dari run sebelumnya. Tombol approval pada kartu hasil terimplementasi tetapi belum teruji E2E karena membuat run `waiting_approval` membutuhkan tool terikat approval; bukti live dengan akun Muse asli juga masih menunggu reconnect cookie pemilik.

### 12.20 Adopsi terpilih dari multi-agent-manager melalui party mode (2026-12-10)

Party mode BMAD (Mary Analyst, Winston Architect, Amelia Dev) mengkaji ulang kelima fitur yang sebelumnya tidak diadopsi, dengan bukti dari kedua codebase. Konsensus: dua fitur layak sekarang dalam bentuk yang disesuaikan, dua bentuk lokalnya diambil, dan satu ditunda dengan syarat bukti.

- Template slash prompt diadopsi murni frontend: ketik `/shortcut` di composer membuka menu template (pola typeahead yang sama dengan mention), isi template menyisipkan teks ke draf, dan template dikelola lewat modal Kelola template. Penyimpanan per workspace di perangkat (localStorage) dengan tiga template awal (brief, SEO, review); belum ada penyimpanan backend karena template hanya transformasi draf sebelum kirim.
- Shared context diaktifkan: `settings.brief` room kini dibekukan ke `task.Input["shared_context"]` saat dispatch (cap 8.000 rune) dan disisipkan context builder sebagai section latar berlabel non-instruksi, tercatat `shared_context_chars` di snapshot run. Sebelumnya brief hanya tampil di panel Info dan tidak pernah dibaca agent.
- Skill bersama room diadopsi dalam bentuk settings: daftar `{name, content, enabled}` disimpan di `settings.shared_skills`, dikelola lewat modal Konteks & Skill Bersama di panel Info Room, dibekukan saat dispatch (cap 4.000 rune per skill, 12.000 total) sebagai section Skill bersama room. Skill versi agent kini juga masuk prompt sebagai daftar nama dan deskripsi (worker mengirim `version_skills`, repo membaca `agent_skills.description`), dibatasi 4.000 rune total.
- Kontinuitas percakapan (bentuk lokal thread binding): 30 pesan room terakhir sebelum pesan baru dibekukan sebagai `messages` transcript (nama pengirim agent, cap 1.000 rune per pesan) dan tunduk pada `max_messages` serta ACL context builder yang sudah ada. Peran anggota room (`member_roles`) juga dibekukan per agent dan masuk prompt sebagai satu baris peran. Resume sesi sisi provider tetap ditunda karena protokol gateway Muse belum terbukti mendukung kelanjutan percakapan; syarat adopsi lanjutan adalah bukti capture bahwa stream menerima id percakapan.
- Auto-channel diadopsi dalam bentuk per-role, bukan per-kategori-provider: chip Auto muncul untuk role dengan sedikitnya dua anggota aktif; backend memilih satu agent role tersebut yang kuota akun terikatnya terendah (snapshot `percent_used`; tidak diketahui bernilai netral 50, habis di atas 100 tidak eligible, seri berdasarkan urutan anggota). Mention eksplisit tetap menang atas chip dan auto; hasil routing dicatat sebagai metadata `auto_routed_channel` dan `auto_routed_agent_id` dan tampil sebagai chip pada pesan. Akun tidak pernah ditukar di balik persona; hanya agent se-role yang dipilih.
- Media attachment tetap ditunda: belum ada penyimpanan file, ACL file, atau kemampuan adapter menerima input non-teks (prompt hanya item teks), sehingga attach apa pun hari ini hanya akan menjadi label. Syarat adopsi: keputusan storage dan ACL workspace, validasi mime dan ukuran, dan bukti provider menerima lampiran atau jalur ekstraksi teks.
- Verifikasi: unit test baru menutup section konteks bersama dan capnya, pemilih auto-channel (terendah menang, habis dilewati, netral, seri urutan, semua habis nihil), dan filter skill bersama; E2E rooms kini 7 test lulus termasuk modal konteks dan skill, ekspansi slash, dan routing auto; freeze konteks dibuktikan langsung di DB test (input task memuat shared_context, satu shared skill, member_roles, dan messages riwayat pada dispatch kedua; snapshot run mencatat hitungan yang sama). Tombol approval dan bukti live akun asli tetap terbuka seperti §12.19.

### 12.21 Media attachment di Cloudflare R2 dan thread binding lane provider (2026-12-10)

Dua fitur yang ditunda pada §12.20 kini dibuka kembali atas keputusan pemilik, dengan media disimpan di Cloudflare R2.

Media attachment:

- Storage adalah bucket R2 privat `muse-lab` (APAC) melalui S3 API, di balik interface `FileStore` yang sama dengan adapter lokal. Adapter R2 menandatangani permintaan dengan SigV4 yang diimplementasikan memakai standard library saja (region `auto`, payload hash SHA-256 eksplisit karena upload dibatasi 10 MiB). Pemilihan backend lewat env `FILE_STORAGE_BACKEND=local|r2` (default local untuk pengembangan dan test); mode r2 mewajibkan `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, dan `R2_SECRET_ACCESS_KEY` dari env saja, dengan nama variabel yang kurang disebutkan eksplisit saat boot tanpa pernah mencetak nilai rahasia. Kredensial S3 bucket belum diisi pemilik, sehingga mode r2 belum aktif di environment mana pun sampai pemilik membuat token API R2 dan mengisinya di `.env`, lalu mengganti `FILE_STORAGE_BACKEND=r2`.
- Byte tidak pernah disajikan langsung dari R2. API membaca objek lewat adapter dan menyajikannya di bawah ACL workspace dan room, sehingga bucket harus tetap privat. Public Development URL pada dashboard bucket masih aktif saat penulisan ini dan wajib dimatikan (tombol Disable di Settings bucket) karena URL publik apa pun akan memotong ACL sepenuhnya; kode aplikasi tidak pernah memakai domain `r2.dev` tersebut.
- Model data: tabel `room_files` (migrasi 0021) menyimpan metadata dan ACL; objek memakai kunci `{workspace_id}/{uuid+ext}` dengan nama tersimpan yang digenerate server. Tipe mime ditentukan dari sniffing byte asli (`DetectContentType`, dengan suffix charset dibuang untuk teks) dan hanya allowlist yang diterima: png, jpeg, gif, webp, text/plain, markdown (tersimpan sebagai `.txt` karena sniffing teks tidak membedakan markdown), dan pdf. Batasnya 10 MiB per file dan 3 file per pesan; nama asli hanya untuk tampilan setelah disanitasi. File mulai sebagai pending (`message_id` NULL) dan ter-link ke tepat satu pesan saat pesan dikirim, dijaga hitungan baris update di repository; percobaan memakai ulang file yang sudah ter-link ditolak conflict.
- Endpoint: `POST /rooms/{roomId}/files` (multipart, satu file per panggilan, cap body 11 MiB) dan `GET /rooms/{roomId}/files/{fileId}` (ACL workspace+room; image dan pdf inline, lainnya attachment, selalu `nosniff`). Pesan membawa deskriptor lampiran di metadata (`id`, `name`, `mime_type`, `size_bytes`) dan diterima lewat `attachment_ids` pada body post message. Pesan tetap wajib berisi teks karena kontrak body yang sudah ada menolak teks kosong, termasuk pesan ber-lampiran.
- Dispatch: file teks diekstrak saat freeze (cap 4.000 rune per file) dan masuk `task.Input["files"]` sebagai entri berisi `content`, sehingga jalur ekstraksi teks yang sudah didukung context builder menggunakannya; file biner hanya masuk sebagai referensi nama karena protokol provider hari ini hanya menerima item teks. Tidak ada jalur placeholder yang pura-pura mengirim byte gambar ke provider.
- UI composer: tombol Lampiran membuka pemilih file dengan accept sesuai allowlist, pratinjau chip berisi thumbnail untuk gambar dan ikon file untuk lainnya, nama dan ukuran, tombol hapus per chip, dan validasi client untuk jumlah dan ukuran. Bubble menampilkan chip unduh untuk non-gambar dan pratinjau gambar yang dimuat lewat blob terautentikasi (`api.getBlob`) dengan revoke object URL saat unmount; kegagalan muat atau unduh ditampilkan pada chip itu sendiri, bukan diam-diam.

Thread binding sesi provider:

- Tabel `room_thread_bindings` (migrasi 0022) menyimpan satu `node_id` lane per kunci `(workspace, room, agent, account)`. Saat worker mengeksekusi run ber-room, lane binding dipakai lewat `ExecuteRequest.NodeID` dan adapter Muse mengirimkannya apa adanya sebagai `node_id` pada chat stream gateway; tanpa binding (atau binding dimatikan lewat kill switch `MUSE_THREAD_BINDING=0`) adapter memakai node acak baru seperti sebelumnya. Bila sebuah attempt gagal tanpa menghasilkan teks sama sekali, binding diinvalidasi sehingga attempt atau run berikutnya memulai lane baru.
- Status bukti harus dibaca apa adanya: ini adalah hipotesis lane-reuse, bukan fakta terverifikasi. Field `node_id` memang dikirim gateway per stream, tetapi belum terbukti bahwa memakai ulang node yang sama memberi recall lintas stream. Probe live `TestLiveThreadResumeProbe` pada 2026-12-10 berakhir SKIP dengan klasifikasi kredensial `retryable` untuk akun Kacung karena mesin pengembangan bahkan tidak mencapai `https://muse.ai/api/auth/check` (connect timeout). Jadi jalur binding terpasang dengan fallback aman ke lane baru, tetapi klaim resume provider belum boleh dinyatakan terbukti sampai probe yang sama lulus saat akun reachable dan menunjukkan recall. Konteks lokal §12.20 (transcript riwayat yang dibekukan) tetap menjadi jaminan kontinuitas yang bekerja hari ini di kedua kasus.

Perbaikan sampingan yang ditemukan gate ini: urutan klaim `ClaimRun` kini mendahulukan reclaim run in-flight yang lease-nya kedaluwarsa sebelum run `queued`, yang sebelumnya dapat mengunci antrean FIFO tanpa henti ketika sebuah run `validating` yatim menghalangi run queued se-agent yang mentok cap konkurensi (drain integrasi timeout dengan dua run pending yang tidak pernah bergerak).

Verifikasi: unit test menutup klasifikasi mime (termasuk header exe dan HTML yang ditolak, serta regresi suffix `charset` pada teks), sanitasi nama, round-trip dan isolasi workspace adapter lokal, dan adapter R2 terhadap transport palsu in-memory (jalur objek, header autentikasi SigV4 dengan signed headers dan payload hash yang benar, penolakan nama tidak aman sebelum HTTP apa pun, dan status 403 yang muncul ke pemanggil). Test integrasi runtime §12.21 menutup upload exe yang ditolak sniffing, pembekuan teks ke `Input["files"]` dengan png sebagai referensi saja, link tepat sekali dan relink conflict, round-trip baca ACL serta penolakan lintas room, dan pembentukan binding thread yang dipakai ulang pada pesan kedua. Suite Go penuh hijau secara serial (`-p 1`); eksekusi paralel antar-paket memang berbagi antrean DB test dan terbukti flaky pada test WS (hijau saat serial maupun saat paketnya sendiri), sehingga serial adalah gate yang dinyatakan. E2E rooms kini 8 test lulus, termasuk media: upload txt dan png lewat composer, chip unduh dan pratinjau gambar blob terautentikasi (dimensi natural 32px dibuktikan di test) pada bubble, hasil run tampil normal, dan screenshot composer serta bubble diperiksa manual. Migrasi 0021 dan 0022 terapan di DB test untuk gate ini dan akan terapan di DB dev lewat `RunMigrations` pada start API pertama berikutnya.

Sisa pekerjaan yang dinyatakan terbuka: pemilik mengisi kredensial R2 dan mematikan Public Development URL lalu mengaktifkan `FILE_STORAGE_BACKEND=r2`; bukti recall thread live saat gateway reachable; job cleanup untuk file pending yatim dari draft yang dibatalkan; dan permukaan approval kartu hasil yang masih belum teruji E2E seperti pada §12.19.

### 12.22 Audit field persona, description, dan system instruction (2026-12-10)

Audit ini menjawab kebingungan pengguna di halaman detail agent: teks "System instruction" yang tampil di detail berasal dari mana, apakah ada saat pembuatan agent, dan bagaimana seharusnya field-field itu di BE dan FE. Semua klaim di bawah diverifikasi dari skema DB dev, kode BE/FE, dan dokumen (PROJECT_CONTEXT, FINAL_DATABASE_DESIGN, FINAL_API_SPECIFICATION).

Peta field yang sebenarnya:

| Field | Tabel | Semantik | Input FE | Tampil di FE | Masuk prompt |
|---|---|---|---|---|---|
| `description` | `agents` | Keterangan katalog singkat agent | Wizard langkah 1 label "Deskripsi" (opsional) dan textarea di detail | Kartu daftar agent dan form edit detail | Tidak |
| `persona_name` | `agent_versions` | Nama persona milik versi (OD-09: persona adalah field di versi, tanpa tabel terpisah) | Tidak ada input; selalu mengikuti nama agent (wizard dan draft versi baru) | Detail ("Persona:"), daftar versi | Tidak (hanya prefix balasan mock di test) |
| `persona_description` | `agent_versions` | Kolom nullable dari desain awal tanpa semantik yang dipakai | Tidak ada | Tidak ada | Tidak |
| `system_instruction` | `agent_versions` | Instruksi persona milik versi; wajib diisi untuk membuat versi | Wizard langkah 2 dan form draft versi baru, keduanya berlabel "Instruksi Persona" | Detail versi terpilih (read-only) | Ya, verbatim sebagai system prompt |

Jawaban atas pertanyaan pengguna: teks "System instruction" di detail adalah nilai `agent_versions.system_instruction` milik versi yang sedang dipilih. Field itu memang ada saat pembuatan agent, tetapi labelnya di wizard adalah "Instruksi Persona", bukan "System instruction" — perbedaan label untuk field yang sama persis adalah sumber kebingungannya. Isi kesepuluh agent produksi di DB dev terkonfirmasi berasal dari sana (panjang instruksi 646 sampai 961 karakter per agent, `persona_description` NULL pada semuanya, `description` agent terisi satu-dua kalimat peran).

Temuan audit:

1. Label tidak konsisten (diperbaiki): tampilan detail memakai label Inggris "System instruction" sementara wizard dan form draft memakai "Instruksi Persona" untuk field yang sama. Label detail kini "Instruksi Persona" dengan kalimat penjelasan asal dan penggunaannya, dan teks bantuan wizard serta draft diperjelas bahwa instruksi ini menjadi system prompt saat agent dijalankan. Eksekusi memang memakai `system_instruction` apa adanya sebagai system prompt (context builder dan jalur eksekusi agent sama-sama mengambil field itu), sedangkan `persona_name`, `persona_description`, dan `description` tidak pernah masuk prompt.
2. `persona_description` adalah field mati: diterima dan dikembalikan DTO serta ikut dalam `config_hash`, tetapi tidak pernah diisi FE, tidak pernah ditampilkan, tidak pernah dipakai prompt, dan NULL pada seluruh agent produksi. Keputusan lanjutan pemilik (lihat §12.23): kolom dihapus total lewat migrasi 0023, bukan dipertahankan.
3. Celah dokumen: FINAL_API_SPECIFICATION bagian 2.5 menjanjikan `GET /personas` sebagai agregat persona dari versi aktif, tetapi endpoint itu tidak ada di backend dan tidak ada konsumen FE untuknya. Dicatat sebagai utang dokumentasi yang tertunda, bukan diam-diam diimplementasikan tanpa kebutuhan nyata.
4. Yang sudah benar dan tidak diubah: `description` agent adalah katalog teks pendek (tampil di kartu daftar dan bisa diedit di detail), `persona_name` otomatis mengikuti nama agent sesuai keputusan UX sebelumnya (pengguna secara eksplisit menolak nama persona terpisah), dan perubahan instruksi selalu lewat versi draft baru lalu publish, bukan edit di tempat.

Verifikasi: build frontend hijau setelah perubahan label, pencarian kode memastikan tidak ada sisa label lama, dan nilai aktual kesepuluh agent produksi diperiksa langsung di DB dev. Tidak ada perubahan skema, DTO, atau perilaku eksekusi pada audit ini.

### 12.23 Penghapusan kolom persona_description (2026-12-10)

Menindaklanjuti audit §12.22 atas keputusan pemilik, kolom `persona_description` pada `agent_versions` dihapus total:

- Migrasi baru `0023_drop_persona_description.sql` menjatuhkan kolom tersebut (Down mengembalikan kolom `text` nullable). Migrasi historis 0010 tidak diubah karena sudah terapan di semua database.
- Seluruh jejak field dihapus dari domain, repository postgres (insert dan select), usecase (input create version dan clone), DTO request/response HTTP, tipe FE `AgentVersionFull`, dan test hash konfigurasi. Melepas field ini dari input `config_hash` membuat hash yang dihitung ulang berbeda dari hash tersimpan sebelum migrasi; efeknya terbatas pada dedup konfigurasi yang melewatkan satu kali, bukan kerusakan data karena versi bersifat immutable.
- Dua dokumen desain basis data (FINAL_DATABASE_DESIGN dan dokumen teknis 03) diperbarui agar tidak lagi mencantumkan kolomnya.
- Migrasi 0023 terapan dan terverifikasi di DB dev `muse_lab` dan DB test `muse_lab_test`: kolom tidak ada lagi di kedua database dan baris versinya tercatat di `schema_migrations`.

### 12.24 Penyelarasan UI Agent Room dengan design Stitch screen 05 (2026-12-10)

Pengguna menilai UI Agent Room hasil sebelumnya jelek dan tidak sesuai design Stitch miliknya, lalu meminta analisa ulang per bagian terhadap proyek Stitch `8134263591593477607` node `node_3380338698423369484` ("05. Conversations (Multi-Agent Room)", 1440x1024) dan implementasi yang benar. Design diambil langsung dari MCP Stitch (`list_screens`, `get_screen`, lalu `download_file` karena varian MCP ini mengembalikan metadata tanpa URL; kunci API hanya dibaca dari config Muse level user dan tidak pernah dicetak). HTML design tersimpan sebagai `docs/qa/stitch/05-agent-room.html` mengikuti pola ekspor screen 01 sampai 03 yang sudah ada.

Temuan per bagian, dibandingkan dengan implementasi sebelum perbaikan ini:

1. Token global menyimpang paling jauh dan menjadi penyebab utama kesan "jelek". Design system Stitch memakai font Poppins untuk semua teks dan Source Code Pro untuk mono, radius 6/10/12/16/20, dan palet hijau `#078443` di atas permukaan `#F5F8F6`. Aplikasi memakai Inter yang bahkan tidak pernah dimuat di `index.html` (tidak ada tautan font sama sekali, sehingga browser jatuh ke font sistem), radius kartu 18px dan token `card` 40px, serta abu teks `#68736D` yang lebih terang dari token design `#536058`. Perbaikan: font Poppins dan Source Code Pro kini dimuat dari Google Fonts, `fontFamily` Tailwind diarahkan ke Poppins, radius diselaraskan (sm 6, lg 16, card 16, xl 20 ditambahkan), warna digeser ke nilai design yang eksak (bg `#F5F8F6`, border `#E4EBE6`, text-muted `#536058`, brand-50/100 `#E7F6ED`, warning `#D97706`, danger `#DC2626`, info `#2563EB`), dan ditambahkan token `surface-low` `#F9FCFA` untuk latar stream dan isian karena design membedakan `surface-container-low` dari `surface-container` yang sebelumnya dilebur menjadi satu `surface-muted`. Shadow kartu disamakan dengan design (`0 3px 14px -3px` sangat tipis), dan tombol primary disamakan (gradasi horizontal `#078443` ke `#056B36` dengan shadow hijau), menggantikan gradasi vertikal buatan sebelumnya.

2. Hero band hilang. Design membuka halaman dengan band hero: gradasi permukaan dengan dekorasi gelombang hijau di kanan, judul display "Agent Room & Multi-Agent Chat", subjudul, dan tombol "Buat Room" gradasi. Halaman daftar room sebelumnya hanya memakai `PageHeader` polos. Perbaikan: halaman `/rooms` kini memakai hero band sesuai design di dalam padding shell aplikasi (adaptasi disengaja: design asli full-bleed terhadap container 1440px, sedangkan shell aplikasi memberi padding halaman, jadi band dibuat sebagai blok beradius di dalam padding itu). Halaman detail sengaja tidak memakai hero tinggi karena tata letaknya terkunci viewport atas keputusan sebelumnya (hanya stream chat yang scroll); sebagai gantinya identitas room dipindahkan ke header panel tengah.

3. Panel kiri (daftar room) gayanya berbeda. Design: item aktif berlatar `primary-container` 70 persen dengan border primary 40 persen dan radius md, judul title-md, meta kecil "N Agent · status" berwarna hijau untuk item aktif, pratinjau pesan terakhir body-sm, dan waktu di kanan atas; pencarian berbentuk pil berlatar container-low. Sebelumnya item aktif hanya cincin tipis di atas latar brand-50 terang, meta tersusun di bawah pratinjau, dan ada baris deskripsi tambahan. Perbaikan mengikuti urutan dan warna design; titik belum-dibaca dipertahankan karena API tidak menyediakan jumlah belum dibaca (badge angka pada design adalah data contoh, tidak dibuat-buat di sini). Kartu pada halaman daftar juga diselaraskan: tumpukan avatar anggota overlapping di kiri (data anggota memang sudah disertakan API daftar room sejak tindak lanjut 12.21), baris judul dengan waktu, meta "N Agent · status", dan pratinjau dua baris.

4. Header panel tengah berbeda total. Design: tumpukan avatar anggota yang saling tumpang (-space-x-2, cincin surface), nama room title-md, subjudul label-sm hijau "N Agent · Online", tombol "Tambah Agent" bergaya container-low beradius sm di kanan, dan tombol ikon pengaturan. Sebelumnya judul 18px extrabold dengan pill status dan subjudul abu "Diperbarui ...". Perbaikan: header kini memakai tumpukan avatar inisial (aplikasi tidak memiliki foto agent; inisial adalah padanan jujurnya), subjudul menunjukkan jumlah agent aktif dan keadaan online bila ada anggota yang hadir atau status room bila tidak, tombol Tambah Agent membuka modal kelola anggota yang sudah ada, dan tombol sliders membuka modal pengaturan yang sudah ada. Baris tab Percakapan/Aktivitas, pencarian, dan tombol Info & Anggota dipertahankan sebagai baris kedua tipis di bawah header karena fitur-fitur itu nyata dan tidak ada di design; pill status di header dihapus karena status sudah tertulis pada subjudul dan rail kanan. Di layar kecil tombol Tambah Agent menjadi ikon saja dengan aria-label tetap.

5. Stream pesan salah latar dan bubble tidak sesuai. Design: stream berlatar container-low sehingga bubble putih menonjol, pesan agent memakai avatar 36px, nama label-lg, chip role beradius sm berlatar permukaan berbatas, waktu tabular, lalu bubble putih radius lg dengan border dan bayangan sangat tipis; pesan pengguna sendiri solid primary dengan radius lg seragam (bukan berekor). Sebelumnya stream berlatar putih sehingga bubble agent berbatas tipis terasa datar, avatar 28px, tanpa chip role, dan bubble pengguna berekor lancip di kanan bawah. Perbaikan: stream (dan panel aktivitas) kini berlatar `surface-low` token baru, avatar 36px, chip role anggota ditambahkan dari `member_role` room yang memang tersedia, bubble agent putih radius lg dengan shadow kartu, bubble pengguna solid `#078443` radius lg seragam dengan shadow hijau, dan chip status/meta di bawah bubble diubah dari pil penuh menjadi radius sm mengikuti bahasa design. Pill indikator tengah pada design (eksekusi tool MCP dan handoff agent) tidak ditiru literal karena backend tidak menerbitkan peristiwa semacam itu sebagai pesan; keadaan orkestrasi tetap ditampilkan sebagai kartu anak di bawah pesan induknya, yang merupakan padanan fungsionalnya. Sorotan mention sudah sesuai sebelum perbaikan (teks tebal hijau tua) dan tidak diubah.

6. Composer urutannya terbalik dari design. Design: baris pertama berisi label "Kirim ke:" dengan select penerima di kiri dan tombol teks "Mention Agent" di kanan; baris kedua berisi tombol paperclip persegi, isian pesan pil berlatar container-low, dan tombol Kirim gradasi dengan ikon kirim. Sebelumnya textarea berada di atas dan toolbar tombol-tombol sekunder (Lampiran, Mention, Template, select mode, Kirim) berada di bawahnya. Perbaikan: urutan kini mengikuti design — baris chip Kirim ke (multi-target dan auto-channel dipertahankan karena keduanya fungsional dan lebih kuat dari select penerima tunggal pada design; chip aktif kini memakai palet container design, bukan hijau solid) dengan tombol teks Mention Agent dan Template (fitur slash template dipertahankan) di kanan, lalu baris paperclip persegi, textarea pil berlatar `surface-low`, select mode eksekusi, dan tombol Kirim gradasi. Semua nama aksesibel lama (Lampiran, Mention Agent, Template, Mode eksekusi, Isi pesan room, Kirim) dipertahankan agar alur keyboard dan E2E tidak berubah. Hint composer tetap tampil di bawah baris kedua. Pada layar 390px baris kedua kini membungkus (flex-wrap): select mode turun ke baris baru setelah tombol Kirim, sehingga textarea tidak terjepit tiga puluhan piksel seperti terlihat pada inspeksi screenshot pertama perbaikan ini.

7. Rail kanan urutannya berbeda dan detailnya lebih kasar. Design: judul "Info Room" title-md, deskripsi body-sm, lalu seksi berlabel huruf besar "ANGGOTA ROOM (N)" dengan baris avatar 28px, nama, dan label role di kanan, diikuti "SHARED RESOURCES" berisi baris berkas. Sebelumnya judul 15px tebal, daftar detail (slug, status, dan seterusnya) muncul sebelum anggota, serta baris anggota menumpuk role dan keadaan berjalan di bawah nama. Perbaikan: urutan kini deskripsi, anggota dengan label huruf besar dan role di kanan (keadaan berjalan dan perlu login ulang tetap tampil sebagai baris kecil di bawah nama karena itu informasi nyata), lalu brief awal (label huruf besar, kotak container-low berbatas), lalu seksi "Detail Room" untuk metadata yang tidak ada padanannya di design. Seksi Shared Resources pada design tidak ditiru dengan daftar berkas baru karena API belum menyediakan daftar berkas room; brief dan skill bersama yang sudah nyata tetap menjadi sumber daya bersama room. Tombol Konteks & Skill, Kelola Anggota, dan Pengaturan Room dipertahankan di dasar rail.

8. Modal Buat Room pada design tidak diadopsi. Design menampilkan dialog minimal berisi nama dan tujuan, tetapi pemilik sebelumnya secara eksplisit meminta wizard tiga langkah (identitas, peserta, ringkasan) untuk pembuatan room produksi, dan wizard itu sudah berfungsi penuh. Menggantinya menjadi modal minimal akan menjadi regresi yang diminta secara terbalik; wizard hanya menerima efek token global pada perbaikan ini.

Verifikasi: build frontend hijau (tsc dan vite). E2E rooms hijau 10/10 pada stack terisolasi; satu-satunya perubahan pada spec adalah assertion label anggota yang ikut berubah nama sesuai design ("Anggota (2)" menjadi "Anggota Room (2)"), diperbaiki sebagai penyesuaian kontrak teks, bukan pengecualian tes. Inspeksi screenshot desktop 1440 dan mobile 390 dilakukan terhadap halaman daftar dan detail: ditemukan dan diperbaiki satu cacat nyata yaitu textarea composer terjepit select mode di 390px. Tidak ada perubahan backend, skema, atau perilaku pada perbaikan visual ini.

### 12.25 Workspace langsung di /rooms, bukan daftar kartu terpisah (2026-12-10)

Koreksi lanjutan pemilik atas screenshot halaman `/rooms` sesudah 12.24: halaman itu masih berupa daftar kartu terpisah sehingga chat baru muncul setelah pindah halaman detail, padahal design screen 05 adalah satu halaman workspace utuh — hero di atas, panel daftar room di kiri, percakapan di tengah, dan info di kanan, dengan satu room langsung terbuka. Keputusan adaptasi pada 12.24 yang mempertahankan dua rute terpisah dengan demikian dibatalkan untuk halaman daftarnya.

Perubahan arsitektur FE-nya terbatas pada routing dan komposisi, tanpa menyentuh backend:

- Rute `/rooms` kini merender `RoomsWorkspace`: hero band yang sama, lalu workspace tiga panel dari `RoomDetail` dalam mode tertanam (`embedded`) dengan room aktif pertama (bukan room arsip bila ada pilihan lain) yang dipilih dari `GET /rooms?per_page=100`. Klik item pada rail kiri mengganti room terpilih di tempat tanpa berubah rute (komponen di-remount per room lewat `key`, sehingga seluruh state chat, orkestrasi, dan draft per room tetap bersih dan draft terakhir per room tetap dipulihkan dari penyimpanan lokal). Bila workspace kosong, tampil kartu ajakan membuat room pertama; bila room aktif diarsipkan dari modal pengaturan, pemilihan otomatis berpindah ke room aktif berikutnya atau ke keadaan kosong.
- Rute `/rooms/:id` tetap merender workspace yang sama secara mandiri, sehingga deep link lama dan alur ikon chat pada agent (yang membuka room milik agent) tidak berubah. Pada mode mandiri tautan "Semua Room" tetap ada dan kini kembali ke workspace di `/rooms`; pada mode tertanam tautan itu disembunyikan karena halaman daftarnya sudah tidak ada.
- Komponen halaman daftar kartu beserta pagination FE-nya dihapus. Helper yang masih dipakai bersama (`MemberPicker`, katalog nama agent, penanda dibaca per room) tetap tinggal di `Rooms.tsx` agar tidak mengganggu wizard dan detail.

Penyesuaian mobile yang menyertainya, diverifikasi dari screenshot 390px: rail kiri memang tersembunyi di bawah breakpoint lg, sehingga pada mode tertanam ditambahkan select "Pilih room" kompak khusus layar kecil di atas panel chat sebagai pengganti pemilih room. Hero diringkas pada layar kecil (paragraf deskripsi disembunyikan di bawah sm dan tombol Buat Room seukuran konten, tidak lagi selebar baris). Panel chat mode tertanam kini mengisi sisa tinggi secara eksak — baris grid dibatasi `minmax(0,1fr)` dan stream pesan boleh menyusut di bawah tinggi minimum lama — sehingga composer beserta tombol Kirim selalu terlihat tanpa scroll halaman; pada inspeksi pertama tombol Kirim masih terdesak di bawah lipatan dan batasan tinggi inilah yang memperbaikinya.

Verifikasi: build frontend hijau. E2E rooms hijau 10/10 tanpa perubahan spec sama sekali — assertion lama yang mengunjungi `/rooms` dan mencari kartu room tetap terpenuhi oleh item rail kiri pada workspace (nama room, hitungan agent, dan pratinjau pesan terakhir semuanya ada di sana), dan assertion pergantian room lewat rail diabadikan pada spec screenshot sementara yang dijalankan saat verifikasi lalu dihapus. Screenshot workspace desktop 1440 (termasuk keadaan sesudah pergantian room lewat rail) dan mobile 390 diinspeksi langsung. Tidak ada perubahan backend, skema, DTO, atau kontrak pagination pada perbaikan ini; muatan daftar room pada rail memang sudah memakai halaman 100 dari API yang sama sebelumnya.

### 12.26 Composer tanpa Kirim ke, proses orkestrasi di background, retry pada pesan gagal, popover mention memakai portal (2026-12-10)

Empat koreksi pemilik atas tampilan chat sesudah 12.24 dan 12.25, dikerjakan dengan analisa terpisah lebih dulu: baris "Kirim ke:" di composer dipertanyakan gunanya karena mention sudah menandai perorangan dan tanpa mention pesan berlaku ke semua anggota; proses orkestrasi berupa kartu per run memenuhi stream chat padahal seharusnya berjalan di background; pesan yang gagal kirim diminta mempunyai tombol retry berikon di samping notifikasi gagal menggantikan chip "Ke N agent"; tombol Buat Room muncul dua kali (hero dan rail kiri); dan pilihan agent saat mention tertutup area chat. Analisa dan bukti untuk tiap butir:

1. Baris Kirim ke memang redundan terhadap model mental pemilik. Pada kode pengiriman lama, `target_agent_ids` dan `auto_channel_role` hanya dikirim bila teks tidak mengandung token mention sama sekali, sehingga chip tidak pernah menambah kemampuan di luar dua cara yang sudah ada: sebut `@slug` di teks untuk agent tertentu, atau tanpa mention untuk broadcast ke semua anggota aktif. Karena itu seluruh permukaan chip dihapus dari FE: state target dan auto-role beserta persistensi lokalnya, fungsi toggle, derivasi grup role, cabang payload pengiriman, cabang hint composer, dan JSX barisnya. Backend tetap mendukung medan tersebut lewat API (tidak ada perubahan kontrak), tetapi UI tidak lagi menawarkannya; kemampuan auto-channel per role (§12.20) dengan demikian tidak lagi dapat dipilih dari composer, sesuai keputusan pemilik pada perubahan ini. Baris pertama composer kini hanya berisi tombol teks Mention Agent dan Template di kanan (tetap berfungsi menyisipkan `@` dan `/` di karet), dan hint pengiriman disederhanakan mengikuti semantik mention/broadcast.

2. Kartu proses per run di dalam bubble pesan dihapus dari stream. Temuan penting analisanya: hasil agent yang berhasil tidak pernah menjadi pesan room di backend — worker hanya menyimpan `result_summary` pada run — sehingga menghapus kartu begitu saja akan menghilangkan seluruh jawaban agent dari percakapan. Penyelesaiannya membedakan jawaban dari proses: pada stream, anak orkestrasi yang berstatus succeeded dan memiliki `result_summary` kini dirender sebagai bubble balasan agent biasa (avatar, nama, chip role anggota, isi), lengkap dengan tombol Teruskan hasil sebagaimana sebelumnya; anak yang queued, running, waiting_approval, cancelled, atau failed tidak digambar sama sekali di stream. Keadaan proses tetap dapat dilihat di tab Aktivitas yang sudah ada dan di modal Orkestrasi, yang pada perubahan ini diperkuat menjadi satu-satunya rumah aksi latarnya: keputusan approval (Setujui/Tolak beserta ringkasan aksi, risiko, dan kedaluwarsa) yang sebelumnya hanya ada pada kartu kini ada di modal, tombol Ulangi untuk run failed, panduan login ulang plus pintasan Reconnect di Multi Account untuk `needs_auth`, dan teks kesalahan manusiawi untuk kode-kode gateway (`provider_unavailable`, `gateway_error`, `unsupported_cvm`, `noise_disabled`, `run_timeout`) menggantikan deretan kode mentah. Agar approval yang menunggu tetap terjangkau tanpa kartu di chat, banner tipis satu baris muncul di atas composer selama ada approval pending ("N approval menunggu keputusan" dengan tombol Tinjau approval yang membuka modal task terkait).

3. Pesan pengguna yang run anaknya gagal kini mempunyai retry di tempat pemilik menunjuk: tombol berikon `RotateCcw` berlabel Ulangi tampil di baris status pesan tepat di samping chip status gagal, menggantikan chip "Ke N agent" selama kegagalan masih ada. Tombol hanya tampil bila pesan adalah pesan pengguna, memiliki `task_id`, orkestrasinya sudah termuat, dan benar ada anak berstatus failed atau cancelled, serta room tidak diarsipkan. Kliknya mengulang seluruh run anak yang gagal atau cancelled sekaligus lewat endpoint `POST /runs/{id}/retry` yang sudah ada (bukan mengirim pesan baru, sehingga lampiran yang sudah terhubung ke pesan asal tidak terduplikasi), melaporkan jumlah run yang berhasil diulangi lewat notice, lalu menyegarkan orkestrasi — hasilnya masuk percakapan sebagai balasan normal bila berhasil. Tombol ini tidak membuka modal apa pun; ia langsung mengulang, dan chip "Ke N agent" kembali tampil bila tidak ada kegagalan.

4. Tombol Buat Room duplikat di rail kiri atas filter pencarian dihapus. Pembuatan room kini hanya dari hero band pada workspace `/rooms` (dan wizard `/rooms/new`); rail kiri langsung membuka dengan kolom pencarian sehingga ruangnya lega ketika daftar room banyak, sesuai permintaan pemilik.

5. Hierarki popover mention dan template dibetulkan. Akar masalahnya dua lapis: popover dahulu hidup di dalam kontainer composer yang merupakan area scroll (`overflow-y-auto` berbatas tinggi), sehingga popover yang membuka ke atas terpotong tepi atas kontainer dan yang membuka ke bawah terpotong tepi bawah; dan z-index lokal `z-30` hanya bersaing di dalam konteks bertumpuk composer, sehingga bagian popover yang meluas ke area stream dapat tertutup kartu pesan. Keduanya bukan soal urutan kecil yang bisa diperbaiki dengan menaikkan angka z. Perbaikannya mengikuti hierarki yang benar untuk menu melayang: popover mention dan template kini dirender lewat portal ke `document.body` dengan posisi `fixed` yang dihitung dari `getBoundingClientRect()` textarea (membuka ke bawah bila muat, membalik ke atas bila tidak, diklem ke tepi viewport, dan dihitung ulang pada scroll semua kontainer serta resize) pada lapisan z-70 di atas modal z-50. Perilaku keyboard, hover, dan pemilihan dengan mouse tidak berubah. Gejala sambungannya juga tercatat: setelah baris Kirim ke dihapus, popover yang membuka ke atas kehilangan ruang di atas textarea sehingga opsi pertama tidak terjangkau klik — portal sekaligus menghilangkan kelas kegagalan itu.

6. Kegagalan `provider_error` pada pengiriman broadcast nyata pemilik ke sepuluh agent produksi dianalisa terpisah dan terbukti eksternal, bukan bug klasifikasi maupun sesi. Bukti dari database dev: kesepuluh run pukul 22:18 gagal dengan detail `provider_unavailable` setelah rangkaian retry sekitar seratus detik; akun Kacung berstatus connected dan sehat pada pemeriksaan 20:44 hari yang sama; dan probe diagnostik gateway satu-tembak (dijalankan lalu dihapus, hanya membaca klasifikasi tanpa mengirim chat) menunjukkan `authCheck` mengembalikan 200 dengan ok=true, tetapi lease VM `standard` mengembalikan 503 dan `hatch_vm` mengembalikan 400 sehingga gateway terklasifikasi retryable dan worker akhirnya menandainya gagal. Riwayat database memperkuat kesimpulan yang sama: seluruh 14 run yang pernah tercatat di database dev gagal (4 berdetail `needs_auth` pada batch sebelumnya, 10 `provider_unavailable` pada batch ini) dan tidak ada satu pun yang berhasil, jadi jalur lease gateway untuk akun ini belum pernah tersambung dari lingkungan ini. Tidak ada perbaikan kode yang diminta oleh bukti ini; tindak lanjutnya berada di sisi akun dan layanan: ulangi run (kini tersedia langsung pada pesan gagalnya) pada saat kapasitas lease VM gateway tersedia, dan periksa ketersediaan hatch VM pada akun Muse web bila kegagalan berlanjut. Perbaikan yang dikerjakan pada perubahan ini untuk sisi tampilan adalah teks kesalahan manusiawi pada modal orkestrasi seperti disebut pada butir 2, menggantikan kode mentah yang tidak dapat ditindaklanjuti pengguna.

Verifikasi: build frontend hijau. E2E rooms hijau 10/10 pada stack terisolasi setelah kontrak UI diperbarui pada spec — bagian chip target diganti pengiriman mention yang sesungguhnya, bagian auto-channel diganti assertion broadcast ke kedua anggota, dan judul tes menyesuaikan nama baru. Sesudah perubahan portal, tiga tes yang paling terdampak popover (alur penuh, mention, slash template) dijalankan lebih dulu dan hijau, lalu suite penuh dijalankan ulang hijau. Screenshot diperiksa langsung: desktop 1440 menunjukkan stream bersih hanya berisi pesan pengguna dan balasan agent, popover mention melayang penuh di atas area chat, dan pesan gagal menampilkan tombol Ulangi berikon di samping chip status tanpa chip "Ke N agent"; mobile 390 menunjukkan composer tanpa baris Kirim ke dengan tombol Kirim tetap terlihat. Tombol retry diverifikasi lewat jalur publik dengan bantuan manipulasi fixture satu run menjadi failed pada database test di dalam spec screenshot sementara (spec tersebut dihapus sesudah verifikasi; screenshotnya disimpan sebagai bukti QA), termasuk klik Ulangi yang mengulang run dan menghasilkan balasan baru. File diagnostik gateway sementara juga dihapus dan tidak masuk commit. Tidak ada perubahan backend, skema, atau kontrak API pada perubahan ini.

### 12.27 Koreksi arah popover: selalu di atas textarea, menempel dan setinggi isinya (2026-12-10)

Koreksi lanjutan pemilik atas perbaikan popover pada 12.26, dalam dua tahap. Tahap pertama pemilik menolak posisi popover yang melayang jauh di atas textarea ketika pilihan yang tersisa hanya satu, karena tingginya dihitung dari estimasi tetap 280px. Perbaikan tahap itu sempat membuka popover ke bawah bila estimasi muat. Tahap kedua pemilik menegaskan arahnya: semua popover mention harus tetap membuka ke atas, bukan ke bawah, karena membuka ke bawah dinilai jelek.

Keadaan akhir yang berlaku sekarang: cabang pembuka ke bawah dihapus sepenuhnya. Popover mention dan template selalu terbuka di atas textarea dengan jangkar tepi bawah (`bottom`) tepat 8px di atas tepi atas textarea, sehingga popover menempel ke textarea dan tumbuh ke atas mengikuti tinggi isi sebenarnya — satu pilihan berarti satu baris rapat di atas textarea, banyak pilihan berarti popover yang lebih tinggi dengan batas `max-height` kelasnya (256px untuk mention, 288px untuk template) dan ruang yang tersedia di atas textarea. Posisi masih dihitung dari `getBoundingClientRect()` textarea pada portal body yang sama seperti 12.26, dan dihitung ulang pada scroll serta resize; tidak ada estimasi tinggi yang tersisa karena jangkar bawah membuat tinggi akhir selalu berasal dari isi. Mekanika pemilihan, keyboard, dan penutupan popover tidak berubah dari 12.26.

Verifikasi: build frontend hijau. Spec screenshot sementara (dihapus sesudah verifikasi, screenshotnya disimpan sebagai bukti QA) mengukur kotak batas popover terhadap textarea untuk tiga keadaan — mention semua kandidat, mention terfilter satu kandidat, dan template slash — dan memastikan tepi bawah popover tidak melewati tepi atas textarea dengan celah maksimal 16px, serta tinggi satu pilihan di bawah 110px; ketiga screenshot diinspeksi langsung. E2E rooms hijau 10/10 pada stack terisolasi sesudah perubahan arah ini. Tidak ada perubahan backend, skema, atau kontrak API.

### 12.28 Hero band Agent dan Multi Account mengikuti Agent Room; label tombol akun dipersingkat (2026-12-10)

Atas permintaan pemilik yang menilai header card pada Agent Room bagus, pola hero yang sama dipasang pada dua menu lain. Komponennya diekstrak menjadi `HeroBand` bersama di `components/ui.tsx` (gradasi permukaan dengan dekorasi gelombang yang sama persis dengan hero workspace room, judul display, deskripsi yang sembunyi di bawah breakpoint sm, dan aksi di kanan), lalu dipakai oleh halaman Agent dan halaman Multi Account menggantikan `PageHeader` polos yang sebelumnya dipakai keduanya. Judul dan deskripsi masing-masing halaman tidak berubah; aksi pada halaman Agent tetap tombol Buat Agent. Pada Multi Account label tombolnya dipersingkat dari "Tambah Akun Muse" menjadi "Tambah Akun" sesuai permintaan pemilik; perilaku tombolnya tidak berubah. Hero workspace room pada `/rooms` tidak ikut diganti ke komponen bersama pada perubahan ini karena sudah memakai markup yang identik dan terverifikasi, sehingga risiko regresi pada layout viewport-locked-nya dihindari.

Verifikasi: build frontend hijau. Screenshot desktop 1440 dan mobile 390 untuk kedua halaman diinspeksi langsung dari spec screenshot sementara (dihapus sesudah verifikasi, screenshotnya disimpan sebagai bukti QA): hero band tampil dengan dekorasi gelombang, tombol gradasi di kanan, dan pada mobile deskripsi sembunyi dengan tombol seukuran konten. Selector E2E pada `accounts.spec.ts` dan `m1.spec.ts` diperbarui ke nama tombol baru. Catatan jujur mengenai dua berkas spec tersebut: keduanya sudah gagal sebelum perubahan ini pada langkah pengisian field `#acc-label` di modal tambah akun, field yang memang sudah tidak ada di `Accounts.tsx` sejak form modal menjadi cookie-only (terverifikasi tidak ada pada HEAD sebelum perubahan ini), sehingga kegagalannya adalah keusangan spec yang sudah ada sebelumnya dan bukan akibat hero atau penggantian label — klik tombol barunya sendiri berhasil sampai ke langkah pengisian itu. Perbaikan rantai akun pada kedua spec tersebut berada di luar cakupan perubahan header ini dan dibiarkan untuk pekerjaan tersendiri, terutama karena `accounts.spec.ts` saat ini adalah berkas WIP yang belum ter-commit. Tidak ada perubahan backend, skema, atau kontrak API.

### 12.29 Audit dan penyelarasan header Dashboard dengan halaman lain (2026-12-10)

Pemilik menilai halaman Dashboard terlalu ke bawah dan tidak sejajar dibanding halaman lain, lalu meminta analisa dan audit terhadap pola page lain. Hasil auditnya: Dashboard adalah satu-satunya halaman utama yang tidak memakai pola header yang sama. Halaman Agent, Multi Account, dan Agent Room membuka konten dengan hero card `HeroBand` yang tepinya tepat mengikuti padding konten shell. Dashboard sebaliknya memakai hero transparan tanpa card: grid dengan padding atas `pt-4` ditambah `pt-2` pada kolom judul, judul selamat datang 34px yang membungkus dua baris, dan maskot 176px di kolom kanan yang menentukan tinggi baris hero. Pengukuran browser pada viewport 1440 sebelum perbaikan: judul halaman Agent berada pada y=105 setinggi 30px (satu baris), sedangkan judul Dashboard pada y=108 setinggi 85px (dua baris 34px) dengan blok hero yang jauh lebih tinggi sebelum kartu KPI pertama, sehingga seluruh isi Dashboard terasa turun dan tidak sejajar dengan ritme halaman lain.

Perbaikannya menyamakan Dashboard dengan pola halaman lain tanpa mengubah isinya: blok hero transparan diganti `HeroBand` bersama yang sama, dengan teks judul dan deskripsi yang sama persis, sedangkan maskot dipertahankan sebagai aksi di sisi kanan card dalam ukuran 80px dan tetap tersembunyi di bawah breakpoint lg. Satu temuan lanjutan muncul saat verifikasi pengukuran: dengan perataan tengah vertikal pada baris hero, tinggi maskot membuat blok judul Dashboard turun tambahan 18px dibanding halaman lain yang aksinya hanya tombol. Karena itu perataan baris hero pada `HeroBand` dan pada hero workspace room diubah dari tengah menjadi ke atas (`items-start`), sehingga posisi judul tidak lagi bergantung pada tinggi aksi apa pun di kanannya; tombol pada halaman lain kini sejajar atas dengan baris judul, yang merupakan pola header yang konsisten di semua halaman.

Verifikasi: build frontend hijau. Spec pengukuran sementara (dihapus sesudah verifikasi; screenshot sebelum dan sesudah disimpan sebagai bukti QA) membandingkan posisi judul Dashboard dan Agent pada viewport 1440: sebelum perbaikan Dashboard pada y=108 setinggi 85px melawan Agent pada y=105 setinggi 30px, sesudah perbaikan keduanya tepat sama pada y=105 setinggi 30px, dan assertion selisih maksimal 4px lulus dengan selisih nol. Screenshot sesudah perbaikan diinspeksi langsung. E2E rooms hijau 10/10 sesudah perubahan perataan hero ini. Kegagalan lama `accounts.spec.ts` dan `m1.spec.ts` pada field `#acc-label` yang dicatat pada 12.28 tidak berubah dan tidak terkait dengan perubahan ini. Selama persiapan commit selektif atas berkas Dashboard yang membawa WIP lama, satu hunk WIP lama satu baris di sekitar `useEffect` awal komponen (sekitar baris 106) tidak berhasil dipertahankan: salinan cadangan penahan gagal ditulis karena sandbox, dan pemeriksaan histori editor lokal tidak menemukan snapshot untuk berkas ini karena berkas tersebut semula diedit lewat tool agent, sehingga baris itu hilang dari working tree dan tidak dapat direkonstruksi dengan jujur. Hunk WIP lain pada kartu Agent Room di berkas yang sama (navigasi "Lihat Semua" ke `/rooms` beserta teksnya) terekam persis pada diff yang tertangkap sebelum pemulihan dan direkonstruksi apa adanya, tetap dalam keadaan belum ter-commit; commit perubahan hero ini dengan sengaja hanya memuat hunk hero agar WIP lama tidak ikut tersapu. Tidak ada perubahan backend, skema, data, atau kontrak API.

### 12.30 Penghapusan halaman Conversations lama (2026-12-10)

Atas permintaan pemilik yang menunjuk URL `http://localhost:5173/conversations` masih membuka halaman lama, halaman Conversations versi awal dihapus sepenuhnya dari frontend. Yang dihapus: berkas `pages/Conversations.tsx` (289 baris), rute `/conversations` beserta importnya di `App.tsx`, dan entri basi `/conversations` pada peta `ComingSoon`. Menu sidebar Agent Room yang pada HEAD masih menunjuk `/conversations` kini menunjuk `/rooms`, dan dua tautan pada Dashboard diperbaiki ke tujuan yang masih hidup: tombol chat pada kartu agent mengikuti pola halaman Agent dan Agent Detail, yaitu membuka room milik agent tersebut lewat `resolveAgentRoomId` dengan fallback `/rooms`; tombol "Lihat Semua" pada kartu Agent Room kini menunjuk `/rooms`. URL lama `/conversations` sekarang jatuh ke rute catch-all yang sudah ada dan dialihkan ke Dashboard. Perubahan ini sengaja di-commit secara selektif per hunk untuk `AppShell.tsx` dan `Dashboard.tsx` karena kedua berkas membawa WIP lama yang belum ter-commit: hanya hunk navigasi dan tautan yang termasuk penghapusan ini yang masuk commit, sedangkan hunk WIP lain pada kedua berkas tetap berada di working tree dalam keadaan belum ter-commit seperti semula.

Verifikasi: pencarian `Conversations` dan `/conversations` pada `apps/web/src` dan `apps/web/e2e` kembali nol hasil; build frontend hijau; modul `App.tsx` yang disajikan dev server pada port 5173 terkonfirmasi tidak lagi memuat rute tersebut; dan E2E rooms hijau 10/10 pada stack terisolasi sesudah penghapusan. Tidak ada perubahan backend, skema, data, atau kontrak API; halaman Conversations lama sendiri sejak awal membaca API room yang sama dengan workspace saat ini.
