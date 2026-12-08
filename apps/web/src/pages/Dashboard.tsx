import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Bot, Users, ListChecks, MessagesSquare, Play, Settings, MoreHorizontal,
  Activity, Network, Workflow, ArrowRight, CheckCircle2, Sparkles,
} from "lucide-react";
import { api, type ActivityItem, type DashboardSummary } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Card, StatusPill } from "../components/ui";

function activityLabel(item: ActivityItem): string {
  const action = item.action.split(".").slice(-1)[0].replace(/_/g, " ");
  return `${action} ${item.resource_type}`;
}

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
    api.get<{ activity: ActivityItem[] }>("/activity?limit=8").then((r) => setActivity(r.activity)).catch(() => {});
  }, [workspace]);

  const kpis = data
    ? [
        { label: "Agent Aktif", value: String(data.counts.active_agents), sub: `dari ${data.counts.total_agents} agent`, icon: Bot, chip: "bg-brand-100 text-brand-700" },
        { label: "Akun Muse", value: String(data.counts.connected_accounts), sub: `${data.counts.healthy_accounts} sehat`, icon: Users, chip: "bg-warning/10 text-warning" },
        { label: "Total Task", value: "—", sub: "mulai M2", icon: ListChecks, chip: "bg-info/10 text-info" },
        { label: "Agent Room", value: "—", sub: "mulai M2", icon: MessagesSquare, chip: "bg-brand-100 text-brand-700" },
      ]
    : [];

  return (
    <div>
      <PageHeader
        crumbs={[]}
        title="Dashboard"
        description=""
      />

      {/* hero */}
      <div className="relative mb-6 overflow-hidden rounded-card border border-border bg-surface p-6 sm:p-8">
        <div className="relative z-10 max-w-xl">
          <h1 className="text-2xl font-extrabold tracking-tight text-text">
            Selamat datang di Muse Creative Lab{user ? `, ${user.display_name.split(" ")[0]}` : ""}
          </h1>
          <p className="mt-2 text-sm text-text-muted">
            Kelola banyak akun Muse, jalankan multi-agen, hubungkan dengan MCP, dan
            bangun kolaborasi agent yang cerdas dalam satu platform.
          </p>
          <div className="mt-4 flex gap-2">
            <button
              type="button"
              onClick={() => navigate("/agents/new")}
              className="inline-flex cursor-pointer items-center gap-2 rounded-md bg-brand-700 px-4 py-2 text-sm font-semibold text-white hover:bg-brand-800"
            >
              <Sparkles className="h-4 w-4" /> Buat Agent
            </button>
            <button
              type="button"
              onClick={() => navigate("/accounts")}
              className="inline-flex cursor-pointer items-center gap-2 rounded-md border border-border bg-surface px-4 py-2 text-sm font-semibold text-text hover:bg-surface-muted"
            >
              Hubungkan Akun
            </button>
          </div>
        </div>
        <img
          src="/mascot-register.png"
          alt=""
          aria-hidden="true"
          className="pointer-events-none absolute -right-4 bottom-0 hidden h-36 object-contain md:block"
        />
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      {!data && !error && <p className="text-sm text-text-muted">Memuat…</p>}

      {data && (
        <>
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
            {kpis.map((k) => (
              <Card key={k.label} className="p-4">
                <div className="flex items-center gap-3">
                  <span className={`rounded-xl p-2.5 ${k.chip}`}>
                    <k.icon className="h-5 w-5" />
                  </span>
                  <div>
                    <p className="text-3xl font-extrabold tracking-tight text-text">{k.value}</p>
                    <p className="text-[13px] font-medium text-text-muted">{k.label}</p>
                  </div>
                </div>
                <p className="mt-3 text-[11px] font-medium text-text-muted">{k.sub}</p>
              </Card>
            ))}
          </div>

          <div className="mt-8 flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-lg font-bold text-text">
              <Bot className="h-5 w-5 text-brand-700" /> Agent Aktif
              <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
                {data.presence.length} agent
              </span>
            </h2>
            <button type="button" onClick={() => navigate("/agents")} className="flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-brand-700 hover:underline">
              Lihat Semua <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>

          {data.presence.length === 0 ? (
            <Card className="mt-4 text-center text-sm text-text-muted">
              Belum ada agent. Buat agent pertama Anda untuk memulai orkestrasi.
            </Card>
          ) : (
            <div className="mt-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              {data.presence.map((p) => (
                <Card key={p.id} className="flex flex-col p-4">
                  <div className="flex items-start justify-between gap-2">
                    <span className="flex h-10 w-10 items-center justify-center rounded-full bg-brand-100 text-sm font-bold text-brand-800">
                      {p.name.slice(0, 1).toUpperCase()}
                    </span>
                    <StatusPill status={p.status} />
                  </div>
                  <h3 className="mt-3 text-[15px] font-bold text-text">{p.name}</h3>
                  <p className="text-[12px] text-text-muted">{p.persona || p.role || "—"}</p>
                  <div className="mt-3 space-y-1 text-[12px] text-text-muted">
                    <p>Sesi: <span className="font-semibold text-text">{p.status}</span></p>
                    <p>Akun: <span className="font-semibold text-text">{p.account_label ?? "belum di-bind"}</span></p>
                  </div>
                  <div className="mt-auto flex gap-1.5 pt-4">
                    <IconBtn title="Run task (M2)" disabled><Play className="h-4 w-4" /></IconBtn>
                    <IconBtn title="Open chat" onClick={() => navigate("/conversations")}><MessagesSquare className="h-4 w-4" /></IconBtn>
                    <IconBtn title="Kelola" onClick={() => navigate("/agents")}><Settings className="h-4 w-4" /></IconBtn>
                    <IconBtn title="Lainnya (M2)" disabled><MoreHorizontal className="h-4 w-4" /></IconBtn>
                  </div>
                </Card>
              ))}
            </div>
          )}

          <div className="mt-8 grid gap-4 lg:grid-cols-3">
            {/* gateway */}
            <Card className="p-5">
              <div className="flex items-center justify-between">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text">
                  <Network className="h-4 w-4 text-brand-700" /> Muse Gateway
                </h2>
                <StatusPill status="connected" />
              </div>
              <div className="mt-4 flex items-center justify-center gap-2 text-[12px]">
                <span className="rounded-lg border border-border bg-surface-muted px-2 py-1 text-text">Agents ({data.counts.total_agents})</span>
                <span className="text-text-muted">→</span>
                <span className="flex items-center gap-1 rounded-lg bg-brand-700 px-2 py-1 text-white">Muse Gateway</span>
                <span className="text-text-muted">→</span>
                <span className="rounded-lg border border-border bg-surface-muted px-2 py-1 text-text">MCP / API</span>
              </div>
              <div className="mt-4 grid grid-cols-3 gap-2">
                <StatBox label="Latency" value="—" />
                <StatBox label="Throughput" value="—" />
                <StatBox label="Uptime" value="—" />
              </div>
              <p className="mt-3 text-[11px] text-text-muted">Metrik real-time aktif mulai M6.</p>
            </Card>

            {/* activity */}
            <Card className="p-5">
              <div className="flex items-center justify-between">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text">
                  <Activity className="h-4 w-4 text-brand-700" /> Aktivitas Terbaru
                </h2>
              </div>
              {activity.length === 0 ? (
                <p className="mt-4 text-sm text-text-muted">Belum ada aktivitas.</p>
              ) : (
                <ul className="mt-4 space-y-3">
                  {activity.slice(0, 5).map((a, i) => (
                    <li key={i} className="flex gap-3">
                      <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-success" />
                      <div className="min-w-0">
                        <p className="truncate text-[13px] capitalize text-text">{activityLabel(a)}</p>
                        <p className="text-[11px] text-text-muted">{relTime(a.created_at)}</p>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </Card>

            {/* right column */}
            <div className="space-y-4">
              <Card className="p-5">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text">
                  <MessagesSquare className="h-4 w-4 text-brand-700" /> Agent Room
                </h2>
                <p className="mt-3 text-sm text-text-muted">
                  Belum ada room. Fitur kolaborasi room tiba di M2.
                </p>
              </Card>
              <Card className="p-5">
                <h2 className="flex items-center gap-2 text-[15px] font-bold text-text">
                  <Workflow className="h-4 w-4 text-brand-700" /> Workflow & Automasi
                </h2>
                <div className="mt-3 grid grid-cols-3 gap-2 text-center">
                  <div className="rounded-lg bg-surface-muted p-2">
                    <p className="text-lg font-bold text-text">—</p>
                    <p className="text-[10px] text-text-muted">Aktif</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-2">
                    <p className="text-lg font-bold text-text">—</p>
                    <p className="text-[10px] text-text-muted">Eksekusi</p>
                  </div>
                  <div className="rounded-lg bg-surface-muted p-2">
                    <p className="text-lg font-bold text-text">—</p>
                    <p className="text-[10px] text-text-muted">Sukses</p>
                  </div>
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

function StatBox({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-border p-2 text-center">
      <p className="text-lg font-bold text-text">{value}</p>
      <p className="text-[10px] text-text-muted">{label}</p>
    </div>
  );
}

function IconBtn({ title, onClick, disabled, children }: { title: string; onClick?: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button
      type="button"
      title={title}
      onClick={onClick}
      disabled={disabled}
      className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text disabled:cursor-not-allowed disabled:opacity-40"
    >
      {children}
    </button>
  );
}