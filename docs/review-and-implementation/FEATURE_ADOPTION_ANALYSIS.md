# FEATURE ADOPTION ANALYSIS — Mekanisme Referensi yang Diadopsi

Analisis fitur-fitur penting dari repo referensi (`D:\Project\multi-agent-manager`) yang **sudah work** dan akan kita adopsi, lengkap dengan **lokasi kode yang diverifikasi** agar implementasi kita tidak nebak/halusinasi. Setiap fitur dipetakan: *mekanisme referensi (verified)* → *desain implementasi kita*.

**Cakupan verifikasi:** `storage.rs` (data model), `session_manager.rs` (orkestrasi), `group_transport.rs`, `protocol_muse.rs`, `providers.rs`. Semua mekanisme di bawah terlihat langsung di kode (disertai ref baris).

---

## 0. Prinsip adopsi

| Aspek | Referensi (Tauri/Rust/JSON) | Kita (Web/Go/PostgreSQL) |
|---|---|---|
| Platform | Desktop (WebView) | Web SPA + Go backend |
| Store | JSON lokal (atomic save) | PostgreSQL (source of truth) |
| Secret/cookie | Plaintext di WebView profile + JSON | Ciphertext di DB (envelope encryption) |
| Orkestrasi | In-process (task stapis) | Durable queue + worker (lease) |
| Provider | 7 adapter (Muse/Hark/Cue/…) | Go `ProviderAdapter` (fokus Muse) |
| Proxy | sing-box sidecar | **tidak diadopsi** (ADR-007) |

> Kita tiru **mekanisme logika** (dispatch, routing, context, retry), bukan arsitektur desktop/JSON-nya.

---

## F1 — Model Account & lifecycle

**Verified:** `storage.rs` `AccountRecord` (baris 339–378).

Mekanisme referensi yang diadopsi:
- Pemisahan **identitas akun** (`provider_id`, `uuid`) dari **state auth** (`auth_state`, `auth_updated_at_ms`).
- **Quota snapshot** (`quota_text`, `quota_percent`, `quota_detail`) — status kuota dari provider, bukan klaim.
- **Cookie expiry** (`cookie_expires_at_ms`, `cookie_session_only`) — deteksi kedaluwarsa.
- **Egress binding** (`proxy_url`, `proxy_pool_id`, `timezone`) → dipetakan ke `egress_policy jsonb` kita (tanpa evasion).
- State auth enum `AuthState` (authenticated/logged_out/unknown) → `connection_status` kita.

**Desain kita:** `muse_accounts` + `secret_references` (ciphertext). Health check terpisah; status hanya berubah lewat transisi eksplisit (state machine `ARCH §6`), bukan inferensi kehadiran token.

---

## F2 — Model Room/Group

**Verified:** `storage.rs` `GroupChatRecord` (557–578), `GroupChatMessage` (524–553), `GroupMemberRole` (415–421), `GroupSharedSkill` (402–411), `GroupThreadBinding` (434–440), `GroupWorkflowMode` (423–430), `GroupReplyStatus` (387–398).

Field yang kita adopsi 1:1 ke skema kita:
- `members: Vec<AccountKey>` → `room_members`.
- `messages: Vec<GroupChatMessage>` → `messages` (id, role, sender, content, status, targets, hop_depth, media, pending_approval).
- `shared_context: String` → `rooms.settings.shared_context` atau tabel context.
- `shared_skills: Vec<GroupSharedSkill>` → `agent_version_skills` (kita naikkan ke versioned).
- `member_roles` → per-member role prompt (→ `room_members.member_role` + persona).
- `workflow_mode` (Parallel/Review/A2aRelay) → `tasks.execution_mode`.
- `max_relay_hops: u8` (default 2, clamp 1–3) → `agent_versions.fallback_policy` / `tasks` metadata.
- `thread_bindings` → thread/track ID per agent (kita: `messages.thread_id` + `task_runs.provider_request_id`).

**Status message** (dipakai utuh): `Queued → Sending → Streaming → WaitingApproval → Done | NeedsAuth | Error`.

---

## F3 — Mention routing & resolution

**Verified:** `session_manager.rs` `build_member_mention_tokens` (20487–20500), `parse_at_mentions` (20504–20560), `strip_routing_mentions` (20564–20647).

Mekanisme yang persis kita adopsi:
1. Token mention dibangun 3 varian per member: `{alias}({ProviderTag})`, `{Tag}:{alias}`, `{alias}`.
2. **Diurutkan terpanjang dulu** (`sort_by_key Reverse(chars.count)`) → match nama terpanjang lebih dulu.
3. `@all` / `@全体成员` / `@全体` / `@所有人` → broadcast semua eligible.
4. **ASCII boundary check** → mencegah false-positive (contoh verified test: `email test@m1.com` tidak trigger; `@same@gmail.com(Cue)` tetap match).
5. **`strip_routing_mentions`** → hapus token `@...` dari konten sebelum dikirim ke provider (agar agent tidak melihat routing mention).
6. Jika mention eksplisit tapi tak ada target valid → error "指定的 @成员当前未登录".

**Desain kita:** `mention resolver` di `application/rooms` (Go). Simpan `target_agent_id[]` hasil resolve di `messages.metadata` (bukan string mentah). Sama: broadcast `@team`, daftar eksplisit `@A @B`.

---

## F4 — Dispatch: Parallel / Review / A2A Relay

**Verified:** `send_group_message` (21603–21797), `run_group_member_turn_with_failover` (21800–21937), `run_group_review_pipeline` & `run_group_a2a_chain` (referensi di 21721–21762).

Mekanisme yang kita adopsi:
1. **User message + N "assistant" message (status Queued)** dibuat per target; `stage_label` untuk Review (`方案初稿` / `交叉评审` / `综合定稿`).
2. **Stagger 40ms** antar dispatch (anti thundering herd) + **semaphore 6** (`GROUP_MAX_CONCURRENT_WORKERS`).
3. **Mode dispatch**:
   - *Parallel (default)*: tiap target `run_group_member_turn_with_failover`.
   - *Review*: pipeline berurutan; hasil stage sebelumnya jadi context stage berikut.
   - *A2A Relay*: `run_group_a2a_chain` dengan `hop_depth` + `visited` set.
4. **Failover otomatis** (verified 21838–21897): jika member gagal → mark `cooldown` (120s) → bila `auto_channel` dan pesan masih kosong → pilih account lain, reassign `sender` + `targets`, retry.
5. **Message cap 120** per room (trim yang paling lama, 21704–21708).
6. Retry hanya untuk status `Error`/`NeedsAuth`.

**Desain kita:** `orchestration/dispatcher` (Go) membikin `task_runs` (child run) per target + outbox event; review = child-run berantai (`parent_run_id`); A2A = `task_runs` + `hop_count`/`visited` di metadata. Failover = `agent_account_bindings` fallback (bukan untuk evasi). Concurrency = workspace/agent/account caps.

---

## F5 — Prompt / Context builder (bagian terpenting)

**Verified:** build prompt di 22911–23076 (parallel branch 22915–22953; history+A2A branch 22955–23075).

Mekanisme persis:
- **Pemisahan system vs user** (ikut kebijakan prompt-injection kita).
- **System sections**: `[回答视角偏好]{role}` → `[背景资料]{shared_context}` → `[输出规范]{skills}` → `[阶段要求]{stage}`.
- **History**: `[上文纪要]` ambil maks 6 pesan terakhir berstatus `Done`, dipangkas (user → 200 char, assistant → sanitized), label `参考（speaker）`; urutan tertua→terbaru.
- **A2A**: `[接力标记说明]` sebut nama member lain yang boleh di-`@` untuk relay tambahan.
- **`[当前问题]`** + instruksi "jawab langsung, jangan ulang judul kurung".
- **Fingerprint sync** (`compute_group_knowledge_fingerprint` + `needs_full_sync`) → hanya inject ulang konteks penuh bila berubah; selain itu pakai "（请继续遵循…）".

**Desain kita:** ini blueprint `ContextBuilder` (`application/runtime`):
- ACL → role/shared-context/skills/version → history summary (budget) → current question.
- Token budget + `context_policy` (max_messages=max, dari `agent_versions.context_policy`).
- Konten untrusted (MCP/file) ditandai & dipisah (tidak masuk system).

---

## F6 — Account auto-routing (sticky + cooldown + quota)

**Verified:** `select_auto_channel_account_locked` (21381–21483), konstanta `AUTO_ROUTE_STICKY_MAX_USED_PCT=85`, `AUTO_ROUTE_COOLDOWN_MS=120_000` (42–44).

Mekanisme:
1. **Sticky**: pakai `group_channel_last_account` (akun terakhir per channel) bila tidak busy/tidak cooldown/kuota sehat (`sticky_ok`).
2. **Sorting kandidat**: `(in_cooldown, is_busy, quota.tier, effective_used_pct, last_assigned)` → pilih terbaik.
3. **Cooldown** setelah gagal (120s, hindari loop hammering akun error).
4. Sticky rasa quota: di atas 85% dianggap tidak `sticky_ok`.

**Desain kita (mode legitimate):** resolusi `primary` aktif → fallback (`priority`) saat `degraded`/`disconnected`; **cooldown** per-account setelah error (`last_error_at` + backoff). **Bukan** untuk menghindari quota/rate-limit — patuhi `Retry-After`, dan tampilkan status.

---

## F7 — Streaming & approval

**Verified:** `protocol_muse.rs` §5–§6 (lihat juga `MUSE_INTEGRATION_FEASIBILITY.md`).

Mekanisme:
- Stream event `delta.message_start`/`text_append`/`message_done`/`agent.status`/`tool.*`/approval.
- Settlement: `hard_deadline` 240s, `idle_deadline` 90→75s, `settle_deadline` 2s.
- Approval decide endpoint `POST /approvals/{id}/decide` (decision allow_once/deny/allow_always/deny_always + `always_scope`).

**Desain kita:** `run_events` (append-only) → WS `run.output.delta`; `approvals` (polymorphic) untuk human-in-the-loop; timeouts dari `agent_versions.timeout_seconds`.

---

## F8 — Redaction (observability)

**Verified:** `session_manager.rs` protocol-capture redaction (66–89): regex key sensitif `(cookie|authorization|x-csrf-token|csrf|password|passwd|apikey|api_key|secret|token|session_token|refresh_token|access_token|jwt|bearer)` → `***REDACTED***`; URL `secrets` di-ignore; body JSON direkursif redact.

**Desain kita (resmi di doc):** redaction di semua jalur (log/trace/event/usage). Tambah daftar key sensitif sebagai unit test (`COMPLETE_TEST_STRATEGY` SEC-05/06). Ini perbaikan #1 dari referensi (yang menyimpannya plaintext).

---

## F9 — Batas & konvensi nilai (diambil sebagai konstanta awal)

| Konstanta referensi | Nilai | Adopsi kita |
|---|---|---|
| `MAX_GROUP_MEMBERS` | 30 | `rooms` cap membership |
| `GROUP_MAX_CONCURRENT_WORKERS` | 6 | `workspace concurrency default` (config) |
| `REVIEW_INLINE_CHAR_LIMIT` / fallback | 1200 / 4500 | batas kompilasi review ke prompt berikutnya |
| `AUTO_ROUTE_COOLDOWN_MS` | 120s | backoff/cooldown account |
| `AUTO_ROUTE_STICKY_MAX_USED_PCT` | 85% | threshold quota "degraded" |
| message char limit | 4000 | validasi `POST /messages` |
| history summary | 6 pesan | `context_policy.max_messages` default |
| `max_relay_hops` default/clamp | 2 / 1–3 | `task` A2A constraint |

---

## F10 — Yang TIDAK kita adopsi (dan alasannya)

| Fitur referensi | Alasan tidak diadopsi |
|---|---|
| Proxy pool / sing-box / WireGuard import | ADR-007 anti-evasion; kita pakai `egress_policy` sah |
| Secret/cookie di JSON plaintext | Melanggar prinsip; kita: ciphertext di DB |
| `danger_accept_invalid_certs` / `curl -k` | Risiko MITM; kita selalu validasi TLS |
| Local CLI execution (`Command::new`) | Shell arbitrary dari konfigurasi; kita nonaktifkan stdio |
| in-process task (tanpa durable queue) | Task bisa hilang saat crash; kita durable outbox + lease |
| Browser fingerprint spoofing (sec-ch-ua fake) | Kita simpan header standar saja, tanpa klaim anti-detection |
| 7 provider sekaligus | Fokus Muse + OpenAI-compatible (P1) |

---

## 11. Mapping ke milestone kita

| Fitur | Milestone |
|---|---|
| F1 Account + F9 batas | M1 |
| F2 Room/Group + F3 Mention + F7.1 streaming | M2 |
| F4 Dispatch (parallel/review/A2A) + F5 context + F6 routing | M3 |
| F7.2 approval + F8 redaction | M3/M4 |
| Muse protocol (auth/Noise/chat) | M5 |

---

## 12. Kesimpulan

Seluruh mekanisme inti yang hendak kita adopsi **terverifikasi langsung dari kode** (bukan asumsi):
- Routing mention (longest-match + boundary + strip),
- Dispatch tiga mode + stage label + failover + cooldown,
- Context builder (system/user + history summary + fingerprint sync),
- Auto-routing (sticky + cooldown + quota tier),
- Redaction (regex key sensitif).

Yang membedakan versi kita: **web + Go + PostgreSQL + durable queue + secret di vault** — bukan desktop + Rust + JSON + plaintext. Ini selaras dengan seluruh deliverable Stage 1 (`COMPLETE_IMPLEMENTATION_PLAN.md`, `AGENT_RUNTIME_IMPLEMENTATION.md`, dst).

Referensi baris kode spesifik dapat dibuka ulang di `session_manager.rs`/`storage.rs` saat implementasi masing-masing task M2/M3.