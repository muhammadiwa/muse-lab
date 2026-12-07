# OPEN DECISIONS — Muse Creative Lab

Keputusan yang membutuhkan konfirmasi Product Owner sebelum/di tengah implementasi. Dikelompokkan berdasarkan dampak.

---

## 1. CRITICAL (harus diputuskan sebelum milestone terkait)

| ID | Keputusan | Opsi | Dampak | Milestone terkait |
|---|---|---|---|---|
| OD-01 | ~~Metode autentikasi resmi Muse~~ **RESOLVED** | Cookie login web `muse.ai` (email/phone) → Hatch protocol (Noise WS). Tidak ada API publik. Lihat `MUSE_INTEGRATION_FEASIBILITY.md` | M5 jadi implementasi nyata via Go `MuseProviderAdapter`; risiko protokol undocumented | M5 |
| OD-02 | ~~Secret Vault produksi~~ **RESOLVED** | Envelope encryption, ciphertext disimpan di PostgreSQL (`secret_references.encrypted_ciphertext`), KEK di luar DB | Postgres jadi satu-satunya store (ADR-002); cookie/secret terenkripsi at-rest | M1/M7 |
| OD-03 | Batas legal browser automation | (a) aktif (butuh security review), (b) ditunda (CVM fallback butuh WebView) | ADR-011; hanya akun CVM yang butuh WebView | M5/P2 |

---

## 2. HIGH

| ID | Keputusan | Opsi | Dampak | Milestone |
|---|---|---|---|---|
| OD-04 | Object storage untuk `files` | (a) MinIO lokal, (b) S3-compatible cloud | Upload/attachment & knowledge base | M6 |
| OD-05 | Scope modul pendukung 8 (task inbox, approval, persona/skill, KB, vault, proxy, notif, usage) | (a) semua di MVC bertahap, (b) subset dulu | Alokasi kerja; jangan sampai "hilang" | M2/M3/M6 |
| OD-06 | Retensi default prompt/response | (a) 30 hari, (b) 90 hari, (c) indefinite configurable | Storage & privacy | M7 |
| OD-07 | JSON Schema draft untuk validasi MCP | 2020-12 (default) | Konsistensi validasi tool | M4 |

---

## 3. MEDIUM

| ID | Keputusan | Opsi | Dampak | Milestone |
|---|---|---|---|---|
| OD-08 | DAG builder MVP: form/step vs visual canvas | P2 canvas ditunda | UX workflow | M6 |
| OD-09 | `personas` sebagai tabel terpisah vs field di agent_versions | field (MVP) | reuse lintas agent | M1 |
| OD-10 | Notification channel: email/webhook jelas scope | in-app only (MVP) | Integrasi SMTP/webhook | M6 |
| OD-11 | Estimasi cost usage: provider-reported vs estimate | best-effort | akurasi metrik | M6 |

---

## 4. LOW

| ID | Keputusan | Opsi | Dampak | Milestone |
|---|---|---|---|---|
| OD-12 | Slack/Discord notify | tidak ada (MVP) | — | P2 |
| OD-13 | Multi-region orchestration | out of scope (PRD §8) | — | — |

---

## 5. Keputusan default yang direkomendasikan (bila PO tidak menentukan)

1. OD-01 → **RESOLVED**: bangun `MuseProviderAdapter` (cookie → Hatch protocol), sesuai `MUSE_INTEGRATION_FEASIBILITY.md`. Mock tetap untuk M0–M4.
2. OD-02 → **RESOLVED**: envelope encryption; ciphertext di DB; KEK di `SECRET_MASTER_KEY_FILE`.
3. OD-03 → (b) ditunda; CVM account butuh WebView (security review terpisah bila ingin diaktifkan).
4. OD-04 → (a) MinIO lokal untuk dev; S3-compatible untuk production.
5. OD-05 → (a) semua dimasukkan roadmap bertahap (tidak dihapus).
6. OD-06 → (a) 30 hari default, configurable per workspace.
7. OD-07 → 2020-12.
8. OD-08 → form/step builder MVP; canvas di P2.
9. OD-09 → field di `agent_versions` (tanpa tabel persona) untuk MVP.
10. OD-10 → in-app only untuk MVP.
11. OD-11 → provider-reported bila tersedia; `estimate` sebagai fallback.

---

Rekam setiap keputusan yang dipilih ke ADR baru dan perbarui `TRACEABILITY_MATRIX.md`.