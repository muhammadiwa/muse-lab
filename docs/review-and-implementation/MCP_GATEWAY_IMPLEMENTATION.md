# MCP GATEWAY IMPLEMENTATION — Muse Creative Lab

Spesifikasi teknis MCP server, tools, permissions, dan gateway security. MCP adalah **Tool Access Layer**. Discovery ≠ permission grant.

---

## 1. Komponen

| Komponen | Paket | Tanggung jawab |
|---|---|---|
| MCP Server Registry | `application/mcp` | CRUD server + health |
| MCP Client | `adapters/mcpclient` | koneksi ke server (hanya streamable_http/http) |
| Tool Discovery | `application/mcp_client_usecase` | list tools dari server (resources/prompts belum didukung) |
| Tool Registry | `application/mcp` | katalog tool + schema + risk level |
| Tool Policy Engine | `application/mcp/policy` | deny-by-default, allowlist, approval, limits |
| Tool Broker | `application/mcp/executor` | eksekusi setelah authorization |
| Credential Vault | `adapters/vault` | simpan secret server |
| Invocation Audit | `application/mcp` | `tool_invocations` + audit |
| Egress Policy | `application/mcp/egress` | SSRF + DNS rebinding + allowlist |

---

## 2. Lifecycle

```mermaid
sequenceDiagram
  actor A as Admin
  participant R as Registry
  participant D as Discovery
  participant P as Policy
  participant B as Broker
  participant E as Egress
  A->>R: Register server metadata
  R->>E: Validate URL/transport + egress
  R->>R: Simpan credential ref ke vault
  R->>D: Connect + discover tools
  D-->>A: Tools (schema) — BELUM diizinkan
  A->>P: Enable tool (allowlist) + scope + approval mode
  Note over A,P: discovery TUDAK otomatis grant
  B->>P: Runtime minta invoke tool
  P->>P: schema + allowlist + approval + rate/timeout
  P->>E: egress check (SSRF/rebinding)
  E-->>B: allow → execute di isolated worker
  B-->>B: redact output + audit
```

---

## 3. Transport

| Transport | Dukungan aktual | Catatan |
|---|---|---|
| HTTP | ✅ | satu jalur JSON-RPC yang sama dengan Streamable HTTP |
| SSE | ❌ (transport) | transport legacy SSE ditolak klien; hanya framing SSE di atas Streamable HTTP yang diterima |
| Streamable HTTP | ✅ | satu-satunya jalur produksi; handshake `initialize`, `tools/list`, `tools/call` |
| stdio | ❌ | ditolak klien; tidak ada proses lokal yang dijalankan |

---

## 4. Tool permission model

Per workspace, per room, per agent, per user approval:

- **Deny-by-default**: tool baru discovered dengan `enabled=false`.
- Allowlist pada `agent_tool_bindings` (terikat `agent_version_id`).
- Scope: tool hanya bisa dipanggil dari run yang agent-nya ter-allowlist, dalam workspace yang sama.
- `approval_mode`: `never` | `auto` (policy) | `always` (human) — destructive/external side-effect wajib `always`.
- `limits` kanonik yang ditegakkan gateway: `max_calls` (batas panggilan per run untuk binding ini), `max_output` (cap byte output; default 64 KiB bila tidak di-set), `max_input_bytes` (cap byte argumen JSON; hanya bila di-set), `timeout_ms` (override timeout per binding; bila tidak di-set memakai timeout server), `allow_private_targets` (boolean). Kunci lama `max_calls_per_run`, `max_output_bytes`, `max_concurrent`, dan cap konkuren per workspace **tidak ditegakkan** dan tidak boleh diklaim aktif.
- Explosion limit yang ditegakkan saat ini hanya `max_calls` per run per binding.

---

## 5. Approval (polymorphic)

Tool invocation yang membutuhkan approval membuat record `approvals` dengan `resource_type='tool_invocation'`, `resource_id=<tool_invocations.id>`. Eksekusi dilanjutkan hanya setelah `approved`. (Terkait FINAL_DATABASE_DESIGN §2.7, G-03.)

---

## 6. Egress & SSRF control

- Default deny outbound destinations.
- Block: loopback (127.0.0.0/8, ::1), private (10/8, 172.16/12, 192.168/16), link-local (169.254/16, fe80::/10), multicast, cloud metadata IP (169.254.169.254, 100.100.100.200, azure adreslere).
- Exception hanya untuk endpoint internal yang dikelola dan di-allowlist eksplisit.
- Validate: scheme, hostname, DNS answer, redirect chain, port, certificate.
- **Revalidate DNS saat koneksi dibuat** (mitigasi DNS rebinding).
- Tidak ada shell command / stdio executable dari user input.
- Resource limits CPU/memory/time/output; kill child process on timeout.
- Tool output diperlakukan untrusted; sanitasi HTML/markdown; cegah prompt injection (tandai untrusted untuk context builder).

---

## 7. Credential management

- Credential server per workspace disimpan di vault (`secret_ref_id`), terenkripsi envelope.
- Tidak ada plaintext secret di response API; response hanya membawa `secret_ref_id` dan `has_secret`. Secret dikirim ke server MCP sebagai header sesuai `auth_mode` di `egress_policy` (allowlist kunci: `allowed_hosts`, `allow_local`, `auth_mode`, `auth_header`).
- Rotate via `PUT /mcp/servers/{serverId}/secret` (body: `secret`, `auth_mode`, `auth_header`). Rotasi tanpa mode mempertahankan mode yang sudah tersimpan; mode `none` tersimpan eksplisit dan tidak mengirim header apa pun.
- Endpoint dengan kredensial userinfo ditolak saat create/update server.
- Disable/delete server tidak menghapus secret vault; arsip server memblokir semua eksekusi lewat gateway.

---

## 8. Schema validation

- Validasi memakai subset JSON Schema internal: required, tipe primitif, panjang string, `pattern`, batas angka, enum, `items`, dan `additionalProperties`. Keyword `format` dan `$ref` diabaikan (permisif, tidak fail-closed).
- Input divalidasi terhadap `input_schema` katalog sebelum approval dan sebelum eksekusi; kegagalan dicatat `denied` dengan `error_code=schema_invalid` dan bukan pelanggaran policy.
- Output divalidasi terhadap `output_schema` bila terdaftar; kegagalan dicatat `failed` dengan `error_code=output_invalid`.
- Cap output size ditegakkan lewat limit binding `max_output` dengan default 64 KiB; lingkungan `MCP_MAX_OUTPUT_BYTES` tidak dibaca. Output diredaksi (kunci secret-shaped) sebelum disimpan dan diperlakukan untrusted.

---

## 9. Invocation audit

Setiap invocation menyimpan: `workspace_id`, `run_id`, `agent_id` (NULL untuk test manual), `tool_id`, `tool_call_id`, status, `input_redacted`/`output_redacted`, `duration_ms`, `error_code`, `violation`, `approval_id`, `trace_id`, `created_at`, `finished_at`. Audit log terpisah mencatat actor + result.

---

## 10. Test coverage minimal

| Lapis | Test |
|---|---|
| Unit | allowlist policy, approval matrix, schema validator, egress validator (IP classification), limit enforcement |
| Integration | discovery/invoke terhadap server test lokal, SSRF/dns-rebinding harness, vault encrypt/decrypt |
| Security | denyd-by-default, unauthorized invoke, malicious output sanitization, cross-tenant |

Rujukan detail: `COMPLETE_TEST_STRATEGY.md` (§5 & §6).

---

## 11. Batasan eksplisit

- Discovery tidak otomatis memberikan izin eksekusi. Tool baru masuk disabled; tool yang hilang dari server dinonaktifkan saat apply (tidak dihapus).
- Transport `sse` dan `stdio` tidak dijalankan klien.
- Approval yang sudah diberikan divalidasi ulang terhadap keadaan katalog terkini sebelum resume eksekusi.
- Tool output dianggap untrusted; tidak dijadikan system instruction.
- Tidak ada egress yang menghindari provider enforce/rate-limit.