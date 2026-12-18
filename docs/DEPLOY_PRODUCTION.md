# Deploy Produksi Muse Creative Lab

Panduan menjalankan muse-lab sebagai layanan single-user di server sendiri
dengan TLS. Stack produksi: **Caddy** (TLS otomatis) → **nginx** (SPA +
proxy API/WebSocket) → **API Go** → **PostgreSQL**, semuanya lewat
`deploy/docker/compose.prod.yaml`. Hanya Caddy membuka port publik
(80/443); API, web, dan PostgreSQL hanya di jaringan internal compose.

> Compose `deploy/docker/compose.yaml` adalah untuk lokal/dev
> (`APP_ENV=local`, secret dev, port terbuka). Jangan dipakai produksi.

## Prasyarat

- Server Linux dengan Docker + Docker Compose v2.
- Domain (mis. `muse.example.com`) dengan DNS A/AAAA menunjuk ke server,
  port 80 dan 443 terbuka dari internet (untuk sertifikat Let's Encrypt).
  Tanpa domain publik, pakai sertifikat sendiri (lihat di bawah) atau
  jalankan hanya di jaringan privat/VPN.
- Backup file master key dan `.env.prod` di tempat aman terpisah.

## 1. Siapkan secret

Semua secret dibuat di server, tidak pernah di-commit:

```bash
cd deploy/docker
cp .env.prod.example .env.prod
chmod 600 .env.prod

# Master key vault (KEK envelope secret akun/MCP). Kehilangan file ini =
# secret tersimpan tidak bisa dibuka lagi. Backup terpisah!
openssl rand -base64 32 > master_key.txt
chmod 600 master_key.txt
```

Isi `.env.prod`:

| Variabel | Wajib | Keterangan |
| --- | --- | --- |
| `MUSE_DOMAIN` | ya | Domain publik, mis. `muse.example.com` |
| `ACME_EMAIL` | disarankan | Email notifikasi Let's Encrypt |
| `POSTGRES_PASSWORD` | ya | `openssl rand -hex 24` |
| `AUTH_SECRET` | ya | `openssl rand -hex 32` (≥32 karakter, unik) |
| `MASTER_KEY_FILE` | ya | Path file master key di host (default `./master_key.txt`) |
| `BACKUP_SCHEDULE_HOURS` | opsional | `>0` mengaktifkan backup terjadwal |
| `BACKUP_PASSWORD` | bila jadwal aktif | Password enkripsi backup terjadwal |
| `BACKUP_KEEP` | opsional | Jumlah file backup disimpan per workspace (default 14) |

Server **menolak start** (fail-fast) bila `APP_ENV` tidak eksplisit,
`AUTH_SECRET` kosong/placeholder/dev, master key kosong/dev, CORS `*`,
provider mock diaktifkan, atau `COOKIE_SECURE=false` di production.
Itu disengaja: deploy yang lupa konfigurasi tidak berubah diam-diam
menjadi instance dev.

## 2. Jalankan

```bash
docker compose -f deploy/docker/compose.prod.yaml \
  --env-file deploy/docker/.env.prod up -d --build

docker compose -f deploy/docker/compose.prod.yaml \
  --env-file deploy/docker/.env.prod ps
curl -fsS https://muse.example.com/healthz
```

Caddy mengambil sertifikat TLS otomatis pada request pertama. Buka
`https://muse.example.com`, daftar akun pertama (single-user: akun ini
pemilik workspace), lalu hubungkan akun Muse dan server MCP dari UI.
Secret akun/MCP tersimpan terenkripsi envelope di vault; master key
tidak pernah masuk database.

## Sertifikat sendiri (tanpa Let's Encrypt)

Taruh `cert.pem` + `key.pem` di `deploy/docker/certs/`, aktifkan mount
`./certs` di `compose.prod.yaml` dan baris `tls ...` di `Caddyfile`,
lalu `up -d` lagi. `MUSE_DOMAIN` tetap nama host yang dilayani.

## Keamanan yang sudah terpasang

- TLS + HSTS, header keamanan (CSP SPA, `nosniff`, frame deny,
  referrer/permissions policy) di Caddy + nginx + API.
- Refresh token cookie `HttpOnly; Secure; SameSite=Lax`, rotasi setiap
  refresh, reuse token lama mencabut semua sesi. Logout server-side,
  ganti password mencabut sesi lain, MFA TOTP + recovery code tersedia
  di Settings → Keamanan.
- Rate limit login/register/refresh dan webhook/GitHub per IP +
  per akun/endpoint (429 + `Retry-After`).
- API percaya `X-Forwarded-*` hanya karena `TRUST_PROXY=1` dan hanya
  Caddy/nginx internal yang bisa menjangkaunya. Jangan pernah
  mempublikasikan port API/PostgreSQL atau mengarahkan proxy lain
  langsung ke API tanpa meninjau ulang `TRUST_PROXY`.
- Webhook workflow/GitHub: delivery dobel tidak membuat run dobel
  (idempotency delivery). Node MCP/adapter tunduk pada policy binding
  tool agent pemiliknya.

## Backup & restore (DR)

Dua lapis:

1. **Backup aplikasi terenkripsi** (halaman Backup, atau terjadwal via
   `BACKUP_SCHEDULE_HOURS`): definisi + pengaturan + riwayat lengkap
   (knowledge, room & pesan, run, approval, audit, byte file room
   sampai batas total 16 MiB — yang melewati batas dinamai di laporan).
   Secret vault **tidak pernah** diekspor; setelah restore akun/MCP
   perlu reconnect dan trigger perlu disimpan ulang (secret baru).
   Run yang sedang aktif saat backup diparkir terminal saat restore
   agar tidak mengeksekusi ulang.
2. **Volume Docker**: `pgdata`, `file_data`, `backup_data`,
   `caddy_data`. Snapshot volume `pgdata` (atau `pg_dump`) tetap
   disarankan sebagai lapis kedua; file backup terjadwal ada di volume
   `backup_data` — salin keluar server secara berkala.

Restore: install stack kosong dengan master key **baru** (secret lama
memang tidak ikut), daftar akun, lalu impor file backup dari halaman
Backup. Nama/pengaturan workspace, definisi, dan riwayat kembali;
reconnect akun dan secret MCP sesudahnya.

## Lupa password / terkunci MFA

Tidak ada reset via email (single-user self-host). Dari server:

```bash
docker compose -f deploy/docker/compose.prod.yaml \
  --env-file deploy/docker/.env.prod exec api api reset-password email@anda
# ketik password baru (satu baris) lalu Enter
```

Perintah ini mencabut semua sesi dan menonaktifkan MFA agar pemilik
bisa masuk lagi; aktifkan MFA ulang dari Settings.

## Update & rollback

```bash
git pull
docker compose -f deploy/docker/compose.prod.yaml \
  --env-file deploy/docker/.env.prod up -d --build
```

Migrasi database berjalan otomatis saat API start dan bersifat
forward-only; sebelum update besar, buat backup aplikasi + snapshot
volume `pgdata`. Rollback = checkout versi lama + restore backup/volume
sebelum update (skema baru tidak selalu bisa dibaca binary lama).

## Batas verifikasi

Konfigurasi compose/Caddy/nginx di repo diverifikasi konsistensinya
(YAML valid, tidak ada `APP_ENV=local`/secret hardcode/port publik
selain Caddy). Penerbitan sertifikat nyata, HTTP/3, dan perilaku di
domain publik hanya terbukti saat dijalankan di server dengan DNS
nyata — periksa `docker compose logs caddy` pada deploy pertama.
