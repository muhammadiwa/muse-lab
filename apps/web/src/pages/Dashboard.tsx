import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Users, UserRound, Layers, Share2, Play, MessagesSquare, Settings, MoreHorizontal,
  Network, CalendarDays, ArrowRight, Workflow, Boxes, Code2, CloudUpload, Zap, BarChart3, ShieldCheck,
} from "lucide-react";
import { api, type ActivityItem, type DashboardSummary } from "../lib/api";
import { useSession } from "../lib/session";
import { Card, StatusPill } from "../components/ui";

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

// Sparkline paths lifted from the Stitch design (green / amber / purple).
const SPARK = {
  green: { stroke: "#078443", d: "M2 25C15 20 26 19 36 14C46 9 56 12 66 6C72 3 75 4 78 2" },
  amber: { stroke: "#E8890C", d: "M2 25C15 21 26 20 36 15C46 10 56 13 66 7C72 4 75 5 78 3" },
  purple: { stroke: "#7C3AED", d: "M2 24C18 24 25 19 38 16C50 13 58 8 68 9C73 9 76 5 78 3" },
};

function Sparkline({ variant }: { variant: keyof typeof SPARK }) {
  const s = SPARK[variant];
  return (
    <svg className="h-7 w-20 shrink-0" viewBox="0 0 80 28" fill="none" aria-hidden="true">
      <path d={`${s.d}V28H2V25Z`} fill={s.stroke} fillOpacity="0.14" />
      <path d={s.d} stroke={s.stroke} strokeWidth="2" strokeLinecap="round" />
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

function GatewayNode({ icon: Icon, label, count, onClick }: { icon: typeof Users; label: string; count: number; onClick?: () => void }) {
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
  const [error, setError] = useState("");
  const navigate = useNavigate();

  useEffect(() => {
    if (!workspace) return;
    setError("");
    api.get<DashboardSummary>("/dashboard/summary").then(setData).catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
    api.get<{ activity: ActivityItem[] }>("/activity?limit=6").then((r) => setActivity(r.activity)).catch(() => {});
  }, [workspace]);

  const quotaByLabel = new Map((data?.accounts ?? []).map((a) => [a.label, a.quota?.percent_used ?? 0]));

  const kpis = data
    ? [
        { icon: Users, chip: "bg-brand-100 text-brand-800", value: String(data.counts.active_agents), label: "Agent Aktif", trend: `dari ${data.counts.total_agents} agent`, trendColor: "text-brand-800", spark: "green" as const },
        { icon: UserRound, chip: "bg-warning/15 text-warning", value: String(data.counts.connected_accounts), label: "Akun Muse", trend: `${data.counts.healthy_accounts} sehat`, trendColor: "text-warning", spark: "amber" as const },
        { icon: Layers, chip: "bg-brand-100 text-brand-800", value: "—", label: "Total Task", trend: "mulai M2", trendColor: "text-brand-800", spark: "green" as const },
        { icon: Share2, chip: "bg-[#EDE9FE] text-[#7C3AED]", value: "—", label: "Agent Room", trend: "mulai M2", trendColor: "text-[#7C3AED]", spark: "purple" as const },
      ]
    : [];

  return (
    <div>
      {/* ===== HERO (converted from Stitch: gradient backdrop + organic wave + mascot) ===== */}
      <section className="relative overflow-hidden">
        <div className="pointer-events-none absolute inset-x-0 top-0 h-[230px] bg-gradient-to-b from-white via-[#F4F6F3] to-[#F1F8F3]" aria-hidden="true" />
        <svg className="pointer-events-none absolute right-0 top-0 h-[230px] w-full lg:w-[78%]" viewBox="0 0 1100 230" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M120 230C270 150 415 182 585 128C745 76 890 102 1100 16V230H120Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M360 230C495 162 615 190 760 140C890 96 995 110 1100 58V230H360Z" fill="#078443" fillOpacity="0.11" />
          <circle cx="930" cy="96" r="128" fill="#078443" fillOpacity="0.06" />
        </svg>

        <div className="relative z-10 grid grid-cols-1 items-start gap-6 pb-6 pt-4 lg:grid-cols-12">
          <div className="flex flex-col gap-2 pt-2 lg:col-span-9">
            <h1 className="text-[28px] font-extrabold leading-tight tracking-tight text-text lg:text-[34px]">
              Selamat datang di Muse Creative Lab{user ? `, ${user.display_name}` : ""}
            </h1>
            <p className="max-w-2xl text-sm leading-relaxed text-text-muted">
              Platform manajemen multi-agent, multi-account, dan orkestrasi agent dengan Muse Gateway,
              MCP, serta workflow yang terintegrasi.
            </p>
          </div>
          <div className="hidden items-center justify-end lg:col-span-3 lg:flex">
            <img
              src="/mascot-hero.png"
              alt=""
              aria-hidden="true"
              className="h-36 w-36 object-contain mix-blend-multiply drop-shadow-[0_12px_20px_rgba(7,132,67,0.18)] lg:h-44 lg:w-44"
            />
          </div>
        </div>
      </section>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {!data && !error && <p className="text-sm text-text-muted">Memuat…</p>}

      {data && (
        <div className="flex flex-col gap-8">
          {/* ===== KPI ===== */}
          <section className="grid grid-cols-2 gap-4 xl:grid-cols-4">
            {kpis.map((k) => (
              <Card key={k.label} className="flex flex-col justify-between gap-3 p-4">
                <div className="flex items-center gap-3">
                  <span className={`flex h-12 w-12 shrink-0 items-center justify-center rounded-md ${k.chip}`}>
                    <k.icon className="h-6 w-6" />
                  </span>
                  <span className="flex flex-col">
                    <span className="text-2xl font-extrabold leading-tight tabular-nums text-text">{k.value}</span>
                    <span className="text-[13px] text-text-muted">{k.label}</span>
                  </span>
                </div>
                <div className="flex items-end justify-between gap-2">
                  <span className={`flex items-center gap-1 text-[11px] font-semibold ${k.trendColor}`}>
                    <ArrowRight className="h-3 w-3 -rotate-45" /> {k.trend}
                  </span>
                  <Sparkline variant={k.spark} />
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
              <button type="button" onClick={() => navigate("/agents")} className="flex cursor-pointer items-center gap-1 rounded-sm px-2 py-1 text-[13px] font-semibold text-brand-800 hover:bg-brand-100">
                Lihat Semua <ArrowRight className="h-4 w-4" />
              </button>
            </div>

            {data.presence.length === 0 ? (
              <Card className="py-10 text-center text-sm text-text-muted">
                Belum ada agent. Buat agent pertama Anda untuk memulai orkestrasi.
              </Card>
            ) : (
              <div className="grid items-stretch gap-4 md:grid-cols-2 xl:grid-cols-4">
                {data.presence.map((p) => {
                  const cap = p.account_label ? quotaByLabel.get(p.account_label) ?? 0 : 0;
                  return (
                    <Card key={p.id} className="flex flex-col justify-between gap-3 p-4">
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
                        <div>
                          <div className="flex items-center justify-between text-[12px]">
                            <span className="text-text-muted">Kapasitas</span>
                            <span className="font-semibold text-text">{cap}% terpakai</span>
                          </div>
                          <div className="mt-1 h-1.5 w-full rounded-full bg-surface-muted">
                            <div className={`h-1.5 rounded-full ${cap >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${cap}%` }} />
                          </div>
                        </div>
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
                        <button type="button" title="Run task (M2)" disabled className="flex h-9 cursor-not-allowed items-center justify-center rounded-lg bg-brand-100 text-brand-700 opacity-70"><Play className="h-4 w-4" /></button>
                        <button type="button" title="Open chat" onClick={() => navigate("/conversations")} className="flex h-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted"><MessagesSquare className="h-4 w-4" /></button>
                        <button type="button" title="Kelola" onClick={() => navigate("/agents")} className="flex h-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted"><Settings className="h-4 w-4" /></button>
                        <button type="button" title="Lainnya (M2)" disabled className="flex h-9 cursor-not-allowed items-center justify-center rounded-lg border border-border bg-surface text-text-muted opacity-70"><MoreHorizontal className="h-4 w-4" /></button>
                      </div>
                    </Card>
                  );
                })}
              </div>
            )}
          </section>

          {/* ===== ROW 3: GATEWAY + ACTIVITY + RIGHT COLUMN ===== */}
          <section className="grid gap-4 lg:grid-cols-12">
            {/* Gateway (converted topology) */}
            <Card className="flex flex-col gap-4 p-5 lg:col-span-5">
              <header className="flex flex-col gap-2">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Network className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold text-text">Muse Gateway</h2>
                  </div>
                  <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-brand-100 px-2.5 py-0.5 text-[11px] font-semibold text-brand-800">
                    <span className="h-1.5 w-1.5 rounded-full bg-success" aria-hidden="true" /> Gateway Online
                  </span>
                </div>
                <p className="text-[12px] text-text-muted">Pusat orkestrasi, routing, dan komunikasi antar agent.</p>
              </header>

              <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-0 py-1">
                <div className="flex min-w-0 flex-col gap-2">
                  <GatewayNode icon={Users} label="Agents" count={data.counts.total_agents} onClick={() => navigate("/agents")} />
                  <GatewayNode icon={Boxes} label="MCP Tools" count={0} onClick={() => navigate("/mcp")} />
                  <GatewayNode icon={Workflow} label="Workflow" count={0} onClick={() => navigate("/workflows")} />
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
                  <GatewayNode icon={CloudUpload} label="Integrasi Eksternal" count={0} onClick={() => navigate("/mcp")} />
                  <GatewayNode icon={Layers} label="Akun Muse" count={data.counts.connected_accounts} onClick={() => navigate("/accounts")} />
                  <GatewayNode icon={Code2} label="API & Webhook" count={0} onClick={() => navigate("/gateway")} />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-2 rounded-lg border border-border bg-surface-muted px-3 py-2 sm:grid-cols-[1fr_1.35fr_1fr] sm:divide-x sm:divide-border/60">
                <div className="flex items-center gap-2">
                  <Zap className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Latency</span>
                    <span className="whitespace-nowrap text-[13px] font-semibold tabular-nums text-text">—</span>
                  </span>
                </div>
                <div className="flex items-center gap-2 sm:pl-3">
                  <BarChart3 className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Throughput</span>
                    <span className="whitespace-nowrap text-[13px] font-semibold tabular-nums text-text">—</span>
                  </span>
                </div>
                <div className="flex items-center gap-2 sm:pl-3">
                  <ShieldCheck className="h-4 w-4 shrink-0 text-brand-800" />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-[11px] text-text-muted">Uptime</span>
                    <span className="text-[13px] font-semibold tabular-nums text-text">—</span>
                  </span>
                </div>
              </div>
              <p className="text-[11px] text-text-muted">Metrik real-time aktif mulai M6.</p>
            </Card>

            {/* Activity timeline */}
            <Card className="flex flex-col gap-4 p-5 lg:col-span-4">
              <header className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <CalendarDays className="h-5 w-5 shrink-0 text-brand-800" />
                  <h2 className="text-[15px] font-bold text-text">Aktivitas Terbaru</h2>
                </div>
                <button type="button" onClick={() => navigate("/audit")} className="cursor-pointer text-[12px] font-semibold text-brand-800 hover:underline">Lihat Semua</button>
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
                          <span className="shrink-0 text-[11px] tabular-nums text-text-muted">{clockTime(a.created_at)}</span>
                        </div>
                        <p className="truncate text-[12px] text-text-muted">{a.resource_type} · {relTime(a.created_at)}</p>
                      </div>
                    </li>
                  ))}
                </ol>
              )}
            </Card>

            {/* Right column */}
            <div className="flex flex-col gap-4 lg:col-span-3">
              <Card className="flex flex-col gap-3 p-5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <MessagesSquare className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold leading-tight text-text">Agent Room (Kolaborasi)</h2>
                  </div>
                  <button type="button" onClick={() => navigate("/conversations")} className="cursor-pointer text-[12px] font-semibold text-brand-800 hover:underline">Lihat Semua</button>
                </div>
                <p className="rounded-lg bg-surface-muted p-3 text-[12px] text-text-muted">
                  Belum ada room. Fitur kolaborasi room tiba di M2.
                </p>
              </Card>

              <Card className="flex flex-col gap-3 p-5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Workflow className="h-5 w-5 shrink-0 text-brand-800" />
                    <h2 className="text-[15px] font-bold leading-tight text-text">Workflow & Automasi</h2>
                  </div>
                  <button type="button" onClick={() => navigate("/workflows")} className="cursor-pointer text-[12px] font-semibold text-brand-800 hover:underline">Lihat Semua</button>
                </div>
                <div className="grid grid-cols-3 gap-2 text-center">
                  <div className="rounded-lg bg-surface-muted p-3">
                    <Play className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">0</p>
                    <p className="text-[10px] leading-tight text-text-muted">Workflow Aktif</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-3">
                    <ShieldCheck className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">0</p>
                    <p className="text-[10px] leading-tight text-text-muted">Eksekusi (7 hari)</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-3">
                    <Workflow className="mx-auto h-4 w-4 text-brand-700" />
                    <p className="mt-1 text-lg font-extrabold text-text">—</p>
                    <p className="text-[10px] leading-tight text-text-muted">Tingkat Sukses</p>
                  </div>
                </div>
                <p className="text-[11px] text-text-muted">Workflow engine tiba di M6.</p>
              </Card>
            </div>
          </section>
        </div>
      )}
    </div>
  );
}