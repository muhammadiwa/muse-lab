import { useCallback, useEffect, useState } from "react";
import { BarChart3 } from "lucide-react";
import { api, type AnalyticsSummary } from "../lib/api";
import { useSession } from "../lib/session";
import { Card, HeroBand, StatusPill } from "../components/ui";

function fmtNum(v: number | null | undefined, suffix = ""): string {
  if (v === null || v === undefined) return "—";
  return `${Math.round(v * 10) / 10}${suffix}`;
}

function statusEntries(m: Record<string, number>): [string, number][] {
  return Object.entries(m).sort((a, b) => b[1] - a[1]);
}

export function Analytics() {
  const { workspace } = useSession();
  const [days, setDays] = useState(30);
  const [data, setData] = useState<AnalyticsSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      setData(await api.get<AnalyticsSummary>(`/analytics/summary?days=${days}`));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat analytics");
    } finally {
      setLoading(false);
    }
  }, [workspace, days]);

  useEffect(() => { void load(); }, [load]);

  const maxDaily = data ? Math.max(1, ...data.runs.daily.map((d) => d.succeeded + d.failed + d.other)) : 1;

  return (
    <div>
      <HeroBand
        title="Analytics"
        description="Pemakaian workspace dari data nyata: akun & kuota, agent, run sukses/gagal, workflow, invokasi MCP, dan persetujuan."
        actions={
          <div className="flex gap-1" role="group" aria-label="Rentang hari">
            {[7, 30, 90].map((d) => (
              <button key={d} type="button" onClick={() => setDays(d)}
                className={`cursor-pointer rounded-full px-3 py-1.5 text-[13px] font-semibold transition-colors ${days === d ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
                {d} hari
              </button>
            ))}
          </div>
        }
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      {loading && !data ? (
        <Card className="py-12 text-center text-sm text-text-muted">Memuat analytics…</Card>
      ) : !data ? (
        <Card className="py-12 text-center text-sm text-text-muted">
          <BarChart3 className="mx-auto mb-2 h-6 w-6 text-text-muted" /> Data analytics belum tersedia.
        </Card>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <StatCard label="Akun" value={String(data.accounts.total)}
              sub={`${data.accounts.by_status.connected ?? 0} terhubung · rata-rata kuota ${fmtNum(data.accounts.avg_quota_percent, "%")}`} />
            <StatCard label="Agent" value={String(data.agents.total)}
              sub={statusEntries(data.agents.by_status).map(([s, n]) => `${n} ${s}`).join(" · ") || "belum ada agent"} />
            <StatCard label={`Run (${data.days} hari)`} value={String(data.runs.total)}
              sub={`${data.runs.by_status.succeeded ?? 0} sukses · ${data.runs.by_status.failed ?? 0} gagal · rate ${fmtNum(data.runs.success_rate_percent, "%")}`} />
            <StatCard label="Persetujuan Menunggu" value={String(data.approvals.pending)}
              sub={`${data.workflows.published}/${data.workflows.total} workflow published · ${data.mcp.invocations_total} invokasi MCP`} />
          </div>

          <div className="mt-4 grid gap-4 lg:grid-cols-2">
            <Card>
              <h2 className="mb-1 text-[13px] font-bold uppercase tracking-wide text-text-muted">Run per Hari</h2>
              <p className="mb-3 text-[12px] text-text-muted">
                <span className="mr-3"><span className="mr-1 inline-block h-2 w-2 rounded-sm bg-brand-700" />Sukses</span>
                <span className="mr-3"><span className="mr-1 inline-block h-2 w-2 rounded-sm bg-danger" />Gagal</span>
                <span><span className="mr-1 inline-block h-2 w-2 rounded-sm bg-text-muted/40" />Lainnya</span>
              </p>
              <svg viewBox={`0 0 ${Math.max(data.runs.daily.length * 18, 180)} 140`} className="w-full" role="img" aria-label="Grafik run per hari">
                {data.runs.daily.map((d, i) => {
                  const x = i * 18 + 2;
                  const hS = (d.succeeded / maxDaily) * 110;
                  const hF = (d.failed / maxDaily) * 110;
                  const hO = (d.other / maxDaily) * 110;
                  return (
                    <g key={d.day}>
                      <title>{`${d.day}: ${d.succeeded} sukses, ${d.failed} gagal, ${d.other} lainnya`}</title>
                      <rect x={x} y={120 - hS} width="12" height={hS} rx="2" fill="#078443" />
                      <rect x={x} y={120 - hS - hF} width="12" height={hF} rx="2" fill="#dc2626" />
                      <rect x={x} y={120 - hS - hF - hO} width="12" height={hO} rx="2" fill="#9ca3af" opacity="0.6" />
                      {(i % Math.ceil(data.runs.daily.length / 7) === 0 || i === data.runs.daily.length - 1) && (
                        <text x={x + 6} y="136" textAnchor="middle" fontSize="8" fill="#6b7280">{d.day.slice(5)}</text>
                      )}
                    </g>
                  );
                })}
                <line x1="0" y1="120" x2={Math.max(data.runs.daily.length * 18, 180)} y2="120" stroke="#e5e7eb" />
              </svg>
              <p className="mt-2 text-[12px] text-text-muted">
                {data.runs.tasks_total} task dibuat · durasi run rata-rata {fmtNum(data.runs.avg_duration_seconds, " dtk")}
              </p>
            </Card>

            <Card>
              <h2 className="mb-3 text-[13px] font-bold uppercase tracking-wide text-text-muted">Status Run & Workflow</h2>
              <StatusBars title="Task run" entries={statusEntries(data.runs.by_status)} />
              <StatusBars title="Workflow run" entries={statusEntries(data.workflows.runs_by_status)} />
              <StatusBars title="Persetujuan" entries={statusEntries(data.approvals.by_status)} />
              <p className="mt-3 text-[12px] text-text-muted">
                {data.rooms.total} room · {data.rooms.messages} pesan dalam rentang ini.
              </p>
            </Card>
          </div>

          <div className="mt-4 grid gap-4 lg:grid-cols-2">
            <Card className="overflow-x-auto p-0">
              <h2 className="px-4 pt-4 text-[13px] font-bold uppercase tracking-wide text-text-muted">Run per Agent</h2>
              {data.runs.by_agent.length === 0 ? (
                <p className="px-4 py-6 text-sm text-text-muted">Belum ada agent.</p>
              ) : (
                <table className="mt-2 w-full text-left text-sm">
                  <thead className="border-y border-border text-[11px] uppercase text-text-muted"><tr>
                    <th className="px-4 py-2.5">Agent</th><th className="px-4 py-2.5">Total</th>
                    <th className="px-4 py-2.5">Sukses</th><th className="px-4 py-2.5">Gagal</th>
                  </tr></thead>
                  <tbody>
                    {data.runs.by_agent.map((a) => (
                      <tr key={a.agent_id} className="border-b border-border last:border-0">
                        <td className="px-4 py-2.5 font-semibold text-text">{a.agent_name}</td>
                        <td className="px-4 py-2.5 text-text-muted">{a.total}</td>
                        <td className="px-4 py-2.5 text-brand-800">{a.succeeded}</td>
                        <td className="px-4 py-2.5 text-danger">{a.failed}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </Card>

            <Card className="overflow-x-auto p-0">
              <h2 className="px-4 pt-4 text-[13px] font-bold uppercase tracking-wide text-text-muted">Akun & Kuota</h2>
              {data.accounts.rows.length === 0 ? (
                <p className="px-4 py-6 text-sm text-text-muted">Belum ada akun terhubung.</p>
              ) : (
                <table className="mt-2 w-full text-left text-sm">
                  <thead className="border-y border-border text-[11px] uppercase text-text-muted"><tr>
                    <th className="px-4 py-2.5">Akun</th><th className="px-4 py-2.5">Status</th>
                    <th className="px-4 py-2.5">Kuota</th><th className="px-4 py-2.5">Agent</th>
                  </tr></thead>
                  <tbody>
                    {data.accounts.rows.map((a) => (
                      <tr key={a.account_id} className="border-b border-border last:border-0">
                        <td className="px-4 py-2.5">
                          <span className="font-semibold text-text">{a.label}</span>
                          <span className="block text-[11px] text-text-muted">{a.provider_key}</span>
                        </td>
                        <td className="px-4 py-2.5"><StatusPill status={a.status} /></td>
                        <td className="px-4 py-2.5">
                          {a.quota_percent === null ? <span className="text-text-muted">—</span> : (
                            <span className="flex items-center gap-2">
                              <span className="h-1.5 w-16 overflow-hidden rounded-full bg-surface-muted">
                                <span className={`block h-full rounded-full ${a.quota_percent >= 80 ? "bg-danger" : "bg-brand-700"}`}
                                  style={{ width: `${Math.min(100, a.quota_percent)}%` }} />
                              </span>
                              <span className="text-[12px] text-text-muted">{fmtNum(a.quota_percent, "%")}</span>
                            </span>
                          )}
                        </td>
                        <td className="px-4 py-2.5 text-text-muted">{a.bound_agents}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              <p className="px-4 py-3 text-[12px] text-text-muted">
                {data.accounts.near_limit} akun mendekati batas kuota (≥80%).
              </p>
            </Card>
          </div>

          <Card className="mt-4 overflow-x-auto p-0">
            <h2 className="px-4 pt-4 text-[13px] font-bold uppercase tracking-wide text-text-muted">
              Invokasi MCP Teratas
            </h2>
            <p className="px-4 pt-1 text-[12px] text-text-muted">
              {data.mcp.servers_total} server · {data.mcp.invocations_total} invokasi · {data.mcp.violations} pelanggaran policy dalam rentang ini.
            </p>
            {data.mcp.top_tools.length === 0 ? (
              <p className="px-4 py-6 text-sm text-text-muted">Belum ada invokasi tool MCP dalam rentang ini.</p>
            ) : (
              <table className="mt-2 w-full text-left text-sm">
                <thead className="border-y border-border text-[11px] uppercase text-text-muted"><tr>
                  <th className="px-4 py-2.5">Tool</th><th className="px-4 py-2.5">Total</th>
                  <th className="px-4 py-2.5">Sukses</th><th className="px-4 py-2.5">Gagal</th><th className="px-4 py-2.5">Ditolak</th>
                </tr></thead>
                <tbody>
                  {data.mcp.top_tools.map((t) => (
                    <tr key={t.tool_name} className="border-b border-border last:border-0">
                      <td className="break-all px-4 py-2.5 font-mono text-[12px] text-text md:text-[13px]">{t.tool_name}</td>
                      <td className="px-4 py-2.5 text-text-muted">{t.total}</td>
                      <td className="px-4 py-2.5 text-brand-800">{t.succeeded}</td>
                      <td className="px-4 py-2.5 text-danger">{t.failed}</td>
                      <td className="px-4 py-2.5 text-text-muted">{t.denied}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </Card>
        </>
      )}
    </div>
  );
}

function StatCard({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <Card>
      <p className="text-[12px] font-bold uppercase tracking-wide text-text-muted">{label}</p>
      <p className="mt-1 text-[28px] font-extrabold leading-none text-text">{value}</p>
      <p className="mt-1.5 text-[12px] capitalize text-text-muted">{sub}</p>
    </Card>
  );
}

function StatusBars({ title, entries }: { title: string; entries: [string, number][] }) {
  const total = entries.reduce((s, [, n]) => s + n, 0);
  return (
    <div className="mb-4 last:mb-0">
      <p className="mb-1.5 text-[12px] font-semibold text-text">{title} <span className="font-normal text-text-muted">({total})</span></p>
      {entries.length === 0 ? (
        <p className="text-[12px] text-text-muted">Belum ada data dalam rentang ini.</p>
      ) : (
        <div className="space-y-1.5">
          {entries.map(([status, n]) => (
            <div key={status} className="flex items-center gap-2 text-[12px]">
              <span className="w-28 shrink-0 capitalize text-text-muted">{status.replace(/_/g, " ")}</span>
              <span className="h-2 flex-1 overflow-hidden rounded-full bg-surface-muted">
                <span className={`block h-full rounded-full ${status === "succeeded" || status === "approved" ? "bg-brand-700" : status === "failed" || status === "rejected" ? "bg-danger" : "bg-warning"}`}
                  style={{ width: `${total ? (n / total) * 100 : 0}%` }} />
              </span>
              <span className="w-8 text-right font-semibold text-text">{n}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
