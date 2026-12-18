import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import {
  ArrowLeft, Blocks, Bot, CalendarClock, Check, CheckCircle2, ChevronDown,
  Copy, GitBranch, Github, History, Loader2, Maximize, Minus, Network, Pin,
  PinOff, Play, Plus, Redo2, Search, ShieldCheck, StickyNote, Trash2, Undo2,
  Webhook, X, XCircle, Zap,
} from "lucide-react";
import {
  api, type Agent, type Workflow, type WorkflowRevision, type WorkflowRun,
  type WorkflowStickyNote, startWorkflowRun } from "../lib/api";
import {
  ExpressionEditor, validateExpressionTemplate, type ExpressionContext,
} from "./ExpressionEditor";
import { useSession } from "../lib/session";
import { Button, Card } from "../components/ui";
import {
  StepPropertiesFields, TriggerEditor, WorkflowStatusPill, configStr,
  fmtDateTime, fmtStepDuration, newStepDraft, saveWorkflowDrafts, triggerLabel,
  validateWorkflow, workflowToDrafts, type StepDraft,
} from "./workflowShared";

const NODE_W = 224;
const NODE_H = 72;
const COL_GAP = 96;
const ROW_GAP = 36;
const PAD = 48;
const GRID = 22;
const SNAP = 11;

type InspectorTab = "params" | "datamap" | "data" | "error";
interface Viewport { x: number; y: number; zoom: number }
interface PickerState { fromKey: string | null; at?: { x: number; y: number } }
interface CanvasSnapshot { drafts: StepDraft[]; notes: WorkflowStickyNote[] }

const NOTE_COLORS: Record<string, { bg: string; border: string; label: string }> = {
  kuning: { bg: "#FEF3C7", border: "#F59E0B", label: "Kuning" },
  hijau: { bg: "#D1FAE5", border: "#078443", label: "Hijau" },
  biru: { bg: "#DBEAFE", border: "#2563EB", label: "Biru" },
  pink: { bg: "#FCE7F3", border: "#DB2777", label: "Pink" },
  ungu: { bg: "#EDE9FE", border: "#7C3AED", label: "Ungu" },
  abu: { bg: "#F3F4F6", border: "#6B7280", label: "Abu" },
};

const NODE_CATALOG: {
  category: string;
  items: { kind: string; label: string; desc: string; icon: typeof Zap }[];
}[] = [
  {
    category: "Triggers",
    items: [
      { kind: "__trigger_manual", label: "Manual Trigger", desc: "Jalankan workflow dengan klik Execute", icon: Zap },
      { kind: "__trigger_webhook", label: "Webhook", desc: "Mulai dari HTTP request masuk", icon: Webhook },
      { kind: "__trigger_schedule", label: "Schedule", desc: "Cron harian atau interval menit", icon: CalendarClock },
      { kind: "__trigger_github", label: "GitHub", desc: "Event GitHub dengan signature HMAC", icon: Github },
    ],
  },
  {
    category: "Agents & MCP",
    items: [
      { kind: "agent", label: "Muse Agent", desc: "Agent AI dengan akun terikat", icon: Bot },
      { kind: "mcp", label: "MCP Tool", desc: "Panggil tool MCP terdaftar via gateway", icon: Blocks },
      { kind: "adapter", label: "Platform Adapter", desc: "Kirim ke platform (Threads/IG/FB) via MCP", icon: Network },
    ],
  },
  {
    category: "Canvas",
    items: [
      { kind: "__sticky", label: "Sticky Note", desc: "Catatan tempel berwarna di canvas", icon: StickyNote },
    ],
  },
  {
    category: "Logic & Gate",
    items: [
      { kind: "condition", label: "QA Loop / Branch", desc: "Kondisi benar/salah dan loop terbatas", icon: GitBranch },
      { kind: "approval", label: "Human Approval", desc: "Pause sampai manusia menyetujui", icon: ShieldCheck },
    ],
  },
];

function kindIcon(kind: string) {
  switch (kind) {
    case "approval": return ShieldCheck;
    case "condition": return GitBranch;
    case "mcp": return Blocks;
    case "adapter": return Network;
    default: return Bot;
  }
}

function snap(v: number): number {
  return Math.round(v / SNAP) * SNAP;
}

// WorkflowBuilder is Stitch screen 07c raised to n8n-class canvas UX:
// pan/zoom-to-cursor, dotted grid, minimap, fit-view, snap-to-grid,
// multi-select + marquee, duplicate, undo/redo, bezier connections with
// run-flow animation, searchable node picker, per-node run status, and
// an execution-data inspector fed by the latest real run. The muse-lab
// visual language (green #078443, Poppins, sidebar) is preserved.
export function WorkflowBuilder() {
  const { workflowId } = useParams();
  const { workspace } = useSession();
  const [wf, setWf] = useState<Workflow | null>(null);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [drafts, setDrafts] = useState<StepDraft[]>([]);
  const [selectedKeys, setSelectedKeys] = useState<string[]>(["__trigger"]);
  const [tab, setTab] = useState<InspectorTab>("params");
  const [view, setView] = useState<Viewport>({ x: 24, y: 24, zoom: 1 });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [issues, setIssues] = useState<string[]>([]);
  const [validated, setValidated] = useState<boolean | null>(null);
  const [busy, setBusy] = useState("");
  const [dirty, setDirty] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  // Mobile (<xl): canvas dulu, library dilipat, minimap mati default di
  // <768 (menutupi 47% canvas) tapi bisa dinyalakan dari toolbar.
  const [libraryOpen, setLibraryOpen] = useState(false);
  const [minimapOn, setMinimapOn] = useState(
    () => typeof window !== "undefined" && window.innerWidth >= 768,
  );
  const inspectorRef = useRef<HTMLDivElement>(null);
  const revealInspector = () => {
    if (typeof window !== "undefined" && window.innerWidth < 768) {
      window.setTimeout(
        () => inspectorRef.current?.scrollIntoView({ behavior: "smooth", block: "start" }),
        60,
      );
    }
  };
  const [revisions, setRevisions] = useState<WorkflowRevision[]>([]);
  const [selectedEdge, setSelectedEdge] = useState<{ from: string; to: string } | null>(null);
  const [hoverEdge, setHoverEdge] = useState<{ from: string; to: string } | null>(null);
  const [connectFrom, setConnectFrom] = useState<{ from: string; x: number; y: number } | null>(null);
  const [picker, setPicker] = useState<PickerState | null>(null);
  const [pickerQuery, setPickerQuery] = useState("");
  const [marquee, setMarquee] = useState<{ x1: number; y1: number; x2: number; y2: number } | null>(null);
  const [latestRun, setLatestRun] = useState<WorkflowRun | null>(null);
  const [notes, setNotes] = useState<WorkflowStickyNote[]>([]);
  const [selectedNoteId, setSelectedNoteId] = useState<string | null>(null);
  const [pinText, setPinText] = useState("");
  const notesRef = useRef<WorkflowStickyNote[]>([]);
  notesRef.current = notes;
  // Keep notesRef synchronous with state so pointer-up/debounce persists
  // never read a stale snapshot before the next render.
  const setNotesSync = useCallback((next: WorkflowStickyNote[]) => {
    notesRef.current = next;
    setNotes(next);
  }, []);
  const notesDirtyRef = useRef(false);
  const notesSaveTimer = useRef<number | null>(null);
  const [editingName, setEditingName] = useState<string | null>(null);
  const [undoStack, setUndoStack] = useState<CanvasSnapshot[]>([]);
  const [redoStack, setRedoStack] = useState<CanvasSnapshot[]>([]);
  const canvasRef = useRef<HTMLDivElement>(null);
  const fittedRef = useRef(false);
  const historyCoalesce = useRef(0);
  const draftsRef = useRef<StepDraft[]>([]);
  draftsRef.current = drafts;
  const viewRef = useRef(view);
  const pinchRef = useRef<{ pointers: Map<number, { x: number; y: number }>; dist: number; view: Viewport; mid: { x: number; y: number } } | null>(null);
  viewRef.current = view;

  const selectedKey = selectedKeys[selectedKeys.length - 1] ?? "__trigger";

  const load = useCallback(async () => {
    if (!workspace || !workflowId) return;
    try {
      const [w, ag, runs] = await Promise.all([
        api.get<Workflow>(`/workflows/${workflowId}`),
        api.get<{ agents: Agent[] }>("/agents?per_page=100"),
        api.get<{ runs: WorkflowRun[] }>(`/workflows/${workflowId}/runs?per_page=1`),
      ]);
      setWf(w);
      setAgents(ag.agents);
      setDrafts(workflowToDrafts(w));
      setNotesSync(w.sticky_notes ?? []);
      notesDirtyRef.current = false;
      setSelectedKeys([w.steps[0]?.step_key ?? "__trigger"]);
      setLatestRun(runs.runs[0] ?? null);
      setDirty(false);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat builder");
    } finally {
      setLoading(false);
    }
  }, [workspace, workflowId]);

  useEffect(() => { void load(); }, [load]);

  // Poll the latest run while it is active so node status + edge flow
  // animation reflect the real execution.
  useEffect(() => {
    if (!workflowId || !latestRun) return;
    if (latestRun.status !== "running" && latestRun.status !== "queued") return;
    const timer = window.setInterval(() => {
      void api.get<{ runs: WorkflowRun[] }>(`/workflows/${workflowId}/runs?per_page=1`)
        .then((r) => setLatestRun(r.runs[0] ?? null))
        .catch(() => undefined);
    }, 2000);
    return () => window.clearInterval(timer);
  }, [workflowId, latestRun?.status, latestRun?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // Keep the pin JSON editor in sync with the selected node's pin (or
  // its latest output as a starting point for a manual pin).
  useEffect(() => {
    if (!wf || selectedKey === "__trigger") return;
    const pin = (wf.pinned_data ?? []).find((item) => item.step_key === selectedKey);
    if (pin) {
      setPinText(JSON.stringify(pin.data, null, 2));
      return;
    }
    const runStep = (latestRun?.steps ?? []).find((st) => st.step_key === selectedKey);
    if (runStep?.status === "succeeded" && runStep.result_summary) {
      try {
        setPinText(JSON.stringify(JSON.parse(runStep.result_summary) as unknown, null, 2));
      } catch {
        setPinText(JSON.stringify(runStep.result_summary));
      }
      return;
    }
    setPinText(JSON.stringify({ hasil: "data contoh" }, null, 2));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedKey, wf?.id, wf?.pinned_data]);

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
    const autoHeight = PAD * 2 + maxRows * NODE_H + (maxRows - 1) * ROW_GAP;
    const pos = new Map<string, { x: number; y: number }>();
    pos.set("__trigger", { x: PAD, y: PAD + ((maxRows - 1) * (NODE_H + ROW_GAP)) / 2 });
    for (const [col, items] of columns) {
      const colHeight = items.length * NODE_H + (items.length - 1) * ROW_GAP;
      const startY = PAD + (autoHeight - PAD * 2 - colHeight) / 2;
      items.forEach((draft, i) => {
        pos.set(draft.step_key, draft.pos_x > 0 || draft.pos_y > 0
          ? { x: draft.pos_x, y: draft.pos_y }
          : { x: PAD + col * (NODE_W + COL_GAP), y: startY + i * (NODE_H + ROW_GAP) });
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
    let minX = 0; let minY = 0;
    let maxX = PAD * 2 + (maxCol + 1) * NODE_W + maxCol * COL_GAP;
    let maxY = autoHeight;
    for (const p of pos.values()) {
      minX = Math.min(minX, p.x); minY = Math.min(minY, p.y);
      maxX = Math.max(maxX, p.x + NODE_W + PAD);
      maxY = Math.max(maxY, p.y + NODE_H + PAD);
    }
    for (const note of notes) {
      minX = Math.min(minX, note.pos_x); minY = Math.min(minY, note.pos_y);
      maxX = Math.max(maxX, note.pos_x + note.width + PAD);
      maxY = Math.max(maxY, note.pos_y + note.height + PAD);
    }
    return { pos, edges, bounds: { minX, minY, maxX, maxY } };
  }, [drafts, notes]);

  const fitView = useCallback(() => {
    const el = canvasRef.current;
    if (!el) return;
    const { bounds } = layout;
    const w = Math.max(1, bounds.maxX - bounds.minX);
    const h = Math.max(1, bounds.maxY - bounds.minY);
    const zoom = Math.max(0.3, Math.min(1.1, Math.min(el.clientWidth / w, el.clientHeight / h)));
    setView({
      zoom,
      x: (el.clientWidth - w * zoom) / 2 - bounds.minX * zoom,
      y: (el.clientHeight - h * zoom) / 2 - bounds.minY * zoom,
    });
  }, [layout]);

  useEffect(() => {
    if (fittedRef.current || loading || !wf) return;
    fittedRef.current = true;
    // Open at a readable zoom anchored on the trigger (n8n behaviour);
    // the Fit button still frames the whole graph.
    const el = canvasRef.current;
    const { bounds } = layout;
    const w = Math.max(1, bounds.maxX - bounds.minX);
    const h = Math.max(1, bounds.maxY - bounds.minY);
    const fitZoom = el ? Math.min(el.clientWidth / w, el.clientHeight / h) : 1;
    if (fitZoom >= 0.65) {
      fitView();
    } else if (el) {
      const zoom = 0.75;
      setView({
        zoom,
        x: 24 - bounds.minX * zoom,
        y: (el.clientHeight - h * zoom) / 2 - bounds.minY * zoom,
      });
    }
  }, [loading, wf, fitView, layout]);

  // ---- history (undo/redo over canvas drafts + sticky notes) ----
  const undoStackRef = useRef<CanvasSnapshot[]>([]);
  const redoStackRef = useRef<CanvasSnapshot[]>([]);
  const snapshot = useCallback((): CanvasSnapshot => ({
    drafts: structuredClone(draftsRef.current),
    notes: structuredClone(notesRef.current),
  }), []);
  const pushHistory = useCallback((coalesce = false) => {
    const now = Date.now();
    if (coalesce && now - historyCoalesce.current < 900) return;
    historyCoalesce.current = now;
    undoStackRef.current = [...undoStackRef.current.slice(-49), snapshot()];
    redoStackRef.current = [];
    setUndoStack(undoStackRef.current);
    setRedoStack([]);
  }, [snapshot]);

  const persistNotes = useCallback(async (next: WorkflowStickyNote[]) => {
    if (!workflowId) return;
    // An immediate save supersedes any pending debounced save, whose
    // captured snapshot could otherwise overwrite newer note state.
    if (notesSaveTimer.current) {
      window.clearTimeout(notesSaveTimer.current);
      notesSaveTimer.current = null;
    }
    try {
      const saved = await api.put<Workflow>(`/workflows/${workflowId}/sticky-notes`, {
        notes: next.map((n) => ({
          id: n.id, text: n.text, color: n.color,
          pos_x: n.pos_x, pos_y: n.pos_y, width: n.width, height: n.height,
        })),
      });
      notesDirtyRef.current = false;
      setWf((prev) => (prev ? { ...prev, sticky_notes: saved.sticky_notes } : prev));
    } catch (e) {
      notesDirtyRef.current = true;
      setError(e instanceof Error ? e.message : "Gagal menyimpan catatan tempel");
    }
  }, [workflowId]);

  const persistNotesDebounced = useCallback(() => {
    notesDirtyRef.current = true;
    if (notesSaveTimer.current) window.clearTimeout(notesSaveTimer.current);
    // Read the latest notes at fire time, not the captured snapshot.
    notesSaveTimer.current = window.setTimeout(() => { void persistNotes(notesRef.current); }, 700);
  }, [persistNotes]);

  const applySnapshot = useCallback((snap: CanvasSnapshot) => {
    setDrafts(structuredClone(snap.drafts));
    setNotesSync(structuredClone(snap.notes));
    setDirty(true);
    setValidated(null);
    void persistNotes(snap.notes);
  }, [persistNotes]);

  const undo = useCallback(() => {
    const prev = undoStackRef.current;
    if (prev.length === 0) return;
    const next = prev[prev.length - 1];
    undoStackRef.current = prev.slice(0, -1);
    redoStackRef.current = [...redoStackRef.current, snapshot()];
    setUndoStack(undoStackRef.current);
    setRedoStack(redoStackRef.current);
    applySnapshot(next);
  }, [snapshot, applySnapshot]);

  const redo = useCallback(() => {
    const prev = redoStackRef.current;
    if (prev.length === 0) return;
    const next = prev[prev.length - 1];
    redoStackRef.current = prev.slice(0, -1);
    undoStackRef.current = [...undoStackRef.current, snapshot()];
    setUndoStack(undoStackRef.current);
    setRedoStack(redoStackRef.current);
    applySnapshot(next);
  }, [snapshot, applySnapshot]);

  const keyHandlerRef = useRef<(e: KeyboardEvent) => void>(() => undefined);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => keyHandlerRef.current(e);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (loading) return <Card className="py-12 text-center text-sm text-text-muted">Memuat visual builder…</Card>;
  if (!wf) return <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error || "Workflow tidak ditemukan."}</Card>;

  const selected = drafts.find((d) => d.step_key === selectedKey) ?? null;
  const agentCount = drafts.filter((d) => d.kind === "agent").length;
  const runStepByKey = new Map((latestRun?.steps ?? []).map((s) => [s.step_key, s]));
  const runActive = latestRun?.status === "running" || latestRun?.status === "queued";

  function updateDraft(next: StepDraft) {
    pushHistory(true);
    setDrafts(drafts.map((d) => (d.step_key === next.step_key ? next : d)));
    setDirty(true);
    setValidated(null);
  }

  function addStep(kind: string, pos?: { x: number; y: number }, fromKey?: string | null) {
    pushHistory();
    const anchor = fromKey && fromKey !== "__trigger" ? fromKey : selectedKey;
    const draft = newStepDraft(kind, drafts, agents, anchor, pos);
    if (kind === "mcp") draft.name = "Social MCP";
    if (fromKey === "__trigger") draft.depends_on = [];
    if (!pos) {
      const anchorPos = layout.pos.get(anchor) ?? layout.pos.get("__trigger") ?? { x: PAD, y: PAD };
      draft.pos_x = snap(anchorPos.x + NODE_W + COL_GAP);
      draft.pos_y = snap(anchorPos.y);
    } else {
      draft.pos_x = snap(Math.max(0, pos.x));
      draft.pos_y = snap(Math.max(0, pos.y));
    }
    setDrafts([...drafts, draft]);
    setSelectedKeys([draft.step_key]);
    setTab("params");
    setDirty(true);
    setValidated(null);
  }

  function addNote(at?: { x: number; y: number }) {
    pushHistory();
    const el = canvasRef.current;
    const v = viewRef.current;
    const center = at ?? (el
      ? { x: (el.clientWidth / 2 - v.x) / v.zoom - 120, y: (el.clientHeight / 2 - v.y) / v.zoom - 80 }
      : { x: PAD, y: PAD });
    const cascade = (notesRef.current.length % 5) * 28;
    const note: WorkflowStickyNote = {
      id: crypto.randomUUID(),
      text: "Catatan baru — klik untuk menulis…",
      color: "kuning",
      pos_x: snap(Math.max(0, center.x + cascade)),
      pos_y: snap(Math.max(0, center.y + cascade)),
      width: 240,
      height: 160,
    };
    const next = [...notesRef.current, note];
    setNotesSync(next);
    setSelectedNoteId(note.id);
    void persistNotes(next);
    setNotice("Catatan tempel ditambahkan dan tersimpan. Seret kepalanya untuk memindah, sudut kanan-bawah untuk mengubah ukuran.");
  }

  function pickNode(kind: string) {
    const fromKey = picker?.fromKey ?? null;
    const at = picker?.at;
    setPicker(null);
    setPickerQuery("");
    (document.activeElement as HTMLElement | null)?.blur();
    if (kind === "__sticky") {
      addNote(at);
      return;
    }
    if (kind.startsWith("__trigger")) {
      setSelectedKeys(["__trigger"]);
      setNotice("Atur trigger di panel inspector kanan, lalu simpan.");
      return;
    }
    addStep(kind, at, fromKey);
  }

  // Screen -> world coordinates.
  function worldPoint(clientX: number, clientY: number): { x: number; y: number } {
    const el = canvasRef.current;
    if (!el) return { x: PAD, y: PAD };
    const rect = el.getBoundingClientRect();
    const v = viewRef.current;
    return {
      x: (clientX - rect.left - v.x) / v.zoom,
      y: (clientY - rect.top - v.y) / v.zoom,
    };
  }

  function onCanvasDrop(e: React.DragEvent) {
    e.preventDefault();
    const kind = e.dataTransfer.getData("application/x-muse-node-kind");
    if (!kind) return;
    const point = worldPoint(e.clientX, e.clientY);
    if (kind === "__sticky") {
      addNote({ x: point.x - 120, y: point.y - 80 });
      return;
    }
    addStep(kind, { x: point.x - NODE_W / 2, y: point.y - NODE_H / 2 });
  }

  function onWheel(e: React.WheelEvent) {
    const el = canvasRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const cx = e.clientX - rect.left;
    const cy = e.clientY - rect.top;
    setView((v) => {
      const zoom = Math.max(0.25, Math.min(2, v.zoom * Math.exp(-e.deltaY * 0.0015)));
      const wx = (cx - v.x) / v.zoom;
      const wy = (cy - v.y) / v.zoom;
      return { zoom, x: cx - wx * zoom, y: cy - wy * zoom };
    });
  }

  // Background pointer: drag = pan, shift+drag = marquee multi-select,
  // plain click clears selection, two fingers = pinch zoom (touch).
  function onBackgroundPointerDown(e: React.PointerEvent) {
    if (e.pointerType === "touch") {
      const el = canvasRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      const existing = pinchRef.current;
      const pointers = existing?.pointers ?? new Map<number, { x: number; y: number }>();
      pointers.set(e.pointerId, { x: e.clientX - rect.left, y: e.clientY - rect.top });
      if (pointers.size === 2) {
        const [a, b] = [...pointers.values()];
        pinchRef.current = {
          pointers,
          dist: Math.hypot(a.x - b.x, a.y - b.y) || 1,
          view: viewRef.current,
          mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 },
        };
        const onPinchMove = (ev: PointerEvent) => {
          const pinch = pinchRef.current;
          if (!pinch || !pinch.pointers.has(ev.pointerId)) return;
          pinch.pointers.set(ev.pointerId, { x: ev.clientX - rect.left, y: ev.clientY - rect.top });
          if (pinch.pointers.size !== 2) return;
          const [p1, p2] = [...pinch.pointers.values()];
          const dist = Math.hypot(p1.x - p2.x, p1.y - p2.y) || 1;
          const zoom = Math.max(0.25, Math.min(2, pinch.view.zoom * (dist / pinch.dist)));
          const wx = (pinch.mid.x - pinch.view.x) / pinch.view.zoom;
          const wy = (pinch.mid.y - pinch.view.y) / pinch.view.zoom;
          const midNow = { x: (p1.x + p2.x) / 2, y: (p1.y + p2.y) / 2 };
          setView({ zoom, x: midNow.x - wx * zoom, y: midNow.y - wy * zoom });
        };
        const onPinchUp = (ev: PointerEvent) => {
          pinchRef.current?.pointers.delete(ev.pointerId);
          if (!pinchRef.current || pinchRef.current.pointers.size === 0) {
            pinchRef.current = null;
            window.removeEventListener("pointermove", onPinchMove);
            window.removeEventListener("pointerup", onPinchUp);
            window.removeEventListener("pointercancel", onPinchUp);
          }
        };
        window.addEventListener("pointermove", onPinchMove);
        window.addEventListener("pointerup", onPinchUp);
        window.addEventListener("pointercancel", onPinchUp);
        return;
      }
      // First touch finger falls through to the pan handler below; make
      // sure the pointer is forgotten when it lifts without a pinch.
      const forget = (ev: PointerEvent) => {
        if (ev.pointerId !== e.pointerId) return;
        pinchRef.current?.pointers.delete(ev.pointerId);
        if (pinchRef.current && pinchRef.current.pointers.size === 0) pinchRef.current = null;
        window.removeEventListener("pointerup", forget);
        window.removeEventListener("pointercancel", forget);
      };
      pinchRef.current = { pointers, dist: 1, view: viewRef.current, mid: { x: 0, y: 0 } };
      window.addEventListener("pointerup", forget);
      window.addEventListener("pointercancel", forget);
    }
    if (e.button !== 0) return;
    const startView = viewRef.current;
    const startX = e.clientX;
    const startY = e.clientY;
    const marqueeMode = e.shiftKey;
    const startWorld = worldPoint(e.clientX, e.clientY);
    let moved = false;
    const onMove = (ev: PointerEvent) => {
      if (pinchRef.current && pinchRef.current.pointers.size >= 2) return;
      const dx = ev.clientX - startX;
      const dy = ev.clientY - startY;
      if (Math.abs(dx) + Math.abs(dy) > 3) moved = true;
      if (!moved) return;
      if (marqueeMode) {
        const p = worldPoint(ev.clientX, ev.clientY);
        setMarquee({ x1: startWorld.x, y1: startWorld.y, x2: p.x, y2: p.y });
      } else {
        setView({ ...startView, x: startView.x + dx, y: startView.y + dy });
      }
    };
    const onUp = (ev: PointerEvent) => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      if (marqueeMode && moved) {
        const p = worldPoint(ev.clientX, ev.clientY);
        const [x1, x2] = [Math.min(startWorld.x, p.x), Math.max(startWorld.x, p.x)];
        const [y1, y2] = [Math.min(startWorld.y, p.y), Math.max(startWorld.y, p.y)];
        const hit = draftsRef.current
          .filter((d) => {
            const pos = layout.pos.get(d.step_key);
            return pos && pos.x + NODE_W >= x1 && pos.x <= x2 && pos.y + NODE_H >= y1 && pos.y <= y2;
          })
          .map((d) => d.step_key);
        if (hit.length > 0) setSelectedKeys(hit);
        setMarquee(null);
      } else if (!moved) {
        setSelectedKeys([]);
        setSelectedEdge(null);
        setSelectedNoteId(null);
      }
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  // Node drag: moves every selected node together, snap-to-grid,
  // positions persisted on release for already-saved steps.
  function onNodePointerDown(e: React.PointerEvent, draft: StepDraft) {
    if ((e.target as HTMLElement).closest("[data-node-port],[data-node-delete],[data-node-add]")) return;
    e.preventDefault();
    e.stopPropagation();
    let keys = selectedKeys;
    if (e.shiftKey) {
      keys = selectedKeys.includes(draft.step_key)
        ? selectedKeys.filter((k) => k !== draft.step_key)
        : [...selectedKeys, draft.step_key];
      setSelectedKeys(keys);
      if (!keys.includes(draft.step_key)) return;
    } else if (!selectedKeys.includes(draft.step_key)) {
      keys = [draft.step_key];
      setSelectedKeys(keys);
    }
    setSelectedEdge(null);
    const origins = new Map(keys.map((k) => [k, layout.pos.get(k) ?? { x: PAD, y: PAD }]));
    const startX = e.clientX;
    const startY = e.clientY;
    let moved = false;
    let historyPushed = false;
    const onMove = (ev: PointerEvent) => {
      const v = viewRef.current;
      const dx = (ev.clientX - startX) / v.zoom;
      const dy = (ev.clientY - startY) / v.zoom;
      if (Math.abs(dx) + Math.abs(dy) > 3) moved = true;
      if (!moved) return;
      if (!historyPushed) { pushHistory(); historyPushed = true; }
      setDrafts((prev) => prev.map((d) => {
        const orig = origins.get(d.step_key);
        if (!orig) return d;
        return { ...d, pos_x: snap(Math.max(0, orig.x + dx)), pos_y: snap(Math.max(0, orig.y + dy)) };
      }));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      if (!moved || !wf) return;
      const movedDrafts = draftsRef.current.filter((d) => keys.includes(d.step_key));
      const savedOnes = movedDrafts.filter((d) => wf.steps.some((st) => st.step_key === d.step_key));
      if (savedOnes.length > 0) {
        void api.put<Workflow>(`/workflows/${wf.id}/positions`, {
          positions: savedOnes.map((d) => ({ step_key: d.step_key, pos_x: d.pos_x, pos_y: d.pos_y })),
        }).then((saved) => setWf(saved)).catch(() => setDirty(true));
      }
      if (savedOnes.length < movedDrafts.length) setDirty(true);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  // Sticky note drag (header) and resize (bottom-right handle). Both
  // push one history entry and persist to the backend on release.
  function onNotePointerDown(e: React.PointerEvent, note: WorkflowStickyNote, mode: "move" | "resize") {
    e.preventDefault();
    e.stopPropagation();
    setSelectedNoteId(note.id);
    const startX = e.clientX;
    const startY = e.clientY;
    const origin = { ...note };
    let moved = false;
    let historyPushed = false;
    const onMove = (ev: PointerEvent) => {
      const v = viewRef.current;
      const dx = (ev.clientX - startX) / v.zoom;
      const dy = (ev.clientY - startY) / v.zoom;
      if (Math.abs(dx) + Math.abs(dy) > 3) moved = true;
      if (!moved) return;
      if (!historyPushed) { pushHistory(); historyPushed = true; }
      setNotesSync(notesRef.current.map((n) => {
        if (n.id !== note.id) return n;
        if (mode === "move") {
          return { ...n, pos_x: snap(Math.max(0, origin.pos_x + dx)), pos_y: snap(Math.max(0, origin.pos_y + dy)) };
        }
        return {
          ...n,
          width: Math.min(2000, Math.max(120, snap(origin.width + dx))),
          height: Math.min(2000, Math.max(80, snap(origin.height + dy))),
        };
      }));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      if (moved) void persistNotes(notesRef.current);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function updateNote(note: WorkflowStickyNote, patch: Partial<WorkflowStickyNote>, immediate = false) {
    const next = notesRef.current.map((n) => (n.id === note.id ? { ...n, ...patch } : n));
    setNotesSync(next);
    if (immediate) void persistNotes(next);
    else persistNotesDebounced();
  }

  function onPortPointerDown(e: React.PointerEvent, fromKey: string) {
    e.preventDefault();
    e.stopPropagation();
    const point = worldPoint(e.clientX, e.clientY);
    setConnectFrom({ from: fromKey, x: point.x, y: point.y });
    const onMove = (ev: PointerEvent) => {
      const p = worldPoint(ev.clientX, ev.clientY);
      setConnectFrom((prev) => (prev ? { ...prev, x: p.x, y: p.y } : prev));
    };
    const onUp = (ev: PointerEvent) => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      setConnectFrom(null);
      const targetEl = document.elementFromPoint(ev.clientX, ev.clientY)
        ?.closest<HTMLElement>("[data-node-key]");
      const toKey = targetEl?.dataset.nodeKey;
      if (!toKey || toKey === fromKey || toKey === "__trigger") return;
      connectNodes(fromKey, toKey);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function connectNodes(fromKey: string, toKey: string) {
    const target = drafts.find((d) => d.step_key === toKey);
    if (!target || target.depends_on.includes(fromKey)) return;
    const byKey = new Map(drafts.map((d) => [d.step_key, d]));
    const seen = new Set<string>();
    const stack = [fromKey];
    while (stack.length > 0) {
      const key = stack.pop() as string;
      if (key === toKey) {
        setError(`Sambungan ${fromKey} → ${toKey} membuat siklus dependensi; ditolak.`);
        return;
      }
      if (seen.has(key)) continue;
      seen.add(key);
      stack.push(...(byKey.get(key)?.depends_on ?? []));
    }
    setError("");
    pushHistory();
    setDrafts(drafts.map((d) => (d.step_key === toKey
      ? { ...d, depends_on: [...d.depends_on, fromKey] }
      : d)));
    setDirty(true);
    setValidated(null);
    setNotice(`Node ${toKey} kini bergantung pada ${fromKey}. Simpan untuk menerapkan.`);
  }

  function deleteEdge(from: string, to: string) {
    pushHistory();
    setDrafts(drafts.map((d) => (d.step_key === to
      ? { ...d, depends_on: d.depends_on.filter((dep) => dep !== from) }
      : d)));
    setSelectedEdge(null);
    setDirty(true);
    setValidated(null);
  }

  function deleteSelected() {
    if (selectedNoteId) {
      pushHistory();
      const next = notesRef.current.filter((n) => n.id !== selectedNoteId);
      setNotesSync(next);
      setSelectedNoteId(null);
      void persistNotes(next);
      setNotice("Catatan tempel dihapus (Ctrl+Z untuk membatalkan).");
      return;
    }
    const keys = selectedKeys.filter((k) => k !== "__trigger");
    if (selectedEdge && selectedEdge.from !== "__trigger") {
      deleteEdge(selectedEdge.from, selectedEdge.to);
      return;
    }
    if (keys.length === 0) return;
    pushHistory();
    setDrafts(
      drafts
        .filter((d) => !keys.includes(d.step_key))
        .map((d) => ({ ...d, depends_on: d.depends_on.filter((dep) => !keys.includes(dep)) })),
    );
    setSelectedKeys(["__trigger"]);
    setDirty(true);
    setValidated(null);
  }

  function duplicateSelected() {
    const sources = drafts.filter((d) => selectedKeys.includes(d.step_key));
    if (sources.length === 0) return;
    pushHistory();
    const keyMap = new Map<string, string>();
    const copies: StepDraft[] = [];
    const taken = new Set(drafts.map((d) => d.step_key));
    for (const src of sources) {
      let key = `${src.step_key}-copy`;
      let n = 2;
      while (taken.has(key)) { key = `${src.step_key}-copy-${n}`; n += 1; }
      taken.add(key);
      keyMap.set(src.step_key, key);
      const pos = layout.pos.get(src.step_key) ?? { x: src.pos_x, y: src.pos_y };
      copies.push({
        ...structuredClone(src),
        step_key: key,
        name: `${src.name} (salinan)`,
        pos_x: snap(pos.x + 44),
        pos_y: snap(pos.y + 44),
      });
    }
    for (const copy of copies) {
      copy.depends_on = copy.depends_on.map((dep) => keyMap.get(dep) ?? dep);
      if (copy.escalate_to && keyMap.has(copy.escalate_to)) {
        copy.escalate_to = keyMap.get(copy.escalate_to) as string;
      }
    }
    setDrafts([...drafts, ...copies]);
    setSelectedKeys(copies.map((c) => c.step_key));
    setDirty(true);
    setValidated(null);
  }

  function validateDraftExpressions(): string | null {
    for (const draft of drafts) {
      const fields: [string, string][] = [[draft.prompt_template, `Node "${draft.name}" instruksi`]];
      const collect = (value: unknown, label: string) => {
        if (typeof value === "string") fields.push([value, label]);
        else if (value && typeof value === "object" && !Array.isArray(value)) {
          for (const [k, v] of Object.entries(value as Record<string, unknown>)) collect(v, `${label}.${k}`);
        } else if (Array.isArray(value)) {
          value.forEach((v, i) => collect(v, `${label}[${i}]`));
        }
      };
      for (const key of ["arguments", "payload_mapping", "value"]) {
        if (draft.config?.[key] !== undefined) collect(draft.config[key], `Node "${draft.name}" ${key}`);
      }
      for (const [text, label] of fields) {
        const errors = validateExpressionTemplate(text);
        if (errors.length > 0) return `${label}: ${errors[0]}`;
      }
    }
    return null;
  }

  async function ensureSaved(): Promise<Workflow> {
    if (!wf) throw new Error("Workflow belum dimuat");
    const expressionError = validateDraftExpressions();
    if (expressionError) throw new Error(expressionError);
    if (notesDirtyRef.current) await persistNotes(notesRef.current);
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
    setLatestRun(run);
    setNotice(`Test run dimulai (${run.status}). Status node tampil di canvas.`);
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
    const run = await startWorkflowRun(saved.id, { prompt: "Execute dari visual builder" });
    setLatestRun(run);
    setNotice(`Workflow dijalankan (${run.status}). Status node tampil di canvas.`);
  });

  const doPartialRun = (fromKey: string) => runAction("partial", async (saved) => {
    const run = await api.post<WorkflowRun>(`/workflows/${saved.id}/partial-run`, {
      from_step_key: fromKey,
      input: { prompt: "Partial execution dari visual builder" },
    });
    setLatestRun(run);
    const reused = run.steps.filter((st) => st.data_source === "reused").length;
    const pinned = run.steps.filter((st) => st.data_source === "pinned").length;
    const skipped = run.steps.filter((st) => st.status === "skipped").length;
    setNotice(
      `Partial execution dari node "${fromKey}" dimulai (${run.status}): ` +
      `${reused} node upstream memakai hasil run sebelumnya, ${pinned} memakai data pin, ` +
      `${skipped} node di luar jalur dilewati. Hanya node itu + downstream yang dieksekusi.`,
    );
    setTab("data");
  });

  async function pinAction(action: string, fn: () => Promise<Workflow>, message: string) {
    setBusy(action);
    setError("");
    setNotice("");
    try {
      const saved = await fn();
      setWf((prev) => (prev ? { ...prev, pinned_data: saved.pinned_data } : saved));
      setNotice(message);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Aksi pin gagal");
    } finally {
      setBusy("");
    }
  }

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

  async function commitName() {
    if (editingName === null || !wf) return;
    const name = editingName.trim();
    setEditingName(null);
    if (!name || name === wf.name) return;
    const expressionError = validateDraftExpressions();
    if (expressionError) {
      setError(expressionError);
      return;
    }
    const renamed: Workflow = { ...wf, name };
    setWf(renamed);
    setDirty(true);
    try {
      const saved = await saveWorkflowDrafts(renamed, drafts);
      setWf(saved);
      setDrafts(workflowToDrafts(saved));
      setDirty(false);
      setNotice("Nama workflow disimpan.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal menyimpan nama");
    }
  }

  const libraryGroups = NODE_CATALOG.map((group) => ({
    title: group.category,
    items: group.items.map((item) => ({
      label: item.label,
      icon: item.icon,
      kind: item.kind.startsWith("__trigger") ? undefined : item.kind,
      action: () => {
        if (item.kind === "__sticky") addNote();
        else if (item.kind.startsWith("__trigger")) setSelectedKeys(["__trigger"]);
        else addStep(item.kind);
      },
    })),
  }));

  const pickerGroups = NODE_CATALOG
    .map((group) => ({
      ...group,
      items: group.items.filter((item) =>
        `${item.label} ${item.desc}`.toLowerCase().includes(pickerQuery.trim().toLowerCase())),
    }))
    .filter((group) => group.items.length > 0);

  keyHandlerRef.current = (e: KeyboardEvent) => {
    const target = e.target as HTMLElement;
    const typing = ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable;
    if (e.key === "Escape") {
      setPicker(null);
      setPickerQuery("");
      setSelectedEdge(null);
      setHistoryOpen(false);
      if (typing) target.blur();
      return;
    }
    if (typing) return;
    const mod = e.metaKey || e.ctrlKey;
    if (mod && e.key.toLowerCase() === "z" && !e.shiftKey) { e.preventDefault(); undo(); }
    else if (mod && ((e.key.toLowerCase() === "z" && e.shiftKey) || e.key.toLowerCase() === "y")) { e.preventDefault(); redo(); }
    else if (mod && e.key.toLowerCase() === "d") { e.preventDefault(); duplicateSelected(); }
    else if (e.key === "Delete" || e.key === "Backspace") { e.preventDefault(); deleteSelected(); }
  };

  const selectedRunStep = selected ? runStepByKey.get(selected.step_key) : undefined;
  const pinnedKeys = new Set((wf.pinned_data ?? []).map((pin) => pin.step_key));
  const selectedPin = selected
    ? (wf.pinned_data ?? []).find((pin) => pin.step_key === selected.step_key)
    : undefined;
  const selectedNote = notes.find((n) => n.id === selectedNoteId) ?? null;

  // Expression sample data: pinned data wins (that is what runs will
  // use), then the latest run's succeeded results.
  const expressionContext: ExpressionContext = (() => {
    const stepResults: Record<string, string> = {};
    for (const st of latestRun?.steps ?? []) {
      if (st.status === "succeeded" && st.result_summary) stepResults[st.step_key] = st.result_summary;
    }
    for (const pin of wf.pinned_data ?? []) {
      stepResults[pin.step_key] = typeof pin.data === "string" ? pin.data : JSON.stringify(pin.data);
    }
    let previousResult: string | undefined;
    if (selected) {
      const idx = drafts.findIndex((d) => d.step_key === selected.step_key);
      for (let i = idx - 1; i >= 0; i -= 1) {
        if (stepResults[drafts[i].step_key] !== undefined) {
          previousResult = stepResults[drafts[i].step_key];
          break;
        }
      }
    }
    return {
      stepKeys: drafts.filter((d) => d.step_key !== selectedKey).map((d) => d.step_key),
      sample: {
        input: latestRun?.input ?? { prompt: "Contoh input run" },
        stepResults,
        previousResult,
      },
    };
  })();

  return (
    <div>
      <style>{`@keyframes muse-flow { to { stroke-dashoffset: -28; } } .muse-flow-line { stroke-dasharray: 7 7; animation: muse-flow 0.7s linear infinite; }`}</style>
      <Link to="/workflows" className="mb-1 inline-flex min-h-[44px] items-center gap-1.5 text-[13px] font-semibold text-text-muted hover:text-brand-700 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:mb-3 md:min-h-0">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Workflows
      </Link>

      <div className="relative mb-4 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex flex-col gap-3 px-4 py-4 lg:flex-row lg:items-start lg:justify-between lg:px-6">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              {editingName !== null ? (
                <input
                  autoFocus
                  data-testid="workflow-name-input"
                  value={editingName}
                  onChange={(e) => setEditingName(e.target.value)}
                  onBlur={() => void commitName()}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") (e.target as HTMLInputElement).blur();
                    if (e.key === "Escape") setEditingName(null);
                  }}
                  className="h-11 w-full min-w-0 rounded-md border border-brand-700 bg-surface px-2 text-[18px] font-bold text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20 md:h-9 md:min-w-[240px]"
                />
              ) : (
                <h1
                  data-testid="workflow-name"
                  title="Klik untuk mengubah nama workflow"
                  onClick={() => setEditingName(wf.name)}
                  className="cursor-text truncate rounded px-1 text-[22px] font-bold leading-[28px] tracking-[-0.3px] text-text hover:bg-brand-50"
                >
                  {wf.name}
                </h1>
              )}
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
              {latestRun && (
                <Link to={`/workflows/${wf.id}/runs/${latestRun.id}`}
                  className="inline-flex items-center gap-1 rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text hover:bg-brand-50">
                  {runActive && <Loader2 className="h-3 w-3 animate-spin" />}
                  Run terakhir: {latestRun.status}
                </Link>
              )}
            </div>
            <p className="mt-1 truncate font-mono text-[12px] text-text-muted">
              {wf.slug} · {triggerLabel(wf)}
            </p>
          </div>
          <div className="relative grid shrink-0 grid-cols-2 items-center gap-2 lg:flex lg:flex-wrap">
            <Button variant="secondary" onClick={() => void toggleHistory()} className="h-11 text-[13px] md:h-10">
              <History className="h-3.5 w-3.5" /> v{wf.version} · History
              <ChevronDown className="h-3.5 w-3.5" />
            </Button>
            {historyOpen && (
              <div className="absolute right-0 top-12 z-30 w-[min(18rem,calc(100vw-3rem))] rounded-xl border border-border bg-surface p-3 shadow-popover">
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
            <Button variant="secondary" loading={busy === "validate"} onClick={() => void doValidate()} className="h-11 text-[13px] md:h-10">
              Validate
            </Button>
            <Button variant="secondary" loading={busy === "test"} onClick={() => void doTestRun()} className="h-11 text-[13px] md:h-10">
              <Play className="h-3.5 w-3.5" /> Test Run
            </Button>
            <Button loading={busy === "publish"} onClick={() => void doPublish()} className="h-11 text-[13px] md:h-10">
              {wf.has_unpublished_changes ? "Publish Ulang" : "Publish"}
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

      <div className="grid min-w-0 items-start gap-4 xl:grid-cols-[210px_minmax(0,1fr)_330px]">
        {/* Node library */}
        <Card className="order-3 p-4 xl:order-none">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-[15px] font-bold text-text">Node Library</h2>
            <button type="button" aria-expanded={libraryOpen} onClick={() => setLibraryOpen((v) => !v)}
              className="flex min-h-[44px] cursor-pointer items-center gap-1 rounded-md px-2 text-[13px] font-semibold text-brand-700 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 xl:hidden">
              {libraryOpen ? "Tutup" : "Buka daftar node"}
              <ChevronDown className={`h-4 w-4 transition-transform ${libraryOpen ? "rotate-180" : ""}`} />
            </button>
            <button type="button" data-testid="open-node-picker" title="Cari dan tambah node"
              onClick={() => setPicker({ fromKey: null })}
              className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full bg-brand-700 text-white hover:bg-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-7 md:w-7">
              <Plus className="h-4 w-4" />
            </button>
          </div>
          <div className={libraryOpen ? "block" : "hidden xl:block"}>
          <p className="mt-0.5 text-[11px] leading-snug text-text-muted">
            Seret item ke canvas, klik untuk menambah, atau klik + di port
            node. Seret latar untuk pan, roda mouse atau cubit (pinch) untuk
            zoom, Shift+seret untuk memilih banyak node.
          </p>
          {libraryGroups.map((group) => (
            <div key={group.title} className="mt-4">
              <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">{group.title}</p>
              <div className="space-y-2">
                {group.items.map((item) => (
                  <button key={item.label} type="button" title={item.label}
                    draggable={Boolean(item.kind)}
                    data-node-kind={item.kind}
                    onDragStart={(e) => {
                      if (item.kind) {
                        e.dataTransfer.setData("application/x-muse-node-kind", item.kind);
                        e.dataTransfer.effectAllowed = "copy";
                      }
                    }}
                    onClick={item.action}
                    className="flex min-h-[44px] w-full cursor-grab items-center gap-2 rounded-lg border border-border px-3 py-2.5 text-left text-[13px] font-medium text-text transition-colors hover:border-brand-700/50 hover:bg-brand-50 active:cursor-grabbing">
                    <item.icon className="h-4 w-4 shrink-0 text-brand-700" />
                    {item.label}
                  </button>
                ))}
              </div>
            </div>
          ))}
          <div className="mt-5 hidden rounded-lg bg-surface-muted/60 p-3 text-[11px] leading-relaxed text-text-muted md:block">
            <p className="font-bold text-text">Pintasan</p>
            <p>Delete hapus · Ctrl+Z undo · Ctrl+Shift+Z redo · Ctrl+D duplikat · Esc batal · klik dua kali canvas tambah node</p>
          </div>
          </div>
        </Card>

        {/* Canvas */}
        <Card className="order-1 min-w-0 overflow-hidden p-0 xl:order-none">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-2.5">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-surface-muted px-2.5 py-1 text-[11px] font-semibold text-text">
              <span className={`h-1.5 w-1.5 rounded-full ${runActive ? "animate-pulse bg-warning" : "bg-brand-700"}`} />
              {wf.name} · {drafts.length} Nodes{notes.length > 0 ? ` · ${notes.length} Catatan` : ""}
              {selectedKeys.length > 1 && ` · ${selectedKeys.length} terpilih`}
            </span>
            <span className="hidden text-[11px] text-text-muted lg:inline">
              Pan: seret latar · Zoom: roda mouse · Multi-select: Shift+klik / Shift+seret
            </span>
          </div>
          <div
            ref={canvasRef}
            data-testid="workflow-canvas"
            data-zoom={view.zoom.toFixed(3)}
            data-pan-x={Math.round(view.x)}
            data-pan-y={Math.round(view.y)}
            onDragOver={(e) => { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; }}
            onDrop={onCanvasDrop}
            onWheel={onWheel}
            onPointerDown={onBackgroundPointerDown}
            onDoubleClick={(e) => {
              if ((e.target as HTMLElement).closest("[data-node-key]")) return;
              const p = worldPoint(e.clientX, e.clientY);
              setPicker({ fromKey: null, at: { x: p.x - NODE_W / 2, y: p.y - NODE_H / 2 } });
            }}
            className="relative h-[min(520px,62dvh)] cursor-grab overflow-hidden [touch-action:pan-y_pinch-zoom] active:cursor-grabbing md:h-[640px] md:touch-none"
            style={{
              backgroundImage: "radial-gradient(circle, rgba(23,37,29,0.16) 1px, transparent 1px)",
              backgroundSize: `${GRID * view.zoom}px ${GRID * view.zoom}px`,
              backgroundPosition: `${view.x}px ${view.y}px`,
              backgroundColor: "#F5F8F6",
            }}
          >
            <div
              className="absolute left-0 top-0 origin-top-left"
              style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.zoom})` }}
            >
              <svg className="absolute left-0 top-0 overflow-visible" width="1" height="1" aria-hidden="true">
                <defs>
                  <marker id="muse-arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
                    <path d="M 0 0 L 10 5 L 0 10 z" fill="#078443" />
                  </marker>
                  <marker id="muse-arrow-warn" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
                    <path d="M 0 0 L 10 5 L 0 10 z" fill="#D97706" />
                  </marker>
                </defs>
                {layout.edges.map((edge) => {
                  const from = layout.pos.get(edge.from);
                  const to = layout.pos.get(edge.to);
                  if (!from || !to) return null;
                  const x1 = from.x + NODE_W;
                  const y1 = from.y + NODE_H / 2;
                  const x2 = to.x - 6;
                  const y2 = to.y + NODE_H / 2;
                  const mid = Math.max(36, Math.abs(x2 - x1) / 2);
                  const isSelected = selectedEdge?.from === edge.from && selectedEdge?.to === edge.to;
                  const isHover = hoverEdge?.from === edge.from && hoverEdge?.to === edge.to;
                  const flowing = runActive && runStepByKey.get(edge.to)?.status === "running";
                  const d = `M ${x1} ${y1} C ${x1 + mid} ${y1}, ${x2 - mid} ${y2}, ${x2} ${y2}`;
                  return (
                    <g key={`${edge.from}-${edge.to}`}>
                      <path d={d} fill="none" stroke="transparent" strokeWidth="16"
                        className="cursor-pointer" data-edge-from={edge.from} data-edge-to={edge.to}
                        onMouseEnter={() => setHoverEdge(edge)}
                        onMouseLeave={() => setHoverEdge(null)}
                        onClick={(e) => { e.stopPropagation(); setSelectedEdge(isSelected ? null : edge); }}>
                        <title>{`Dependensi ${edge.from} → ${edge.to} (klik untuk memilih, Delete untuk menghapus)`}</title>
                      </path>
                      <path
                        d={d}
                        fill="none"
                        stroke={isSelected || isHover ? "#D97706" : "#078443"}
                        strokeWidth={isSelected || isHover ? 3 : 2}
                        markerEnd={`url(#${isSelected || isHover ? "muse-arrow-warn" : "muse-arrow"})`}
                        className={flowing ? "muse-flow-line" : undefined}
                        pointerEvents="none"
                      />
                    </g>
                  );
                })}
                {connectFrom && (() => {
                  const from = layout.pos.get(connectFrom.from);
                  if (!from) return null;
                  const x1 = from.x + NODE_W;
                  const y1 = from.y + NODE_H / 2;
                  const mid = Math.max(36, Math.abs(connectFrom.x - x1) / 2);
                  return (
                    <path
                      d={`M ${x1} ${y1} C ${x1 + mid} ${y1}, ${connectFrom.x - mid} ${connectFrom.y}, ${connectFrom.x} ${connectFrom.y}`}
                      fill="none" stroke="#D97706" strokeWidth="2" strokeDasharray="6 4" pointerEvents="none"
                    />
                  );
                })()}
              </svg>
              {selectedEdge && selectedEdge.from !== "__trigger" && (() => {
                const from = layout.pos.get(selectedEdge.from);
                const to = layout.pos.get(selectedEdge.to);
                if (!from || !to) return null;
                return (
                  <button type="button" data-testid="delete-edge"
                    aria-label={`Hapus sambungan ${selectedEdge.from} ke ${selectedEdge.to}`}
                    title="Hapus sambungan"
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={() => deleteEdge(selectedEdge.from, selectedEdge.to)}
                    className="absolute z-20 flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full border border-warning bg-surface text-warning shadow-card after:absolute after:-inset-2.5 after:content-[''] hover:bg-warning hover:text-white"
                    style={{ left: (from.x + NODE_W + to.x) / 2, top: (from.y + to.y + NODE_H) / 2 }}>
                    <X className="h-3.5 w-3.5" />
                  </button>
                );
              })()}
              {marquee && (
                <div
                  data-testid="selection-marquee"
                  className="pointer-events-none absolute z-10 rounded border border-brand-700 bg-brand-700/10"
                  style={{
                    left: Math.min(marquee.x1, marquee.x2),
                    top: Math.min(marquee.y1, marquee.y2),
                    width: Math.abs(marquee.x2 - marquee.x1),
                    height: Math.abs(marquee.y2 - marquee.y1),
                  }}
                />
              )}

              {notes.map((note) => {
                const color = NOTE_COLORS[note.color] ?? NOTE_COLORS.kuning;
                const isSelected = selectedNoteId === note.id;
                return (
                  <div
                    key={note.id}
                    data-testid={`sticky-note-${note.id}`}
                    data-note-color={note.color}
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={() => setSelectedNoteId(note.id)}
                    className={`absolute flex flex-col overflow-hidden rounded-xl border-2 shadow-card ${isSelected ? "ring-2 ring-brand-700/40" : ""}`}
                    style={{
                      left: note.pos_x, top: note.pos_y,
                      width: note.width, height: note.height,
                      backgroundColor: color.bg, borderColor: color.border,
                      // Selected note comes to the front so its drag and
                      // resize handles stay reachable over nodes.
                      zIndex: isSelected ? 20 : 0,
                    }}
                  >
                    <div
                      data-note-drag
                      title="Seret untuk memindahkan catatan"
                      onPointerDown={(e) => onNotePointerDown(e, note, "move")}
                      className="flex h-9 shrink-0 cursor-grab touch-none items-center justify-between px-2.5 active:cursor-grabbing md:h-7"
                      style={{ backgroundColor: `${color.border}33` }}
                    >
                      <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase tracking-wide text-text/70">
                        <StickyNote className="h-3 w-3" /> Catatan
                      </span>
                      {isSelected && (
                        <span className="flex items-center gap-1" onPointerDown={(e) => e.stopPropagation()}>
                          {Object.entries(NOTE_COLORS).map(([key, c]) => (
                            <button key={key} type="button" title={`Warna ${c.label}`}
                              aria-label={`Warna catatan ${c.label}`}
                              data-note-color-option={key}
                              onClick={() => { pushHistory(true); updateNote(note, { color: key }, true); }}
                              className={`relative h-4 w-4 cursor-pointer rounded-full border-2 after:absolute after:-inset-2 after:content-[''] ${note.color === key ? "border-text" : "border-white/70"}`}
                              style={{ backgroundColor: c.bg }}
                            />
                          ))}
                          <button type="button" title="Hapus catatan" aria-label="Hapus catatan"
                            data-note-delete
                            onClick={() => {
                              pushHistory();
                              const next = notesRef.current.filter((n) => n.id !== note.id);
                              setNotesSync(next);
                              setSelectedNoteId(null);
                              void persistNotes(next);
                              setNotice("Catatan tempel dihapus (Ctrl+Z untuk membatalkan).");
                            }}
                            className="relative ml-1 flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-text/60 after:absolute after:-inset-2 after:content-[''] hover:bg-danger hover:text-white">
                            <X className="h-3.5 w-3.5" />
                          </button>
                        </span>
                      )}
                    </div>
                    <textarea
                      aria-label="Isi catatan tempel"
                      data-note-text
                      value={note.text}
                      onFocus={() => { setSelectedNoteId(note.id); pushHistory(true); }}
                      onChange={(e) => updateNote(note, { text: e.target.value })}
                      onBlur={() => void persistNotes(notesRef.current)}
                      onPointerDown={(e) => e.stopPropagation()}
                      placeholder="Tulis catatan…"
                      className="min-h-0 w-full flex-1 resize-none bg-transparent px-3 py-2 text-[13px] leading-relaxed text-text focus:outline-none"
                    />
                    <span
                      data-note-resize
                      title="Seret untuk mengubah ukuran catatan"
                      onPointerDown={(e) => onNotePointerDown(e, note, "resize")}
                      className="absolute bottom-0 right-0 h-8 w-8 cursor-nwse-resize touch-none md:h-5 md:w-5"
                      style={{
                        background: `linear-gradient(135deg, transparent 55%, ${color.border} 55%, ${color.border} 65%, transparent 65%, transparent 78%, ${color.border} 78%)`,
                      }}
                    />
                  </div>
                );
              })}

              <CanvasNode
                nodeKey="__trigger"
                x={layout.pos.get("__trigger")?.x ?? PAD}
                y={layout.pos.get("__trigger")?.y ?? PAD}
                selected={selectedKeys.includes("__trigger")}
                onClick={() => { setSelectedKeys(["__trigger"]); revealInspector(); }}
                onAdd={() => setPicker({ fromKey: "__trigger" })}
                icon={<Zap className="h-4 w-4" />}
                title={wf.trigger.type === "manual" ? "Manual Trigger" : triggerLabel(wf)}
                subtitle={`Trigger · ${wf.status === "published" ? "aktif" : "draft"}`}
                runStatus={latestRun ? latestRun.status : undefined}
              />
              {drafts.map((draft, i) => {
                const pos = layout.pos.get(draft.step_key) ?? { x: PAD, y: PAD };
                const Icon = kindIcon(draft.kind);
                const runStep = runStepByKey.get(draft.step_key);
                const subtitle = draft.kind === "approval"
                  ? "Human Approval · pause"
                  : draft.kind === "mcp"
                    ? `MCP · ${configStr(draft, "tool_name") || "tool belum dipilih"}`
                    : draft.kind === "adapter"
                      ? `Adapter ${configStr(draft, "platform")} · ${configStr(draft, "tool_name") || "tool belum dipilih"}`
                      : draft.kind === "condition"
                        ? `Kondisi ${configStr(draft, "operator")} "${configStr(draft, "value")}"${configStr(draft, "loop_target") ? " · QA loop" : ""}`
                        : `${draft.agent_name || "Agent belum dipilih"}${draft.output_artifact ? ` · ${draft.output_artifact}` : ""}`;
                return (
                  <CanvasNode
                    key={draft.step_key}
                    nodeKey={draft.step_key}
                    x={pos.x}
                    y={pos.y}
                    selected={selectedKeys.includes(draft.step_key)}
                    onClick={() => { setTab("params"); setSelectedNoteId(null); revealInspector(); }}
                    onPointerDown={(e) => onNodePointerDown(e, draft)}
                    onPortPointerDown={(e) => onPortPointerDown(e, draft.step_key)}
                    onAdd={() => setPicker({ fromKey: draft.step_key })}
                    onDelete={() => {
                      pushHistory();
                      setDrafts(drafts
                        .filter((d) => d.step_key !== draft.step_key)
                        .map((d) => ({ ...d, depends_on: d.depends_on.filter((dep) => dep !== draft.step_key) })));
                      setSelectedKeys(["__trigger"]);
                      setDirty(true);
                      setValidated(null);
                    }}
                    icon={<Icon className="h-4 w-4" />}
                    warning={draft.kind === "approval" || draft.kind === "condition"}
                    title={`${String(i + 1).padStart(2, "0")}. ${draft.name}`}
                    subtitle={subtitle}
                    runStatus={runStep?.status}
                    runDurationMs={runStep?.duration_ms}
                    branchResult={draft.kind === "condition" ? runStep?.branch_result : undefined}
                    pinned={pinnedKeys.has(draft.step_key)}
                    dataSource={runStep?.data_source}
                    onRunFrom={() => void doPartialRun(draft.step_key)}
                  />
                );
              })}
            </div>

            {drafts.length === 0 && (
              <div className="absolute inset-0 flex items-center justify-center p-6" data-testid="canvas-empty-state">
                <div className="max-w-sm rounded-2xl border border-dashed border-brand-700/40 bg-surface/95 p-6 text-center shadow-card">
                  <span className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-brand-100 text-brand-800">
                    <Zap className="h-6 w-6" />
                  </span>
                  <h3 className="mt-3 text-[16px] font-bold text-text">Mulai workflow-mu</h3>
                  <p className="mt-1 text-[13px] leading-relaxed text-text-muted">
                    Trigger sudah siap di canvas. Tambahkan node pertama —
                    agent, MCP tool, atau approval — lalu sambungkan alurnya
                    seperti di n8n.
                  </p>
                  <Button className="mt-4 h-10" onClick={() => setPicker({ fromKey: "__trigger" })}>
                    <Plus className="h-4 w-4" /> Tambah Node Pertama
                  </Button>
                </div>
              </div>
            )}

            {/* Minimap (mati default di mobile, toggle di toolbar) */}
            {minimapOn && (
            <Minimap
              layout={layout}
              notes={notes}
              drafts={drafts}
              selectedKeys={selectedKeys}
              view={view}
              canvasRef={canvasRef}
              onPan={(x, y) => setView((v) => ({ ...v, x, y }))}
            />
            )}

            {/* Node picker */}
            {picker && (
              <div className="absolute inset-0 z-30 flex items-start justify-center overflow-y-auto bg-text/20 p-3 sm:p-6" data-testid="node-picker"
                onPointerDown={(e) => { if (e.target === e.currentTarget) setPicker(null); }}>
                <div className="w-full max-w-md overflow-hidden rounded-2xl border border-border bg-surface shadow-popover">
                  <div className="flex items-center gap-2 border-b border-border px-4 py-3">
                    <Search className="h-4 w-4 shrink-0 text-text-muted" />
                    <input
                      autoFocus
                      data-testid="node-picker-search"
                      value={pickerQuery}
                      onChange={(e) => setPickerQuery(e.target.value)}
                      placeholder="Cari node… (agent, webhook, approval)"
                      className="h-8 w-full bg-transparent text-[14px] text-text focus:outline-none"
                    />
                    <button type="button" aria-label="Tutup node picker" onClick={() => setPicker(null)}
                      className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-auto md:w-auto md:p-1">
                      <X className="h-4 w-4" />
                    </button>
                  </div>
                  <div className="max-h-[min(380px,52dvh)] overflow-y-auto p-2">
                    {pickerGroups.length === 0 && (
                      <p className="px-3 py-6 text-center text-[13px] text-text-muted">
                        Tidak ada node cocok dengan "{pickerQuery}".
                      </p>
                    )}
                    {pickerGroups.map((group) => (
                      <div key={group.category} className="mb-1">
                        <p className="px-3 pb-1 pt-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">{group.category}</p>
                        {group.items.map((item) => (
                          <button key={item.kind} type="button" data-picker-kind={item.kind}
                            onClick={() => pickNode(item.kind)}
                            className="flex min-h-[52px] w-full cursor-pointer items-center gap-3 rounded-xl px-3 py-2.5 text-left hover:bg-brand-50">
                            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-brand-100 text-brand-800">
                              <item.icon className="h-4 w-4" />
                            </span>
                            <span className="min-w-0">
                              <span className="block text-[13px] font-semibold text-text">{item.label}</span>
                              <span className="block truncate text-[11px] text-text-muted">{item.desc}</span>
                            </span>
                          </button>
                        ))}
                      </div>
                    ))}
                  </div>
                </div>
              </div>
            )}
          </div>
          <div className="flex flex-wrap items-center justify-center gap-2 border-t border-border px-4 py-3">
            <div className="flex items-center gap-1 rounded-full border border-border bg-surface px-2 py-1">
              <button type="button" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={undoStack.length === 0} onClick={undo}
                className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-35 md:h-auto md:w-auto md:p-1.5">
                <Undo2 className="h-3.5 w-3.5" />
              </button>
              <button type="button" aria-label="Redo" title="Redo (Ctrl+Shift+Z)" disabled={redoStack.length === 0} onClick={redo}
                className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-35 md:h-auto md:w-auto md:p-1.5">
                <Redo2 className="h-3.5 w-3.5" />
              </button>
              <span className="mx-1 h-4 w-px bg-border" />
              <button type="button" aria-label="Perkecil canvas" onClick={() => setView((v) => ({ ...v, zoom: Math.max(0.25, +(v.zoom - 0.1).toFixed(2)) }))}
                className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-auto md:w-auto md:p-1">
                <Minus className="h-3.5 w-3.5" />
              </button>
              <span className="w-12 text-center text-[12px] font-semibold text-text">{Math.round(view.zoom * 100)}%</span>
              <button type="button" aria-label="Perbesar canvas" onClick={() => setView((v) => ({ ...v, zoom: Math.min(2, +(v.zoom + 0.1).toFixed(2)) }))}
                className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-auto md:w-auto md:p-1">
                <Plus className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => setView((v) => ({ ...v, zoom: 1 }))}
                className="flex min-h-[44px] cursor-pointer items-center rounded-full px-2.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-1">
                Reset 100%
              </button>
              <button type="button" aria-label="Fit view" title="Fit view" data-testid="fit-view" onClick={fitView}
                className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-auto md:w-auto md:p-1.5">
                <Maximize className="h-3.5 w-3.5" />
              </button>
            </div>
            <button type="button" onClick={() => setPicker({ fromKey: selectedKey })}
              className="flex h-11 cursor-pointer items-center gap-1.5 rounded-full border border-border bg-surface px-4 text-[13px] font-semibold text-text hover:border-brand-700/50 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-10">
              <Plus className="h-3.5 w-3.5" /> Tambah Node
            </button>
            <button type="button" aria-pressed={minimapOn} onClick={() => setMinimapOn((v) => !v)}
              className={`flex h-11 cursor-pointer items-center gap-1.5 rounded-full border px-4 text-[13px] font-semibold focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-10 ${minimapOn ? "border-brand-700/50 bg-brand-50 text-brand-800" : "border-border bg-surface text-text hover:bg-surface-muted"}`}>
              Minimap
            </button>
            <button type="button" data-testid="add-sticky-note" onClick={() => addNote()}
              className="flex h-11 cursor-pointer items-center gap-1.5 rounded-full border border-border bg-surface px-4 text-[13px] font-semibold text-text hover:border-warning/60 hover:bg-warning/10 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-10">
              <StickyNote className="h-3.5 w-3.5" /> Catatan
            </button>
            <Button loading={busy === "execute"} onClick={() => void doExecute()} className="h-11 text-[13px] md:h-10">
              <Play className="h-3.5 w-3.5" /> Execute Workflow
            </Button>
          </div>
        </Card>

        {/* Inspector */}
        <Card className="order-2 scroll-mt-20 p-4 xl:order-none"><div ref={inspectorRef} className="scroll-mt-20" />
          <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Node Inspector</p>
          {selectedNote ? (
            <div className="mt-2" data-testid="note-inspector">
              <h2 className="inline-flex items-center gap-1.5 text-[16px] font-bold text-text">
                <StickyNote className="h-4 w-4 text-warning" /> Catatan Tempel
              </h2>
              <p className="mt-1 text-[12px] leading-relaxed text-text-muted">
                Teks diedit langsung di canvas. Catatan tersimpan otomatis ke
                backend per workflow dan ikut undo/redo (Ctrl+Z).
              </p>
              <p className="mb-1.5 mt-3 text-[12px] font-semibold text-text-muted">Warna</p>
              <div className="flex gap-2">
                {Object.entries(NOTE_COLORS).map(([key, c]) => (
                  <button key={key} type="button" title={c.label} aria-label={`Warna ${c.label}`}
                    data-note-inspector-color={key}
                    onClick={() => { pushHistory(true); updateNote(selectedNote, { color: key }, true); }}
                    className={`h-11 w-11 cursor-pointer rounded-full border-2 md:h-7 md:w-7 ${selectedNote.color === key ? "border-text" : "border-border"}`}
                    style={{ backgroundColor: c.bg }}
                  />
                ))}
              </div>
              <p className="mt-3 text-[12px] text-text-muted">
                Ukuran {Math.round(selectedNote.width)}×{Math.round(selectedNote.height)} ·
                posisi {Math.round(selectedNote.pos_x)}, {Math.round(selectedNote.pos_y)}
              </p>
              <Button variant="secondary" className="mt-3 min-h-[44px] text-[12px] md:min-h-0 md:h-9" onClick={deleteSelected}>
                <Trash2 className="h-3.5 w-3.5" /> Hapus Catatan
              </Button>
            </div>
          ) : selectedKeys.length > 1 ? (
            <div className="mt-2">
              <h2 className="text-[16px] font-bold text-text">{selectedKeys.length} node terpilih</h2>
              <p className="mt-1 text-[12px] leading-relaxed text-text-muted">
                Seret salah satu node untuk memindahkan semuanya bersama.
                Ctrl+D menduplikat, Delete menghapus.
              </p>
              <div className="mt-3 flex gap-2">
                <Button variant="secondary" className="min-h-[44px] text-[12px] md:min-h-0 md:h-9" onClick={duplicateSelected}>
                  <Copy className="h-3.5 w-3.5" /> Duplikat
                </Button>
                <Button variant="secondary" className="min-h-[44px] text-[12px] md:min-h-0 md:h-9" onClick={deleteSelected}>
                  <Trash2 className="h-3.5 w-3.5" /> Hapus
                </Button>
              </div>
            </div>
          ) : selectedKey === "__trigger" || !selected ? (
            <>
              <h2 className="mb-3 mt-1 text-[16px] font-bold text-text">Start Trigger</h2>
              <TriggerEditor
                workflow={wf}
                onSaved={(saved) => {
                  setWf(saved);
                  setNotice("Trigger workflow disimpan.");
                }}
              />
              {latestRun && (
                <div className="mt-4 rounded-lg bg-surface-muted/60 p-3" data-testid="trigger-data-panel">
                  <p className="text-[12px] font-semibold text-text">Input run terakhir</p>
                  <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed text-text-muted">
                    {JSON.stringify(latestRun.input ?? {}, null, 2)}
                  </pre>
                </div>
              )}
            </>
          ) : (
            <>
              <div className="mb-3 mt-1 flex items-start justify-between gap-2">
                <h2 className="min-w-0 truncate text-[16px] font-bold text-text">{selected.name}</h2>
                <span className="shrink-0 rounded-full bg-surface-muted px-2 py-0.5 font-mono text-[11px] text-text-muted">
                  {selected.step_key}
                </span>
              </div>
              <div className="mb-4 grid grid-cols-4 rounded-full bg-surface-muted p-1" role="tablist" aria-label="Tab inspector">
                {([
                  ["params", "Params"],
                  ["datamap", "Data Map"],
                  ["data", "Data"],
                  ["error", "Error"],
                ] as [InspectorTab, string][]).map(([value, label]) => (
                  <button key={value} type="button" role="tab" aria-selected={tab === value}
                    data-inspector-tab={value}
                    onClick={() => setTab(value)}
                    className={`min-h-[44px] cursor-pointer rounded-full py-2.5 text-[12px] font-semibold transition-colors md:min-h-0 md:py-1.5 ${tab === value ? "bg-surface text-text shadow-card" : "text-text-muted hover:text-text"}`}>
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
                  <StepPropertiesFields draft={selected} agents={agents} allDrafts={drafts} onChange={updateDraft} idPrefix="builder" expressionContext={expressionContext} />
                  {(selected.kind === "agent" || selected.kind === "approval") && (
                    <div>
                      <label htmlFor="builder-step-prompt" className="mb-0.5 block text-[12px] font-semibold text-text-muted">
                        Instruksi Tugas Node <span className="font-mono font-normal">{"{{input}}"}</span>
                      </label>
                      <ExpressionEditor
                        id="builder-step-prompt"
                        value={selected.prompt_template}
                        rows={6}
                        context={expressionContext}
                        placeholder="Instruksi tugas node. Ketik {{ untuk variabel…"
                        onChange={(text) => updateDraft({ ...selected, prompt_template: text })}
                      />
                      <p className="mt-1 text-[11px] leading-snug text-text-muted">
                        Ketik <span className="font-mono">{"{{"}</span> untuk autocomplete variabel
                        (input, hasil node lain, field JSON dari data pin/run terakhir).
                        Sintaks divalidasi sebelum simpan.
                      </p>
                    </div>
                  )}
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
                      Nama artefak output node; hasil teks/JSON step tampil di tab Data dan execution detail.
                    </p>
                  </div>
                </div>
              )}

              {tab === "data" && (
                <div className="space-y-3" data-testid="node-data-panel">
                  <div className="rounded-lg border border-[#7C3AED]/30 bg-[#7C3AED]/5 p-3" data-testid="pin-panel">
                    <p className="inline-flex items-center gap-1.5 text-[12px] font-bold text-text">
                      <Pin className="h-3.5 w-3.5 text-[#7C3AED]" /> Pin Data Node
                      {selectedPin && (
                        <span data-testid="pin-active-badge" className="rounded-full bg-[#7C3AED] px-2 py-0.5 text-[10px] font-bold text-white">
                          ter-pin · {selectedPin.source === "last_run" ? "run terakhir" : "manual"}
                        </span>
                      )}
                    </p>
                    <p className="mt-1 text-[11px] leading-snug text-text-muted">
                      Pin hanya berlaku untuk run manual, Test Run, dan partial
                      execution: node memakai data ini tanpa dieksekusi
                      (tercatat sebagai data pin di run). Run dari trigger
                      produksi (webhook, schedule, GitHub) mengabaikan pin —
                      node dieksekusi sungguhan, termasuk approval gate dan
                      node MCP, dan pin yang diabaikan dicatat di input run
                      sebagai pinned_steps_ignored.
                    </p>
                    <label htmlFor="builder-pin-data" className="mb-0.5 mt-2 block text-[12px] font-semibold text-text-muted">
                      Data Pin (JSON)
                    </label>
                    <textarea id="builder-pin-data" data-testid="pin-data-input" value={pinText} rows={5}
                      spellCheck={false}
                      onChange={(e) => setPinText(e.target.value)}
                      className="w-full rounded-md border border-border bg-surface px-3 py-2.5 font-mono text-[12px] leading-relaxed text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    <div className="mt-2 flex flex-wrap gap-2">
                      <Button variant="secondary" className="min-h-[44px] text-[12px] md:min-h-0 md:h-9" loading={busy === "pin-last"}
                        testId="pin-from-last-run"
                        onClick={() => void pinAction("pin-last",
                          async () => {
                            const savedWf = await ensureSaved();
                            return api.post<Workflow>(`/workflows/${savedWf.id}/pins/${selected.step_key}/from-last-run`, {});
                          },
                          `Output run terakhir node "${selected.name}" di-pin.`)}>
                        <Pin className="h-3.5 w-3.5" /> Pin Output Run Terakhir
                      </Button>
                      <Button variant="secondary" className="min-h-[44px] text-[12px] md:min-h-0 md:h-9" loading={busy === "pin-manual"}
                        testId="pin-manual"
                        onClick={() => void pinAction("pin-manual",
                          async () => {
                            let data: unknown;
                            try {
                              data = JSON.parse(pinText) as unknown;
                            } catch {
                              throw new Error("Data pin belum JSON valid. Perbaiki dulu, mis. {\"judul\": \"contoh\"} atau \"teks hasil\".");
                            }
                            const savedWf = await ensureSaved();
                            return api.put<Workflow>(`/workflows/${savedWf.id}/pins/${selected.step_key}`, { data });
                          },
                          `Data manual node "${selected.name}" di-pin.`)}>
                        Simpan Pin Manual
                      </Button>
                      {selectedPin && (
                        <Button variant="secondary" className="min-h-[44px] text-[12px] md:min-h-0 md:h-9" loading={busy === "unpin"}
                          testId="unpin"
                          onClick={() => void pinAction("unpin",
                            () => api.del<Workflow>(`/workflows/${wf.id}/pins/${selected.step_key}`),
                            `Pin node "${selected.name}" dilepas; node akan dieksekusi lagi.`)}>
                          <PinOff className="h-3.5 w-3.5" /> Unpin
                        </Button>
                      )}
                    </div>
                  </div>
                  {!latestRun || !selectedRunStep ? (
                    <p className="rounded-lg bg-surface-muted/60 p-3 text-[12px] leading-relaxed text-text-muted">
                      Belum ada data eksekusi untuk node ini. Jalankan Test Run
                      atau Execute, lalu klik node untuk melihat input/output
                      run nyata terakhir di sini.
                    </p>
                  ) : (
                    <>
                      <div className="flex flex-wrap items-center gap-2 text-[11px]">
                        <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-semibold ${selectedRunStep.status === "succeeded" ? "bg-brand-100 text-brand-800" : selectedRunStep.status === "failed" ? "bg-danger/10 text-danger" : "bg-warning/15 text-warning"}`}>
                          {selectedRunStep.status === "running" && <Loader2 className="h-3 w-3 animate-spin" />}
                          {selectedRunStep.status}
                        </span>
                        <span className="rounded-full bg-surface-muted px-2 py-0.5 font-semibold text-text">
                          {fmtStepDuration(selectedRunStep.duration_ms)}
                        </span>
                        {selectedRunStep.data_source && (
                          <span data-testid="run-step-data-source" className="inline-flex items-center gap-1 rounded-full bg-[#7C3AED] px-2 py-0.5 font-semibold text-white">
                            <Pin className="h-3 w-3" />
                            {selectedRunStep.data_source === "pinned" ? "memakai data pin" : "hasil run sebelumnya"}
                          </span>
                        )}
                        {selectedRunStep.tokens !== undefined && (
                          <span className="rounded-full bg-surface-muted px-2 py-0.5 font-semibold text-text">
                            {selectedRunStep.tokens} token
                          </span>
                        )}
                        <Link to={`/workflows/${wf.id}/runs/${latestRun.id}`}
                          className="font-semibold text-brand-700 hover:underline">
                          Buka execution detail
                        </Link>
                      </div>
                      <div>
                        <p className="mb-1 text-[12px] font-semibold text-text-muted">Input</p>
                        <pre className="max-h-44 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-surface-muted/60 p-3 font-mono text-[11px] leading-relaxed text-text">
                          {JSON.stringify({
                            run_input: latestRun.input ?? {},
                            prompt_template: selectedRunStep.prompt_template,
                            depends_on: selectedRunStep.depends_on,
                            upstream_results: Object.fromEntries(
                              selectedRunStep.depends_on.map((dep) => [
                                dep,
                                runStepByKey.get(dep)?.result_summary ?? null,
                              ]),
                            ),
                          }, null, 2)}
                        </pre>
                      </div>
                      <div>
                        <p className="mb-1 text-[12px] font-semibold text-text-muted">Output</p>
                        <pre className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-surface-muted/60 p-3 font-mono text-[11px] leading-relaxed text-text">
                          {JSON.stringify({
                            status: selectedRunStep.status,
                            result: selectedRunStep.result_summary ?? null,
                            error_code: selectedRunStep.error_code ?? null,
                            branch_result: selectedRunStep.branch_result ?? null,
                            attempt: selectedRunStep.attempt,
                            tool_calls: (selectedRunStep.tool_calls ?? []).map((tc) => ({
                              tool: tc.tool_name, status: tc.status,
                              duration_ms: tc.duration_ms ?? null,
                            })),
                          }, null, 2)}
                        </pre>
                      </div>
                    </>
                  )}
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
                      <option value="escalate">Eskalasi — jalankan node penolong</option>
                    </select>
                  </div>
                  {selected.on_error === "escalate" && (
                    <div>
                      <label htmlFor="builder-escalate-to" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Node Eskalasi</label>
                      <select id="builder-escalate-to" value={selected.escalate_to}
                        onChange={(e) => updateDraft({ ...selected, escalate_to: e.target.value })}
                        className="h-10 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                        <option value="">— pilih node penolong</option>
                        {drafts.filter((d) => d.step_key !== selected.step_key).map((d) => (
                          <option key={d.step_key} value={d.step_key}>{d.name} ({d.step_key})</option>
                        ))}
                      </select>
                    </div>
                  )}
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
                  <div>
                    <label htmlFor="builder-error-backoff" className="mb-0.5 block text-[12px] font-semibold text-text-muted">Retry Backoff Dasar (detik)</label>
                    <input id="builder-error-backoff" type="number" min={0} max={3600} value={selected.retry_backoff_seconds}
                      onChange={(e) => updateDraft({ ...selected, retry_backoff_seconds: Number(e.target.value) })}
                      className="h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    <p className="mt-0.5 text-[10px] text-text-muted">Jeda antar attempt berlipat dua (maks 1 jam), terjadwal di engine dan tercatat di run step.</p>
                  </div>
                  <p className="rounded-lg bg-surface-muted/60 p-3 text-[12px] leading-snug text-text-muted">
                    Kegagalan tercatat di Logs &amp; Audit dan notifikasi
                    workspace. Eskalasi menjalankan node penolong setelah
                    retry habis; node penolong dilewati bila node ini sukses.
                  </p>
                </div>
              )}

              <Button variant="secondary" loading={busy === "partial"} testId="partial-run-node"
                className="mt-4 h-11 w-full border-brand-700/40 text-brand-800"
                onClick={() => void doPartialRun(selected.step_key)}>
                <Play className="h-4 w-4" /> Jalankan dari Sini
              </Button>
              <p className="mt-1 text-center text-[11px] leading-snug text-text-muted">
                Partial execution: hanya node ini + downstream yang jalan;
                upstream memakai data pin atau hasil run terakhir.
              </p>
              <Button loading={busy === "save"} className="mt-2 h-11 w-full"
                onClick={() => void runAction("save", async () => {
                  setNotice("Konfigurasi node disimpan.");
                })}>
                Simpan Konfigurasi Node
              </Button>
              <div className="mt-2 flex gap-2">
                <button type="button" onClick={duplicateSelected}
                  className="flex flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md px-3 py-2 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text">
                  <Copy className="h-3.5 w-3.5" /> Duplikat Node
                </button>
                <button type="button" onClick={deleteSelected}
                  className="flex flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md px-3 py-2 text-[12px] font-semibold text-danger hover:bg-danger/5">
                  <Trash2 className="h-3.5 w-3.5" /> Hapus Node Ini
                </button>
              </div>
            </>
          )}
        </Card>
      </div>
    </div>
  );
}

function RunStatusBadge({ status, durationMs, dataSource }: { status?: string; durationMs?: number; dataSource?: string }) {
  if (dataSource === "pinned" || dataSource === "reused") {
    return (
      <span data-node-data-source={dataSource} className="absolute -top-2.5 right-3 inline-flex items-center gap-1 rounded-full bg-[#7C3AED] px-1.5 py-0.5 text-[10px] font-bold text-white shadow-card">
        <Pin className="h-3 w-3" /> {dataSource === "pinned" ? "data pin" : "run sebelumnya"}
      </span>
    );
  }
  if (!status) return null;
  if (status === "succeeded") {
    return (
      <span data-node-run-status="succeeded" className="absolute -top-2.5 right-3 inline-flex items-center gap-1 rounded-full bg-brand-700 px-1.5 py-0.5 text-[10px] font-bold text-white shadow-card">
        <Check className="h-3 w-3" /> {fmtStepDuration(durationMs)}
      </span>
    );
  }
  if (status === "failed" || status === "cancelled") {
    return (
      <span data-node-run-status={status} className="absolute -top-2.5 right-3 inline-flex items-center gap-1 rounded-full bg-danger px-1.5 py-0.5 text-[10px] font-bold text-white shadow-card">
        <XCircle className="h-3 w-3" /> {status}
      </span>
    );
  }
  if (status === "running" || status === "queued") {
    return (
      <span data-node-run-status={status} className="absolute -top-2.5 right-3 inline-flex items-center gap-1 rounded-full bg-warning px-1.5 py-0.5 text-[10px] font-bold text-white shadow-card">
        <Loader2 className="h-3 w-3 animate-spin" /> {status}
      </span>
    );
  }
  return (
    <span data-node-run-status={status} className="absolute -top-2.5 right-3 inline-flex items-center gap-1 rounded-full bg-surface-muted px-1.5 py-0.5 text-[10px] font-bold text-text-muted shadow-card">
      {status}
    </span>
  );
}

function CanvasNode({
  nodeKey, x, y, selected, onClick, onPointerDown, onPortPointerDown, onAdd, onDelete,
  icon, title, subtitle, warning, runStatus, runDurationMs, branchResult,
  pinned, dataSource, onRunFrom,
}: {
  nodeKey: string;
  x: number;
  y: number;
  selected: boolean;
  onClick: () => void;
  onPointerDown?: (e: React.PointerEvent) => void;
  onPortPointerDown?: (e: React.PointerEvent) => void;
  onAdd?: () => void;
  onDelete?: () => void;
  icon: React.ReactNode;
  title: string;
  subtitle: string;
  warning?: boolean;
  runStatus?: string;
  runDurationMs?: number;
  branchResult?: boolean;
  pinned?: boolean;
  dataSource?: string;
  onRunFrom?: () => void;
}) {
  const isTrigger = nodeKey === "__trigger";
  return (
    <div
      role="button"
      tabIndex={0}
      data-node-key={nodeKey}
      data-testid={`canvas-node-${nodeKey}`}
      onClick={onClick}
      onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") onClick(); }}
      onPointerDown={onPointerDown ?? ((e) => e.stopPropagation())}
      className={`group absolute flex cursor-grab touch-none select-none items-center gap-2.5 rounded-xl border bg-surface px-3.5 text-left shadow-card transition-shadow active:cursor-grabbing ${
        selected
          ? "border-brand-700 bg-brand-50 ring-2 ring-brand-700/30"
          : "border-border hover:border-brand-700/50 hover:shadow-popover"
      } ${runStatus === "running" ? "ring-2 ring-warning/50" : ""}`}
      style={{ left: x, top: y, width: NODE_W, height: NODE_H }}
    >
      <RunStatusBadge status={runStatus} durationMs={runDurationMs} dataSource={dataSource} />
      {pinned && (
        <span data-node-pinned title="Output node ini di-pin: run memakai data pin tanpa mengeksekusi node"
          className="absolute -left-2 -top-2 z-10 flex h-5 w-5 items-center justify-center rounded-full bg-[#7C3AED] text-white shadow-card">
          <Pin className="h-3 w-3" />
        </span>
      )}
      {selected && onRunFrom && !isTrigger && (
        <button type="button" data-node-run-from data-testid={`node-run-from-${nodeKey}`}
          aria-label={`Jalankan dari node ${title}`}
          title="Jalankan dari sini (partial execution)"
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => { e.stopPropagation(); onRunFrom(); }}
          className="absolute -bottom-2.5 left-3 z-10 inline-flex cursor-pointer items-center gap-1 rounded-full bg-brand-700 px-2.5 py-1.5 text-[10px] font-bold text-white shadow-card after:absolute after:-inset-y-2 after:-inset-x-1 after:content-[''] hover:bg-brand-800">
          <Play className="h-3 w-3" /> Dari sini
        </button>
      )}
      {!isTrigger && (
        <span
          data-node-input-port
          title="Port input"
          className="absolute -left-[9px] top-1/2 h-[18px] w-[18px] -translate-y-1/2 rounded-full border-2 border-brand-700 bg-surface after:absolute after:-inset-3 after:content-['']"
        />
      )}
      <span className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-lg ${warning ? "bg-warning/15 text-warning" : "bg-brand-100 text-brand-800"}`}>
        {icon}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-semibold text-text">{title}</span>
        <span className="block truncate text-[11px] text-text-muted">{subtitle}</span>
        {branchResult !== undefined && (
          <span data-branch-result={String(branchResult)}
            className={`mt-0.5 inline-flex rounded-full px-1.5 py-px text-[10px] font-bold ${branchResult ? "bg-brand-100 text-brand-800" : "bg-warning/15 text-warning"}`}>
            cabang: {branchResult ? "benar ✓" : "salah ✗"}
          </span>
        )}
      </span>
      {selected && onDelete && !isTrigger && (
        <button type="button" data-node-delete aria-label={`Hapus node ${title}`} title="Hapus node (Delete)"
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => { e.stopPropagation(); onDelete(); }}
          className="absolute -right-2 -top-2 z-10 flex h-5 w-5 cursor-pointer items-center justify-center rounded-full border border-danger/40 bg-surface text-danger shadow-card after:absolute after:-inset-3 after:content-[''] hover:bg-danger hover:text-white">
          <X className="h-3 w-3" />
        </button>
      )}
      <span
        data-node-port
        data-testid={`node-port-${nodeKey}`}
        title="Seret ke node lain untuk menyambungkan dependensi"
        onPointerDown={onPortPointerDown ?? ((e) => e.stopPropagation())}
        className="absolute -right-[9px] top-1/2 h-[18px] w-[18px] -translate-y-1/2 cursor-crosshair rounded-full border-2 border-brand-700 bg-surface transition-colors after:absolute after:-inset-3 after:content-[''] hover:bg-brand-700"
      />
      {onAdd && (
        <button type="button" data-node-add data-testid={`node-add-${nodeKey}`}
          aria-label="Tambah node tersambung"
          title="Tambah node tersambung"
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => { e.stopPropagation(); onAdd(); }}
          className={`absolute -right-9 top-1/2 z-10 flex h-6 w-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full border border-brand-700/50 bg-surface text-brand-700 shadow-card transition-opacity after:absolute after:-inset-2.5 after:content-[''] hover:bg-brand-700 hover:text-white [@media(hover:none)]:opacity-100 ${selected ? "opacity-100" : "opacity-0 group-hover:opacity-100"}`}>
          <Plus className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}

function Minimap({
  layout, notes, drafts, selectedKeys, view, canvasRef, onPan,
}: {
  layout: { pos: Map<string, { x: number; y: number }>; bounds: { minX: number; minY: number; maxX: number; maxY: number } };
  notes: WorkflowStickyNote[];
  drafts: StepDraft[];
  selectedKeys: string[];
  view: Viewport;
  canvasRef: React.RefObject<HTMLDivElement | null>;
  onPan: (x: number, y: number) => void;
}) {
  const W = 168;
  const H = 104;
  const { bounds } = layout;
  const worldW = Math.max(1, bounds.maxX - bounds.minX);
  const worldH = Math.max(1, bounds.maxY - bounds.minY);
  const scale = Math.min(W / worldW, H / worldH);
  const toMini = (x: number, y: number) => ({
    x: (x - bounds.minX) * scale + (W - worldW * scale) / 2,
    y: (y - bounds.minY) * scale + (H - worldH * scale) / 2,
  });
  const canvasW = canvasRef.current?.clientWidth ?? 800;
  const canvasH = canvasRef.current?.clientHeight ?? 640;
  const vpTopLeft = toMini(-view.x / view.zoom, -view.y / view.zoom);
  const vpW = (canvasW / view.zoom) * scale;
  const vpH = (canvasH / view.zoom) * scale;

  function jump(e: React.PointerEvent) {
    e.stopPropagation();
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const move = (clientX: number, clientY: number) => {
      const mx = clientX - rect.left;
      const my = clientY - rect.top;
      const worldX = (mx - (W - worldW * scale) / 2) / scale + bounds.minX;
      const worldY = (my - (H - worldH * scale) / 2) / scale + bounds.minY;
      onPan(canvasW / 2 - worldX * view.zoom, canvasH / 2 - worldY * view.zoom);
    };
    move(e.clientX, e.clientY);
    const onMove = (ev: PointerEvent) => move(ev.clientX, ev.clientY);
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  return (
    <div
      data-testid="canvas-minimap"
      onPointerDown={jump}
      className="absolute bottom-3 right-3 z-20 cursor-pointer overflow-hidden rounded-lg border border-border bg-surface/90 shadow-card backdrop-blur"
      style={{ width: W, height: H }}
      title="Minimap — klik/seret untuk berpindah"
    >
      <svg width={W} height={H} aria-hidden="true">
        {notes.map((note) => {
          const m = toMini(note.pos_x, note.pos_y);
          return (
            <rect key={note.id} x={m.x} y={m.y}
              width={Math.max(5, note.width * scale)} height={Math.max(4, note.height * scale)}
              rx="2" fill={(NOTE_COLORS[note.color] ?? NOTE_COLORS.kuning).border} opacity="0.55" />
          );
        })}
        {[...layout.pos.entries()].map(([key, p]) => {
          const m = toMini(p.x, p.y);
          const isTrigger = key === "__trigger";
          return (
            <rect key={key} x={m.x} y={m.y}
              width={Math.max(6, NODE_W * scale)} height={Math.max(4, NODE_H * scale)}
              rx="2"
              fill={selectedKeys.includes(key) ? "#078443" : isTrigger ? "#D97706" : "#C8D5CD"}
              opacity={selectedKeys.includes(key) ? 0.95 : 0.8}
            />
          );
        })}
        <rect x={vpTopLeft.x} y={vpTopLeft.y} width={vpW} height={vpH}
          fill="rgba(7,132,67,0.08)" stroke="#078443" strokeWidth="1.5" rx="3" />
      </svg>
      <span className="sr-only">{drafts.length} node di minimap</span>
    </div>
  );
}
