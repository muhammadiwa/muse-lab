import { useCallback, useEffect, useMemo, useState } from "react";
import { Download, ListTodo, Play, Plus, RotateCcw, Search, Square } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import {
  api, downloadFile, type Agent, type AgentTaskEntry, type RunEventRow, type Task, type TaskRun,
} from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Input, Modal, Pagination, StatusPill } from "../components/ui";

const PAGE_SIZE = 10;
const TERMINAL_RUN = new Set(["succeeded", "failed", "cancelled"]);

interface TaskRow extends AgentTaskEntry {
  agent_id: string;
  agent_name: string;
}

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

export function Tasks() {
  const { workspace } = useSession();
  const [searchParams] = useSearchParams();
  const deepLinkTaskId = searchParams.get("task");
  const [agents, setAgents] = useState<Agent[]>([]);
  const [rows, setRows] = useState<TaskRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);

  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState({ agentId: "", title: "", description: "", prompt: "" });
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");

  const [detail, setDetail] = useState<TaskRow | null>(null);
  const [task, setTask] = useState<Task | null>(null);
  const [runs, setRuns] = useState<TaskRun[]>([]);
  const [events, setEvents] = useState<Record<string, RunEventRow[]>>({});
  const [detailLoading, setDetailLoading] = useState(false);
  const [actionError, setActionError] = useState("");

  // There is no workspace-wide task list endpoint yet; tasks are listed
  // per agent, so aggregate across agents client-side.
  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      const { agents: list } = await api.get<{ agents: Agent[] }>("/agents?per_page=100");
      setAgents(list);
      const perAgent = await Promise.all(list.map(async (a) => {
        const r = await api.get<{ tasks: AgentTaskEntry[] }>(`/agents/${a.id}/tasks?per_page=100`).catch(() => ({ tasks: [] }));
        return r.tasks.map((t) => ({ ...t, agent_id: a.id, agent_name: a.display_name }));
      }));
      const merged = perAgent.flat().sort((x, y) => Date.parse(y.created_at) - Date.parse(x.created_at));
      setRows(merged);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat task");
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  useEffect(() => { void load(); }, [load]);

  // Search deep-link (M8-A): /tasks?task=<id> opens that task's detail.
  useEffect(() => {
    if (!deepLinkTaskId || loading) return;
    const row = rows.find((r) => r.id === deepLinkTaskId);
    if (row && detail?.id !== row.id) {
      setDetail(row);
      setTask(null);
      setRuns([]);
      setEvents({});
      void loadDetail(row);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [deepLinkTaskId, loading, rows]);
  useEffect(() => { setPage(1); }, [status, query]);

  const statuses = useMemo(() => [...new Set(rows.map((r) => r.status))].sort(), [rows]);
  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return rows.filter((r) =>
      (status === "all" || r.status === status) &&
      (q === "" || r.title.toLowerCase().includes(q) || r.agent_name.toLowerCase().includes(q)));
  }, [rows, status, query]);
  const pageCount = Math.max(1, Math.ceil(visible.length / PAGE_SIZE));
  const pageItems = visible.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  const runnableAgents = agents.filter((a) => a.active_version_id);

  async function createTask(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setFormError("");
    try {
      await api.post("/tasks", {
        agent_id: form.agentId,
        title: form.title.trim() || undefined,
        description: form.description.trim() || undefined,
        input: form.prompt.trim() ? { prompt: form.prompt.trim() } : undefined,
      });
      setCreateOpen(false);
      setForm({ agentId: "", title: "", description: "", prompt: "" });
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Gagal membuat task");
    } finally {
      setSaving(false);
    }
  }

  const loadDetail = useCallback(async (row: TaskRow) => {
    setDetailLoading(true);
    setActionError("");
    try {
      const [t, r] = await Promise.all([
        api.get<Task>(`/tasks/${row.id}`),
        api.get<{ runs: TaskRun[] }>(`/tasks/${row.id}/runs?per_page=50`),
      ]);
      setTask(t);
      setRuns([...r.runs].sort((x, y) => y.run_no - x.run_no));
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Gagal memuat detail task");
    } finally {
      setDetailLoading(false);
    }
  }, []);

  function openDetail(row: TaskRow) {
    setDetail(row);
    setTask(null);
    setRuns([]);
    setEvents({});
    void loadDetail(row);
  }

  async function toggleEvents(run: TaskRun) {
    if (events[run.id]) {
      setEvents((prev) => { const n = { ...prev }; delete n[run.id]; return n; });
      return;
    }
    try {
      const r = await api.get<{ events: RunEventRow[] }>(`/runs/${run.id}/events`);
      setEvents((prev) => ({ ...prev, [run.id]: r.events }));
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Gagal memuat event run");
    }
  }

  async function runAction(fn: () => Promise<unknown>) {
    if (!detail) return;
    setActionError("");
    try {
      await fn();
      await loadDetail(detail);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Aksi gagal");
    }
  }

  return (
    <div>
      <HeroBand
        title="Tasks & Runs"
        description="Task yang ditugaskan ke agent beserta riwayat run-nya. Buat task baru atau jalankan ulang dari detail."
        actions={<Button onClick={() => { setFormError(""); setCreateOpen(true); }}><Plus className="h-4 w-4" /> Buat Task</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-2">
          <Pill active={status === "all"} onClick={() => setStatus("all")}>Semua ({rows.length})</Pill>
          {statuses.map((s) => (
            <Pill key={s} active={status === s} onClick={() => setStatus(s)}>
              <span className="capitalize">{s.replace(/_/g, " ")}</span> ({rows.filter((r) => r.status === s).length})
            </Pill>
          ))}
        </div>
        <label className="flex min-h-[48px] w-full items-center gap-2 rounded-full border border-border bg-surface px-3.5 md:min-h-0 md:w-auto md:py-2">
          <Search className="h-4 w-4 shrink-0 text-text-muted" />
          <input
            value={query} onChange={(e) => setQuery(e.target.value)}
            placeholder="Cari task atau agent…" aria-label="Cari task"
            className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none md:w-48 md:text-[13px]"
          />
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat task…</Card>
      ) : visible.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <ListTodo className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {rows.length === 0
            ? agents.length === 0
              ? "Belum ada agent, jadi belum ada task. Buat agent terlebih dahulu."
              : "Belum ada task. Klik \"Buat Task\" untuk menugaskan agent."
            : "Tidak ada task yang cocok dengan filter saat ini."}
        </Card>
      ) : (
        <>
        <ul className="mt-4 flex flex-col gap-3 md:hidden">
          {pageItems.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                onClick={() => openDetail(r)}
                aria-label={`Detail task ${r.title}`}
                className="w-full cursor-pointer rounded-lg border border-border bg-surface p-4 text-left shadow-card focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
              >
                <span className="flex items-start justify-between gap-3">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[15px] font-bold text-text">{r.title}</span>
                    <span className="block text-[12px] capitalize text-text-muted">{r.execution_mode.replace(/_/g, " ")} · {r.agent_name}</span>
                  </span>
                  <StatusPill status={r.status} />
                </span>
                <span className="mt-2 block text-[12px] text-text-muted">
                  {r.run_count} run{r.latest_run_status ? ` · terakhir ${r.latest_run_status.replace(/_/g, " ")}` : ""} · {fmtDate(r.created_at)}
                </span>
              </button>
            </li>
          ))}
        </ul>
        <Card className="mt-4 hidden overflow-x-auto p-0 md:block">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-3">Task</th><th className="px-4 py-3">Agent</th><th className="px-4 py-3">Status</th><th className="px-4 py-3">Run</th><th className="px-4 py-3">Dibuat</th>
            </tr></thead>
            <tbody>
              {pageItems.map((r) => (
                <tr key={r.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                  <td className="px-4 py-3">
                    <button type="button" onClick={() => openDetail(r)} className="cursor-pointer text-left">
                      <p className="font-semibold text-text hover:text-brand-700">{r.title}</p>
                      <p className="text-[11px] capitalize text-text-muted">{r.execution_mode.replace(/_/g, " ")}</p>
                    </button>
                  </td>
                  <td className="px-4 py-3 text-text-muted">{r.agent_name}</td>
                  <td className="px-4 py-3"><StatusPill status={r.status} /></td>
                  <td className="px-4 py-3 text-text-muted">
                    {r.run_count} run{r.latest_run_status ? <> · terakhir <span className="capitalize">{r.latest_run_status.replace(/_/g, " ")}</span></> : ""}
                  </td>
                  <td className="whitespace-nowrap px-4 py-3 text-[13px] text-text-muted">{fmtDate(r.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        </>
      )}

      {visible.length > 0 && (
        <div className="mt-5">
          <Pagination page={Math.min(page, pageCount)} pageCount={pageCount} total={visible.length} noun="task" pageSize={PAGE_SIZE} onPage={setPage} />
        </div>
      )}

      <Modal open={createOpen} title="Buat Task" onClose={() => setCreateOpen(false)}>
        {runnableAgents.length === 0 ? (
          <p className="text-sm text-text-muted">
            Belum ada agent dengan versi terpublish. Publish versi agent terlebih dahulu agar bisa menerima task.
          </p>
        ) : (
          <form onSubmit={createTask} className="space-y-3">
            {formError && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">{formError}</p>}
            <div>
              <label htmlFor="task-agent" className="mb-0.5 block text-[13px] font-semibold text-text">Agent</label>
              <select
                id="task-agent" required value={form.agentId}
                onChange={(e) => setForm((f) => ({ ...f, agentId: e.target.value }))}
                className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              >
                <option value="">— pilih agent</option>
                {runnableAgents.map((a) => <option key={a.id} value={a.id}>{a.display_name}</option>)}
              </select>
            </div>
            <Input id="task-title" label="Judul" value={form.title} onChange={(v) => setForm((f) => ({ ...f, title: v }))} placeholder="Judul task (opsional)" />
            <Input id="task-description" label="Deskripsi" value={form.description} onChange={(v) => setForm((f) => ({ ...f, description: v }))} placeholder="Konteks tambahan (opsional)" />
            <div>
              <label htmlFor="task-prompt" className="mb-0.5 block text-[13px] font-semibold text-text">Prompt</label>
              <textarea
                id="task-prompt" value={form.prompt} onChange={(e) => setForm((f) => ({ ...f, prompt: e.target.value }))} rows={4}
                placeholder="Instruksi untuk agent…"
                className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
            </div>
            <div className="flex gap-2 pt-1">
              <Button type="submit" loading={saving} className="flex-1">Buat & Jalankan</Button>
              <Button variant="secondary" onClick={() => setCreateOpen(false)}>Batal</Button>
            </div>
          </form>
        )}
      </Modal>

      <Modal open={detail !== null} title={detail?.title ?? "Detail Task"} onClose={() => setDetail(null)}>
        {detail && (
          <div className="space-y-3">
            {actionError && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">{actionError}</p>}
            <div className="flex flex-wrap items-center gap-2 text-[12px] text-text-muted">
              <StatusPill status={task?.status ?? detail.status} />
              <span>Agent {detail.agent_name}</span>
              <span>· dibuat {fmtDate(detail.created_at)}</span>
              {task?.completed_at && <span>· selesai {fmtDate(task.completed_at)}</span>}
            </div>
            {task?.description && <p className="text-sm text-text-muted">{task.description}</p>}
            <div className="flex flex-wrap gap-2">
              <Button variant="secondary" onClick={() => void runAction(() => api.post(`/tasks/${detail.id}/run`, {}))}>
                <Play className="h-4 w-4" /> Jalankan Lagi
              </Button>
              <Button
                variant="secondary"
                onClick={() => void downloadFile(`/tasks/${detail.id}/export?format=md`, "task-percakapan.md")
                  .catch((err) => setActionError(err instanceof Error ? err.message : "Ekspor gagal"))}
              >
                <Download className="h-4 w-4" /> Ekspor Markdown
              </Button>
            </div>

            <h3 className="pt-1 text-[13px] font-bold uppercase tracking-wide text-text-muted">Riwayat Run</h3>
            {detailLoading ? (
              <p className="text-sm text-text-muted">Memuat run…</p>
            ) : runs.length === 0 ? (
              <p className="text-sm text-text-muted">Belum ada run untuk task ini.</p>
            ) : (
              <div className="space-y-2">
                {runs.map((run) => (
                  <div key={run.id} className="rounded-lg border border-border p-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-text">Run #{run.run_no}</span>
                        <StatusPill status={run.status} />
                        <span className="text-[11px] text-text-muted">attempt {run.attempt}</span>
                      </div>
                      <div className="flex gap-1">
                        {!TERMINAL_RUN.has(run.status) && (
                          <IconBtn title="Batalkan run" onClick={() => void runAction(() => api.post(`/runs/${run.id}/cancel`, {}))}>
                            <Square className="h-3.5 w-3.5" />
                          </IconBtn>
                        )}
                        {(run.status === "failed" || run.status === "cancelled") && (
                          <IconBtn title="Coba lagi" onClick={() => void runAction(() => api.post(`/runs/${run.id}/retry`, {}))}>
                            <RotateCcw className="h-3.5 w-3.5" />
                          </IconBtn>
                        )}
                        <button
                          type="button" onClick={() => void toggleEvents(run)}
                          className="flex min-h-[44px] cursor-pointer items-center rounded-lg border border-border px-3 py-1.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text md:min-h-0 md:px-2.5"
                        >
                          {events[run.id] ? "Sembunyikan event" : "Lihat event"}
                        </button>
                      </div>
                    </div>
                    <p className="mt-1 text-[12px] text-text-muted">
                      {run.started_at ? `Mulai ${fmtDate(run.started_at)}` : `Dibuat ${fmtDate(run.created_at)}`}
                      {run.finished_at ? ` · selesai ${fmtDate(run.finished_at)}` : ""}
                      {run.error_code ? ` · error ${run.error_code}` : ""}
                    </p>
                    {run.result_summary && <p className="mt-1 break-words text-[13px] text-text">{run.result_summary}</p>}
                    {events[run.id] && (
                      events[run.id].length === 0 ? (
                        <p className="mt-2 text-[12px] text-text-muted">Tidak ada event tercatat.</p>
                      ) : (
                        <ol className="mt-2 space-y-1 border-t border-border pt-2">
                          {events[run.id].map((ev) => (
                            <li key={ev.sequence_no} className="flex flex-wrap gap-2 text-[12px]">
                              <span className="font-mono text-text-muted">#{ev.sequence_no}</span>
                              {ev.event_type === "account_failover" ? (
                                <span className="font-semibold text-warning">
                                  Failover akun: {String(ev.payload.from_label ?? "")} → {String(ev.payload.to_label ?? "")}
                                  {" "}({String(ev.payload.reason ?? "")})
                                </span>
                              ) : (
                                <span className="font-mono font-semibold text-text">{ev.event_type}</span>
                              )}
                              <span className="text-text-muted">{fmtDate(ev.created_at)}</span>
                            </li>
                          ))}
                        </ol>
                      )
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </Modal>
    </div>
  );
}

function Pill({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-3 md:py-1.5 ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>{children}</button>
  );
}

function IconBtn({ title, onClick, children }: { title: string; onClick?: () => void; children: React.ReactNode }) {
  return (
    <button type="button" title={title} aria-label={title} onClick={onClick} className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text md:h-9 md:w-9">{children}</button>
  );
}
