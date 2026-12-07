# Laporan Riset, Reverse Engineering, dan Audit Teknis
## `multi-agent-account-manager-refork-id-vpn`

- **Tanggal audit:** 7 Desember 2026
- **Repositori:** https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn
- **Upstream yang dinyatakan proyek:** https://github.com/ldjx7/multi-agent-account-manager
- **Versi dasar yang dinyatakan:** v0.5.1
- **Lisensi:** Apache-2.0
- **Metode:** static review metadata GitHub, recursive repository tree, README, dokumen refork, konfigurasi, serta pembacaan terpilih pada modul Rust/TypeScript/Kotlin/JavaScript. Tidak ada script, binary, aplikasi, build, atau perintah VPN yang dieksekusi.

> **Batasan audit penting.** Clone lokal tidak berhasil dilakukan karena lingkungan audit tidak dapat me-resolve `github.com` melalui DNS. Sebagai alternatif, metadata, daftar file rekursif, dokumen utama, dan sejumlah modul inti diambil melalui GitHub API/sumber raw. Tree repositori berisi 311 entri. `session_manager.rs` sangat besar (sekitar 972 KB) sehingga pemeriksaan dilakukan pada bagian-bagian yang relevan, bukan pembacaan setiap baris dari seluruh file. Maka dokumen ini adalah audit arsitektur dan static security review berbasis bukti yang tersedia, bukan sertifikasi keamanan atau hasil pengujian runtime. Tidak ada klaim bahwa semua file telah dibaca baris demi baris.

---

# Ringkasan Eksekutif

Repositori ini adalah aplikasi **AI multi-account manager lintas platform**, bukan framework multi-agent otonom seperti LangGraph/CrewAI. Produk utamanya bernama **Muse Talk**: aplikasi Tauri 2 yang mengelola beberapa akun asisten AI, memisahkan state login per akun menggunakan WebView native, menggabungkan akun/provider berbeda dalam group chat, dan mengarahkan koneksi akun melalui proxy atau proxy pool.

Komponen teknis paling penting:

1. **Account/session isolation**: setiap akun memiliki UUID dan wadah WebView terpisah sesuai kemampuan platform.
2. **Provider adapters**: adapter khusus untuk Muse, Hark, Cue, Xiaodou, ChatGPT Dot, provider web kustom, OpenAI-compatible API, dan CLI lokal.
3. **Group orchestration**: mode parallel, review, dan A2A relay; mention routing; role binding; shared context/skills; cooldown dan pemilihan akun.
4. **Network routing**: proxy mandiri per akun, proxy pool, local proxy bridge, sing-box sidecar, node subscription parser, WireGuard import, serta optional two-hop relay.
5. **Encrypted synchronization**: backup/sync `.maam` memakai AES-256-GCM + PBKDF2; transfer LAN/relay dan backend cloud.
6. **Native platform integration**: Tauri + Rust, WebView2/WKWebView/Android WebView, plugin Kotlin/Swift.

**Temuan paling penting tentang “ID VPN”:** fitur ini bukan VPN sistem penuh dan tidak otomatis memberikan IP Indonesia. Refork menambahkan locale Bahasa Indonesia dan parsing konfigurasi WireGuard `.conf` ke proxy pool sing-box. Trafik aplikasi/akun dapat diarahkan melalui node yang dipilih; negara exit IP ditentukan oleh server/node yang dipakai. Tidak ditemukan bukti adanya jaminan geo-IP Indonesia, inbound TUN system-wide, atau routing semua trafik perangkat.

**Rekomendasi untuk membangun produk sendiri:** jangan menyalin seluruh kode aplikasi sekaligus. Pisahkan domain menjadi Account Registry, Isolated Session Runtime, Provider Adapter SDK, Agent Room/Orchestrator, Proxy Routing Plane, Secret Vault, dan Audit/Observability. Untuk kebutuhan Muse Agent Gateway yang pernah direncanakan, gunakan akun Muse sebagai identitas agent independen; bangun orkestrator/A2A sendiri dan validasi proof-of-concept dua akun sebelum menargetkan 20 akun.

---

# 1. Identitas Proyek & Riwayat Fork

## 1.1 Tujuan utama

README menggambarkan Muse Talk sebagai aplikasi lintas platform untuk isolasi multi-akun asisten AI dan perpindahan cepat antar akun. Ini merupakan gabungan dari:

- **Account manager**: menyimpan alias, provider, UUID, status autentikasi, kuota, konfigurasi proxy, dan preferensi akun.
- **Session container manager**: membuka akun pada browser/WebView yang terisolasi.
- **Multi-AI chat client**: percakapan langsung dan group chat lintas provider.
- **Agent collaboration UI**: anggota group dapat memiliki role, persona, thread binding, dan mode kerja.
- **Network egress manager**: mengikat akun ke proxy langsung atau pool proxy.
- **Sync/backup client**: mengekspor dan menyinkronkan konfigurasi dan state akun dengan enkripsi.

Proyek **tidak membuat akun AI baru secara otomatis**. Akun harus dimiliki pengguna dan dihubungkan melalui login resmi, OAuth, token, atau impor Cookie sesuai provider.

## 1.2 Apa arti “ID VPN” pada refork ini?

Dokumen `BRIEF-REFORK-ID-VPN.md` dan `REFORK-REPORT-ID.md` menyebut upstream `ldjx7/multi-agent-account-manager` v0.5.1 dan menjelaskan perubahan refork:

- Menambahkan locale Bahasa Indonesia (`src/locales/id.ts`, 1.047 key).
- Menambahkan pilihan bahasa Indonesia pada i18n frontend dan tray native.
- Mengubah label navigasi proxy menjadi “VPN / Proxy”.
- Menambahkan parser WireGuard `.conf` untuk mengubah konfigurasi `[Interface]` dan `[Peer]` menjadi outbound WireGuard sing-box.
- Menambahkan dukungan Clash `type: wireguard` dan sing-box JSON outbound `wireguard`.
- Menambahkan unit test parser WireGuard, tetapi laporan refork menyatakan pengujian Rust/runtime sing-box belum dijalankan pada mesin pengerjaan saat itu.

**Koreksi istilah:** “ID” dalam konteks refork ini terutama merujuk pada *Indonesian language localization*. Tidak ada bukti bahwa semua node VPN diarahkan ke Indonesia atau bahwa aplikasi memiliki server exit Indonesia bawaan.

**Batas fitur VPN:**

| Kapabilitas | Status berdasarkan dokumen/kode yang ditinjau |
|---|---|
| Proxy HTTP/SOCKS5 per akun | Ada |
| Proxy pool lintas akun | Ada |
| Node VMess/VLESS/Shadowsocks/Trojan/Hysteria2/TUIC/SOCKS/HTTP | Parser/dukungan tercantum |
| Import WireGuard `.conf` | Ditambahkan pada refork |
| sing-box sidecar | Ada untuk desktop dan Android |
| Two-hop proxy relay | Ada |
| TUN system-wide | Tidak ada |
| OpenVPN | Tidak didukung |
| Exit IP Indonesia terjamin | Tidak ada bukti |
| Android proxy independen per akun | Terbatas oleh kemampuan WebView/system API |

## 1.3 Riwayat Git dan status refork

Metadata GitHub yang diperiksa menunjukkan:

- Repository dibuat pada **6 Desember 2026**.
- Default branch: `main`.
- Commit head saat audit: `8d5f32f4c87c6f5cc6f39a03aaa09bbbff35edd8`.
- Commit terakhir bertanggal **6 Desember 2026 10:39:33 UTC** dengan pesan: `Android: keep app alive in background with a foreground service`.
- Branch yang terlihat pada metadata hanya `main`.
- Metadata GitHub menampilkan `fork: false`, walaupun dokumen proyek secara eksplisit menyatakan upstream `ldjx7/multi-agent-account-manager` v0.5.1. Artinya hubungan fork tidak direpresentasikan sebagai fork GitHub standar pada metadata repo saat ini.
- Commit yang diperiksa tidak memiliki tanda tangan terverifikasi (`verified: false`, unsigned).
- Riwayat commit pada 6 Desember menunjukkan perubahan lanjutan Android: sing-box userspace runtime, headless WebView untuk group turn, compile fixes, dan foreground service keep-alive.
- Dokumentasi refork menyebut perubahan yang disengaja pada lima file lama dan penambahan file locale serta dua dokumen refork. Namun commit terbaru juga mencakup pekerjaan Android lanjutan setelah refork awal.

Commit terakhir menambahkan foreground service Android yang hanya hidup ketika setidaknya satu group turn berjalan. Service memakai refcount, notifikasi persisten dengan tindakan “Berhenti”, dan `START_NOT_STICKY`. Catatan commit sendiri menyebut kegagalan start service tidak menggagalkan turn; aplikasi melanjutkan tanpa perlindungan keep-alive.

**Catatan perbandingan upstream:** dokumen refork menyatakan baseline upstream v0.5.1. Dokumen `REFORK-REPORT-ID.md` merinci perubahan refork secara file-by-file. Karena clone lokal dan `git diff` penuh tidak tersedia, laporan ini tidak mengklaim telah menghasilkan diff byte-level terhadap seluruh upstream. Verifikasi final sebaiknya dilakukan dengan `git merge-base`, `git log --graph`, `git diff <upstream-v0.5.1>...HEAD`, dan pemeriksaan file berubah setelah clone dapat dilakukan.

## 1.4 Tech stack dan dependensi

| Lapisan | Teknologi |
|---|---|
| Desktop/mobile shell | Tauri 2 |
| Backend/native core | Rust 2021, minimum Rust 1.85 |
| Frontend | TypeScript 5.7, Vite 6 |
| Tauri JS API | `@tauri-apps/api` 2.12 |
| Async runtime | Tokio |
| Serialization | Serde, serde_json, serde_yaml |
| HTTP | reqwest |
| WebSocket | tokio-tungstenite |
| Crypto | AES-GCM, PBKDF2, HMAC, SHA-256, Snow |
| Proxy/VPN engine | sing-box 1.11.4 sidecar |
| Android native | Kotlin, Android WebView, foreground service |
| iOS native | Swift, WKWebView/WKWebsiteDataStore |
| Windows | WebView2 |
| macOS | WKWebView/WKWebsiteDataStore |
| Build/release | npm, Vite, Cargo, GitHub Actions, Android SDK/NDK, Xcode |
| Cloud sync relay | Cloudflare Worker (`relay-worker/`) |

Dependensi Rust utama yang terlihat di `Cargo.toml`: `tauri`, plugin account-session lokal, `serde`, `serde_json`, `serde_yaml`, `tokio`, `url`, `uuid`, `sha2`, `aes-gcm`, `pbkdf2`, `hmac`, `base64`, `rand`, `qrcode`, `if-addrs`, `snow`, `futures-util`, `reqwest`, `tokio-tungstenite`, notification plugin, global-shortcut plugin, dan dependensi platform-specific.

Frontend `package.json` hanya memiliki dependensi langsung Tauri API; Vite dan TypeScript adalah dev dependencies. Ini menunjukkan UI banyak dibangun dengan kode TypeScript/CSS langsung, bukan framework UI besar yang tercantum sebagai dependency langsung.

Tidak terlihat penggunaan SQLite pada struktur dan modul inti yang diperiksa. Persistensi utama menggunakan file JSON lokal; status login web disimpan di profil WebView native.

---

# 2. Arsitektur Multi-Agent & Manajemen Akun

## 2.1 Peta struktur direktori

Recursive tree berisi 311 entri. Struktur penting:

```text
.
├── .github/
│   └── workflows/release.yml
├── docs/
│   └── screenshots/
├── public/
│   ├── logos/
│   └── sounds/
├── relay-worker/
│   └── src/index.js
├── scripts/
│   ├── build-ios-ipa.sh
│   ├── fetch-sing-box.mjs
│   └── sync-android-resources.mjs
├── src/
│   ├── main.ts
│   ├── i18n.ts
│   ├── styles.css
│   ├── types.ts
│   └── locales/
│       ├── en.ts
│       └── id.ts
└── src-tauri/
    ├── Cargo.toml
    ├── tauri.conf.json
    ├── capabilities/
    ├── permissions/autogenerated/
    ├── plugins/account-session/
    │   ├── src/lib.rs
    │   ├── android/...
    │   └── ios/...
    └── src/
        ├── lib.rs
        ├── main.rs
        ├── platform.rs
        ├── providers.rs
        ├── site_adapters.rs
        ├── session_manager.rs
        ├── group_transport.rs
        ├── group_transport.rs
        ├── protocol_client.rs
        ├── protocol_muse.rs
        ├── protocol_hark.rs
        ├── protocol_cue.rs
        ├── protocol_dot.rs
        ├── protocol_xiaodou.rs
        ├── proxy_bridge.rs
        ├── singbox_sidecar.rs
        ├── storage.rs
        ├── sync_bundle.rs
        └── updater.rs
```

Keterangan:

- `src/main.ts`: UI utama, navigasi, event handling, account cards, group chat, proxy screens, settings, sync flows.
- `src/i18n.ts`, `src/locales/`: internationalization dan string terjemahan.
- `src/types.ts`: tipe data frontend.
- `src-tauri/src/lib.rs`: Tauri commands, setup, event bridge, capability integration.
- `session_manager.rs`: pusat state dan orkestrasi sesi; file terbesar dan paling kompleks.
- `providers.rs`: registry provider, URL entry, allowed hosts, provider identity.
- `site_adapters.rs`: konfigurasi adapter situs dan override.
- `protocol_*.rs`: implementasi komunikasi spesifik provider.
- `group_transport.rs`: transport untuk OpenAI-compatible API dan CLI lokal.
- `proxy_bridge.rs`: local proxy listeners, routing, CONNECT, dan pool bridge.
- `singbox_sidecar.rs`: parsing subscription, pembentukan konfigurasi sing-box, proses sidecar, pool/node runtime.
- `storage.rs`: model data, migrasi, serialization, atomic persistence.
- `sync_bundle.rs`: enkripsi/dekripsi backup, LAN share, relay/cloud sync payload.
- `plugins/account-session/`: native WebView/session management untuk Android/iOS.
- `relay-worker/`: server relay untuk transfer data terenkripsi.
- `scripts/`: helper build/download/resource packaging. Script tidak dieksekusi dalam audit ini.
- `.github/workflows/`: pipeline build/release multi-platform.

## 2.2 Mekanisme multi-agent

Istilah “multi-agent” di sini terutama berarti **multi-account/multi-provider agents yang dikoordinasikan oleh aplikasi**, bukan kumpulan proses agent terdistribusi dengan message broker eksternal.

Model data penting di `storage.rs`:

- `AccountRecord`: satu identitas akun provider, UUID, alias, auth state, kuota, proxy, timezone, dan Cue roles.
- `ExternalAgentRecord`: anggota API atau CLI eksternal.
- `GroupChatRecord`: anggota, messages, shared context, skills, role mapping, workflow mode, relay hops, dan thread bindings.
- `GroupChatMessage`: sender, targets, status, stage, hop depth, pending approval, media.
- `GroupWorkflowMode`: `Parallel`, `Review`, `A2aRelay`.
- `GroupMemberRole`: mapping anggota ke role/prompt atau Cue agent tertentu.
- `GroupSharedSkill`: skill yang dibagikan ke group.

Konsep eksekusi:

1. Pengguna memilih akun/agent yang menjadi anggota room.
2. Pesan user ditambahkan ke riwayat room.
3. Resolver memetakan mention `@anggota`, `@saluran`, atau `@semua` ke target.
4. Workflow mode menentukan pola dispatch.
5. Transport resolver memilih WebView, OpenAI API, atau Local CLI.
6. Hasil streaming dikirim kembali ke UI dan disimpan sebagai message/status.
7. A2A relay membatasi kedalaman hop agar agent tidak terus saling meneruskan pesan.

README menyebut batas maksimal 30 anggota per group. `session_manager.rs` menetapkan `GROUP_MAX_CONCURRENT_WORKERS = 6` untuk desktop dan Android. Ini menunjukkan worker paralel berbasis task in-process dengan semaphore/lock, bukan distributed worker pool seperti Redis/RabbitMQ. Implementasi detail harus dibaca lebih jauh pada fungsi group-turn terkait sebelum memodifikasi concurrency.

### Mode workflow

| Mode | Pola |
|---|---|
| Parallel | Beberapa anggota menerima prompt pada ronde yang sama; hasil dikumpulkan sebagai jawaban masing-masing |
| Review | Anggota dijalankan dalam urutan/flow review; hasil sebelumnya dapat menjadi konteks untuk peninjau berikutnya |
| A2A Relay | Agent dapat meneruskan/menugaskan pekerjaan ke anggota berikutnya dengan batas hop |

Sistem juga menyediakan shared context, shared skills, member roles, thread binding, summary ronde, dan pembukaan topik baru.

## 2.3 Siklus hidup akun

Siklus yang dapat disimpulkan dari model dan README:

1. **Create local account record**: pengguna menambahkan slot akun untuk provider.
2. **Authenticate**: login via WebView/OAuth, native protocol flow, token, atau Cookie import.
3. **Isolate session**: akun mendapatkan UUID dan profil WebView terpisah.
4. **Identify and validate**: adapter membaca identitas, status login, kuota, dan waktu kedaluwarsa Cookie.
5. **Use / route**: akun dipilih untuk direct chat atau group; proxy dapat dipasang per akun/pool.
6. **Monitor health**: status `Authenticated`, `LoggedOut`, `Unknown`; alert untuk logged-out, quota depletion, Cookie expiring.
7. **Switch / cooldown**: smart account switching memilih akun dengan kuota terbaik; automatic routing memiliki sticky/cooldown behavior.
8. **Recover**: login ulang, Cookie/token refresh/import, reload WebView, atau pindah akun lain.
9. **Remove**: account record dihapus dan cleanup profile/state dijadwalkan melalui `pending_cleanup`.

Yang **tidak** dapat diklaim: pembuatan akun provider secara otomatis, jaminan pemulihan ban, atau kemampuan menghindari semua rate-limit. Cooldown dan rotasi adalah pengelolaan ketersediaan akun milik pengguna, bukan jaminan melewati kebijakan layanan target.

---

# 3. Integrasi Jaringan & Mekanisme VPN/Proxy

## 3.1 Arsitektur routing

Sistem menyediakan beberapa jalur egress:

1. Proxy URL langsung di `AccountRecord`.
2. Proxy pool dengan banyak node manual/subscription.
3. Proxy bridge lokal untuk menangani autentikasi HTTP/SOCKS dan mengisolasi kredensial proxy.
4. sing-box sidecar yang membuat inbound `mixed` lokal pada `127.0.0.1:<port>` untuk node pool.
5. Optional global relay dua hop: front/relay proxy menuju landing proxy.
6. `bypass_tun` untuk mengikat koneksi node langsung ke interface fisik saat perangkat sudah menggunakan TUN dari aplikasi eksternal.

Parser subscription menerima beberapa format yang disebut README dan source:
- Clash YAML.
- Base64 URI list.
- sing-box JSON.
- URI VMess/VLESS/Shadowsocks/Trojan/Hysteria2/TUIC.
- HTTP/SOCKS.
- WireGuard `.conf` (tambahan refork).

WireGuard `.conf` dipetakan menjadi sing-box outbound WireGuard, termasuk PrivateKey, Address, MTU, PublicKey, PresharedKey, Endpoint, dan Reserved jika ada.

## 3.2 Sinkronisasi IP dengan sesi akun

Model per akun memuat:
- `proxy_url`
- `proxy_pool_id`
- `proxy_pool_node_id`
- `proxy_via_relay`
- `timezone`

Saat sesi akun dipersiapkan, SessionManager menentukan effective proxy dari pool atau proxy langsung. Pool bridge membuat local endpoint yang dipakai sesi/provider. Node bisa dipin per akun, atau dipilih berdasarkan hash/account identity sehingga pilihan node stabil untuk akun yang sama. Pool dapat diperbarui dan rute disinkronkan ke bridge aktif.

Ini mengurangi bentrok sesi karena setiap akun mempunyai identitas routing yang dapat dipisahkan. Tetapi **tidak otomatis membuktikan tidak ada IP leak**. Validasi perlu menguji seluruh jalur jaringan yang benar-benar digunakan provider, termasuk:
- WebView request, WebSocket, download/upload, OAuth redirect.
- Native protocol HTTP/WebSocket.
- DNS resolution.
- IPv4/IPv6.
- WebRTC bila relevan.
- traffic yang keluar sebelum proxy siap atau saat proxy gagal.
- direct fallback dan proxy failover.

README menyebut desktop memiliki fitur “proxy yang sama hanya menjaga akun aktif saat ini” untuk membatasi pemanasan beberapa akun dari IP yang sama. Ini strategi isolasi/aktivitas, bukan network namespace per akun.

## 3.3 Kelemahan dan risiko routing

**Temuan berisiko tinggi:** `singbox_sidecar.rs` memiliki fallback pengambilan subscription dengan `danger_accept_invalid_certs(true)`, dan desktop fallback menggunakan `curl -sSLk`. Flag `-k`/accept-invalid-certs menonaktifkan validasi sertifikat TLS. Ini dapat membuat subscription configuration diambil dari server yang sertifikatnya tidak valid atau dari koneksi yang diserang MITM.

Risiko lain:
- URL subscription yang dimasukkan pengguna dapat mengarah ke host internal/private network. Perlu mitigasi SSRF, DNS rebinding, redirect validation, dan blokir metadata endpoint.
- Credential proxy dan WireGuard private key adalah secret; jika masuk ke JSON lokal atau log, harus dilindungi.
- Local proxy listener sebaiknya hanya bind loopback, memakai token/ACL lokal, dan punya lifecycle cleanup.
- Jangan menyimpulkan negara IP berdasarkan label node; verifikasi dengan endpoint IP/geolocation yang dipercaya dan simpan hasilnya dengan timestamp.
- Saat failover, pindah node dapat mengganti egress IP; sesi target dapat memerlukan re-authentication atau menganggapnya anomali. Pinning harus menjadi default untuk sesi yang sedang aktif.

## 3.4 Rekomendasi network isolation untuk aplikasi baru

- Gunakan `egress_profile_id` eksplisit per akun, bukan hanya URL proxy.
- Terapkan **fail-closed**: jika proxy wajib tetapi tunnel/proxy belum sehat, jangan mengirim request secara direct.
- Lakukan preflight IP/DNS test sebelum membuka sesi.
- Pisahkan proxy control plane dan data plane.
- Simpan credential proxy di OS keychain/secret vault; jangan di JSON.
- Catat `account_id`, `egress_profile_id`, node ID, observed public IP, DNS resolver, IPv4/IPv6, timestamp, dan route decision.
- Tambahkan policy per akun: `pinned`, `failover_allowed`, `fail_closed`, `allowed_countries`, `expected_asn`.
- Jangan membuat klaim anti-detection atau bypass ban. Tujuan yang aman adalah konsistensi routing, privasi, dan kontrol egress untuk akun yang sah.

---

# 4. Alur Kerja Sistem End-to-End

## 4.1 Startup dan interaksi

1. Tauri memulai native Rust backend dan frontend Vite bundle.
2. `SessionManager` memuat `accounts.json`, migrasi skema, membersihkan state yang tidak konsisten, dan membentuk snapshot UI.
3. Provider registry memuat provider built-in dan custom provider.
4. Proxy runtime/sing-box disinkronkan dari konfigurasi pool bila platform mendukung.
5. Frontend menerima snapshot dan menampilkan akun, kuota, group chat, settings, dan proxy pools.
6. Pengguna memilih akun atau room.
7. Resolver menyiapkan isolated session/profile dan effective proxy.
8. Pengiriman pesan memilih transport WebView, native protocol, OpenAI-compatible API, atau CLI lokal.
9. Group orchestrator menerapkan mode parallel/review/A2A dan semaphore.
10. Streaming response, status, approval, error, media, dan thread binding diperbarui.
11. Store JSON disimpan secara atomic; event dikirim ke UI.
12. Backup/sync dapat mengenkripsi payload dan mengirim melalui LAN, relay, WebDAV, GitHub Gist privat, Cloudflare Worker, atau HTTP custom.

## 4.2 Diagram alur

```mermaid
flowchart TD
    A[Start Tauri App] --> B[Init Rust Backend]
    B --> C[Load accounts.json]
    C --> D[Migration and State Recovery]
    D --> E[Init Provider Registry]
    E --> F[Sync Proxy Pool / sing-box Runtime]
    F --> G[Frontend Dashboard]
    G --> H{User Action}
    H -->|Open Account| I[Resolve Account + Egress Profile]
    H -->|Send Room Message| J[Room Orchestrator]
    I --> K[Isolated WebView Session]
    J --> L[Resolve Mentions and Workflow]
    L --> M[Concurrency Limit / Member Locks]
    M --> N[Transport Resolver]
    N --> O[WebView Adapter]
    N --> P[Native Protocol Adapter]
    N --> Q[OpenAI API Adapter]
    N --> R[Local CLI Adapter]
    O --> S[Target AI Service]
    P --> S
    Q --> S
    R --> T[Local Process]
    S --> U[Stream / Normalize Response]
    T --> U
    U --> V[Persist Message + Status]
    V --> W[Emit UI Event]
    W --> G
    F --> X[Proxy Bridge / sing-box]
    X --> S
    V --> Y[Encrypted Backup / Sync]
```

**Catatan:** diagram merupakan abstraksi arsitektur berdasarkan README dan modul yang ditinjau, bukan trace runtime hasil menjalankan aplikasi.

---

# 5. Katalog Fitur & Konfigurasi

## 5.1 Katalog fitur

### Account/session
- Multi-account per provider.
- Account alias, avatar, identity detection.
- Independent WebView profiles/data stores.
- Account switcher dan smart switch berdasarkan kuota.
- Login OAuth/browser flow, Cookie import/export, token import untuk provider tertentu.
- Status auth dan Cookie expiry.
- Reload, cleanup, remove, re-login.
- Lightweight native chat untuk provider yang mendukung protocol transport.
- Custom isolated website/provider.

### Provider adapters
- Muse / Meta.
- Hark.
- Cue (termasuk official/custom roles).
- Xiaodou/Doubao native channel.
- ChatGPT Dot.
- OpenAI-compatible API.
- Local CLI agent.
- Custom HTTPS site adapters.

### Group chat / orchestration
- Group member management.
- Mention `@member`, `@channel`, `@all`/`@semua`.
- Parallel, Review, A2A Relay.
- Member role mapping.
- Cue agent binding.
- Shared context dan skills.
- Thread binding.
- Summary ronde/topik baru.
- Pending approval, retry, cancel, media/attachment handling.
- Cooldown dan quota-aware auto routing.

### Proxy/network
- HTTP/SOCKS5 proxy per account.
- Proxy pool multi-node.
- Subscription parser Clash/Base64/sing-box JSON/URI.
- Node filtering, health/speed test.
- Pin node per account.
- Automatic failover.
- Resin-style sticky account template.
- sing-box sidecar.
- WireGuard config import pada refork.
- Two-hop relay.
- Bypass TUN/interface binding.
- Android sing-box userspace runtime (eksperimental pada commit yang ditinjau).

### Sync/backup
- Encrypted `.maam` bundle.
- LAN QR sync.
- Optional relay worker.
- WebDAV, HTTP, Cloudflare Worker, GitHub Gist privat.
- Automatic push/pull settings.
- Merge data secara incremental.
- Optional inclusion of proxy configuration.

### UI/system
- Bahasa Mandarin, English, Indonesia.
- Desktop three-column chat UI.
- Mobile tab layout.
- System tray, global shortcut, notifications/sounds.
- Zoom 70–150%.
- In-app update dengan SHA-256 verification.
- Protocol capture diagnostics dengan redaction.

## 5.2 CLI, API, dan endpoint

Tidak ditemukan HTTP REST API server umum yang menjadi entry point aplikasi. Arsitektur utama menggunakan **Tauri IPC commands** antara frontend dan native backend. Karena itu, jangan mendeskripsikan aplikasi ini seolah-olah menyediakan REST endpoint publik.

Command surface didefinisikan melalui `src-tauri/src/lib.rs` dan permission declarations di `src-tauri/capabilities/manager.json` serta `src-tauri/permissions/autogenerated/`.

Kelompok command yang terlihat pada capability:

- State/account: `get-manager-state`, `select-provider`, `add-account`, `rename-account`, `remove-account`, `reorder-accounts`, `reload-account`, `clear-account-data`, `switch-account`, `resolve-uuid-conflict`.
- Proxy: `test-account-proxy`, `update-relay-proxy-settings`, `fetch-subscription-nodes`, `check-accounts-proxy-health`, `save-proxy-pool`, `delete-proxy-pool`, `test-proxy-pool`.
- Cookie/login: `copy-account-cookie`, `import-account-cookies`, `start-cue-browser-login`, `import-cue-token-or-cookies`, `refresh-cue-account-status`, `start-xiaodou-qr-login`, `poll-xiaodou-qr-login`, `start-dot-browser-login`, `complete-dot-oauth-callback`, provider logout/cancel commands.
- Cue roles: `sync-cue-agents`, `select-cue-agent`, `save-cue-custom-role`, `delete-cue-custom-role`.
- Direct chat: `send-direct-message`, `resolve-direct-approval`, `clear-direct-chat`, `cancel-direct-message`, `retry-direct-message`, `export-chat-markdown`, `switch-direct-chat-topic`, `delete-direct-chat-topic`.
- Group chat: `select-group-chat`, `create-group-chat`, `update-group-chat`, `delete-group-chat`, `send-group-message`, `retry-group-message`, `sync-group-message-reply`, `clear-group-messages`, `start-group-new-topic`, `update-group-knowledge`, `append-group-shared-context`, `update-group-workflow`, `reset-group-thread-binding`.
- External agents: `upsert-external-agent`, `delete-external-agent`.
- Provider/adapters: `add-custom-provider`, `delete-custom-provider`, `get-site-adapters`, `save-site-adapter-overrides`, `reset-site-adapter-overrides`.
- Settings/UI: `update-app-settings`, `set-app-language`, `set-app-theme`, `set-ui-zoom`, `set-modal-active`, `window-control`, `open-official-site`, `open-external-url`.
- Sync: `export-sync-bundle`, `import-sync-bundle`, `start-lan-sync-share`, `start-relay-sync-share`, `stop-lan-sync-share`, `pull-lan-sync-share`, `scan-sync-qr-code`, `test-webdav-sync`, `push-webdav-sync`, `pull-webdav-sync`, `test-cloud-sync`, `push-cloud-sync`, `pull-cloud-sync`, `update-webdav-auto-sync`, `update-cloud-sync-config`, `export-cloud-sync-config-qr`, `import-cloud-sync-config-uri`.
- Diagnostics/updates: `set-protocol-capture-enabled`, `export-protocol-capture`, `check-for-updates`, `download-and-install-update`, `get-community-qr`, `trigger-quota-sync`, `test-reply-notification`.

Daftar di atas merupakan nama permission/command yang tampak pada capability file; bukan jaminan bahwa semua command tersedia di semua platform atau semua build target. Untuk inventaris definitif, cocokkan satu per satu dengan `#[tauri::command]`, handler registration, dan `cfg(...)` di `lib.rs`.

## 5.3 Konfigurasi dan environment

Tidak terlihat file `.env` sebagai konfigurasi runtime utama pada recursive tree. Sebagian besar konfigurasi diatur melalui UI dan disimpan dalam `accounts.json`/settings.

### File konfigurasi penting

| File | Fungsi |
|---|---|
| `package.json` / `package-lock.json` | npm scripts dan dependency lock |
| `src-tauri/Cargo.toml` / `Cargo.lock` | Rust dependencies |
| `src-tauri/tauri.conf.json` | Tauri app, CSP, build paths, bundle targets |
| `src-tauri/tauri.desktop.conf.json` | override desktop |
| `src-tauri/tauri.android.conf.json` | override Android |
| `src-tauri/capabilities/manager.json` | IPC permissions untuk manager WebView |
| `src-tauri/permissions/autogenerated/*.toml` | generated Tauri permission declarations |
| `relay-worker/wrangler.toml` | Cloudflare Worker deploy config |
| `.github/workflows/release.yml` | build/release matrix dan secrets |
| `scripts/fetch-sing-box.mjs` | versi dan target binary sing-box |
| `src-tauri/src/storage.rs` | skema data aplikasi |

### Environment / secrets yang teridentifikasi

- `MAAM_RELAY_URL`: compile-time `option_env!` pada `sync_bundle.rs`; default yang terlihat adalah relay resmi proyek.
- GitHub Actions secrets: `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`.
- Environment CI untuk Android: `NDK_VERSION`, `BUILD_TOOLS`, `APK_VARIANT`, `APK_TARGET`.
- Node.js 22+, Rust 1.85+, Android SDK/NDK untuk Android, Xcode untuk iOS.
- WebDAV URL/username/password, auth header/token, GitHub Gist token/id, Cloudflare slot, sync passphrase, proxy URLs, dan API keys diinput melalui UI; bukan `.env` standar.

Jangan menyalin secret CI ke file source atau `.env` yang masuk Git. Untuk aplikasi baru, gunakan `.env.example` hanya untuk nama variabel dan placeholder, lalu secret sebenarnya dari secret manager.

---

# 6. Audit Teknis, Keamanan & Potensi Pengembangan

## 6.1 Keamanan & privasi

### Temuan positif

1. Tauri capability `manager.json` menyatakan akses hanya untuk local manager WebView (`local: true`, webview `manager`).
2. `tauri.conf.json` memiliki CSP relatif ketat: `default-src 'self'`, `connect-src ipc: http://ipc.localhost`, dan sumber gambar terbatas.
3. Banyak operasi account import/login memeriksa label WebView agar hanya `manager` yang dapat memanggil.
4. Sinkronisasi `.maam` memakai AES-256-GCM dengan salt dan nonce acak serta PBKDF2-HMAC-SHA256.
5. Sync payload memiliki batas ukuran; dekripsi memvalidasi magic/version/cipher/KDF/iteration range.
6. Relay sync didesain untuk menyimpan ciphertext, bukan plaintext; key berada pada sync URI/client side menurut dokumentasi.
7. Diagnostic protocol capture memiliki redaction key sensitif seperti cookie, authorization, password, API key, token, dan refresh token.
8. Operasi berisiko tinggi pada auto-approval disebut diblokir (hapus, logout, pembayaran, perubahan password).

### Temuan yang perlu diperbaiki/divalidasi

**A. Secret lokal berpotensi tersimpan plaintext — risiko tinggi**

Model `AccountsStoreFile` dan `ExternalAgentRecord` memuat API key, CLI command/args, proxy URL (dapat mengandung username/password), pool outbound config, WebDAV password, auth token, dan sync passphrase. Persistensi utama menggunakan file JSON lokal. Pada bagian yang diperiksa, belum terlihat enkripsi at-rest atau integrasi OS Keychain/Credential Manager/Keychain Access untuk secret tersebut.

Konsekuensi: siapa pun yang dapat membaca file konfigurasi user dapat memperoleh secret API/proxy/cloud sync. WireGuard private key juga perlu diperlakukan sebagai secret jika tersimpan dalam outbound JSON.

**Rekomendasi:**
- Pisahkan non-secret settings dari secret.
- Simpan secret menggunakan macOS Keychain, Windows Credential Manager/DPAPI, Android Keystore, iOS Keychain.
- Simpan hanya `secret_ref` dalam JSON.
- Enkripsi backup tetap diperlukan, tetapi jangan dianggap pengganti enkripsi at-rest.
- Terapkan redaction pada log, error, crash dump, dan telemetry.

**B. TLS validation fallback dimatikan — risiko tinggi**

Subscription fetch mencoba request dengan sertifikat normal, lalu fallback menerima sertifikat invalid; desktop juga memiliki fallback `curl -k`. Ini meningkatkan risiko MITM pada pengambilan daftar node. Karena subscription dapat membawa proxy credentials dan private key, integritas file konfigurasi sangat penting.

**Rekomendasi:** hapus fallback insecure; atau jadikan opsi eksplisit per subscription dengan warning, persetujuan, dan pinning certificate/fingerprint. Jangan pernah menurunkan validasi TLS secara diam-diam.

**C. Subscription URL dan SSRF — risiko tinggi/menengah**

Pengguna dapat memasukkan URL subscription. URL yang mengarah ke localhost, link-local, metadata endpoint, private subnet, atau redirect menuju alamat internal dapat menimbulkan SSRF dari proses aplikasi.

**Rekomendasi:** validasi scheme, DNS resolution, IP hasil resolve, redirect chain, port, dan host; blokir localhost/private/link-local/metadata secara default; cegah DNS rebinding dengan memvalidasi alamat yang benar-benar dipakai ketika koneksi dibuat.

**D. Local CLI execution — risiko tinggi bila konfigurasi tidak dipercaya**

`group_transport.rs` menggunakan `Command::new(agent.command)` dan `.args(...)`; ini bukan shell interpolation langsung, sehingga mengurangi risiko shell injection. Namun aplikasi memang menyediakan kemampuan menjalankan executable lokal yang ditentukan pengguna. Jika konfigurasi agent berasal dari file sync/backup atau input yang tidak dipercaya, command tersebut dapat menjalankan program arbitrer dengan hak user. Proses dibatasi timeout 120 detik pada jalur yang ditinjau, tetapi output stdout terakumulasi dan perlu batas byte/stream.

**Rekomendasi:** executable allowlist, konfirmasi eksplisit per executable, sandbox/container, scrub environment, batasi filesystem/network, batasi ukuran output, dan jangan auto-run CLI yang berasal dari import.

**E. Weak sync passphrase minimum — risiko menengah**

`validate_sync_passphrase` hanya mewajibkan minimum empat karakter. AES-256-GCM kuat, tetapi keamanan kunci turunan tetap bergantung pada entropy passphrase dan biaya KDF. PBKDF2 120.000 iterasi terlihat pada export default.

**Rekomendasi:** minimum passphrase lebih kuat atau passphrase generator, tingkatkan parameter KDF sesuai benchmark perangkat, dan pertimbangkan Argon2id dengan parameter terukur untuk versi baru. Tetap gunakan random salt dan nonce unik.

**F. Cookie/session export — risiko tinggi**

Sync payload mencakup Cookie account dan OAuth credentials tertentu. Enkripsi bundle penting, tetapi pengguna perlu memahami bahwa file `.maam` berisi material yang dapat memulihkan sesi. Jangan membagikan file tersebut secara terbuka.

**Rekomendasi:** default exclude cookies/tokens, granular consent per account, expiry/rotation, dan warning yang jelas. Pastikan relay tidak pernah menerima decryption key.

**G. Signing dan supply chain**

Dokumen refork menyatakan binary desktop tidak memiliki paid code-signing/notarization. Release workflow mengambil sing-box release binary dari GitHub dan mengekstraknya; script yang diperiksa tidak menunjukkan verifikasi signature/checksum pada binary yang diunduh. Workflow menggunakan pinned sing-box version, tetapi pin versi saja tidak memverifikasi integritas artefak.

**Rekomendasi:** verifikasi checksum/signature resmi, pin GitHub Actions ke commit SHA, provenance/SBOM, reproducible build bila memungkinkan, code signing, dan attestations.

## 6.2 Bug dan technical debt

1. **Satu file orchestrator sangat besar.** `session_manager.rs` sekitar 972 KB. Ini mengindikasikan konsentrasi domain, risiko coupling, compile times, dan sulitnya review. Pecah menjadi `account_service`, `session_runtime`, `group_orchestrator`, `quota_scheduler`, `auth_recovery`, `sync_service`, `proxy_policy`.
2. **Persistensi JSON sebagai store utama.** Atomic save mengurangi risiko file setengah tertulis, tetapi concurrent mutation, ukuran file, indexing, transactionality, dan multi-process access lebih sulit dibanding database transaksional.
3. **Task in-process bukan durable queue.** Group turns dapat hilang saat proses mati. Migrasi store mengubah status queued/sending/streaming yang tertinggal menjadi error/done sesuai konten; ini recovery tampilan, bukan resume eksekusi penuh.
4. **Android headless WebView masih eksperimental.** Commit mengakui belum diverifikasi pada perangkat/emulator. Foreground service hanya memperbaiki survivability saat turn aktif; bukan durable job system.
5. **Platform feature parity tidak penuh.** Android memiliki keterbatasan per-account proxy dan jalur WebView/protocol; iOS branch pada beberapa fitur masih stub/error. Buat matriks capability per OS dan test matrix.
6. **Fallback protokol vs WebView.** Banyak provider memiliki fallback. Pastikan fallback tidak mengirim request direct saat policy mewajibkan proxy, dan tidak menggandakan aksi non-idempotent.
7. **Provider protocol coupling.** Implementasi protokol spesifik rentan perubahan API internal pihak ketiga. Gunakan versioned adapters, contract tests, feature flags, telemetry tanpa secret.
8. **A2A loop dan duplicate tasks.** Ada `hop_depth` dan `max_relay_hops`; perlu juga idempotency key, correlation ID, deduplication, loop detection per conversation/agent, budget per turn, dan timeout.
9. **Concurrency dan locking.** Periksa fairness, lock scope, cancellation propagation, semaphore release pada panic/error, dan duplicate dispatch ketika retry. Maksimum worker 6 adalah hard limit, bukan autoscaling.
10. **Network failover consistency.** Node switch dapat mengganti public IP di tengah sesi. Perlu account session pinning dan explicit route migration policy.
11. **Observability.** Simpan structured event lifecycle, queue wait, execution latency, provider error class, quota snapshot, route decision, retry/cooldown, memory/CPU, dan token/request cost.

## 6.3 Penilaian risiko ringkas

| Area | Penilaian | Alasan |
|---|---|---|
| Secret at rest | Tinggi | JSON model memuat secret; belum terlihat vault/encryption at-rest |
| TLS subscription fetch | Tinggi | Ada fallback invalid-cert dan `curl -k` |
| Local CLI | Tinggi jika import tidak dipercaya | Executable lokal ditentukan konfigurasi |
| SSRF subscription | Menengah–tinggi | URL subscription harus dibatasi dan redirect divalidasi |
| Sync encryption | Cukup baik, perlu hardening | AES-GCM/PBKDF2, tetapi minimum passphrase 4 karakter |
| IPC boundary | Positif | Capability manager-local dan CSP |
| Multi-agent loops | Menengah | Hop limit ada; perlu idempotency/dedup lebih formal |
| Durable execution | Menengah–tinggi | Task berjalan in-process; recovery bukan resume penuh |
| Platform parity | Menengah | Android/iOS memiliki keterbatasan dan jalur eksperimental |
| Supply chain | Menengah–tinggi | Perlu checksum/signature dan pinned action SHA |

## 6.4 Rekomendasi arsitektur aplikasi baru

### Prinsip utama

Pisahkan **identity**, **session**, **agent behavior**, **orchestration**, dan **network egress**. Jangan jadikan satu tabel “account” sebagai tempat semua concern bercampur.

### Logical architecture yang disarankan

```mermaid
flowchart TB
    UI[Web/Desktop Dashboard] --> API[Application API]
    API --> IAM[Identity & Account Registry]
    API --> ROOM[Agent Room Service]
    API --> POLICY[Policy / Approval Engine]
    ROOM --> ORCH[Orchestrator]
    ORCH --> QUEUE[Durable Task Queue]
    QUEUE --> WORKERS[Agent Workers]
    WORKERS --> ADAPTERS[Provider Adapter SDK]
    ADAPTERS --> SESSION[Isolated Session Runtime]
    ADAPTERS --> APIAGENT[OpenAI-Compatible API Adapter]
    ADAPTERS --> MCP[MCP Tool Gateway]
    SESSION --> EGRESS[Per-Account Egress Router]
    APIAGENT --> EGRESS
    EGRESS --> PROXY[Proxy / sing-box Nodes]
    WORKERS --> STORE[(PostgreSQL)]
    IAM --> VAULT[OS Keychain / Secret Vault]
    ROOM --> AUDIT[Audit & Observability]
    WORKERS --> AUDIT
```

### Komponen inti

1. **Account Registry**
   - `account_id`, `provider_id`, `display_name`, `status`, `auth_state`, `quota_state`, `session_profile_id`, `egress_profile_id`.
   - Jangan simpan password/token mentah pada tabel utama.
2. **Secret Vault**
   - Secret disimpan pada OS keychain untuk desktop; server deployment memakai Vault/KMS.
   - Secret references terpisah dari metadata.
3. **Session Runtime**
   - Satu browser profile/context terisolasi per akun.
   - Lifecycle: create → authenticate → ready → active → idle → expired → cleanup.
   - Browser automation harus memiliki allowlist host dan batas navigasi.
4. **Provider Adapter SDK**
   - Interface standar: `connect`, `health_check`, `send_message`, `stream_response`, `get_quota`, `refresh_auth`, `close`.
   - Provider adapter tidak boleh mengubah account store langsung.
5. **Agent Room Service**
   - Room, member, role, skill, shared context, thread binding, turn.
   - Message routing eksplisit.
6. **Orchestrator**
   - Parallel, review, A2A relay.
   - Idempotency, correlation ID, hop limit, timeout, retry budget, cancellation, approval.
7. **Durable Queue**
   - Redis Streams/NATS/RabbitMQ untuk task queue, PostgreSQL untuk state.
   - Outbox pattern untuk memastikan dispatch dan persist konsisten.
8. **Network Egress**
   - Egress profile per account.
   - Pinned node, fail-closed, health check, IP verification, DNS policy.
9. **MCP Gateway**
   - MCP untuk tool access; A2A untuk komunikasi antar-agent.
   - Jangan mencampur MCP tool invocation dengan A2A task delegation.
10. **Audit/Observability**
    - Structured logs, metrics, traces, event history, audit log, quota/cost dashboard.

### Data model minimum

- `users`
- `accounts`
- `account_secrets` (secret reference, bukan plaintext)
- `session_profiles`
- `provider_adapters`
- `egress_profiles`
- `proxy_nodes`
- `rooms`
- `room_members`
- `agent_personas`
- `agent_skills`
- `room_messages`
- `agent_turns`
- `task_runs`
- `approvals`
- `quota_snapshots`
- `audit_events`

### Roadmap implementasi

**Phase 0 — Discovery & proof of concept**
- 2 akun Muse yang memang dimiliki pengguna.
- Uji session isolation, messaging, response capture, reconnect, dan proxy pinning.
- Jangan langsung menargetkan 20 akun.

**Phase 1 — MVP account/session**
- Registry + secret vault.
- Isolated browser profiles.
- Manual login and health status.
- Provider adapter interface.
- Local event log.

**Phase 2 — Agent Room**
- Persona, role, shared context, skill.
- Parallel workflow.
- Streaming response dan retry/cancel.
- Approval gate.

**Phase 3 — A2A/MCP**
- A2A task envelopes, MCP tool gateway.
- Idempotency, hop limits, loop detection.
- Durable queue.

**Phase 4 — Egress**
- Per-account proxy profile.
- sing-box integration.
- Fail-closed and IP/DNS verification.
- Pool pinning and failover tests.

**Phase 5 — Scale and hardening**
- Target 20 isolated accounts.
- Load tests, soak tests, crash recovery.
- Security review, supply-chain verification, backup/restore tests.
- Platform capability matrix.

---

# Lampiran A — Temuan yang dapat diverifikasi dari dokumen dan kode

1. `BRIEF-REFORK-ID-VPN.md` menyebut upstream v0.5.1, perubahan locale Indonesia, WireGuard parser, dan gap TUN/OpenVPN.
2. `REFORK-REPORT-ID.md` merinci file yang disentuh dan menyatakan frontend build lolos saat refork dilakukan, tetapi Rust `cargo check`/`cargo test` belum dilakukan saat itu.
3. `README.md` mendokumentasikan provider, group workflow, proxy pool, sync, UI, dan build prerequisites.
4. `src-tauri/src/storage.rs` mendefinisikan `AccountRecord`, `ExternalAgentRecord`, `GroupChatRecord`, `GroupWorkflowMode`, `ProxyPool`, `WebDavConfig`, dan `AccountsStoreFile`.
5. `src-tauri/src/group_transport.rs` menunjukkan OpenAI-compatible API transport dan `Command::new` untuk Local CLI.
6. `src-tauri/src/singbox_sidecar.rs` menunjukkan parser subscription dan fallback TLS yang menerima invalid certificate.
7. `src-tauri/src/sync_bundle.rs` menunjukkan AES-256-GCM + PBKDF2-HMAC-SHA256, PBKDF2 iteration default 120.000, dan minimum passphrase empat karakter.
8. `src-tauri/tauri.conf.json` menunjukkan CSP.
9. `src-tauri/capabilities/manager.json` menunjukkan permission scope local manager.
10. Commit terakhir pada repo menambahkan Android foreground service keep-alive untuk group turn.

# Lampiran B — Sumber primer

- Repository: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn
- README: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/README.md
- Refork brief: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/BRIEF-REFORK-ID-VPN.md
- Refork report: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/REFORK-REPORT-ID.md
- Rust storage: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/storage.rs
- Session manager: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/session_manager.rs
- Group transport: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/group_transport.rs
- Proxy bridge: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/proxy_bridge.rs
- sing-box sidecar: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/singbox_sidecar.rs
- Sync bundle: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/sync_bundle.rs
- Tauri commands/capability: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/src/lib.rs
- Capability manifest: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/capabilities/manager.json
- Tauri config: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/src-tauri/tauri.conf.json
- Release workflow: https://github.com/sam666-byte/multi-agent-account-manager-refork-id-vpn/blob/main/.github/workflows/release.yml
- Upstream: https://github.com/ldjx7/multi-agent-account-manager

---

# Kesimpulan akhir

Repositori ini layak dijadikan **referensi desain dan pola implementasi**, khususnya untuk isolasi sesi per akun, adapter provider, group chat lintas akun, proxy routing, dan sinkronisasi terenkripsi. Namun ia tidak boleh diperlakukan sebagai bukti bahwa VPN TUN system-wide atau IP Indonesia otomatis tersedia. Refork WireGuard adalah parser/configuration integration yang perlu validasi runtime tersendiri.

Untuk aplikasi baru, ambil konsep dan batas domainnya, bukan menyalin monolit `SessionManager`. Bangun layanan modular dengan secret vault, durable orchestration, provider adapter contract, MCP gateway, A2A messaging, dan egress policy yang fail-closed. Lakukan POC dua akun terlebih dahulu, lalu scale bertahap setelah session isolation, routing, recovery, dan security test lulus.
