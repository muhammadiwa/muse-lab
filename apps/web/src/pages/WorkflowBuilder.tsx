import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  ArrowLeft, Blocks, Bot, CalendarClock, CheckCircle2, ChevronDown, GitBranch,
  History, Minus, Network, Play, Plus, ShieldCheck, Trash2, Webhook, Zap,
} from "lucide-react";
import {
  api, type Agent, type Workflow, type WorkflowRevision, type WorkflowRun,
} from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card } from "../components/ui";
import {
  StepPropertiesFields, TriggerEditor, WorkflowStatusPill, fmtDateTime,
  saveWorkflowDrafts, triggerLabel, validateWorkflow, workflowToDrafts,
  type StepDraft,
} from "./workflowShared";

const NODE_W = 212;
const NODE_H = 66;
const COL_GAP = 76;
const ROW_GAP = 30;
const PAD = 36;

type InspectorTab = "params" | "datamap" | "error";

// WorkflowBuilder is Stitch screen 07c: grouped node library, dotted
// canvas with SVG connectors (layered by depends_on depth, fan-out
// branches), inspector tabs Params/Data Map/Error, zoom, execute.
export function WorkflowBuilder() {
  const { workflowId } = useParams();
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [wf, setWf] = useState<Workflow | null>(null);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [drafts, setDrafts] = useState<StepDraft[]>([]);
  const [selectedKey, setSelectedKey] = useState<string>("__trigger");
  const [tab, setTab] = useState<InspectorTab>("params");
  const [zoom, setZoom] = useState(1);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [issues, setIssues] = useState<string[]>([]);
  const [validated, setValidated] = useState<boolean | null>(null);
  const [busy, setBusy] = useState("");
  const [dirty, setDirty] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const zoomFitted = useRef(false);
  const [revisions, setRevisions] = useState<WorkflowRevision[]>([]);

  const load = useCallback(async () => {
    if (!workspace || !workflowId) return;
    try {
      const [w, ag] = await Promise.all([
        api.get<Workflow>(`/workflows/${workflowId}`),
        api.get<{ agents: Agent[] }>("/agents?per_page=100"),
      ]);
      setWf(w);
      setAgents(ag.agents);
      setDrafts(workflowToDrafts(w));
      setSelectedKey(w.steps[0]?.step_key ?? "__trigger");
      setDirty(false);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat builder");
    } finally {
      setLoading(false);
    }
  }, [workspace, workflowId]);

  useEffect(() => { void load(); }, [load]);

  const layout = useMemo(() => {
    const byKey = new Map(drafts.map((d) => [d.step_key, d]));
    const depthMemo = new Map<string, number>();
    const depthOf = (key: string, seen: Set<string>): number => {
      if (depthMemo.has(key)) return depthMemo.get(key) ?? 0;
      if (seen.has(key)) return 0;
      seen.add(key);
      const draft = byKey.get(key);
      if (!draft || draft.depends_on.length === 0) {
        depthMemo.set(key, 0);
        return 0;
      }
      const depth = Math.max(...draft.depends_on.map((dep) => depthOf(dep, seen) + 1));
      depthMemo.set(key, depth);
      return depth;
    };
    const columns = new Map<number, StepDraft[]>();
    for (const draft of drafts) {
      const col = depthOf(draft.step_key, new Set()) + 1;
      columns.set(col, [...(columns.get(col) ?? []), draft]);
    }
    const maxRows = Math.max(1, ...[...columns.values()].map((c) => c.length));
    const maxCol = Math.max(1, ...columns.keys());
    const width = PAD * 2 + (maxCol + 1) * NODE_W + maxCol * COL_GAP;
    const height = PAD * 2 + maxRows * NODE_H + (maxRows - 1) * ROW_GAP;
    const pos = new Map<string, { x: number; y: number }>();
    pos.set("__trigger", {
      x: PAD,
      y: PAD + ((maxRows - 1) * (NODE_H + ROW_GAP)) / 2,
    });
    for (const [col, items] of columns) {
      const colHeight = items.length * NODE_H + (items.length - 1) * ROW_GAP;
      const startY = PAD + (height - PAD * 2 - colHeight) / 2;
      items.forEach((draft, i) => {
        pos.set(draft.step_key, {
          x: PAD + col * (NODE_W + COL_GAP),
          y: startY + i * (NODE_H + ROW_GAP),
        });
      });
    }
    const edges: { from: string; to: string }[] = [];
    for (const draft of drafts) {
      if (draft.depends_on.length === 0) {
        edges.push({ from: "__trigger", to: draft.step_key });
      } else {
        for (const dep of draft.depends_on) edges.push({ from: dep, to: draft.step_key });
      }
    }
    return { pos, edges, width, height };
  }, [drafts]);

  useEffect(() => {
    if (zoomFitted.current || drafts.length === 0) return;
    zoomFitted.current = true;
    if (layout.width > 760) {
      setZoom(Math.max(0.65, Math.min(1, 760 / layout.width)));
    }
  }, [drafts.length, layout.width]);

  if (loading) return <Card className="py-12 text-center text-sm text-text-muted">Memuat visual builder…</Card>;
  if (!wf) return <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error || "Workflow tidak ditemukan."}</Card>;

  const selected = drafts.find((d) => d.step_key === selectedKey) ?? null;
  const agentCount = drafts.filter((d) => d.kind === "agent").length;

  function updateDraft(next: StepDraft) {
    setDrafts(drafts.map((d) => (d.step_key === next.step_key ? next : d)));
    setDirty(true);
    setValidated(null);
  }

  function addStep(kind: string) {
    const base = kind === "approval" ? "approval-gate" : "agent-node";
    let key = base;
    let n = 2;
    while (drafts.some((d) => d.step_key === key)) {
      key = `${base}-${n}`;
      n += 1;
    }
    const anchor = selected ?? drafts[drafts.length - 1];
    const draft: StepDraft = {
      step_key: key,
      name: kind === "approval" ? "Human Approval" : "Muse Agent",
      kind,
      agent_id: agents[0]?.id ?? "",
      agent_name: agents[0]?.display_name ?? "",
      account_label: agents[0]?.account_label ?? "",
      prompt_template: kind === "approval"
        ? "Setujui langkah ini untuk melanjutkan workflow."
        : "Instruksi tugas node. Pakai {{input}} dan {{previous_result}} bila perlu.",
      depends_on: anchor ? [anchor.step_key] : [],
      timeout_seconds: 90,
      max_retry: kind === "approval" ? 0 : 2,
      on_error: "stop",
      output_artifact: "",
    };
    setDrafts([...drafts, draft]);
    setSelectedKey(key);
    setTab("params");
    setDirty(true);
    setValidated(null);
  }

  function removeSelected() {
    if (!selected) return;
    setDrafts(
      drafts
        .filter((d) => d.step_key !== selected.step_key)
        .map((d) => ({ ...d, depends_on: d.depends_on.filter((dep) => dep !== selected.step_key) })),
    );
    setSelectedKey("__trigger");
    setDirty(true);
    setValidated(null);
  }

  async function ensureSaved(): Promise<Workflow> {
    if (!wf) throw new Error("Workflow belum dimuat");
    if (!dirty) return wf;
    const saved = await saveWorkflowDrafts(wf, drafts);
    setWf(saved);
    setDrafts(workflowToDrafts(saved));
    setDirty(false);
    return saved;
  }

  async function runAction(action: string, fn: (saved: Workflow) => Promise<void>) {
    setBusy(action);
    setError("");
    setNotice("");
    try {
      const saved = await ensureSaved();
      await fn(saved);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Aksi gagal");
    } finally {
      setBusy("");
    }
  }

  const doValidate = () => runAction("validate", async (saved) => {
    const res = await validateWorkflow(saved.id);
    setValidated(res.valid);
    setIssues(res.issues);
    if (res.valid) setNotice("Workflow valid — semua node siap dijalankan.");
  });

  const doTestRun = () => runAction("test", async (saved) => {
    const run = await api.post<WorkflowRun>(`/workflows/${saved.id}/test-run`, {
      input: { prompt: "Test run dari visual builder" },
    });
    navigate(`/workflows/${saved.id}/runs/${run.id}`);
  });

  const doPublish = () => runAction("publish", async (saved) => {
    const res = await validateWorkflow(saved.id);
    setValidated(res.valid);
    setIssues(res.issues);
    if (!res.valid) {
      setError("Publish ditahan: perbaiki dulu masalah validasi.");
      return;
    }
    const published = await api.post<Workflow>(`/workflows/${saved.id}/publish`, {});
    setWf(published);
    setNotice("Workflow dipublish dan aktif.");
  });

  const doExecute = () => runAction("execute", async (saved) => {
    if (saved.status !== "published") {
      setError("Execute Workflow butuh status Aktif. Publish dulu, atau pakai Test Run untuk draft.");
      return;
    }
    const run = await api.post<WorkflowRun>(`/workflows/${saved.id}/runs`, {
      input: { prompt: "Execute dari visual builder" },
    });
    navigate(`/workflows/${saved.id}/runs/${run.id}`);
  });

  async function toggleHistory() {
    const next = !historyOpen;
    setHistoryOpen(next);
    if (next && wf) {
      try {
        const res = await api.get<{ revisions: WorkflowRevision[] }>(`/workflows/${wf.id}/revisions`);
        setRevisions(res.revisions);
      } catch {
        setRevisions([]);
      }
    }
  }

  const libraryGroups: {
    title: string;
    items: { label: string; icon: typeof Zap; action?: () => void; disabled?: boolean; hint?: string }[];
  }[] = [
    {
      title: "Triggers",
      items: [
        { label: "Webhook", icon: Webhook, action: () => setSelectedKey("__trigger") },
        { label: "Schedule", icon: CalendarClock, action: () => setSelectedKey("__trigger") },
      ],
    },
    {
      title: "Agents & MCP",
      items: [
        { label: "Muse Agent", icon: Bot, action: () => addStep("agent") },
        { label: "Platform Adapter", icon: Network, disabled: true, hint: "Adapter platform terpisah belum didukung engine; agent memanggil MCP lewat gateway" },
        { label: "Social MCP", icon: Blocks, disabled: true, hint: "Node MCP terpisah belum didukung engine; ikat tool MCP ke agent" },
      ],
    },
    {
      title: "Logic & Gate",
      items: [
        { label: "QA Loop / Branch", icon: GitBranch, disabled: true, hint: "Branching/loop kondisional belum didukung engine (fan-out paralel sudah)" },
        { label: "Human Approval", icon: ShieldCheck, action: () => addStep("approval") },
      ],
    },
  ];

  return (
    <div>
      <Link to="/workflows" className="mb-3 inline-flex items-center gap-1.5 text-[13px] font-semibold text-text-muted hover:text-brand-700">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Workflows
      </Link>

      <div className="relative mb-4 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-start sm:justify-between lg:px-6">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-[22px] font-bold leading-[28px] tracking-[-0.3px] text-text">{wf.name}</h1>
              <WorkflowStatusPill workflow={wf} />
              <span className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">
                {agentCount} Agents{drafts.some((d) => d.kind === "approval") ? " + QA Gate" : ""}
              </span>
              {validated === true && (
                <span className="inline-flex items-center gap-1 rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">
                  <CheckCircle2 className="h-3 w-3" /> Validated
                </span>
              )}
              {dirty && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[11px] font-semibold text-warning">Belum disimpan</span>}
            </div>
            <p className="mt-1 truncate font-mono text-[12px] text-text-muted">
              {wf.slug} · {triggerLabel(wf)}
            </p>
          </div>
          <div className="relative flex shrink-0 flex-wrap items-center gap-2">
            <Button variant="secondary" onClick={() => void toggleHistory()} className="h-10 text-[13px]">
              <History className="h-3.5 w-3.5" /> v{wf.version} · History
              <ChevronDown className="h-3.5 w-3.5" />
            </Button>
            {historyOpen && (
              <div className="absolute right-0 top-12 z-20 w-72 rounded-xl border border-border bg-surface p-3 shadow-popover">
                <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">Riwayat Versi</p>
                {revisions.length === 0 ? (
                  <p className="text-[12px] text-text-muted">Belum ada revisi tercatat.</p>
                ) : (
                  <ul className="space-y-1.5">
                    {revisions.map((rev) => (
                      <li key={rev.id} className="flex items-center justify-between gap-2 text-[12px]">
                        <span className="font-semibold text-text">v{rev.version}</span>
                        <span className="min-w-0 flex-1 truncate text-text-muted">{rev.name} · {rev.step_count} step</span>
                        <span className="shrink-0 text-text-muted">{fmtDateTime(rev.created_at)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            <Button variant="secondary" loading={busy === "validate"} onClick={() => void doValidate()} className="h-10 text-[13px]">
              Validate
            </Button>
            <Button variant="secondary" loading={busy === "test"} onClick={() => void doTestRun()} className="h-10 text-[13px]">
              <Play className="h-3.5 w-3.5" /> Test Run
            </Button>
            <Button loading={busy === "publish"} onClick={() => void doPublish()} className="h-10 text-[13px]">
              Publish
            </Button>
          </div>
        </div>
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-text">{notice}</Card>}
      {issues.length > 0 && (
        <Card className="mb-4 border-warning/40 bg-warning/5 text-sm text-text">
          {issues.map((issue) => <p key={issue}>• {issue}</p>)}
        </Card>
      )}

      <div className="grid items-start gap-4 xl:grid-cols-[210px_1fr_320px]">
        {/* Node library */}
        <Card className="p-4">
          <h2 className="text-[15px] font-bold text-text">Node Library</h2>
          <p className="mt-0.5 text-[11px] leading-snug text-text-muted">
            Klik item untuk menambah node, atau atur trigger dari grup Triggers.
          </p>
          {libraryGroups.map((group) => (
            <div key={group.title} className="mt-4">
              <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">{group.title}</p>
              <div className="space-y-2">
                {group.items.map((item) => (
                  <button key={item.label} type="button" disabled={item.disabled} title={item.hint ?? item.label}
                    onClick={item.action}
                    className={`flex w-full items-center gap-2 rounded-lg border border-border px-3 py-2.5 text-left text-[13px] font-medium transition-colors ${item.disabled ? "cursor-not-allowed text-text-muted/60" : "cursor-pointer text-text hover:border-brand-700/50 hover:bg-brand-50"}`}>
                    <item.icon className="h-4 w-4 shrink-0 text-brand-700" />
                    {item.label}
                    {item.disabled && <span className="ml-auto text-[10px] font-semibold uppercase">Segera</span>}
                  </button>
                ))}
              </div>
            </div>
          ))}
        </Card>

        {/* Canvas */}
        <Card className="overflow-hidden p-0">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-2.5">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-surface-muted px-2.5 py-1 text-[11px] font-semibold text-text">
              <span className="h-1.5 w-1.5 rounded-full bg-brand-700" />
              {wf.name} · {drafts.length} Nodes
            </span>
            <span className="flex items-center gap-2 text-[11px] text-text-muted">
              <span className="hidden lg:inline">Node sejajar berjalan paralel (fan-out); garis = dependensi</span>
              <span className="rounded-full bg-surface-muted px-2 py-0.5 font-semibold">Geser horizontal →</span>
            </span>
          </div>
          <div
            className="relative max-h-[640px] min-h-[440px] overflow-auto"
            style={{
              backgroundImage: "radial-gradient(circle, rgba(23,37,29,0.14) 1px, transparent 1px)",
              backgroundSize: "22px 22px",
              backgroundColor: "#F5F8F6",
            }}
          >
            <div
              className="relative origin-top-left"
              style={{
                width: layout.width,
                height: layout.height,
                transform: `scale(${zoom})`,
                marginTop: Math.max(0, (440 - layout.height * zoom) / 2),
                marginBottom: layout.height * (zoom - 1),
                marginRight: layout.width * (zoom - 1),
              }}
            >
              <svg className="absolute inset-0" width={layout.width} height={layout.height} aria-hidden="true">
                {layout.edges.map((edge) => {
                  const from = layout.pos.get(edge.from);
                  const to = layout.pos.get(edge.to);
                  if (!from || !to) return null;
                  const x1 = from.x + NODE_W;
                  const y1 = from.y + NODE_H / 2;
                  const x2 = to.x;
                  const y2 = to.y + NODE_H / 2;
                  const mid = Math.max(24, (x2 - x1) / 2);
                  return (
                    <g key={`${edge.from}-${edge.to}`}>
                      <path
                        d={`M ${x1} ${y1} C ${x1 + mid} ${y1}, ${x2 - mid} ${y2}, ${x2} ${y2}`}
                        fill="none" stroke="#078443" strokeWidth="2"
                      />
                      <circle cx={x1} cy={y1} r="4" fill="#078443" />
                      <circle cx={x2} cy={y2} r="4" fill="#fff" stroke="#078443" strokeWidth="2" />
                    </g>
                  );
                })}
              </svg>

              <CanvasNode
                x={layout.pos.get("__trigger")?.x ?? PAD}
                y={layout.pos.get("__trigger")?.y ?? PAD}
                selected={selectedKey === "__trigger"}
                onClick={() => setSelectedKey("__trigger")}
                icon={<Zap className="h-4 w-4" />}
                title={wf.trigger.type === "manual" ? "Manual Trigger" : `${triggerLabel(wf)}`}
                subtitle={`Trigger · ${wf.status === "published" ? "aktif" : "draft"}`}
              />
              {drafts.map((draft, i) => {
                const pos = layout.pos.get(draft.step_key) ?? { x: PAD, y: PAD };
                return (
                  <CanvasNode
                    key={draft.step_key}
                    x={pos.x}
                    y={pos.y}
                    selected={selectedKey === draft.step_key}
                    onClick={() => { setSelectedKey(draft.step_key); setTab("params"); }}
                    icon={draft.kind === "approval"
                      ? <ShieldCheck className="h-4 w-4" />
                      : <span className="text-[12px] font-bold">{draft.name.slice(0, 1).toUpperCase()}</span>}
                    warning={draft.kind === "approval"}
                    title={`${String(i + 1).padStart(2, "0")}. ${draft.name}`}
                    subtitle={draft.kind === "approval"
                      ? "Human Approval · pause"
                      : `${draft.agent_name || "Agent belum dipilih"}${draft.output_artifact ? ` · ${draft.output_artifact}` : ""}`}
                  />
                );
              })}
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-center gap-2 border-t border-border px-4 py-3">
            <div className="flex items-center gap-1 rounded-full border border-border bg-surface px-2 py-1">
              <button type="button" aria-label="Perkecil canvas" onClick={() => setZoom(Math.max(0.5, +(zoom - 0.1).toFixed(2)))}
                className="cursor-pointer rounded-full p-1 text-text-muted hover:bg-surface-muted hover:text-text">
                <Minus className="h-3.5 w-3.5" />
              </button>
              <span className="w-12 text-center text-[12px] font-semibold text-text">{Math.round(zoom * 100)}%</span>
              <button type="button" aria-label="Perbesar canvas" onClick={() => setZoom(Math.min(1.5, +(zoom + 0.1).toFixed(2)))}
                className="cursor-pointer rounded-full p-1 text-text-muted hover:bg-surface-muted hover:text-text">
                <Plus className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => setZoom(1)}
                className="cursor-pointer rounded-full px-2 py-1 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text">
                Reset 100%
              </button>
            </div>
            <Button loading={busy === "execute"} onClick={() => void doExecute()} className="h-10 text-[13px]">
              <Play className="h-3.5 w-3.5" /> Execute Workflow
            </Button>
          </div>
        </Card>

        {/* Inspector */}
        <Card className="p-4">
          <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Node Inspector</p>
          {selectedKey === "__trigger" || !selected ? (
            <>
              <h2 className="mb-3 mt-1 text-[16px] font-bold text-text">Start Trigger</h2>
              <TriggerEditor
                workflow={wf}
                onSaved={(saved) => {
                  setWf(saved);
                  setNotice("Trigger workflow disimpan.");
                }}
              />
            </>
          ) : (
            <>
              <div className="mb-3 mt-1 flex items-start justify-between gap-2">
                <h2 className="min-w-0 truncate text-[16px] font-bold text-text">{selected.name}</h2>
                <span className="shrink-0 rounded-full bg-surface-muted px-2 py-0.5 font-mono text-[11px] text-text-muted">
                  {selected.step_key}
                </span>
              </div>
              <div className="mb-4 grid grid-cols-3 rounded-full bg-surface-muted p-1" role="tablist" aria-label="Tab inspector">
                {([
                  ["params", "Params"],
                  ["datamap", "Data Map"],
                  ["error", "Error"],
                ] as [InspectorTab, string][]).map(([value, label]) => (
                  <button key={value} type="button" role="tab" aria-selected={tab === value}
                    onClick={() => setTab(value)}
                    className={`cursor-pointer rounded-full py-1.5 text-[12px] font-semibold transition-colors ${tab === value ? "bg-surface text-text shadow-card" : "text-text-muted hover:text-text"}`}>
                    {label}
                  </button>
                ))}
              </div>

              {tab === "params" && (
                <div className="space-y-3">
                  <div>
                    <label htmlFor="builder-step-name" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Nama Node</label>
                    <input id="builder-step-name" value={selected.name}
                      onChange={(e) => updateDraft({ ...selected, name: e.target.value })}
                      className="h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                  </div>
                  <StepPropertiesFields draft={selected} agents={agents} onChange={updateDraft} idPrefix="builder" />
                  <div>
                    <label htmlFor="builder-step-prompt" className="mb-0.5 block text-[12px] font-semibold text-text-muted">
                      Instruksi Tugas Node <span className="font-mono font-normal">{"{{input}}"}</span>
                    </label>
                    <textarea id="builder-step-prompt" value={selected.prompt_template} rows={6}
                      onChange={(e) => updateDraft({ ...selected, prompt_template: e.target.value })}
                      className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-[13px] leading-relaxed text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                  </div>
                </div>
              )}

              {tab === "datamap" && (
                <div className="space-y-3">
                  <div>
                    <p className="mb-1.5 text-[12px] font-semibold text-text-muted">
                      Bergantung pada (input mapping)
                    </p>
                    {drafts.filter((d) => d.step_key !== selected.step_key).length === 0 ? (
                      <p className="text-[12px] text-text-muted">Tidak ada node lain.</p>
                    ) : (
                      <div className="space-y-1.5">
                        {drafts.filter((d) => d.step_key !== selected.step_key).map((other) => (
                          <label key={other.step_key} className="flex cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-2 text-[13px] text-text hover:bg-surface-muted/60">
                            <input
                              type="checkbox"
                              checked={selected.depends_on.includes(other.step_key)}
                              onChange={(e) => updateDraft({
                                ...selected,
                                depends_on: e.target.checked
                                  ? [...selected.depends_on, other.step_key]
                                  : selected.depends_on.filter((dep) => dep !== other.step_key),
                              })}
                              className="h-4 w-4 cursor-pointer accent-brand-700"
                            />
                            <span className="min-w-0 flex-1 truncate">{other.name}</span>
                            <span className="font-mono text-[11px] text-text-muted">{other.step_key}</span>
                          </label>
                        ))}
                      </div>
                    )}
                    <p className="mt-1.5 text-[11px] leading-snug text-text-muted">
                      Node tanpa dependensi jalan langsung setelah trigger.
                      Beberapa node dengan dependensi sama jalan paralel.
                    </p>
                  </div>
                  <div className="rounded-lg bg-surface-muted/60 p-3">
                    <p className="text-[12px] font-semibold text-text">Variabel template</p>
                    <ul className="mt-1 space-y-0.5 font-mono text-[11.5px] text-text-muted">
                      <li>{"{{input}}"} — input awal run</li>
                      <li>{"{{previous_result}}"} — hasil step sukses sebelumnya</li>
                      {selected.depends_on.map((dep) => (
                        <li key={dep}>{`{{step.${dep}.result}}`}</li>
                      ))}
                    </ul>
                  </div>
                  <div>
                    <label htmlFor="builder-artifact-map" className="mb-0.5 block text-[12px] font-semibold text-text-muted">
                      Output Schema / Artifact
                    </label>
                    <input id="builder-artifact-map" value={selected.output_artifact}
                      onChange={(e) => updateDraft({ ...selected, output_artifact: e.target.value })}
                      placeholder="mis. research_brief.json"
                      className="h-10 w-full rounded-md border border-border bg-surface px-3 font-mono text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    <p className="mt-1 text-[11px] text-text-muted">
                      Nama artefak output node; hasil teks/JSON step tampil di execution detail.
                    </p>
                  </div>
                </div>
              )}

              {tab === "error" && (
                <div className="space-y-3">
                  <div>
                    <label htmlFor="builder-onerror" className="mb-0.5 block text-[12px] font-semibold text-text-muted">
                      On-Error Behavior
                    </label>
                    <select id="builder-onerror" value={selected.on_error}
                      onChange={(e) => updateDraft({ ...selected, on_error: e.target.value })}
                      className="h-10 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                      <option value="stop">Stop + audit — gagalkan workflow</option>
                      <option value="continue">Continue on fail — lanjut ke node berikut</option>
                    </select>
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label htmlFor="builder-error-retry" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Max Retry</label>
                      <input id="builder-error-retry" type="number" min={0} max={10} value={selected.max_retry}
                        onChange={(e) => updateDraft({ ...selected, max_retry: Number(e.target.value) })}
                        className="h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    </div>
                    <div>
                      <label htmlFor="builder-error-timeout" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Timeout (detik)</label>
                      <input id="builder-error-timeout" type="number" min={0} max={86400} value={selected.timeout_seconds}
                        onChange={(e) => updateDraft({ ...selected, timeout_seconds: Number(e.target.value) })}
                        className="h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    </div>
                  </div>
                  <p className="rounded-lg bg-surface-muted/60 p-3 text-[12px] leading-snug text-text-muted">
                    Retry dijalankan engine pada siklus reconciler berikutnya
                    (tanpa backoff terjadwal). Kegagalan tercatat di Logs &amp; Audit
                    dan notifikasi workspace; eskalasi otomatis ke node lain
                    belum didukung.
                  </p>
                </div>
              )}

              <Button loading={busy === "save"} className="mt-4 h-11 w-full"
                onClick={() => void runAction("save", async () => {
                  setNotice("Konfigurasi node disimpan.");
                })}>
                Simpan Konfigurasi Node
              </Button>
              <button type="button" onClick={removeSelected}
                className="mt-2 flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-md px-3 py-2 text-[12px] font-semibold text-danger hover:bg-danger/5">
                <Trash2 className="h-3.5 w-3.5" /> Hapus Node Ini
              </button>
            </>
          )}
        </Card>
      </div>
    </div>
  );
}

function CanvasNode({
  x, y, selected, onClick, icon, title, subtitle, warning,
}: {
  x: number;
  y: number;
  selected: boolean;
  onClick: () => void;
  icon: React.ReactNode;
  title: string;
  subtitle: string;
  warning?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`absolute flex cursor-pointer items-center gap-2.5 rounded-xl border bg-surface px-3.5 text-left shadow-card transition-colors ${selected ? "border-brand-700 bg-brand-50 ring-2 ring-brand-700/25" : "border-border hover:border-brand-700/50"}`}
      style={{ left: x, top: y, width: NODE_W, height: NODE_H }}
    >
      <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full ${warning ? "bg-warning/15 text-warning" : "bg-brand-100 text-brand-800"}`}>
        {icon}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-semibold text-text">{title}</span>
        <span className="block truncate text-[11px] text-text-muted">{subtitle}</span>
      </span>
      {selected && <span className="h-2 w-2 shrink-0 rounded-full bg-brand-700" aria-hidden="true" />}
    </button>
  );
}
