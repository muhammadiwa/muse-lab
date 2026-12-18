# Plan Implementasi Adopsi REA 1–4

Status: **M8-A dan M8-B SELESAI** (18 Desember 2026, instruksi pemilik
"Mulai A dan B dulu aja"); **M8-C SELESAI** (19 Desember 2026);
**M8-D belum diimplementasikan**.
M8-A: migrasi 0035, FTS messages/task_runs/tasks/workflow steps, ⌘K nyata
+ deep-link, ekspor Markdown room/task/workflow + redaksi + audit.
M8-B: migrasi 0036, health-check berkala ringan/penuh + cooldown,
selector hormat cooldown, failover tengah run hanya sebelum teks
ter-emit (ADR-010). Bukti: go vet bersih, go test ./... lulus,
lint 0 error, build lulus, e2e `m8-search-health.spec.ts` 3/3,
migrasi terverifikasi di DB kosong (36 migrasi). Batas jujur: jawaban
agent terindeks dari `result_summary` maks 20.000 karakter; marker
failure-injection mock hanya local/test. Status nyata tetap di
`docs/PROJECT_CONTEXT.md`.
M8-C: `egress_policy` hidup (tanpa migrasi baru), kredensial proxy di
vault, ctx provider membawa akun+egress (fondasi M8-D), HTTP per akun
+ WebSocket Noise kedua kandidat + approval sentinel + health-check +
profile-fetch tertutup egress akun, fail-closed invarian
(`proxy_unavailable` = degraded+cooldown/failover, tidak pernah
reconnect/direct), `HTTP_PROXY` env tidak lagi berlaku untuk trafik
akun, tombol Uji Egress melaporkan IP keluar nyata (echo ipify,
override `EGRESS_TEST_URL`), UI tab Egress + badge desktop/mobile,
backup metadata egress tanpa kredensial. Bukti: go vet bersih,
go test ./... dengan TEST_DATABASE_URL lulus, lint 0 error, build
lulus, e2e `m8-egress.spec.ts` + regresi m8-search-health/accounts
lulus, uji egress nyata lewat proxy lokal ber-auth di VM (IP keluar
publik terdeteksi, latensi terukur), screenshot 70–72. Batas jujur:
tanpa sing-box/WireGuard/pool; akun direct di lingkungan yang hanya
punya internet lewat env proxy (VM dev ini) akan gagal uji egress
direct secara jujur karena env proxy sengaja tidak dipakai.

Empat fitur, dari audit adopsi REA (`audit-adopsi-rea-2026-12-18.md` di
folder riset):

1. Isolasi profil browser + login manusia (menggantikan tempel cookie
   sebagai jalur utama; jalur cookie/gateway lama menjadi eksperimental
   di belakang flag).
2. Proxy/egress per akun, fail-closed.
3. Health-check akun berkala + cooldown/failover tengah run.
4. Pencarian isi percakapan + ekspor percakapan.

Keputusan yang mengikat plan ini: single account, single user (RBAC tidak
dibangun); tidak ada label "Segera"/stub/mock yang menyamar sebagai fitur;
semua slice vertikal dan terverifikasi sebelum dinyatakan selesai.

---

## 0. Keadaan kode saat plan ditulis (fakta, bukan asumsi)

Plan ini menempel ke arsitektur nyata muse-lab @ `10be0ba`: Go modular
monolith (domain → ports → application → adapters → transport/http),
PostgreSQL (migrasi terakhir `0034`, berikutnya `0035`), worker in-process,
React + mobile bottom-nav. Seam dan jebakan yang sudah diverifikasi di kode:

**Akun/provider.** Login hari ini = tempel cookie (`Accounts.tsx` →
`POST /accounts/connect` → `AccountUseCase.Connect` memvalidasi via
provider, mengenkripsi credential ke vault AES-256-GCM envelope, lalu
health-check menentukan status). Boundary adapter sudah bersih:
`ports.ProviderAdapter` (`Connect/HealthCheck/Execute/Cancel/Disconnect`),
registry per `provider_key` dirakit di `services/api/main.go`; adapter
kedua (mock) sudah terbukti masuk tanpa rebuild. Eksekusi bukan lewat
browser: cookie → gateway creds → Noise-over-WebSocket. Jebakan kontrak:
`ExecuteRequest` **tidak membawa account ID** (adapter hanya menerima
string credential lewat ctx `ports.WithProviderCredential`, tepat 3
call-site injeksi), dan `Connect(credential string)` sinkron tidak muat
untuk login manusia interaktif. Go deps sangat ramping (chi, uuid, pgx,
x/crypto); belum ada Chromium/Playwright di sisi Go.

**Egress.** `muse_accounts.egress_policy jsonb` (migrasi 0008) adalah kolom
mati: tidak ada di domain/repo/DTO/UI. Desain awalnya metadata routing sah
(`pinned/fail_closed/allowed_countries/expected_asn/note`, ADR-007 "bukan
evasion"). Egress yang hidup hari ini hanya milik MCP
(`tool_gateway.go` + `mcpclient.pinnedTransport`: allowlist, blokir
private/metadata, pin IP anti DNS-rebinding, fail-closed) — polanya bisa
ditiru, tapi tidak menyentuh trafik provider. HTTP client provider adalah
satu client global tanpa Transport eksplisit, artinya `HTTP_PROXY` env
saat ini diam-diam berlaku untuk semua akun. WebSocket Noise
(`wsclient.go:dialWS`) eksplisit tidak mendukung proxy, dan
`connectNoise` punya kandidat fallback kedua yang juga harus tertutup
proxy. Cache gateway-creds dikunci hash cookie saja.

**Routing/health.** Satu-satunya selector akun adalah
`agent_usecase.go:ResolveBinding` (strategi `manual` | `quota_priority`
dari settings workspace); akun dipilih saat run di-claim worker, dan
room/task/workflow semuanya bermuara ke `task_runs` + worker yang sama —
satu seam menutup ketiganya. Kontradiksi yang harus dirapikan: gate worker
menuntut status persis `connected`, sedangkan `quota_priority` menganggap
`degraded` usable; `degraded` sendiri tidak pernah diset kode mana pun.
Sekali akun terpilih gagal, tidak ada percobaan akun berikutnya; retry
transient selalu akun yang sama (komentar `retry_policy.go` eksplisit
"without any account or IP rotation" — failover menyupersede stance itu
secara sadar, dicatat di ADR). Health-check hanya manual dan mahal
(auth-check + kuota RSC + profil); belum ada ticker akun.

**Percakapan.** Jebakan terpenting: **balasan agent bukan baris
`messages`**. Teks jawaban hidup di `task_runs.result_summary` (dipotong
20.000 rune); UI merekonstruksi percakapan dari `messages.metadata.task_id`
→ orchestration. Pencarian/ekspor yang hanya menyentuh `messages.content`
akan melewatkan seluruh jawaban agent. Full-text yang ada hanya knowledge
(kolom `search tsvector` generated + GIN + `BuildTSQuery`, migrasi 0032) —
polanya siap ditiru persis. Ekspor markdown percakapan belum ada sama
sekali; unduhan file yang ada hanya backup DR dan lampiran room. Search
global ⌘K hari ini kosmetik (tanpa handler, hanya navigasi ke
`/agents?q=` atau `/accounts?q=`; room tidak pernah dicari).

---

## 1. Urutan pengerjaan keseluruhan (rekomendasi)

| Fase | Fitur | Alasan urutan |
|---|---|---|
| M8-A | 4. Pencarian + ekspor percakapan | Paling murah, nol dependensi, nilai langsung terasa; mengunci pola tsvector + deep-link yang dipakai UI lain. |
| M8-B | 3. Health-check + cooldown/failover | Fondasi keandalan untuk dua fitur berikutnya; murni di atas jalur cookie yang ada, tanpa dependensi eksternal. |
| M8-C | 2. Proxy/egress per akun | Butuh perluasan ctx provider (account ID + egress) yang juga dibutuhkan profil browser; berlaku untuk jalur cookie hari ini, jadi nilainya tidak menunggu fitur 1. |
| M8-D | 1. Profil browser + login manusia | Terbesar dan satu-satunya yang butuh keputusan host dari pemilik; mewarisi egress (M8-C) dan health-check (M8-B) yang sudah jadi, bukan membangunnya ulang di dalam browser. |

Dependensi: 1 bergantung pada 2 (profil harus lahir dengan egress-nya,
bukan ditambal) dan 3 (health-check sesi profil memakai ticker dan state
machine yang sama). 2 dan 3 saling bebas. 4 bebas dari semuanya.
Push + CI hijau dan uji deploy nyata tetap di depan antrean sesuai
konsensus party 18 Des; plan ini tidak mengubah urutan itu.

Estimasi usaha relatif (bukan janji waktu): 4 = S–M, 3 = M, 2 = M–L,
1 = XL. Rincian per slice di bawah memakai skala yang sama.

---

## 2. Fitur 4 — Pencarian isi percakapan + ekspor percakapan (M8-A)

### Tujuan
Menemukan kembali isi percakapan (pesan pengguna **dan** jawaban agent)
lintas room/task/workflow, dan mengekspor satu percakapan sebagai berkas
Markdown yang bisa dibaca di luar aplikasi.

### Desain
- **Indeks**: migrasi `0035_conversation_search.sql` meniru pola knowledge
  persis: kolom generated `search tsvector` + indeks GIN pada
  `messages(content)`, `task_runs(result_summary)`, dan
  `tasks(title || description || input->>'prompt')`. Generated column
  otomatis mengikuti update `result_summary` saat run terminal. Sengaja
  **tidak** mengindeks `run_events` token (duplikat `result_summary`) dan
  `workflow_run_steps` yang punya `task_run_id` (duplikat); step non-agent
  (`task_run_id IS NULL`, hasil node MCP/condition) disertakan agar hasil
  workflow ikut tercari.
- **Query**: pakai ulang `BuildTSQuery` + `ts_rank_cd`, skor dinormalisasi
  seperti knowledge. Snippet memakai `ts_headline` (keputusan baru,
  pertama kali dipakai di repo) dengan batas panjang dan escape HTML —
  snippet adalah teks pengguna, tidak boleh menjadi vektor XSS di UI.
- **API**: `GET /api/v1/search?q=&type=message|task|run|workflow&room_id=&cursor=`
  ter-scope workspace, hasil berisi tipe, id, room/task/workflow induk,
  snippet, skor, waktu, dan deep-link. Port baru
  `ports/search_repository.go`; usecase `application/search_usecase.go`.
- **Ekspor**: `GET /rooms/{roomId}/export?format=md`,
  `GET /tasks/{taskId}/export?format=md`,
  `GET /workflow-runs/{runId}/export?format=md`. Renderer markdown di
  `application/` menyusun timeline: pesan pengguna, jawaban agent dari
  `metadata.task_id` → `result_summary` per agent, relay A2A, status
  gagal/approval, lampiran cukup nama+ukuran (byte tetap lewat endpoint
  file yang ada; zip di luar scope). Baris berbau secret disaring memakai
  pola `sanitizeResultText` yang sudah ada. Setiap ekspor menulis audit
  event (`conversation.exported`) seperti backup.
- **UI desktop+mobile**: ⌘K menjadi nyata (handler Cmd/Ctrl+K + panel
  hasil berkelompok per tipe, keyboard navigation), placeholder diperbaiki
  agar tidak menjanjikan yang tidak dicari. Hasil room membuka
  `/rooms/{id}?message={id}` dengan timeline dimuat di sekitar pesan itu
  (anchor baru); hasil task butuh rute/param detail task (belum ada —
  dibuat minimal sebagai deep-link ke modal detail yang ada). Tombol
  ekspor di header room desktop + sheet info mobile, unduh via
  `api.getBlob` pola backup. Halaman/panel baru masuk `NAV_SECTIONS` +
  `MOBILE_MORE` dan wajib lolos e2e responsif 390/768.

### Slice + exit criteria
1. **Indeks + API search** (S): migrasi 0035 terverifikasi di DB kosong;
   test integrasi membuktikan jawaban agent (`result_summary`) ditemukan,
   isolasi workspace, snippet tidak mengandung HTML mentah.
2. **UI ⌘K + deep-link** (S–M): e2e mencari frasa dari jawaban agent,
   klik hasil mendarat di pesan/task yang benar, desktop + 390px.
3. **Ekspor Markdown** (S): test renderer (urutan, relay, gagal, lampiran,
   redaksi), e2e unduh room berisi jawaban agent; audit event tercatat.

### Risiko
`result_summary` terpotong 20.000 rune — pencarian/ekspor mewarisi batas
itu dan UI menyatakannya apa adanya, bukan berpura-pura utuh. Indeks GIN
pada tabel yang tumbuh: pantau ukuran; retensi percakapan adalah keputusan
terpisah di luar plan ini.

---

## 3. Fitur 3 — Health-check berkala + cooldown/failover (M8-B)

### Tujuan
Sesi mati dan kuota habis ketahuan sebelum run gagal; run yang akunnya
gagal di tengah jalan berpindah ke akun sehat bila aman, bukan gagal
sia-sia.

### Desain
- **Ticker akun** di `main.go` meniru reconciler workflow/backup terjadwal:
  sweep akun `connected|degraded|reconnect_required` berdasarkan
  `health_checked_at` + kolom baru di migrasi `0036_account_health.sql`
  (`next_check_at`, `cooldown_until`, `consecutive_failures`,
  `last_health_error`). Stagger + jitter, cap konkurensi sendiri (limiter
  Noise hari ini tidak menaungi health-check), restart-safe karena state
  di Postgres. Perlu query list akun lintas-workspace (hari ini hanya
  per-workspace).
- **Dua mode cek**: ringan (auth-check saja, berkala sering) vs penuh
  (kuota + profil, berkala jarang / saat dibutuhkan routing). Health-check
  penuh hari ini mahal (discovery RSC bisa memindai ratusan chunk);
  menjalankannya tiap beberapa menit per akun adalah pemborosan dan
  undangan rate-limit provider. Interval adalah knob settings workspace
  (pola jsonb + typed view yang sudah ada), dengan default konservatif.
- **`degraded` diberi makna** (hari ini tidak pernah diset): gagal
  transient pertama → `degraded` + cooldown pendek; gagal auth
  (401/403/sesi mati) → `reconnect_required` + notifikasi yang sudah ada
  (`NotifyAccountAttention` kini juga dari jalur berkala, dengan dedupe
  agar tidak spam); sukses → `connected`, counter reset. Transisi tetap
  lewat state machine `domain/accounts.go:CanTransition`.
- **Selector menghormati cooldown**: `ResolveBinding` mendapat varian
  dengan exclusion set; akun dalam cooldown dilewati selama ada alternatif;
  gate worker dan definisi "usable" dirapikan menjadi satu definisi
  (mengakhiri kontradiksi `degraded`). Kelima call-site resolver
  (worker, TestAgent, auto-channel room, sentinel approval, workflow via
  task) memakai definisi yang sama; sentinel approval memakai akun run
  yang sebenarnya, bukan resolve ulang yang bisa berbeda.
- **Failover tengah run**: di loop eksekusi worker, outcome
  permanen-auth / kuota habis / transient habis → re-resolve akun lain
  (exclusion = akun yang sudah dicoba), tukar credential, lanjutkan.
  **Batasan keras**: hanya bila belum ada teks ter-emit ke pengguna
  (`streamOutcome.sawText` yang sudah ada); sesudah teks keluar, run
  gagal jujur seperti sekarang — tidak ada jawaban dobel/terpotong yang
  disambung diam-diam. Thread binding room terkunci per
  `(room, agent, account)` sehingga lane akun baru bersih. Setiap
  pergantian akun dicatat di `run_events` + audit + terlihat di UI run.
  Ini menyupersede stance "without any account or IP rotation" di
  `retry_policy.go`; supersesi dicatat sebagai ADR baru, bukan diam-diam.
- **UI**: halaman Accounts menampilkan status health, cek terakhir,
  cooldown tersisa, tombol cek sekarang (sudah ada) yang kini juga
  membersihkan cooldown bila sukses; badge akun bermasalah di dashboard
  memakai data yang sama. Mobile mengikuti pola kartu yang ada.

### Slice + exit criteria
1. **Ticker + state machine degraded/cooldown** (M): test integrasi
   transisi status dari hasil cek ringan/penuh, dedupe notifikasi,
   restart tidak menggandakan sweep.
2. **Selector + gate satu definisi** (S): test `ResolveBinding` exclusion
   + cooldown di kedua strategi; sentinel memakai akun run.
3. **Failover tengah run** (M): test run berpindah akun pada auth-gagal
   sebelum teks keluar; test run **tidak** berpindah sesudah teks keluar;
   run_events mencatat pergantian; kuota habis (`percent_used>=100`)
   ikut failover, bukan hanya gagal.

### Risiko
Health-check berkala menambah trafik ke provider — interval konservatif,
jitter, dan cap konkurensi adalah mitigasi wajib, bukan opsional.
Failover yang terlalu agresif bisa menghabiskan kuota akun cadangan untuk
prompt yang memang gagal; batas percobaan akun per run (default: total 2
akun) adalah knob settings.

---

## 4. Fitur 2 — Proxy/egress per akun, fail-closed (M8-C)

### Tujuan
Setiap akun Muse bisa keluar lewat jalur jaringan sendiri (HTTP CONNECT
atau SOCKS5) secara fail-closed: proxy gagal = error eksplisit, tidak
pernah diam-diam direct. Ini egress sah per akun (IP/region berbeda),
bukan pool evasion: tanpa sing-box, tanpa WireGuard, tanpa relay dua
tingkat — itu tetap tidak diadopsi.

### Desain
- **Data**: hidupkan `muse_accounts.egress_policy` yang sudah ada
  (domain + repo + DTO + UI), kunci di-allowlist meniru
  `sanitizeEgressPolicy` MCP: `{mode: direct|proxy, scheme: http|socks5,
  host, port, secret_ref_id, pinned, fail_closed, expected_country,
  expected_asn, note}`. URL proxy berpassword adalah secret: username/
  password disimpan di vault lewat `secret_ref_id` pola MCP, policy hanya
  menyimpan referensi + metadata. `fail_closed` tidak bisa dimatikan untuk
  mode proxy — bukan knob, melainkan invarian.
- **Injeksi**: ctx provider diperluas di samping `WithProviderCredential`
  membawa account ID + egress ter-resolve (ini juga fondasi fitur 1).
  Adapter memilih `*http.Client` per akun dari cache dengan Transport
  ter-clone dan `Proxy` eksplisit (proxy terkonfigurasi atau `nil` —
  tidak pernah jatuh ke `HTTP_PROXY` env; perilaku env diam-diam hari ini
  diakhiri dan dicatat di changelog config).
- **Semua jalur keluar tertutup**, tanpa kecuali: HTTP muse.ai
  (auth-check, gateway creds, kuota, profil), WebSocket Noise
  (`dialWS` mendapat dialer SOCKS5/CONNECT — ditulis sendiri atau tambah
  `golang.org/x/net/proxy`, keputusan di slice pertama), kandidat
  fallback `connectNoise` (proxy berlaku di kedua kandidat, atau fallback
  dimatikan saat proxy terkonfigurasi), dan `DecideMuseApproval`.
  DNS untuk target di-resolve di sisi proxy (SOCKS5 remote DNS / CONNECT
  hostname), bukan lokal, agar tidak bocor dan tidak salah region.
- **Cache ikut identitas egress**: kunci cache gateway-creds dan limiter
  konkurensi memasukkan account ID + fingerprint egress; mengganti proxy
  menginvalidasi creds lama. Health-check (M8-B) berjalan lewat egress
  akun yang sama — cek yang lolos direct tapi gagal lewat proxy adalah
  kebohongan status.
- **UI**: form egress di detail akun (desktop + kartu mobile): mode,
  skema, host/port, kredensial (write-only, masked hint seperti secret
  lain), tombol "Uji egress" yang benar-benar menembak lewat proxy dan
  melaporkan IP keluar + latensi atau error jujur, badge egress di daftar
  akun. Mengganti/menghapus proxy menulis audit.

### Slice + exit criteria
1. **Policy + vault + sanitasi** (S): migrasi tidak perlu (kolom ada);
   test sanitasi kunci, secret tidak pernah kembali ke UI/log.
2. **HTTP per akun fail-closed** (M): test dengan proxy lokal palsu —
   trafik auth/kuota lewat proxy; proxy mati = error, nol koneksi direct
   (dibuktikan dengan listener penangkap); env proxy tidak berpengaruh.
3. **WebSocket lewat proxy** (M): test dial SOCKS5 + CONNECT ke server
   lokal; fallback gateway tidak bocor direct; approval sentinel ikut
   jalur yang sama.
4. **UI + uji egress** (S): e2e atur proxy → uji → badge; mobile 390px.

### Risiko
Proxy adalah titik gagal baru: status akun harus membedakan "sesi mati"
dari "proxy mati" (error terklasifikasi, cooldown M8-B tidak menghukum
akun karena proxy-nya). Kredensial proxy yang bocor = jalur akun bocor;
vault + audit + masked hint adalah mitigasi yang sama seperti secret lain.

---

## 5. Fitur 1 — Profil browser + login manusia (M8-D)

### Tujuan
Akun Muse ditambah dengan login manusia di profil Chromium persisten
terisolasi per akun — sistem tidak pernah melihat kata sandi — menggantikan
tempel cookie sebagai jalur utama. Jalur cookie/gateway lama menjadi
eksperimental di belakang flag (`MUSE_COOKIE_CONNECT=1` untuk
menampilkannya; akun cookie lama tetap jalan selama masa transisi).

### Keputusan desain kunci (diputuskan di plan ini)
**Profil hanya untuk login + panen/refresh cookie; eksekusi tetap jalur
Noise yang ada.** Alasannya dari kode: eksekusi Noise membawa tool
sentinel, approval, streaming, dan limiter yang sudah teruji; eksekusi
full-browser menggantikannya berarti membangun ulang semuanya di atas
injeksi DOM yang rapuh. Seam-nya sudah ada: materialisasi credential di
satu tempat (`credentialForAccount`) — akun profil memanen cookie dari
profilnya, mengenkripsinya ke vault seperti hari ini (`secret_ref_id`
dipertahankan), dan seluruh downstream (room/task/workflow/MCP/approval)
tidak berubah. Eksekusi full-browser adalah fase opsional terpisah di
masa depan, bukan bagian plan ini, dan hanya bila jalur Noise mati.

Konsekuensi jujur yang dinyatakan ke pemilik: selama eksekusi tetap
Noise, profil browser menghilangkan tempel cookie dan memberi login
manusia + refresh sesi otomatis, tetapi tidak mengubah sifat protokol
internal yang bisa berubah sewaktu-waktu.

### Desain
- **Adapter baru** `internal/adapters/providers/musebrowser/` dengan
  `provider_key` sendiri (`muse_browser`), didaftarkan di `main.go`
  hanya bila fitur diaktifkan config. Binding/agent/room/workflow tidak
  berubah; diskriminatornya kolom `provider_key` yang sudah ada.
- **Flow login interaktif** (kontrak `Connect` sinkron tidak muat):
  state `pending_auth` dipakai sungguhan. API:
  `POST /accounts/browser/start` (buat profil kosong terisolasi, buka
  Chromium headed di Xvfb, mulai sesi screencast),
  `GET /accounts/browser/{id}/stream` (frame CDP screencast lewat
  WebSocket terautentikasi + tiket seperti WS yang ada),
  `POST /accounts/browser/{id}/input` (klik/ketik diteruskan ke halaman),
  `POST /accounts/browser/{id}/complete` (deteksi login berhasil: halaman
  muse.ai termuat + identitas terbaca; panen cookie → vault; tutup
  browser; health-check menentukan `connected`). Timeout sesi login,
  satu sesi login aktif per akun, audit start/complete/gagal. Navigasi
  dibatasi allowlist host login (muse.ai + IdP SSO yang teramati);
  di luar itu diblokir — screencast bukan browser umum.
- **Penyimpanan profil**: direktori per akun di volume persisten
  (`BROWSER_PROFILE_DIR`), **tersegel saat idle**: arsip profil
  dienkripsi Argon2id + AES-256-GCM (pola backup) dengan kunci turunan
  master key vault; saat aktif dibuka ke tmpfs/direktori runtime
  berizin ketat, disegel ulang + di-wipe saat selesai. Profil adalah
  kunci akun: tidak pernah masuk backup DR (seperti secret vault),
  `Disconnect`/hapus akun = wipe profil + revoke secret (seam
  `provider.Disconnect` sudah ada). Disk: ratusan MB per profil —
  kuota disk + peringatan di UI.
- **Pool**: maks 2–3 Chromium aktif bersamaan (config
  `BROWSER_POOL_SIZE`, default 2), antrean untuk sisanya, RAM
  ~150–400 MB per sesi aktif. Login manusia dan refresh sesi berbagi
  pool yang sama; eksekusi run tidak memakai pool (tetap Noise).
- **Refresh sesi**: health-check M8-B yang mendeteksi sesi mati pada akun
  profil memicu refresh otomatis terbatas: buka profil headless, bila
  sesi masih hidup panen cookie baru; bila ditantang verifikasi/logout,
  status `reconnect_required` + notifikasi "login ulang" yang membuka
  flow screencast lagi. Sistem tidak pernah mencoba login sendiri.
- **Egress**: profil lahir dengan egress akunnya (M8-C): Chromium
  diluncurkan dengan `--proxy-server` sesuai policy, fail-closed —
  proxy mati = browser tidak membuka halaman login sama sekali, bukan
  direct. Panen cookie dan health-check lewat jalur yang sama.
- **Config fail-fast**: fitur aktif mewajibkan binary Chromium +
  `BROWSER_PROFILE_DIR` yang bisa ditulis; tidak ada = menolak start
  dengan pesan jelas (pola M7), bukan gagal diam-diam saat login pertama.
  Compose produksi mendapat service/volume profil + dependensi Chromium;
  batas verifikasi Docker nyata dinyatakan seperti M7.
- **UI**: tombol "Tambah akun (login browser)" menjadi jalur utama di
  Accounts; modal/halaman screencast dengan indikator status, tombol
  selesai/batal; tempel cookie pindah ke bagian "lanjutan/eksperimental"
  di belakang flag. Mobile: screencast bisa dilihat dan disentuh
  (input diteruskan), target sentuh ≥44px; login di layar kecil diakui
  sempit — UI menyarankan desktop tanpa memblokir mobile.

### Slice + exit criteria
1. **Spike kelayakan** (M, gerbang keputusan): satu profil, login manusia
   via screencast di lingkungan dev, panen cookie, eksekusi Noise dengan
   cookie panenan terbukti. Bila spike gagal (mis. Muse menolak sesi
   dari Chromium server), plan berhenti di sini dan dilaporkan apa
   adanya — slice berikutnya tidak dibangun di atas asumsi.
2. **Adapter + flow login + segel profil** (L): test state machine
   pending_auth, allowlist navigasi, segel/buka/wipe profil, timeout,
   audit; e2e dengan halaman login lokal palsu (bukan muse.ai asli).
3. **Pool + refresh sesi + integrasi health-check** (M): test pool cap,
   refresh sukses/gagal, notifikasi login ulang.
4. **Egress profil + UI utama + flag cookie eksperimental** (M): test
   proxy mati = login tidak bocor direct; e2e tambah akun jalur baru;
   akun cookie lama tetap berfungsi.

### Risiko
Ini permukaan terbesar di plan: binary Chromium di server, screencast
adalah permukaan input jarak jauh (autentikasi + tiket + allowlist +
audit wajib), profil terkumpul di satu server (jebol = semua sesi;
segel enkripsi + volume terpisah adalah mitigasinya), dan provider bisa
menolak/menantang sesi browser server (captcha/anti-bot) — spike slice 1
ada untuk membuktikan ini sebelum investasi penuh.

### Pertanyaan terbuka untuk pemilik (tidak bisa diputuskan dari kode)
1. ~~**Host Chromium**~~ **Diputuskan pemilik (2026-12-18): di aplikasi
   yang sama, di muse-lab** — Chromium berjalan sebagai bagian dari
   deployment muse-lab yang sama (service pendamping di compose yang sama),
   bukan mesin terpisah. Konsekuensi yang diterima: RAM pool 2–3
   ≈ 1–1,5 GB dan disk profil ditanggung host muse-lab.
2. **Jumlah akun awal** yang akan dipindah ke jalur profil: menentukan
   ukuran pool dan disk sejak awal.
3. Apakah akun cookie lama dimigrasikan paksa sesudah jalur profil
   terbukti, atau dibiarkan hidup berdampingan tanpa batas waktu?

---

## 6. Yang sengaja tidak masuk plan ini

Proxy pool sing-box/WireGuard/relay, layanan AI lain, sinkronisasi
multi-device, eksekusi full-browser, Web Push sender (tunda ber-pemicu),
RAG semantik (tunda ber-pemicu), workflow masuk room (diparkir menunggu
kejelasan media). Empat fitur ini tidak membuka kembali keputusan itu.

## 7. Definition of Done per fase

Mengikuti `10_IMPLEMENTATION_ROADMAP.md` §5: acceptance criteria slice
terpenuhi, migrasi terverifikasi di DB kosong, test unit/integrasi/e2e
sesuai risiko, isolasi workspace teruji, log/audit tanpa secret, UI
loading/empty/error/success desktop + mobile, dokumen status
(PROJECT_CONTEXT, roadmap, README) diperbarui pada saat slice selesai —
bukan sebelumnya.
