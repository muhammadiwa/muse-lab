# 09 — QA & Test Plan

## 1. Test strategy

Piramida test: unit tests dominan, integration tests untuk DB/queue/provider adapter, contract tests untuk API/MCP, E2E untuk alur bisnis utama, dan security tests terpisah.

## 2. Test levels

### Unit
- Domain state transitions.
- Tenant authorization policy.
- Agent routing/mention resolver.
- A2A hop/TTL/loop prevention.
- Workflow DAG validation.
- Retry/backoff classification.
- Secret redaction.
- MCP schema and policy validator.

### Integration
- PostgreSQL migrations, constraints, RLS.
- Outbox publishing and worker claiming.
- Lease renewal/recovery.
- Redis outage behavior.
- Provider adapter mock contract.
- MCP discovery/invocation against local test server.
- Vault encrypt/decrypt/rotation.

### E2E
- Workspace onboarding.
- Create agent and version.
- Connect mock account.
- Create room and add agents.
- Submit task; see streaming updates.
- Parallel run and review workflow.
- MCP tool discovery, allowlist, invoke.
- Approval request and decision.
- Cancel/retry run.
- Export/restore configuration.

## 3. Core test matrix

| ID | Scenario | Expected |
|---|---|---|
| QA-001 | User tanpa workspace akses agent | 403/404; no data leakage |
| QA-002 | User workspace A request resource workspace B | Denied |
| QA-003 | Duplicate task request, same idempotency key | Same task returned |
| QA-004 | Same key with different payload | 409 conflict |
| QA-005 | Worker crash after claim | Lease expiry and safe recovery |
| QA-006 | Duplicate queue event | No duplicate side effect |
| QA-007 | Account unauthorized | reconnect_required; no infinite login loop |
| QA-008 | Agent tool not allowlisted | Invocation denied and audited |
| QA-009 | MCP URL resolves private/metadata IP | Blocked unless explicit managed exception |
| QA-010 | MCP tool exceeds timeout/output | Killed/truncated safely; run state consistent |
| QA-011 | A2A exceeds max hops | Rejected |
| QA-012 | Agent relay loop | Detected/deduplicated |
| QA-013 | Cancel running task | Cancellation persisted and propagated |
| QA-014 | Provider returns 429/Retry-After | Backoff; no account/IP rotation workaround |
| QA-015 | Secret value in exception | Redacted in logs/events/API |
| QA-016 | Session profile account A vs B | No shared cookie/storage |
| QA-017 | Restore invalid backup | Rejected without partial overwrite |
| QA-018 | Workflow graph contains cycle | Publish rejected |
| QA-019 | Agent config updated during run | Existing run uses immutable version |
| QA-020 | WebSocket reconnect | Resume from event cursor without duplicate UI items |

## 4. Performance and resilience

- Load test CRUD/dashboard with realistic tenant data.
- Queue test 4 concurrent agents, then ramp to 10/20 only after provider terms and resource capacity reviewed.
- Test burst, slow provider, worker restart, Redis disconnect, DB failover, object storage timeout.
- Measure p50/p95/p99, queue age, worker utilization, DB pool, memory.
- Ensure no unbounded goroutine, channel, event, or message growth.

## 5. Security test plan

- SAST, dependency scan, secret scan, container scan.
- Auth brute-force/rate limit.
- IDOR and tenant isolation.
- CSRF/CORS/CSP.
- SSRF, DNS rebinding, redirect abuse.
- Prompt injection through MCP/file/browser output.
- Path traversal/upload validation.
- Stored/reflected XSS in messages and tool output.
- WebSocket subscription authorization.
- Backup confidentiality and key rotation.

## 6. Release gates

- All P0/P1 defects closed.
- Migrations tested on clean and previous schema.
- Security checklist passed.
- Backup restore test passed.
- No known secret in repository/artifacts.
- E2E critical flows green.
- Observability dashboards and runbooks available.
- Provider integration reviewed for compliance and stability.
