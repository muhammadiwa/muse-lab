# 08 — Operations, Configuration & Deployment

## 1. Environments

- `local`: developer machine, seeded mock provider, local Postgres/Redis.
- `test`: CI integration environment.
- `staging`: production-like, provider sandbox where available.
- `production`: secrets manager, TLS, backups, alerting.

## 2. Suggested repository structure

```text
muse-creative-lab/
├── apps/
│   └── web/                 # React + Vite
├── services/
│   ├── api/                 # Go HTTP API
│   ├── worker/              # Durable task workers
│   └── migrations/          # SQL migrations
├── internal/
│   ├── auth/ workspace/ accounts/ agents/ rooms/
│   ├── tasks/ orchestration/ workflows/
│   ├── providers/ muse/ mock/
│   ├── mcp/ gateway/ secrets/ audit/ observability/
├── packages/
│   └── api-client/          # generated/typed API client
├── deploy/
│   ├── docker/ compose.yaml
│   └── reverse-proxy/
├── docs/
└── .env.example
```

## 3. Environment variables

`.env.example` should contain placeholders only:

```dotenv
APP_ENV=local
APP_NAME=Muse Creative Lab
APP_BASE_URL=http://localhost:5173
API_BASE_URL=http://localhost:8080
API_LISTEN_ADDR=:8080
LOG_LEVEL=debug

DATABASE_URL=postgres://muse:muse_dev_only@postgres:5432/muse_lab?sslmode=disable
REDIS_URL=redis://redis:6379/0
OBJECT_STORAGE_ENDPOINT=http://minio:9000
OBJECT_STORAGE_BUCKET=muse-lab
OBJECT_STORAGE_ACCESS_KEY=local-placeholder
OBJECT_STORAGE_SECRET_KEY=local-placeholder

AUTH_ISSUER=muse-lab-local
AUTH_ACCESS_TOKEN_TTL=15m
AUTH_REFRESH_TOKEN_TTL=168h

# Secret manager: choose one supported backend. Never commit real keys.
SECRET_BACKEND=local-envelope
SECRET_MASTER_KEY_FILE=/run/secrets/muse_master_key

MUSE_ADAPTER_MODE=mock
MUSE_OAUTH_CLIENT_ID=
MUSE_OAUTH_CLIENT_SECRET=
MUSE_REDIRECT_URL=http://localhost:8080/api/v1/accounts/callback

WORKER_CONCURRENCY=4
WORKER_LEASE_SECONDS=60
TASK_DEFAULT_TIMEOUT_SECONDS=900
TASK_MAX_ATTEMPTS=3

MCP_ENABLED=true
MCP_EGRESS_ALLOWLIST=
MCP_DEFAULT_TIMEOUT_MS=15000
MCP_MAX_OUTPUT_BYTES=1048576

WEBSOCKET_ALLOWED_ORIGINS=http://localhost:5173
CORS_ALLOWED_ORIGINS=http://localhost:5173
OTEL_EXPORTER_OTLP_ENDPOINT=

# Frontend variables must be non-secret and VITE_ prefixed only when public.
VITE_API_BASE_URL=http://localhost:8080/api/v1
```

Do not assume all variables are required in every deployment. Validate config at startup and fail fast for missing production-critical settings. Do not put server secrets in `VITE_*` variables.

## 4. Docker Compose services

- `web`: static build served by reverse proxy (or dev server locally).
- `api`: Go API.
- `worker`: Go worker, may scale horizontally.
- `postgres`: persistent volume, health check.
- `redis`: append-only/persistence as appropriate for chosen queue mode.
- `minio`: optional object storage local development.
- `otel-collector`: optional telemetry collector.
- `caddy/nginx`: TLS termination and routing in production.

## 5. Startup order

1. PostgreSQL healthy.
2. Redis healthy.
3. Run migrations once as deployment job.
4. Start API.
5. Start worker(s).
6. Start web/reverse proxy.
7. Run readiness checks.

API liveness and readiness endpoints must be separate. Readiness checks critical dependencies; liveness should not restart healthy API merely because provider API is unavailable.

## 6. Observability

- Structured JSON logs: timestamp, level, service, workspace_id, request_id, trace_id, actor_id, resource_id.
- OpenTelemetry traces across API → outbox → worker → adapter/MCP.
- Metrics: request rate/latency/error, queue depth/age, worker leases, run duration/status, tool latency/error, DB pool, Redis health.
- Never include secret or raw authorization headers in telemetry.
- Alerts: queue age high, repeated worker lease expiry, DB storage high, API 5xx, MCP failures, provider outage, backup failure.

## 7. Backup and recovery

- Daily encrypted PostgreSQL backup; point-in-time recovery where supported.
- Object storage versioning/backup.
- Secret vault backup follows provider-specific secure process and key separation.
- Test restore regularly in isolated environment.
- Define RPO/RTO explicitly before production.
- Backup export should default to configuration without secret values; encrypted secret export is a separate privileged operation.

## 8. Operational runbooks

### Provider degraded
1. Mark provider health degraded.
2. Stop dispatch for affected account/provider if required.
3. Preserve queued tasks and explain status to user.
4. Respect Retry-After/provider guidance.
5. Resume only after health check and operator/policy gate.

### Worker stuck
1. Inspect run lease and trace.
2. Confirm worker heartbeat.
3. Allow lease expiry/reclaim; use idempotency to avoid duplicate side effects.
4. Mark irrecoverable run failed and create retry only after review.

### MCP server compromised/untrusted
1. Disable server and all associated tools.
2. Revoke secret reference.
3. Inspect invocation/audit logs.
4. Rotate affected credentials.
5. Re-enable only after endpoint and permission review.

### Restore backup
1. Stop writes.
2. Restore database/object data to isolated environment.
3. Validate migration/version and secret references.
4. Run integrity and tenant isolation checks.
5. Switch traffic after approval.
