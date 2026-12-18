import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Users, UserRound, Layers, Share2, Play, MessagesSquare, Settings, MoreHorizontal,
  Network, CalendarDays, ArrowRight, Workflow, Boxes, Code2, CloudUpload, Zap, BarChart3, ShieldCheck,
  Plus, ShieldAlert, ChevronRight,
} from "lucide-react";
import { api, resolveAgentRoomId, type ActivityItem, type AnalyticsSummary, type Approval, type DashboardSummary, type GatewayOverview, type PaginationMeta, type Workflow as WorkflowDef } from "../lib/api";
import { relTimeShort } from "../components/mobile";
import { useSession } from "../lib/session";
import { Card, HeroBand, StatusPill } from "../components/ui";

function relTime(iso: string): string {
  const diff = Date.now() - new Date(iso).getTime();
  const m = Math.floor(diff / 60000);
  if (m < 1) return "baru saja";
  if (m < 60) return `${m} mnt lalu`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h} jam lalu`;
  return `${Math.floor(h / 24)} hari lalu`;
}

function clockTime(iso: string): string {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

function activityTitle(a: ActivityItem): string {
  return a.action.replace(/[._]/g, " ").toLowerCase();
}

// Sparkline derived from the real daily run series (analytics). Rendered
// only when there is at least one run in the window; otherwise the KPI
// shows no trend graphic at all instead of a decorative fake path.
function DailySparkline({ values }: { values: number[] }) {
  const max = Math.max(...values, 0);
  if (values.length < 2 || max === 0) return null;
  const w = 80, h = 28, pad = 2;
  const pts = values.map((v, i) => [
    pad + (i * (w - pad * 2)) / (values.length - 1),
    h - pad - (v / max) * (h - pad * 2),
  ] as const);
  const line = pts.map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`).join(" ");
  return (
    <svg className="h-7 w-20 shrink-0" viewBox={`0 0 ${w} ${h}`} fill="none" aria-hidden="true">
      <path d={`${line}L${w - pad} ${h}L${pad} ${h}Z`} fill="#078443" fillOpacity="0.14" />
      <path d={line} stroke="#078443" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

// Bidirectional rounded S-curve connectors (from the Stitch design).
function FlowLineLeft() {
  return (
    <svg className="hidden h-44 w-7 shrink-0 sm:block" viewBox="0 0 32 176" fill="none" aria-hidden="true">
      <path d="M3 28H12Q16 28 16 32V68Q16 72 20 72H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 25L2.5 28L6 31" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 69L29.5 72L26 75" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M3 88H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 85L2.5 88L6 91" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 85L29.5 88L26 91" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M3 148H12Q16 148 16 144V108Q16 104 20 104H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 145L2.5 148L6 151" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 101L29.5 104L26 107" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function FlowLineRight() {
  return (
    <svg className="hidden h-44 w-7 shrink-0 sm:block" viewBox="0 0 32 176" fill="none" aria-hidden="true">
      <path d="M3 72H12Q16 72 16 68V32Q16 28 20 28H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 69L2.5 72L6 75" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 25L29.5 28L26 31" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M3 88H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 85L2.5 88L6 91" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 85L29.5 88L26 91" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M3 104H12Q16 104 16 108V144Q16 148 20 148H29" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" />
      <path d="M6 101L2.5 104L6 107" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M26 145L29.5 148L26 151" stroke="#078443" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function GatewayNode({ icon: Icon, label, count, onClick }: { icon: typeof Users; label: string; count: number | string; onClick?: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex cursor-pointer items-center gap-2 rounded-lg border border-border bg-surface px-2.5 py-2 text-left shadow-[0_2px_8px_rgba(23,37,29,0.04)] transition-colors hover:border-brand-700"
    >
      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-brand-100 text-brand-800">
        <Icon className="h-3.5 w-3.5" />
      </span>
      <span className="min-w-0 leading-tight">
        <span className="block truncate text-[12px] font-semibold text-text">{label}</span>
        <span className="block text-[12px] tabular-nums text-text-muted">({count})</span>
      </span>
    </button>
  );
}

export function Dashboard() {
  const { workspace, user } = useSession();
  const [data, setData] = useState<DashboardSummary | null>(null);
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const [mcpTotal, setMcpTotal] = useState(0);
  const [mcpConnected, setMcpConnected] = useState(0);
  const [analytics, setAnalytics] = useState<AnalyticsSummary | null>(null);
  const [gateway, setGateway] = useState<GatewayOverview | null>(null);
  const [webhookTriggers, setWebhookTriggers] = useState<number | null>(null);
  const [pendingApprovals, setPendingApprovals] = useState<Approval[]>([]);
  const [pendingTotal, setPendingTotal] = useState(0);
  const [error, setError] = useState("");
  const navigate = useNavigate();

  useEffect(() => {
    if (!workspace) return;
    setError("");
    api.get<DashboardSummary>("/dashboard/summary").then(setData).catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
    api.get<{ activity: ActivityItem[] }>("/activity?limit=6").then((r) => setActivity(r.activity)).catch(() => {});
    const mcpTotalOf = async (path: string) => {
      const r = await api.get<{ pagination: PaginationMeta }>(path);
      return r.pagination?.total_items ?? 0;
    };
    Promise.all([mcpTotalOf("/mcp/servers?per_page=1"), mcpTotalOf("/mcp/servers?status=connected&per_page=1")])
      .then(([all, connected]) => {
        setMcpTotal(all);
        setMcpConnected(connected);
      })
      .catch(() => {});
    api.get<AnalyticsSummary>("/analytics/summary?days=7").then(setAnalytics).catch(() => {});
    api.get<GatewayOverview>("/gateway/overview").then(setGateway).catch(() => {});
    api.get<{ approvals: Approval[]; pagination: PaginationMeta }>("/approvals?status=pending&per_page=3")
      .then((r) => { setPendingApprovals(r.approvals); setPendingTotal(r.pagination?.total_items ?? r.approvals.length); })
      .catch(() => {});
    api.get<{ workflows: WorkflowDef[] }>("/workflows?per_page=100")
      .then((r) => setWebhookTriggers(r.workflows.filter((w) => w.trigger?.type === "webhook" || w.trigger?.type === "github").length))
      .catch(() => {});
  }, [workspace]);

  const quotaByLabel = new Map((data?.accounts ?? []).map((a) => [a.label, a.quota?.percent_used ?? 0]));
  const accountsAttention = (data?.accounts ?? []).filter((a) =>
    a.connection_status === "degraded" || a.connection_status === "reconnect_required" ||
    (a.cooldown_until != null && new Date(a.cooldown_until).getTime() > Date.now()),
  ).length;

  const dailyRuns = (analytics?.runs.daily ?? []).map((d) => d.succeeded + d.failed + d.other);
  const wfRuns7d = analytics
    ? Object.values(analytics.workflows.runs_by_status).reduce((a, b) => a + b, 0)
    : null;
  const wfSucceeded = analytics?.workflows.runs_by_status["succeeded"] ?? 0;
  const wfFailed = analytics?.workflows.runs_by_status["failed"] ?? 0;
  const wfSuccessRate = analytics && wfSucceeded + wfFailed > 0
    ? `${Math.round((wfSucceeded / (wfSucceeded + wfFailed)) * 100)}%`
    : "—";

  const kpis = data
    ? [
        { icon: Users, chip: "bg-brand-100 text-brand-800", value: String(data.counts.active_agents), label: "Agent Aktif", trend: `dari ${data.counts.total_agents} agent`, trendColor: "text-brand-800", spark: null as number[] | null },
        { icon: UserRound, chip: "bg-warning/15 text-warning", value: String(data.counts.connected_accounts), label: "Akun Muse", trend: `${data.counts.healthy_accounts} sehat${accountsAttention > 0 ? ` · ${accountsAttention} perlu perhatian` : ""}`, trendColor: "text-warning", spark: null as number[] | null },
        { icon: Layers, chip: "bg-brand-100 text-brand-800", value: analytics ? String(analytics.runs.tasks_total) : "—", label: "Total Task (7 hari)", trend: analytics ? `${analytics.runs.total} run · sukses ${analytics.runs.success_rate_percent != null ? `${Math.round(analytics.runs.success_rate_percent)}%` : "—"}` : "memuat…", trendColor: "text-brand-800", spark: dailyRuns as number[] | null },
        { icon: Share2, chip: "bg-[#EDE9FE] text-[#7C3AED]", value: analytics ? String(analytics.rooms.total) : "—", label: "Agent Room", trend: analytics ? `${analytics.rooms.messages} pesan (7 hari)` : "memuat…", trendColor: "text-[#7C3AED]", spark: null as number[] | null },
      ]
    : [];

  const failedMcp = gateway?.mcp_servers.filter((m) => m.status === "error").length ?? 0;

  return (
    <div>
      {/* Mobile hero (Stitch 01m, rebuilt): greeting with the real user,
          mascot, and the two actions that actually exist as routes.
          Agent Playground was dropped by the owner (2026-12-18): agent
          testing is covered by rooms, tasks, and workflow test runs. */}
      <section className="relative mb-4 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg px-4 py-4 md:hidden">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-[75%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="text-[12px] font-bold uppercase tracking-wider text-brand-800">Muse Creative Lab</p>
            <h1 className="mt-1 text-[22px] font-extrabold leading-[28px] text-text">
              Selamat datang{user ? `, ${user.display_name}` : ""}
            </h1>
            <p className="mt-1 text-[13px] leading-[19px] text-text-muted">
              Pantau multi-agent, akun Muse, dan gateway.
            </p>
          </div>
          <img
            src="/mascot-hero.png"
            alt=""
            aria-hidden="true"
            className="h-20 w-20 shrink-0 object-contain mix-blend-multiply drop-shadow-[0_12px_20px_rgba(7,132,67,0.18)]"
          />
        </div>
        <div className="relative mt-3 grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={() => navigate("/agents/new")}
            className="flex min-h-[48px] cursor-pointer items-center justify-center gap-1.5 rounded-md bg-gradient-to-r from-brand-700 to-brand-800 px-3 text-[14px] font-semibold text-white shadow-[0_6px_14px_-3px_rgba(7,132,67,0.34)] focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
          >
            <Plus className="h-4 w-4" aria-hidden="true" /> Buat Agent
          </button>
          <button
            type="button"
            onClick={() => navigate("/rooms")}
            className="flex min-h-[48px] cursor-pointer items-center justify-center gap-1.5 rounded-md border border-border bg-surface px-3 text-[14px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
          >
            <MessagesSquare className="h-4 w-4 text-brand-700" aria-hidden="true" /> Agent Room
          </button>
        </div>
      </section>

      <div className="hidden md:block">
      <HeroBand
        title={`Selamat datang di Muse Creative Lab${user ? `, ${user.display_name}` : ""}`}
        description="Platform manajemen multi-agent, multi-account, dan orkestrasi agent dengan Muse Gateway, MCP, serta workflow yang terintegrasi."
        actions={
          <img
            src="/mascot-hero.png"
            alt=""
            aria-hidden="true"
            className="hidden h-20 w-20 shrink-0 object-contain mix-blend-multiply drop-shadow-[0_12px_20px_rgba(7,132,67,0.18)] lg:block"
          />
        }
      />
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {!data && !error && <p className="text-sm text-text-muted">Memuat…</p>}

      {data && (
        <div className="flex flex-col gap-5 md:gap-8">
          {(pendingTotal > 0 || failedMcp > 0) && (
            <section aria-label="Perlu perhatian" className="flex flex-col gap-3">
              {pendingTotal > 0 && (
                <>
                  <div className="flex items-center justify-between gap-3">
                    <h2 className="flex items-center gap-2 text-[16px] font-bold text-text md:text-lg">
                      <ShieldAlert className="h-5 w-5 shrink-0 text-warning" aria-hidden="true" />
                      Perlu Persetujuan ({pendingTotal})
                    </h2>
                    <button
                      type="button"
                      onClick={() => navigate("/approvals")}
                      className="flex min-h-[44px] cursor-pointer items-center gap-1 rounded-sm px-2 text-[13px] font-semibold text-brand-800 hover:bg-brand-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                    >
                      Semua <ArrowRight className="h-4 w-4" aria-hidden="true" />
                    </button>
                  </div>
                  {pendingApprovals.map((a) => (
                    <Card key={a.id} className="flex flex-col gap-3 p-4">
                      <div className="flex items-start justify-between gap-3">
                        <p className="min-w-0 text-[14px] font-semibold leading-[20px] text-text">{a.action_summary}</p>
                        <span className={`shrink-0 rounded-full px-2.5 py-1 text-[12px] font-semibold capitalize ${a.risk_level === "critical" || a.risk_level === "high" ? "bg-warning/15 text-warning" : "bg-surface-muted text-text-muted"}`}>
                          {a.risk_level}
                        </span>
                      </div>
                      <div className="flex items-center justify-between gap-3">
                        <p className="text-[12px] text-text-muted">
                          {a.resource_type.replace(/_/g, " ")} · menunggu {relTimeShort(a.created_at)}
                        </p>
                        <button
                          type="button"
                          onClick={() => navigate(`/approvals?focus=${a.id}`)}
                          className="flex min-h-[44px] shrink-0 cursor-pointer items-center gap-1 rounded-md bg-brand-100 px-4 text-[13px] font-semibold text-brand-800 transition-colors hover:bg-brand-100/70 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                        >
                          Tinjau <ChevronRight className="h-4 w-4" aria-hidden="true" />
                        </button>
                      </div>
                    </Card>
                  ))}
                </>
              )}
              {failedMcp > 0 && (
                <button
                  type="button"
                  onClick={() => navigate("/mcp")}
                  className="flex min-h-[48px] cursor-pointer items-center gap-3 rounded-lg border border-danger/30 bg-danger/5 px-4 py-3 text-left text-[13px] font-semibold text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                >
                  <ShieldAlert className="h-5 w-5 shrink-0" aria-hidden="true" />
                  <span className="min-w-0 flex-1">{failedMcp} MCP server probe-nya gagal. Periksa endpoint-nya.</span>
                  <ChevronRight className="h-4 w-4 shrink-0" aria-hidden="true" />
                </button>
              )}
            </section>
          )}

          {/* ===== KPI ===== */}
          <section className="grid grid-cols-2 gap-4 xl:grid-cols-4">
            {kpis.map((k) => (
              <Card key={k.label} className="flex min-w-0 flex-col justify-between gap-3 p-4">
                <div className="flex items-center gap-3">
                  <span className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-md md:h-12 md:w-12 ${k.chip}`}>
                    <k.icon className="h-5 w-5 md:h-6 md:w-6" />
                  </span>
                  <span className="flex min-w-0 flex-col">
                    <span className="text-2xl font-extrabold leading-tight tabular-nums text-text">{k.value}</span>
                    <span className="text-[12px] leading-[16px] text-text-muted md:text-[13px]">{k.label}</span>
                  </span>
                </div>
                <div className="flex items-end justify-between gap-2">
                  <span className={`text-[12px] font-semibold leading-[16px] ${k.trendColor}`}>{k.trend}</span>
                  {k.spark && <DailySparkline values={k.spark} />}
                </div>
              </Card>
            ))}
          </section>

          {/* ===== AGENT AKTIF ===== */}
          <section className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <Users className="h-5 w-5 shrink-0 text-brand-800" />
                <h2 className="text-lg font-bold text-text">Agent Aktif ({data.presence.length})</h2>
              </div>
              <button type="button" onClick={() => navigate("/agents")} className="flex min-h-[44px] cursor-pointer items-center gap-1 rounded-sm px-2 text-[13px] font-semibold text-brand-800 hover:bg-brand-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                Lihat Semua <ArrowRight className="h-4 w-4" />
              </button>
            </div>

            {data.presence.length === 0 ? (
              <Card className="py-10 text-center text-sm text-text-muted">
                Belum ada agent. Buat agent pertama Anda untuk memulai orkestrasi.
              </Card>
            ) : (
              <div className="grid items-stretch gap-4 md:grid-cols-2 xl:grid-cols-4">
                {data.presence.map((p, idx) => {
                  const cap = p.account_label ? quotaByLabel.get(p.account_label) : undefined;
                  return (
                    <Card key={p.id} className={`min-w-0 flex-col justify-between gap-3 p-4 ${idx >= 3 ? "hidden md:flex" : "flex"}`}>
                      <div className="flex flex-col gap-3">
                        <header className="flex items-start gap-3">
                          <span className="flex h-14 w-14 shrink-0 items-center justify-center rounded-full border border-border bg-surface-muted text-base font-bold text-brand-800">
                            {p.name.slice(0, 1).toUpperCase()}
                          </span>
                          <div className="min-w-0 flex-1">
                            <div className="flex items-start justify-between gap-2">
                              <p className="truncate text-[15px] font-bold text-text">{p.name}</p>
                              <StatusPill status={p.status} />
                            </div>
                            <p className="truncate text-[12px] text-text-muted">{p.persona || p.role || "—"}</p>
                          </div>
                        </header>
                        <p className="line-clamp-3 text-[12px] leading-relaxed text-text-muted">{p.description ?? "—"}</p>
                        {cap != null ? (
                          <div>
                            <div className="flex items-center justify-between text-[12px]">
                              <span className="text-text-muted">Kapasitas akun</span>
                              <span className="font-semibold text-text">{cap}% terpakai</span>
                            </div>
                            <div className="mt-1 h-1.5 w-full rounded-full bg-surface-muted">
                              <div className={`h-1.5 rounded-full ${cap >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${Math.min(100, cap)}%` }} />
                            </div>
                          </div>
                        ) : (
                          <p className="text-[12px] text-text-muted">Kapasitas akun: — (belum terikat akun berkuota)</p>
                        )}
                        <div className="space-y-1 text-[12px]">
                          <div className="flex items-center justify-between">
                            <span className="flex items-center gap-1.5 text-text-muted"><ShieldCheck className="h-3.5 w-3.5" /> Sesi</span>
                            <span className="font-semibold capitalize text-text">{p.status}</span>
                          </div>
                          <div className="flex items-center justify-between">
                            <span className="flex items-center gap-1.5 text-text-muted"><UserRound className="h-3.5 w-3.5" /> Akun</span>
                            <span className="font-semibold text-text">{p.account_label ?? "—"}</span>
                          </div>
                        </div>
                      </div>
                      <div className="grid grid-cols-4 gap-1.5">
                        <button type="button" title="Buat task untuk agent ini" onClick={() => navigate("/tasks")} className="flex h-11 cursor-pointer items-center justify-center rounded-lg bg-brand-100 md:h-9 text-brand-700 hover:bg-brand-100/70"><Play className="h-4 w-4" /></button>
                        <button type="button" title="Buka room agent ini" onClick={() => { void (async () => { try { navigate(`/rooms/${await resolveAgentRoomId(p.id, p.name)}`); } catch { navigate("/rooms"); } })(); }} className="flex h-11 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted md:h-9"><MessagesSquare className="h-4 w-4" /></button>
                        <button type="button" title="Kelola" onClick={() => navigate(`/agents/${p.id}`)} className="flex h-11 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted md:h-9"><Settings className="h-4 w-4" /></button>
                        <button type="button" title="Detail agent" onClick={() => navigate(`/agents/${p.id}`)} className="flex h-11 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted md:h-9"><MoreHorizontal className="h-4 w-4" /></button>
                      </div>
                    </Card>
                  );
                })}
              </div>
            )}
          </section>

          {/* ===== ROW 3: GATEWAY + ACTIVITY + RIGHT COLUMN ===== */}
          <section className="grid gap-4 xl:grid-cols-12">
            {/* Gateway (converted topology) */}
            <Card className="flex flex-col gap-4 p-5 xl:col-span-5">
              <header className="flex flex-col gap-2">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Network className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold text-text">Muse Gateway</h2>
                  </div>
                  <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-brand-100 px-2.5 py-0.5 text-[11px] font-semibold text-brand-800">
                    <span className="h-1.5 w-1.5 rounded-full bg-success" aria-hidden="true" /> Policy Gateway
                  </span>
                </div>
                <p className="text-[12px] text-text-muted">Pusat orkestrasi, routing, dan komunikasi antar agent.</p>
              </header>

              <div className="hidden grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-0 py-1 md:grid">
                <div className="flex min-w-0 flex-col gap-2">
                  <GatewayNode icon={Users} label="Agents" count={data.counts.total_agents} onClick={() => navigate("/agents")} />
                  <GatewayNode icon={Boxes} label="MCP Server" count={mcpTotal} onClick={() => navigate("/mcp")} />
                  <GatewayNode icon={Workflow} label="Workflow" count={analytics?.workflows.total ?? "—"} onClick={() => navigate("/workflows")} />
                </div>

                <div className="flex shrink-0 items-center gap-0">
                  <FlowLineLeft />
                  <button
                    type="button"
                    onClick={() => navigate("/gateway")}
                    className="flex shrink-0 cursor-pointer flex-col items-center gap-2 rounded-lg border border-brand-700/25 bg-gradient-to-b from-surface to-brand-100/60 px-2.5 py-4 text-center shadow-[0_8px_24px_-4px_rgba(7,132,67,0.14)] transition-colors hover:border-brand-700"
                  >
                    <span className="flex h-11 w-11 items-center justify-center rounded-full bg-brand-700 shadow-[0_4px_12px_rgba(7,132,67,0.34)]">
                      <span className="text-lg font-extrabold text-white">M</span>
                    </span>
                    <span className="flex flex-col">
                      <span className="text-[12px] font-semibold text-text">Muse Gateway</span>
                      <span className="text-[11px] text-text-muted">(Orchestrator)</span>
                    </span>
                  </button>
                  <FlowLineRight />
                </div>

                <div className="flex min-w-0 flex-col gap-2">
                  <GatewayNode icon={CloudUpload} label="Integrasi Eksternal" count={mcpConnected} onClick={() => navigate("/mcp")} />
                  <GatewayNode icon={Layers} label="Akun Muse" count={data.counts.connected_accounts} onClick={() => navigate("/accounts")} />
                  <GatewayNode icon={Code2} label="Webhook Trigger" count={webhookTriggers ?? "—"} onClick={() => navigate("/workflows")} />
                </div>
              </div>

              <div className="flex flex-col divide-y divide-border/70 md:hidden">
                {[
                  { label: "Agent siap", value: gateway ? `${gateway.agents_ready} / ${gateway.agents_total}` : "—" },
                  { label: "MCP terhubung", value: `${mcpConnected} / ${mcpTotal} server` },
                  { label: "Room aktif · pesan 24j", value: gateway ? `${gateway.rooms_active} room · ${gateway.messages_24h} pesan` : "—" },
                  { label: "Persetujuan menunggu", value: String(pendingTotal) },
                ].map((row) => (
                  <div key={row.label} className="flex min-h-[44px] items-center justify-between gap-3 py-2 text-[13px]">
                    <span className="text-text-muted">{row.label}</span>
                    <span className="font-semibold tabular-nums text-text">{row.value}</span>
                  </div>
                ))}
                <button
                  type="button"
                  onClick={() => navigate("/gateway")}
                  className="flex min-h-[48px] cursor-pointer items-center justify-center gap-1 rounded-md bg-brand-100 px-4 text-[14px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  Buka Gateway <ChevronRight className="h-4 w-4" aria-hidden="true" />
                </button>
              </div>

              <div className="grid grid-cols-1 gap-2 rounded-lg border border-border bg-surface-muted px-3 py-2 sm:grid-cols-[1fr_1.35fr_1fr] sm:divide-x sm:divide-border/60">
                <div className="flex items-center gap-2">
                  <Zap className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Latency MCP (24 jam)</span>
                    <span className="whitespace-nowrap text-[13px] font-semibold tabular-nums text-text">{gateway?.avg_latency_ms != null ? `${Math.round(gateway.avg_latency_ms)} ms` : "—"}</span>
                  </span>
                </div>
                <div className="flex items-center gap-2 sm:pl-3">
                  <BarChart3 className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Invokasi MCP (24 jam)</span>
                    <span className="whitespace-nowrap text-[13px] font-semibold tabular-nums text-text">{gateway ? gateway.invocations_24h : "—"}</span>
                  </span>
                </div>
                <div className="flex items-center gap-2 sm:pl-3">
                  <ShieldCheck className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Error Rate MCP</span>
                    <span className="text-[13px] font-semibold tabular-nums text-text">{gateway?.error_rate_percent != null ? `${gateway.error_rate_percent.toFixed(1)}%` : "—"}</span>
                  </span>
                </div>
              </div>
              <p className="text-[12px] text-text-muted">Angka dari gateway overview & analytics 7 hari; “—” berarti belum ada data terukur.</p>
            </Card>

            {/* Activity timeline */}
            <Card className="flex flex-col gap-4 p-5 xl:col-span-4">
              <header className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <CalendarDays className="h-5 w-5 shrink-0 text-brand-800" />
                  <h2 className="text-[15px] font-bold text-text">Aktivitas Terbaru</h2>
                </div>
                <button type="button" onClick={() => navigate("/audit")} className="flex min-h-[44px] cursor-pointer items-center px-1 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0">Lihat Semua</button>
              </header>
              {activity.length === 0 ? (
                <p className="text-sm text-text-muted">Belum ada aktivitas.</p>
              ) : (
                <ol className="relative flex flex-col gap-4">
                  <span className="pointer-events-none absolute left-2.5 top-2 bottom-2 w-0.5 -translate-x-1/2 bg-brand-100" aria-hidden="true" />
                  {activity.map((a, i) => (
                    <li key={i} className="relative flex items-start gap-3">
                      <span className="relative z-10 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2 border-surface bg-brand-100 mt-0.5">
                        <svg className="h-3 w-3 text-brand-800" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><polyline points="20 6 9 17 4 12" /></svg>
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-baseline justify-between gap-2">
                          <p className="truncate text-[13px] font-semibold text-text">{activityTitle(a)}</p>
                          <span className="shrink-0 text-[12px] tabular-nums text-text-muted">{clockTime(a.created_at)}</span>
                        </div>
                        <p className="truncate text-[12px] text-text-muted">{a.resource_type} · {relTime(a.created_at)}</p>
                      </div>
                    </li>
                  ))}
                </ol>
              )}
            </Card>

            {/* Right column */}
            <div className="flex flex-col gap-4 xl:col-span-3">
              <Card className="flex flex-col gap-3 p-5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <MessagesSquare className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold leading-tight text-text">Agent Room (Kolaborasi)</h2>
                  </div>
                  <button type="button" onClick={() => navigate("/rooms")} className="flex min-h-[44px] cursor-pointer items-center px-1 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0">Lihat Semua</button>
                </div>
                <p className="rounded-lg bg-surface-muted p-3 text-[12px] text-text-muted">
                  {analytics
                    ? `${analytics.rooms.total} room · ${analytics.rooms.messages} pesan dalam 7 hari terakhir.`
                    : "Buka Agent Room untuk kolaborasi antar-agent dalam satu ruang."}
                </p>
              </Card>

              <Card className="flex flex-col gap-3 p-5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Workflow className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold leading-tight text-text">Workflow & Automasi</h2>
                  </div>
                  <button type="button" onClick={() => navigate("/workflows")} className="flex min-h-[44px] cursor-pointer items-center px-1 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0">Lihat Semua</button>
                </div>
                <div className="grid grid-cols-3 gap-2 text-center">
                  <div className="rounded-lg bg-surface-muted p-3">
                    <Play className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">{analytics ? analytics.workflows.published : "—"}</p>
                    <p className="text-[12px] leading-tight text-text-muted">Workflow Aktif</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-3">
                    <ShieldCheck className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">{wfRuns7d ?? "—"}</p>
                    <p className="text-[12px] leading-tight text-text-muted">Eksekusi (7 hari)</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-3">
                    <Workflow className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">{wfSuccessRate}</p>
                    <p className="text-[12px] leading-tight text-text-muted">Tingkat Sukses</p>
                  </div>
                </div>
                <p className="text-[12px] text-text-muted">{analytics ? `${analytics.workflows.total} workflow total · ${analytics.workflows.published} published.` : "Memuat data workflow…"}</p>
              </Card>
            </div>
          </section>
        </div>
      )}
    </div>
  );
}