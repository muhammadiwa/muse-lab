# AGENT RUNTIME IMPLEMENTATION — Muse Creative Lab

Spesifikasi teknis agent runtime, provider abstraction, session isolation, orchestration, dan A2A. Implementasi **provider-independent**: orchestration tidak boleh bergantung langsung pada Muse.

---

## 1. Prinsip identitas

> **Account ≠ Agent ≠ Runtime.** Account adalah koneksi provider. Agent adalah persona/konfigurasi yang versioned. Runtime adalah eksekusi satu run.

Aturan pemisahan identitas pada provider call (G-14):
- Saat adapter memanggil provider atas nama sebuah account, **agent identity** (persona, system_instruction, tool policy) diinjeksi sebagai **system prompt/developer message** untuk eksekusi tersebut.
- **Account identity** (session, cookie, auth token) adalah material koneksi yang dipegang adapter/vault.
- Keduanya tidak boleh tercampur: satu account dapat dipakai banyak agent (sesuai concurrency policy), dan satu agent dapat memakai banyak account (primary/fallback), tetapi tiap eksekusi memakai **satu (account, agent_version)** yang eksplisit dan tercatat.

---

## 2. Provider abstraction

```go
// ports/provider.go
type Capabilities struct {
    SupportsStream      bool
    SupportsToolCalls   bool
    SupportsCancel      bool
    SupportsHealthCheck bool
    MaxConcurrencyHint  int
}

type ProviderAdapter interface {
    ProviderKey() string
    Capabilities(ctx context.Context) (Capabilities, error)
    Connect(ctx context.Context, input ConnectInput) (ConnectionMetadata, SecretMaterial, error)
    HealthCheck(ctx context.Context, account Account) (HealthResult, error)
    Execute(ctx context.Context, req ExecuteRequest) (ExecutionStream, error)
    Cancel(ctx context.Context, executionID string) error
    Disconnect(ctx context.Context, account Account) error
}
```

Kontrak kejadian eksekusi (normalisasi lintas provider):

```go
type ExecutionStream interface {
    // Next mengembalikan event ter-normalisasi hingga stream selesai
    Next(ctx context.Context) (ExecutionEvent, error)
}

type ExecutionEventKind string

const (
    EventMeta        ExecutionEventKind = "meta"         // metadata provider
    EventToken       ExecutionEventKind = "token"        // output delta
    EventToolCallReq ExecutionEventKind = "tool_call_req" // request tool (harus approve/policy)
    EventToolResult  ExecutionEventKind = "tool_result"  // hasil tool
    EventStatus      ExecutionEventKind = "status"       // progress/status
    EventDone        ExecutionEventKind = "done"         // selesai + usage
    EventError       ExecutionEventKind = "error"        // error terklasifikasi
)
```

### Implementasi yang wajib ada

| Komponen | Paket | Keterangan |
|---|---|---|
| `ProviderAdapter` interface | `ports/provider` | kontrak tunggal |
| `MockProvider` | `adapters/providers/mock` | deterministik; simulasikan stream, tool call, delay, error, cancel |
| `MuseProviderAdapter` | `adapters/providers/muse` | hanya jalur resmi/didukung; `Capabilities` melaporkan keterbatasan |
| `ProviderRegistry` | `application/providers` | peta `ProviderKey → adapter` |
| `AccountBindingService` | `application/accounts` | resolusi primary/fallback, concurrency, health |
| `SessionManager` (opsional) | `adapters/providers/session` | ditangguhkan (ADR-011) |
| `TaskDispatcher` | `application/orchestration` | persist → outbox |
| `WorkerPool` | `worker` | claim lease, bounded pool |
| `AgentExecutor` | `application/runtime` | orchestrasi Execute + tool loop |
| `A2ARouter` | `application/orchestration/a2a` | envelope + hop/TTL/dedupe |
| `ContextBuilder` | `application/runtime` | ACL + token budget + summary |
| `ExecutionTracer` | `application/runtime` | emit run_events + trace |

---

## 3. Agent runtime lifecycle

```mermaid
stateDiagram-v2
  [*] --> Queued
  Queued --> Validating
  Validating --> WaitingApproval: policy requires approval
  WaitingApproval --> Queued: approved
  WaitingApproval --> Cancelled: rejected/expired
  Validating --> Running: policy passed
  Running --> Streaming
  Streaming --> Running: tool result event
  Running --> Succeeded
  Running --> Failed
  Running --> Cancelled
  Failed --> Queued: retry (new attempt)
  Succeeded --> [*]
  Cancelled --> [*]
```

Langkah `AgentExecutor` per run:

1. Claim lease (atomic) + renew heartbeat.
2. Load immutable `agent_version`, account binding (primary aktif), room membership, tool bindings.
3. Validate: permission, quota, concurrency cap (workspace/agent/account), provider health.
4. Build context snapshot (ACL + budget).
5. Evaluate approval policy (`waiting_approval` bila perlu).
6. Invoke `adapter.Execute`; stream event ter-normalisasi.
7. Tool call request → **MCP Gateway** + approval gate (jangan langsung eksekusi).
8. Persist incremental events/output/usage via outbox (urutan terjaga per run).
9. Finalize state; release lease; update agent presence (heartbeat saja, bukan klaim kapasitas).

---

## 4. Concurrency & account affinity

- `workspace_concurrency` dan `agent.max_concurrency` dan `account_concurrency` (default 1 untuk provider yang tidak mendukung sesi paralel).
- Resolusi account: gunakan binding `primary` aktif; bila failed → `fallback` sesuai `fallback_policy` dan `priority`.
- Failover **bukan** untuk menghindari quota/rate-limit; hanya ke binding alternatif yang sudah diotorisasi dengan alasan yang sah (unavailable/degraded), dan patuhi cooldown provider.
- Batalkan konteks pada cancel; persisten cancellation request agar crash-safe.

---

## 5. Multi-agent execution modes

### Parallel
- Dispatch N child run independen ke beberapa agent.
- Hasil disimpan per child run; aggregator membuat ringkasan dengan **attribution** yang dipertahankan.

### Sequential / Review
- Setiap stage adalah child run dengan status sendiri; hasil stage sebelumnya (sanitized) menjadi context stage berikutnya.
- Review gagal → revisi dengan iterasi terbatas (`max_revision`).

### A2A Relay
Envelope `A2AMessage` (JSON yang dipersisten, bukan hanya in-memory):

```json
{
  "message_id": "uuid",
  "correlation_id": "uuid",
  "task_id": "uuid",
  "room_id": "uuid",
  "sender_agent_id": "uuid",
  "recipient_agent_id": "uuid",
  "intent": "delegate|inform|review|result",
  "hop_count": 1,
  "max_hops": 4,
  "ttl_seconds": 300,
  "payload_ref": "message-or-object-reference"
}
```

Aturan `A2ARouter`:
- `hop_count` naik tiap relay; reject bila `> max_hops`.
- TTL wajib; pesan expired tidak dieksekusi.
- Dedupe `message_id`.
- Agent tidak boleh menaikkan permission penerima.
- Fan-out & jumlah child task dibatasi.
- Jangan relay secret/raw credential.
- Loop detection: simpan chain `(correlation_id, task_id, agent_id)`; tolak bila agent sudah ada di chain.

---

## 6. Context building & prompt policy

1. Resolve ACL room/task.
2. Load immutable `agent_version` + skill (versioned) + system instruction.
3. Load hanya permitted room context + file reference (bukan seluruh history).
4. Terapkan `context_policy` (max_messages, max_files, include_room_summary).
5. Token budget + truncation; simpan `config_hash` + input reference untuk audit.
6. System policy terpisah dari user/tool content; MCP output ditandai untrusted.
7. Tidak memasukkan credential/PII yang tidak perlu.

---

## 7. Retry, timeout, cancellation

- Klasifikasi error: **transient** (network timeout, 503) vs **permanent** (unauth, policy denied, malformed).
- Retry hanya transient; exponential backoff + jitter + max attempts (default 3).
- `Retry-After` dari provider dihormati; tidak ada account/IP rotation untuk evasi.
- Timeout per run (`timeout_seconds`) dan per-request; cancel via context.
- Dead-letter setelah attempts habis; operator inspect + replay.

---

## 8. Persistensi & observability

- Setiap transisi state dipersist **sebelum** emit event eksternal (outbox).
- Trace ID end-to-end: `api → outbox → worker → adapter/mcp`.
- Usage dicatat saat `EventDone` (input/output units, est. cost).
- Redaction: credential/cookie/PII tidak pernah masuk `run_events`, `messages.content`, log, atau usage.

---

## 9. Test coverage minimal

| Lapis | Test |
|---|---|
| Unit | state machine task/run, A2A hop/TTL/loop, mention resolver, retry classification, context budget |
| Integration | mock provider stream, worker lease/claim, outbox dedup, cancel mid-stream |
| E2E | 4-agent collaboration (Scenario 5), failure recovery (Scenario 8) |

Rujukan test detail: `COMPLETE_TEST_STRATEGY.md`.

---

## 10. Batasan eksplisit (jangan diklaim sebagai fitur)

- Integrasi Muse hanya jalur resmi/didukung; bila tidak tersedia → status `unsupported`/`manual_interaction`, jangan mengarang endpoint.
- Browser automation **ditangguhkan** (ADR-011); session isolation full diimplementasikan hanya setelah security review terpisah.
- "Agent sedang berpikir"/kapasitas tak terbatas tidak boleh diklaim dari heartbeat.
- Tidak ada eksekusi shell/URL arbitrer dari prompt agent.