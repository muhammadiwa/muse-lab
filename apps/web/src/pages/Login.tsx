import { useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { api, type AuthResponse } from "../lib/api";
import { setAccessToken } from "../lib/auth";
import { Button, Input, Card } from "../components/ui";

export function Login() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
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
    <div className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <h1 className="mb-1 text-xl font-bold text-text">Muse Creative Lab</h1>
        <p className="mb-6 text-sm text-text-muted">Masuk ke workspace Anda</p>
        <form onSubmit={submit} className="space-y-4">
          <Input label="Email" type="email" value={email} onChange={setEmail} required />
          <Input label="Password" type="password" value={password} onChange={setPassword} required />
          {error && <p className="text-sm text-danger">{error}</p>}
          <Button type="submit" disabled={loading} className="w-full">
            {loading ? "Memuat…" : "Masuk"}
          </Button>
        </form>
        <p className="mt-4 text-sm text-text-muted">
          Belum punya akun?{" "}
          <Link to="/register" className="text-brand-700 hover:underline">
            Daftar
          </Link>
        </p>
      </Card>
    </div>
  );
}