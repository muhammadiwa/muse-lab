# 12 — Architecture Decision Records

## ADR-001: Modular monolith + worker process
**Status:** Accepted  
**Decision:** Go modular monolith untuk API/control plane; worker process terpisah.  
**Reason:** domain masih berkembang; lebih mudah konsisten transaksi dan observability, namun background work dapat diskalakan.  
**Trade-off:** boundary harus disiplin agar tidak menjadi monolith yang saling terikat.

## ADR-002: PostgreSQL as source of truth
**Status:** Accepted  
**Decision:** PostgreSQL menyimpan semua state durable; Redis untuk coordination/cache/stream.  
**Reason:** relational integrity, transactions, JSONB, tenant scoping, mature backup.  
**Trade-off:** perlu desain outbox dan index yang baik.

## ADR-003: Account separate from Agent
**Status:** Accepted  
**Decision:** account connection dan agent persona adalah entitas berbeda dengan explicit binding.  
**Reason:** satu agent dapat punya fallback; satu account dapat dipakai oleh agent sesuai concurrency policy.  
**Trade-off:** UI binding dan authorization lebih kompleks, tetapi model lebih fleksibel.

## ADR-004: Durable task execution
**Status:** Accepted  
**Decision:** task/run/event/outbox disimpan durable; worker delivery at-least-once dengan idempotency.  
**Reason:** restart/retry tidak boleh menghilangkan task.  
**Trade-off:** handler harus idempotent dan state machine eksplisit.

## ADR-005: Provider adapter boundary
**Status:** Accepted  
**Decision:** provider-specific behavior berada di adapter interface.  
**Reason:** perubahan Muse/provider tidak merusak domain inti.  
**Trade-off:** adapter harus mengungkap capability/limitations secara eksplisit.

## ADR-006: MCP deny-by-default
**Status:** Accepted  
**Decision:** discovered tool tidak otomatis dapat digunakan; admin harus allowlist dan menetapkan scope.  
**Reason:** MCP server dan tool output adalah trust boundary.  
**Trade-off:** onboarding tool lebih banyak langkah, namun lebih aman.

## ADR-007: No proxy/IP rotation as enforcement evasion
**Status:** Accepted  
**Decision:** tidak membangun mekanisme untuk menghindari ban, quota, CAPTCHA, fingerprint detection, atau provider rate limits.  
**Reason:** compliance, keamanan, dan keberlanjutan akun.  
**Trade-off:** tidak mendukung use case yang bergantung pada evasion.

## ADR-008: React + TypeScript + Tailwind design system
**Status:** Accepted  
**Decision:** SPA modular dengan reusable components dan design tokens mengikuti `07_DESIGN.md`.  
**Reason:** cocok untuk dashboard multi-modul dan realtime.  
**Trade-off:** perlu menjaga konsistensi komponen dan bundle size.

## ADR-009: Secret vault abstraction
**Status:** Accepted  
**Decision:** domain menyimpan reference, bukan secret; backend vault adapter dapat diganti.  
**Reason:** rotasi key dan deployment self-host/cloud berbeda.  
**Trade-off:** menambah komponen dan operational setup.

## ADR-010: Failover antar akun terikat milik sendiri (M8-B)
**Status:** Accepted (18 Desember 2026)
**Decision:** run yang akunnya gagal permanen (auth), kuota habis, atau retry transient habis boleh berpindah ke akun lain yang sudah terikat (binding) ke agent yang sama, maksimal `failover_max_accounts` akun per run (default 2), dan hanya sebelum teks apa pun ter-emit ke pengguna. Sesudah teks keluar, run gagal jujur. Setiap pergantian tercatat di `run_events` (`account_failover`) + audit dan terlihat di UI. Akun yang gagal ditandai degraded+cooldown (transient), reconnect_required (auth), atau cooldown kuota.
**Reason:** sesi mati/kuota habis pada satu akun tidak boleh menggagalkan run bila akun cadangan milik pemilik yang sama sehat; health-check berkala + cooldown membuat selector menghindari akun bermasalah sebelum run gagal.
**Supersedes:** stance lama di `retry_policy.go` ("without any account or IP rotation") untuk retry transient — retry tetap akun yang sama dulu, failover hanya sesudah retry habis. ADR-007 tidak berubah: ini bukan rotasi IP/proxy untuk evasion ban/rate-limit; tidak ada pool, tidak ada penyamaran, akun yang dipakai adalah akun terikat yang terlihat pemilik.
**Trade-off:** prompt yang memang gagal bisa mengonsumsi percobaan di akun cadangan; dibatasi cap akun per run dan larangan failover sesudah teks.
