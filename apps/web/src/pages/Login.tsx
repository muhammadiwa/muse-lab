import { useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { Eye, EyeOff, Sparkles } from "lucide-react";
import { api, type AuthResponse } from "../lib/api";
import { setAccessToken } from "../lib/auth";
import { Button, Input } from "../components/ui";
import { AuthLayout } from "../components/AuthLayout";

export function Login() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const res = await api.post<AuthResponse>("/auth/login", { email, password });
      setAccessToken(res.access_token);
      navigate("/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Login gagal");
    } finally {
      setLoading(false);
    }
  }

  return (
    <AuthLayout>
      <div className="mb-8">
        <span className="mb-4 flex h-11 w-11 items-center justify-center rounded-xl bg-brand-700 text-white lg:hidden">
          <Sparkles className="h-6 w-6" />
        </span>
        <h1 className="text-2xl font-bold tracking-tight text-text">Selamat datang kembali</h1>
        <p className="mt-1.5 text-sm text-text-muted">
          Masuk untuk melanjutkan ke workspace Anda
        </p>
      </div>

      <form onSubmit={submit} className="space-y-5" noValidate={false}>
        <Input
          id="login-email"
          label="Email"
          type="email"
          value={email}
          onChange={setEmail}
          placeholder="nama@perusahaan.com"
          required
          autoComplete="email"
        />
        <Input
          id="login-password"
          label="Password"
          type={showPassword ? "text" : "password"}
          value={password}
          onChange={setPassword}
          placeholder="••••••••"
          required
          autoComplete="current-password"
          endAdornment={
            <button
              type="button"
              onClick={() => setShowPassword((v) => !v)}
              aria-label={showPassword ? "Sembunyikan password" : "Tampilkan password"}
              className="text-text-muted transition-colors hover:text-text"
            >
              {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          }
        />

        {error && (
          <p role="alert" className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
            {error}
          </p>
        )}

        <Button type="submit" loading={loading} className="w-full">
          {loading ? "Memverifikasi…" : "Masuk"}
        </Button>
      </form>

      <p className="mt-6 text-center text-sm text-text-muted">
        Belum punya akun?{" "}
        <Link to="/register" className="font-medium text-brand-700 hover:underline">
          Buat akun
        </Link>
      </p>
    </AuthLayout>
  );
}