import { useEffect, useRef, useState } from "react";
import { Check, Copy, Plus, Trash2 } from "lucide-react";
import {
  ExpressionEditor, type ExpressionContext,
} from "./ExpressionEditor";
import {
  api, type Agent, type McpServer, type McpTool, type Workflow, type WorkflowRun,
} from "../lib/api";
import { Button } from "../components/ui";

// Shared helpers/components for the three Stitch workflow screens
// (list 07, execution detail 07b, visual builder 07c).

export function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit",
  });
}

export function fmtDateTime(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit",
  });
}

export function fmtRelative(iso?: string): string {
  if (!iso) return "Belum pernah";
  const diffMs = Date.now() - new Date(iso).getTime();
  if (diffMs < 60_000) return "Baru saja";
  const minutes = Math.floor(diffMs / 60_000);
  if (minutes < 60) return `${minutes}m lalu`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}j lalu`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}h lalu`;
  return fmtDate(iso);
}

export function fmtDurationMs(ms?: number): string {
  if (ms === undefined || ms === null) return "—";
  if (ms < 1000) return `${ms} ms`;
  const seconds = ms / 1000;
  if (seconds < 60) return `${seconds.toFixed(1).replace(".", ",")} detik`;
  const minutes = Math.floor(seconds / 60);
  const rest = Math.round(seconds % 60);
  return `${minutes}m ${rest}d`;
}

export function fmtStepDuration(ms?: number): string {
  if (ms === undefined || ms === null) return "—";
  if (ms < 1000) return `${ms}ms`;
  return `${(ms / 1000).toFixed(1).replace(".", ",")}s`;
}

export function runDurationMs(run: WorkflowRun): number | undefined {
  if (!run.started_at) return undefined;
  const end = run.finished_at ? new Date(run.finished_at).getTime() : Date.now();
  return Math.max(0, end - new Date(run.started_at).getTime());
}

export function triggerLabel(wf: Workflow): string {
  const t = wf.trigger;
  if (!t || t.type === "manual") return "Manual";
  if (t.type === "webhook") return "Webhook Event";
  if (t.type === "github") return "GitHub Trigger";
  if (t.type === "schedule") {
    if (t.schedule_kind === "daily") return `Cron · Harian ${t.schedule_time ?? ""}`.trim();
    return `Interval · tiap ${t.schedule_interval_minutes ?? "?"} menit`;
  }
  return t.type;
}

export function workflowStatusLabel(wf: Workflow): string {
  if (wf.status === "published") {
    return wf.trigger?.type === "schedule" ? "Terjadwal" : "Aktif";
  }
  if (wf.status === "draft") return "Draft";
  return wf.status;
}

export function WorkflowStatusPill({ workflow }: { workflow: Workflow }) {
  const label = workflowStatusLabel(workflow);
  const dirty = workflow.status === "published" && workflow.has_unpublished_changes;
  const cls = label === "Aktif"
    ? "bg-brand-100 text-brand-800"
    : label === "Terjadwal"
      ? "bg-warning/15 text-warning"
      : "bg-surface-muted text-text-muted";
  const dot = label === "Aktif" ? "bg-brand-700" : label === "Terjadwal" ? "bg-warning" : "bg-text-muted";
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ${cls}`}>
        <span className={`h-1.5 w-1.5 rounded-full ${dot}`} />
        {label}
      </span>
      {dirty && (
        <span
          className="inline-flex items-center rounded-full bg-warning/15 px-2 py-0.5 text-[11px] font-semibold text-warning"
          title="Draft sudah diedit setelah publish. Trigger dan run manual masih memakai definisi live lama sampai Anda publish ulang."
        >
          Perubahan belum publish
        </span>
      )}
    </span>
  );
}

export function agentNames(wf: Workflow): string {
  const names: string[] = [];
  for (const st of wf.steps) {
    const name = st.kind === "approval" ? "QA Gate"
      : st.kind === "mcp" ? "MCP Tool"
      : st.kind === "adapter" ? "Platform Adapter"
      : st.kind === "condition" ? "QA Loop/Branch"
      : st.agent_name;
    if (name && !names.includes(name)) names.push(name);
  }
  return names.length > 0 ? names.join(", ") : "—";
}

export function slugify(v: string): string {
  return v.toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
}

// StepDraft is the editable form of a workflow step in builder/inspector.
export interface StepDraft {
  step_key: string;
  name: string;
  kind: string;
  agent_id: string;
  agent_name: string;
  account_label: string;
  prompt_template: string;
  depends_on: string[];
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

export function configStr(draft: StepDraft, key: string): string {
  const v = draft.config?.[key];
  return typeof v === "string" ? v : "";
}

export function withConfig(draft: StepDraft, patch: Record<string, unknown>): StepDraft {
  return { ...draft, config: { ...draft.config, ...patch } };
}

// newStepDraft builds a default draft for one node-library kind. The
// anchor (selected/last node) becomes its dependency when present.
export function newStepDraft(
  kind: string,
  drafts: StepDraft[],
  agents: Agent[],
  anchorKey?: string,
  pos?: { x: number; y: number },
): StepDraft {
  const bases: Record<string, string> = {
    agent: "agent-node",
    approval: "approval-gate",
    mcp: "mcp-tool",
    adapter: "platform-adapter",
    condition: "qa-branch",
  };
  const base = bases[kind] ?? "agent-node";
  let key = base;
  let n = 2;
  while (drafts.some((d) => d.step_key === key)) {
    key = `${base}-${n}`;
    n += 1;
  }
  const anchor = drafts.find((d) => d.step_key === anchorKey) ?? drafts[drafts.length - 1];
  const names: Record<string, string> = {
    agent: "Muse Agent",
    approval: "Human Approval",
    mcp: "MCP Tool",
    adapter: "Platform Adapter",
    condition: "QA Loop / Branch",
  };
  const config: Record<string, unknown> = {};
  if (kind === "mcp") {
    config.server_name = "";
    config.tool_name = "";
    config.arguments = { query: "{{input}}" };
  }
  if (kind === "adapter") {
    config.platform = "threads";
    config.server_name = "";
    config.tool_name = "";
    config.payload_mapping = { text: "{{previous_result}}" };
  }
  if (kind === "condition") {
    config.source_step = anchor?.step_key ?? "";
    config.operator = "contains";
    config.value = "";
    config.loop_target = "";
    config.max_iterations = 2;
  }
  return {
    step_key: key,
    name: names[kind] ?? "Muse Agent",
    kind,
    agent_id: kind === "agent" || kind === "mcp" || kind === "adapter" ? agents[0]?.id ?? "" : "",
    agent_name: kind === "agent" || kind === "mcp" || kind === "adapter" ? agents[0]?.display_name ?? "" : "",
    account_label: kind === "agent" ? agents[0]?.account_label ?? "" : "",
    prompt_template: kind === "approval"
      ? "Setujui langkah ini untuk melanjutkan workflow."
      : kind === "agent"
        ? "Instruksi tugas node. Pakai {{input}} dan {{previous_result}} bila perlu."
        : "",
    depends_on: anchor ? [anchor.step_key] : [],
    timeout_seconds: 90,
    max_retry: kind === "approval" || kind === "condition" ? 0 : 2,
    on_error: "stop",
    output_artifact: "",
    config,
    pos_x: pos?.x ?? 0,
    pos_y: pos?.y ?? 0,
    retry_backoff_seconds: 0,
    escalate_to: "",
  };
}

export function workflowToDrafts(wf: Workflow): StepDraft[] {
  return wf.steps.map((s) => ({
    step_key: s.step_key,
    name: s.name,
    kind: s.kind || "agent",
    agent_id: s.agent_id ?? "",
    agent_name: s.agent_name ?? "",
    account_label: s.account_label ?? "",
    prompt_template: s.prompt_template,
    depends_on: [...s.depends_on],
    timeout_seconds: s.timeout_seconds ?? 0,
    max_retry: s.max_retry ?? 0,
    on_error: s.on_error || "stop",
    output_artifact: s.output_artifact ?? "",
    config: { ...(s.config ?? {}) },
    pos_x: s.pos_x ?? 0,
    pos_y: s.pos_y ?? 0,
    retry_backoff_seconds: s.retry_backoff_seconds ?? 0,
    escalate_to: s.escalate_to ?? "",
  }));
}

export function draftsToPayload(wf: Workflow, drafts: StepDraft[]) {
  return {
    name: wf.name,
    slug: wf.slug,
    description: wf.description ?? "",
    steps: drafts.map((s) => ({
      step_key: s.step_key,
      name: s.name.trim(),
      kind: s.kind,
      agent_id: s.kind === "agent" || s.kind === "mcp" || s.kind === "adapter" ? s.agent_id : "",
      prompt_template: s.prompt_template.trim(),
      depends_on: s.depends_on,
      timeout_seconds: s.timeout_seconds,
      max_retry: s.max_retry,
      on_error: s.on_error,
      output_artifact: s.output_artifact.trim(),
      config: s.config ?? {},
      pos_x: s.pos_x ?? 0,
      pos_y: s.pos_y ?? 0,
      retry_backoff_seconds: s.retry_backoff_seconds ?? 0,
      escalate_to: s.on_error === "escalate" ? s.escalate_to : "",
    })),
  };
}

export async function saveWorkflowDrafts(wf: Workflow, drafts: StepDraft[]): Promise<Workflow> {
  return api.patch<Workflow>(`/workflows/${wf.id}`, draftsToPayload(wf, drafts));
}

export interface ValidateResult {
  valid: boolean;
  issues: string[];
}

export async function validateWorkflow(id: string): Promise<ValidateResult> {
  return api.post<ValidateResult>(`/workflows/${id}/validate`, {});
}

const inputCls =
  "h-11 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 md:h-10";
const labelCls = "mb-0.5 block text-[12px] font-semibold text-text-muted";

// TriggerEditor configures manual/schedule/webhook for one workflow.
// The webhook secret is shown exactly once after save/rotate.
export function TriggerEditor({
  workflow,
  onSaved,
}: {
  workflow: Workflow;
  onSaved: (wf: Workflow) => void;
}) {
  const [type, setType] = useState(workflow.trigger?.type ?? "manual");
  const [kind, setKind] = useState(workflow.trigger?.schedule_kind ?? "daily");
  const [time, setTime] = useState(workflow.trigger?.schedule_time ?? "07:00");
  const [interval, setIntervalMinutes] = useState(workflow.trigger?.schedule_interval_minutes ?? 60);
  const [timezone, setTimezone] = useState(workflow.trigger?.schedule_timezone ?? "Asia/Jakarta");
  const [githubEvents, setGithubEvents] = useState<string[]>(
    workflow.trigger?.github_events?.length ? workflow.trigger.github_events : ["issues.opened", "push"],
  );
  const [secret, setSecret] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setType(workflow.trigger?.type ?? "manual");
    setKind(workflow.trigger?.schedule_kind ?? "daily");
    setTime(workflow.trigger?.schedule_time ?? "07:00");
    setIntervalMinutes(workflow.trigger?.schedule_interval_minutes ?? 60);
    setTimezone(workflow.trigger?.schedule_timezone ?? "Asia/Jakarta");
    setGithubEvents(
      workflow.trigger?.github_events?.length ? workflow.trigger.github_events : ["issues.opened", "push"],
    );
  }, [workflow.id, workflow.trigger]);

  async function save(rotate: boolean) {
    setBusy(true);
    setError("");
    try {
      const res = await api.put<{ workflow: Workflow; webhook_secret?: string }>(
        `/workflows/${workflow.id}/trigger`,
        {
          type,
          schedule_kind: kind,
          schedule_time: time,
          schedule_interval_minutes: interval,
          schedule_timezone: timezone,
          rotate_webhook_secret: rotate,
          github_events: githubEvents,
        },
      );
      if (res.webhook_secret) setSecret(res.webhook_secret);
      onSaved(res.workflow);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal menyimpan trigger");
    } finally {
      setBusy(false);
    }
  }

  const webhookURL = workflow.trigger?.webhook_path
    ? `${window.location.origin}${workflow.trigger.webhook_path}`
    : `${window.location.origin}/api/v1/hooks/workflows/${workflow.id}`;
  const githubURL = workflow.trigger?.github_path
    ? `${window.location.origin}${workflow.trigger.github_path}`
    : `${window.location.origin}/api/v1/hooks/github/${workflow.id}`;
  const githubEventOptions = [
    ["issues.opened", "Issue dibuka (issues.opened)"],
    ["issues.closed", "Issue ditutup (issues.closed)"],
    ["push", "Push ke branch (push)"],
    ["pull_request.opened", "Pull request dibuka"],
    ["pull_request.closed", "Pull request ditutup/merge"],
    ["release.published", "Release diterbitkan"],
  ] as const;

  return (
    <div className="space-y-3">
      <div>
        <label htmlFor={`trigger-type-${workflow.id}`} className={labelCls}>Jenis Trigger</label>
        <select
          id={`trigger-type-${workflow.id}`}
          value={type}
          onChange={(e) => setType(e.target.value)}
          className={`${inputCls} cursor-pointer`}
        >
          <option value="manual">Manual (tombol Jalankan)</option>
          <option value="schedule">Schedule (cron harian / interval)</option>
          <option value="webhook">Webhook (endpoint + secret)</option>
          <option value="github">GitHub (webhook + verifikasi HMAC)</option>
        </select>
        <p className="mt-1 text-[11px] leading-snug text-text-muted">
          Trigger hanya menjalankan workflow berstatus Aktif (published).
        </p>
      </div>

      {type === "schedule" && (
        <>
          <div>
            <label htmlFor={`trigger-kind-${workflow.id}`} className={labelCls}>Pola Jadwal</label>
            <select
              id={`trigger-kind-${workflow.id}`}
              value={kind}
              onChange={(e) => setKind(e.target.value)}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="daily">Harian pada jam tertentu</option>
              <option value="interval">Interval menit</option>
            </select>
          </div>
          {kind === "daily" ? (
            <div className="grid gap-2 min-[560px]:grid-cols-2">
              <div>
                <label htmlFor={`trigger-time-${workflow.id}`} className={labelCls}>Jam (HH:MM)</label>
                <input
                  id={`trigger-time-${workflow.id}`}
                  type="time"
                  value={time}
                  onChange={(e) => setTime(e.target.value)}
                  className={inputCls}
                />
              </div>
              <div>
                <label htmlFor={`trigger-tz-${workflow.id}`} className={labelCls}>Zona Waktu</label>
                <select
                  id={`trigger-tz-${workflow.id}`}
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  className={`${inputCls} cursor-pointer`}
                >
                  <option value="Asia/Jakarta">Asia/Jakarta (WIB)</option>
                  <option value="Asia/Makassar">Asia/Makassar (WITA)</option>
                  <option value="Asia/Jayapura">Asia/Jayapura (WIT)</option>
                  <option value="UTC">UTC</option>
                </select>
              </div>
            </div>
          ) : (
            <div>
              <label htmlFor={`trigger-interval-${workflow.id}`} className={labelCls}>Interval (menit)</label>
              <input
                id={`trigger-interval-${workflow.id}`}
                type="number"
                min={1}
                max={10080}
                value={interval}
                onChange={(e) => setIntervalMinutes(Number(e.target.value))}
                className={inputCls}
              />
            </div>
          )}
          {workflow.trigger?.next_run_at && workflow.trigger.type === "schedule" && (
            <p className="text-[12px] text-text-muted">
              Jalan berikutnya: <span className="font-semibold text-text">{fmtDateTime(workflow.trigger.next_run_at)}</span>
            </p>
          )}
        </>
      )}

      {type === "webhook" && (
        <div className="space-y-2">
          <div>
            <span className={labelCls}>Endpoint Webhook</span>
            <p className="break-all rounded-md bg-surface-muted/70 px-2.5 py-2 font-mono text-[11px] text-text">
              POST {webhookURL}
            </p>
            <p className="mt-1 text-[11px] leading-snug text-text-muted">
              Header <span className="font-mono">X-Webhook-Secret</span> wajib. Body JSON
              {" "}<span className="font-mono">{"{\"prompt\": \"...\"}"}</span> menjadi {"{{input}}"}.
            </p>
          </div>
          {workflow.trigger?.webhook_secret_hint && !secret && (
            <p className="text-[12px] text-text-muted">
              Secret aktif berakhiran <span className="font-mono font-semibold text-text">••••{workflow.trigger.webhook_secret_hint}</span>
              {" "}(tidak ditampilkan ulang).
            </p>
          )}
          {secret && (
            <div className="rounded-md border border-warning/40 bg-warning/10 px-2.5 py-2">
              <p className="text-[11px] font-semibold text-text">
                Secret baru — salin sekarang, tidak ditampilkan lagi:
              </p>
              <div className="mt-1 flex items-center gap-2">
                <code className="min-w-0 flex-1 break-all font-mono text-[11px] text-text">{secret}</code>
                <button
                  type="button"
                  aria-label="Salin secret webhook"
                  className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface text-text-muted hover:text-text md:h-auto md:w-auto md:p-1.5"
                  onClick={() => {
                    void navigator.clipboard?.writeText(secret);
                    setCopied(true);
                  }}
                >
                  {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {type === "github" && (
        <div className="space-y-2">
          <div>
            <span className={labelCls}>Payload URL GitHub Webhook</span>
            <p className="break-all rounded-md bg-surface-muted/70 px-2.5 py-2 font-mono text-[11px] text-text">
              POST {githubURL}
            </p>
            <p className="mt-1 text-[11px] leading-snug text-text-muted">
              Di repo GitHub: Settings → Webhooks → Add webhook. Content type
              {" "}<span className="font-mono">application/json</span>, isi Secret dengan
              secret di bawah. Setiap delivery diverifikasi signature
              {" "}<span className="font-mono">X-Hub-Signature-256</span> (HMAC-SHA256).
            </p>
          </div>
          <div>
            <span className={labelCls}>Event yang Menjalankan Workflow</span>
            <div className="space-y-1.5">
              {githubEventOptions.map(([value, label]) => (
                <label key={value} className="flex cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-2 text-[12px] text-text hover:bg-surface-muted/60">
                  <input
                    type="checkbox"
                    checked={githubEvents.includes(value)}
                    onChange={(e) => setGithubEvents(
                      e.target.checked
                        ? [...githubEvents, value]
                        : githubEvents.filter((ev) => ev !== value),
                    )}
                    className="h-4 w-4 cursor-pointer accent-brand-700"
                  />
                  {label}
                </label>
              ))}
            </div>
            <p className="mt-1 text-[11px] text-text-muted">
              Event di luar filter diakui (200) tanpa menjalankan workflow.
            </p>
          </div>
          {workflow.trigger?.github_secret_hint && !secret && (
            <p className="text-[12px] text-text-muted">
              Secret aktif berakhiran <span className="font-mono font-semibold text-text">••••{workflow.trigger.github_secret_hint}</span>
              {" "}(tersimpan terenkripsi di vault, tidak ditampilkan ulang).
            </p>
          )}
          {secret && (
            <div className="rounded-md border border-warning/40 bg-warning/10 px-2.5 py-2">
              <p className="text-[11px] font-semibold text-text">
                Secret GitHub baru — salin sekarang, tidak ditampilkan lagi:
              </p>
              <div className="mt-1 flex items-center gap-2">
                <code className="min-w-0 flex-1 break-all font-mono text-[11px] text-text">{secret}</code>
                <button
                  type="button"
                  aria-label="Salin secret GitHub"
                  className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface text-text-muted hover:text-text md:h-auto md:w-auto md:p-1.5"
                  onClick={() => {
                    void navigator.clipboard?.writeText(secret);
                    setCopied(true);
                  }}
                >
                  {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {error && <p className="rounded-md border border-danger/30 bg-danger/5 px-2.5 py-2 text-[12px] text-danger">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button loading={busy} onClick={() => void save(false)} className="min-h-[44px] flex-1 text-[13px] md:min-h-0 md:h-10">
          Simpan Trigger
        </Button>
        {((type === "webhook" && workflow.trigger?.webhook_secret_hint) ||
          (type === "github" && workflow.trigger?.github_secret_hint)) && (
          <Button variant="secondary" loading={busy} onClick={() => void save(true)} className="min-h-[44px] text-[13px] md:min-h-0 md:h-10">
            Rotasi Secret
          </Button>
        )}
      </div>
    </div>
  );
}

// McpTargetFields picks the registered MCP server + tool for an mcp or
// adapter node. Free-text fallback keeps the node configurable before
// the server is registered (the run then fails with a clear message).
function McpTargetFields({
  draft,
  onChange,
  idPrefix,
}: {
  draft: StepDraft;
  onChange: (next: StepDraft) => void;
  idPrefix: string;
}) {
  const [servers, setServers] = useState<McpServer[]>([]);
  const [tools, setTools] = useState<McpTool[]>([]);
  const serverName = configStr(draft, "server_name");
  const toolName = configStr(draft, "tool_name");

  useEffect(() => {
    let alive = true;
    api.get<{ servers: McpServer[] }>("/mcp/servers?per_page=100")
      .then((res) => { if (alive) setServers(res.servers); })
      .catch(() => { if (alive) setServers([]); });
    return () => { alive = false; };
  }, []);

  const selectedServer = servers.find((srv) => srv.name === serverName);
  useEffect(() => {
    if (!selectedServer) {
      setTools([]);
      return;
    }
    let alive = true;
    api.get<{ tools: McpTool[] }>(`/mcp/servers/${selectedServer.id}/tools?per_page=100`)
      .then((res) => { if (alive) setTools(res.tools); })
      .catch(() => { if (alive) setTools([]); });
    return () => { alive = false; };
  }, [selectedServer?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <>
      <div>
        <label htmlFor={`${idPrefix}-mcp-server`} className={labelCls}>Server MCP Tujuan</label>
        {servers.length > 0 ? (
          <select
            id={`${idPrefix}-mcp-server`}
            value={serverName}
            onChange={(e) => onChange(withConfig(draft, { server_name: e.target.value, tool_name: "" }))}
            className={`${inputCls} cursor-pointer`}
          >
            <option value="">— pilih server terdaftar</option>
            {servers.map((srv) => (
              <option key={srv.id} value={srv.name}>{srv.name} ({srv.status})</option>
            ))}
            {serverName && !selectedServer && (
              <option value={serverName}>{serverName} (belum terdaftar)</option>
            )}
          </select>
        ) : (
          <input
            id={`${idPrefix}-mcp-server`}
            value={serverName}
            onChange={(e) => onChange(withConfig(draft, { server_name: e.target.value }))}
            placeholder="nama server MCP (daftar di halaman MCP)"
            className={inputCls}
          />
        )}
        {serverName && servers.length > 0 && !selectedServer && (
          <p className="mt-1 text-[11px] leading-snug text-warning">
            Server “{serverName}” belum terdaftar — node tetap bisa disimpan,
            tapi run akan gagal sampai server didaftarkan di halaman MCP.
          </p>
        )}
      </div>
      <div>
        <label htmlFor={`${idPrefix}-mcp-tool`} className={labelCls}>Tool MCP</label>
        {tools.length > 0 ? (
          <select
            id={`${idPrefix}-mcp-tool`}
            value={toolName}
            onChange={(e) => onChange(withConfig(draft, { tool_name: e.target.value }))}
            className={`${inputCls} cursor-pointer`}
          >
            <option value="">— pilih tool</option>
            {tools.map((tool) => (
              <option key={tool.id} value={tool.tool_name}>
                {tool.tool_name} · risiko {tool.risk_level}{tool.enabled ? "" : " · nonaktif"}
              </option>
            ))}
            {toolName && !tools.some((tool) => tool.tool_name === toolName) && (
              <option value={toolName}>{toolName} (tidak di katalog)</option>
            )}
          </select>
        ) : (
          <input
            id={`${idPrefix}-mcp-tool`}
            value={toolName}
            onChange={(e) => onChange(withConfig(draft, { tool_name: e.target.value }))}
            placeholder="nama tool, mis. web_search"
            className={`${inputCls} font-mono`}
          />
        )}
        <p className="mt-1 text-[11px] leading-snug text-text-muted">
          Tool berisiko high/critical berhenti menunggu persetujuan manusia
          di halaman Approvals sebelum dijalankan.
        </p>
      </div>
    </>
  );
}

// MappingEditor edits one JSON object in step config (MCP arguments /
// adapter payload mapping) as key rows whose values are expression
// fields with autocomplete + preview. A value that parses as JSON
// (angka, boolean, objek, array) is stored typed; anything else is a
// template string.
function MappingEditor({
  draft,
  configKey,
  label,
  hint,
  onChange,
  idPrefix,
  expressionContext,
}: {
  draft: StepDraft;
  configKey: string;
  label: string;
  hint: string;
  onChange: (next: StepDraft) => void;
  idPrefix: string;
  expressionContext: ExpressionContext;
}) {
  const configValue = (draft.config?.[configKey] ?? {}) as Record<string, unknown>;
  const toRows = (obj: Record<string, unknown>) =>
    Object.entries(obj).map(([key, value]) => ({
      key,
      text: typeof value === "string" ? value : JSON.stringify(value),
    }));
  const [rows, setRows] = useState(() => toRows(configValue));
  const lastEmitted = useRef(JSON.stringify(configValue));

  // Resync when switching nodes or when the config changes from outside
  // (undo/redo), but not for our own edits.
  useEffect(() => {
    const incoming = JSON.stringify((draft.config?.[configKey] ?? {}) as Record<string, unknown>);
    if (incoming !== lastEmitted.current) {
      lastEmitted.current = incoming;
      setRows(toRows(JSON.parse(incoming) as Record<string, unknown>));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draft.step_key, configKey, draft.config]);

  function emit(nextRows: { key: string; text: string }[]) {
    setRows(nextRows);
    const obj: Record<string, unknown> = {};
    for (const row of nextRows) {
      const key = row.key.trim();
      if (!key) continue;
      const text = row.text;
      let value: unknown = text;
      const trimmed = text.trim();
      if (/^(\{|\[|-?\d|true$|false$|null$)/.test(trimmed)) {
        try {
          value = JSON.parse(trimmed) as unknown;
        } catch {
          value = text;
        }
      }
      obj[key] = value;
    }
    lastEmitted.current = JSON.stringify(obj);
    onChange(withConfig(draft, { [configKey]: obj }));
  }

  return (
    <div>
      <span className={labelCls}>{label}</span>
      <div className="space-y-2">
        {rows.map((row, i) => (
          <div key={i} className="rounded-lg border border-border p-2">
            <div className="mb-1.5 flex items-center gap-2">
              <input
                aria-label={`Nama field ${label} ${i + 1}`}
                value={row.key}
                onChange={(e) => emit(rows.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)))}
                placeholder="nama_field"
                className="h-8 min-w-0 flex-1 rounded-md border border-border bg-surface px-2 font-mono text-[12px] text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
              <button
                type="button"
                aria-label={`Hapus field ${row.key || i + 1}`}
                onClick={() => emit(rows.filter((_, j) => j !== i))}
                className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md text-text-muted hover:bg-danger/5 hover:text-danger md:h-auto md:w-auto md:p-1.5"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </div>
            <ExpressionEditor
              id={`${idPrefix}-${configKey}-${i}`}
              value={row.text}
              rows={2}
              mono
              context={expressionContext}
              placeholder="{{step.riset.result}}"
              onChange={(text) => emit(rows.map((r, j) => (j === i ? { ...r, text } : r)))}
            />
          </div>
        ))}
        <button
          type="button"
          onClick={() => emit([...rows, { key: `field_${rows.length + 1}`, text: "" }])}
          className="flex min-h-[44px] cursor-pointer items-center gap-1.5 rounded-md border border-dashed border-border px-3 py-2 text-[12px] font-semibold text-text-muted hover:border-brand-700/50 hover:text-brand-700 md:min-h-0"
        >
          <Plus className="h-3.5 w-3.5" /> Tambah Field
        </button>
      </div>
      <p className="mt-1 text-[11px] leading-snug text-text-muted">{hint}</p>
    </div>
  );
}

// StepPropertiesFields edits the inspector properties of one step draft.
export function StepPropertiesFields({
  draft,
  agents,
  allDrafts,
  onChange,
  idPrefix,
  expressionContext,
}: {
  draft: StepDraft;
  agents: Agent[];
  allDrafts?: StepDraft[];
  onChange: (next: StepDraft) => void;
  idPrefix: string;
  expressionContext?: ExpressionContext;
}) {
  const exprContext: ExpressionContext = expressionContext ?? {
    stepKeys: (allDrafts ?? []).filter((d) => d.step_key !== draft.step_key).map((d) => d.step_key),
    sample: { input: { prompt: "Contoh input run" }, stepResults: {} },
  };
  const selectedAgent = agents.find((a) => a.id === draft.agent_id);
  const accountLabel = selectedAgent?.account_label || draft.account_label;
  const others = (allDrafts ?? []).filter((d) => d.step_key !== draft.step_key);
  const conditions = others.filter((d) => d.kind === "condition");
  return (
    <div className="space-y-3">
      {draft.kind === "agent" && (
        <>
          <div>
            <label htmlFor={`${idPrefix}-agent`} className={labelCls}>Muse Agent</label>
            <select
              id={`${idPrefix}-agent`}
              value={draft.agent_id}
              onChange={(e) => {
                const agent = agents.find((a) => a.id === e.target.value);
                onChange({
                  ...draft,
                  agent_id: e.target.value,
                  agent_name: agent?.display_name ?? "",
                  account_label: agent?.account_label ?? "",
                });
              }}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="">— pilih agent</option>
              {agents.map((a) => (
                <option key={a.id} value={a.id}>{a.display_name}</option>
              ))}
            </select>
          </div>
          <div>
            <span className={labelCls}>Assigned Account</span>
            <p className="flex h-10 items-center rounded-md bg-surface-muted/70 px-3 text-[13px] text-text">
              {accountLabel || "Belum terikat akun primary"}
            </p>
          </div>
        </>
      )}
      {draft.kind === "approval" && (
        <p className="rounded-md bg-warning/10 px-2.5 py-2 text-[12px] leading-snug text-text">
          Approval Gate: run berhenti di langkah ini sampai manusia menyetujui
          di halaman Approvals.
        </p>
      )}
      {draft.kind === "mcp" && (
        <>
          <div>
            <label htmlFor={`${idPrefix}-policy-agent`} className={labelCls}>Agent Pemilik Policy</label>
            <select
              id={`${idPrefix}-policy-agent`}
              value={draft.agent_id}
              onChange={(e) => {
                const agent = agents.find((a) => a.id === e.target.value);
                onChange({ ...draft, agent_id: e.target.value, agent_name: agent?.display_name ?? "" });
              }}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="">— pilih agent</option>
              {agents.map((a) => (
                <option key={a.id} value={a.id}>{a.display_name}</option>
              ))}
            </select>
            <p className="mt-1 text-[12px] leading-snug text-text-muted">
              Tool hanya jalan bila terikat dan aktif pada versi terpublish agent ini;
              approval dan limit binding agent berlaku.
            </p>
          </div>
          <McpTargetFields draft={draft} onChange={onChange} idPrefix={idPrefix} />
          <MappingEditor
            draft={draft}
            configKey="arguments"
            label="Argumen Tool"
            hint={"Nilai mendukung ekspresi {{input}}, {{previous_result}}, dan {{step.<key>.result.field}}. Hasil tool tersedia sebagai {{step." + draft.step_key + ".result}}."}
            onChange={onChange}
            idPrefix={idPrefix}
            expressionContext={exprContext}
          />
        </>
      )}
      {draft.kind === "adapter" && (
        <>
          <div>
            <label htmlFor={`${idPrefix}-platform`} className={labelCls}>Platform Tujuan</label>
            <select
              id={`${idPrefix}-platform`}
              value={configStr(draft, "platform") || "threads"}
              onChange={(e) => onChange(withConfig(draft, { platform: e.target.value }))}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="threads">Threads</option>
              <option value="instagram">Instagram</option>
              <option value="facebook">Facebook</option>
            </select>
          </div>
          <div>
            <label htmlFor={`${idPrefix}-policy-agent`} className={labelCls}>Agent Pemilik Policy</label>
            <select
              id={`${idPrefix}-policy-agent`}
              value={draft.agent_id}
              onChange={(e) => {
                const agent = agents.find((a) => a.id === e.target.value);
                onChange({ ...draft, agent_id: e.target.value, agent_name: agent?.display_name ?? "" });
              }}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="">— pilih agent</option>
              {agents.map((a) => (
                <option key={a.id} value={a.id}>{a.display_name}</option>
              ))}
            </select>
            <p className="mt-1 text-[12px] leading-snug text-text-muted">
              Tool hanya jalan bila terikat dan aktif pada versi terpublish agent ini;
              approval dan limit binding agent berlaku.
            </p>
          </div>
          <McpTargetFields draft={draft} onChange={onChange} idPrefix={idPrefix} />
          <MappingEditor
            draft={draft}
            configKey="payload_mapping"
            label="Mapping Payload"
            hint="Petakan hasil step sebelumnya ke payload platform, mis. field text = {{step.naskah.result}}. Field platform ditambahkan otomatis."
            onChange={onChange}
            idPrefix={idPrefix}
            expressionContext={exprContext}
          />
        </>
      )}
      {draft.kind === "condition" && (
        <>
          <div>
            <label htmlFor={`${idPrefix}-cond-source`} className={labelCls}>Step Sumber</label>
            <select
              id={`${idPrefix}-cond-source`}
              value={configStr(draft, "source_step")}
              onChange={(e) => onChange(withConfig(draft, { source_step: e.target.value }))}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="">— pilih step sebelumnya</option>
              {others.map((d) => (
                <option key={d.step_key} value={d.step_key}>{d.name} ({d.step_key})</option>
              ))}
            </select>
            <p className="mt-1 text-[11px] text-text-muted">
              Node kondisi harus bergantung (langsung/tidak langsung) pada step sumber.
            </p>
          </div>
          <div className="grid gap-2 min-[560px]:grid-cols-2">
            <div>
              <label htmlFor={`${idPrefix}-cond-op`} className={labelCls}>Operator</label>
              <select
                id={`${idPrefix}-cond-op`}
                value={configStr(draft, "operator") || "contains"}
                onChange={(e) => onChange(withConfig(draft, { operator: e.target.value }))}
                className={`${inputCls} cursor-pointer`}
              >
                <option value="contains">Hasil mengandung teks</option>
                <option value="not_contains">Hasil tidak mengandung</option>
                <option value="equals">Hasil sama persis</option>
                <option value="not_equals">Hasil tidak sama</option>
                <option value="status_equals">Status step sama</option>
                <option value="greater_than">Hasil angka &gt; nilai</option>
                <option value="less_than">Hasil angka &lt; nilai</option>
                <option value="exists">Hasil tidak kosong</option>
              </select>
            </div>
            <div>
              <label htmlFor={`${idPrefix}-cond-value`} className={labelCls}>Nilai (boleh ekspresi)</label>
              <ExpressionEditor
                id={`${idPrefix}-cond-value`}
                value={configStr(draft, "value")}
                rows={2}
                context={exprContext}
                placeholder="mis. lulus atau {{input.payload.target}}"
                onChange={(text) => onChange(withConfig(draft, { value: text }))}
              />
            </div>
          </div>
          <div className="grid gap-2 min-[560px]:grid-cols-2">
            <div>
              <label htmlFor={`${idPrefix}-loop-target`} className={labelCls}>QA Loop: Ulangi Step</label>
              <select
                id={`${idPrefix}-loop-target`}
                value={configStr(draft, "loop_target")}
                onChange={(e) => onChange(withConfig(draft, { loop_target: e.target.value }))}
                className={`${inputCls} cursor-pointer`}
              >
                <option value="">— tanpa loop</option>
                {others.map((d) => (
                  <option key={d.step_key} value={d.step_key}>{d.name} ({d.step_key})</option>
                ))}
              </select>
            </div>
            <div>
              <label htmlFor={`${idPrefix}-loop-max`} className={labelCls}>Maks Iterasi Loop</label>
              <input
                id={`${idPrefix}-loop-max`}
                type="number"
                min={1}
                max={10}
                value={Number(draft.config?.max_iterations ?? 2)}
                onChange={(e) => onChange(withConfig(draft, { max_iterations: Number(e.target.value) }))}
                className={inputCls}
              />
            </div>
          </div>
          <p className="rounded-md bg-surface-muted/60 px-2.5 py-2 text-[11px] leading-snug text-text-muted">
            Cabang benar/salah: tandai node lain sebagai cabang node ini di
            propertinya; cabang yang kalah dilewati (skipped). Dengan QA loop,
            step target diulang saat kondisi salah sampai benar atau maks iterasi.
          </p>
        </>
      )}
      {conditions.length > 0 && draft.kind !== "condition" && (
        <div className="grid gap-2 min-[560px]:grid-cols-2">
          <div>
            <label htmlFor={`${idPrefix}-branch-of`} className={labelCls}>Cabang dari Kondisi</label>
            <select
              id={`${idPrefix}-branch-of`}
              value={configStr(draft, "branch_of")}
              onChange={(e) => onChange(withConfig(draft, {
                branch_of: e.target.value,
                branch: configStr(draft, "branch") || "true",
              }))}
              className={`${inputCls} cursor-pointer`}
            >
              <option value="">— bukan cabang</option>
              {conditions.map((d) => (
                <option key={d.step_key} value={d.step_key}>{d.name}</option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor={`${idPrefix}-branch`} className={labelCls}>Jalan Saat Kondisi</label>
            <select
              id={`${idPrefix}-branch`}
              value={configStr(draft, "branch") || "true"}
              disabled={!configStr(draft, "branch_of")}
              onChange={(e) => onChange(withConfig(draft, { branch: e.target.value }))}
              className={`${inputCls} cursor-pointer disabled:cursor-not-allowed disabled:opacity-50`}
            >
              <option value="true">Benar (true)</option>
              <option value="false">Salah (false)</option>
            </select>
          </div>
        </div>
      )}
      <div className="grid gap-2 min-[560px]:grid-cols-2">
        <div>
          <label htmlFor={`${idPrefix}-timeout`} className={labelCls}>Timeout (detik)</label>
          <input
            id={`${idPrefix}-timeout`}
            type="number"
            min={0}
            max={86400}
            value={draft.timeout_seconds}
            onChange={(e) => onChange({ ...draft, timeout_seconds: Number(e.target.value) })}
            className={inputCls}
          />
          <p className="mt-0.5 text-[10px] text-text-muted">0 = tanpa timeout</p>
        </div>
        <div>
          <label htmlFor={`${idPrefix}-retry`} className={labelCls}>Max Retry</label>
          <input
            id={`${idPrefix}-retry`}
            type="number"
            min={0}
            max={10}
            value={draft.max_retry}
            onChange={(e) => onChange({ ...draft, max_retry: Number(e.target.value) })}
            className={inputCls}
          />
        </div>
      </div>
      <div>
        <label htmlFor={`${idPrefix}-backoff`} className={labelCls}>Retry Backoff Dasar (detik)</label>
        <input
          id={`${idPrefix}-backoff`}
          type="number"
          min={0}
          max={3600}
          value={draft.retry_backoff_seconds}
          onChange={(e) => onChange({ ...draft, retry_backoff_seconds: Number(e.target.value) })}
          className={inputCls}
        />
        <p className="mt-0.5 text-[10px] text-text-muted">
          Jeda antar attempt retry, berlipat dua tiap attempt (maks 1 jam). 0 = langsung.
        </p>
      </div>
      <div>
        <label htmlFor={`${idPrefix}-artifact`} className={labelCls}>Output Artifact</label>
        <input
          id={`${idPrefix}-artifact`}
          value={draft.output_artifact}
          onChange={(e) => onChange({ ...draft, output_artifact: e.target.value })}
          placeholder="mis. research_brief.json"
          className={`${inputCls} font-mono`}
        />
      </div>
      <div>
        <label htmlFor={`${idPrefix}-onerror`} className={labelCls}>Saat Gagal (On Error)</label>
        <select
          id={`${idPrefix}-onerror`}
          value={draft.on_error}
          onChange={(e) => onChange({ ...draft, on_error: e.target.value })}
          className={`${inputCls} cursor-pointer`}
        >
          <option value="stop">Stop — gagalkan workflow</option>
          <option value="continue">Continue — lanjut ke step berikut</option>
          <option value="escalate">Eskalasi — jalankan node penolong</option>
        </select>
      </div>
      {draft.on_error === "escalate" && (
        <div>
          <label htmlFor={`${idPrefix}-escalate-to`} className={labelCls}>Node Eskalasi</label>
          <select
            id={`${idPrefix}-escalate-to`}
            value={draft.escalate_to}
            onChange={(e) => onChange({ ...draft, escalate_to: e.target.value })}
            className={`${inputCls} cursor-pointer`}
          >
            <option value="">— pilih node penolong</option>
            {others.map((d) => (
              <option key={d.step_key} value={d.step_key}>{d.name} ({d.step_key})</option>
            ))}
          </select>
          <p className="mt-1 text-[11px] leading-snug text-text-muted">
            Node penolong hanya jalan bila node ini gagal setelah retry habis;
            bila node ini sukses, penolong dilewati.
          </p>
        </div>
      )}
    </div>
  );
}
