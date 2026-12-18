import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { ChevronRight, Network, RefreshCw, ShieldCheck, Stamp, User } from "lucide-react";
import { api, type GatewayOverview } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, StatusPill } from "../components/ui";

// Muse Gateway (Stitch 04, adapted to the real modular monolith): every
// number comes from /gateway/overview; unmeasured metrics render "—"
// instead of invented uptime/latency. "Routing Rules" from the design is
// realized as the enforced gateway policy panel (deny-by-default,
// approval gate, egress), because intent-based routing rules do not
// exist in the engine — handoff is room @mention/A2A relay + workflows.

type Tab = "overview" | "agents" | "sessions" | "mcp" | "policy";

const TABS: { key: Tab; label: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "agents", label: "Agent Registry" },
  { key: "sessions", label: "Sessions" },
  { key: "mcp", label: "MCP Connections" },
  { key: "policy", label: "Policy Gateway" },
];

function fmtMs(v: number | null): string {
  return v === null ? "—" : `${Math.round(v)} ms`;
}
function fmtPct(v: number | null): string {
  return v === null ? "—" : `${(Math.round(v * 100) / 100).toLocaleString("id-ID")}%`;
}
function fmtTime(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

function Metric({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <Card className="!p-4">
      <p className="text-[12px] font-medium text-text-muted">{label}</p>
      <p className="mt-1 text-[22px] font-bold leading-7 text-text">{value}</p>
      {sub && <p className="text-[12px] leading-[17px] text-text-muted">{sub}</p>}
    </Card>
  );
}

function ArchRow({ name, value }: { name: string; value: string }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-0.5 rounded-md border border-border bg-surface px-3 py-2 text-[13px]">
      <span className="min-w-0 font-medium text-text">{name}</span>
      <span className="font-semibold text-brand-700">{value}</span>
    </div>
  );
}

export function Gateway() {
  const { workspace } = useSession();
  const [data, setData] = useState<GatewayOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [tab, setTab] = useState<Tab>("overview");
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      setData(await api.get<GatewayOverview>("/gateway/overview"));
      setUpdatedAt(new Date());
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat gateway");
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  useEffect(() => { void load(); }, [load]);

  return (
    <div>
      <HeroBand
        title="Muse Gateway"
        description="Pusat orkestrasi dan komunikasi antar agent, MCP tools, dan layanan eksternal — keadaan nyata komponen di proses aplikasi ini."
        actions={
          <>
            <Button variant="secondary" onClick={() => void load()} loading={loading}>
              <RefreshCw className="h-4 w-4" /> Muat Ulang
            </Button>
            <Link to="/mcp">
              <Button><Network className="h-4 w-4" /> Kelola MCP</Button>
            </Link>
          </>
        }
      />

      <div className="no-scrollbar -mx-4 mb-4 flex gap-1.5 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:overflow-visible md:px-0" role="tablist" aria-label="Tab gateway">
        {TABS.map((t) => (
          <button key={t.key} type="button" role="tab" aria-selected={tab === t.key}
            onClick={() => setTab(t.key)}
            className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${tab === t.key ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
            {t.label}
          </button>
        ))}
        {data && (
          <span className="ml-auto hidden items-center gap-1.5 rounded-full bg-brand-50 px-3 py-1.5 text-[12px] font-semibold text-brand-800 md:inline-flex">
            <span className="h-2 w-2 rounded-full bg-brand-700" />
            Router aktif · {data.agents_ready}/{data.agents_total} agent siap
          </span>
        )}
      </div>

      {updatedAt && (
        <p className="-mt-2 mb-3 text-[12px] text-text-muted md:hidden" aria-live="polite">
          Diperbarui {updatedAt.toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" })}
          {data ? ` · Router aktif, ${data.agents_ready}/${data.agents_total} agent siap` : ""}
        </p>
      )}
      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {loading && !data ? (
        <Card className="py-12 text-center text-sm text-text-muted">Memuat gateway…</Card>
      ) : !data ? (
        <Card className="py-12 text-center text-sm text-text-muted">Data gateway belum tersedia.</Card>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
            <Metric label="Agent Terhubung" value={`${data.agents_ready} / ${data.agents_total}`}
              sub="siap dengan versi aktif" />
            <Metric label="Sesi Aktif" value={String(data.rooms_active + data.runs_active + data.workflow_runs_active)}
              sub={`${data.rooms_active} room · ${data.runs_active} run · ${data.workflow_runs_active} workflow`} />
            <Metric label="Invokasi MCP (24j)" value={data.invocations_24h.toLocaleString("id-ID")}
              sub={`${data.messages_24h} pesan room · ${data.relays_24h} relay A2A`} />
            <Metric label="Rata-rata Latensi" value={fmtMs(data.avg_latency_ms)}
              sub={data.avg_latency_ms === null ? "belum ada invokasi terukur" : "invokasi MCP 24 jam"} />
            <Metric label="Error Rate" value={fmtPct(data.error_rate_percent)}
              sub={data.error_rate_percent === null ? "belum ada invokasi 24 jam" : `${data.invocation_errors_24h} gagal/ditolak`} />
            <Metric label="Persetujuan Menunggu" value={String(data.pending_approvals)}
              sub="approval gate gateway" />
          </div>

          <div className="mt-3 grid grid-cols-2 gap-2 md:hidden">
            <Link
              to="/approvals"
              className="flex min-h-[48px] items-center gap-2 rounded-md border border-border bg-surface px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <Stamp className="h-4 w-4 shrink-0 text-warning" aria-hidden="true" />
              <span className="min-w-0 flex-1 truncate">Persetujuan ({data.pending_approvals})</span>
              <ChevronRight className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
            </Link>
            <Link
              to="/mcp"
              className="flex min-h-[48px] items-center gap-2 rounded-md border border-border bg-surface px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <Network className="h-4 w-4 shrink-0 text-brand-700" aria-hidden="true" />
              <span className="min-w-0 flex-1 truncate">MCP Tools</span>
              <ChevronRight className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
            </Link>
          </div>

          {tab === "overview" && (
            <>
              <Card className="mt-4">
                <h2 className="text-[16px] font-bold text-text">Arsitektur Orkestrasi &amp; Routing</h2>
                <p className="mb-4 text-[13px] text-text-muted">
                  Alur nyata: pengguna dan aplikasi eksternal masuk lewat API, agent terdaftar
                  dieksekusi lewat akun Muse, tool dipanggil lewat MCP router dengan policy gateway.
                </p>
                <div className="grid gap-3 lg:grid-cols-3">
                  <div className="space-y-3">
                    <div className="flex items-center gap-3 rounded-md border border-border bg-surface-low px-3 py-3">
                      <span className="flex h-9 w-9 items-center justify-center rounded-md bg-brand-50 text-brand-700">
                        <User className="h-4 w-4" />
                      </span>
                      <div className="min-w-0">
                        <p className="text-[13px] font-semibold text-text">User / External App</p>
                        <p className="text-[12px] text-text-muted">REST · WebSocket · Webhook workflow</p>
                      </div>
                      <span className="ml-auto h-2 w-2 shrink-0 rounded-full bg-brand-700" />
                    </div>
                    <div className="rounded-md border border-border px-3 py-3">
                      <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">Registered Agents</p>
                      {data.agents.length === 0 ? (
                        <p className="text-[13px] text-text-muted">Belum ada agent terdaftar.</p>
                      ) : data.agents.slice(0, 6).map((a) => (
                        <div key={a.id} className="flex items-center justify-between gap-2 text-[13px]">
                          <Link to={`/agents/${a.id}`} className="flex min-h-[44px] min-w-0 items-center truncate font-medium text-text hover:text-brand-700 md:min-h-0 md:py-1">{a.name}</Link>
                          <StatusPill status={a.status} />
                        </div>
                      ))}
                    </div>
                  </div>

                  <div className="rounded-lg border border-brand-700/30 bg-brand-50/50 p-3">
                    <div className="mb-3 flex items-center gap-2.5">
                      <span className="flex h-9 w-9 items-center justify-center rounded-md bg-brand-700 text-white">
                        <Network className="h-4 w-4" />
                      </span>
                      <div>
                        <p className="text-[14px] font-bold text-brand-800">Muse Gateway</p>
                        <p className="text-[12px] text-text-muted">Router Core (satu proses)</p>
                      </div>
                      <span className="ml-auto rounded-full bg-surface px-2 py-0.5 text-[11px] font-semibold text-brand-700">
                        {data.invocations_24h} invokasi/24j
                      </span>
                    </div>
                    <div className="space-y-2">
                      <ArchRow name="Agent Registry" value={`${data.agents_ready} aktif`} />
                      <ArchRow name="Agent Mesh (A2A Room)" value={`${data.rooms_active} room · ${data.relays_24h} relay/24j`} />
                      <ArchRow name="MCP Tool Router" value={`${data.mcp_tools_enabled}/${data.mcp_tools_total} tools aktif`} />
                      <ArchRow name="Workflow Engine" value={`${data.workflow_runs_active} berjalan · ${data.workflows_published} published`} />
                      <ArchRow name="Session Manager (Akun Muse)" value={`${data.accounts_connected}/${data.accounts_total} terhubung`} />
                      <ArchRow name="API & Bridge" value="REST + WS ticket" />
                    </div>
                  </div>

                  <div className="space-y-2">
                    {data.mcp_servers.length === 0 ? (
                      <div className="rounded-md border border-dashed border-border px-3 py-6 text-center text-[13px] text-text-muted">
                        Belum ada MCP server terhubung.{" "}
                        <Link to="/mcp/new" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 md:min-h-0">Tambah MCP server</Link>
                      </div>
                    ) : data.mcp_servers.slice(0, 6).map((m) => (
                      <div key={m.id} className="flex items-center justify-between gap-2 rounded-md border border-border bg-surface px-3 py-2.5 text-[13px]">
                        <Link to={`/mcp/${m.id}`} className="flex min-h-[44px] min-w-0 items-center truncate font-medium text-text hover:text-brand-700 md:min-h-0">{m.name} MCP</Link>
                        <span className={m.status === "connected" ? "font-semibold text-brand-700" : "font-medium text-warning"}>
                          {m.avg_latency_ms !== null ? fmtMs(m.avg_latency_ms) : m.status}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              </Card>

              <PolicyPanel data={data} />
            </>
          )}

          {tab === "agents" && (
            <>
            <div className="mt-4 flex flex-col gap-3 md:hidden">
              {data.agents.length === 0 ? (
                <Card className="py-10 text-center text-sm text-text-muted">Belum ada agent terdaftar.</Card>
              ) : data.agents.map((a) => (
                <Card key={a.id} className="p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <Link to={`/agents/${a.id}`} className="block truncate text-[15px] font-bold text-text">{a.name}</Link>
                      <p className="truncate text-[12px] text-text-muted">{a.slug}{a.role_key ? ` · ${a.role_key}` : ""}</p>
                    </div>
                    <StatusPill status={a.status} />
                  </div>
                  <dl className="mt-3 space-y-1.5 border-t border-border pt-3 text-[12px]">
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Akun terikat</dt><dd className="truncate font-semibold text-text">{a.account_label || "—"}</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Kuota</dt><dd className="font-semibold text-text">{a.quota_percent === null ? "—" : `${Math.round(a.quota_percent)}%`}</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Tools aktif</dt><dd className="font-semibold text-text">{a.tools_enabled}</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Heartbeat</dt><dd className="font-semibold text-text">{fmtTime(a.last_heartbeat_at)}</dd></div>
                  </dl>
                </Card>
              ))}
            </div>
            <Card className="mt-4 hidden overflow-x-auto !p-0 md:block">
              <table className="w-full min-w-[720px] text-left text-[13px]">
                <thead>
                  <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                    <th className="px-4 py-3 font-semibold">Agent</th>
                    <th className="px-4 py-3 font-semibold">Status</th>
                    <th className="px-4 py-3 font-semibold">Akun Terikat</th>
                    <th className="px-4 py-3 font-semibold">Kuota</th>
                    <th className="px-4 py-3 font-semibold">Tools Aktif</th>
                    <th className="px-4 py-3 font-semibold">Heartbeat</th>
                  </tr>
                </thead>
                <tbody>
                  {data.agents.map((a) => (
                    <tr key={a.id} className="border-b border-border/60 last:border-0">
                      <td className="px-4 py-3">
                        <Link to={`/agents/${a.id}`} className="font-semibold text-text hover:text-brand-700">{a.name}</Link>
                        <span className="block text-[12px] text-text-muted">{a.slug}{a.role_key ? ` · ${a.role_key}` : ""}</span>
                      </td>
                      <td className="px-4 py-3"><StatusPill status={a.status} /></td>
                      <td className="px-4 py-3 text-text-muted">{a.account_label || "—"}</td>
                      <td className="px-4 py-3 text-text-muted">{a.quota_percent === null ? "—" : `${Math.round(a.quota_percent)}%`}</td>
                      <td className="px-4 py-3 text-text-muted">{a.tools_enabled}</td>
                      <td className="px-4 py-3 text-text-muted">{fmtTime(a.last_heartbeat_at)}</td>
                    </tr>
                  ))}
                  {data.agents.length === 0 && (
                    <tr><td colSpan={6} className="px-4 py-8 text-center text-text-muted">Belum ada agent terdaftar.</td></tr>
                  )}
                </tbody>
              </table>
            </Card>
            </>
          )}

          {tab === "sessions" && (
            <>
            <div className="mt-4 flex flex-col gap-3 md:hidden">
              {data.sessions.length === 0 ? (
                <Card className="py-10 text-center text-sm text-text-muted">Tidak ada sesi aktif.</Card>
              ) : data.sessions.map((sess) => (
                <Card key={`${sess.kind}-${sess.id}`} className="p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      {sess.kind === "room" ? (
                        <Link to={`/rooms/${sess.id}`} className="block truncate text-[15px] font-bold text-text">{sess.name}</Link>
                      ) : (
                        <p className="truncate text-[15px] font-bold text-text">{sess.name}</p>
                      )}
                      <p className="text-[12px] capitalize text-text-muted">{sess.kind.replace("_", " ")}</p>
                    </div>
                    <StatusPill status={sess.status} />
                  </div>
                  <p className="mt-2 break-words text-[13px] text-text-muted">{sess.detail}</p>
                  <p className="mt-1 text-[12px] text-text-muted">Diperbarui {fmtTime(sess.updated_at)}</p>
                </Card>
              ))}
            </div>
            <Card className="mt-4 hidden overflow-x-auto !p-0 md:block">
              <table className="w-full min-w-[640px] text-left text-[13px]">
                <thead>
                  <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                    <th className="px-4 py-3 font-semibold">Jenis</th>
                    <th className="px-4 py-3 font-semibold">Nama</th>
                    <th className="px-4 py-3 font-semibold">Status</th>
                    <th className="px-4 py-3 font-semibold">Detail</th>
                    <th className="px-4 py-3 font-semibold">Terakhir Diperbarui</th>
                  </tr>
                </thead>
                <tbody>
                  {data.sessions.map((s) => (
                    <tr key={`${s.kind}-${s.id}`} className="border-b border-border/60 last:border-0">
                      <td className="px-4 py-3 font-medium capitalize text-text">{s.kind.replace("_", " ")}</td>
                      <td className="px-4 py-3 text-text">
                        {s.kind === "room" ? <Link to={`/rooms/${s.id}`} className="font-semibold hover:text-brand-700">{s.name}</Link> : s.name}
                      </td>
                      <td className="px-4 py-3"><StatusPill status={s.status} /></td>
                      <td className="px-4 py-3 text-text-muted">{s.detail}</td>
                      <td className="px-4 py-3 text-text-muted">{fmtTime(s.updated_at)}</td>
                    </tr>
                  ))}
                  {data.sessions.length === 0 && (
                    <tr><td colSpan={5} className="px-4 py-8 text-center text-text-muted">Tidak ada sesi aktif.</td></tr>
                  )}
                </tbody>
              </table>
            </Card>
            </>
          )}

          {tab === "mcp" && (
            <>
            <div className="mt-4 flex flex-col gap-3 md:hidden">
              {data.mcp_servers.length === 0 ? (
                <Card className="py-10 text-center text-sm text-text-muted">
                  Belum ada MCP server. <Link to="/mcp/new" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 md:min-h-0">Tambah MCP server</Link>
                </Card>
              ) : data.mcp_servers.map((m) => (
                <Card key={m.id} className="p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <Link to={`/mcp/${m.id}`} className="block truncate text-[15px] font-bold text-text">{m.name}</Link>
                      <p className="truncate font-mono text-[12px] text-text-muted">{m.transport} · {m.endpoint || "—"}</p>
                    </div>
                    <StatusPill status={m.status} />
                  </div>
                  <dl className="mt-3 space-y-1.5 border-t border-border pt-3 text-[12px]">
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Tools</dt><dd className="font-semibold text-text">{m.tools_enabled}/{m.tools_total} aktif</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Invokasi 24j</dt><dd className="font-semibold text-text">{m.invocations_24h} · {m.errors_24h} error</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Latensi rata-rata</dt><dd className="font-semibold text-text">{fmtMs(m.avg_latency_ms)}</dd></div>
                    <div className="flex justify-between gap-3"><dt className="text-text-muted">Egress</dt><dd className="text-right font-semibold text-text">{m.allow_local ? "lokal diizinkan" : "privat diblokir"}{m.allowed_hosts.length > 0 ? ` · allowlist ${m.allowed_hosts.length} host` : ""}</dd></div>
                  </dl>
                </Card>
              ))}
            </div>
            <Card className="mt-4 hidden overflow-x-auto !p-0 md:block">
              <table className="w-full min-w-[760px] text-left text-[13px]">
                <thead>
                  <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                    <th className="px-4 py-3 font-semibold">Server</th>
                    <th className="px-4 py-3 font-semibold">Status</th>
                    <th className="px-4 py-3 font-semibold">Tools</th>
                    <th className="px-4 py-3 font-semibold">Invokasi 24j</th>
                    <th className="px-4 py-3 font-semibold">Error 24j</th>
                    <th className="px-4 py-3 font-semibold">Latensi Rata-rata</th>
                    <th className="px-4 py-3 font-semibold">Egress</th>
                  </tr>
                </thead>
                <tbody>
                  {data.mcp_servers.map((m) => (
                    <tr key={m.id} className="border-b border-border/60 last:border-0">
                      <td className="px-4 py-3">
                        <Link to={`/mcp/${m.id}`} className="font-semibold text-text hover:text-brand-700">{m.name}</Link>
                        <span className="block max-w-[260px] truncate text-[12px] text-text-muted">{m.transport} · {m.endpoint || "—"}</span>
                      </td>
                      <td className="px-4 py-3"><StatusPill status={m.status} /></td>
                      <td className="px-4 py-3 text-text-muted">{m.tools_enabled}/{m.tools_total} aktif</td>
                      <td className="px-4 py-3 text-text-muted">{m.invocations_24h}</td>
                      <td className="px-4 py-3 text-text-muted">{m.errors_24h}</td>
                      <td className="px-4 py-3 text-text-muted">{fmtMs(m.avg_latency_ms)}</td>
                      <td className="px-4 py-3 text-text-muted">
                        {m.allow_local ? "lokal diizinkan" : "privat diblokir"}
                        {m.allowed_hosts.length > 0 ? ` · allowlist ${m.allowed_hosts.length} host` : ""}
                      </td>
                    </tr>
                  ))}
                  {data.mcp_servers.length === 0 && (
                    <tr><td colSpan={7} className="px-4 py-8 text-center text-text-muted">
                      Belum ada MCP server. <Link to="/mcp/new" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 md:min-h-0">Tambah MCP server</Link>
                    </td></tr>
                  )}
                </tbody>
              </table>
            </Card>
            </>
          )}

          {tab === "policy" && <PolicyPanel data={data} />}
        </>
      )}
    </div>
  );
}

function PolicyPanel({ data }: { data: GatewayOverview }) {
  const p = data.policy;
  const rows = [
    {
      name: "Deny-by-default tool MCP",
      desc: "Tool yang tidak dikenal, nonaktif, atau tanpa binding ke versi agent ditolak dan dicatat sebagai pelanggaran.",
      value: `${data.mcp_tools_enabled}/${data.mcp_tools_total} tools aktif`,
      on: true,
    },
    {
      name: "Approval tool destruktif (high/critical)",
      desc: "Diatur di Pengaturan > Gateway. Saat aktif, panggilan tool berisiko high/critical selalu menunggu persetujuan manual.",
      value: p.destructive_approval ? "Aktif" : "Nonaktif",
      on: p.destructive_approval,
    },
    {
      name: "Approval per binding agent",
      desc: "Mode approval pada binding tool versi agent aktif: always selalu minta persetujuan, auto hanya risiko tinggi, never tanpa gerbang.",
      value: `${p.bindings_approval_always} always · ${p.bindings_approval_auto} auto · ${p.bindings_approval_never} never`,
      on: true,
    },
    {
      name: "Egress guard",
      desc: "Target privat/loopback diblokir kecuali server mengizinkan lokal; allowlist host membatasi tujuan keluar.",
      value: `${p.servers_allow_local} server izinkan lokal · ${p.servers_with_allowlist} dengan allowlist`,
      on: true,
    },
    {
      name: "Handoff antar agent",
      desc: "Tidak ada routing rule intent: handoff berjalan lewat @mention dan relay A2A di room, serta langkah workflow.",
      value: `${data.relays_24h} relay/24j`,
      on: true,
    },
  ];
  return (
    <Card className="mt-4">
      <div className="mb-1 flex items-center gap-2">
        <ShieldCheck className="h-5 w-5 text-brand-700" />
        <h2 className="text-[16px] font-bold text-text">Policy Gateway Aktif</h2>
        <Link to="/settings" className="ml-auto flex min-h-[44px] items-center px-1 text-[13px] font-semibold text-brand-700 md:min-h-0">Ubah di Pengaturan</Link>
      </div>
      <p className="mb-3 text-[13px] text-text-muted">Aturan yang benar-benar ditegakkan engine saat agent memanggil tool dan berkomunikasi. <span className="md:hidden">Hanya baca di mobile — ubah lewat Pengaturan.</span></p>
      <div className="divide-y divide-border/70">
        {rows.map((r) => (
          <div key={r.name} className="flex flex-wrap items-center gap-3 py-3">
            <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${r.on ? "bg-brand-700" : "bg-text-muted/40"}`} />
            <div className="min-w-[200px] flex-1">
              <p className="text-[14px] font-semibold text-text">{r.name}</p>
              <p className="text-[12px] leading-5 text-text-muted">{r.desc}</p>
            </div>
            <span className="max-w-full break-words rounded-full bg-brand-50 px-3 py-1 text-[12px] font-semibold text-brand-800">{r.value}</span>
          </div>
        ))}
      </div>
    </Card>
  );
}
