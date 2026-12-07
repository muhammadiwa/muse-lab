# 05 — Agent Orchestration, Accounts, Rooms & MCP

## 1. Separation of concerns

### Account vs Agent vs Runtime
- **Account:** koneksi/identitas provider yang dikelola pengguna.
- **Agent:** persona dan konfigurasi kerja yang versioned.
- **Runtime:** eksekusi sementara satu task/run.
- **Room:** konteks kolaborasi dan membership.
- **Gateway:** policy enforcement dan dispatch.

Satu akun tidak otomatis sama dengan satu agent. Binding eksplisit menentukan agent boleh menggunakan akun mana. Hindari penggunaan paralel satu account session jika provider atau adapter tidak mendukung concurrency.

## 2. Agent configuration schema (conceptual)

```yaml
agent:
  slug: research
  display_name: R&D
  persona:
    title: Research & R&D Specialist
    objective: Research, analyze, validate assumptions, cite evidence
    system_instruction_ref: secretless-content-reference
  provider:
    key: muse
    model: provider-supported-model
    account_binding: primary
  execution:
    timeout_seconds: 900
    max_concurrency: 1
    retry:
      max_attempts: 2
      retryable_codes: [TEMPORARY_UNAVAILABLE, NETWORK_TIMEOUT]
  context:
    max_messages: 30
    max_files: 10
    include_room_summary: true
  tools:
    allow: [web_search, approved_docs_search]
    require_approval: [external_publish, destructive_action]
```

Ini contoh struktur konfigurasi, bukan kredensial atau jaminan model/provider tertentu.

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
 Streaming --> Running: tool/result event
 Running --> Succeeded
 Running --> Failed
 Running --> Cancelled
 Failed --> Queued: retry as new attempt
 Succeeded --> [*]
 Cancelled --> [*]
```

Langkah runtime:
1. Claim run lease.
2. Load immutable agent version, account binding, room membership, tools.
3. Validate permissions, quota, concurrency, provider health.
4. Build context snapshot dengan ACL dan budget.
5. Evaluate approval policy.
6. Call adapter; stream normalized events.
7. Tool calls melewati MCP gateway dan approval gate.
8. Persist events/output/usage.
9. Finalize state, release lease, update agent presence.

## 4. Multi-agent execution modes

### Parallel
- Dispatch ke beberapa agent independen.
- Hasil disimpan per child run.
- Aggregator dapat membuat ringkasan, tetapi harus mempertahankan attribution dan sumber.
- Gunakan batas concurrency workspace/account/provider.

### Sequential / Review
- Agent berikutnya menerima hasil agent sebelumnya yang telah disanitasi.
- Setiap stage adalah child step/run dengan status sendiri.
- Jika review gagal, workflow dapat meminta revisi dengan jumlah iterasi terbatas.

### A2A Relay
Envelope:

```json
{
  "message_id":"uuid",
  "correlation_id":"uuid",
  "task_id":"uuid",
  "room_id":"uuid",
  "sender_agent_id":"uuid",
  "recipient_agent_id":"uuid",
  "intent":"delegate|inform|review|result",
  "hop_count":1,
  "max_hops":4,
  "ttl_seconds":300,
  "payload_ref":"message-or-object-reference"
}
```

Rules:
- `hop_count` bertambah setiap relay; reject bila `hop_count > max_hops`.
- TTL wajib; pesan expired tidak boleh dieksekusi.
- Deduplicate `message_id`.
- Agent tidak boleh menaikkan permission penerima.
- Batasi fan-out dan jumlah child task.
- Jangan relay secret atau raw credentials.
- Loop detection berdasarkan correlation/task/agent chain.

## 5. Mention routing

Resolver mengenali mention berdasarkan registry room:
- `@Manager`: agent tertentu.
- `@team`: seluruh anggota aktif yang diizinkan.
- `@R&D @QA`: daftar agent eksplisit.

Jika mention ambigu, UI harus meminta pemilihan. Jangan melakukan dispatch hanya berdasarkan string nama yang tidak tervalidasi. Simpan target agent IDs pada message metadata setelah resolver.

## 6. Account lifecycle

- Create connection intent → official provider auth → callback/confirmation → store secret in vault → health check → connected.
- Refresh/reconnect hanya melalui mekanisme resmi provider.
- Health checker menggunakan interval yang wajar dan jitter; hindari polling agresif.
- Jika unauthorized/revoked, tandai `reconnect_required`; jangan mencoba login berulang otomatis.
- Disable memblokir dispatch baru; run aktif ditangani sesuai kebijakan cancellation.
- Unlink mencabut koneksi dan menghapus secret dari vault sesuai provider flow.
- Account failover hanya ke binding alternatif yang sudah diotorisasi dan tidak digunakan untuk menghindari quota/rate-limit. Jika provider meminta cooldown, patuhi dan tampilkan status.

## 7. Session isolation

Jika integrasi memerlukan browser session dan diizinkan:
- Satu profile/container terisolasi per account.
- Pisahkan cookie jar, local storage, cache, downloads, dan filesystem namespace.
- Permission browser minimal; matikan file access, camera, mic, clipboard kecuali diperlukan.
- Session tidak dibagikan antar-agent tanpa persetujuan eksplisit.
- Jangan mengekstrak cookie dari browser sistem pengguna.
- Pastikan cleanup saat unlink dan test kebocoran antar-profile.

MVP sebaiknya menggunakan API/provider-supported adapter terlebih dahulu. Browser automation adalah opsi terbatas dan memerlukan security review terpisah.

## 8. MCP Gateway

### Lifecycle
1. Admin memasukkan server metadata.
2. Validasi URL/transport dan kebijakan egress.
3. Simpan credential reference ke vault.
4. Connect/discover tools.
5. Admin review schema dan mengaktifkan tool tertentu.
6. Bind tool ke agent/workflow dengan permission.
7. Runtime mengirim tool invocation melalui gateway.
8. Gateway validasi schema, scope, approval, rate/timeout.
9. Execute di isolated worker; redact output; audit.

### Tool invocation policy
- Deny by default.
- Tool name dan server ID harus tercantum dalam allowlist agent.
- Input schema divalidasi.
- Timeout, max input/output size, max calls per run.
- Egress allowlist; block localhost/private/link-local/metadata endpoints kecuali deployment eksplisit mengizinkan server lokal yang dikelola admin.
- DNS resolve dan re-check redirect untuk mitigasi SSRF/rebinding.
- Tool output dianggap untrusted content; jangan diperlakukan sebagai system instruction.
- Aksi destructive/external publish memerlukan approval.

## 9. Workflow engine

Node MVP:
- `start`, `agent_task`, `mcp_tool`, `condition`, `approval`, `delay`, `transform`, `notify`, `end`.

Validation:
- Graph harus DAG kecuali loop eksplisit yang dibatasi.
- Semua reference node/agent/tool valid dan aktif.
- Credential/tool policy ada.
- Max nodes, max duration, max retries, max fan-out.
- Workflow version immutable setelah publish.

## 10. Prompt/context management

- System policy disimpan terpisah dari user-provided content.
- File, message, MCP output adalah untrusted input; gunakan delimiters/metadata.
- Context builder mengaplikasikan ACL, retention, summary, truncation, token budget.
- Simpan prompt version/hash dan referensi input untuk audit; raw prompt retention configurable.
- Jangan memasukkan credential atau data personal yang tidak diperlukan.
