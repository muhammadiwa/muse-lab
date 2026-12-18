import { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  Archive, ArrowDown, Blocks, Bot, CheckCircle2, GitBranch, Network, Play, Plus,
  Search, Send, ShieldCheck, Trash2, Workflow as WorkflowIcon, X, Zap,
} from "lucide-react";
import { api, type Agent, type Workflow, type WorkflowRun, startWorkflowRun } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Input, Modal, Pagination } from "../components/ui";
import {
  StepPropertiesFields, TriggerEditor, WorkflowStatusPill, agentNames,
  fmtDateTime, fmtDurationMs, fmtRelative, runDurationMs, saveWorkflowDrafts,
  configStr, newStepDraft, slugify, triggerLabel, validateWorkflow,
  workflowToDrafts, type StepDraft,
} from "./workflowShared";

const PAGE_SIZE = 10;

// StepForm carries every persisted step field, not just the editable
// ones: saving from this modal must never drop a node's config, canvas
// position, retry backoff, or escalation target (audit F2). Non-agent
// nodes keep their config/agent exactly as loaded; their detail config
// is edited in the Visual Builder.
interface StepForm {
  step_key: string;
  name: string;
  kind: string; // agent | approval | mcp | adapter | condition
  agent_id: string;
  prompt_template: string;
  depends_on: string;
  timeout_seconds: number;
  max_retry: number;
  on_error: string;
  output_artifact: string;
  config: Record<string, unknown>;
  pos_x: number;
  pos_y: number;
  retry_backoff_seconds: number;
  escalate_to: string;
}

const emptyStep = (): StepForm => ({
  step_key: "", name: "", kind: "agent", agent_id: "", prompt_template: "",
  depends_on: "", timeout_seconds: 0, max_retry: 0, on_error: "stop",
  output_artifact: "", config: {}, pos_x: 0, pos_y: 0,
  retry_backoff_seconds: 0, escalate_to: "",
});

const stepKindLabel: Record<string, string> = {
  agent: "Agent",
  approval: "Approval Gate",
  mcp: "MCP Tool",
  adapter: "Platform Adapter",
  condition: "Condition / Branch",
};

function stepConfigSummary(s: StepForm): string {
  const text = (key: string) => (typeof s.config?.[key] === "string" ? (s.config[key] as string) : "");
  switch (s.kind) {
    case "mcp":
      return `Server ${text("server_name") || text("server_id") || "—"} · tool ${text("tool_name") || "—"}`;
    case "adapter":
      return `Platform ${text("platform") || "—"} · server ${text("server_name") || text("server_id") || "—"} · tool ${text("tool_name") || "—"}`;
    case "condition":
      return `Sumber ${text("source_step") || "—"} · ${text("operator") || "—"} ${text("value")}` +
        (text("loop_target") ? ` · QA loop ke ${text("loop_target")}` : "");
    case "approval":
      return "Pause sampai disetujui manusia";
    default:
      return "";
  }
}

// Workflows is Stitch screen 07: header + active badge, featured template
// card, workflow table (trigger/agents/status/last run/success rate from
// real runs), and the embedded builder panel for the selected workflow.
export function Workflows() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [rows, setRows] = useState<Workflow[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [notice, setNotice] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  // Panel builder tertutup default di mobile agar daftar tidak memaksa
  // halaman sangat panjang; dibuka lewat tombol "Panel" di kartu.
  const [panelOpen, setPanelOpen] = useState(
    () => typeof window !== "undefined" && window.innerWidth >= 768,
  );

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Workflow | null>(null);
  const [form, setForm] = useState({ name: "", slug: "", description: "" });
  const [steps, setSteps] = useState<StepForm[]>([emptyStep()]);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");

  const [runTarget, setRunTarget] = useState<Workflow | null>(null);
  const [runInput, setRunInput] = useState("");
  const [running, setRunning] = useState(false);
  const [templateBusy, setTemplateBusy] = useState(false);

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      // Load every page: search/filter is client-side, so a single
      // 100-row page would silently hide older/newer workflows.
      const first = await api.get<{ workflows: Workflow[]; pagination?: { total_pages: number } }>(
        "/workflows?per_page=100&page=1");
      const allWorkflows = [...first.workflows];
      for (let page = 2; page <= (first.pagination?.total_pages ?? 1); page++) {
        const next = await api.get<{ workflows: Workflow[] }>(`/workflows?per_page=100&page=${page}`);
        allWorkflows.push(...next.workflows);
      }
      const wf = { workflows: allWorkflows };
      const ag = await api.get<{ agents: Agent[] }>("/agents?per_page=100");
      setRows(wf.workflows);
      setAgents(ag.agents);
      setError("");
      setSelectedId((prev) => {
        if (prev && wf.workflows.some((w) => w.id === prev)) return prev;
        return wf.workflows.find((w) => w.status === "published")?.id ?? wf.workflows[0]?.id ?? null;
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat workflow");
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => { setPage(1); }, [status, query]);

  const activeCount = rows.filter((r) => r.status === "published").length;
  const visible = rows.filter((r) =>
    (status === "all" || r.status === status) &&
    (query.trim() === "" || r.name.toLowerCase().includes(query.trim().toLowerCase()) ||
      r.slug.includes(query.trim().toLowerCase()) ||
      triggerLabel(r).toLowerCase().includes(query.trim().toLowerCase())));
  const pageCount = Math.max(1, Math.ceil(visible.length / PAGE_SIZE));
  const pageItems = visible.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);
  const selected = useMemo(
    () => rows.find((r) => r.id === selectedId) ?? null,
    [rows, selectedId],
  );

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
      step_key: s.step_key, name: s.name, kind: s.kind || "agent",
      agent_id: s.agent_id ?? "",
      prompt_template: s.prompt_template, depends_on: s.depends_on.join(", "),
      timeout_seconds: s.timeout_seconds ?? 0, max_retry: s.max_retry ?? 0,
      on_error: s.on_error || "stop", output_artifact: s.output_artifact ?? "",
      config: structuredClone(s.config ?? {}),
      pos_x: s.pos_x ?? 0, pos_y: s.pos_y ?? 0,
      retry_backoff_seconds: s.retry_backoff_seconds ?? 0,
      escalate_to: s.escalate_to ?? "",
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
      // Every field round-trips: editing name/description/agent here
      // must not destroy MCP/condition/approval/adapter config, canvas
      // positions, backoff, or escalation wiring loaded in openEdit.
      steps: steps.map((s, i) => ({
        step_key: s.step_key.trim() || slugify(s.name) || `langkah-${i + 1}`,
        name: s.name.trim(),
        kind: s.kind || "agent",
        agent_id: s.agent_id,
        prompt_template: s.prompt_template.trim(),
        depends_on: s.depends_on.split(",").map((d) => d.trim()).filter(Boolean),
        timeout_seconds: s.timeout_seconds,
        max_retry: s.max_retry,
        on_error: s.on_error,
        output_artifact: s.output_artifact,
        config: s.config ?? {},
        pos_x: s.pos_x,
        pos_y: s.pos_y,
        retry_backoff_seconds: s.retry_backoff_seconds,
        escalate_to: s.escalate_to,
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
      const run = await startWorkflowRun(runTarget.id, runInput.trim() ? { prompt: runInput.trim() } : {});
      setNotice(`Run workflow "${runTarget.name}" dimulai.`);
      setRunTarget(null);
      setRunInput("");
      await load();
      navigate(`/workflows/${runTarget.id}/runs/${run.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal memulai run");
    } finally {
      setRunning(false);
    }
  }

  async function openTemplate() {
    setTemplateBusy(true);
    setError("");
    try {
      const wf = await api.post<Workflow>("/workflows/from-template", { template: "content-pipeline" });
      navigate(`/workflows/${wf.id}/builder`);
    } catch (err) {
      setError(err instanceof Error
        ? `${err.message} — buat dan publish minimal satu agent dulu, lalu coba lagi.`
        : "Gagal membuat workflow dari template");
    } finally {
      setTemplateBusy(false);
    }
  }

  return (
    <div>
      <HeroBand
        title="Workflow & Automasi"
        description="Buat alur kerja multi-agent dengan trigger, kondisi, dan integrasi MCP."
        actions={
          <div className="flex items-center gap-2">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-brand-100 px-2.5 py-1 text-[12px] font-semibold text-brand-800">
              <span className="h-1.5 w-1.5 rounded-full bg-brand-700" />
              {activeCount} Workflow Aktif
            </span>
            <Button onClick={openCreate}><Plus className="h-4 w-4" /> Buat Workflow</Button>
          </div>
        }
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-text">{notice}</Card>}

      {/* Template Unggulan (Stitch 07) */}
      <Card className="mb-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 max-w-3xl">
            <div className="flex flex-wrap gap-1.5">
              <span className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">Template Unggulan</span>
              <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">9 Specialized Agents + QA Gate</span>
              <span className="rounded-full bg-[#2563EB]/10 px-2 py-0.5 text-[11px] font-semibold text-[#2563EB]">Threads · Instagram · Facebook</span>
            </div>
            <h2 className="mt-2 text-[17px] font-bold text-text">AI Multi-Agent Content Creation Pipeline</h2>
            <p className="mt-1 text-[13px] leading-relaxed text-text-muted">
              1 Brief → Orchestrator → Research + Ideation → Scriptwriter → Visual + Video →
              Platform Optimizer (Threads, IG Carousel/Reels, FB Post) → QA Gate →
              Human Approval → Publisher → Analytics Loop.
            </p>
          </div>
          <Button loading={templateBusy} onClick={() => void openTemplate()}>
            <Play className="h-4 w-4" /> Buka di Visual Builder
          </Button>
        </div>
      </Card>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-2">
          {["all", "draft", "published"].map((s) => (
            <button key={s} type="button" onClick={() => setStatus(s)}
              className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-3 md:py-1.5 ${status === s ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
              {s === "all" ? `Semua (${rows.length})` : `${s === "draft" ? "Draft" : "Aktif"} (${rows.filter((r) => r.status === s).length})`}
            </button>
          ))}
        </div>
        <label className="flex min-h-[48px] w-full items-center gap-2 rounded-full border border-border bg-surface px-3.5 md:min-h-0 md:w-auto md:py-2">
          <Search className="h-4 w-4 shrink-0 text-text-muted" />
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Cari workflow atau trigger…" aria-label="Cari workflow"
            className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none md:w-52 md:text-[13px]" />
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat workflow…</Card>
      ) : visible.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <WorkflowIcon className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {rows.length === 0 ? "Belum ada workflow. Klik \"Buat Workflow\" atau buka Template Unggulan di Visual Builder." : "Tidak ada workflow yang cocok dengan filter."}
        </Card>
      ) : (
        <>
        <ul className="mt-4 flex flex-col gap-3 md:hidden">
          {pageItems.map((wf) => (
            <li key={wf.id}>
              <Card className="p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <Link to={`/workflows/${wf.id}`} className="flex min-h-[44px] items-center truncate text-[15px] font-bold text-text">{wf.name}</Link>
                    <p className="truncate text-[12px] text-text-muted">{wf.slug} · {wf.steps.length} step · {wf.run_count} run</p>
                  </div>
                  <WorkflowStatusPill workflow={wf} />
                </div>
                <dl className="mt-3 space-y-1.5 border-t border-border pt-3 text-[12px]">
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Trigger</dt><dd className="truncate text-right font-semibold text-text">{triggerLabel(wf)}</dd></div>
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Agents</dt><dd className="truncate text-right font-semibold text-text">{agentNames(wf)}</dd></div>
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Run terakhir</dt><dd className="font-semibold text-text">{fmtRelative(wf.last_run_at)}</dd></div>
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Success rate</dt><dd className="font-semibold text-text">{wf.success_rate_percent === undefined ? "—" : `${wf.success_rate_percent.toFixed(1).replace(".", ",")}%`}</dd></div>
                </dl>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Link
                    to={`/workflows/${wf.id}/builder`}
                    className="flex min-h-[44px] flex-1 items-center justify-center rounded-md bg-brand-100 px-3 text-[13px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                  >
                    Builder
                  </Link>
                  <Link
                    to={`/workflows/${wf.id}`}
                    className="flex min-h-[44px] flex-1 items-center justify-center rounded-md border border-border px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                  >
                    Detail
                  </Link>
                  <button
                    type="button"
                    aria-expanded={panelOpen && selectedId === wf.id}
                    onClick={() => {
                      if (panelOpen && selectedId === wf.id) setPanelOpen(false);
                      else { setSelectedId(wf.id); setPanelOpen(true); }
                    }}
                    className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center rounded-md border border-border px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                  >
                    Panel
                  </button>
                  {wf.status === "published" && (
                    <button
                      type="button"
                      onClick={() => { setRunTarget(wf); setRunInput(""); }}
                      className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1 rounded-md bg-brand-700 px-3 text-[13px] font-semibold text-white focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                    >
                      <Play className="h-4 w-4" aria-hidden="true" /> Jalankan
                    </button>
                  )}
                </div>
              </Card>
            </li>
          ))}
        </ul>
        <Card className="mt-4 hidden overflow-x-auto p-0 md:block">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted"><tr>
              <th className="px-4 py-3">Workflow</th>
              <th className="hidden px-4 py-3 lg:table-cell">Trigger</th>
              <th className="hidden px-4 py-3 xl:table-cell">Agents</th>
              <th className="px-4 py-3">Status</th>
              <th className="hidden px-4 py-3 lg:table-cell">Last Run</th>
              <th className="px-4 py-3 text-right">Success Rate</th>
              <th className="px-4 py-3 text-right">Aksi</th>
            </tr></thead>
            <tbody>
              {pageItems.map((wf) => (
                <tr key={wf.id}
                  onClick={() => { setSelectedId(wf.id); setPanelOpen(true); }}
                  className={`cursor-pointer border-b border-border last:border-0 hover:bg-surface-muted/50 ${selectedId === wf.id ? "bg-brand-50/70" : ""}`}>
                  <td className="max-w-[200px] px-4 py-3 xl:max-w-[240px]">
                    <Link to={`/workflows/${wf.id}`} onClick={(e) => e.stopPropagation()}
                      className="font-semibold text-text hover:text-brand-700">{wf.name}</Link>
                    <p className="truncate text-[11px] text-text-muted">
                      {wf.slug} · {wf.steps.length} step · {wf.run_count} run
                    </p>
                  </td>
                  <td className="hidden whitespace-nowrap px-4 py-3 text-[13px] text-text-muted lg:table-cell">{triggerLabel(wf)}</td>
                  <td className="hidden max-w-[280px] px-4 py-3 text-[13px] text-text-muted xl:table-cell">
                    <span className="line-clamp-2">{agentNames(wf)}</span>
                  </td>
                  <td className="px-4 py-3"><WorkflowStatusPill workflow={wf} /></td>
                  <td className="hidden whitespace-nowrap px-4 py-3 text-[13px] text-text-muted lg:table-cell" title={fmtDateTime(wf.last_run_at)}>
                    {fmtRelative(wf.last_run_at)}
                  </td>
                  <td className="px-4 py-3 text-right">
                    {wf.success_rate_percent === undefined ? (
                      <span className="text-[13px] text-text-muted" title="Belum ada run selesai">—</span>
                    ) : (
                      <span className="text-[13px] font-bold text-brand-700"
                        title={`${wf.runs_succeeded} sukses · ${wf.runs_failed} gagal`}>
                        {wf.success_rate_percent.toFixed(1).replace(".", ",")}%
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3" onClick={(e) => e.stopPropagation()}>
                    <div className="flex justify-end gap-1">
                      {wf.status === "published" && (
                        <IconBtn title="Jalankan workflow" onClick={() => { setRunTarget(wf); setRunInput(""); }}>
                          <Play className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      {(wf.status === "draft" || wf.has_unpublished_changes) && (
                        <IconBtn
                          title={wf.has_unpublished_changes ? "Publish ulang (jadikan draft definisi live)" : "Publish workflow"}
                          onClick={() => void act(() => api.post(`/workflows/${wf.id}/publish`, {}), wf.has_unpublished_changes ? "Workflow dipublish ulang; definisi live diperbarui." : "Workflow dipublish.")}>
                          <Send className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      {wf.status === "published" && (
                        <IconBtn title="Kembalikan ke draft" onClick={() => void act(() => api.post(`/workflows/${wf.id}/unpublish`, {}), "Workflow kembali ke draft.")}>
                          <Archive className="h-3.5 w-3.5" />
                        </IconBtn>
                      )}
                      <Link to={`/workflows/${wf.id}/builder`}
                        className="flex h-9 items-center rounded-lg border border-border px-2.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text">
                        Builder
                      </Link>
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
        </>
      )}

      {visible.length > 0 && (
        <div className="mt-5">
          <Pagination page={Math.min(page, pageCount)} pageCount={pageCount} total={visible.length} noun="workflow" pageSize={PAGE_SIZE} onPage={setPage} />
        </div>
      )}

      {selected && panelOpen && (
        <EmbeddedBuilder
          key={selected.id}
          workflow={selected}
          agents={agents}
          onChanged={(msg) => { setNotice(msg); void load(); }}
          onError={setError}
          onClose={() => setPanelOpen(false)}
        />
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
                <div className="grid gap-2 min-[480px]:grid-cols-2">
                  <Input id={`wf-step-key-${i}`} label="Key" required value={s.step_key}
                    onChange={(v) => setSteps(steps.map((x, j) => j === i ? { ...x, step_key: v } : x))}
                    placeholder="riset" />
                  <Input id={`wf-step-deps-${i}`} label="Bergantung pada (key, koma)" value={s.depends_on}
                    onChange={(v) => setSteps(steps.map((x, j) => j === i ? { ...x, depends_on: v } : x))}
                    placeholder={i === 0 ? "—" : steps[i - 1].step_key || "key sebelumnya"} />
                </div>
                {s.kind !== "agent" && (
                  <div className="rounded-md border border-border bg-surface-muted/50 px-3 py-2 text-[12px] leading-snug text-text-muted">
                    <span className="font-bold text-text">{stepKindLabel[s.kind] ?? s.kind}</span>
                    {stepConfigSummary(s) && <> · {stepConfigSummary(s)}</>}
                    <br />
                    Konfigurasi node ini dipertahankan apa adanya saat disimpan
                    dari modal ini; ubah detailnya di Visual Builder.
                  </div>
                )}
                {s.kind === "agent" && (
                  <div>
                    <label htmlFor={`wf-step-agent-${i}`} className="mb-0.5 block text-[13px] font-semibold text-text">Agent</label>
                    <select id={`wf-step-agent-${i}`} required value={s.agent_id}
                      onChange={(e) => setSteps(steps.map((x, j) => j === i ? { ...x, agent_id: e.target.value } : x))}
                      className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                      <option value="">— pilih agent</option>
                      {agents.map((a) => <option key={a.id} value={a.id}>{a.display_name}</option>)}
                    </select>
                  </div>
                )}
                <div>
                  <label htmlFor={`wf-step-prompt-${i}`} className="mb-0.5 block text-[13px] font-semibold text-text">
                    {s.kind === "approval" ? "Pesan persetujuan" : "Template prompt"}
                  </label>
                  <textarea id={`wf-step-prompt-${i}`} required={s.kind === "agent"} value={s.prompt_template} rows={3}
                    onChange={(e) => setSteps(steps.map((x, j) => j === i ? { ...x, prompt_template: e.target.value } : x))}
                    placeholder={s.kind === "agent"
                      ? "Instruksi untuk agent. Pakai {{input}} dan {{previous_result}} bila perlu."
                      : "Opsional untuk node ini."}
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

// EmbeddedBuilder is the compact builder panel under the table (Stitch 07):
// node library, sequential step nodes, properties, execution logs.
function EmbeddedBuilder({
  workflow,
  agents,
  onChanged,
  onError,
  onClose,
}: {
  workflow: Workflow;
  agents: Agent[];
  onChanged: (msg: string) => void;
  onError: (msg: string) => void;
  onClose: () => void;
}) {
  const navigate = useNavigate();
  const [drafts, setDrafts] = useState<StepDraft[]>(() => workflowToDrafts(workflow));
  const [selectedKey, setSelectedKey] = useState<string>(workflow.steps[0]?.step_key ?? "__trigger");
  const [validated, setValidated] = useState<boolean | null>(null);
  const [issues, setIssues] = useState<string[]>([]);
  const [busy, setBusy] = useState("");
  const [latestRun, setLatestRun] = useState<WorkflowRun | null>(null);
  const [dirty, setDirty] = useState(false);

  const loadRun = useCallback(async () => {
    try {
      const res = await api.get<{ runs: WorkflowRun[] }>(`/workflows/${workflow.id}/runs?per_page=1`);
      setLatestRun(res.runs[0] ?? null);
    } catch {
      setLatestRun(null);
    }
  }, [workflow.id]);

  useEffect(() => { void loadRun(); }, [loadRun]);
  useEffect(() => {
    if (!latestRun || ["succeeded", "failed", "cancelled"].includes(latestRun.status)) return;
    const t = setInterval(() => { void loadRun(); }, 2500);
    return () => clearInterval(t);
  }, [latestRun, loadRun]);

  const selectedDraft = drafts.find((d) => d.step_key === selectedKey) ?? null;

  function updateDraft(next: StepDraft) {
    setDrafts(drafts.map((d) => (d.step_key === next.step_key ? next : d)));
    setDirty(true);
    setValidated(null);
  }

  function addStep(kind: string) {
    const draft = newStepDraft(kind, drafts, agents, selectedKey);
    setDrafts([...drafts, draft]);
    setSelectedKey(draft.step_key);
    setDirty(true);
    setValidated(null);
  }

  async function ensureSaved(): Promise<Workflow> {
    if (!dirty) return workflow;
    const saved = await saveWorkflowDrafts(workflow, drafts);
    setDrafts(workflowToDrafts(saved));
    setDirty(false);
    return saved;
  }

  async function doValidate() {
    setBusy("validate");
    try {
      const saved = await ensureSaved();
      const res = await validateWorkflow(saved.id);
      setValidated(res.valid);
      setIssues(res.issues);
      if (res.valid) onChanged("Workflow valid — semua step siap dijalankan.");
    } catch (e) {
      onError(e instanceof Error ? e.message : "Validasi gagal");
    } finally {
      setBusy("");
    }
  }

  async function doTestRun() {
    setBusy("test");
    try {
      const saved = await ensureSaved();
      const run = await api.post<WorkflowRun>(`/workflows/${saved.id}/test-run`, {
        input: { prompt: "Test run dari builder" },
      });
      onChanged("Test run dimulai.");
      navigate(`/workflows/${saved.id}/runs/${run.id}`);
    } catch (e) {
      onError(e instanceof Error ? e.message : "Test run gagal");
    } finally {
      setBusy("");
    }
  }

  async function doPublish() {
    setBusy("publish");
    try {
      const saved = await ensureSaved();
      const res = await validateWorkflow(saved.id);
      setValidated(res.valid);
      setIssues(res.issues);
      if (!res.valid) {
        onError("Publish ditahan: perbaiki dulu masalah validasi di panel builder.");
        return;
      }
      await api.post(`/workflows/${saved.id}/publish`, {});
      onChanged("Workflow dipublish dan aktif.");
    } catch (e) {
      onError(e instanceof Error ? e.message : "Publish gagal");
    } finally {
      setBusy("");
    }
  }

  const library = [
    { label: "Start Trigger", icon: Zap, action: () => setSelectedKey("__trigger") },
    { label: "Agent Node", icon: Bot, action: () => addStep("agent") },
    { label: "MCP Tool Node", icon: Blocks, action: () => addStep("mcp") },
    { label: "Platform Adapter", icon: Network, action: () => addStep("adapter") },
    { label: "Condition / Branch", icon: GitBranch, action: () => addStep("condition") },
    { label: "Approval Gate", icon: ShieldCheck, action: () => addStep("approval") },
  ];

  return (
    <Card className="mt-4 p-0">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-5 py-3.5">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-[15px] font-bold text-text">Builder: {workflow.name}</h2>
          {validated === true && (
            <span className="inline-flex items-center gap-1 rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">
              <CheckCircle2 className="h-3 w-3" /> Validated
            </span>
          )}
          {dirty && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[11px] font-semibold text-warning">Belum disimpan</span>}
          <Link to={`/workflows/${workflow.id}/builder`} className="flex min-h-[44px] items-center px-1 text-[12px] font-semibold text-brand-700 hover:underline md:min-h-0">
            Buka Visual Builder
          </Link>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" loading={busy === "validate"} onClick={() => void doValidate()} className="min-h-[44px] text-[13px] md:min-h-0 md:h-10">
            Validate
          </Button>
          <Button variant="secondary" loading={busy === "test"} onClick={() => void doTestRun()} className="min-h-[44px] text-[13px] md:min-h-0 md:h-10">
            <Play className="h-3.5 w-3.5" /> Test Run
          </Button>
          <Button loading={busy === "publish"} onClick={() => void doPublish()} className="min-h-[44px] text-[13px] md:min-h-0 md:h-10">
            Publish
          </Button>
          <button type="button" onClick={onClose} aria-label="Tutup panel builder" title="Tutup panel"
            className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-9 md:w-9">
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {issues.length > 0 && (
        <div className="border-b border-border bg-warning/5 px-5 py-2.5">
          {issues.map((issue) => (
            <p key={issue} className="text-[12px] text-text">• {issue}</p>
          ))}
        </div>
      )}

      <div className="grid min-w-0 xl:grid-cols-[220px_minmax(0,1fr)_300px]">
        {/* Node library */}
        <div className="border-b border-border p-4 lg:border-b-0 lg:border-r">
          <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">Node Library</p>
          <div className="space-y-2">
            {library.map((item) => (
              <button key={item.label} type="button" title={item.label}
                onClick={item.action}
                className="flex w-full cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-2.5 text-left text-[13px] font-medium text-text transition-colors hover:border-brand-700/50 hover:bg-brand-50">
                <item.icon className="h-4 w-4 shrink-0 text-brand-700" />
                {item.label}
              </button>
            ))}
          </div>
          <p className="mt-3 text-[11px] leading-snug text-text-muted">
            Klik node di tengah untuk mengubah propertinya. Fan-out paralel
            diatur lewat dependensi di Visual Builder.
          </p>
        </div>

        {/* Sequential nodes */}
        <div className="bg-surface-muted/40 p-4">
          <div className="mx-auto max-w-md space-y-0">
            <button type="button" onClick={() => setSelectedKey("__trigger")}
              className={`flex w-full cursor-pointer items-center gap-2.5 rounded-xl border bg-surface px-4 py-3 text-left shadow-card transition-colors ${selectedKey === "__trigger" ? "border-brand-700 ring-2 ring-brand-700/20" : "border-border hover:border-brand-700/40"}`}>
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-brand-100 text-brand-800">
                <Zap className="h-4 w-4" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-semibold text-text">
                  Start Trigger ({triggerLabel(workflow)})
                </span>
                <span className="block text-[11px] text-text-muted">
                  {workflow.status === "published" ? "Ready — workflow aktif" : "Draft — publish untuk mengaktifkan trigger"}
                </span>
              </span>
              <span className="text-[11px] font-semibold text-brand-700">
                {selectedKey === "__trigger" ? "Selected" : "Ready"}
              </span>
            </button>

            {drafts.map((draft) => (
              <div key={draft.step_key}>
                <div className="flex justify-center py-1 text-text-muted" aria-hidden="true">
                  <ArrowDown className="h-3.5 w-3.5" />
                </div>
                <button type="button" onClick={() => setSelectedKey(draft.step_key)}
                  className={`flex w-full cursor-pointer items-center gap-2.5 rounded-xl border bg-surface px-4 py-3 text-left shadow-card transition-colors ${selectedKey === draft.step_key ? "border-brand-700 bg-brand-50 ring-2 ring-brand-700/20" : "border-border hover:border-brand-700/40"}`}>
                  <span className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-[12px] font-bold ${draft.kind === "approval" ? "bg-warning/15 text-warning" : "bg-brand-100 text-brand-800"}`}>
                    {draft.kind === "approval" ? <ShieldCheck className="h-4 w-4" /> : draft.name.slice(0, 1).toUpperCase()}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] font-semibold text-text">{draft.name}</span>
                    <span className="block truncate text-[11px] text-text-muted">
                      {draft.kind === "approval"
                        ? "Human Approval · pause sampai disetujui"
                        : draft.kind === "mcp"
                          ? `MCP Tool · ${configStr(draft, "tool_name") || "tool belum dipilih"}`
                          : draft.kind === "adapter"
                            ? `Adapter ${configStr(draft, "platform")} · ${configStr(draft, "tool_name") || "tool belum dipilih"}`
                            : draft.kind === "condition"
                              ? `Kondisi atas ${configStr(draft, "source_step") || "—"}${configStr(draft, "loop_target") ? " · QA loop" : ""}`
                              : `${draft.agent_name || "Agent belum dipilih"}${draft.output_artifact ? ` · ${draft.output_artifact}` : ""}`}
                      {draft.depends_on.length > 1 ? ` · setelah ${draft.depends_on.join(", ")}` : ""}
                    </span>
                  </span>
                  {selectedKey === draft.step_key && (
                    <span className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">Selected</span>
                  )}
                </button>
              </div>
            ))}
            {drafts.length === 0 && (
              <p className="py-6 text-center text-[13px] text-text-muted">
                Belum ada step. Tambah Agent Node dari Node Library.
              </p>
            )}
          </div>
        </div>

        {/* Properties */}
        <div className="border-t border-border p-4 lg:border-l lg:border-t-0">
          {selectedKey === "__trigger" || !selectedDraft ? (
            <>
              <p className="mb-3 text-[11px] font-bold uppercase tracking-wide text-text-muted">
                Properties: Start Trigger
              </p>
              <TriggerEditor workflow={workflow} onSaved={() => onChanged("Trigger workflow disimpan.")} />
            </>
          ) : (
            <>
              <p className="mb-3 text-[11px] font-bold uppercase tracking-wide text-text-muted">
                Properties: {selectedDraft.name}
              </p>
              <div className="space-y-3">
                <div>
                  <label htmlFor="embedded-step-name" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Nama Node</label>
                  <input id="embedded-step-name" value={selectedDraft.name}
                    onChange={(e) => updateDraft({ ...selectedDraft, name: e.target.value })}
                    className="h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                </div>
                <StepPropertiesFields
                  draft={selectedDraft}
                  agents={agents}
                  allDrafts={drafts}
                  onChange={updateDraft}
                  idPrefix="embedded"
                />
                <Button loading={busy === "save"} className="h-10 w-full text-[13px]"
                  onClick={() => {
                    setBusy("save");
                    void ensureSaved()
                      .then(() => onChanged("Konfigurasi node disimpan."))
                      .catch((e: unknown) => onError(e instanceof Error ? e.message : "Gagal menyimpan node"))
                      .finally(() => setBusy(""));
                  }}>
                  Simpan Konfigurasi Node
                </Button>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Execution logs */}
      <div className="border-t border-border bg-surface-muted/40 px-5 py-3">
        <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">
          Execution Logs{latestRun ? ` (Run #${latestRun.id.slice(0, 8)})` : ""}
        </p>
        {latestRun ? (
          <p className="mt-1 break-words font-mono text-[12px] leading-relaxed text-text">
            [{fmtDateTime(latestRun.created_at)}] Trigger {latestRun.trigger_source}
            {latestRun.steps.map((st) => (
              <span key={st.id}>
                {" → "}{st.name} {st.status}
                {st.tokens !== undefined ? ` (${st.tokens.toLocaleString("id-ID")} tokens)` : ""}
                {st.error_code ? ` (${st.error_code})` : ""}
              </span>
            ))}
            {" "}({latestRun.status} · {fmtDurationMs(runDurationMs(latestRun))}){" "}
            <Link to={`/workflows/${workflow.id}/runs/${latestRun.id}`} className="font-sans font-semibold text-brand-700 hover:underline">
              Detail execution
            </Link>
          </p>
        ) : (
          <p className="mt-1 font-mono text-[12px] text-text-muted">
            Belum ada run. Publish lalu Jalankan, atau pakai Test Run.
          </p>
        )}
      </div>
    </Card>
  );
}
