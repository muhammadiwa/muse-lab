# AI CODING EXECUTION PLAN — Muse Creative Lab

Instruksi implementasi untuk AI Coding Agent berdasarkan milestone dan Task ID. Dokumen ini adalah kontrak eksekusi Stage 2 (setelah Stage 1 disetujui Product Owner).

---

## 1. Aturan global (dari `11_AI_CODING_GUIDE.md`, dipertegas)

**Sebelum coding** — wajib:
1. Inspeksi repositori aktual (mungkin tidak kosong).
2. Baca seluruh dokumen teknis + deliverable review ini.
3. Identifikasi implikasi yang sudah ada; bandingkan dengan spesifikasi.
4. Buat plan + risiko + test yang akan dijalankan.

**Saat coding:**
- Ikuti milestone; migrasi sebelum kode yang bergantung.
- Pisahkan domain/application/adapter/transport.
- Typed contracts; hindari giant service/component; hindari duplikasi business logic.
- Transaction untuk atomicity; background job durable + cancellable; idempotency.
- Tenant-scoped resource; secret di vault; audit untuk mutasi penting; error eksplisit.

**Setelah coding** (untuk setiap task):
1. Format → lint → unit → integration → contract (relevan) → migration check → security → E2E (relevan).
2. Periksa regression + race (`-race`).
3. Update dokumentasi.
4. **Jangan klaim testing sukses bila command tidak dijalankan.**
5. Test gagal → cari akar masalah, perbaiki, jalankan ulang.
6. Jangan hapus test / nonaktifkan security check demi build hijau.

**Milestone gate:** jangan lanjut bila AC belum terpenuhi, P0 defect ada, migrasi belum tervalidasi, security test kritis gagal, regression gagal, dokumentasi belum diperbarui.

---

## 2. Urutan eksekusi & task list (ringkas)

### M0 — Foundation
Jalankan berurutan: M0-01 → M0-02 → M0-03 → M0-04 → M0-05 → M0-06 → M0-07 → M0-08 → M0-09.

Prompt awal (dari dokumen sumber):
> Baca seluruh dokumen teknis + `docs/review-and-implementation/`. Implementasikan hanya Milestone M0: app shell React, Go API health/readiness, PostgreSQL migration foundation, auth (register/login), RBAC foundation, Docker Compose lokal, lint/test CI, dokumentasi cara menjalankan. Jangan implementasikan Muse/MCP/credential terlebih dahulu. Tenant/security foundation wajib. Jalankan test dan laporkan hasil aktual.

### M1 → M7
Ikuti `COMPLETE_IMPLEMENTATION_PLAN.md`. Untuk setiap milestone, kerjakan task bedasarkan kolom Dependency.

---

## 3. Kontrak output per milestone

Setiap milestone selesai, laporkan:
1. Ringkasan fungsionalitas terimplementasi.
2. File ditambahkan/diubah.
3. Catatan migrasi.
4. Command/test dijalankan + hasil aktual.
5. Catatan security review.
6. Keterbatasan yang diketahui + milestone berikutnya.
7. Tidak ada klaim tidak didukung bahwa integrasi production-ready.

---

## 4. Aturan spesifik per area

### Backend (Go)
- Layer: `domain` / `application` / `ports` / `adapters` / `transport/http` / `transport/ws`.
- Handler tipis; business policy di application/domain; repository tidak menentukan authorization.
- Tidak ada goroutine unbounded; bounded worker pool; context cancellation.
- DB lease untuk durable work; unique idempotency key; dedup event.
- Persist state transition **sebelum** emit event eksternal.

### Frontend (React + TS strict)
- Feature-oriented folder: `features/agents/accounts/rooms/mcp/gateway/workflows/monitoring`.
- API via typed client (tidak ad-hoc fetch).
- Server state via query/cache library; local state hanya UI.
- Setiap page: skeleton, empty, error, permission-denied.
- Tidak simpan credential di localStorage/sessionStorage.

### Database
- Migration immutable setelah merge; forward migration untuk perubahan.
- UUID PK; UTC timestamptz; explicit FK/unique/check/index.
- Workspace ID wajib di tenant data.
- Transaction untuk multi-row transition/outbox.
- Tidak simpan secret di JSONB.

### Provider
- Implement `ProviderAdapter` + Mock (wajib untuk test).
- Dokumentasikan supported/unsupported operations & auth.
- Hormati rate limit/Retry-After; tidak ada endpoint privat/ekstraksi token.

### MCP
- Discovery ≠ grant; admin approve; schema validation; output cap; egress allowlist; isolated worker; audit tiap invocation.

---

## 5. Vertikal slice & checklist per task

Untuk tiap Task ID (mis. M2-05), gunakan checklist mini:

- [ ] DB migration (jika ada) ditulis & diuji.
- [ ] Domain/service/handler/frontend diimplementasikan terlapis.
- [ ] Test unit + integration ditambahkan.
- [ ] UI state (loading/empty/error/success) ada.
- [ ] Authorization + secret handling + race + cancel direview.
- [ ] Formatter/linter/test/migration check dijalankan.
- [ ] Dokumentasi diperbarui.

---

## 6. Sinyal berhenti (do not proceed)

- Asumsi repository kosong tanpa inspeksi.
- Menimpa implementasi yang sudah benar.
- Menambahkan force/drop tanpa expand/contract.
- Menandai "done" untuk UI mock (harus `MOCK/NOT IMPLEMENTED` eksplisit).
- Mengimplementasikan beberapa milestone sekaligus tanpa gate.

---

## 7. Rujukan silang

- Detail task & dependency: `COMPLETE_IMPLEMENTATION_PLAN.md`.
- Spesifikasi API: `FINAL_API_SPECIFICATION.md`.
- DB: `FINAL_DATABASE_DESIGN.md`.
- Runtime: `AGENT_RUNTIME_IMPLEMENTATION.md`, `MCP_GATEWAY_IMPLEMENTATION.md`.
- Testing: `COMPLETE_TEST_STRATEGY.md`.
- Mapping requirement↔task↔test: `TRACEABILITY_MATRIX.md`.