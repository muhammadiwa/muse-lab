# FEATURE ADOPTION ANALYSIS — Part 3 (Login/Auth, Direct Chat & Operasional)

Lanjutan Part 1 & 2. Bedah mekanisme yang **belum** tersentuh: flow login/cookie capture, direct chat (1:1), knowledge fingerprint sync, klasifikasi error protocol turn, dan validasi input. Semua terverifikasi dari kode (ref baris disertakan).

---

## F19 — Login & cookie capture (KRUSIAL untuk versi web)

**Verified:** `add_account` menerima `raw_cookies` (lib.rs 62–87), `import_account_cookies` (lib.rs 132–147), `copy_account_cookie` (lib.rs 118–130), `read_protocol_cookie_header_for_key` (dipakai di 23203).

Referensi punya **dua jalur** mendapatkan cookie login:
1. **WebView login** — buka `muse.ai` di WebView label `manager`, user login normal, cookie tersimpan di profil WebView; Rust membaca cookie secara implisit via `read_protocol_cookie_header_for_key`.
2. **Manual cookie import** — user **menempel `raw_cookies`** string (dari DevTools) saat `add_account` / `import_account_cookies`. Kedua comms tersebut dibatasi hanya untuk WebView label `manager` (guard `webview.label() != "manager"` → error).

**Implikasi untuk versi web kita (sangat penting):**
Browser web **tidak bisa** menangkap cookie cross-origin dari `muse.ai` (CORS/`SameSite`). Solusi yang sah & paling sederhana = **jalur manual import** (no. 2):
- UI "Connect Muse account" menampilkan instruksi: user login ke `muse.ai` di browser, buka DevTools → Application/Cookies → salin nilai header `Cookie` → tempel ke input write-only.
- Backend menyimpan cookie ke `secret_references.encrypted_ciphertext` (`secret_type='muse_cookie'`).
- Tidak ada WebView/iframe cross-origin; tidak ada scraping dari browser sistem user.

**Desain kita:** `POST /accounts/connect` dengan `{provider_key, label, cookie}` (write-only, masked, Idempotency-Key) → validasi via `AuthCheck` → simpan ciphertext. `Capabilities` melaporkan `authMethod=cookie_import`.

---

## F20 — Direct chat (1:1)

**Verified:** `send_direct_message` (11793–12002), `resolve_direct_approval` (12725), `CueDirectChatRecord` (storage.rs 647–665).

Mekanisme:
1. Target = satu `(provider_id, uuid)`; validasi provider mendukung "native protocol 单聊".
2. **Constraint**: content ≤ 20000 char; maks 3 attachment; tiap file ≤ 10MB (`data_base64.len() > 14_000_000`); content/attachment tidak boleh kosong bersamaan.
3. **Auth gate**: `acc.auth_state == Authenticated` wajib sebelum kirim.
4. Buat `user_msg` (Done) + `assistant_msg` (Sending, `stage_label="思考中…"`).
5. **Direct chat record** `CueDirectChatRecord`: `thread_url`, `last_remote_event_id`, `active_topic_id/title`, `archived_topics[]`, messages (cap 80).
6. Context prompt dibangun dari history direct (`build_muse_direct_prompt`).

**Desain kita:** direct chat = room dengan 1 member (atau endpoint `POST /rooms/{id}/messages` ke agent tunggal). Kita adopsi: cap content 20000, cap attachment 3 × 10MB, auth-gate sebelum dispatch, message cap history. Thread/topic binding → `messages.thread_id` + `task_runs.provider_request_id`.

---

## F21 — Knowledge fingerprint sync (optimasi context)

**Verified:** `compute_group_knowledge_fingerprint` (20661–20677).

Mekanisme:
- Hash dari `(shared_context + enabled skills (id,name,content) + member role)`.
- Disimpan per `(group_id, member_key, view_instance_id)`.
- `needs_full_sync` = true bila fingerprint berubah / belum ada → hanya saat itu **system prompt penuh** di-inject; selain itu pakai singkat "（请继续遵循本会话已提供的背景资料与输出规范）".

**Desain kita:** `run_events`/`messages` menyimpan `config_hash` dari `agent_versions` + room context. `ContextBuilder` membandingkan hash untuk memutuskan "full context" vs "delta". Ini menghemat token dan konsisten dengan ADR (immutable version + `config_hash`).

---

## F22 — Klasifikasi error protocol turn

**Verified:** `try_protocol_member_turn` (23104–23233), `missing_member_auth` (23208–23233).

Mekanisme:
1. Cek `enable_protocol_transport` / `lightweight_chat` → bila nonaktif, `None` (langsung fallback WebView).
2. Baca cookie via `read_protocol_cookie_header_for_key`; bila kosong/invalid → **`NeedsAuth`** (bukan `Error`) + pesan spesifik ("请重新登录或导入 Cookie").
3. `NeedsAuth` ⇒ status message `NeedsAuth` (dapat di-retry setelah login ulang).
4. `NeedsApproval` ⇒ pending approval (human).
5. `FallbackWebView` ⇒ fallback WebView.
6. Error permanen ⇒ `Error`.

**Desain kita:** `ProviderAdapter.Execute` mengembalikan error terklasifikasi (`NeedsAuth` | `NeedsApproval` | `Retryable` | `Permanent`). `run.status` / `task_runs` → `needs_auth`, `waiting_approval`, `failed` + `error_code`. Retry hanya `Retryable`; `NeedsAuth` → tandai `reconnect_required`. Ini persis `AGENT_RUNTIME_IMPLEMENTATION.md` §7.

---

## F23 — Central state update + snapshot emit

**Verified:** `update_group_message_state` (22226), `snapshot_from_locked` (5444), `current_seq` (atomic counter, dipakai 20684/20730).

Mekanisme:
- **Satu titik** update status pesan → mutasi store + `save_store_atomic` + `emit_snapshot`.
- Snapshot memakai `current_seq` (monotonic) supaya UI tahu urutan perubahan & skip stale.
- Semua mutasi lewat lock `inner` (tokio Mutex) → serialized.

**Desain kita:** ini pola "persist state transition → emit event (outbox)". Di Go: `task_runs` status transisi dalam transaksi + `outbox_events` → WS broadcast. `sequence` global → `run_events.sequence_no` + event envelope `sequence` (dedup di client). Ini sudah ada di `FINAL_API_SPECIFICATION` §3.

---

## F24 — Attachment / media handling

**Verified:** `send_direct_message` media (11817–11838), `upload_muse_attachments` (protocol_muse ~1310–1419), `extract_markdown_media`.

Mekanisme:
- Gambar kecil (≤ ~350KB base64) → inline `data:image/...;base64,...`; else → `kind=file`.
- Muse upload: chunk `fs/write` 512KB, format `file_ref {type, mime_type, path, filename}`.
- Extract media dari markdown balasan (URL `.png/.jpg/.webp/.gif/.mp4/.webm`, `/fs/raw/`).

**Desain kita:** `files` (object storage + checksum) + `task_runs` attachment reference. Batas ukuran & mime dari config. Upload via `POST /files/presign` (cek `FINAL_API_SPECIFICATION` §2.12).

---

## F25 — Validasi input / batas (dikumpulkan sebagai konstanta)

| Referensi | Nilai | Adopsi kita (validation) |
|---|---|---|
| Nama grup ≤ 32 char | `create_group_chat` | validasi `POST /rooms` |
| Pesan grup ≤ 4000 char | `send_group_message` | validasi `POST /messages` |
| Pesan direct ≤ 20000 char | `send_direct_message` | validasi direct/room 1:1 |
| Attachment ≤ 3 / 10MB | `send_direct_message` | `files` limit |
| History grup cap 120 pesan | `send_group_message` | `context_policy.max_messages` |
| History direct cap 80 | `send_direct_message` | `context_policy` |
| `max_relay_hops` clamp 1–3 | `update_group_workflow` | `task` A2A constraint |
| Inline media ≤ 350KB | `send_direct_message` | thumbnail policy |

---

## Kesimpulan Part 3

Tiga temuan paling strategis untuk versi web kita:

1. **Cookie capture = manual import** (`raw_cookies` / `import_account_cookies`) — bukan WebView. Ini memecahkan masalah arsitektur "web tidak bisa baca cookie cross-origin". Flow connect Muse jadi: *user paste Cookie → kita enkripsi di DB → AuthCheck → Hatch protocol*.
2. **Direct chat (1:1)** punya constraint & model thread/topic sendiri (`CueDirectChatRecord`) → kita map ke room 1-member + `messages.thread_id`.
3. **Klasifikasi error `NeedsAuth` vs `Error` vs fallback** — membedakan "harus login ulang" dari "kegagalan teknis", kunci untuk UX reconnect + retry yang benar.

Semua mekanisme sekarang **lengkap terverifikasi** (auth → orkestrasi → dispatch → context → approval → error → media → persistensi), dan terpetakan ke deliverable Stage 1. Tidak ada lagi area inti yang "ter-skip".