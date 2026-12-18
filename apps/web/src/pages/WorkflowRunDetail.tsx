import { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, Download, RotateCcw, ShieldCheck, Square, Zap } from "lucide-react";
import { api, downloadFile, type WorkflowRun, type WorkflowRunStep } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, StatusPill } from "../components/ui";
import { fmtDateTime, fmtDurationMs, fmtStepDuration, runDurationMs } from "./workflowShared";

const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);

function prettyOutput(step: WorkflowRunStep): { text: string; isJSON: boolean } {
  const raw = step.result_summary ?? "";
  if (!raw) return { text: "Belum ada output untuk step ini.", isJSON: false };
  try {
    const parsed: unknown = JSON.parse(raw);
    return { text: JSON.stringify(parsed, null, 2), isJSON: true };
  } catch {
    return { text: raw, isJSON: false };
  }
}

function toolCallLabel(name: string, input?: Record<string, unknown>): string {
  if (!input || Object.keys(input).length === 0) return `${name}()`;
  const first = Object.values(input)[0];
  const arg = typeof first === "string" ? `"${first}"` : JSON.stringify(first);
  return `${name}(${arg})`;
}

// WorkflowRunDetail is Stitch screen 07b: metric cards, node execution
// timeline, per-node output panel with real MCP tool calls, retry.
export function WorkflowRunDetail() {
  const { workflowId, runId } = useParams();
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [run, setRun] = useState<WorkflowRun | null>(null);
  const [selectedKey, setSelectedKey] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    if (!workspace || !runId) return;
    try {
      const res = await api.get<WorkflowRun>(`/workflow-runs/${runId}`);
      setRun(res);
      setError("");
      setSelectedKey((prev) => {
        if (prev && res.steps.some((s) => s.step_key === prev)) return prev;
        return res.steps.find((s) => s.status === "succeeded")?.step_key ?? res.steps[0]?.step_key ?? null;
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat execution");
    } finally {
      setLoading(false);
    }
  }, [workspace, runId]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => {
    if (!run || TERMINAL.has(run.status)) return;
    const t = setInterval(() => { void load(); }, 2500);
    return () => clearInterval(t);
  }, [run, load]);

  const totals = useMemo(() => {
    if (!run) return { tokens: null as number | null, toolCalls: 0, toolErrors: 0 };
    let tokens: number | null = null;
    let toolCalls = 0;
    let toolErrors = 0;
    for (const st of run.steps) {
      if (st.tokens !== undefined) tokens = (tokens ?? 0) + st.tokens;
      toolCalls += st.tool_calls.length;
      toolErrors += st.tool_calls.filter((c) =>
        ["failed", "denied", "timed_out"].includes(c.status)).length;
    }
    return { tokens, toolCalls, toolErrors };
  }, [run]);

  if (loading) return <Card className="py-12 text-center text-sm text-text-muted">Memuat execution…</Card>;
  if (!run) {
    return <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error || "Execution tidak ditemukan."}</Card>;
  }

  const selected = run.steps.find((s) => s.step_key === selectedKey) ?? run.steps[0] ?? null;
  const output = selected ? prettyOutput(selected) : null;
  const duration = runDurationMs(run);
  const statusLabel = run.status === "succeeded" ? "Success" : run.status;

  async function retry() {
    if (!run) return;
    setBusy(true);
    setError("");
    try {
      const next = run.status === "failed" || run.status === "cancelled"
        ? await api.post<WorkflowRun>(`/workflow-runs/${run.id}/retry`, {})
        : await api.post<WorkflowRun>(`/workflows/${run.workflow_id}/runs`, { input: run.input });
      navigate(`/workflows/${run.workflow_id}/runs/${next.id}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Retry gagal");
    } finally {
      setBusy(false);
    }
  }

  async function cancel() {
    if (!run) return;
    setBusy(true);
    try {
      await api.post(`/workflow-runs/${run.id}/cancel`, {});
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Pembatalan gagal");
    } finally {
      setBusy(false);
    }
  }

  const metrics = [
    { label: "Execution ID", value: run.id.slice(0, 18), mono: true },
    { label: "Total Duration", value: fmtDurationMs(duration), mono: false },
    {
      label: "Total Tokens",
      value: totals.tokens === null ? "—" : `${totals.tokens.toLocaleString("id-ID")} tokens`,
      hint: totals.tokens === null ? "Provider tidak melaporkan token" : undefined,
      mono: false,
    },
    {
      label: "MCP Tool Calls",
      value: `${totals.toolCalls} calls · ${totals.toolErrors} errors`,
      mono: false,
    },
  ];

  return (
    <div>
      <Link to="/workflows" className="mb-3 inline-flex min-h-[44px] md:min-h-0 items-center gap-1.5 pr-2 text-[13px] font-semibold text-text-muted hover:text-brand-700">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Workflow &amp; Automasi
      </Link>

      <div className="relative mb-5 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex flex-col gap-3 px-4 py-5 lg:flex-row lg:items-start lg:justify-between lg:px-6">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[24px] font-bold leading-[30px] tracking-[-0.3px] text-text">
                Execution #{run.id.slice(0, 8)}
              </h1>
              <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold capitalize ${run.status === "succeeded" ? "bg-brand-100 text-brand-800" : run.status === "failed" || run.status === "cancelled" ? "bg-danger/10 text-danger" : "bg-warning/10 text-warning"}`}>
                <span className={`h-1.5 w-1.5 rounded-full ${run.status === "succeeded" ? "bg-brand-700" : run.status === "failed" || run.status === "cancelled" ? "bg-danger" : "bg-warning"}`} />
                {statusLabel}{duration !== undefined ? ` · ${fmtStepDuration(duration)}` : ""}
              </span>
            </div>
            <p className="mt-1 text-[14px] text-text-muted">
              Workflow:{" "}
              <Link to={`/workflows/${workflowId ?? run.workflow_id}`} className="font-semibold text-brand-700 hover:underline">
                {run.workflow_name || "Workflow"}
              </Link>
              {" "}· Dimulai {fmtDateTime(run.started_at ?? run.created_at)} · Trigger {run.trigger_source}
              {run.partial_from_step_key ? ` · partial dari node ${run.partial_from_step_key}` : ""}
              {run.retry_of_id ? " · retry" : ""}
              {run.error_code ? ` · error ${run.error_code}` : ""}
            </p>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2 max-lg:[&>*]:flex-1">
            {!TERMINAL.has(run.status) && (
              <Button variant="secondary" loading={busy} onClick={() => void cancel()}>
                <Square className="h-4 w-4" /> Batalkan
              </Button>
            )}
            <Button
              variant="secondary"
              onClick={() => void downloadFile(`/workflow-runs/${run.id}/export?format=md`, "workflow-run.md")
                .catch((err) => setError(err instanceof Error ? err.message : "Ekspor gagal"))}
            >
              <Download className="h-4 w-4" /> Ekspor Markdown
            </Button>
            <Button loading={busy} onClick={() => void retry()} disabled={!TERMINAL.has(run.status)}>
              <RotateCcw className="h-4 w-4" /> Retry Execution
            </Button>
          </div>
        </div>
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {metrics.map((m) => (
          <Card key={m.label} className="p-4">
            <p className="text-[12px] text-text-muted">{m.label}</p>
            <p className={`mt-1 truncate text-[16px] font-bold text-text ${m.mono ? "font-mono text-[14px]" : ""}`} title={m.value}>
              {m.value}
            </p>
            {m.hint && <p className="mt-0.5 text-[11px] text-text-muted">{m.hint}</p>}
          </Card>
        ))}
      </div>

      <div className="mt-4 grid items-start gap-4 lg:grid-cols-2">
        <Card>
          <h2 className="mb-3 text-[15px] font-bold text-text">Node Execution Timeline</h2>
          <ol className="space-y-2">
            <li className="flex items-center gap-3 rounded-xl border border-border bg-surface px-3.5 py-3">
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-brand-100 text-brand-800">
                <Zap className="h-4 w-4" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block text-[13px] font-semibold text-text">1. Start Trigger</span>
                <span className="block truncate text-[12px] text-text-muted">
                  {run.trigger_source === "webhook"
                    ? "Webhook payload validated"
                    : run.trigger_source === "schedule"
                      ? "Schedule terpicu"
                      : run.trigger_source === "test"
                        ? "Test run dari builder"
                        : run.trigger_source === "partial"
                          ? `Partial execution dari node ${run.partial_from_step_key ?? ""}`
                          : "Manual run"}
                </span>
              </span>
              <span className="text-[12px] text-text-muted">—</span>
            </li>
            {run.steps.map((st, i) => (
              <li key={st.id}>
                <button type="button" onClick={() => setSelectedKey(st.step_key)}
                  className={`flex w-full cursor-pointer items-center gap-3 rounded-xl border px-3.5 py-3 text-left transition-colors ${selected?.id === st.id ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted/60"}`}>
                  <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-[13px] font-bold ${st.kind === "approval" ? "bg-warning/15 text-warning" : "bg-brand-100 text-brand-800"}`}>
                    {st.kind === "approval" ? <ShieldCheck className="h-4 w-4" /> : st.name.slice(0, 1).toUpperCase()}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] font-semibold text-text">
                      {i + 2}. {st.name}
                    </span>
                    <span className="block truncate text-[12px] text-text-muted">
                      {[
                        st.agent_name || (st.kind === "mcp" ? "MCP Tool"
                          : st.kind === "adapter" ? "Platform Adapter"
                          : st.kind === "condition" ? "QA Loop/Branch" : null),
                        st.branch_result !== undefined ? `cabang ${st.branch_result ? "benar" : "salah"}` : null,
                        st.iteration > 0 ? `iterasi loop ${st.iteration}` : null,
                        st.tokens !== undefined ? `${st.tokens.toLocaleString("id-ID")} tokens` : null,
                        st.tool_calls.length > 0 ? `${st.tool_calls.length} MCP tool call` : null,
                        st.data_source === "pinned" ? "memakai data pin (tidak dieksekusi)"
                          : st.data_source === "reused" ? "hasil run sebelumnya (tidak dieksekusi ulang)" : null,
                        st.attempt > 1 ? `attempt ${st.attempt}` : null,
                        st.last_backoff_seconds > 0 ? `backoff ${st.last_backoff_seconds}d` : null,
                        st.error_code,
                      ].filter(Boolean).join(" · ") || st.status}
                    </span>
                  </span>
                  <StatusPill status={st.status} />
                  <span className="w-12 shrink-0 text-right text-[12px] font-semibold text-text-muted">
                    {fmtStepDuration(st.duration_ms)}
                  </span>
                </button>
              </li>
            ))}
          </ol>
        </Card>

        <Card>
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-[15px] font-bold text-text">
              Output: {selected?.name ?? "—"}
            </h2>
            {selected?.output_artifact && (
              <span className="rounded-full border border-border bg-surface-muted/60 px-2.5 py-1 font-mono text-[11px] text-text-muted">
                {selected.output_artifact}
              </span>
            )}
          </div>
          {selected && (
            <>
              <pre className={`max-h-[420px] overflow-auto whitespace-pre-wrap break-words rounded-xl bg-surface-muted/50 p-4 text-[12.5px] leading-relaxed text-text ${output?.isJSON ? "font-mono" : ""}`}>
                {output?.text}
              </pre>
              {selected.tool_calls.length > 0 ? (
                <div className="mt-3 space-y-2">
                  {selected.tool_calls.map((call) => (
                    <div key={call.id}
                      className={`flex flex-wrap items-center justify-between gap-2 rounded-lg px-3 py-2.5 font-mono text-[12px] ${call.status === "succeeded" ? "bg-[#2563EB]/10 text-[#2563EB]" : "bg-danger/10 text-danger"}`}>
                      <span className="min-w-0 break-all">
                        MCP Tool Call: {toolCallLabel(call.tool_name, call.input)}
                      </span>
                      <span className="shrink-0">
                        {call.status === "succeeded" ? "200 OK" : call.status}
                        {call.duration_ms !== undefined ? ` · ${call.duration_ms} ms` : ""}
                        {call.error_code ? ` · ${call.error_code}` : ""}
                      </span>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="mt-3 text-[12px] text-text-muted">
                  Tidak ada MCP tool call tercatat untuk step ini.
                </p>
              )}
              <dl className="mt-4 grid grid-cols-2 gap-x-4 gap-y-1.5 text-[12px]">
                <dt className="text-text-muted">Agent</dt>
                <dd className="text-text">{selected.agent_name || (selected.kind === "approval" ? "Human Approval"
                  : selected.kind === "mcp" ? "MCP Tool Node"
                  : selected.kind === "adapter" ? "Platform Adapter"
                  : selected.kind === "condition" ? "QA Loop / Branch" : "—")}</dd>
                <dt className="text-text-muted">Assigned Account</dt>
                <dd className="text-text">{selected.account_label || "—"}</dd>
                <dt className="text-text-muted">Mulai</dt>
                <dd className="text-text">{fmtDateTime(selected.started_at)}</dd>
                <dt className="text-text-muted">Selesai</dt>
                <dd className="text-text">{fmtDateTime(selected.finished_at)}</dd>
                <dt className="text-text-muted">Attempt</dt>
                <dd className="text-text">{selected.attempt} dari {selected.max_retry + 1} maks</dd>
                {selected.branch_result !== undefined && (
                  <>
                    <dt className="text-text-muted">Hasil Kondisi</dt>
                    <dd className="text-text">Cabang {selected.branch_result ? "benar (true)" : "salah (false)"}</dd>
                  </>
                )}
                {selected.iteration > 0 && (
                  <>
                    <dt className="text-text-muted">Iterasi QA Loop</dt>
                    <dd className="text-text">{selected.iteration}</dd>
                  </>
                )}
                {selected.last_backoff_seconds > 0 && (
                  <>
                    <dt className="text-text-muted">Retry Backoff</dt>
                    <dd className="text-text">
                      {selected.last_backoff_seconds} detik
                      {selected.next_attempt_at && selected.status === "pending"
                        ? ` · attempt berikutnya ${fmtDateTime(selected.next_attempt_at)}` : ""}
                    </dd>
                  </>
                )}
                {selected.escalate_to && (
                  <>
                    <dt className="text-text-muted">Eskalasi ke</dt>
                    <dd className="text-text">{selected.escalate_to}</dd>
                  </>
                )}
                {selected.approval_id && (
                  <>
                    <dt className="text-text-muted">Approval</dt>
                    <dd>
                      <Link to="/approvals" className="font-semibold text-brand-700 hover:underline">
                        Lihat di Approvals
                      </Link>
                    </dd>
                  </>
                )}
              </dl>
            </>
          )}
        </Card>
      </div>
    </div>
  );
}
