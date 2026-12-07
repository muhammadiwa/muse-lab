# MCP GATEWAY IMPLEMENTATION — Muse Creative Lab

Spesifikasi teknis MCP server, tools, permissions, dan gateway security. MCP adalah **Tool Access Layer**. Discovery ≠ permission grant.

---

## 1. Komponen

| Komponen | Paket | Tanggung jawab |
|---|---|---|
| MCP Server Registry | `application/mcp` | CRUD server + health |
| MCP Client | `adapters/mcp/client` | koneksi ke server (http/sse/streamable_http/stdio) |
| Tool Discovery | `adapters/mcp/discovery` | list tools/resources/prompts dari server |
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

| Transport | Dukungan MVP | Catatan |
|---|---|---|
| HTTP | ✅ | egress control penuh |
| SSE | ✅ | stream events |
| Streamable HTTP | ✅ | setelah SDK/protokol mendukung |
| stdio | ⚠️ (default nonaktif) | hanya binary admin-installed/signed di isolated worker; MVP dapat menonaktifkan |

---

## 4. Tool permission model

Per workspace, per room, per agent, per user approval:

- **Deny-by-default**: tool baru discovered dengan `enabled=false`.
- Allowlist pada `agent_tool_bindings` (terikat `agent_version_id`).
- Scope: tool hanya bisa dipanggil dari run yang agent-nya ter-allowlist, dalam workspace yang sama.
- `approval_mode`: `never` | `auto` (policy) | `always` (human) — destructive/external side-effect wajib `always`.
- `limits`: `max_calls_per_run`, `max_concurrent`, `max_input_bytes`, `max_output_bytes`, `timeout_ms`.
- Explosion limit global (G-17): `max_calls_per_run` per run, `max_concurrent_mcp_invocations` per workspace.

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

- Credential server per workspace disimpan di vault (`secret_ref_id`).
- Tidak ada secret di request/response UI (masked hint saja).
- Rotate via `POST /vault/secrets/{id}/rotate`.
- Revoke pada disable/delete server.

---

## 8. Schema validation

- JSON Schema (draft yang didukung library) untuk input validation.
- Cap output size (`MCP_MAX_OUTPUT_BYTES`); truncate/error bila melebihi.
- Validasi input dilakukan sebelum authorisasi invocation dan sebelum eksekusi.

---

## 9. Invocation audit

Setiap invocation menyimpan: `workspace_id`, `run_id`, `agent_id`, `tool_id`, status, `input_redacted`/`output_redacted`, `duration_ms`, `error_code`, `trace_id`. Audit log terpisah mencatum actor + result.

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

- Discovery tidak otomatis memberikan izin eksekusi.
- stdio dinonaktifkan di MVP kecuali binary admin-installed yang diizinkan.
- Tool output dianggap untrusted; tidak dijadikan system instruction.
- Tidak ada egress yang menghindari provider enforce/rate-limit.