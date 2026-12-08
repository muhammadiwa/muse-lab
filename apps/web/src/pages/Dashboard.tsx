import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Bot, Users, Plug, Workflow, MessagesSquare, ArrowRight, Activity } from "lucide-react";
import { api, type DashboardSummary } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, StatusPill } from "../components/ui";

export function Dashboard() {
  const { workspace } = useSession();
  const [data, setData] = useState<DashboardSummary | null>(null);
  const [error, setError] = useState("");
  const navigate = useNavigate();

  useEffect(() => {
    if (!workspace) return;
    setError("");
    api
      .get<DashboardSummary>("/dashboard/summary")
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat dashboard"));
  }, [workspace]);

  const kpis = data
    ? [
        { label: "Active Agents", value: String(data.counts.active_agents), pill: `${data.counts.total_agents} total`, icon: Bot, chip: "bg-brand-100 text-brand-700" },
        { label: "Connected Muse", value: String(data.counts.connected_accounts), pill: `${data.counts.healthy_accounts} sehat`, icon: Users, chip: "bg-info/10 text-info" },
        { label: "MCP Tools", value: "—", pill: "M4", icon: Plug, chip: "bg-warning/10 text-warning" },
        { label: "Active Workflows", value: "—", pill: "M6", icon: Workflow, chip: "bg-brand-100 text-brand-700" },
        { label: "Total Messages", value: "—", pill: "M2", icon: MessagesSquare, chip: "bg-info/10 text-info" },
      ]
    : [];

  return (
    <div>
      <PageHeader
        crumbs={["AI AGENT PLATFORM", (workspace?.name ?? "").toUpperCase(), "DASHBOARD"]}
        title={`Selamat datang di ${workspace?.name ?? "Muse Agent Platform"}`}
        description="Kelola banyak akun Muse, jalankan multi-agen, hubungkan dengan MCP, dan bangun kolaborasi agent yang cerdas dalam satu platform."
        actions={
          <Button onClick={() => navigate("/agents?new=1")}>+ Buat Agent</Button>
        }
      />

      {error && (
        <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>
      )}

      {!data && !error && <p className="text-sm text-text-muted">Memuat…</p>}

      {data && (
        <>
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
            {kpis.map((k) => (
              <Card key={k.label} className="p-4">
                <div className="flex items-start justify-between">
                  <p className="text-[13px] font-medium text-text-muted">{k.label}</p>
                  <span className={`rounded-md p-1.5 ${k.chip}`}>
                    <k.icon className="h-4 w-4" />
                  </span>
                </div>
                <p className="mt-2 text-3xl font-extrabold tracking-tight text-text">{k.value}</p>
                <span className="mt-2 inline-block rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
                  {k.pill}
                </span>
              </Card>
            ))}
          </div>

          <div className="mt-8 flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-lg font-bold text-text">
              Agent Aktif
              <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
                {data.presence.length} agent
              </span>
            </h2>
            <button
              type="button"
              onClick={() => navigate("/agents")}
              className="flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-brand-700 hover:underline"
            >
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
                  <p className="mt-2 text-[12px] text-text-muted">
                    Akun: <span className="font-semibold text-text">{p.account_label ?? "belum di-bind"}</span>
                  </p>
                  <div className="mt-auto pt-4">
                    <Button variant="secondary" className="w-full" onClick={() => navigate("/conversations")}>
                      <MessagesSquare className="h-4 w-4" /> Open Chat
                    </Button>
                  </div>
                </Card>
              ))}
            </div>
          )}

          <div className="mt-8 grid gap-4 lg:grid-cols-3">
            <Card className="p-5 lg:col-span-2">
              <div className="flex items-center justify-between">
                <h2 className="text-[15px] font-bold text-text">Aktivitas & Eksekusi Workflow Terbaru</h2>
                <span className="text-[11px] font-semibold text-text-muted">Real-time log</span>
              </div>
              <div className="mt-4 flex items-center gap-3 rounded-lg bg-surface-muted p-4 text-sm text-text-muted">
                <Activity className="h-4 w-4" />
                Belum ada aktivitas. Task, run, dan event akan tampil di sini mulai M2.
              </div>
            </Card>

            <Card className="p-5">
              <div className="flex items-center justify-between">
                <h2 className="text-[15px] font-bold text-text">Muse Gateway</h2>
                <StatusPill status="connected" />
              </div>
              <div className="mt-4 grid grid-cols-2 gap-3">
                <div className="rounded-lg border border-border p-3">
                  <p className="text-[11px] text-text-muted">Latency</p>
                  <p className="text-lg font-bold text-text">—</p>
                </div>
                <div className="rounded-lg border border-border p-3">
                  <p className="text-[11px] text-text-muted">Throughput</p>
                  <p className="text-lg font-bold text-text">—</p>
                </div>
              </div>
              <p className="mt-4 text-[13px] font-semibold text-text">Koneksi MCP Aktif</p>
              <p className="mt-1 text-[12px] text-text-muted">Belum ada server MCP (M4).</p>
              <Button variant="secondary" className="mt-4 w-full" onClick={() => navigate("/gateway")}>
                Buka Muse Gateway
              </Button>
            </Card>
          </div>
        </>
      )}
    </div>
  );
}