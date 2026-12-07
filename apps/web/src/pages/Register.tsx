import { useState } from "react";
import { useNavigate, Link } from "react-router-dom";
import { api } from "../lib/api";
import { Button, Input, Card } from "../components/ui";

export function Register() {
  const [displayName, setDisplayName] = useState("");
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
    <div className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <h1 className="mb-1 text-xl font-bold text-text">Buat Akun</h1>
        <p className="mb-6 text-sm text-text-muted">Mulai bangun tim AI agent Anda</p>
        <form onSubmit={submit} className="space-y-4">
          <Input label="Nama" value={displayName} onChange={setDisplayName} required />
          <Input label="Email" type="email" value={email} onChange={setEmail} required />
          <Input label="Password" type="password" value={password} onChange={setPassword} required />
          {error && <p className="text-sm text-danger">{error}</p>}
          <Button type="submit" disabled={loading} className="w-full">
            {loading ? "Memuat…" : "Daftar"}
          </Button>
        </form>
        <p className="mt-4 text-sm text-text-muted">
          Sudah punya akun?{" "}
          <Link to="/login" className="text-brand-700 hover:underline">
            Masuk
          </Link>
        </p>
      </Card>
    </div>
  );
}