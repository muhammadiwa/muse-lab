# TRACEABILITY MATRIX — Muse Creative Lab

Mapping: Requirement → Design → Database → API → Implementation Task → Test Case → Acceptance Criteria.

---

## 1. Requirement → Task → Test

| # | Requirement (PRD) | Design (07) | DB table | API | Task ID | Test | AC |
|---|---|---|---|---|---|---|---|
| R-01 | Dashboard KPI + presence | §5.1 | agents, run_events, muse_accounts | `/dashboard/*` | M1-07/10 | QA-001, E2E-01 | Dashboard data backend |
| R-02 | Agent CRUD + versioning | §5.2 | agents, agent_versions | `/agents/*` | M1-05/09 | unit state, E2E-02 | versi immutable |
| R-03 | Multi-account | §5.3 | muse_accounts, secret_references | `/accounts/*` | M1-03/08, M5 | QA-007, E2E-03 | health + no secret |
| R-04 | Agent Room | §5.4 | rooms, room_members | `/rooms/*` | M2-05/07 | E2E-04 | membership |
| R-05 | A2A communication | §5.5 | messages, task_runs | `/messages`, `/tasks` | M3-03 | QA-011/012 | hop/TTL |
| R-06 | MCP integration | §5.6 | mcp_servers, mcp_tools, agent_tool_bindings, tool_invocations | `/mcp/*` | M4-* ✅ (jalur streamable_http) | QA-008/009, E2E-06 | deny-by-default; transport sse/stdio tidak dijalankan klien |
| R-07 | Gateway/Orchestrator | §5.7 | task_runs, agent_account_bindings | `/gateway/*` | M2/M3 | RACE-*, E2E-05 | dispatch policy |
| R-08 | Workflow | §5.8 | workflows, workflow_versions/nodes/edges/runs | `/workflows/*` | M6-02/03 | QA-018, E2E-07 | DAG valid |
| R-09 | Logs & Monitor | §5.9 | run_events, audit_logs, usage_records | `/logs`, `/usage/*` | M6-04/07 | QA-015, E2E-10 | redaction |
| R-10 | Settings | §5.10 | workspaces.settings | `/settings`, `/backup/*` | M6-08 | QA-017 | backup |
| R-11 | Task inbox | (ditambah) | tasks | `/tasks` | M2-03 | RACE-02 | idempotency |
| R-12 | Approval center | (ditambah) | approvals (polymorphic) | `/approvals/*` | M3-05/08 | E2E-09, SEC-16 | human-in-the-loop |
| R-13 | Persona & Skills | (ditambah) | agent_versions, agent_skills, agent_version_skills | `/personas`, `/skills` | M1 (ext) | unit | versioned |
| R-14 | Knowledge base | (P2) | files | `/files/*` | M6 (P1) | SEC-13 | checksum |
| R-15 | Secret vault | (ditambah) | secret_references | `/vault/secrets/*` | M1-02 | QA-015, SEC-05/06 | masked/rotate |
| R-16 | Network/proxy | Security §6 | muse_accounts.egress_policy, mcp_servers.egress_policy | — | M4-04 | QA-009, SEC-07/08 | fail-closed |
| R-17 | Notification center | (ditambah) | notifications | `/notifications/*` | M6-05 | unit | mark read |
| R-18 | Usage/quota | (ditambah) | usage_records | `/usage/*` | M6-05 | unit | group-by |

---

## 2. Security requirement → control → test

| Security requirement | Control | Test |
|---|---|---|
| Cross-tenant isolation | tenant scope + composite FK + RLS | QA-001/002, SEC-01 |
| No plaintext secret | vault + redaction | QA-015, SEC-05/06 |
| Deny-by-default MCP | gateway policy | QA-008, SEC-04 |
| SSRF/DNS rebinding prevention | egress validator | QA-009, SEC-07/08 |
| Anti-evasion (no IP rotation/CAPTCHA) | ADR-007 + policy | doc review (M5/M7) |
| Durable task/run | outbox + lease + idempotency | QA-003/005/006, RACE |
| Tool invocation audit | tool_invocations + audit_logs | SEC-04 |
| Prompt injection defense | untrusted marking | SEC-12/13 |
| Backup confidentiality | encrypted bundle | QA-017, SEC-15 |

---

## 3. Acceptance criteria → E2E scenario mapping

| AC (PRD §7) | Scenario |
|---|---|
| Buat workspace/agent/account/room/task/mcp/workflow | E2E-01..07 |
| Agent hanya pakai account/tools yang diizinkan | E2E-03/06 |
| Task tidak hilang saat restart | E2E-08 |
| Pesan/status realtime + durable | E2E-10 |
| Secret tidak pernah muncul | SEC-05/06 |
| Lihat siapa/apa/kapan | audit (M0-09) |
| Workflow tak publish bila DAG invalid | QA-018, E2E-07 |
| Mutasi sensitif menghasilkan audit | M0-09 (foundation) |

---

## 4. Ketersediaan lengkap (fingerprint status)

| Area | Lengkap? | Catatan |
|---|---|---|
| Requirement FR → AC | Parsial | 8 modul pendukung butuh AC lebih detail (lihat MASTER_AUDIT §4) |
| Design → backend | Parsial | layar pendukung belum ada (G-05/G-10) |
| DB → kebutuhan bisnis | Lengkap | setelah perbaikan FINAL_DB |
| API → consumer | Lengkap | setelah tambahan FINAL_API |
| Backend → test | Lengkap | setelah COMPLETE_TEST_STRATEGY |

---

Catatan: matrix ini adalah **living artifact**; tambah baris saat requirement baru atau task baru muncul selama implementasi.