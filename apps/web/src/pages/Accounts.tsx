import { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  Users, Plus, ShieldOff, RefreshCw, Lock, CheckCircle2, X,
} from "lucide-react";
import { api, type Account } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Input, Modal, StatusPill } from "../components/ui";

type Filter = "all" | "active" | "limit";

export function Accounts() {
  const { workspace } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [selected, setSelected] = useState<Account | null>(null);
  const [tab, setTab] = useState<"overview" | "agents" | "quota">("overview");
  const [open, setOpen] = useState(false);
  const [label, setLabel] = useState("");
  const [credential, setCredential] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(() => {
    if (!workspace) return;
    api.get<{ accounts: Account[] }>("/accounts").then((r) => setAccounts(r.accounts)).catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace]);

  useEffect(load, [load]);

  const q = params.get("q")?.toLowerCase();
  const filtered = useMemo(() => {
    let list = accounts;
    if (q) list = list.filter((a) => a.label.toLowerCase().includes(q) || (a.display_identity ?? "").toLowerCase().includes(q));
    if (filter === "active") list = list.filter((a) => a.connection_status === "connected");
    if (filter === "limit") list = list.filter((a) => (a.quota?.percent_used ?? 0) >= 80);
    return list;
  }, [accounts, q, filter]);

  const activeCount = accounts.filter((a) => a.connection_status === "connected").length;
  const limitCount = accounts.filter((a) => (a.quota?.percent_used ?? 0) >= 80).length;

  async function connect(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy("connect");
    try {
      const acc = await api.post<Account>("/accounts/connect", { provider_key: "mock", label, credential });
      setOpen(false);
      setLabel("");
      setCredential("");
      setSelected(acc);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menghubungkan");
    } finally {
      setBusy("");
    }
  }

  async function health(id: string) {
    setError("");
    setBusy(id);
    try {
      const acc = await api.post<Account>(`/accounts/${id}/health-check`);
      setSelected((s) => (s && s.id === id ? acc : s));
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Health check gagal");
    } finally {
      setBusy("");
    }
  }

  async function disable(id: string) {
    setError("");
    setBusy(id);
    try {
      await api.post(`/accounts/${id}/disable`);
      setSelected(null);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menonaktifkan");
    } finally {
      setBusy("");
    }
  }

  const totalAgents = accounts.reduce((sum, a) => sum + a.bound_count, 0);
  const avgQuota = accounts.length
    ? Math.round(accounts.reduce((s, a) => s + (a.quota?.percent_used ?? 0), 0) / accounts.length)
    : 0;

  return (
    <div>
      <PageHeader
        title="Manajemen Akun Muse"
        description="Hubungkan akun provider yang Anda miliki. Kredensial disimpan terenkripsi dan tidak pernah ditampilkan kembali."
        actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Tambah Akun Muse</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Kpi label="Total Akun" value={String(accounts.length)} sub="Enterprise Pool" icon={<Users className="h-4 w-4" />} />
        <Kpi label="Akun Aktif" value={String(activeCount)} sub="Online" icon={<CheckCircle2 className="h-4 w-4" />} />
        <Kpi label="Agent Terhubung" value={String(totalAgents)} sub="Terdistribusi" icon={<Users className="h-4 w-4" />} />
        <Kpi label="Total Pemakaian" value={`${avgQuota}%`} sub="Rata-rata kuota" icon={<Users className="h-4 w-4" />} />
      </div>

      <div className="mt-5 flex flex-wrap items-center gap-2">
        <Chip active={filter === "all"} onClick={() => setFilter("all")}>Semua ({accounts.length})</Chip>
        <Chip active={filter === "active"} onClick={() => setFilter("active")}>Aktif ({activeCount})</Chip>
        <Chip active={filter === "limit"} onClick={() => setFilter("limit")}>Mendekati Batas ({limitCount})</Chip>
      </div>

      <Card className="mt-4 overflow-x-auto p-0">
        {filtered.length === 0 ? (
          <p className="p-6 text-center text-sm text-text-muted">Belum ada akun. Hubungkan akun pertama Anda.</p>
        ) : (
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
              <tr>
                <th className="px-4 py-3">Akun</th>
                <th className="px-4 py-3">Identitas</th>
                <th className="px-4 py-3">Status</th>
                <th className="px-4 py-3">Pemakaian</th>
                <th className="px-4 py-3">Agent</th>
                <th className="px-4 py-3">Aksi</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((a) => (
                <tr key={a.id} className="cursor-pointer border-b border-border last:border-0 hover:bg-surface-muted/50" onClick={() => { setSelected(a); setTab("overview"); }}>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2.5">
                      <span className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-100 text-xs font-bold text-brand-800">{a.label.slice(0, 1).toUpperCase()}</span>
                      <span className="font-semibold text-text">{a.label}</span>
                    </div>
                  </td>
                  <td className="px-4 py-3 text-text-muted">{a.display_identity ?? "—"} <span className="text-[11px]">({a.provider_key})</span></td>
                  <td className="px-4 py-3"><StatusPill status={a.connection_status} /></td>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      <div className="h-1.5 w-20 rounded-full bg-surface-muted"><div className={`h-1.5 rounded-full ${(a.quota?.percent_used ?? 0) >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${a.quota?.percent_used ?? 0}%` }} /></div>
                      <span className="text-[12px] text-text-muted">{a.quota?.percent_used ?? 0}%</span>
                    </div>
                  </td>
                  <td className="px-4 py-3 text-text-muted">{a.bound_count} Agent</td>
                  <td className="px-4 py-3" onClick={(e) => e.stopPropagation()}>
                    <div className="flex gap-1">
                      <IconBtn title="Health check" loading={busy === a.id} onClick={() => health(a.id)}><RefreshCw className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Nonaktifkan" onClick={() => disable(a.id)}><ShieldOff className="h-3.5 w-3.5" /></IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>

      {selected && (
        <Card className="mt-4 p-0">
          <div className="flex items-center justify-between border-b border-border px-5 py-3">
            <div>
              <h3 className="text-[15px] font-bold text-text">Detail Akun: {selected.label}</h3>
              <p className="text-[11px] text-text-muted">acc_{selected.id.slice(0, 8)}</p>
            </div>
            <button type="button" onClick={() => setSelected(null)} className="cursor-pointer rounded-md p-1 text-text-muted hover:bg-surface-muted" aria-label="Tutup"><X className="h-4 w-4" /></button>
          </div>
          <div className="flex gap-1 border-b border-border px-5">
            {([["overview", "Overview"], ["agents", "Agent Terhubung"], ["quota", "Kuota & Pemakaian"]] as const).map(([key, label]) => (
              <button key={key} type="button" onClick={() => setTab(key)} className={`cursor-pointer border-b-2 px-3 py-2 text-[13px] font-semibold ${tab === key ? "border-brand-700 text-brand-700" : "border-transparent text-text-muted hover:text-text"}`}>
                {label}
              </button>
            ))}
          </div>
          <div className="p-5">
            {tab === "overview" && (
              <div className="grid gap-4 sm:grid-cols-3">
                <div className="rounded-lg border border-border p-4">
                  <p className="text-[11px] font-semibold uppercase text-text-muted">Identitas & Kredensial</p>
                  <p className="mt-2 text-sm text-text">{selected.display_identity ?? "—"}</p>
                  <p className="mt-1 flex items-center gap-1.5 text-[12px] text-text-muted"><Lock className="h-3 w-3" /> kred ●●●●● [terenkripsi]</p>
                </div>
                <div className="rounded-lg border border-border p-4">
                  <p className="text-[11px] font-semibold uppercase text-text-muted">Kesehatan Sesi</p>
                  <p className="mt-2 text-sm font-semibold text-success">Valid & Terhubung</p>
                  <p className="text-[12px] text-text-muted">health check: {selected.health_checked_at ?? "—"}</p>
                </div>
                <div className="rounded-lg border border-border p-4">
                  <p className="text-[11px] font-semibold uppercase text-text-muted">Agent Terhubung ({selected.bound_count})</p>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {selected.bound_agents.length === 0 ? <span className="text-[12px] text-text-muted">Belum ada.</span> : selected.bound_agents.slice(0, 4).map((ag) => (
                      <span key={ag.id} className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">{ag.name}</span>
                    ))}
                  </div>
                </div>
              </div>
            )}
            {tab === "agents" && (
              selected.bound_agents.length === 0
                ? <p className="text-sm text-text-muted">Belum ada agent yang terhubung dari akun ini.</p>
                : <div className="flex flex-wrap gap-2">{selected.bound_agents.map((ag) => (
                    <button key={ag.id} type="button" onClick={() => navigate("/agents")} className="cursor-pointer rounded-lg border border-border px-3 py-1.5 text-[13px] font-semibold text-text hover:bg-surface-muted">{ag.name}</button>
                  ))}</div>
            )}
            {tab === "quota" && (
              <div className="max-w-sm">
                <div className="flex items-center gap-3">
                  <div className="h-2 flex-1 rounded-full bg-surface-muted"><div className="h-2 rounded-full bg-brand-700" style={{ width: `${selected.quota?.percent_used ?? 0}%` }} /></div>
                  <span className="text-sm font-semibold text-text">{selected.quota?.percent_used ?? 0}%</span>
                </div>
                <p className="mt-2 text-[12px] text-text-muted">{selected.quota?.text ?? "Kuota provider (mock)"}</p>
              </div>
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

function Kpi({ label, value, sub, icon }: { label: string; value: string; sub: string; icon: React.ReactNode }) {
  return (
    <Card className="p-4">
      <div className="flex items-center justify-between">
        <p className="text-[13px] font-medium text-text-muted">{label}</p>
        <span className="rounded-lg bg-brand-100 p-1.5 text-brand-700">{icon}</span>
      </div>
      <p className="mt-1 text-2xl font-extrabold tracking-tight text-text">{value}</p>
      <p className="text-[11px] text-text-muted">{sub}</p>
    </Card>
  );
}

function Chip({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`cursor-pointer rounded-full px-3 py-1.5 text-[13px] font-semibold transition-colors ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
      {children}
    </button>
  );
}

function IconBtn({ title, onClick, loading, children }: { title: string; onClick?: () => void; loading?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" title={title} onClick={onClick} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text">
      {loading ? <RefreshCw className="h-3.5 w-3.5 animate-spin" /> : children}
    </button>
  );
}