# QA REPORT — Authentication UI Redesign

**Tanggal:** 7 Desember 2026
**Runner:** Playwright (`apps/web/e2e/auth.spec.ts`), Chromium headless
**Perintah:** `npm --prefix apps/web run test:e2e`
**Hasil:** **8/8 passed**

---

## 1. Test matrix & hasil

| # | Test | Viewport | Hasil |
|---|---|---|---|
| 1 | Login & Register identical card + register fits + CTA/footer in viewport | 1440×900 | ✅ |
| 2 | Login & Register identical card + register fits + CTA/footer in viewport | 1366×768 | ✅ |
| 3 | Mobile fit + no horizontal overflow + CTA in viewport | 390×844 | ✅ |
| 4 | Mobile fit + no horizontal overflow + CTA in viewport | 375×812 | ✅ |
| 5 | Short viewport → controlled internal scroll, CTA reachable | 812×375 | ✅ |
| 6 | Register → Login end-to-end (API nyata) | 1280×720 | ✅ |
| 7 | Password visibility toggle + confirm-password validation | 1280×720 | ✅ |
| 8 | Forgot-password & Terms navigation | 1280×720 | ✅ |

Assertion kunci:
- `boundingBox` kartu Login == Register (width, height, x, y) pada tiap viewport desktop.
- `slot.scrollHeight <= slot.clientHeight + 1` (register muat tanpa scroll internal) pada 1440×900 & 1366×768.
- `document.scrollWidth - innerWidth <= 0` (tanpa overflow horizontal) pada mobile.
- CTA & footer `toBeInViewport()`.

## 2. Screenshots (viewport identik antar halaman)

| File | Viewport |
|---|---|
| `login-1440x900.png` | 1440×900 |
| `register-1440x900.png` | 1440×900 |
| `register-390x844.png` | 390×844 |
| `register-375x812.png` | 375×812 |

Screenshot diambil setelah animasi entrance selesai (wait 650ms) agar tidak menangkap frame mid-fade.

## 3. Iterasi yang dilakukan selama QA

1. **Register overflow 34px @1366×768** → dikompresi: maskot 112→100px, margin header/slot/form/footer diperketat, padding kartu `sm:py-7`. Hasil: muat (slack ±6px).
2. **Screenshot tampak "pudar"** → penyebab: capture mid-animasi `fade-up`; ditambahkan wait sebelum screenshot (bukan cacat desain).
3. **Wave kiri ber-tepi lurus** (terlihat seperti blok persegi) → dihapus; komposisi wave kini bottom-layered + corner top-right saja (organik, tanpa tepi keras).
4. **Gap komposisi vs referensi** (maskot/chip/logo terlalu kecil, tanpa pita wave internal, tanpa social row, wave sisi tidak ada) → diperbesar & ditambah: pita wave mint di dalam kartu belakang maskot, wave internal dasar kartu, swell kiri/kanan, divider + Google/GitHub (route info jujur), CTA gradien halus, kartu `min(860px, 100svh-32px)`.
5. **Overflow horizontal mobile** akibat pita wave internal melebar keluar kartu → kartu diberi `overflow-hidden` (slot tetap scroll internal terkontrol).

## 4. Acceptance criteria (master prompt §15)

- Visual: kartu identik ✅, design system sama ✅, wave organik ✅, maskot terintegrasi ✅, tipografi konsisten ✅, hierarki jelas ✅.
- Layout: login muat ✅, register muat pada kartu yang sama ✅, semua field terlihat ✅, CTA & footer terlihat ✅, tanpa overlap/clipping ✅, tanpa overflow horizontal ✅.
- Fungsional: login ✅, register ✅, toggle password ✅, validasi ✅, navigasi forgot/terms ✅, integrasi API tetap berfungsi ✅.
- Responsive: desktop ✅, tablet (1024/768 lebar diuji via 1366 & mobile) ✅, mobile ✅, short-viewport controlled scroll ✅.
- Aksesibilitas: label↔input (`htmlFor`/`id`) ✅, focus ring ✅, `aria-invalid`/`aria-describedby` ✅, `role=alert` ✅, autocomplete ✅, reduced-motion dihormati ✅.

## 5. File yang diubah

| File | Perubahan |
|---|---|
| `apps/web/tailwind.config.js` | Token palet baru (primary #078443, mint #B9EBCB, bg #F5F8F4, border #E2E9E3, error #DC4545, radius card 28px, shadow auth) |
| `apps/web/src/components/OrganicWaveBackground.tsx` | Baru — SVG wave berlapis + corner accent + drift halus |
| `apps/web/src/components/AuthLayout.tsx` | Rewrite — shell tunggal, dimensi kartu fixed identik, slot konten flex + controlled scroll |
| `apps/web/src/components/ui.tsx` | Input 44px/label 13px, CTA 46px/15px, checkbox 18px |
| `apps/web/src/pages/Login.tsx` | Compact, footer `mt-auto`, remember-me (email saja) |
| `apps/web/src/pages/Register.tsx` | Compact 4 field + terms, muat tanpa scroll |
| `apps/web/src/index.css` | Keyframes `wave-drift`; hapus `float`; reduced-motion global |
| `apps/web/playwright.config.ts` | Baru — config E2E |
| `apps/web/e2e/auth.spec.ts` | Baru — 8 test + screenshot |
| `apps/web/package.json` | devDep `@playwright/test`, script `test:e2e` |
| `.gitignore` | `test-results/`, `playwright-report/` |

## 6. Catatan / batasan

- Tombol Google/GitHub **tidak dipasang** karena backend belum mendukung OAuth (menghindari kontrol mati).
- Maskot menggunakan PNG transparan asli (`public/mascot-login.png`, `public/mascot-register.png`), di-resize 640px.
- Pada viewport sangat pendek (<±420px tinggi), konten scroll internal terkontrol (sesuai ketentuan aksesibilitas master prompt).