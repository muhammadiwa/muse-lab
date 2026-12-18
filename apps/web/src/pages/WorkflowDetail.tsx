import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft, Play, RotateCcw, Send, Square } from "lucide-react";
import { api, type Workflow, type WorkflowRun, startWorkflowRun } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Modal, StatusPill } from "../components/ui";
import { WorkflowStatusPill, fmtRelative, triggerLabel } from "./workflowShared";

const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit",
  });
}

export function WorkflowDetail() {
  const { workflowId } = useParams();
  const { workspace } = useSession();
  const [wf, setWf] = useState<Workflow | null>(null);
  const [runs, setRuns] = useState<WorkflowRun[]>([]);
  const [selected, setSelected] = useState<WorkflowRun | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [runOpen, setRunOpen] = useState(false);
  const [runInput, setRunInput] = useState("");
  const [busy, setBusy] = useState(false);
  const selectedId = useRef<string | null>(null);

  const load = useCallback(async () => {
    if (!workspace || !workflowId) return;
    try {
      const [w, r] = await Promise.all([
        api.get<Workflow>(`/workflows/${workflowId}`),
        api.get<{ runs: WorkflowRun[] }>(`/workflows/${workflowId}/runs?per_page=20`),
      ]);
      setWf(w);
      setRuns(r.runs);
      setError("");
      const sel = selectedId.current
        ? r.runs.find((x) => x.id === selectedId.current) ?? r.runs[0] ?? null
        : r.runs[0] ?? null;
      setSelected(sel);
      selectedId.current = sel?.id ?? null;
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat workflow");
    } finally {
      setLoading(false);
    }
  }, [workspace, workflowId]);

  useEffect(() => { void load(); }, [load]);

  // Poll while any listed run is still active so step states move live.
  const hasActive = runs.some((r) => !TERMINAL.has(r.status));
  useEffect(() => {
    if (!hasActive) return;
    const t = setInterval(() => { void load(); }, 2500);
    return () => clearInterval(t);
  }, [hasActive, load]);

  async function act(fn: () => Promise<unknown>) {
    setBusy(true);
    setActionError("");
    try {
      await fn();
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Aksi gagal");
    } finally {
      setBusy(false);
    }
  }

  async function startRun(e: React.FormEvent) {
    e.preventDefault();
    if (!wf) return;
    await act(async () => {
      const run = await startWorkflowRun(wf.id, runInput.trim() ? { prompt: runInput.trim() } : {});
      selectedId.current = run.id;
      setRunOpen(false);
      setRunInput("");
    });
  }

  if (loading) return <Card className="py-12 text-center text-sm text-text-muted">Memuat workflow…</Card>;
  if (!wf) return <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error || "Workflow tidak ditemukan."}</Card>;

  return (
    <div>
      <Link to="/workflows" className="mb-3 inline-flex min-h-[44px] md:min-h-0 items-center gap-1.5 pr-2 text-[13px] font-semibold text-text-muted hover:text-brand-700">
        <ArrowLeft className="h-4 w-4" /> Semua Workflow
      </Link>
      <HeroBand
        title={wf.name}
        description={`${wf.description ?? `Slug ${wf.slug}`} · ${wf.steps.length} step · ${wf.run_count} run · Trigger ${triggerLabel(wf)} · v${wf.version}`}
        actions={
          <div className="flex items-center gap-2">
            <WorkflowStatusPill workflow={wf} />
            <Link to={`/workflows/${wf.id}/builder`}>
              <Button variant="secondary">Visual Builder</Button>
            </Link>
            {wf.status === "draft" && (
              <Button variant="secondary" loading={busy} onClick={() => void act(() => api.post(`/workflows/${wf.id}/publish`, {}))}>
                <Send className="h-4 w-4" /> Publish
              </Button>
            )}
            {wf.status === "published" && (
              <Button loading={busy} onClick={() => setRunOpen(true)}><Play className="h-4 w-4" /> Jalankan</Button>
            )}
          </div>
        }
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {actionError && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{actionError}</Card>}

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <h2 className="mb-3 text-[13px] font-bold uppercase tracking-wide text-text-muted">Definisi Step</h2>
          <ol className="space-y-2">
            {wf.steps.map((s) => (
              <li key={s.id} className="rounded-lg border border-border p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="flex h-6 w-6 items-center justify-center rounded-full bg-brand-100 text-[12px] font-bold text-brand-800">{s.position}</span>
                  <span className="text-sm font-semibold text-text">{s.name}</span>
                  <span className="font-mono text-[11px] text-text-muted">{s.step_key}</span>
                  <span className="break-all text-[12px] text-text-muted">· {s.agent_name ?? s.agent_id}</span>
                  {s.depends_on.length > 0 && (
                    <span className="text-[11px] text-text-muted">setelah {s.depends_on.join(", ")}</span>
                  )}
                  <span className="text-[11px] text-text-muted">
                    {s.kind === "approval" ? "approval gate" : `timeout ${s.timeout_seconds || "—"}s · retry ${s.max_retry} · on-error ${s.on_error}`}
                    {s.output_artifact ? ` · ${s.output_artifact}` : ""}
                    {s.account_label ? ` · akun ${s.account_label}` : ""}
                  </span>
                </div>
                <p className="mt-1.5 whitespace-pre-wrap break-words text-[13px] text-text-muted">{s.prompt_template}</p>
              </li>
            ))}
          </ol>
        </Card>

        <Card>
          <h2 className="mb-3 text-[13px] font-bold uppercase tracking-wide text-text-muted">Riwayat Run</h2>
          {runs.length === 0 ? (
            <p className="text-sm text-text-muted">
              Belum ada run.{wf.status === "published" ? " Klik Jalankan untuk memulai." : " Publish workflow dulu agar bisa dijalankan."}
            </p>
          ) : (
            <div className="space-y-2">
              {runs.map((r) => (
                <div key={r.id}
                  className={`flex w-full items-center justify-between gap-2 rounded-lg border p-3 transition-colors ${selected?.id === r.id ? "border-brand-700 bg-brand-50" : "border-border hover:bg-surface-muted/60"}`}>
                  <button type="button"
                    onClick={() => { setSelected(r); selectedId.current = r.id; }}
                    className="min-h-[44px] min-w-0 flex-1 cursor-pointer text-left md:min-h-0">
                    <span className="block text-[13px] font-semibold text-text">
                      {fmtDate(r.created_at)} <span className="font-normal text-text-muted">({fmtRelative(r.created_at)})</span>
                    </span>
                    <span className="block text-[11px] text-text-muted">
                      {r.steps.filter((s) => s.status === "succeeded").length}/{r.steps.length} step sukses
                      {" · trigger "}{r.trigger_source}
                      {r.retry_of_id ? " · retry" : ""}
                      {r.error_code ? ` · ${r.error_code}` : ""}
                    </span>
                  </button>
                  <StatusPill status={r.status} />
                  <Link to={`/workflows/${wf.id}/runs/${r.id}`}
                    className="flex min-h-[44px] shrink-0 items-center px-1 text-[12px] font-semibold text-brand-700 hover:underline md:min-h-0">
                    Execution
                  </Link>
                </div>
              ))}
            </div>
          )}
        </Card>
      </div>

      {selected && (
        <Card className="mt-4">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-[13px] font-bold uppercase tracking-wide text-text-muted">
              Detail Run · {fmtDate(selected.created_at)}
            </h2>
            <div className="flex items-center gap-2">
              <StatusPill status={selected.status} />
              {!TERMINAL.has(selected.status) && (
                <Button variant="secondary" loading={busy}
                  onClick={() => void act(() => api.post(`/workflow-runs/${selected.id}/cancel`, {}))}>
                  <Square className="h-4 w-4" /> Batalkan Run
                </Button>
              )}
              {(selected.status === "failed" || selected.status === "cancelled") && (
                <Button variant="secondary" loading={busy}
                  onClick={() => void act(async () => {
                    const run = await api.post<WorkflowRun>(`/workflow-runs/${selected.id}/retry`, {});
                    selectedId.current = run.id;
                  })}>
                  <RotateCcw className="h-4 w-4" /> Retry dari Step Gagal
                </Button>
              )}
            </div>
          </div>
          <ol className="space-y-2">
            {selected.steps.map((s) => (
              <li key={s.id} className="rounded-lg border border-border p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="flex h-6 w-6 items-center justify-center rounded-full bg-surface-muted text-[12px] font-bold text-text-muted">{s.position}</span>
                  <span className="text-sm font-semibold text-text">{s.name}</span>
                  <StatusPill status={s.status} />
                  <span className="text-[12px] text-text-muted">{s.agent_name ?? ""}</span>
                  <span className="text-[11px] text-text-muted">
                    {s.started_at ? `mulai ${fmtDate(s.started_at)}` : ""}
                    {s.finished_at ? ` · selesai ${fmtDate(s.finished_at)}` : ""}
                    {s.error_code ? ` · error ${s.error_code}` : ""}
                  </span>
                </div>
                {s.result_summary && (
                  <p className="mt-2 max-h-40 overflow-y-auto whitespace-pre-wrap break-words rounded-md bg-surface-muted/60 p-2.5 text-[13px] text-text">
                    {s.result_summary}
                  </p>
                )}
              </li>
            ))}
          </ol>
        </Card>
      )}

      <Modal open={runOpen} title={`Jalankan "${wf.name}"`} onClose={() => setRunOpen(false)}>
        <form onSubmit={startRun} className="space-y-3">
          <div>
            <label htmlFor="wf-detail-run-input" className="mb-0.5 block text-[13px] font-semibold text-text">Input awal {"({{input}})"}</label>
            <textarea id="wf-detail-run-input" value={runInput} onChange={(e) => setRunInput(e.target.value)} rows={4}
              placeholder="Topik atau instruksi awal untuk step pertama…"
              className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
          </div>
          <div className="flex gap-2">
            <Button type="submit" loading={busy} className="flex-1"><Play className="h-4 w-4" /> Mulai Run</Button>
            <Button variant="secondary" onClick={() => setRunOpen(false)}>Batal</Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
