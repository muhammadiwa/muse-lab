# MUSE INTEGRATION FEASIBILITY — Reverse Engineering Spec

Spesifikasi reverse-engineering integrasi **Muse (muse.ai / Meta AI)** hasil analisis repo referensi `D:\Project\multi-agent-manager` (khusus `protocol_muse.rs`), untuk dijadikan dasar implementasi `MuseProviderAdapter` di backend Go Muse Creative Lab.

**Sifat protokol:** internal/undocumented. **Kategori:** third-party client untuk akun milik user sendiri (login normal, bukan pembuatan akun, bukan bypass anti-abuse). Berisi risiko kerentanan perubahan protokol yang harus dilaporkan eksplisit lewat `Capabilities`.

---

## 1. Kesimpulan

- Muse **tidak punya API publik / OAuth / API key**. Autentikasi adalah **cookie login web** `muse.ai` (email/phone).
- Cookie user dipakai untuk mendapatkan **gateway VM credentials** (`vm_id`, `auth_token`, `notary_token`) dari endpoint internal `/api/hatch/*`.
- Komunikasi chat dilakukan via **WebSocket + Noise (`Noise_XX_25519_AESGCM_SHA256`) + protobuf framing** ke `wss://hatch.metaaivm.com/v1/noise`.
- Karena browser **tidak bisa** melakukan ini (CORS/Origin/cookie cross-origin), implementasi WAJIB lewat **backend Go** sebagai protocol client. Ini persis peran `ProviderAdapter` di arsitektur Muse Creative Lab.

---

## 2. Model autentikasi

```mermaid
sequenceDiagram
  participant U as User
  participant G as Go Backend (ProviderAdapter)
  participant M as muse.ai
  participant H as hatch.metaaivm.com

  U->>M: Login web muse.ai (email/phone)
  M-->>U: Session cookie
  U->>G: Simpan cookie (di-enkripsi ke DB)
  G->>M: POST /api/auth/check (Cookie)
  M-->>G: { ok: true } / 401 / 403
  G->>M: POST /api/hatch/vm/wake
  G->>M: POST /api/hatch/lease-vm
  M-->>G: { vmId, vmName, gatewayUrl }
  G->>M: POST /api/hatch/token
  M-->>G: { token (auth_token), notary_token }
  G->>H: WSS /v1/noise?vm_id&auth_token&notary_token
  G->>H: Noise XX handshake (3 msg)
  G->>H: protobuf + Noise-AESGCM frames (chat)
```

### 2.1 Header yang diperlukan (REST)

```text
Cookie: <cookie user>
Origin: https://muse.ai
Referer: https://muse.ai/
Accept: application/json
sec-ch-ua: "Chromium";v="136", "Google Chrome";v="136", "Not.A/Brand";v="99"
sec-ch-ua-mobile: ?0
sec-ch-ua-platform: "macOS"
sec-fetch-site: same-origin
sec-fetch-mode: cors
sec-fetch-dest: empty
```

> Catatan: header `sec-ch-ua*` meniru browser. Untuk Go client (backend), ini standar untuk third-party client; **tidak** termasuk CAPTCHA bypass / anti-bot evasion. Tetap dokumentasikan di `Capabilities`.

---

## 3. Inventaris endpoint

### 3.1 REST (`https://muse.ai`)

| Endpoint | Method | Body | Hasil |
|---|---|---|---|
| `/api/auth/check` | POST | `{}` | `{ok:true}` / 401 / 403 |
| `/api/hatch/vm/wake` | POST | `{"retry_count":0}` | warm-up |
| `/api/hatch/lease-vm` | POST | `{"vmType":"standard"\|"hatch_vm"}` | `{status:"assigned", vmId, vmName, gatewayUrl}` |
| `/api/hatch/token` | POST | `{"vmAddress":gatewayUrl,"vmName":vmName}` | `{token, notary_token?}` |
| `/api/hatch/noise-notary-token` | POST | `{"vmName":vmName}` | `{notaryToken}` |
| quota (sub action) | POST | React server reference | subscription usage |

### 3.2 Noise RPC (over WebSocket, protobuf + Noise encrypted)

| Service | Verb | Path | Keterangan |
|---|---|---|---|
| daemon(0) | POST | `/chat/subscribe` | subscribe delta stream |
| daemon(0) | POST | `/chat/stream` | kirim prompt + items |
| daemon(0) | POST | `/fs/write` | upload lampiran (base64, chunk 524288 B) |
| sentinel(1) | POST | `/approvals/{id}/decide` | submit keputusan approval |

---

## 4. Protokol Noise & framing

### 4.1 Handshake

- Pattern: `Noise_XX_25519_AESGCM_SHA256`.
- Initiatiator (client) → 3 pesan: Msg1 (empty) → baca Msg2 → Msg3 (empty).
- Deteksi Confidential VM: bila Msg2 payload mengandung substring `"confidential"` → fallback WebView.
- Setelah handshake: `into_stateless_transport_mode` → enkripsi/dekripsi stateless dengan nonce send/recv.

### 4.2 Framing (protobuf manual)

Struktur request (sebelum Noise encrypt):

```
ServiceRequest { 1: service, 2: ServiceFrame }
ServiceFrame  { 1: stream_id, 2: AppRequest, 3: AppResponse, 4: BodyChunk, 5: Reset }
AppRequest    { 1: verb, 2: path, 3: headers[](repeated), 4: body, 5: bool }
```

- Chunk dipecah 65489 byte; tiap chunk dibungkus `NoiseFrame {1: chunk_id, 2: idx, 3: total, 4: part}` lalu di-encrypt Noise.
- Response dibaca balik: decrypt → `NoiseFrame` → reassemble → `ServiceFrame` → `AppResponse{1:status,3:body,4:end_body}` / `BodyChunk{1:data,2:end_body}` / `Reset{1:code,2:reason}`.

### 4.3 Multiplexing

- `stream_id` auto-increment; `stream_id=1` dipakai subscribe; `next_stream_id` mulai 2.
- Subscription events tiba sebagai body/`BodyChunk` dari stream lain → di-buffer per baris JSON (`\n`) / JSON object utuh.

---

## 5. Alur chat (port dari `send_and_stream_reply`)

1. Connect Noise (lihat §2).
2. `POST /chat/subscribe` body `{"delta_stream":true}` (stream_id=1).
3. Upload lampiran (jika ada) via `/fs/write` chunked.
4. Susun `items`: lampiran (`file_ref`) + `{"type":"text","text":prompt}`.
5. `POST /chat/stream` body `{"items":[...],"node_id":uuid,"capabilities":["delta_stream"]}`.
6. Stream event JSON lines.

### Event stream (diparse dari baris JSON)

| Event | Makna |
|---|---|
| `delta.message_start` | awal pesan |
| `delta.text_append` | token teks (payload.text) |
| `delta.message_done` | pesan selesai (transcript + media) |
| `agent.status` | activity_code / status |
| `tool.*` / `*tool_call*` | tool call (belum selesai) |
| approval event | approval_id / status pending/approved/denied |

### Settlement logic (ringkas)

- `hard_deadline`: 240s; `idle_deadline` awalnya 90s lalu 75s.
- `settle_deadline`: 2s setelah `message_done` bila tidak ada pending work.
- Probe pending approval tiap 2.5s saat idle.

---

## 6. Approval

- Event membawa `approval_id` + status.
- Submit: `POST /approvals/{id}/decide` (service sentinel) dengan body:
```json
{
  "approval_id": "<id>",
  "decision": "allow_once|deny|allow_always|deny_always",
  "notification_channel": "ui",
  "always_scope": "destination_domain",     // bila always
  "expected_message_revision": <int>         // opsional
}
```
- `allow` dinormalisasi jadi `allow_once`; `allow_always_scoped` → `allow_always`.
- `approval_id` divalidasi (tolak `/`,`?`,`#`,`\`,`..`).

---

## 7. Quota / status

- `fetch_account_status`: `auth_check`, lalu `POST` subscription sub-action; bila gagal, temukan ulang action id dari script Halaman (`createServerReference)(\"<id>\"...)`; fallback id default `40e0249eeae158685b6a8d0c3b203f53dd4f2c7d63`.
- Response diparsing dari React Server Component format (`0:[...]\n1:{subscription...}`).

---

## 8. Deteksi batas kemampuan

| Kondisi | Perilaku |
|---|---|
| Cookie kosong | `NeedsAuth` |
| `/api/auth/check` 401/403 | `NeedsAuth` ("登录已过期") |
| VM belum assigned | fallback WebView |
| `notary_token` mulai `"delegation."` | **CVM (Confidential VM)** → wajib WebView, protokol tidak bisa |
| Msg2 Noise berisi `"confidential"` | CVM → fallback WebView |
| WS/reset/timeout | fallback WebView / error |

> **Poin penting:** akun CVM TIDAK bisa diotomasi lewat protokol ini. `Capabilities` adapter harus melaporkan `supportsChat=false` untuk akun CVM.

---

## 9. Penyimpanan secret & cookie (keputusan user)

Semua data tersimpan di **PostgreSQL**, tanpa plaintext. Khususnya cookie login Muse:

- Cookie (string `Cookie` header) disimpan sebagai **ciphertext envelope encryption** di `secret_references` (lihat `FINAL_DATABASE_DESIGN.md`).
- Skema: AES-256-GCM, nonce acak unik per operasi, Key Encryption Key (KEK/dek) di `SECRET_MASTER_KEY_FILE` (di luar DB, tidak di-commit).
- `secret_references` hanya menyimpan: `encrypted_ciphertext bytea`, `kek_fingerprint`, `secret_type='muse_cookie'`, `masked_hint`, metadata rotasi.
- Cookie **tidak pernah** dikembalikan ke frontend, masuk log, trace, atau event.

---

## 10. Peta port Rust → Go

| Referensi (Rust) | Implementasi Go |
|---|---|
| `auth_check` | `adapter/auth.go` (`AuthCheck`) |
| `fetch_gateway_creds` | `adapter/creds.go` (`FetchGatewayCreds`) |
| `resolve_noise_ws_url` | `adapter/noise.go` |
| `connect_muse_noise` (snow) | `adapter/noise.go` + lib noise Go (`github.com/flynn/noise` / `google/noise` wrapper) |
| `PbWriter`/`pb_decode` | `adapter/protobuf.go` (hand-rolled protowire atau `google.golang.org/protobuf/encoding/protowire`) |
| `encrypt_noise_request`/`MuseNoiseConn` | `adapter/conn.go` |
| `send_and_stream_reply` | `adapter/chat.go` (`Execute`) |
| `stream_muse_reply` | `adapter/chat.go` (event parser) |
| `resolve_approval_and_resume` | `adapter/approval.go` |
| `fetch_account_status` | `adapter/status.go` |
| WS `tokio-tungstenite` | `github.com/coder/websocket` |
| HTTP `reqwest` + proxy | `net/http` + egress policy |
| cookie di profil WebView (plaintext) | **Secret Vault kita (ciphertext di DB)** |
| `proxy_bridge`/`singbox_sidecar` | tidak diport (egress policy go, fail-closed) |

Implementasi noise Go yang direkomendasikan: gunakan library Noise Protocol Framework untuk `Noise_XX_25519_AESGCM_SHA256` (chacha? tidak — AESGCM) dengan fallback hand-rolled bila library tidak mendukung AESGCM pada XX stateless.

---

## 11. Risiko & batasan (wajib didokumentasikan)

1. **Protokol undocumented** — dapat berubah kapan saja tanpa pemberitahuan; wajib versioning adapter + contract test + feature flag.
2. **CVM / confidential account** — tidak didukung via protokol; wajib lapor `unsupported`.
3. **Cookie expiry** — session bisa `session_only`/expired; health check berkala + status akurat (jangan infer dari kehadiran token).
4. **Fragility endpoint `/api/hatch/*`** — perubahan struktur respons dapat merusak; parse defensif (`ok` check).
5. **Compliance** — tetap hormati rate limit/Retry-After; tidak ada IP rotation; tidak ada CAPTCHA bypass; akun adalah milik user.

---

## 12. Batas compliance (dipertahankan dari master prompt)

- ✅ Bangun: third-party client untuk akun user sendiri, login normal.
- ✅ Bangun: stream chat, upload, quota snapshot, approval (human-in-the-loop).
- ❌ Dilarang: buat/jual akun, bypass ban/rate-limit/CAPTCHA, TLS disable (`curl -k`), secret plaintext, eksekusi shell dari prompt, fingerprint spoofing untuk anti-detection.

---

## 13. Task implementasi (untuk M5, dipakai `COMPLETE_IMPLEMENTATION_PLAN.md`)

| Task | Nama | Output |
|---|---|---|
| M5-01 | Spesifikasi final (dokumen ini) disetujui | — |
| M5-02 | `MockProvider` + contract test | adapters/providers/mock |
| M5-03 | `MuseProviderAdapter` auth (cookie→creds) | adapter/auth+creds |
| M5-04 | Noise transport (handshake + framing) | adapter/noise+protobuf |
| M5-05 | Chat execute + stream parser | adapter/chat |
| M5-06 | Approval resolve + resume | adapter/approval |
| M5-07 | Status/quota dan health check | adapter/status |
| M5-08 | Cookie secret di vault (envelope DB) | secrets adapter |
| M5-09 | Account binding + concurrency safe | application/accounts |
| M5-10 | Feasibility & compliance review | dokumen keterbatasan |