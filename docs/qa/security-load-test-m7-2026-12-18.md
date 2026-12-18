# Security + Load Test Dasar — M7 (2026-12-18)

Stack lokal VM (API :8080 binary hasil build M7, PostgreSQL :5433,
APP_ENV=local sehingga rate limit longgar; batas produksi dibuktikan
unit/integration test rate limiter). Bukan penetration test penuh.

Perintah: `node scripts/security-load-test.mjs` (BASE_URL + kredensial
user test via env, tidak disimpan di repo).

```
PASS  GET /healthz 200 — status=200
PASS  header x-content-type-options — nosniff
PASS  header x-frame-options — DENY
PASS  header referrer-policy — no-referrer
PASS  header content-security-policy API — default-src 'none'; frame-ancestors 'none'; base-uri 'none'
PASS  header permissions-policy
PASS  tanpa token /api/v1/me -> 401 — status=401
PASS  tanpa token /api/v1/me tidak membocorkan data
PASS  tanpa token /api/v1/workflows -> 401 — status=401
PASS  tanpa token /api/v1/workflows tidak membocorkan data
PASS  tanpa token /api/v1/agents -> 401 — status=401
PASS  tanpa token /api/v1/agents tidak membocorkan data
PASS  tanpa token /api/v1/backup/history -> 401 — status=401
PASS  tanpa token /api/v1/backup/history tidak membocorkan data
PASS  CORS origin asing tanpa allow-credentials — acao=null acac=null
PASS  body >80MiB ditolak (tidak diproses) — status=422
PASS  webhook workflow tak dikenal -> 404 — status=404
PASS  login 200 — status=200
PASS  cookie refresh HttpOnly — ada
PASS  cookie refresh SameSite=Lax
PASS  refresh token tidak di body
PASS  GET /me dengan token 200 — status=200
LOAD  GET /healthz: 300 req, concurrency=20, 0.15s, 1975.4 req/s, status={"200":300}, min=2.2ms mean=9.9ms p95=16.5ms max=23.0ms
LOAD  GET /readyz: 150 req, concurrency=10, 0.12s, 1244.8 req/s, status={"200":150}, min=1.9ms mean=8.0ms p95=43.1ms max=77.7ms
LOAD  GET /api/v1/me (auth): 150 req, concurrency=10, 0.18s, 823.3 req/s, status={"200":150}, min=1.6ms mean=12.0ms p95=61.3ms max=64.4ms
LOAD  GET /api/v1/workflows (auth): 100 req, concurrency=10, 0.51s, 197.9 req/s, status={"200":100}, min=8.1ms mean=50.2ms p95=102.8ms max=105.4ms
LOAD  POST /api/v1/auth/login salah: 30 req, concurrency=5, 4.57s, 6.6 req/s, status={"401":30}, min=201.6ms mean=743.6ms p95=3104.0ms max=3387.2ms
PASS  logout 200 — status=200
PASS  token setelah logout ditolak 401 — status=401

SEMUA CEK KEAMANAN LULUS
```

Catatan jujur:
- Login salah lambat karena Argon2id (disengaja) + antrean CPU VM 1,5 core.
- Latensi /api/v1/workflows dipengaruhi data workspace test yang besar.
- TLS/HSTS produksi tidak teruji di sini (tanpa Docker/domain nyata);
  header API + cookie teruji, konfigurasi Caddy/nginx teruji konsistensinya.
