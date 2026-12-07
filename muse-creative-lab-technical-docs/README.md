# Muse Creative Lab — Technical Documentation

**Versi dokumen:** 1.0.0  
**Status:** Baseline untuk AI Coding / implementation planning  
**Bahasa:** Indonesia  
**Produk:** Muse Creative Lab — Multi-Agent Management & Orchestration Platform

## Tujuan

Dokumen ini menjadi sumber kebenaran implementasi aplikasi baru yang terinspirasi oleh pola UI pada referensi AI Agent Team Tableau dan hasil reverse engineering statis repositori `sam666-byte/multi-agent-account-manager-refork-id-vpn`.

Produk yang dibangun adalah control plane untuk mengelola akun Muse yang sah, agent/persona, ruang kolaborasi, tugas, MCP tools, workflow, routing, observability, dan keamanan. Aplikasi **tidak** membuat akun layanan pihak ketiga, tidak mengakali autentikasi/rate-limit, dan tidak menjanjikan bypass kebijakan penyedia.

## Dokumen

| File | Isi |
|---|---|
| `01_PRODUCT_REQUIREMENTS.md` | Visi, persona pengguna, ruang lingkup, requirement fungsional/non-fungsional, acceptance criteria |
| `02_SYSTEM_ARCHITECTURE.md` | Arsitektur logis/fisik, komponen, komunikasi, runtime, deployment, ADR |
| `03_DATABASE_DESIGN.md` | ERD, tabel, kolom, constraint, index, lifecycle/migration |
| `04_API_AND_EVENTS.md` | REST API, WebSocket events, idempotency, error contract |
| `05_AGENT_ORCHESTRATION.md` | Agent runtime, account/session adapter, room, A2A, task, workflow, MCP |
| `06_SECURITY_AND_PRIVACY.md` | Threat model, secret vault, permission, network safety, audit, hardening |
| `07_DESIGN.md` | Design system dan spesifikasi seluruh layar sesuai gambar referensi |
| `08_OPERATIONS_AND_DEPLOYMENT.md` | Environment, Docker, observability, backup, recovery, runbook |
| `09_QA_TEST_PLAN.md` | Strategi QA, test matrix, security test, acceptance / release gate |
| `10_IMPLEMENTATION_ROADMAP.md` | Milestone, dependency, backlog, definition of done |
| `11_AI_CODING_GUIDE.md` | Instruksi implementasi bertahap untuk AI coding agent |
| `12_ADR.md` | Architecture Decision Records |

## Prinsip utama

1. Account bukan Agent: akun adalah identitas koneksi provider; agent adalah entitas kerja/persona. Satu agent dapat menggunakan satu akun default dan beberapa akun fallback yang diizinkan.
2. Room bukan proses: room adalah ruang kolaborasi; eksekusi dilakukan oleh task/run yang dapat dipulihkan.
3. Orchestrator adalah control plane: semua dispatch, policy, approval, retry, dan audit melewati backend.
4. MCP tool selalu memiliki scope, allowlist, timeout, dan audit.
5. Credential tidak pernah dikirim kembali ke frontend setelah disimpan.
6. Status online/attendance adalah status heartbeat/runtime, bukan bukti bahwa agent sedang berpikir atau memiliki kapasitas tak terbatas.
7. Semua aksi eksternal harus memiliki timeout, idempotency strategy, dan observability.
8. Integrasi Muse harus melalui jalur yang diizinkan provider dan tidak mengandalkan private endpoint atau teknik menghindari kontrol keamanan.

## Batasan implementasi

- Integrasi Muse merupakan adapter/provider boundary. Perubahan UI, API, login, atau kebijakan Muse tidak boleh menyebar ke domain agent.
- Dukungan browser session terisolasi hanya diaktifkan jika legal, teknis, dan diizinkan provider. Jangan menyimpan cookie/session dalam plaintext.
- Proxy digunakan untuk egress jaringan yang sah, privasi, dan kebutuhan lokasi yang diperbolehkan; bukan untuk menghindari ban, rate-limit, atau deteksi penyalahgunaan.
- MVP harus berjalan dengan 2–4 agent dan satu room sebelum skala dinaikkan.

## Urutan membaca

Mulai dari Product Requirements → Architecture → Database → Agent Orchestration → API → Security → Design → QA → Operations → Roadmap → AI Coding Guide.
