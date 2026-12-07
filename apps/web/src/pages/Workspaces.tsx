import { useEffect, useState } from "react";
import { api, type Workspace } from "../lib/api";
import { Button, Input, Card } from "../components/ui";

export function Workspaces() {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [error, setError] = useState("");

  async function load() {
    setLoading(true);
    try {
      const res = await api.get<{ workspaces: Workspace[] }>("/workspaces");
      setWorkspaces(res.workspaces);
    } catch {
      setError("Gagal memuat workspace");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
  }, []);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await api.post<Workspace>("/workspaces", { name, slug });
      setName("");
      setSlug("");
      setShowCreate(false);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat workspace");
    }
  }

  return (
    <div>
      <div className="mb-6 flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-text">Workspace</h1>
          <p className="text-sm text-text-muted">Kelola workspace tim AI Anda</p>
        </div>
        <Button onClick={() => setShowCreate((v) => !v)}>
          {showCreate ? "Batal" : "Buat Workspace"}
        </Button>
      </div>

      {showCreate && (
        <Card className="mb-6">
          <form onSubmit={create} className="space-y-4">
            <Input id="workspace-name" label="Nama" value={name} onChange={setName} required />
            <Input id="workspace-slug" label="Slug" value={slug} onChange={setSlug} placeholder="nama-workspace" required />
            {error && <p className="text-sm text-danger">{error}</p>}
            <Button type="submit">Simpan</Button>
          </form>
        </Card>
      )}

      {loading ? (
        <p className="text-sm text-text-muted">Memuat…</p>
      ) : workspaces.length === 0 ? (
        <Card className="text-center text-text-muted">
          Belum ada workspace. Buat workspace pertama Anda untuk memulai.
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {workspaces.map((ws) => (
            <Card key={ws.id}>
              <h2 className="font-semibold text-text">{ws.name}</h2>
              <p className="text-sm text-text-muted">{ws.slug}</p>
              {ws.role && (
                <span className="mt-2 inline-block rounded-full bg-brand-50 px-2 py-0.5 text-xs text-brand-800">
                  {ws.role}
                </span>
              )}
            </Card>
          ))}
        </div>
      )}
    </div>
  );
}