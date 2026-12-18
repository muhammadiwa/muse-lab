import { Link } from "react-router-dom";
import { AuthLayout } from "../components/AuthLayout";
import { Card } from "../components/ui";

export function ForgotPassword() {
  return (
    <AuthLayout mascotSrc="/mascot-login.png">
      <h1 className="text-center text-2xl font-extrabold tracking-tight text-text">
        Lupa Password
      </h1>
      <p className="mx-auto mt-2 max-w-xs text-center text-sm text-text-muted">
        Muse Lab berjalan self-hosted tanpa layanan email, jadi reset
        password dilakukan pemilik server dari terminal: jalankan
        perintah <code className="font-mono text-[13px]">api reset-password email-anda</code> lalu
        masukkan password baru lewat stdin. Semua sesi lama dicabut dan MFA
        dinonaktifkan agar Anda bisa masuk kembali.
      </p>
      <p className="mt-7 text-center text-sm text-text-muted">
        Kembali ke{" "}
        <Link to="/login" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 hover:underline">
          halaman masuk
        </Link>
      </p>
    </AuthLayout>
  );
}

export function OAuthInfo() {
  return (
    <AuthLayout mascotSrc="/mascot-login.png">
      <h1 className="text-center text-[26px] font-bold leading-tight tracking-tight text-text">
        Login Sosial Belum Tersedia
      </h1>
      <p className="mx-auto mt-1 max-w-[340px] text-center text-sm leading-snug text-text-muted">
        Masuk dengan Google atau GitHub belum didukung pada versi ini. Silakan
        gunakan email dan password Anda.
      </p>
      <p className="mt-4 text-center text-[13px] text-text-muted">
        Kembali ke{" "}
        <Link to="/login" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 hover:underline">
          halaman masuk
        </Link>
      </p>
    </AuthLayout>
  );
}

function StaticPage({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="min-h-screen bg-bg px-4 py-12">
      <Card className="mx-auto max-w-2xl">
        <h1 className="text-2xl font-extrabold tracking-tight text-text">{title}</h1>
        <div className="mt-4 space-y-3 text-sm leading-relaxed text-text-muted">{children}</div>
        <p className="mt-8 text-sm">
          <Link to="/login" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 hover:underline">
            Kembali ke halaman masuk
          </Link>
        </p>
      </Card>
    </div>
  );
}

export function Terms() {
  return (
    <StaticPage title="Syarat Layanan">
      <p>
        Muse Creative Lab adalah control plane untuk mengelola akun Muse yang Anda
        miliki atau izinkan, agent, room kolaborasi, task, MCP tools, dan workflow.
      </p>
      <p>
        Platform ini tidak membuat atau menjual akun pihak ketiga, tidak mengakali
        autentikasi, rate limit, CAPTCHA, atau kontrol keamanan penyedia, dan tidak
        menjalankan kode arbitrer dari prompt agent di host Anda.
      </p>
      <p>
        Penggunaan fitur harus mematuhi ketentuan layanan masing-masing penyedia
        yang Anda hubungkan.
      </p>
    </StaticPage>
  );
}

export function Privacy() {
  return (
    <StaticPage title="Kebijakan Privasi">
      <p>
        Kredensial dan cookie penyedia disimpan terenkripsi (envelope encryption) di
        database dan tidak pernah ditampilkan kembali, dikirim ke log, trace, atau
        frontend setelah disimpan.
      </p>
      <p>
        Data audit disimpan terpisah dan direduksi otomatis dari nilai sensitif.
        Retensi pesan dan payload dapat dikonfigurasi per workspace.
      </p>
      <p>
        Anda dapat meminta ekspor atau penghapusan data workspace sesuai kebijakan
        retensi yang berlaku.
      </p>
    </StaticPage>
  );
}

// Halaman 404 untuk route tak dikenal di area terproteksi (sebelumnya
// diam-diam diarahkan ke Dashboard). Responsif: kartu tengah, tombol
// aksi bertumpuk penuh di mobile.
export function NotFound() {
  return (
    <div className="flex min-h-[60dvh] items-center justify-center px-1 py-10">
      <Card className="w-full max-w-md text-center">
        <p className="text-[13px] font-bold uppercase tracking-widest text-brand-700">404</p>
        <h1 className="mt-2 text-[22px] font-extrabold tracking-tight text-text md:text-2xl">
          Halaman Tidak Ditemukan
        </h1>
        <p className="mx-auto mt-2 max-w-sm text-sm leading-relaxed text-text-muted">
          Alamat yang Anda buka tidak ada di Muse Lab. Periksa kembali tautannya,
          atau kembali ke Dashboard untuk melanjutkan.
        </p>
        <div className="mt-6 flex flex-col gap-2 sm:flex-row sm:justify-center">
          <Link
            to="/"
            className="flex min-h-[46px] flex-1 items-center justify-center rounded-md bg-gradient-to-r from-brand-700 to-brand-800 px-4 text-[14px] font-semibold text-white transition-opacity hover:opacity-95 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 sm:flex-none sm:px-6"
          >
            Ke Dashboard
          </Link>
          <Link
            to="/agents"
            className="flex min-h-[46px] flex-1 items-center justify-center rounded-md border border-border bg-surface px-4 text-[14px] font-semibold text-text transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 sm:flex-none sm:px-6"
          >
            Lihat Agent
          </Link>
        </div>
      </Card>
    </div>
  );
}
