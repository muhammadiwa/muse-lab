import { useCallback, useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Bot, GitCommitVertical, Link2, Plus } from "lucide-react";
import { api, type Account, type Agent, type AgentVersion } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Input, Modal, StatusPill } from "../components/ui";

export function Agents() {
  const { workspace } = useSession();
  const [params, setParams] = useSearchParams();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");

  const [createOpen, setCreateOpen] = useState(params.get("new") === "1");
  const [slug, setSlug] = useState("");
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [role, setRole] = useState("");

  const [versionFor, setVersionFor] = useState<Agent | null>(null);
  const [persona, setPersona] = useState("");
  const [instruction, setInstruction] = useState("");

  const [bindFor, setBindFor] = useState<Agent | null>(null);
  const [selected, setSelected] = useState<Record<string, string>>({});

  const load = useCallback(() => {
    if (!workspace) return;
    Promise.all([
      api.get<{ agents: Agent[] }>("/agents"),
      api.get<{ accounts: Account[] }>("/accounts"),
    ])
      .then(([a, c]) => {
        setAgents(a.agents);
        setAccounts(c.accounts);
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace]);

  useEffect(load, [load]);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await api.post("/agents", { slug, display_name: name, description: desc, role_key: role });
      setCreateOpen(false);
      setParams({});
      setSlug(""); setName(""); setDesc(""); setRole("");
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat agent");
    }
  }

  async function createVersion(e: React.FormEvent) {
    e.preventDefault();
    if (!versionFor) return;
    setError("");
    try {
      await api.post(`/agents/${versionFor.id}/versions`, {
        persona_name: persona,
        system_instruction: instruction,
        provider_key: "mock",
        model_key: "mock-default",
      });
      setVersionFor(null);
      setPersona(""); setInstruction("");
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat versi");
    }
  }

  async function publish(agent: Agent) {
    setError("");
    try {
      const { versions } = await api.get<{ versions: AgentVersion[] }>(`/agents/${agent.id}/versions`);
      if (versions.length === 0) {
        setError("Buat versi terlebih dahulu sebelum publish.");
        return;
      }
      await api.post(`/agents/${agent.id}/publish`, { version_id: versions[0].id });
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal publish");
    }
  }

  function openBind(agent: Agent) {
    setBindFor(agent);
    setSelected({});
  }

  async function saveBindings() {
    if (!bindFor) return;
    setError("");
    const bindings = Object.entries(selected).map(([accountId, role2]) => ({
      account_id: accountId,
      role: role2,
      priority: 0,
    }));
    try {
      await api.put(`/agents/${bindFor.id}/accounts`, { bindings });
      setBindFor(null);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan binding");
    }
  }

  return (
    <div>
      <PageHeader
        crumbs={["AI AGENT PLATFORM", (workspace?.name ?? "").toUpperCase(), "AGENTS"]}
        title="Manajemen Agent"
        description="Buat persona, versioning konfigurasi, dan ikat akun provider untuk setiap agent."
        actions={<Button onClick={() => setCreateOpen(true)}><Plus className="h-4 w-4" /> Buat Agent</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      {agents.length === 0 ? (
        <Card className="py-12 text-center text-sm text-text-muted">
          Belum ada agent. Klik "Buat Agent" untuk memulai.
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {agents.map((a) => (
            <Card key={a.id} className="flex flex-col p-4">
              <div className="flex items-start justify-between gap-2">
                <span className="flex h-10 w-10 items-center justify-center rounded-full bg-brand-100 text-sm font-bold text-brand-800">
                  {a.display_name.slice(0, 1).toUpperCase()}
                </span>
                <StatusPill status={a.status} />
              </div>
              <h3 className="mt-3 text-[15px] font-bold text-text">{a.display_name}</h3>
              <p className="text-[12px] text-text-muted">/{a.slug}{a.role_key ? ` · ${a.role_key}` : ""}</p>
              {a.description && <p className="mt-2 line-clamp-2 text-[12px] text-text-muted">{a.description}</p>}
              <p className="mt-2 text-[12px] text-text-muted">
                {a.active_version_id ? "Versi aktif tersedia" : "Belum ada versi dipublish"}
              </p>
              <div className="mt-auto grid grid-cols-3 gap-2 pt-4">
                <Button variant="secondary" className="h-9 px-2 text-[12px]" onClick={() => setVersionFor(a)}>
                  <GitCommitVertical className="h-3.5 w-3.5" /> Versi
                </Button>
                <Button variant="secondary" className="h-9 px-2 text-[12px]" onClick={() => publish(a)}>
                  Publish
                </Button>
                <Button variant="secondary" className="h-9 px-2 text-[12px]" onClick={() => openBind(a)}>
                  <Link2 className="h-3.5 w-3.5" /> Akun
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}

      <Modal open={createOpen} title="Buat Agent" onClose={() => { setCreateOpen(false); setParams({}); }}>
        <form onSubmit={create} className="space-y-4">
          <Input id="agent-name" label="Nama" value={name} onChange={setName} placeholder="Manager" required />
          <Input id="agent-slug" label="Slug" value={slug} onChange={setSlug} placeholder="manager" required />
          <Input id="agent-role" label="Role" value={role} onChange={setRole} placeholder="Coordinator & Orchestrator" />
          <Input id="agent-desc" label="Deskripsi" value={desc} onChange={setDesc} placeholder="Mengatur delegasi tugas…" />
          <Button type="submit" className="w-full">Simpan</Button>
        </form>
      </Modal>

      <Modal open={versionFor !== null} title={`Versi baru — ${versionFor?.display_name ?? ""}`} onClose={() => setVersionFor(null)}>
        <form onSubmit={createVersion} className="space-y-4">
          <Input id="version-persona" label="Nama Persona" value={persona} onChange={setPersona} placeholder="Manager" required />
          <label htmlFor="version-instruction" className="mb-0.5 block text-[13px] font-semibold text-text">
            System Instruction
          </label>
          <textarea
            id="version-instruction"
            value={instruction}
            onChange={(e) => setInstruction(e.target.value)}
            rows={4}
            required
            placeholder="Kamu adalah coordinator yang mendelegasikan tugas…"
            className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
          <Button type="submit" className="w-full">Buat Versi</Button>
        </form>
      </Modal>

      <Modal open={bindFor !== null} title={`Binding akun — ${bindFor?.display_name ?? ""}`} onClose={() => setBindFor(null)}>
        {accounts.length === 0 ? (
          <p className="text-sm text-text-muted">Belum ada akun terhubung. Hubungkan akun di halaman Multi Account.</p>
        ) : (
          <div className="space-y-3">
            {accounts.map((acc) => (
              <div key={acc.id} className="flex items-center justify-between gap-3">
                <span className="flex items-center gap-2 text-sm text-text">
                  <Bot className="h-4 w-4 text-text-muted" /> {acc.label}
                </span>
                <select
                  aria-label={`Role binding ${acc.label}`}
                  value={selected[acc.id] ?? ""}
                  onChange={(e) =>
                    setSelected((prev) => {
                      const next = { ...prev };
                      if (e.target.value === "") delete next[acc.id];
                      else next[acc.id] = e.target.value;
                      return next;
                    })
                  }
                  className="cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] focus:outline-none focus:ring-2 focus:ring-brand-700/30"
                >
                  <option value="">— tidak di-bind</option>
                  <option value="primary">primary</option>
                  <option value="fallback">fallback</option>
                </select>
              </div>
            ))}
            <Button className="w-full" onClick={saveBindings}>Simpan Binding</Button>
          </div>
        )}
      </Modal>
    </div>
  );
}