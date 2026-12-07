# COMPLETE TEST STRATEGY — Muse Creative Lab

Strategi pengujian menyeluruh: piramida test, framework, test matrix, skenario E2E, security test, concurrency/race, performance tier, dan release gate.

---

## 1. Testing pyramid

```mermaid
flowchart TB
  E2E[E2E / UAT - sedikit] 
  CI[Component & Contract]
  INT[Integration]
  UNIT[Unit - dominan]
  SA[Static Analysis - dasar]
  E2E --> CI --> INT --> UNIT --> SA
```

| Layer | Proporsi | Framework |
|---|---|---|
| Static analysis | Selalu | Go: `golangci-lint`, `go vet`; React: `eslint`, `tsc --noEmit`, `prettier` |
| Unit | Dominan | Go: `testing` + `testify`/`gomock`; React: `vitest` + `@testing-library/react` |
| Integration | Sedang | Go: `testcontainers-go` (postgres, redis), httptest |
| Contract | Sedang | API: OpenAPI + `oapi-codegen` validation; MCP: schema-driven |
| Component | Sedang | React: `@testing-library` per component |
| E2E | Sedikit | `Playwright` |
| Security | Terpisah | `gosec`, `govulncheck`, dependency scan, `zaproxy`/manual |
| Performance | Terpisah | `k6` / custom load harness |

---

## 2. Unit test coverage minimal

| Domain | Kasus |
|---|---|
| Domain entities | invariant value object, validasi |
| State machines | agent, task, run, account, workflow transitions |
| Agent lifecycle | draft→ready→idle↔busy dsb. |
| Task lifecycle | draft→queued→running→selesai |
| Account binding | primary/fallback deterministik, concurrency |
| Permission validation | RBAC + resource-level |
| Mention routing | `@agent`, `@team`, daftar, ambiguity |
| A2A | TTL, hop limit, dedup, loop |
| Retry classification | transient vs permanent |
| Timeout/сancel | context cancellation |
| Workflow DAG | cycle detection, node validation |
| MCP allowlist | deny-by-default, approval matrix |
| Secret redaction | mask credential di log/event |
| Context builder | token budget, truncation, ACL |

---

## 3. Integration test coverage

| Integrasi | Kasus |
|---|---|
| PostgreSQL | migrasi (clean + previous), constraint, RLS |
| Redis | stream, rate counter, outage behavior |
| DB transaction | outbox atomic, multi-row state transition |
| Worker queue | outbox publish/consume, dedup |
| Worker lease | claim, renew, recovery |
| Vault | encrypt/decrypt/rotate |
| Provider adapter | mock contract (execute/stream/cancel) |
| MCP | discovery + invoke terhadap lokal test server |
| WebSocket | ticket + subscription auth + reconnect |
| Object storage | presign, checksum (bila dipakai) |

---

## 4. End-to-end test scenarios

| # | Scenario | Expected result |
|---|---|---|
| E2E-01 | Workspace onboarding | login → create ws → dashboard |
| E2E-02 | Agent creation | create → persona → provider → bind account → version → ready |
| E2E-03 | Multi account | add → auth resmi → health → bind → status |
| E2E-04 | Agent room | create room → add agents → task → hasil |
| E2E-05 | Multi-agent collaboration | Manager → R&D → Product → QA review → final |
| E2E-06 | MCP integration | register → discover → allowlist → invoke → audit |
| E2E-07 | Workflow automation | create → validate DAG → publish → execute → inspect |
| E2E-08 | Failure recovery | worker crash → lease exp → claim → lanjut tanpa duplikat |
| E2E-09 | Approval | request → pending → approve/reject → execution |
| E2E-10 | Monitoring | run → events → dashboard update → trace dibuka |

---

## 5. Security test case (expected result + evidence)

| ID | Kasus | Expected result | Evidence |
|---|---|---|---|
| SEC-01 | Cross-tenant data access | 403/404, no leakage | log sudah terfilter |
| SEC-02 | IDOR (resource id tenant B) | Denied | audit denied |
| SEC-03 | Unauthorized agent access | Denied | policy log |
| SEC-04 | Unauthorized MCP invocation | Denied + audited (QA-008) | invocation status denied |
| SEC-05 | Credential leakage (API/log/UI) | Tidak muncul (QA-015) | grep redaction |
| SEC-06 | Secret in logs | Redacted | log sample |
| SEC-07 | SSRF (loopback/private/metadata) | Blocked (QA-009) | egress validator |
| SEC-08 | DNS rebinding | Blocked | recheck DNS |
| SEC-09 | SQL injection | Parameterized; no error | input fuzz |
| SEC-10 | XSS (message/tool output) | Sanitized | render test |
| SEC-11 | CSRF | Token validasi | replayed request ditolak |
| SEC-12 | Prompt injection (MCP/file output) | Untrusted marked; no tool grant | policy test |
| SEC-13 | Malicious MCP output (huge/binary) | Truncated/untrusted | output cap |
| SEC-14 | WebSocket unauthorized subscription | Denied | subscription auth |
| SEC-15 | Backup data exposure | Encrypted; restore validate (QA-017) | bundle no plaintext |
| SEC-16 | Broken access control (role escalation) | Denied | RBAC test |

---

## 6. Concurrency & race condition test

| ID | Kasus | Expected |
|---|---|---|
| RACE-01 | Multiple agents execute simultaneously | Tanpa cross-account leakage |
| RACE-02 | Duplicate task dispatch (same idempotency key) | Satu task (QA-003) |
| RACE-03 | Duplicate queue delivery | Tanpa duplicate side effect (QA-006) |
| RACE-04 | Multiple workers claim same task | Satu worker menang (lease atomic) |
| RACE-05 | Simultaneous account binding changes | Deterministik (1 primary) |
| RACE-06 | Concurrent room messages | Order per room terjaga |
| RACE-07 | Agent config updated while run active | Run memakai immutable version (QA-019) |
| RACE-08 | Cancel during execution | Cancellation persisted + propagated |
| RACE-09 | Timeout while provider streaming | Run state consistent |
| RACE-10 | Worker restart during processing | Recovery lease (QA-005/E2E-08) |

Gunakan Go race detector (`-race`) pada semua unit/integration test.

---

## 7. Performance & load testing

Framework: `k6` + harness custom untuk queue/worker.

| Level | Concurrent agents | Tujuan |
|---|---|---|
| L1 | 2 | Basic functionality |
| L2 | 4 | MVP baseline |
| L3 | 5 | Initial scaling |
| L4 | 10 | Intermediate capacity |
| L5 | 20 | Target capacity evaluation |

> Catatan penting: angka kapasitas **bukan klaim performa**. Nilai ditentukan berdasarkan hasil pengujian dan batas resmi provider.

Metrik yang diukur:
- p50/p95/p99 latency.
- API response time.
- Queue wait time & queue depth.
- Task execution duration.
- Worker utilization & leases.
- CPU & memory.
- Database connections & pool.
- Redis throughput.
- WebSocket stability & event latency.
- Error rate.

Resilience: burst, slow provider, worker restart, Redis disconnect, DB failover, object storage timeout. Pastikan tidak ada goroutine/channel/event/message unbounded.

---

## 8. Release gates (wajib pass)

- [ ] Semua P0/P1 defect closed.
- [ ] Migrasi teruji clean + previous schema.
- [ ] Security checklist (SECURITY_REVIEW §7) pass.
- [ ] Backup restore test pass (SEK-15/E2E).
- [ ] Tidak ada secret di repo/artifact (scan bersih).
- [ ] E2E critical flows hijau (E2E-01..10).
- [ ] Observability dashboard + runbook tersedia.
- [ ] Provider integration compliance & stability direview.
- [ ] Performance minimum L2 (4 agent) terpenuhi dengan metrik tercatat.

---

## 9. Regression

- Full unit + integration suite per milestone gate.
- E2E smoke kritikal pada tiap release.
- Golden/snapshot test untuk redaction & state machine transition.