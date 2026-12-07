# 06 — Security & Privacy Design

## 1. Security objectives

Confidentiality, integrity, availability, tenant isolation, credential protection, controlled tool execution, traceability, and safe recovery.

## 2. Threat model (STRIDE-oriented)

| Threat | Example | Primary controls |
|---|---|---|
| Spoofing | Agent/account impersonation | Auth, signed service identity, provider verification |
| Tampering | Alter workflow/tool schema | Immutable versions, RBAC, audit, integrity hash |
| Repudiation | Deny tool invocation | Append-only audit, trace IDs, actor identity |
| Information disclosure | Secret leaked in logs | Vault, redaction, least privilege, retention |
| DoS | Infinite agent loop/tool call | Hop/TTL, quotas, timeouts, concurrency caps |
| Elevation | Agent invokes unapproved tool | Deny-by-default tool policy, approval, gateway |

## 3. Credential and secret management

- Secret value hanya disimpan pada dedicated vault (Vault/KMS/cloud secret manager); untuk single-host MVP gunakan envelope encryption dengan key dari secret manager/environment, bukan key hardcoded.
- Database hanya menyimpan `secret_ref_id` dan metadata masked.
- Encryption at rest AES-256-GCM atau algoritma modern yang dikelola library teruji; key encryption key dipisah dari ciphertext.
- TLS in transit.
- Secret tidak pernah masuk frontend bundle, localStorage, analytics, logs, traces, exception, prompt, task payload, backup plaintext.
- UI hanya mengirim secret saat proses connect/update; server tidak mengembalikan nilai setelah disimpan.
- Rotasi, revoke, audit akses, dan least privilege.
- `.env` hanya untuk local dev/non-production secrets; production gunakan secret manager.

## 4. Authentication & authorization

- Password local auth: Argon2id dengan parameter yang mengikuti rekomendasi library saat implementasi.
- MFA/TOTP atau WebAuthn untuk owner/admin.
- Short-lived access token; refresh token rotation dan revoke.
- RBAC workspace + resource-level checks.
- Service account token memiliki scope dan expiry.
- Protect against IDOR: semua resource fetch harus memeriksa workspace dan membership.
- Admin actions membutuhkan re-auth/step-up auth jika berdampak tinggi.

## 5. MCP and SSRF controls

- Default deny outbound destinations.
- Block loopback, private, link-local, multicast, cloud metadata IPs; exceptions hanya untuk endpoint internal yang dikelola dan di-allowlist eksplisit.
- Validate hostname, DNS answer, redirect chain, port, scheme, certificate.
- Revalidate DNS on connection to mitigate DNS rebinding.
- No arbitrary shell command or arbitrary stdio executable from user input.
- For stdio servers, allow only admin-installed signed/known binaries in isolated worker; never construct shell strings. MVP dapat menonaktifkan stdio.
- Resource limits CPU/memory/time/output; kill child process on timeout.
- MCP tool output treated as untrusted; sanitize HTML/markdown and prevent prompt injection.

## 6. Network/proxy policy

- Proxy config is a transport setting, not an identity or security boundary.
- Use proxy only for legitimate privacy, enterprise egress, or approved regional testing.
- Do not rotate IP/account to bypass provider rate limits, bans, CAPTCHA, or abuse controls.
- Enforce TLS verification; never disable certificate verification as fallback.
- Detect proxy failure and fail closed for tasks requiring a designated egress policy; do not silently fall back to direct internet.
- Do not claim “no IP leak” without platform-level tests covering DNS, IPv4/IPv6, WebRTC, redirects, and reconnect races.
- For MVP, prefer standard HTTPS egress and omit per-account VPN until a clear compliant requirement exists.

## 7. Session isolation controls

- Isolate account profile, storage, cache, permissions, downloads.
- Encrypt session artifacts at rest where supported.
- Restrict IPC between WebView and native/backend.
- Strict CSP, origin allowlist, navigation allowlist, external link confirmation.
- No arbitrary JavaScript injection or fingerprint spoofing.
- Clear profile data on account unlink according to retention policy.

## 8. Prompt injection and agent safety

- System/developer policy separated from user and tool content.
- MCP/browser/file content marked untrusted.
- Agent cannot grant itself tools or permissions.
- Tool invocation requires policy check independent of model decision.
- Human approval for external side effects, deletion, financial actions, publishing, or access changes.
- Limit tool chain depth and total calls.
- Output moderation/policy validation where needed.

## 9. Audit and privacy

Audit events include actor, workspace, action, resource, result, timestamp, request/trace id, redacted metadata. Avoid storing full content unless necessary. Define retention, export, and deletion policy. Provide workspace-level data export and deletion workflow. Apply data minimization to account identity and provider usage.

## 10. Security checklist before production

- [ ] No hardcoded secrets; secret scan clean.
- [ ] TLS and certificate validation enforced.
- [ ] Auth/MFA and RBAC tested.
- [ ] Cross-tenant access tests pass.
- [ ] SSRF and DNS rebinding tests pass for MCP endpoints.
- [ ] Tool allowlist and approval gates verified.
- [ ] Logs/traces redact credentials and PII.
- [ ] Rate limits, timeouts, cancellation, resource limits enabled.
- [ ] Backup encrypted and restore tested.
- [ ] Dependency/container scanning completed.
- [ ] Threat model reviewed for every new integration.
