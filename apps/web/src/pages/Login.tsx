import { useEffect, useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { Eye, EyeOff, Lock, LogIn, Mail } from "lucide-react";
import { api, type AuthResponse } from "../lib/api";
import { setAccessToken } from "../lib/auth";
import { Button, Input, Checkbox } from "../components/ui";
import { AuthLayout } from "../components/AuthLayout";

const REMEMBER_KEY = "mcl:remember-email";

export function Login() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [remember, setRemember] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  useEffect(() => {
    const saved = localStorage.getItem(REMEMBER_KEY);
    if (saved) {
      setEmail(saved);
      setRemember(true);
    }
  }, []);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const res = await api.post<AuthResponse>("/auth/login", { email, password });
      if (remember) {
        localStorage.setItem(REMEMBER_KEY, email.trim());
      } else {
        localStorage.removeItem(REMEMBER_KEY);
      }
      setAccessToken(res.access_token);
      navigate("/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Login gagal");
    } finally {
      setLoading(false);
    }
  }

  return (
    <AuthLayout mascotSrc="/mascot-login.png">
      <h1 className="text-center text-[26px] font-bold leading-tight tracking-tight text-text">
        Selamat Datang Kembali
      </h1>
      <p className="mx-auto mt-1 max-w-[340px] text-center text-sm leading-snug text-text-muted">
        Masuk ke Muse Creative Lab untuk mengelola akun, agen, dan orkestrasi
        multi-agent Anda.
      </p>

      <form onSubmit={submit} className="mt-4 space-y-2.5">
        <Input
          id="login-email"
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
          id="login-password"
          label="Password"
          type={showPassword ? "text" : "password"}
          icon={<Lock className="h-4 w-4" />}
          value={password}
          onChange={setPassword}
          placeholder="Masukkan password"
          required
          autoComplete="current-password"
          endAdornment={
            <button
              type="button"
              onClick={() => setShowPassword((v) => !v)}
              aria-label={showPassword ? "Sembunyikan password" : "Tampilkan password"}
              className="cursor-pointer text-text-muted transition-colors hover:text-text"
            >
              {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          }
        />

        <div className="flex items-center justify-between pt-0.5">
          <Checkbox id="remember" checked={remember} onChange={setRemember}>
            Ingat saya
          </Checkbox>
          <Link
            to="/forgot-password"
            className="text-[13px] font-semibold text-brand-700 hover:underline"
          >
            Lupa password?
          </Link>
        </div>

        {error && (
          <p
            role="alert"
            className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger"
          >
            {error}
          </p>
        )}

        <Button type="submit" loading={loading} className="w-full">
          <LogIn className="h-4 w-4" />
          {loading ? "Memverifikasi…" : "Masuk"}
        </Button>
      </form>

      <p className="mt-auto pt-2 text-center text-[13px] text-text-muted">
        Belum punya akun?{" "}
        <Link to="/register" className="font-semibold text-brand-700 hover:underline">
          Daftar sekarang
        </Link>
      </p>
    </AuthLayout>
  );
}