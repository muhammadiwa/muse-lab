import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { api, type Agent, type Workflow, type WorkflowRun } from "../lib/api";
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
  const cls = label === "Aktif"
    ? "bg-brand-100 text-brand-800"
    : label === "Terjadwal"
      ? "bg-warning/15 text-warning"
      : "bg-surface-muted text-text-muted";
  const dot = label === "Aktif" ? "bg-brand-700" : label === "Terjadwal" ? "bg-warning" : "bg-text-muted";
  return (
    <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ${cls}`}>
      <span className={`h-1.5 w-1.5 rounded-full ${dot}`} />
      {label}
    </span>
  );
}

export function agentNames(wf: Workflow): string {
  const names: string[] = [];
  for (const st of wf.steps) {
    const name = st.kind === "approval" ? "QA Gate" : st.agent_name;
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
      agent_id: s.kind === "approval" ? "" : s.agent_id,
      prompt_template: s.prompt_template.trim(),
      depends_on: s.depends_on,
      timeout_seconds: s.timeout_seconds,
      max_retry: s.max_retry,
      on_error: s.on_error,
      output_artifact: s.output_artifact.trim(),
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
  "h-10 w-full rounded-md border border-border bg-surface px-3 text-[13px] text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20";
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
        </select>
        <p className="mt-1 text-[11px] leading-snug text-text-muted">
          Trigger hanya menjalankan workflow berstatus Aktif (published).
          GitHub Issue Trigger belum tersedia.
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
            <div className="grid grid-cols-2 gap-2">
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
                  className="shrink-0 cursor-pointer rounded-md border border-border bg-surface p-1.5 text-text-muted hover:text-text"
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
        <Button loading={busy} onClick={() => void save(false)} className="h-10 flex-1 text-[13px]">
          Simpan Trigger
        </Button>
        {type === "webhook" && workflow.trigger?.webhook_secret_hint && (
          <Button variant="secondary" loading={busy} onClick={() => void save(true)} className="h-10 text-[13px]">
            Rotasi Secret
          </Button>
        )}
      </div>
    </div>
  );
}

// StepPropertiesFields edits the inspector properties of one step draft.
export function StepPropertiesFields({
  draft,
  agents,
  onChange,
  idPrefix,
}: {
  draft: StepDraft;
  agents: Agent[];
  onChange: (next: StepDraft) => void;
  idPrefix: string;
}) {
  const selectedAgent = agents.find((a) => a.id === draft.agent_id);
  const accountLabel = selectedAgent?.account_label || draft.account_label;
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
      <div className="grid grid-cols-2 gap-2">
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
        </select>
      </div>
    </div>
  );
}
