import { useEffect, useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { Eye, EyeOff, Github, Lock, LogIn, Mail } from "lucide-react";
import { api, ApiError, type AuthResponse } from "../lib/api";
import { setAccessToken } from "../lib/auth";
import { useSession } from "../lib/session";
import { Button, Input, Checkbox } from "../components/ui";
import { AuthLayout } from "../components/AuthLayout";

const REMEMBER_KEY = "mcl:remember-email";

export function Login() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [remember, setRemember] = useState(false);
  const [mfaCode, setMfaCode] = useState("");
  const [mfaRequired, setMfaRequired] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();
  const { refresh } = useSession();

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
      const res = await api.post<AuthResponse>("/auth/login", {
        email, password,
        ...(mfaRequired && mfaCode.trim()
          ? (mfaCode.trim().length === 6
              ? { totp_code: mfaCode.trim() }
              : { recovery_code: mfaCode.trim() })
          : {}),
      });
      if (remember) {
        localStorage.setItem(REMEMBER_KEY, email.trim());
      } else {
        localStorage.removeItem(REMEMBER_KEY);
      }
      setAccessToken(res.access_token);
      // Refresh token: HttpOnly cookie set by the API, never stored in JS.
      await refresh();
      navigate("/");
    } catch (err) {
      if (err instanceof ApiError && err.code === "MFA_REQUIRED") {
        setMfaRequired(true);
        setError("Password benar. Masukkan kode MFA 6 digit dari aplikasi authenticator, atau recovery code.");
      } else {
        setError(err instanceof Error ? err.message : "Login gagal");
      }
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
              className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:text-text"
            >
              {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          }
        />

        {mfaRequired && (
          <Input
            id="login-mfa-code"
            label="Kode MFA / Recovery Code"
            value={mfaCode}
            onChange={setMfaCode}
            placeholder="6 digit TOTP atau recovery code"
            autoComplete="one-time-code"
          />
        )}

        <div className="flex items-center justify-between pt-0.5">
          <Checkbox id="remember" checked={remember} onChange={setRemember}>
            Ingat saya
          </Checkbox>
          <Link
            to="/forgot-password"
            className="flex min-h-[44px] items-center px-1 text-[13px] font-semibold text-brand-700 hover:underline md:min-h-0"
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

      <div className="mt-4">
        <div className="flex items-center gap-3 text-xs text-text-muted">
          <span className="h-px flex-1 bg-border" />
          atau masuk dengan
          <span className="h-px flex-1 bg-border" />
        </div>
        <div className="mt-3 grid grid-cols-2 gap-3">
          <Link
            to="/oauth-info"
            className="flex h-11 items-center justify-center gap-2 rounded-md border border-border bg-surface text-sm font-semibold text-text transition-colors hover:bg-surface-muted"
          >
            <svg viewBox="0 0 24 24" className="h-4 w-4" aria-hidden="true">
              <path
                fill="#4285F4"
                d="M23.5 12.3c0-.9-.1-1.5-.3-2.2H12v4.1h6.5c-.1 1.1-.8 2.7-2.4 3.8l3.7 2.9c2.3-2.1 3.7-5.2 3.7-8.6Z"
              />
              <path
                fill="#34A853"
                d="M12 24c3.2 0 5.9-1.1 7.9-2.9l-3.7-2.9c-1 .7-2.4 1.2-4.2 1.2-3.2 0-5.9-2.1-6.9-5L1.3 17.3C3.3 21.2 7.3 24 12 24Z"
              />
              <path
                fill="#FBBC05"
                d="M5.1 14.4c-.2-.7-.4-1.5-.4-2.4s.1-1.7.4-2.4L1.3 6.7C.5 8.3 0 10.1 0 12s.5 3.7 1.3 5.3l3.8-2.9Z"
              />
              <path
                fill="#EA4335"
                d="M12 4.7c1.8 0 3 .8 3.7 1.4l2.7-2.6C16.9 1.9 14.2 0 12 0 7.3 0 3.3 2.8 1.3 6.7l3.8 2.9c1-2.9 3.7-4.9 6.9-4.9Z"
              />
            </svg>
            Google
          </Link>
          <Link
            to="/oauth-info"
            className="flex h-11 items-center justify-center gap-2 rounded-md border border-border bg-surface text-sm font-semibold text-text transition-colors hover:bg-surface-muted"
          >
            <Github className="h-4 w-4" />
            GitHub
          </Link>
        </div>
      </div>

      <p className="mt-4 text-center text-[13px] text-text-muted">
        Belum punya akun?{" "}
        <Link to="/register" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 hover:underline md:min-h-0">
          Daftar sekarang
        </Link>
      </p>
    </AuthLayout>
  );
}