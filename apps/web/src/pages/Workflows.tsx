import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Archive, Play, Plus, Search, Send, Trash2, Workflow as WorkflowIcon } from "lucide-react";
import { api, type Agent, type Workflow } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Input, Modal, Pagination, StatusPill } from "../components/ui";

const PAGE_SIZE = 10;

interface StepForm {
  step_key: string;
  name: string;
  agent_id: string;
  prompt_template: string;
  depends_on: string;
}

const emptyStep = (): StepForm => ({ step_key: "", name: "", agent_id: "", prompt_template: "", depends_on: "" });

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

function slugify(v: string): string {
  return v.toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
}

export function Workflows() {
  const { workspace } = useSession();
  const [rows, setRows] = useState<Workflow[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [notice, setNotice] = useState("");

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Workflow | null>(null);
  const [form, setForm] = useState({ name: "", slug: "", description: "" });
  const [steps, setSteps] = useState<StepForm[]>([emptyStep()]);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");

  const [runTarget, setRunTarget] = useState<Workflow | null>(null);
  const [runInput, setRunInput] = useState("");
  const [running, setRunning] = useState(false);

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      const [wf, ag] = await Promise.all([
        api.get<{ workflows: Workflow[] }>("/workflows?per_page=100"),
        api.get<{ agents: Agent[] }>("/agents?per_page=100"),
      ]);
      setRows(wf.workflows);
      setAgents(ag.agents);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat workflow");
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => { setPage(1); }, [status, query]);

  const visible = rows.filter((r) =>
    (status === "all" || r.status === status) &&
    (query.trim() === "" || r.name.toLowerCase().includes(query.trim().toLowerCase()) || r.slug.includes(query.trim().toLowerCase())));
  const pageCount = Math.max(1, Math.ceil(visible.length / PAGE_SIZE));
  const pageItems = visible.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  function openCreate() {
    setEditing(null);
    setForm({ name: "", slug: "", description: "" });
    setSteps([emptyStep()]);
    setFormError("");
    setFormOpen(true);
  }

  function openEdit(wf: Workflow) {
    setEditing(wf);
    setForm({ name: wf.name, slug: wf.slug, description: wf.description ?? "" });
    setSteps(wf.steps.map((s) => ({
      step_key: s.step_key, name: s.name, agent_id: s.agent_id,
      prompt_template: s.prompt_template, depends_on: s.depends_on.join(", "),
    })));
    setFormError("");
    setFormOpen(true);
  }

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setFormError("");
    const body = {
      name: form.name.trim(),
      slug: form.slug.trim() || slugify(form.name),
      description: form.description.trim(),
      steps: steps.map((s, i) => ({
        step_key: s.step_key.trim() || slugify(s.name) || `langkah-${i + 1}`,
        name: s.name.trim(),
        agent_id: s.agent_id,
        prompt_template: s.prompt_template.trim(),
        depends_on: s.depends_on.split(",").map((d) => d.trim()).filter(Boolean),
      })),
    };
    try {
      if (editing) await api.patch(`/workflows/${editing.id}`, body);
      else await api.post("/workflows", body);
      setFormOpen(false);
      setNotice(editing ? "Workflow diperbarui." : "Workflow dibuat sebagai draft. Publish untuk bisa dijalankan.");
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Gagal menyimpan workflow");
    } finally {
      setSaving(false);
    }
  }

  async function act(fn: () => Promise<unknown>, okMsg: string) {
    setError("");
    try {
      await fn();
      setNotice(okMsg);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Aksi gagal");
    }
  }

  async function startRun(e: React.FormEvent) {
    e.preventDefault();
    if (!runTarget) return;
    setRunning(true);
    try {
      await api.post(`/workflows/${runTarget.id}/runs`, {
        input: runInput.trim() ? { prompt: runInput.trim() } : {},
      });
      setNotice(`Run workflow "${runTarget.name}" dimulai. Lihat riwayat di halaman detail.`);
      setRunTarget(null);
      setRunInput("");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal memulai run");
    } finally {
      setRunning(false);
    }
  }

  return (
    <div>
      <HeroBand
        title="Workflow"
        description="Alur multi-langkah di atas agent yang ada. Step berjalan berurutan sebagai task biasa; hasil step sebelumnya bisa dipakai lewat {{previous_result}}."
        actions={<Button onClick={openCreate}><Plus className="h-4 w-4" /> Buat Workflow</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-text">{notice}</Card>}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-2">
          {["all", "draft", "published"].map((s) => (
            <button key={s} type="button" onClick={() => setStatus(s)}
              className={`cursor-pointer rounded-full px-3 py-1.5 text-[13px] font-semibold transition-colors ${status === s ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
              {s === "all" ? `Semua (${rows.length})` : `${s === "draft" ? "Draft" : "Published"} (${rows.filter((r) => r.status === s).length})`}
            </button>
          ))}
        </div>
        <label className="flex items-center gap-2 rounded-full border border-border bg-surface px-3.5 py-2">
          <Search className="h-4 w-4 shrink-0 text-text-muted" />
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Cari workflow…" aria-label="Cari workflow"
            className="w-48 bg-transparent text-[13px] text-text placeholder:text-text-muted focus:outline-none" />
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat workflow…</Card>
      ) : visible.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <WorkflowIcon className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {rows.length === 0 ? "Belum ada workflow. Klik \"Buat Workflow\" untuk menyusun alur agent." : "Tidak ada workflow yang cocok dengan filter."}
        </Card>
      ) : (
        <Card className="mt-4 overflow-x-auto p-0">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-3">Workflow</th><th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Step</th><th className="px-4 py-3">Run</th>
              <th className="px-4 py-3">Run Terakhir</th><th className="px-4 py-3 text-right">Aksi</th>
            </tr></thead>
            <tbody>
              {pageItems.map((wf) => (
                <tr key={wf.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                  <td className="px-4 py-3">
                    <Link to={`/workflows/${wf.id}`} className="font-semibold text-text hover:text-brand-700">{wf.name}</Link>
                    <p className="text-[11px] text-text-muted">{wf.slug}{wf.description ? ` · ${wf.description}` : ""}</p>
                  </td>
                  <td className="px-4 py-3"><StatusPill status={wf.status} /></td>
                  <td className="px-4 py-3 text-text-muted">{wf.steps.length} step</td>
                  <td className="px-4 py-3 text-text-muted">{wf.run_count} run</td>
                  <td className="whitespace-nowrap px-4 py-3 text-[13px] text-text-muted">{fmtDate(wf.last_run_at)}</td>
                  <td className="px-4 py-3">
                    <div className="flex justify-end gap-1">
                      {wf.status === "published" && (
                        <IconBtn title="Jalankan workflow" onClick={() => { setRunTarget(wf); setRunInput(""); }}>
                          <Play className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      {wf.status === "draft" && (
                        <IconBtn title="Publish workflow" onClick={() => void act(() => api.post(`/workflows/${wf.id}/publish`, {}), "Workflow dipublish.")}>
                          <Send className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      {wf.status === "published" && (
                        <IconBtn title="Kembalikan ke draft" onClick={() => void act(() => api.post(`/workflows/${wf.id}/unpublish`, {}), "Workflow kembali ke draft.")}>
                          <Archive className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      <button type="button" onClick={() => openEdit(wf)}
                        className="cursor-pointer rounded-lg border border-border px-2.5 py-1.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text">
                        Edit
                      </button>
                      <IconBtn title="Arsipkan workflow" onClick={() => void act(() => api.del(`/workflows/${wf.id}`), "Workflow diarsipkan.")}>
                        <Trash2 className="h-3.5 w-3.5" />
                      </IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      {visible.length > 0 && (
        <div className="mt-5">
          <Pagination page={Math.min(page, pageCount)} pageCount={pageCount} total={visible.length} noun="workflow" pageSize={PAGE_SIZE} onPage={setPage} />
        </div>
      )}

      <Modal open={formOpen} title={editing ? "Edit Workflow" : "Buat Workflow"} onClose={() => setFormOpen(false)}>
        <form onSubmit={save} className="space-y-3">
          {formError && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">{formError}</p>}
          <Input id="wf-name" label="Nama" required value={form.name}
            onChange={(v) => setForm((f) => ({ ...f, name: v, slug: editing ? f.slug : slugify(v) }))}
            placeholder="mis. Riset lalu Ringkas" />
          <Input id="wf-slug" label="Slug" required value={form.slug}
            onChange={(v) => setForm((f) => ({ ...f, slug: v }))} placeholder="riset-lalu-ringkas" />
          <Input id="wf-description" label="Deskripsi" value={form.description}
            onChange={(v) => setForm((f) => ({ ...f, description: v }))} placeholder="Opsional" />

          <div className="space-y-3 pt-1">
            <p className="text-[13px] font-bold uppercase tracking-wide text-text-muted">Step (berurutan)</p>
            {steps.map((s, i) => (
              <div key={i} className="space-y-2 rounded-lg border border-border p-3">
                <div className="flex items-center justify-between">
                  <span className="text-[13px] font-semibold text-text">Step {i + 1}</span>
                  {steps.length > 1 && (
                    <button type="button" aria-label={`Hapus step ${i + 1}`}
                      onClick={() => setSteps(steps.filter((_, j) => j !== i))}
                      className="cursor-pointer rounded-md p-1 text-text-muted hover:bg-surface-muted hover:text-danger">
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
                <Input id={`wf-step-name-${i}`} label="Nama step" required value={s.name}
                  onChange={(v) => setSteps(steps.map((x, j) => j === i ? { ...x, name: v, step_key: x.step_key || slugify(v) } : x))}
                  placeholder="mis. Riset" />
                <div className="grid grid-cols-2 gap-2">
                  <Input id={`wf-step-key-${i}`} label="Key" required value={s.step_key}
                    onChange={(v) => setSteps(steps.map((x, j) => j === i ? { ...x, step_key: v } : x))}
                    placeholder="riset" />
                  <Input id={`wf-step-deps-${i}`} label="Bergantung pada (key, koma)" value={s.depends_on}
                    onChange={(v) => setSteps(steps.map((x, j) => j === i ? { ...x, depends_on: v } : x))}
                    placeholder={i === 0 ? "—" : steps[i - 1].step_key || "key sebelumnya"} />
                </div>
                <div>
                  <label htmlFor={`wf-step-agent-${i}`} className="mb-0.5 block text-[13px] font-semibold text-text">Agent</label>
                  <select id={`wf-step-agent-${i}`} required value={s.agent_id}
                    onChange={(e) => setSteps(steps.map((x, j) => j === i ? { ...x, agent_id: e.target.value } : x))}
                    className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                    <option value="">— pilih agent</option>
                    {agents.map((a) => <option key={a.id} value={a.id}>{a.display_name}</option>)}
                  </select>
                </div>
                <div>
                  <label htmlFor={`wf-step-prompt-${i}`} className="mb-0.5 block text-[13px] font-semibold text-text">Template prompt</label>
                  <textarea id={`wf-step-prompt-${i}`} required value={s.prompt_template} rows={3}
                    onChange={(e) => setSteps(steps.map((x, j) => j === i ? { ...x, prompt_template: e.target.value } : x))}
                    placeholder={"Instruksi untuk agent. Pakai {{input}} dan {{previous_result}} bila perlu."}
                    className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                </div>
              </div>
            ))}
            <Button variant="secondary" onClick={() => setSteps([...steps, { ...emptyStep(), depends_on: steps[steps.length - 1]?.step_key ?? "" }])}>
              <Plus className="h-4 w-4" /> Tambah Step
            </Button>
          </div>

          <div className="flex gap-2 pt-1">
            <Button type="submit" loading={saving} className="flex-1">{editing ? "Simpan Perubahan" : "Buat Workflow"}</Button>
            <Button variant="secondary" onClick={() => setFormOpen(false)}>Batal</Button>
          </div>
        </form>
      </Modal>

      <Modal open={runTarget !== null} title={runTarget ? `Jalankan "${runTarget.name}"` : "Jalankan Workflow"} onClose={() => setRunTarget(null)}>
        <form onSubmit={startRun} className="space-y-3">
          <div>
            <label htmlFor="wf-run-input" className="mb-0.5 block text-[13px] font-semibold text-text">Input awal {"({{input}})"}</label>
            <textarea id="wf-run-input" value={runInput} onChange={(e) => setRunInput(e.target.value)} rows={4}
              placeholder="Topik atau instruksi awal untuk step pertama…"
              className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
          </div>
          <div className="flex gap-2">
            <Button type="submit" loading={running} className="flex-1"><Play className="h-4 w-4" /> Mulai Run</Button>
            <Button variant="secondary" onClick={() => setRunTarget(null)}>Batal</Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}

function IconBtn({ title, onClick, children }: { title: string; onClick?: () => void; children: React.ReactNode }) {
  return (
    <button type="button" title={title} aria-label={title} onClick={onClick}
      className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text">
      {children}
    </button>
  );
}
