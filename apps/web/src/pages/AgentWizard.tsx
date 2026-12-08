import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowLeft, Bot, Check, Sparkles } from "lucide-react";
import { api, type Account, type Agent } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Input, StatusPill } from "../components/ui";

const STEPS = ["Identitas", "Akun Muse", "Persona", "MCP & Skill"];

export function AgentWizard() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [step, setStep] = useState(0);

  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [role, setRole] = useState("");
  const [desc, setDesc] = useState("");
  const [accountId, setAccountId] = useState("");
  const [persona, setPersona] = useState("");
  const [instruction, setInstruction] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  useEffect(() => {
    if (workspace) api.get<{ accounts: Account[] }>("/accounts").then((r) => setAccounts(r.accounts)).catch(() => {});
  }, [workspace]);

  async function createAgent() {
    return api.post<Agent>("/agents", { slug: slug || "agent-" + Date.now(), display_name: name, description: desc, role_key: role });
  }

  async function draft() {
    setError("");
    setBusy("draft");
    try {
      await createAgent();
      navigate("/agents");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan draft");
    } finally {
      setBusy("");
    }
  }

  async function createAndConnect(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    if (!name || !persona || !instruction) {
      setError("Nama, persona, dan instruksi wajib diisi.");
      return;
    }
    setBusy("connect");
    try {
      const agent = await api.post<Agent>("/agents", { slug: slug || "agent-" + Date.now(), display_name: name, description: desc, role_key: role });
      const version = await api.post<{ id: string }>(`/agents/${agent.id}/versions`, { persona_name: persona, system_instruction: instruction, provider_key: "mock", model_key: "mock-default" });
      await api.post(`/agents/${agent.id}/publish`, { version_id: version.id });
      if (accountId) {
        await api.put(`/agents/${agent.id}/accounts`, { bindings: [{ account_id: accountId, role: "primary", priority: 0 }] });
      }
      navigate("/agents");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat agent");
    } finally {
      setBusy("");
    }
  }

  const ready = Boolean(name && persona && instruction);

  return (
    <div>
      <button type="button" onClick={() => navigate("/agents")} className="mb-4 flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-text-muted hover:text-text">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen Agent
      </button>
      <div className="mb-4 flex items-start justify-between gap-4">
        <div>
          <h1 className="text-2xl font-extrabold tracking-tight text-text">Buat Muse Agent Baru</h1>
          <p className="mt-1 text-sm text-text-muted">Konfigurasi identitas, akun, dan persona agent.</p>
        </div>
      </div>

      {/* stepper */}
      <div className="mb-6 grid grid-cols-4 gap-2">
        {STEPS.map((s, i) => (
          <button key={s} type="button" onClick={() => setStep(i)} className={`cursor-pointer rounded-lg border px-3 py-2.5 text-left ${i === step ? "border-brand-700 bg-brand-50" : "border-border bg-surface"}`}>
            <span className={`text-[10px] font-bold ${i === step ? "text-brand-700" : "text-text-muted"}`}>STEP {i + 1}</span>
            <p className={`text-[13px] font-semibold ${i === step ? "text-brand-800" : "text-text"}`}>{s}</p>
          </button>
        ))}
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="grid gap-6 lg:grid-cols-3">
        <form onSubmit={createAndConnect} className="space-y-6 lg:col-span-2">
          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Bot className="h-4 w-4 text-brand-700" /> Identitas & Role</h2>
            <div className="grid gap-4 sm:grid-cols-2">
              <Input id="wiz-name" label="Nama Agent" value={name} onChange={setName} placeholder="Manager" required />
              <Input id="wiz-slug" label="Slug (opsional)" value={slug} onChange={setSlug} placeholder="manager" />
            </div>
            <Input id="wiz-role" label="Role / Jabatan" value={role} onChange={setRole} placeholder="AI Coordinator & Orchestrator" />
            <Input id="wiz-desc" label="Deskripsi" value={desc} onChange={setDesc} placeholder="Mengatur delegasi tugas ke agent lain…" />
          </Card>

          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Bot className="h-4 w-4 text-brand-700" /> Akun Muse Agent & Gateway</h2>
            <div>
              <label htmlFor="wiz-account" className="mb-0.5 block text-[13px] font-semibold text-text">Akun Muse Agent</label>
              <select id="wiz-account" value={accountId} onChange={(e) => setAccountId(e.target.value)} className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                <option value="">— pilih akun (opsional)</option>
                {accounts.map((a) => <option key={a.id} value={a.id}>{a.label} ({a.connection_status})</option>)}
              </select>
            </div>
            <div>
              <label className="mb-0.5 block text-[13px] font-semibold text-text">Gateway Node</label>
              <select className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" disabled>
                <option>gw-local (Primary)</option>
              </select>
            </div>
          </Card>

          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Bot className="h-4 w-4 text-brand-700" /> Persona, MCP Tools & Skill Base</h2>
            <Input id="wiz-persona" label="Nama Persona" value={persona} onChange={setPersona} placeholder="Manager" required />
            <div>
              <label htmlFor="wiz-instruction" className="mb-0.5 block text-[13px] font-semibold text-text">Instruksi Persona</label>
              <textarea id="wiz-instruction" value={instruction} onChange={(e) => setInstruction(e.target.value)} rows={5} required placeholder="Kamu adalah coordinator yang mendelegasikan tugas…" className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
            </div>
            <div className="flex flex-wrap gap-2">
              <span className="cursor-not-allowed rounded-full border border-border bg-surface-muted px-3 py-1.5 text-[13px] text-text-muted opacity-60">GitHub MCP (M4)</span>
              <span className="cursor-not-allowed rounded-full border border-border bg-surface-muted px-3 py-1.5 text-[13px] text-text-muted opacity-60">Slack MCP (M4)</span>
              <span className="cursor-not-allowed rounded-full border border-border bg-surface-muted px-3 py-1.5 text-[13px] text-text-muted opacity-60">Skill Base (P2)</span>
            </div>
          </Card>

          <div className="flex gap-2">
            <Button type="button" variant="secondary" onClick={() => navigate("/agents")}>Batal</Button>
            <Button type="button" variant="secondary" loading={busy === "draft"} onClick={() => { void draft(); }}>Simpan Draft</Button>
            <Button type="submit" loading={busy === "connect"} className="flex-1"><Sparkles className="h-4 w-4" /> Buat & Hubungkan Agent</Button>
          </div>
        </form>

        {/* live preview */}
        <div>
          <Card className="sticky top-20">
            <h3 className="text-[11px] font-bold uppercase tracking-wider text-text-muted">Live Preview</h3>
            <div className="mt-4 flex items-center gap-3">
              <span className="flex h-12 w-12 items-center justify-center rounded-full bg-brand-100 text-lg font-bold text-brand-800">{(name || "A").slice(0, 1).toUpperCase()}</span>
              <div>
                <p className="font-bold text-text">{name || "Nama Agent"}</p>
                <StatusPill status={ready ? "ready" : "draft"} />
              </div>
            </div>
            <p className="mt-3 text-[13px] text-text-muted">{role || "Role / jabatan"}</p>
            <div className="mt-4 space-y-2 rounded-lg bg-surface-muted p-3 text-[13px]">
              <div className="flex justify-between"><span className="text-text-muted">Akun Muse</span><span className="font-semibold text-text">{accounts.find((a) => a.id === accountId)?.label ?? "—"}</span></div>
              <div className="flex justify-between"><span className="text-text-muted">Gateway</span><span className="font-semibold text-text">gw-local (Primary)</span></div>
              <div className="flex justify-between"><span className="text-text-muted">Persona</span><span className="font-semibold text-text">{persona || "—"}</span></div>
            </div>
            <p className="mt-3 flex items-center gap-1.5 text-[11px] text-text-muted"><Check className="h-3.5 w-3.5 text-success" /> MCP/Skill aktif mulai M4</p>
          </Card>
        </div>
      </div>
    </div>
  );
}