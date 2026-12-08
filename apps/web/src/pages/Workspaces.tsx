import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, type Workspace } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Input, Card } from "../components/ui";
import { PageHeader } from "../components/AppShell";

export function Workspaces() {
  const { workspaces, selectWorkspace, refresh } = useSession();
  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [error, setError] = useState("");
  const navigate = useNavigate();

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    try {
      const ws = await api.post<Workspace>("/workspaces", { name, slug });
      setName("");
      setSlug("");
      setShowCreate(false);
      await refresh();
      selectWorkspace(ws.id);
      navigate("/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat workspace");
    }
  }

  function open(ws: Workspace) {
    selectWorkspace(ws.id);
    navigate("/");
  }

  return (
    <div>
      <PageHeader
        crumbs={["AI AGENT PLATFORM", "WORKSPACES"]}
        title="Pilih Workspace"
        description="Workspace adalah batas tenant untuk akun, agent, room, dan data Anda."
        actions={<Button onClick={() => setShowCreate((v) => !v)}>{showCreate ? "Batal" : "Buat Workspace"}</Button>}
      />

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

      {workspaces.length === 0 ? (
        <Card className="py-12 text-center text-sm text-text-muted">
          Belum ada workspace. Buat workspace pertama Anda untuk memulai.
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {workspaces.map((ws) => (
            <button
              key={ws.id}
              type="button"
              onClick={() => open(ws)}
              className="cursor-pointer rounded-lg border border-border bg-surface p-5 text-left shadow-card transition-colors hover:border-brand-700/40 hover:bg-brand-50"
            >
              <h2 className="font-semibold text-text">{ws.name}</h2>
              <p className="text-sm text-text-muted">{ws.slug}</p>
              {ws.role && (
                <span className="mt-2 inline-block rounded-full bg-brand-100 px-2 py-0.5 text-xs font-semibold text-brand-800">
                  {ws.role}
                </span>
              )}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}