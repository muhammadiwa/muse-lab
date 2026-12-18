import { useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { Eye, EyeOff, Lock, Mail, User, UserPlus } from "lucide-react";
import { api } from "../lib/api";
import { Button, Input, Checkbox } from "../components/ui";
import { AuthLayout } from "../components/AuthLayout";

export function Register() {
  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [showConfirm, setShowConfirm] = useState(false);
  const [agree, setAgree] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    if (password.length < 8) {
      setError("Password minimal 8 karakter.");
      return;
    }
    if (password !== confirm) {
      setError("Konfirmasi password tidak sama.");
      return;
    }
    if (!agree) {
      setError("Anda harus menyetujui Syarat Layanan dan Kebijakan Privasi.");
      return;
    }
    setLoading(true);
    try {
      await api.post("/auth/register", {
        display_name: displayName,
        email,
        password,
      });
      navigate("/login");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Registrasi gagal");
    } finally {
      setLoading(false);
    }
  }

  return (
    <AuthLayout mascotSrc="/mascot-register.png">
      <h1 className="text-center text-[26px] font-bold leading-tight tracking-tight text-text">
        Buat Akun Baru
      </h1>
      <p className="mx-auto mt-1 max-w-[360px] text-center text-sm leading-snug text-text-muted">
        Mulai kelola multi-akun Muse, buat agent, hubungkan MCP, dan jalankan
        orkestrasi AI dalam satu platform.
      </p>

      <form onSubmit={submit} className="mt-1 space-y-2">
        <Input
          id="register-name"
          label="Nama Lengkap"
          icon={<User className="h-4 w-4" />}
          value={displayName}
          onChange={setDisplayName}
          placeholder="Masukkan nama lengkap"
          required
          autoComplete="name"
        />
        <Input
          id="register-email"
          label="Email"
          type="email"
          icon={<Mail className="h-4 w-4" />}
          value={email}
          onChange={setEmail}
          placeholder="Masukkan email aktif"
          required
          autoComplete="email"
        />
        <Input
          id="register-password"
          label="Password"
          type={showPassword ? "text" : "password"}
          icon={<Lock className="h-4 w-4" />}
          value={password}
          onChange={setPassword}
          placeholder="Buat password (minimal 8 karakter)"
          required
          autoComplete="new-password"
          endAdornment={
            <button
              type="button"
              onClick={() => setShowPassword((v) => !v)}
              aria-label={showPassword ? "Sembunyikan password" : "Tampilkan password"}
              className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:text-text"
            >
              {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          }
        />
        <Input
          id="register-confirm"
          label="Konfirmasi Password"
          type={showConfirm ? "text" : "password"}
          icon={<Lock className="h-4 w-4" />}
          value={confirm}
          onChange={setConfirm}
          placeholder="Ulangi password"
          required
          autoComplete="new-password"
          endAdornment={
            <button
              type="button"
              onClick={() => setShowConfirm((v) => !v)}
              aria-label={showConfirm ? "Sembunyikan password" : "Tampilkan password"}
              className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:text-text"
            >
              {showConfirm ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          }
        />

        <Checkbox id="agree" checked={agree} onChange={setAgree}>
          Saya setuju dengan{" "}
          <Link to="/terms" className="font-semibold text-brand-700 hover:underline">
            Syarat Layanan
          </Link>{" "}
          dan{" "}
          <Link to="/privacy" className="font-semibold text-brand-700 hover:underline">
            Kebijakan Privasi
          </Link>
        </Checkbox>

        {error && (
          <p
            role="alert"
            className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger"
          >
            {error}
          </p>
        )}

        <Button type="submit" loading={loading} className="w-full">
          <UserPlus className="h-4 w-4" />
          {loading ? "Membuat akun…" : "Daftar Sekarang"}
        </Button>
      </form>

      <p className="mt-2 text-center text-[13px] text-text-muted">
        Sudah punya akun?{" "}
        <Link to="/login" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 hover:underline md:min-h-0">
          Masuk di sini
        </Link>
      </p>
    </AuthLayout>
  );
}