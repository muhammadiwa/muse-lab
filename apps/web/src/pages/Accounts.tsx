import { useCallback, useEffect, useMemo, useState } from "react";
import { Plus, RefreshCw, Zap, MoreHorizontal, Lock, X } from "lucide-react";
import { api, type Account, type ActivityItem } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Input, Modal, StatusPill } from "../components/ui";

type Filter = "all" | "active" | "limit";
type Tab = "overview" | "agents" | "quota" | "session" | "log";

const AVATAR_BG = ["bg-brand-700 text-white", "bg-info/15 text-info", "bg-warning/15 text-warning", "bg-surface-muted text-text-muted"];

function relTime(iso?: string): string {
  if (!iso) return "—";
  const diff = Date.now() - new Date(iso).getTime();
  const m = Math.floor(diff / 60000);
  if (m < 1) return "baru saja";
  if (m < 60) return `${m} menit lalu`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h} jam lalu`;
  return `${Math.floor(h / 24)} hari lalu`;
}

function authType(provider: string): string {
  return provider === "mock" ? "Mock Credential" : "Session Cookie";
}

export function Accounts() {
  const { workspace } = useSession();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("overview");
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const [open, setOpen] = useState(false);
  const [label, setLabel] = useState("");
  const [credential, setCredential] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(() => {
    if (!workspace) return;
    api.get<{ accounts: Account[] }>("/accounts")
      .then((r) => setAccounts(r.accounts))
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace]);

  useEffect(load, [load]);

  const selected = accounts.find((a) => a.id === selectedId) ?? null;

  useEffect(() => {
    if (selected && tab === "log") {
      api.get<{ activity: ActivityItem[] }>("/activity?limit=50")
        .then((r) => setActivity(r.activity.filter((a) => a.resource_id === selected.id)))
        .catch(() => setActivity([]));
    }
  }, [selected, tab]);

  const filtered = useMemo(() => {
    let list = accounts;
    if (filter === "active") list = list.filter((a) => a.connection_status === "connected");
    if (filter === "limit") list = list.filter((a) => (a.quota?.percent_used ?? 0) >= 80);
    return list;
  }, [accounts, filter]);

  const activeCount = accounts.filter((a) => a.connection_status === "connected").length;
  const limitCount = accounts.filter((a) => (a.quota?.percent_used ?? 0) >= 80).length;
  const totalAgents = accounts.reduce((s, a) => s + a.bound_count, 0);
  const avgQuota = accounts.length ? Math.round(accounts.reduce((s, a) => s + (a.quota?.percent_used ?? 0), 0) / accounts.length) : 0;
  const onlinePct = accounts.length ? Math.round((activeCount / accounts.length) * 100) : 0;

  async function connect(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy("connect");
    try {
      const acc = await api.post<Account>("/accounts/connect", { provider_key: "mock", label, credential });
      setOpen(false); setLabel(""); setCredential("");
      setSelectedId(acc.id); setTab("overview");
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menghubungkan");
    } finally {
      setBusy("");
    }
  }

  async function health(id: string) {
    setError(""); setBusy(id);
    try { await api.post(`/accounts/${id}/health-check`); load(); }
    catch (err) { setError(err instanceof Error ? err.message : "Health check gagal"); }
    finally { setBusy(""); }
  }

  async function disable(id: string) {
    setError(""); setBusy(id);
    try { await api.post(`/accounts/${id}/disable`); setSelectedId(null); load(); }
    catch (err) { setError(err instanceof Error ? err.message : "Gagal menonaktifkan"); }
    finally { setBusy(""); }
  }

  return (
    <div>
      <PageHeader
        title="Manajemen Akun Muse"
        description="Kelola banyak akun Muse, atur kuota sesi OAuth, dan distribusikan ke seluruh agent aktif."
        actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Tambah Akun Muse</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      {/* KPI row */}
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Kpi label="Total Akun" value={String(accounts.length)} right={<span className="text-[12px] text-text-muted">Enterprise Pool</span>} />
        <Kpi label="Akun Aktif" value={String(activeCount)} right={<span className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">{onlinePct}% Online</span>} />
        <Kpi label="Agent Terhubung" value={String(totalAgents)} right={<span className="text-[12px] text-text-muted">Terdistribusi</span>} />
        <Kpi label="Total Pemakaian" value={`${avgQuota}%`} right={<span className="text-[12px] text-text-muted">rata-rata kuota</span>} />
      </div>

      {/* filter row */}
      <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-2">
          <Chip active={filter === "all"} onClick={() => setFilter("all")}>Semua ({accounts.length})</Chip>
          <Chip active={filter === "active"} onClick={() => setFilter("active")}>Aktif ({activeCount})</Chip>
          <Chip active={filter === "limit"} onClick={() => setFilter("limit")}>Mendekati Batas ({limitCount})</Chip>
        </div>
        <select aria-label="Filter autentikasi" className="cursor-pointer rounded-full border border-border bg-surface px-3 py-1.5 text-[13px] font-medium text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30">
          <option>Semua Autentikasi</option>
          <option>Mock Credential</option>
          <option>Session Cookie</option>
        </select>
      </div>

      {/* table */}
      <Card className="mt-4 overflow-x-auto p-0">
        {filtered.length === 0 ? (
          <p className="p-8 text-center text-sm text-text-muted">Belum ada akun. Hubungkan akun pertama Anda.</p>
        ) : (
          <table className="w-full min-w-[860px] text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
              <tr>
                <th className="px-4 py-3 font-semibold">Akun</th>
                <th className="px-4 py-3 font-semibold">Email / Autentikasi</th>
                <th className="px-4 py-3 font-semibold">Status</th>
                <th className="px-4 py-3 font-semibold">Kuota</th>
                <th className="px-4 py-3 font-semibold">Pemakaian</th>
                <th className="px-4 py-3 font-semibold">Agent</th>
                <th className="px-4 py-3 font-semibold">Aktivitas Terakhir</th>
                <th className="px-4 py-3 font-semibold">Aksi</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((a, i) => (
                <tr
                  key={a.id}
                  onClick={() => { setSelectedId(a.id); setTab("overview"); }}
                  className={`cursor-pointer border-b border-border last:border-0 ${selectedId === a.id ? "bg-brand-50" : "hover:bg-surface-muted/60"}`}
                >
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2.5">
                      <span className={`flex h-9 w-9 items-center justify-center rounded-lg text-sm font-bold ${AVATAR_BG[i % AVATAR_BG.length]}`}>{a.label.slice(0, 1).toUpperCase()}</span>
                      <span className="font-bold text-text">{a.label}</span>
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <p className="text-text">{a.display_identity ?? "—"}</p>
                    <p className="text-[11px] text-text-muted">{authType(a.provider_key)}</p>
                  </td>
                  <td className="px-4 py-3"><StatusPill status={a.connection_status} /></td>
                  <td className="px-4 py-3 text-text">{a.quota?.text ?? "—"}</td>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      <div className="h-1.5 w-24 rounded-full bg-surface-muted">
                        <div className={`h-1.5 rounded-full ${(a.quota?.percent_used ?? 0) >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${a.quota?.percent_used ?? 0}%` }} />
                      </div>
                      <span className="text-[12px] text-text-muted">{a.quota?.percent_used ?? 0}%</span>
                    </div>
                  </td>
                  <td className="px-4 py-3 text-text-muted">{a.bound_count} Agent</td>
                  <td className={`px-4 py-3 text-[13px] ${a.connection_status === "connected" ? "text-brand-700" : "text-text-muted"}`}>{relTime(a.health_checked_at)}</td>
                  <td className="px-4 py-3" onClick={(e) => e.stopPropagation()}>
                    <div className="flex gap-1">
                      <IconBtn title="Uji koneksi" loading={busy === a.id} onClick={() => health(a.id)}><Zap className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Refresh" loading={busy === a.id} onClick={() => health(a.id)}><RefreshCw className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Nonaktifkan" onClick={() => disable(a.id)}><MoreHorizontal className="h-3.5 w-3.5" /></IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>

      {/* detail panel */}
      {selected && (
        <Card className="mt-4 p-0">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3">
            <div className="flex items-center gap-3">
              <h3 className="text-[16px] font-bold text-text">Detail Akun: {selected.label}</h3>
              <code className="rounded-md bg-surface-muted px-2 py-0.5 text-[11px] text-text-muted">acc_{selected.id.slice(0, 12)}</code>
            </div>
            <button type="button" onClick={() => setSelectedId(null)} className="cursor-pointer rounded-md p-1 text-text-muted hover:bg-surface-muted" aria-label="Tutup detail"><X className="h-4 w-4" /></button>
          </div>
          <div className="flex gap-1 overflow-x-auto border-b border-border px-5">
            {([["overview", "Overview"], ["agents", "Agent Terhubung"], ["quota", "Kuota & Pemakaian"], ["session", "Sesi OAuth"], ["log", "Log Aktivitas"]] as const).map(([key, lbl]) => (
              <button key={key} type="button" onClick={() => setTab(key)} className={`whitespace-nowrap cursor-pointer border-b-2 px-3 py-2.5 text-[13px] font-semibold ${tab === key ? "border-brand-700 text-brand-700" : "border-transparent text-text-muted hover:text-text"}`}>{lbl}</button>
            ))}
          </div>
          <div className="p-5">
            {tab === "overview" && (
              <div className="grid gap-4 lg:grid-cols-3">
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Identitas & Kredensial</p>
                  <p className="mt-2 text-sm text-text">{selected.display_identity ?? "—"}</p>
                  <div className="mt-2 flex items-center justify-between rounded-md border border-border bg-surface px-3 py-2">
                    <code className="text-[12px] text-text-muted">sess_••••••••••••</code>
                    <Lock className="h-3.5 w-3.5 text-text-muted" />
                  </div>
                </div>
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Kesehatan Sesi</p>
                  <div className="mt-2 flex items-center justify-between">
                    <p className="text-sm font-bold text-success">{selected.connection_status === "connected" ? "Valid & Terhubung" : selected.connection_status.replace(/_/g, " ")}</p>
                    <span className="text-[12px] text-text-muted">Exp: —</span>
                  </div>
                  <p className="mt-2 text-[12px] text-text-muted">Validasi terakhir {relTime(selected.health_checked_at)}.</p>
                </div>
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Agent Terhubung ({selected.bound_count})</p>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {selected.bound_agents.length === 0 ? (
                      <span className="text-[12px] text-text-muted">Belum ada agent.</span>
                    ) : (
                      selected.bound_agents.map((ag) => (
                        <span key={ag.id} className="rounded-md border border-border bg-surface px-2 py-0.5 text-[12px] font-semibold text-text">{ag.name}</span>
                      ))
                    )}
                  </div>
                </div>
              </div>
            )}
            {tab === "agents" && (
              selected.bound_agents.length === 0
                ? <p className="text-sm text-text-muted">Belum ada agent yang terhubung dari akun ini.</p>
                : <div className="flex flex-wrap gap-2">{selected.bound_agents.map((ag) => (<span key={ag.id} className="rounded-lg border border-border px-3 py-1.5 text-[13px] font-semibold text-text">{ag.name}</span>))}</div>
            )}
            {tab === "quota" && (
              <div className="max-w-md">
                <div className="flex items-center gap-3">
                  <div className="h-2 flex-1 rounded-full bg-surface-muted"><div className={`h-2 rounded-full ${(selected.quota?.percent_used ?? 0) >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${selected.quota?.percent_used ?? 0}%` }} /></div>
                  <span className="text-sm font-bold text-text">{selected.quota?.percent_used ?? 0}%</span>
                </div>
                <p className="mt-2 text-[12px] text-text-muted">{selected.quota?.text ?? "Kuota provider (mock)."}</p>
              </div>
            )}
            {tab === "session" && (
              <div className="grid gap-3 text-sm sm:grid-cols-2">
                <p>Provider: <span className="font-semibold text-text">{selected.provider_key}</span></p>
                <p>Status: <span className="font-semibold capitalize text-text">{selected.connection_status.replace(/_/g, " ")}</span></p>
                <p>Health check: <span className="font-semibold text-text">{relTime(selected.health_checked_at)}</span></p>
                <p>Metode: <span className="font-semibold text-text">{authType(selected.provider_key)}</span></p>
              </div>
            )}
            {tab === "log" && (
              activity.length === 0
                ? <p className="text-sm text-text-muted">Belum ada log untuk akun ini.</p>
                : <ul className="space-y-2 text-sm">{activity.map((a, i) => (<li key={i} className="flex justify-between gap-3"><span className="capitalize text-text">{a.action.replace(/_/g, " ")}</span><span className="text-[12px] text-text-muted">{relTime(a.created_at)}</span></li>))}</ul>
            )}
          </div>
        </Card>
      )}

      <Modal open={open} title="Hubungkan Akun Muse" onClose={() => setOpen(false)}>
        <form onSubmit={connect} className="space-y-4">
          <Input id="acc-label" label="Label" value={label} onChange={setLabel} placeholder="Muse-Prod-01" required />
          <div>
            <label htmlFor="acc-cred" className="mb-0.5 block text-[13px] font-semibold text-text">Kredensial (cookie / token)</label>
            <textarea id="acc-cred" value={credential} onChange={(e) => setCredential(e.target.value)} rows={3} required placeholder="Tempel credential provider (write-only, tidak ditampilkan lagi)" className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
            <p className="mt-1 text-[11px] text-text-muted">M1 memakai mock provider. Integrasi Muse asli (M5) memakai jalur resmi.</p>
          </div>
          <Button type="submit" loading={busy === "connect"} className="w-full">Hubungkan</Button>
        </form>
      </Modal>
    </div>
  );
}

function Kpi({ label, value, right }: { label: string; value: string; right: React.ReactNode }) {
  return (
    <Card className="p-4">
      <p className="text-[13px] font-medium text-text-muted">{label}</p>
      <div className="mt-1 flex items-end justify-between gap-2">
        <p className="text-3xl font-extrabold tracking-tight text-text">{value}</p>
        {right}
      </div>
    </Card>
  );
}

function Chip({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`cursor-pointer rounded-full px-3.5 py-1.5 text-[13px] font-semibold transition-colors ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>{children}</button>
  );
}

function IconBtn({ title, onClick, loading, children }: { title: string; onClick?: () => void; loading?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" title={title} onClick={onClick} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-text-muted transition-colors hover:bg-surface-muted hover:text-text">
      {loading ? <RefreshCw className="h-3.5 w-3.5 animate-spin" /> : children}
    </button>
  );
}