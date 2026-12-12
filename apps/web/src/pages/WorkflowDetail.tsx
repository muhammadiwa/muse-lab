import { Fragment, useEffect, useMemo, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import {
  ArrowLeft,
  Bell,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Flag,
  Loader2,
  Pencil,
  Play,
  Plus,
  ShieldCheck,
  Shuffle,
  Timer,
  Trash2,
} from "lucide-react";
import {
  ApiError,
  api,
  type PaginationMeta,
  type WorkflowDefinition,
  type WorkflowDetail as WorkflowDetailData,
  type WorkflowNodeDef,
  type WorkflowRun,
  type WorkflowValidationError,
} from "../lib/api";
import { Button, Card, Input, Pagination } from "../components/ui";

type Step = WorkflowNodeDef;

const STEP_TYPES: { value: string; label: string; hint: string }[] = [
  { value: "agent_task", label: "Tugas Agent", hint: "Agent menjalankan prompt" },
  { value: "approval", label: "Approval", hint: "Menunggu persetujuan manusia" },
  { value: "delay", label: "Jeda", hint: "Menunggu sebelum langkah berikut" },
  { value: "notify", label: "Notifikasi", hint: "Kirim catatan ke workspace" },
  { value: "transform", label: "Transformasi", hint: "Ubah data antar langkah" },
];

function stepIcon(type: string) {
  switch (type) {
    case "agent_task":
      return <Bot className="h-4 w-4" aria-hidden="true" />;
    case "approval":
      return <ShieldCheck className="h-4 w-4" aria-hidden="true" />;
    case "delay":
      return <Timer className="h-4 w-4" aria-hidden="true" />;
    case "notify":
      return <Bell className="h-4 w-4" aria-hidden="true" />;
    case "transform":
      return <Shuffle className="h-4 w-4" aria-hidden="true" />;
    default:
      return <Play className="h-4 w-4" aria-hidden="true" />;
  }
}

function stepLabel(type: string): string {
  return STEP_TYPES.find((t) => t.value === type)?.label ?? type;
}

function statusPill(status: string): { label: string; cls: string } {
  switch (status) {
    case "published":
      return { label: "Published", cls: "bg-brand-100 text-brand-800" };
    case "paused":
      return { label: "Paused", cls: "bg-warning/15 text-warning" };
    case "queued":
      return { label: "Queued", cls: "bg-warning/15 text-warning" };
    case "waiting_approval":
      return { label: "Menunggu Approval", cls: "bg-warning/15 text-warning" };
    case "running":
      return { label: "Running", cls: "bg-info/10 text-info" };
    case "succeeded":
      return { label: "Succeeded", cls: "bg-brand-100 text-brand-800" };
    case "failed":
      return { label: "Failed", cls: "bg-danger/10 text-danger" };
    case "cancelled":
      return { label: "Cancelled", cls: "bg-surface-muted text-text-muted" };
    default:
      return { label: "Draft", cls: "bg-surface-muted text-text-muted" };
  }
}

function fmtDateTime(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("id-ID", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function defaultDefinition(): WorkflowDefinition {
  return {
    nodes: [
      { key: "start", type: "start", config: {} },
      { key: "end", type: "end", config: {} },
    ],
    edges: [{ source: "start", target: "end" }],
  };
}

function stepsFromDefinition(def: WorkflowDefinition): Step[] {
  return def.nodes
    .filter((n) => n.type !== "start" && n.type !== "end")
    .map((n) => ({ key: n.key, type: n.type, config: { ...(n.config ?? {}) } }));
}

function buildDefinition(steps: Step[]): WorkflowDefinition {
  const nodes: Step[] = [
    { key: "start", type: "start", config: {} },
    ...steps,
    { key: "end", type: "end", config: {} },
  ];
  const edges = nodes.slice(0, -1).map((n, i) => ({ source: n.key, target: nodes[i + 1].key }));
  return { nodes, edges };
}

const BUILDER_TYPES = new Set(["start", "agent_task", "approval", "delay", "notify", "transform", "end"]);

// The builder edits a single chain. A definition is linear when it is
// exactly one start -> ... -> end chain with no condition edges and
// only builder-supported node types.
function isLinearDefinition(def: WorkflowDefinition): boolean {
  const nodes = def.nodes ?? [];
  if (nodes.length < 2) return false;
  if (!nodes.every((n) => BUILDER_TYPES.has(n.type))) return false;
  if (!def.edges.every((e) => !e.condition)) return false;
  const outDeg = new Map<string, number>();
  const inDeg = new Map<string, number>();
  for (const e of def.edges) {
    outDeg.set(e.source, (outDeg.get(e.source) ?? 0) + 1);
    inDeg.set(e.target, (inDeg.get(e.target) ?? 0) + 1);
  }
  if (def.edges.length !== nodes.length - 1) return false;
  for (const n of nodes) {
    if ((outDeg.get(n.key) ?? 0) > 1 || (inDeg.get(n.key) ?? 0) > 1) return false;
  }
  return true;
}

interface AgentOption {
  id: string;
  name: string;
}

export function WorkflowDetail() {
  const { workflowId } = useParams();
  const [detail, setDetail] = useState<WorkflowDetailData | null>(null);
  const [loadedLinear, setLoadedLinear] = useState(true);
  const [runsError, setRunsError] = useState("");
  const [steps, setSteps] = useState<Step[]>([]);
  const [savedSnapshot, setSavedSnapshot] = useState("");
  const [agents, setAgents] = useState<AgentOption[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [addType, setAddType] = useState("agent_task");
  const [selectedKey, setSelectedKey] = useState<string>("");
  const [validation, setValidation] = useState<WorkflowValidationError[] | null>(null);
  const [runs, setRuns] = useState<WorkflowRun[]>([]);
  const [expandedRunId, setExpandedRunId] = useState<string>("");
  const [runsTotal, setRunsTotal] = useState(0);
  const [runPage, setRunPage] = useState(1);
  const runPageSize = 10;

  const definition = useMemo(() => buildDefinition(steps), [steps]);
  const dirty = JSON.stringify(definition) !== savedSnapshot;
  const selectedStep = steps.find((s) => s.key === selectedKey) ?? null;
  const runPageCount = Math.max(1, Math.ceil(runsTotal / runPageSize));
  const safeRunPage = Math.min(runPage, runPageCount);

  function applyDetail(d: WorkflowDetailData) {
    setDetail(d);
    const editable = d.latest_version && !d.latest_version.published_at
      ? d.latest_version.definition
      : d.published_version?.definition ?? d.latest_version?.definition ?? defaultDefinition();
    const loaded = stepsFromDefinition(editable);
    setLoadedLinear(isLinearDefinition(editable));
    setSteps(loaded);
    setSavedSnapshot(JSON.stringify(buildDefinition(loaded)));
    setSelectedKey(loaded[0]?.key ?? "");
    setValidation(null);
  }

  async function load() {
    if (!workflowId) return;
    setLoading(true);
    setError("");
    try {
      const d = await api.get<WorkflowDetailData>(`/workflows/${workflowId}`);
      applyDetail(d);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat workflow.");
    } finally {
      setLoading(false);
    }
  }

  async function loadRuns(pg: number = runPage) {
    if (!workflowId) return;
    try {
      const r = await api.get<{ runs: WorkflowRun[]; pagination: PaginationMeta }>(
        `/workflows/${workflowId}/runs?page=${pg}&per_page=${runPageSize}`,
      );
      setRuns(r.runs ?? []);
      setRunsTotal(r.pagination?.total_items ?? r.runs?.length ?? 0);
      setRunsError("");
    } catch (e) {
      setRunsError(e instanceof Error ? e.message : "Gagal memuat riwayat run.");
    }
  }

  useEffect(() => {
    void load();
    api
      .get<{ agents: AgentOption[] }>(`/agents?per_page=100`)
      .then((r) => setAgents(r.agents ?? []))
      .catch(() => setAgents([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workflowId]);

  // A step may reference an agent beyond the first 100 listed; fetch
  // it singly so the select never renders blank for a valid agent.
  useEffect(() => {
    const step = steps.find((s) => s.key === selectedKey);
    const agentID = step?.type === "agent_task" && typeof step.config.agent_id === "string" ? step.config.agent_id : "";
    if (!agentID || agents.some((a) => a.id === agentID)) return;
    let cancelled = false;
    api
      .get<AgentOption>(`/agents/${agentID}`)
      .then((a) => {
        if (!cancelled && a?.id === agentID) setAgents((prev) => (prev.some((x) => x.id === agentID) ? prev : [{ id: a.id, name: a.name }, ...prev]));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedKey]);

  useEffect(() => {
    void loadRuns();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workflowId, runPage]);

  // While any run is active, refresh the runs table so node progress
  // and terminal states appear without a manual reload.
  const hasActiveRun = runs.some((r) => r.status === "queued" || r.status === "running" || r.status === "waiting_approval");
  useEffect(() => {
    if (!hasActiveRun) return;
    const t = setInterval(() => void loadRuns(), 3000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hasActiveRun, workflowId, runPage]);

  function nextKey(type: string): string {
    const prefix = type === "agent_task" ? "agent" : type;
    let i = steps.length + 1;
    while (steps.some((s) => s.key === `${prefix}_${i}`)) i++;
    return `${prefix}_${i}`;
  }

  function addStep() {
    const key = nextKey(addType);
    const config: Record<string, unknown> = {};
    if (addType === "agent_task" && agents[0]) config.agent_id = agents[0].id;
    if (addType === "delay") config.seconds = 60;
    setSteps((prev) => [...prev, { key, type: addType, config }]);
    setSelectedKey(key);
    setValidation(null);
  }

  function updateStepConfig(key: string, patch: Record<string, unknown>) {
    setSteps((prev) => prev.map((s) => (s.key === key ? { ...s, config: { ...s.config, ...patch } } : s)));
  }

  function moveStep(key: string, dir: -1 | 1) {
    setSteps((prev) => {
      const idx = prev.findIndex((s) => s.key === key);
      const target = idx + dir;
      if (idx < 0 || target < 0 || target >= prev.length) return prev;
      const next = [...prev];
      const [item] = next.splice(idx, 1);
      next.splice(target, 0, item);
      return next;
    });
  }

  function removeStep(key: string) {
    setSteps((prev) => prev.filter((s) => s.key !== key));
    if (selectedKey === key) setSelectedKey("");
    setValidation(null);
  }

  async function saveDraft(): Promise<boolean> {
    if (!workflowId) return false;
    setBusy("save");
    setNotice("");
    try {
      await api.put(`/workflows/${workflowId}/definition`, { definition });
      setSavedSnapshot(JSON.stringify(definition));
      setNotice("Draft workflow disimpan.");
      return true;
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menyimpan draft workflow.");
      return false;
    } finally {
      setBusy("");
    }
  }

  async function validate() {
    if (!workflowId) return;
    setBusy("validate");
    setNotice("");
    try {
      const r = await api.post<{ valid: boolean; errors: WorkflowValidationError[] }>(`/workflows/${workflowId}/validate`, { definition });
      setValidation(r.errors ?? []);
      setNotice(r.valid ? "Definisi valid dan siap publish." : "Definisi belum valid. Periksa daftar kesalahan validasi.");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menjalankan validasi.");
    } finally {
      setBusy("");
    }
  }

  async function publish() {
    if (!workflowId) return;
    setBusy("publish");
    setNotice("");
    try {
      if (dirty) {
        const saved = await saveDraft();
        if (!saved) return;
      }
      await api.post(`/workflows/${workflowId}/publish`, {});
      setNotice("Workflow berhasil dipublish. Versi ini tidak dapat diubah lagi; perubahan membuat draft versi baru.");
      await load();
    } catch (e) {
      if (e instanceof ApiError && e.code === "workflow_invalid" && e.details?.length) {
        setValidation(e.details.map((d) => ({ node_key: d.field === "definition" ? undefined : d.field, message: d.reason })));
        setNotice("Definisi belum valid. Periksa daftar kesalahan validasi.");
      } else {
        setNotice(e instanceof Error ? e.message : "Gagal mempublish workflow.");
      }
    } finally {
      setBusy("");
    }
  }

  async function runWorkflow() {
    if (!workflowId) return;
    setBusy("run");
    setNotice("");
    try {
      await api.post(`/workflows/${workflowId}/run`, {});
      setNotice("Run workflow dibuat dan masuk antrean (queued).");
      setRunPage(1);
      void loadRuns(1);
      await loadCountsOnly();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menjalankan workflow.");
    } finally {
      setBusy("");
    }
  }

  async function loadCountsOnly() {
    if (!workflowId) return;
    try {
      const d = await api.get<WorkflowDetailData>(`/workflows/${workflowId}`);
      setDetail((prev) => (prev ? { ...prev, workflow: d.workflow, published_version: d.published_version } : d));
    } catch {
      // Header stats are best-effort after a run; the runs table is authoritative.
    }
  }

  async function retryRun(run: WorkflowRun) {
    setBusy(run.id);
    setNotice("");
    try {
      await api.post(`/workflow-runs/${run.id}/retry`, {});
      setNotice("Run gagal diulang dari node yang gagal.");
      setRunPage(1);
      void loadRuns(1);
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengulang run.");
    } finally {
      setBusy("");
    }
  }

  async function cancelRun(run: WorkflowRun) {
    setBusy(run.id);
    setNotice("");
    try {
      await api.post(`/workflow-runs/${run.id}/cancel`, {});
      setNotice("Run workflow dibatalkan.");
      void loadRuns();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal membatalkan run.");
    } finally {
      setBusy("");
    }
  }

  function stepSummary(step: Step): string {
    if (step.type === "agent_task") {
      const agent = agents.find((a) => a.id === step.config.agent_id);
      const prompt = typeof step.config.prompt === "string" ? step.config.prompt : "";
      return [agent?.name ?? "Belum pilih agent", prompt ? `— ${prompt}` : ""].join(" ");
    }
    if (step.type === "delay") return `${String(step.config.seconds ?? 60)} detik`;
    if (step.type === "approval") return typeof step.config.summary === "string" && step.config.summary ? step.config.summary : "Menunggu persetujuan";
    if (step.type === "notify") return typeof step.config.message === "string" && step.config.message ? step.config.message : "Catatan untuk workspace";
    if (step.type === "transform") return typeof step.config.note === "string" && step.config.note ? step.config.note : "Transformasi data";
    return "";
  }

  function renderStepEditor() {
    if (!selectedStep) {
      return <p className="text-[13px] text-text-muted">Pilih langkah untuk mengubah konfigurasinya.</p>;
    }
    const s = selectedStep;
    if (s.type === "agent_task") {
      return (
        <div className="space-y-3">
          <div>
            <label htmlFor="wf-step-agent" className="mb-1.5 block text-[13px] font-semibold text-text">Agent</label>
            <select
              id="wf-step-agent"
              value={typeof s.config.agent_id === "string" ? s.config.agent_id : ""}
              onChange={(e) => updateStepConfig(s.key, { agent_id: e.target.value })}
              className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            >
              <option value="">Pilih agent…</option>
              {agents.map((a) => (
                <option key={a.id} value={a.id}>{a.name}</option>
              ))}
            </select>
            {agents.length === 0 && <p className="mt-1 text-[12px] text-warning">Belum ada agent tersedia. Buat agent dulu dari menu Agent.</p>}
          </div>
          <div>
            <label htmlFor="wf-step-prompt" className="mb-1.5 block text-[13px] font-semibold text-text">Prompt Tugas</label>
            <textarea
              id="wf-step-prompt"
              value={typeof s.config.prompt === "string" ? s.config.prompt : ""}
              onChange={(e) => updateStepConfig(s.key, { prompt: e.target.value })}
              rows={3}
              placeholder="Instruksi untuk agent pada langkah ini"
              className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-sm leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
          </div>
        </div>
      );
    }
    if (s.type === "approval") {
      return (
        <div>
          <label htmlFor="wf-step-summary" className="mb-1.5 block text-[13px] font-semibold text-text">Ringkasan Approval</label>
          <textarea
            id="wf-step-summary"
            value={typeof s.config.summary === "string" ? s.config.summary : ""}
            onChange={(e) => updateStepConfig(s.key, { summary: e.target.value })}
            rows={3}
            placeholder="Apa yang harus disetujui manusia pada langkah ini"
            className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-sm leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
        </div>
      );
    }
    if (s.type === "delay") {
      return (
        <Input
          id="wf-step-seconds"
          label="Jeda (detik)"
          type="number"
          value={String(typeof s.config.seconds === "number" ? s.config.seconds : 60)}
          onChange={(v) => updateStepConfig(s.key, { seconds: Number(v) || 0 })}
        />
      );
    }
    if (s.type === "notify") {
      return (
        <div>
          <label htmlFor="wf-step-message" className="mb-1.5 block text-[13px] font-semibold text-text">Pesan Notifikasi</label>
          <textarea
            id="wf-step-message"
            value={typeof s.config.message === "string" ? s.config.message : ""}
            onChange={(e) => updateStepConfig(s.key, { message: e.target.value })}
            rows={3}
            placeholder="Catatan yang dikirim ke workspace"
            className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-sm leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
        </div>
      );
    }
    return (
      <div>
        <label htmlFor="wf-step-note" className="mb-1.5 block text-[13px] font-semibold text-text">Catatan Transformasi</label>
        <textarea
          id="wf-step-note"
          value={typeof s.config.note === "string" ? s.config.note : ""}
          onChange={(e) => updateStepConfig(s.key, { note: e.target.value })}
          rows={3}
          placeholder="Bagaimana data diubah pada langkah ini"
          className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-sm leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
        />
      </div>
    );
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-16 text-sm text-text-muted">
        <Loader2 className="h-4 w-4 animate-spin" /> Memuat workflow…
      </div>
    );
  }

  if (error || !detail) {
    return (
      <div>
        <BackLink />
        <div className="rounded-md border border-danger/30 bg-danger/5 px-4 py-3 text-sm text-danger" role="alert">
          {error || "Workflow tidak ditemukan."}
        </div>
      </div>
    );
  }

  const wf = detail.workflow;
  const pill = statusPill(wf.status);
  const draftVersionNo = detail.latest_version && !detail.latest_version.published_at ? detail.latest_version.version_no : null;

  return (
    <div>
      <BackLink />
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-[11px] font-semibold uppercase tracking-wide text-text-muted">Workflows &gt; {wf.name}</p>
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <h1 className="break-all text-[24px] font-bold leading-[30px] tracking-[-0.3px] text-text">{wf.name}</h1>
            <span className={`rounded-full px-2.5 py-1 text-[11px] font-bold uppercase ${pill.cls}`}>{pill.label}</span>
            {dirty && <span className="rounded-full bg-warning/15 px-2.5 py-1 text-[11px] font-bold uppercase text-warning">Belum disimpan</span>}
          </div>
          {wf.description && <p className="mt-1 max-w-2xl text-sm text-text-muted">{wf.description}</p>}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="secondary" loading={busy === "save"} disabled={!dirty || !loadedLinear} title={!loadedLinear ? "Definisi non-linear tidak dapat disimpan dari builder ini" : undefined} onClick={() => void saveDraft()}>Simpan Draft</Button>
          <Button variant="secondary" loading={busy === "validate"} onClick={() => void validate()}>Validasi</Button>
          <Button variant="secondary" loading={busy === "publish"} disabled={!loadedLinear} title={!loadedLinear ? "Definisi non-linear tidak dapat dipublish dari builder ini" : undefined} onClick={() => void publish()}>Publish</Button>
          <Button loading={busy === "run"} disabled={!detail.published_version || wf.status === "paused"} onClick={() => void runWorkflow()}>
            <Play className="h-4 w-4" /> Jalankan
          </Button>
        </div>
      </div>

      {notice && (
        <div className="mt-4 rounded-md border border-brand-100 bg-brand-50 px-4 py-3 text-sm text-brand-800" role="status">
          {notice}
        </div>
      )}

      <section aria-label="Ringkasan workflow" className="mt-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label="Versi Draft" value={draftVersionNo !== null ? `v${draftVersionNo}` : "—"} />
        <StatCard label="Versi Published" value={detail.published_version ? `v${detail.published_version.version_no}` : "Belum"} accent={!!detail.published_version} />
        <StatCard label="Total Langkah" value={String(steps.length)} />
        <StatCard label="Total Run" value={String(runsTotal)} />
      </section>

      <div className="mt-4 grid items-start gap-4 lg:grid-cols-[1fr,360px]">
        <Card className="p-0">
          <div className="flex flex-wrap items-center gap-2 border-b border-border px-5 py-3.5">
            <h2 className="text-[15px] font-bold text-text">Builder Langkah</h2>
            <span className="text-[12px] text-text-muted">Urut dari atas ke bawah</span>
            <div className="ml-auto flex items-center gap-2">
              <select
                aria-label="Tipe langkah baru"
                value={addType}
                onChange={(e) => setAddType(e.target.value)}
                className="h-9 cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
              >
                {STEP_TYPES.map((t) => (
                  <option key={t.value} value={t.value}>{t.label}</option>
                ))}
              </select>
              <Button onClick={addStep}>
                <Plus className="h-4 w-4" /> Tambah Langkah
              </Button>
            </div>
          </div>

          {!loadedLinear && (
            <div className="mx-5 mt-4 rounded-md border border-warning/40 bg-warning/10 px-4 py-3 text-[13px] leading-relaxed text-text" role="alert">
              Definisi tersimpan memiliki percabangan atau tipe node di luar builder linear (fan-out, condition, atau mcp_tool). Builder tidak dapat menampilkannya tanpa mengubah struktur, jadi Simpan dan Publish dinonaktifkan untuk mencegah penulisan ulang diam-diam. Definisi tetap dapat divalidasi dan run yang sudah dipublish tetap berjalan lewat engine.
            </div>
          )}

          <div className="space-y-0 px-5 py-4">
            <div className="flex items-center gap-3 rounded-md border border-brand-100 bg-brand-50 px-3.5 py-3">
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-brand-700 text-white"><Play className="h-4 w-4" aria-hidden="true" /></span>
              <div className="min-w-0">
                <p className="text-sm font-semibold text-text">Mulai</p>
                <p className="font-mono text-[11px] text-text-muted">start</p>
              </div>
            </div>

            {steps.map((step, idx) => (
              <div key={step.key}>
                <div className="mx-auto h-5 w-px bg-border" aria-hidden="true" />
                <div className={`flex items-center gap-3 rounded-md border px-3.5 py-3 ${selectedKey === step.key ? "border-brand-700/40 bg-brand-50/60" : "border-border bg-surface"}`}>
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-surface-muted text-text">{stepIcon(step.type)}</span>
                  <button
                    type="button"
                    onClick={() => setSelectedKey(step.key)}
                    aria-pressed={selectedKey === step.key}
                    className="min-w-0 flex-1 cursor-pointer text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                  >
                    <span className="block truncate text-sm font-semibold text-text">{stepLabel(step.type)}</span>
                    <span className="block truncate text-[12px] text-text-muted">{stepSummary(step)}</span>
                    <span className="font-mono text-[11px] text-text-muted">{step.key}</span>
                  </button>
                  <div className="flex shrink-0 items-center gap-0.5">
                    <button type="button" aria-label={`Naikkan langkah ${step.key}`} disabled={idx === 0} onClick={() => moveStep(step.key, -1)} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40">
                      <ChevronUp className="h-4 w-4" />
                    </button>
                    <button type="button" aria-label={`Turunkan langkah ${step.key}`} disabled={idx === steps.length - 1} onClick={() => moveStep(step.key, 1)} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40">
                      <ChevronDown className="h-4 w-4" />
                    </button>
                    <button type="button" aria-label={`Ubah langkah ${step.key}`} onClick={() => setSelectedKey(step.key)} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                      <Pencil className="h-4 w-4" />
                    </button>
                    <button type="button" aria-label={`Hapus langkah ${step.key}`} onClick={() => removeStep(step.key)} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-danger/5 hover:text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40">
                      <Trash2 className="h-4 w-4" />
                    </button>
                  </div>
                </div>
              </div>
            ))}

            <div className="mx-auto h-5 w-px bg-border" aria-hidden="true" />
            <div className="flex items-center gap-3 rounded-md border border-border bg-surface-low px-3.5 py-3">
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-text text-white"><Flag className="h-4 w-4" aria-hidden="true" /></span>
              <div className="min-w-0">
                <p className="text-sm font-semibold text-text">Selesai</p>
                <p className="font-mono text-[11px] text-text-muted">end</p>
              </div>
            </div>
          </div>

          <div className="border-t border-border px-5 py-4">
            <h3 className="text-[14px] font-bold text-text">Konfigurasi Langkah{selectedStep ? `: ${stepLabel(selectedStep.type)}` : ""}</h3>
            <div className="mt-3">{renderStepEditor()}</div>
            <p className="mt-3 text-[12px] text-text-muted">Perubahan konfigurasi langsung masuk draft lokal. Klik Simpan Draft agar tersimpan ke server, atau Validasi untuk memeriksa DAG saat ini.</p>
          </div>
        </Card>

        <div className="space-y-4">
          <Card>
            <h3 className="text-[14px] font-bold text-text">Hasil Validasi</h3>
            {validation === null ? (
              <p className="mt-2 text-[13px] leading-relaxed text-text-muted">Belum divalidasi. Klik Validasi untuk memeriksa struktur DAG: satu start, minimal satu end, tanpa siklus, dan semua langkah terjangkau.</p>
            ) : validation.length === 0 ? (
              <p className="mt-2 flex items-center gap-2 rounded-md border border-brand-100 bg-brand-50 px-3 py-2.5 text-[13px] font-semibold text-brand-800">
                <CheckCircle2 className="h-4 w-4 shrink-0" /> Definisi valid.
              </p>
            ) : (
              <ul className="mt-2 space-y-1.5">
                {validation.map((ve, i) => (
                  <li key={i} className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">
                    {ve.node_key ? <span className="font-mono font-semibold">{ve.node_key}: </span> : null}
                    {ve.message}
                  </li>
                ))}
              </ul>
            )}
          </Card>

          <Card>
            <h3 className="text-[14px] font-bold text-text">Definisi (JSON)</h3>
            <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-surface-low p-3 font-mono text-[11px] leading-relaxed text-text">
              {JSON.stringify(definition, null, 2)}
            </pre>
            <p className="mt-2 text-[12px] text-text-muted">
              Hash versi tersimpan dihitung server dari definisi ini. Versi yang sudah published tidak pernah diubah; edit selalu membuat draft baru.
            </p>
          </Card>
        </div>
      </div>

      <Card className="mt-4 p-0">
        <div className="border-b border-border px-5 py-3.5">
          <h2 className="text-[15px] font-bold text-text">Riwayat Run</h2>
          <p className="mt-0.5 text-[12px] text-text-muted">Engine menjalankan langkah berurutan pada versi published. Run yang gagal dapat diulang dari node yang gagal.</p>
        </div>
        {runsError && (
          <p className="mx-5 mt-3 rounded-md border border-danger/30 bg-danger/5 px-3 py-2.5 text-[13px] text-danger" role="alert">
            Gagal memuat riwayat run: {runsError}
          </p>
        )}
        {runs.length === 0 ? (
          <p className="px-5 py-8 text-center text-sm text-text-muted">Belum ada run. Publish workflow lalu klik Jalankan untuk membuat run pertama.</p>
        ) : (
          <>
            <div className="overflow-x-auto px-5 py-2">
              <table className="w-full min-w-[640px] text-left text-[13px]">
                <thead>
                  <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                    <th className="py-2 pr-3 font-semibold">Waktu</th>
                    <th className="py-2 pr-3 font-semibold">Status</th>
                    <th className="py-2 pr-3 font-semibold">Trigger</th>
                    <th className="py-2 pr-3 font-semibold">Trace ID</th>
                    <th className="py-2 font-semibold">Aksi</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map((run) => {
                    const rp = statusPill(run.status);
                    const cancellable = run.status === "queued" || run.status === "running" || run.status === "waiting_approval";
                    const expanded = expandedRunId === run.id;
                    return (
                      <Fragment key={run.id}>
                        <tr className="border-b border-border/60 last:border-0">
                          <td className="whitespace-nowrap py-2.5 pr-3 tabular-nums text-text-muted">{fmtDateTime(run.created_at)}</td>
                          <td className="py-2.5 pr-3">
                            <span className={`inline-flex rounded-full px-2.5 py-1 text-[11px] font-semibold ${rp.cls}`}>{rp.label}</span>
                          </td>
                          <td className="py-2.5 pr-3 text-text-muted">{run.trigger_type}</td>
                          <td className="py-2.5 pr-3 font-mono text-[12px] text-text-muted">{run.trace_id.slice(0, 8)}</td>
                          <td className="py-2.5">
                            <div className="flex flex-wrap items-center gap-1">
                              <button
                                type="button"
                                aria-expanded={expanded}
                                onClick={() => setExpandedRunId(expanded ? "" : run.id)}
                                className="cursor-pointer rounded-md px-2 py-1 text-[12px] font-semibold text-brand-800 transition-colors hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                              >
                                {expanded ? "Tutup" : "Detail"}
                              </button>
                              {run.status === "failed" && (
                                <button
                                  type="button"
                                  disabled={busy === run.id}
                                  onClick={() => void retryRun(run)}
                                  className="cursor-pointer rounded-md px-2 py-1 text-[12px] font-semibold text-brand-800 transition-colors hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                                >
                                  Ulangi
                                </button>
                              )}
                              {cancellable && (
                                <button
                                  type="button"
                                  disabled={busy === run.id}
                                  onClick={() => void cancelRun(run)}
                                  className="cursor-pointer rounded-md px-2 py-1 text-[12px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
                                >
                                  Batalkan
                                </button>
                              )}
                            </div>
                          </td>
                        </tr>
                        {expanded && (
                          <tr key={`${run.id}-detail`} className="border-b border-border/60 bg-surface-low/60 last:border-0">
                            <td colSpan={5} className="px-3 py-3">
                              <p className="text-[12px] text-text-muted">
                                Langkah saat ini: <span className="font-mono font-semibold text-text">{run.current_node_key ?? "—"}</span>
                                {" · "}Percobaan klaim: {run.attempt}
                              </p>
                              {run.node_results.length === 0 ? (
                                <p className="mt-1.5 text-[12px] text-text-muted">Belum ada hasil langkah.</p>
                              ) : (
                                <ul className="mt-2 space-y-1">
                                  {run.node_results.map((r) => (
                                    <li key={r.node_key} className="flex flex-wrap items-center gap-2 text-[12px]">
                                      <span className="font-mono font-semibold text-text">{r.node_key}</span>
                                      <span className="text-text-muted">{r.node_type}</span>
                                      <span className={r.status === "failed" ? "font-semibold text-danger" : r.status === "succeeded" ? "font-semibold text-brand-800" : "text-warning"}>{r.status}</span>
                                      {r.error && <span className="text-danger">{r.error}</span>}
                                      {r.task_run_id && <span className="font-mono text-text-muted">task {r.task_run_id.slice(0, 8)}</span>}
                                      {r.approval_id && <span className="font-mono text-text-muted">approval {r.approval_id.slice(0, 8)}</span>}
                                      {typeof r.output?.summary === "string" && r.output.summary ? (
                                        <span className="max-w-xl truncate text-text-muted">{r.output.summary as string}</span>
                                      ) : null}
                                    </li>
                                  ))}
                                </ul>
                              )}
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
            <div className="border-t border-border px-5 py-3">
              <Pagination page={safeRunPage} pageCount={runPageCount} total={runsTotal} noun="run" pageSize={runPageSize} onPage={setRunPage} />
            </div>
          </>
        )}
      </Card>
    </div>
  );
}

function BackLink() {
  const navigate = useNavigate();
  return (
    <button
      type="button"
      onClick={() => navigate("/workflows")}
      className="mb-3 inline-flex cursor-pointer items-center gap-1.5 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
    >
      <ArrowLeft className="h-4 w-4" /> Kembali ke Workflows
    </button>
  );
}

function StatCard({ label, value, accent }: { label: string; value: string; accent?: boolean }) {
  return (
    <Card className="p-4">
      <p className="text-[12px] font-medium text-text-muted">{label}</p>
      <p className={`mt-1 truncate text-[22px] font-bold tabular-nums leading-none ${accent ? "text-brand-700" : "text-text"}`} title={value}>{value}</p>
    </Card>
  );
}
