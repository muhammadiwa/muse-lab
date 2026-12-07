# FEATURE ADOPTION ANALYSIS — Part 2 (Mekanisme Lanjutan)

Lanjutan `FEATURE_ADOPTION_ANALYSIS.md`. Bedah mekanisme referensi yang **belum** dibahas sebelumnya dan relevan untuk aplikasi kita. Semua terverifikasi dari kode (ref baris disertakan).

---

## F11 — Eksekusi satu turn agent + transport resolution

**Verified:** `run_group_member_turn` (23642), `resolve_member_transport_locked` (22589), `try_protocol_member_turn` (23104).

Mekanisme:
1. **Resolusi transport** per member: builtin provider → `WebView` (yang di dalamnya **coba protocol dulu**, fallback WebView); external → `OpenAiApi`/`LocalCli`.
2. **Status transisi turn**: `Sending` → `Streaming` → (`Done` | `Error`). Update state di-persist + di-emit live (`update_group_message_state`).
3. **Streaming live**: `mpsc::unbounded_channel` forward partial text → update message content (throttle 8 char / 40ms, sama seperti Muse stream).
4. **Locking & concurrency**: `group_member_locks` (per-member mutex) + `group_worker_semaphore` (6) + `in_flight_group_members` counter.

**Desain kita:**
- `ProviderAdapter` interface → `AgentExecutor` memanggil adapter sesuai `agent_versions.provider_key` (mock/muse/openai-compatible).
- Status run = `task_runs.status` (queued → running → streaming → succeeded/failed), mirror 1:1.
- Streaming → `run_events` + WS `run.output.delta`.
- Concurrency = `agent.max_concurrency` + `account_concurrency` + workspace cap (bukan semaphore 6 hardcode; tapi 6 jadi default awal).

---

## F12 — Review pipeline (sequential stages)

**Verified:** `run_group_review_pipeline` (25557–25696), konstanta `REVIEW_INLINE_CHAR_LIMIT=1200`, `REVIEW_FALLBACK_CHAR_LIMIT=4500`.

Mekanisme:
1. Stage 0: prompt "beri solusi awal lengkap + dasar/kunci".
2. Stage berikutnya: **kumpulkan ringkasan semua stage selesai** (`completed[]`), label `阶段N初稿`/`前稿（speaker）`.
3. Stage instruction:
   - `综合定稿` (stage terakhir) → "integrasikan + keluarkan kesimpulan final".
   - `交叉评审` (tengah) → "sebutkan celah, risiko batas, yang terlewat + saran perbaikan".
4. **Limit ukuran**: ringkasan ≤ 1200 char → inline; > 1200 → lampirkan sebagai file `review-stage-{N}.md` (fallback body dipotong 4500).
5. **Fail-fast**: tahap gagal → tandai semua stage setelahnya `Error ("前序评审阶段未完成")` → break.

**Desain kita:**
- `orchestration/review` dengan `task_runs` berantai (`parent_run_id`), tiap stage = child run.
- Stage instruction & "final integrate" → bagian `workflow_nodes`/`tasks.metadata`.
- Batas kompilasi (1200/4500) + lampiran `.md` untuk konteks panjang → `agent_versions.context_policy` + `files`.

---

## F13 — A2A relay chain (loop & hop control)

**Verified:** `run_group_a2a_chain` (25699–25875), `select_a2a_relay_targets` (25537–25555).

Mekanisme **persis** yang kita butuhkan untuk A2A:
1. `stage_hint = "A2A 接力第 {hop_depth} 跳"`.
2. Jalankan turn member → jika `reply_text` kosong → **berhenti relay**.
3. **`visited` set** (`active_visited`): push `actual_key`; saring kandidat yang sudah di `visited` → **loop prevention**.
4. Stop bila `hop_depth >= max_relay_hops.clamp(1,3)` (default 2).
5. Pilih **target relay berikutnya** dari `@mention` di dalam `reply_text` (reuse `parse_at_mentions`), **maks 2 per hop**, saring `speaker` & `visited`.
6. `relay_prompt = "请接力回应上一跳「{speaker}」的协作结果：\n{snippet(600 char)}"`.
7. Spawn **rekursif** ke hop berikutnya (assistant message baru, `hop_depth+1`, `next_visited`).

**Desain kita:**
- `A2ARouter` (sudah ada di `AGENT_RUNTIME_IMPLEMENTATION.md`): envelope `hop_count`/`max_hops`/TTL, `message_id` dedup, `visited` chain → persist ke `task_runs` metadata (`parent_run_id` + `hop_count`).
- Target relay dari `@mention` di hasil agent + cap fan-out (2).

---

## F14 — Approval model & human-in-the-loop

**Verified:** `DirectApprovalRequest`/`DirectApprovalOption` (storage.rs 495–520), auto-approve loop (4840–4910), `MAX_PROTOCOL_AUTO_APPROVALS=6`.

Mekanisme:
1. Approval event membawa: `provider`, `approval_id`, `conversation_id`, `dispatch_id`, `display_hint`, `message_revision`, `allow_always_scope`, `summary`, `options[]` (`label`, `decision`, `destructive`).
2. **Auto-approve guard** (yang TIDAK kita tiru penuh, tapi polanya dipakai untuk "auto policy"):
   - `dedup approval_id` (`seen_ids`) → cegah approve berulang.
   - `rounds >= 6` → stop auto; **embalikan ke user** (human approval).
   - merge `partial_text` antar round.
3. Decision: `allow_once` / `deny` / `allow_always`(+scope) / `deny_always` — `allow` dinormalisasi `allow_once`.

**Desain kita (lebih ketat):** `approvals` (polymorphic) + human-in-the-loop default. Auto-approve **hanya** untuk tool `approval_mode='auto'` non-destructive; destructive/external selalu `always` (human). Pola `seen_ids` + round cap + `merge partial` kita pakai untuk dedup & retry-safe.

---

## F15 — Sanitasi konteks & history

**Verified:** `sanitize_history_assistant_text` (22609), `sanitize_shared_context_for_prompt` (22672).

Mekanisme penting (sering terlewat, tapi krusial untuk kualitas):
1. **Strip frasa transient/status** dari history assistant (agar tidak mencemari prompt): `"工作中"`, `"正在思考"`, `"搜索中"`, `"Researching channels"`, `"Searching for …"`, dll.
2. **Strip refusal** (`"我不和其他账号的助手一起协作分工…"`) → hindari history berisi penolakan koordinasi.
3. **Truncate** history assistant → 240 char; shared context → 3000 char.
4. `sanitize_shared_context_for_prompt`: normalisasi `[本轮结论汇总…]` → `已有结论（议题：…）`, `- @xxx: …` → `- 观点N: …`.

**Desain kita:** `ContextBuilder` wajib punya "strip transient status + refusal + truncate" sebagai bagian `context_policy`. Ini nilai nyata agar multi-agent collaboration tidak rusak oleh status-text provider.

---

## F16 — Pembersihan teks balasan

**Verified:** `clean_extracted_reply_text` (22706) — strip prefix `"Gemini/ChatGPT/Claude/DeepSeek/Grok/Kimi 说/said/says …"`.

**Desain kita:** post-process hasil `ProviderAdapter.Execute` → normalize (buang prefix speaker, markup tools, dll). Disimpan sebagai `run.result_summary` / `messages.content` (format markdown bersih).

---

## F17 — Persistensi (atomic save + migrasi)

**Verified:** `save_store_atomic` (1876), `migrate_from_value` (768), `STORE_VERSION`.

Mekanisme (JSON referensi → kita pakai DB):
- **Atomic write** (write temp → rename) → tidak ada file setengah tertulis.
- **Versioned migration** (`version` + `migrate_from_value` normalisasi snake/camel + fields lama).
- `pending_cleanup` untuk removal bertahap.

**Desain kita:** PostgreSQL + migration versioned (golang-migrate/Atlas) + transactional outbox (kekuatan atomic). `pending_cleanup` → pola `deleted_at`/`archived_at` + job purge. Ini **perbaikan** dari JSON store (concurrency + indexing + RLS).

---

## F18 — Sync / backup & restore

**Verified (dari `REFERENCE_REPO_RESEARCH_REPORT.md` + `sync_bundle.rs`):** AES-256-GCM + PBKDF2-HMAC-SHA256 (120k iterasi), salt/nonce acak, bundel `.maam`, LAN/relay/WebDAV/Gist.

**Adopsi (selektif):**
- **Diadopsi:** format bundle terenkripsi (AES-GCM), restore `validate` dulu (jangan overwrite sebagian) — QA-017.
- **Tidak diadopsi:** export cookie/token di bundle default (risiko session recovery), relay worker, min-passphrase 4 (kita naikkan kekuatan).

**Desain kita:** `POST /backup/export` (non-secret default) + `POST /backup/restore/validate` + `POST /backup/restore` (encrypted, ADMIN only, konfirmasi eksplisit).

---

## Mapping ke milestone (diperbarui)

| Fitur | Milestone |
|---|---|
| F11 transport + turn + streaming | M2/M3 |
| F12 review pipeline | M3 |
| F13 A2A relay chain | M3 |
| F14 approval (human-in-the-loop) | M3/M4 |
| F15 sanitasi konteks | M3 (ContextBuilder) |
| F16 clean reply | M2/M3 |
| F17 persistensi (DB) | M0/M2 |
| F18 backup/restore | M6 |

---

## Kesimpulan Part 2

Mekanisme lanjutan yang sudah terverifikasi dan wajib diadopsi:
1. **Transport resolution** (protocol-first, fallback) → `ProviderAdapter` + `Capabilities`.
2. **Review pipeline** dengan stage instruction & kompilasi konteks (inline vs attachment).
3. **A2A relay** dengan `visited` set + `@mention`-driven target + hop cap.
4. **Approval** dengan dedup id + round cap + merge partial (tapi kita paksa human dulu).
5. **Sanitasi status/refusal** (nilai yang jarang didokumentasikan, tapi krusial untuk multi-agent).

Seluruhnya sudah dipetakan ke `AGENT_RUNTIME_IMPLEMENTATION.md`, `MCP_GATEWAY_IMPLEMENTATION.md`, dan `COMPLETE_IMPLEMENTATION_PLAN.md` (M0–M7).