# SECURITY REVIEW — Muse Creative Lab

Threat model (STRIDE), risiko keamanan, mitigasi, dan security acceptance criteria. Merujuk pada `06_SECURITY_AND_PRIVACY.md` dan temuan `REFERENCE_REPO_RESEARCH_REPORT.md`.

---

## 1. Threat model (STRIDE)

### 1.1 Summary table

| Kategori | Ancaman | Kontrol utama |
|---|---|---|
| Spoofing | Impersonasi agent/account/user | Auth, signed service identity, provider verification, session token |
| Tampering | Ubah workflow/tool schema/agent version | Immutable version, RBAC, audit, integrity hash (`config_hash`, `definition_hash`) |
| Repudiation | Menyangkal tool invocation/action | Append-only audit + trace ID + actor identity |
| Information Disclosure | Secret bocor di log/API/UI | Vault, redaction, least privilege, retention |
| DoS | Infinite loop/tool call/queue flood | Hop/TTL, quota, timeout, concurrency caps, explosion limit |
| Elevation of Privilege | Agent memanggil tool tak diizinkan | Deny-by-default, approval gate, gateway policy |

---

## 2. Per-asset threat analysis

| Asset | Ancaman (STRIDE) | Kontrol | Rujukan |
|---|---|---|---|
| Credential account Muse (cookie) | D (plaintext), I (exposed di db/log) | Envelope AES-GCM, ciphertext di `secret_references.encrypted_ciphertext`, redaction | SEC §3 + FINAL_DB §2.2 |
| Secret vault key (KEK) | E (akses) | KEK di luar DB (`SECRET_MASTER_KEY_FILE`), file permission, rotasi via `kek_fingerprint` | SEC §3 |
| Agent version config | T (tamper) | Immutable + `config_hash` | DB §3.7 |
| Workflow definition | T (tamper) | Publish immutable + `definition_hash` + DAG validate | ORCH §9 |
| Tool invocation | E (trojan tool), D (SSRF) | Gateway deny-by-default, egress allowlist, approval | MCP_GATEWAY §6 |
| Room message | T/XSS/prompt injection | sanitize output, untrusted marking, redaction | SEC §8 |
| WebSocket | I (unauth subscribe) | ticket exchange + per-subscription auth | API §3 |
| Database | T/IDOR | tenant scope + composite FK + RLS | DB §3 |
| Backup | I (plaintext) | encrypted export, secret bundle terpisah | OPS §7 |
| Object storage file | T/I | checksum, ACL, classification | DB `files` |

---

## 3. Risiko teratas & mitigasi

| # | Risiko | Level | Mitigasi | Butuh Validasi |
|---|---|---|---|---|
| R-01 | Secret at-rest envelope key bocor | High | `SECRET_MASTER_KEY_FILE`; tidak commit key; rotasi via `kek_fingerprint`; ciphertext-only di DB | Vault adapter test |
| R-02 | SSRF via MCP URL | High | egress allowlist + DNS rebinding check | QA-009 |
| R-03 | Prompt injection via MCP/file output | High | untrusted delimiting, policy validation, tool chain depth limit | Security test |
| R-04 | Cross-tenant access (IDOR) | Critical | tenant scope di query + composite FK + test negatif | QA-001/002 |
| R-05 | Account concurrency conflict | Med | account concurrency default 1 | concurrency test |
| R-06 | Provider private endpoint dependency | Critical | hanya jalur resmi; status unsupported eksplisit | M5 feasibility |
| R-07 | Backup plaintext | Med | encrypted bundle + restore validate | QA-017 |
| R-08 | Duplicate side effect (at-least-once) | Med | idempotency + dedup + lease | QA-003/005/006 |

---

## 4. Prinsip wajib (tidak boleh dilanggar)

1. Tidak ada plaintext credential.
2. Tidak ada hardcoded secret.
3. Tidak ada private provider endpoint untuk melewati kontrol provider.
4. Tidak ada shell execution arbitrer dari model.
5. Tidak ada CAPTCHA bypass.
6. Tidak ada fingerprint spoofing.
7. Tidak ada IP rotation untuk ban/rate-limit evasion.
8. Semua MCP tools deny-by-default.
9. Semua operasi sensitif tercatat audit.
10. Tidak ada secret di frontend bundle/localStorage/analytics/log/trace/exception/prompt.

---

## 5. Authentication & authorization

- Password: Argon2id (parameter terbaru saat implementasi).
- MFA TOTP/WebAuthn untuk Owner/Admin (step-up untuk admin action berdampak tinggi).
- Access token short-lived; refresh token rotation + revoke.
- Service account token ter-scope + expiry.
- RBAC workspace-scoped + resource-level checks; role bukan satu-satunya kontrol.
- IDOR protection: semua fetch cek workspace + membership.

---

## 6. Network/proxy policy (security)

- Proxy adalah transport setting, **bukan** identity/security boundary.
- Tidak claim "no IP leak" tanpa test platform-level.
- Fail-closed untuk egress wajib; tidak silently fallback ke direct internet.
- TLS verification selalu ada; tidak pernah disable sebagai fallback.

---

## 7. Security acceptance criteria (gates)

Sebelum release, semua harus PASS:

- [ ] Secret scan tidak menemukan hardcoded secret.
- [ ] Cross-tenant tests (QA-001/QA-002) pass.
- [ ] SSRF + DNS rebinding tests pass.
- [ ] Tool allowlist + approval gate terverifikasi.
- [ ] Log/trace redaction credential & PII pass.
- [ ] Rate limit, timeout, cancellation, resource limits aktif.
- [ ] Backup encrypted + restore tested.
- [ ] Dependency/container scan bersih (critical/high tertutup).
- [ ] Threat model direview untuk setiap integrasi baru.
- [ ] Token tidak pernah ada di query URL / frontend storage.

---

## 8. Testing rujukan

Detail security test (unit + integration + E2E) lihat `COMPLETE_TEST_STRATEGY.md` §5 (security testing) — mencakup IDOR, SSRF, DNS rebinding, XSS, CSRF, prompt injection, malicious MCP output, WebSocket unauthorized subscription, backup exposure, broken access control.