# REFERENCE REVERSE-ENGINEERING — CONSOLIDATED (Single Source of Truth)

Satu dokumen konsolidasi seluruh mekanisme repo referensi `D:\Project\multi-agent-manager` yang relevan diadopsi ke Muse Creative Lab. **Ini menggantikan pembacaan terpecah** di `MUSE_INTEGRATION_FEASIBILITY.md`, `FEATURE_ADOPTION_ANALYSIS*.md`. Semua terverifikasi dari kode (ref baris), dipetakan ke implementasi Go + milestone.

> Cara pakai: cari fitur → lihat "Mekanisme (verified)" → implementasikan mengikuti "Desain kita".

---

## Tabel induk: seluruh mekanisme teridentifikasi

| ID | Mekanisme | Verified (file:baris) | Desain kita (Go/DB) | Milestone |
|---|---|---|---|---|
| **F1** | Model akun: `provider_id`+`uuid`, `auth_state`, `quota_text/percent/detail`, `cookie_expires_at_ms`, egress | storage.rs:339 | `muse_accounts` + `secret_references` (ciphertext) | M1 |
| **F2** | Model room: members, messages, `workflow_mode`, `max_relay_hops`, `shared_context/skills/roles`, `thread_bindings` | storage.rs:387,524,557 | `rooms`, `messages`, `room_members`, `agent_version_skills` | M2 |
| **F3** | Status message enum `Queued→Sending→Streaming→WaitingApproval→Done/NeedsAuth/Error` | storage.rs:387 | `task_runs.status` + `messages.status` | M2 |
| **F4** | Mention: 3 token varian, longest-match, `@all`, ASCII boundary, strip-before-send | session_manager:20487–20647 | `mention resolver` (Go) | M2 |
| **F5** | Dispatch: user+assistant queued, `stage_label`, stagger 40ms, semaphore 6 | session_manager:21603–21797 | `orchestration/dispatcher` + outbox | M3 |
| **F6** | Review pipeline: stage `方案初稿/交叉评审/综合定稿`, kompilasi 1200 inline/4500 file | session_manager:25557 | `orchestration/review` child runs | M3 |
| **F7** | A2A relay: `visited` set, `@mention` target, `hop_depth`<clamp(1–3), cap fan-out 2, snippet 600 | session_manager:25699 | `A2ARouter` + `hop_count` metadata | M3 |
| **F8** | Context builder: system/user terpisah, `[背景资料]/[输出规范]/[阶段要求]`, history 6 | session_manager:22911 | `ContextBuilder` + `context_policy` | M3 |
| **F9** | Knowledge fingerprint → `needs_full_sync` | session_manager:20661 | `config_hash` + delta context | M3 |
| **F10** | Auto-routing: sticky+cooldown 120s+quota tier (85%) | session_manager:21381 | primary/fallback + backoff | M3 |
| **F11** | Transport resolution: protocol-first fallback WebView; external→API/CLI | session_manager:22589 | `ProviderAdapter` + `Capabilities` | M2/M5 |
| **F12** | Single turn: `Sending→Streaming→Done/Error`, streaming mpsc | session_manager:23642 | `AgentExecutor` + `run_events` + WS delta | M2/M3 |
| **F13** | Failover otomatis: cooldown + reassign sender + retry (auto-channel) | session_manager:21800 | account fallback (`agent_account_bindings`) | M3 |
| **F14** | Approval model: `{id, summary, options[], destructive, revision, scope}` | storage.rs:495 | `approvals` polymorphic | M3/M4 |
| **F15** | Approve guard: dedup id + round cap 6 + merge partial | session_manager:4840 | idempotent decide + round cap | M3/M4 |
| **F16** | **Bahaya klasifikasi**: keyword delete/logout/payment/subscribe/password + `secretId` → TIDAK auto-approve | session_manager:4735 | `approval_mode=always` utk destructive | M3/M4 |
| **F17** | Sanitasi status/refusal (`"正在思考"`…, `"我不和其他账号…"`), truncate 240/3000 | session_manager:22609,22672 | `ContextBuilder` sanitize | M3 |
| **F18** | Clean reply prefix `Gemini/ChatGPT/Claude… 说/said/says` | session_manager:22706 | post-process `Execute` | M2/M3 |
| **F19** | **Login/cookie**: manual import `raw_cookies` + WebView login; guard label `manager` | lib.rs:62,119,133 | `POST /accounts/connect` cookie → ciphertext DB | M5 |
| **F20** | Direct chat: 20000 char, 3 file×10MB, auth-gate, thread/topic, cap 80 | session_manager:11793 | room 1-member + `messages.thread_id` | M2 |
| **F21** | Direct prompt: history 6×600 + "承接语境" | session_manager:11280 | `ContextBuilder` direct mode | M2 |
| **F22** | Auth skill error: `NeedsAuth` vs `Error` vs fallback vs approval | session_manager:23104 | `needs_auth`/`waiting_approval`/`failed` | M2/M5 |
| **F23** | Central state+emit (atomic save + seq monotonic) | session_manager:22226,5444 | transaksi + outbox + event `sequence` | M2 |
| **F24** | Media: inline ≤350KB data URL, upload chunk 512KB, extract dari markdown | session_manager:11793; protocol_muse:1310 | `files` + presign + checksum | M6 |
| **F25** | Validasi input (nama 32, msg 4000/20000, attach, history 120/80) | beragam | validasi handler `POST /rooms`/`/messages` | M2 |
| **F26** | OpenAI API turn: SSE `data:` parse, JSON fallback, 120s timeout | group_transport:175 | `adapters/providers/openai` | M1(P1) |
| **F27** | Local CLI turn: `Command`, stdin/stdout stream, kill 120s | group_transport:364 | **TIDAK diadopsi** (shell arbitration) | — |
| **F28** | `merge_protocol_reply_text` (merge antar approval round) | session_manager:4707 | merge partial di `run_events` | M3 |
| **F29** | Eligibility: `auth_state==Authenticated` + cookie valid + provider enabled | session_manager:20368 | `connection_status` + health gate | M1/M5 |
| **F30** | Notifikasi saat reply `Done` (`notify_ai_reply`) | session_manager:22263 | `notifications` + WS `notification.created` | M6 |
| **F31** | Cookie expiry refresh job | session_manager:19975 | health-check scheduler (jitter) | M5 |
| **F32** | Muse auth+Noise+chat (Hatch protocol) | protocol_muse.rs (penuh) | `MuseProviderAdapter` (detail di `MUSE_INTEGRATION_FEASIBILITY.md`) | M5 |

---

## Temuan keamanan paling penting (buat approval system kita)

`is_dangerous_protocol_approval` (session_manager:4735) — **danger class** yang WAJIB human approval, bisa dijadikan default rule kita:

- **Sinyal hard**: option decision berbentuk JSON `{...}` atau mengandung `secretId`.
- **Keyword CJK**: 删除 移除 注销 清空 退出登录 退出账户 支付 付款 购买 订阅 充值 转账 密码 更改邮箱 停用 封禁 银行卡 信用卡.
- **Keyword EN**: delete remove logout sign out payment purchase billing checkout subscribe charge transfer password deactivate "reset account" card_fill "credit card".

`pick_protocol_auto_approve_decision` → danger → `None` (harus human). Rule kita: `approval_mode` default `always` untuk destructive/external side-effect; `auto` hanya non-destructive.

---

## Konstanta awal (diadopsi sebagai default)

| Konstanta | Nilai | Pakai di |
|---|---|---|
| `MAX_GROUP_MEMBERS` | 30 | cap `room_members` |
| `GROUP_MAX_CONCURRENT_WORKERS` | 6 | default workspace concurrency |
| `REVIEW_INLINE/_FALLBACK_CHAR_LIMIT` | 1200 / 4500 | review compile |
| `AUTO_ROUTE_COOLDOWN_MS` | 120000 | account backoff |
| `AUTO_ROUTE_STICKY_MAX_USED_PCT` | 85 | quota degraded threshold |
| msg char limit | 4000 / 20000 | validasi |
| history summary / direct | 6 / 6 (snippet 600) | `context_policy` |
| `max_relay_hops` | 2 (clamp 1–3) | A2A constraint |
| attachment | 3 × 10MB | `files` limit |
| `MAX_PROTOCOL_AUTO_APPROVALS` | 6 | approve round cap |

---

## Referensi keputusan

- **Cookie capture web = manual import** (`raw_cookies`) — bukan WebView/iframe (F19).
- **Tidak diadopsi**: proxy/sing-box, secret plaintext JSON, TLS-disable (`curl -k`), Local CLI shell (F27), fingerprint spoofing (F20 `sec-ch-ua` hanya header standar).
- **Ditingkatkan**: secret/cookie → ciphertext di DB (envelope); task in-process → durable outbox+lease; JSON store → PostgreSQL.

---

## Milestone terkait (final)

| Milestone | Fitur |
|---|---|
| M0 | foundation (F23 pola persist, db, auth) |
| M1 | F1, F29, F26, F31 |
| M2 | F2, F3, F4, F11, F12, F20, F21, F22, F25, F23 |
| M3 | F5–F10, F13–F18, F28 |
| M4 | F14–F16 (MCP/approval) |
| M5 | F19, F22, F29, F31, F32 |
| M6 | F24, F30 |

**Status: ANALISIS REFERENSI SELESAI.** Tidak ada mekanisme inti yang tersisa. Dokumen ini adalah sumber rujukan tunggal untuk implementasi; detail protokol Muse ada di `MUSE_INTEGRATION_FEASIBILITY.md`.