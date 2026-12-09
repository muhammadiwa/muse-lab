import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Users, UserRound, Layers, Share2, Play, MessagesSquare, Settings, MoreHorizontal,
  Network, CalendarDays, ArrowRight, CheckCircle2, Workflow, Boxes, Code2, CloudUpload,
} from "lucide-react";
import { api, type ActivityItem, type DashboardSummary } from "../lib/api";
import { useSession } from "../lib/session";
import { Card, StatusPill } from "../components/ui";

function relTime(iso: string): string {
  const d = new Date(iso).getTime();
  const diff = Date.now() - d;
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

function Sparkline({ color }: { color: string }) {
  return (
    <svg viewBox="0 0 96 28" className="h-7 w-24" aria-hidden="true" preserveAspectRatio="none">
      <path d="M0 22 L16 18 L32 20 L48 12 L64 14 L80 6 L96 8 L96 28 L0 28 Z" fill={color} opacity="0.15" />
      <path d="M0 22 L16 18 L32 20 L48 12 L64 14 L80 6 L96 8" fill="none" stroke={color} strokeWidth="2" strokeLinecap="round" />
    </svg>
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
        { icon: Users, chip: "bg-brand-100 text-brand-700", value: String(data.counts.active_agents), label: "Agent Aktif", trend: `dari ${data.counts.total_agents} agent`, trendColor: "text-brand-700", spark: "#078443" },
        { icon: UserRound, chip: "bg-warning/15 text-warning", value: String(data.counts.connected_accounts), label: "Akun Muse", trend: `${data.counts.healthy_accounts} sehat`, trendColor: "text-warning", spark: "#E8890C" },
        { icon: Layers, chip: "bg-brand-100 text-brand-700", value: "—", label: "Total Task", trend: "mulai M2", trendColor: "text-text-muted", spark: "#078443" },
        { icon: Share2, chip: "bg-[#EDE9FE] text-[#7C3AED]", value: "—", label: "Agent Room", trend: "mulai M2", trendColor: "text-[#7C3AED]", spark: "#7C3AED" },
      ]
    : [];

  return (
    <div>
      {/* hero (no card, mascot on wave confined to hero area) */}
      <section className="relative mb-8 min-h-[150px]">
        <div className="pointer-events-none absolute right-0 top-0 hidden h-[150px] w-[40%] lg:block" aria-hidden="true">
          <svg className="absolute inset-x-0 bottom-0 h-16 w-full" viewBox="0 0 480 64" preserveAspectRatio="none" fill="none">
            <path d="M0 36C80 20 160 44 240 32C320 20 400 14 480 28V64H0Z" fill="#DDF5E6" opacity="0.9" />
            <path d="M0 48C90 40 180 56 270 46C360 38 420 34 480 42V64H0Z" fill="#B9EBCB" opacity="0.6" />
          </svg>
          <img src="/mascot-login.png" alt="" className="absolute bottom-4 right-4 h-32 object-contain" />
        </div>
        <h1 className="max-w-2xl text-[30px] font-extrabold leading-tight tracking-tight text-text">
          Selamat datang di Muse Creative Lab{user ? `, ${user.display_name}` : ""}
        </h1>
        <p className="mt-2 max-w-xl text-sm leading-relaxed text-text-muted">
          Platform manajemen multi-agent, multi-account, dan orkestrasi agent dengan Muse Gateway,
          MCP, serta workflow yang terintegrasi.
        </p>
      </section>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {!data && !error && <p className="text-sm text-text-muted">Memuat…</p>}

      {data && (
        <>
          {/* KPI */}
          <div className="grid grid-cols-2 gap-4 xl:grid-cols-4">
            {kpis.map((k) => (
              <Card key={k.label} className="p-4">
                <div className="flex items-center gap-3">
                  <span className={`rounded-xl p-2.5 ${k.chip}`}><k.icon className="h-5 w-5" /></span>
                  <div>
                    <p className="text-2xl font-extrabold leading-none tracking-tight text-text">{k.value}</p>
                    <p className="mt-1 text-[13px] font-medium text-text-muted">{k.label}</p>
                  </div>
                </div>
                <div className="mt-3 flex items-end justify-between gap-2">
                  <span className={`flex items-center gap-1 text-[11px] font-semibold ${k.trendColor}`}>
                    <ArrowRight className="h-3 w-3 -rotate-45" /> {k.trend}
                  </span>
                  <Sparkline color={k.spark} />
                </div>
              </Card>
            ))}
          </div>

          {/* Agent Aktif */}
          <div className="mt-8 flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-lg font-bold text-text">
              <Users className="h-5 w-5 text-brand-700" /> Agent Aktif ({data.presence.length})
            </h2>
            <button type="button" onClick={() => navigate("/agents")} className="flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-brand-700 hover:underline">
              Lihat Semua <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>

          {data.presence.length === 0 ? (
            <Card className="mt-4 py-10 text-center text-sm text-text-muted">
              Belum ada agent. Buat agent pertama Anda untuk memulai orkestrasi.
            </Card>
          ) : (
            <div className="mt-4 grid gap-4 md:grid-cols-2 xl:grid-cols-4">
              {data.presence.map((p) => {
                const cap = p.account_label ? quotaByLabel.get(p.account_label) ?? 0 : 0;
                return (
                  <Card key={p.id} className="flex flex-col p-4">
                    <div className="flex items-start gap-3">
                      <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-brand-100 text-sm font-bold text-brand-800">
                        {p.name.slice(0, 1).toUpperCase()}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-start justify-between gap-2">
                          <p className="truncate text-[15px] font-bold text-text">{p.name}</p>
                          <StatusPill status={p.status} />
                        </div>
                        <p className="truncate text-[12px] text-text-muted">{p.persona || p.role || "—"}</p>
                      </div>
                    </div>
                    <p className="mt-3 line-clamp-3 text-[12px] leading-relaxed text-text-muted">
                      {p.description ?? p.persona ?? "—"}
                    </p>
                    <div className="mt-3">
                      <div className="flex items-center justify-between text-[12px]">
                        <span className="text-text-muted">Kapasitas</span>
                        <span className="font-semibold text-text">{cap}% terpakai</span>
                      </div>
                      <div className="mt-1 h-1.5 w-full rounded-full bg-surface-muted">
                        <div className={`h-1.5 rounded-full ${cap >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${cap}%` }} />
                      </div>
                    </div>
                    <div className="mt-3 space-y-1 text-[12px]">
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5 text-text-muted"><CheckCircle2 className="h-3.5 w-3.5" /> Sesi</span>
                        <span className="font-semibold capitalize text-text">{p.status}</span>
                      </div>
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5 text-text-muted"><UserRound className="h-3.5 w-3.5" /> Akun</span>
                        <span className="font-semibold text-text">{p.account_label ?? "—"}</span>
                      </div>
                    </div>
                    <div className="mt-auto grid grid-cols-4 gap-1.5 pt-4">
                      <button type="button" title="Run task (M2)" disabled className="flex h-9 cursor-not-allowed items-center justify-center rounded-lg bg-brand-100 text-brand-700 opacity-60"><Play className="h-4 w-4" /></button>
                      <button type="button" title="Open chat" onClick={() => navigate("/conversations")} className="flex h-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted"><MessagesSquare className="h-4 w-4" /></button>
                      <button type="button" title="Kelola" onClick={() => navigate("/agents")} className="flex h-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted hover:bg-surface-muted"><Settings className="h-4 w-4" /></button>
                      <button type="button" title="Lainnya (M2)" disabled className="flex h-9 cursor-not-allowed items-center justify-center rounded-lg border border-border bg-surface text-text-muted opacity-60"><MoreHorizontal className="h-4 w-4" /></button>
                    </div>
                  </Card>
                );
              })}
            </div>
          )}

          {/* bottom 3 columns */}
          <div className="mt-8 grid gap-4 xl:grid-cols-3">
            {/* gateway topology */}
            <Card className="p-5">
              <div className="flex items-center justify-between">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Network className="h-4 w-4 text-brand-700" /> Muse Gateway</h2>
                <StatusPill status="connected" />
              </div>
              <p className="mt-1 text-[12px] text-text-muted">Pusat orkestrasi, routing, dan komunikasi antar agent.</p>
              <div className="mt-5 grid grid-cols-[1fr_auto_1fr] items-center gap-2">
                <div className="space-y-2">
                  <TopoBox icon={Users} label="Agents" count={data.counts.total_agents} />
                  <TopoBox icon={Boxes} label="MCP Tools" count={0} />
                  <TopoBox icon={Workflow} label="Workflow" count={0} />
                </div>
                <div className="flex flex-col items-center px-1">
                  <div className="flex h-14 w-14 items-center justify-center rounded-xl bg-brand-700 text-white shadow-md">
                    <svg viewBox="0 0 28 24" className="h-6 w-7" aria-hidden="true"><path d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" /></svg>
                  </div>
                  <p className="mt-1 text-center text-[10px] font-semibold text-text-muted">Muse Gateway<br />(Orchestrator)</p>
                </div>
                <div className="space-y-2">
                  <TopoBox icon={CloudUpload} label="Integrasi Eksternal" count={0} />
                  <TopoBox icon={Layers} label="Akun Muse" count={data.counts.connected_accounts} />
                  <TopoBox icon={Code2} label="API & Webhook" count={0} />
                </div>
              </div>
              <div className="mt-5 grid grid-cols-3 gap-2">
                <StatBox icon={Play} label="Latency" value="—" />
                <StatBox icon={Network} label="Throughput" value="—" />
                <StatBox icon={CheckCircle2} label="Uptime" value="—" />
              </div>
              <p className="mt-2 text-[11px] text-text-muted">Metrik real-time aktif mulai M6.</p>
            </Card>

            {/* activity timeline */}
            <Card className="p-5">
              <div className="flex items-center justify-between">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><CalendarDays className="h-4 w-4 text-brand-700" /> Aktivitas Terbaru</h2>
                <button type="button" onClick={() => navigate("/audit")} className="cursor-pointer text-[12px] font-semibold text-brand-700 hover:underline">Lihat Semua</button>
              </div>
              {activity.length === 0 ? (
                <p className="mt-4 text-sm text-text-muted">Belum ada aktivitas.</p>
              ) : (
                <ul className="mt-4 space-y-0">
                  {activity.map((a, i) => (
                    <li key={i} className="relative flex gap-3 pb-4 last:pb-0">
                      {i < activity.length - 1 && <span className="absolute left-[13px] top-7 h-full w-px bg-border" aria-hidden="true" />}
                      <span className="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-brand-100 text-brand-700"><CheckCircle2 className="h-4 w-4" /></span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-baseline justify-between gap-2">
                          <p className="truncate text-[13px] font-semibold capitalize text-text">{activityTitle(a)}</p>
                          <span className="shrink-0 text-[11px] text-text-muted">{clockTime(a.created_at)}</span>
                        </div>
                        <p className="truncate text-[12px] text-text-muted">{a.resource_type} · {relTime(a.created_at)}</p>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </Card>

            {/* right column */}
            <div className="space-y-4">
              <Card className="p-5">
                <div className="flex items-center justify-between">
                  <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><MessagesSquare className="h-4 w-4 text-brand-700" /> Agent Room (Kolaborasi)</h2>
                  <button type="button" onClick={() => navigate("/conversations")} className="cursor-pointer text-[12px] font-semibold text-brand-700 hover:underline">Lihat Semua</button>
                </div>
                <p className="mt-3 rounded-lg bg-surface-muted p-3 text-[12px] text-text-muted">
                  Belum ada room. Fitur kolaborasi room tiba di M2.
                </p>
              </Card>
              <Card className="p-5">
                <div className="flex items-center justify-between">
                  <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Workflow className="h-4 w-4 text-brand-700" /> Workflow & Automasi</h2>
                  <button type="button" onClick={() => navigate("/workflows")} className="cursor-pointer text-[12px] font-semibold text-brand-700 hover:underline">Lihat Semua</button>
                </div>
                <div className="mt-3 grid grid-cols-3 gap-2 text-center">
                  <Tile icon={Play} value="0" label="Workflow Aktif" />
                  <Tile icon={CheckCircle2} value="0" label="Eksekusi (7 hari)" />
                  <Tile icon={Workflow} value="—" label="Tingkat Sukses" />
                </div>
                <p className="mt-2 text-[11px] text-text-muted">Workflow engine tiba di M6.</p>
              </Card>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

function TopoBox({ icon: Icon, label, count }: { icon: typeof Users; label: string; count: number }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border bg-surface px-2.5 py-2">
      <Icon className="h-3.5 w-3.5 shrink-0 text-brand-700" />
      <span className="min-w-0 flex-1 truncate text-[11px] font-semibold text-text">{label}</span>
      <span className="text-[11px] text-text-muted">({count})</span>
    </div>
  );
}

function StatBox({ icon: Icon, label, value }: { icon: typeof Users; label: string; value: string }) {
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border p-2.5">
      <Icon className="h-3.5 w-3.5 shrink-0 text-brand-700" />
      <div className="min-w-0">
        <p className="truncate text-[10px] text-text-muted">{label}</p>
        <p className="text-[13px] font-bold text-text">{value}</p>
      </div>
    </div>
  );
}

function Tile({ icon: Icon, value, label }: { icon: typeof Users; value: string; label: string }) {
  return (
    <div className="rounded-lg bg-surface-muted p-3">
      <Icon className="mx-auto h-4 w-4 text-brand-700" />
      <p className="mt-1 text-lg font-extrabold text-text">{value}</p>
      <p className="text-[10px] leading-tight text-text-muted">{label}</p>
    </div>
  );
}