# DOCUMENT GAP ANALYSIS — Muse Creative Lab

Analisis gap, konflik, dan rekomendasi perbaikan seluruh dokumen sumber.
Prioritas: **CRITICAL** (menghambat implikasi / risiko keamanan serius), **HIGH** (arsitektur/fitur inti), **MEDIUM** (kualitas/maintainability), **LOW** (improvement).

---

## 1. Daftar gap utama

| ID | Dokumen | Temuan | Dampak | Rekomendasi | Prioritas |
|---|---|---|---|---|---|
| G-01 | 01 + 03 | Persona & Skill tidak versioned; skill tidak terikat ke agent_version | Reproduksi konteks run tidak immutable | Relasi `agent_version_skills` (M2M) + snapshot di config | HIGH |
| G-02 | 02 + 03 | Tidak ada model `egress_profiles`/`proxy_nodes`; proxy dianggap transport saja | Modul Network/Proxy tak dapat diimplementasi; egress policy ambigu | Tambah `egress_policy jsonb` minimal; tabel penuh menunggu kebutuhan nyata | MEDIUM |
| G-03 | 03 | `approvals` hanya mengacu `run_id`, tidak polymorphic | Approval tool invocation & workflow tidak punya record | Ubah `approvals` jadi polymorphic (`resource_type`/`resource_id`) | HIGH |
| G-04 | 03 | ERD mermaid belum mencantumkan `workflow_edges`, `outbox_events`, `files`, `usage_records`, `notifications` | Diagram tidak sinkron dengan spesifikasi teks | Sinkronkan ERD penuh di `FINAL_DATABASE_DESIGN.md` | LOW |
| G-05 | 04 | Tidak ada endpoint Persona, Skill, Approval list, Knowledge/Files, Vault, Notification preference | 5 modul pendukung tanpa backend | Tambahkan endpoint (lihat FINAL_API_SPECIFICATION) | HIGH |
| G-06 | 04 | WebSocket "ticket exchange" disebut tanpa endpoint penerbit ticket | Tidak ada alur auth WS yang dapat diimplementasi | Tambah `POST /ws/ticket` + dokumentasi handshake | HIGH |
| G-07 | 04 | Workflow runs list endpoint absen | UI run history tidak bisa dibuat | Tambah `GET /workflows/{id}/runs` | MEDIUM |
| G-08 | 04 | Gateway action (drain/pause) tidak ada endpoint | `DESIGN §5.7` ambil tindakan "pause/drain" tanpa API | Tambah `POST /gateway/worker/drain` dst. | MEDIUM |
| G-09 | 04 | Idempotency belum mencakup connect/invoke/flow run | Duplikat side-effect account/tool | Terapkan Idempotency-Key konsisten | MEDIUM |
| G-10 | 07 | 8 modul pendukung tidak punya layar khusus (task inbox, approval, persona/skill, KB, vault, proxy, notification, usage) | UI tak lengkap terhadap PRD | Tambahkan layar pada fase milestone terkait (bukan semua di M0) | MEDIUM |
| G-11 | 03 | `outbox_events` tidak punya `status`/`available_at`/`locked_until` | Recovery publisher ambiguous | Lengkapi kolom outbox | MEDIUM |
| G-12 | 03 | `secret_references.vault_key` unique global (bukan per-workspace) | Kemungkinan konflik namespace | Konfirmasi adapter vault; pertimbangkan unique komposit | MEDIUM |
| G-13 | 03 | Soft delete tidak konsisten (`archived_at` vs `redacted_at`) | Konsistensi retention | Standarkan konvensi soft delete/tombstone | LOW |
| G-14 | 05 | Tidak dijelaskan pemisahan agent identity vs account identity pada provider call | Risiko kebocoran identitas/konteks | Definisikan di AGENT_RUNTIME_IMPLEMENTATION | MEDIUM |
| G-15 | 10 | Milestone tidak punya task breakdown ber-ID | AI coding agent belum bisa eksekusi langsung | Lihat COMPLETE_IMPLEMENTATION_PLAN & AI_CODING_EXECUTION_PLAN | HIGH |
| G-16 | 09 | Test plan belum mencakup performance tier L1–L5 & concurrency/race matrix lengkap | Tidak ada kriteria capacity | Lihat COMPLETE_TEST_STRATEGY | MEDIUM |
| G-17 | 06 | Tidak ada control untuk "explosion limit" MCP (max calls/run total, max concurrent per workspace) | DoS melalui MCP | Tambah limit di MCP gateway spec | HIGH |
| G-18 | 12 | Event bus diganti outbox namun belum ada ADR | Keputusan tak terdokumentasi | Tambah ADR-010 (transactional outbox sebagai event backbone) | LOW |
| G-19 | — | "Session Manager" dan "browser automation" ditangguhkan tanpa ADR eksplisit | Batas implementasi samar | Tambah ADR-011 (MVP pakai provider API adapter; browser isolation ditangguhkan) | LOW |
| G-20 | 07 | Duplikat `Design.md` == `07_DESIGN.md` | Drift versi | Hapus salah satu / jadikan alias | LOW |

---

## 2. Konflik antar dokumen

| # | Dokumen A | Dokumen B | Konflik | Resolusi |
|---|---|---|---|---|
| C-01 | 03 `approvals.run_id` (run-only) | 05 §8 (tool destructive perlu approval) & PRD §4.6 | Approval tool tidak bisa direkam di schema run-only | Ubah `approvals` polymorphic (G-03) |
| C-02 | 01 §4.11 "Knowledge base" | 03 (hanya `files` table) | Fitur disebut tapi tanpa model knowledge | Tunda P2; model minimal `files`+ACL dulu |
| C-03 | 04 `POST /accounts/connect` | 05 §6 "official provider auth" | Connect flow bergantung provider OAuth yang mungkin tidak tersedia | Adapter harus kembalikan `supported=false`; status `unsupported` terdokumentasi |
| C-04 | 02 §3.7 interface `Execute` (stream) | 05 §3 (tool call di tengah run) | Streaming + tool call butuh protokol perantara (tool_calls) | Definisikan `ExecuteRequest`/`ExecutionStream` yang mengangkat `tool_call_request` event |

> Tidak ada konflik yang bersifat saling membatalkan; mayoritas adalah **inkonsistensi kedalaman**.

---

## 3. Requirement yang belum punya desain teknis

| Requirement | Masih Butuh | Dipecahkan di |
|---|---|---|
| Task inbox terpusat | API + tabel + UI | FINAL_API / FINAL_DB / IMPLEMENTATION (M2/M3) |
| Approval center | API polymorphic + UI | FINAL_DB (Approval), COMPLETE_IMPLEMENTATION |
| Persona & Skills | Entitas versioned + API + UI | FINAL_DB, FINAL_API |
| Knowledge base | Model file/metadata + ACL + UI | FINAL_DB (files), P2 |
| Secret vault UI | Endpoint masked + rotate | FINAL_API |
| Egress/proxy policy | Model policy + health | FINAL_DB (egress jsonb), MCP_GATEWAY |
| Notification center | Preferences + mark-all | FINAL_API |
| Usage aggregation | group-by + threshold | FINAL_API |

---

## 4. Tabel tanpa kebutuhan bisnis jelas

| Tabel | Status | Catatan |
|---|---|---|
| `quota_snapshot` (field `quota_snapshot jsonb` di muse_accounts) | Parsial | Bergantung data provider; sumber resmi belum pasti — jadikan best-effort |
| `outbox_events` | Jelas | Pendukung durable dispatch |
| `agent_skills` / `agent_skill_bindings` | Parsial | Belum terikat versi — lihat G-01 |

---

## 5. API tanpa consumer

| Endpoint | Consumer UI | Status |
|---|---|---|
| `GET /gateway/routes`, `GET /gateway/metrics` | `DESIGN §5.7` | ✅ Ada consumer |
| `POST /backup/restore/validate` | Settings §5.10 | ✅ Ada |
| `POST /agents/{id}/heartbeat` | Service identity internal | ✅ (non-UI) |
| `GET /accounts/{id}/usage` | Multi-Account §5.3 | ✅ Ada |

Tidak ada API "yatim" yang mencolok; sebaliknya banyak **UI tanpa API** (lihat G-05).

---

## 6. Komponen backend tanpa testing strategy

| Komponen | Ada test? | Rekomendasi |
|---|---|---|
| Context builder (ACL + token budget) | Belum spesifik | Unit test budget/truncation/ACL |
| Outbox publisher/consumer | Parsial (QA §3.2) | Tambah integration test + dedup |
| Lease renewal/heartbeat | Parsial (QA-005) | Tambah race test |
| Tool Policy Engine | Parsial | Unit test allowlist/approval matrix |
| Vault adapter | Parsial | Integration test encrypt/rotate |

---

## 7. Risiko operasional

| Risiko | Probabilitas | Dampak | Mitigasi |
|---|---|---|---|
| Provider tidak menyediakan API resmi (Muse) | Tinggi | M5 gagal/tertunda | M5 diposisikan feasibility gate; mock menutupi M0–M4 |
| Secret at-rest pada MVP (envelope) | Sedang | Kebocoran jika key file bocor | `SECRET_MASTER_KEY_FILE` + tidak commit key; dokumentasi rotation |
| Pertumbuhan tabel append-only | Sedang | Query lambat | Partition saat volume terukur (M7) |
| Concurrency account session | Sedang | Provider conflict | Account-level concurrency = 1 default |
| SSRF dari MCP subscription/URL | Sedang–tinggi | Ekspos network internal | Egress allowlist + DNS rebinding check |

---

## 8. Open decisions (rangkuman)

Lihat `OPEN_DECISIONS.md` untuk detail. Ringkasnya:
1. Metode autentikasi resmi Muse (OAuth? Cookie? API key?) — penentu M5.
2. Backend Secret Vault produksi (Vault vs KMS vs cloud secret manager).
3. Model object storage untuk `files` (MinIO lokal vs S3).
4. Apakah browser automation diaktifkan (butuh security review terpisah).
5. Bahasa/format DAG node builder MVP (form vs visual canvas).
6. Retensi default untuk prompt/response.
7. Apakah `files` di MVP dipakai untuk attachment room atau ditunda.

---

## 9. Rekomendasi perbaikan (berbasis prinsip)

1. **Jangan hapus fitur yang disepakati** — hanya re-sequencing: 8 modul pendukung dijadwalkan pada milestone yang relevan (M2/M3/M6), bukan dihapus.
2. **Model data diperbaiki dulu** sebelum implementasi: Approval polymorphic, Skill versioned, egress policy, outbox columns.
3. **API dilengkapi** untuk modul yang belum punya consumer agar tidak ada "UI tanpa backend".
4. **Tambah 2 ADR** (outbox backbone, browser automation deferred) agar keputusan terdokumentasi.
5. **Petakan ulang 18 modul PRD → milestone** agar tidak ada fitur "hilang" saat implementasi.

Prioritas perbaikan diurutkan: DB → API → Orkestrasi → MCP security → Test → Design UI.