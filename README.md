# Muse Creative Lab

Multi-Agent Management & Orchestration Platform — control plane untuk mengelola akun Muse, agent/persona, room kolaborasi, task, MCP tools, workflow, routing, dan observability.

> **Status:** Stage 2 — M0 (Foundation) dalam pengembangan.

## Stack

- **Frontend:** React + TypeScript + Vite + Tailwind CSS + shadcn/ui
- **Backend:** Go (modular monolith) — REST API + WebSocket
- **Database:** PostgreSQL (+ Redis untuk coordination)
- **Pattern:** Durable queue (outbox), provider adapter boundary, secret vault (envelope encryption)

## Dokumentasi

- Sumber kebenaran: [`muse-creative-lab-technical-docs/`](muse-creative-lab-technical-docs/)
- Hasil audit & perencanaan: [`docs/review-and-implementation/`](docs/review-and-implementation/)

## Struktur

```
apps/web              # React SPA
services/api          # Go API entrypoint
services/worker       # Go worker (M2+)
services/migrations   # SQL migrations (embedded)
internal/             # domain / application / ports / adapters / transport
deploy/docker         # docker compose
```

## Menjalankan (local)

1. Salin `.env.example` → `.env` dan sesuaikan.
2. Jalankan PostgreSQL + Redis (opsional: `docker compose up postgres redis`).
3. Backend: `go run ./services/api`
4. Frontend: `npm --prefix apps/web run dev`

Migrasi dijalankan otomatis saat API boot.

## Kontrak

- Semua resource tenant-scoped (`workspace_id`).
- Semua secret/cookie disimpan ciphertext (envelope encryption) di DB, tidak pernah plaintext.
- Semua mutasi sensitif menghasilkan audit event.
- MCP tools deny-by-default; provider integration hanya jalur resmi.