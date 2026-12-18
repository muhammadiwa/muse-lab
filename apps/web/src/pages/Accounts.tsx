import { useCallback, useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Plus, RefreshCw, Zap, RotateCw, Link2Off, Lock, X, Trash2, Globe, ShieldCheck } from "lucide-react";
import { api, type Account, type AccountBinding, type AccountListSummary, type AccountUsage, type ActivityItem, type EgressTestResult, type Agent, type AgentBindingRow, type PaginationMeta } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Modal, Pagination, StatusPill } from "../components/ui";
import { LoadMore, useIsMobile } from "../components/mobile";
import { Search } from "lucide-react";

type Filter = "all" | "active" | "limit";
type Tab = "overview" | "agents" | "quota" | "session" | "egress" | "log";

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

// cooldownLabel renders the remaining M8-B cooldown, or "" when not in one.
function cooldownLabel(a: Account): string {
  if (!a.cooldown_until) return "";
  const ms = new Date(a.cooldown_until).getTime() - Date.now();
  if (ms <= 0) return "";
  const mins = Math.ceil(ms / 60000);
  return mins < 60 ? `cooldown ${mins} mnt lagi` : `cooldown ${Math.ceil(mins / 60)} jam lagi`;
}

function healthTone(a: Account): string {
  return a.connection_status === "connected" && !cooldownLabel(a)
    ? "text-text-muted" : "text-warning";
}

function healthLine(a: Account): string {
  const parts: string[] = [];
  const cd = cooldownLabel(a);
  if (cd) parts.push(cd);
  if (a.consecutive_failures) parts.push(`${a.consecutive_failures}× gagal beruntun`);
  if (a.next_check_at) parts.push(`cek berikutnya ${relTimeFuture(a.next_check_at)}`);
  return parts.join(" · ");
}

function relTimeFuture(iso: string): string {
  const diff = new Date(iso).getTime() - Date.now();
  if (diff <= 0) return "segera";
  const m = Math.ceil(diff / 60000);
  if (m < 60) return `${m} mnt lagi`;
  const h = Math.ceil(m / 60);
  if (h < 24) return `${h} jam lagi`;
  return `${Math.ceil(h / 24)} hari lagi`;
}

function authType(provider: string): string {
  return provider === "mock" ? "Mock Credential" : "Session Cookie";
}

function EgressBadge({ acc }: { acc: Account }) {
  const proxy = acc.egress?.mode === "proxy";
  return (
    <span className={`inline-flex max-w-full items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ${proxy ? "bg-brand-100 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
      <Globe className="h-3 w-3 shrink-0" aria-hidden="true" />
      <span className="truncate">{proxy ? `Proxy ${acc.egress.scheme} ${acc.egress.host}:${acc.egress.port}` : "Langsung"}</span>
    </span>
  );
}

function AccountInitials({ acc, index }: { acc: Account; index: number }) {
  return <span className={`flex h-9 w-9 items-center justify-center rounded-lg text-sm font-bold ${AVATAR_BG[index % AVATAR_BG.length]}`}>{acc.label.slice(0, 1).toUpperCase()}</span>;
}

function formatReset(epochSec: number): string {
  const d = new Date(epochSec * 1000);
  const diffMs = d.getTime() - Date.now();
  if (diffMs <= 0) return d.toLocaleString("id-ID");
  const mins = Math.round(diffMs / 60000);
  const rel = mins < 60 ? `${mins} menit lagi` : mins < 1440 ? `${Math.round(mins / 60)} jam lagi` : `${Math.round(mins / 1440)} hari lagi`;
  return `${d.toLocaleString("id-ID")} (${rel})`;
}

export function Accounts() {
  const { workspace } = useSession();
  const isMobile = useIsMobile();
  const [searchParams, setSearchParams] = useSearchParams();
  const [searchDraft, setSearchDraft] = useState(searchParams.get("q") ?? "");
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("overview");
  const [detail, setDetail] = useState<Account | null>(null);
  const [bindings, setBindings] = useState<AccountBinding[]>([]);
  const [usage, setUsage] = useState<AccountUsage | null>(null);
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const [open, setOpen] = useState(false);
  const [credential, setCredential] = useState("");
  const [reconnectTarget, setReconnectTarget] = useState<Account | null>(null);
  const [reconnectCred, setReconnectCred] = useState("");
  const [busy, setBusy] = useState("");
  const [allAgents, setAllAgents] = useState<Agent[]>([]);
  const [bindAgentId, setBindAgentId] = useState("");
  const [bindRole, setBindRole] = useState("primary");
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(10);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [summary, setSummary] = useState<AccountListSummary | null>(null);

  const query = (searchParams.get("q") ?? "").trim().toLowerCase();

  // Server-side paging: status/quota/search filters go to the backend,
  // which returns one page plus pagination meta and workspace summary.
  const load = useCallback(() => {
    if (!workspace) return;
    const params = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    if (filter === "active") params.set("connection_status", "connected");
    if (filter === "limit") params.set("min_used_percent", "80");
    if (query) params.set("q", query);
    api.get<{ accounts: Account[]; pagination: PaginationMeta; summary: AccountListSummary }>(`/accounts?${params}`)
      .then((r) => {
        setAccounts((prev) => {
          if (!isMobile || page <= 1) return r.accounts;
          const seen = new Set(prev.map((a) => a.id));
          return [...prev, ...r.accounts.filter((a) => !seen.has(a.id))];
        });
        setMeta(r.pagination);
        setSummary(r.summary);
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace, page, perPage, filter, query, isMobile]);

  const loadDetail = useCallback((id: string) => {
    api.get<Account>(`/accounts/${id}`).then(setDetail).catch(() => setDetail(null));
    api.get<{ bindings: AccountBinding[] }>(`/accounts/${id}/bindings?per_page=100`).then((r) => setBindings(r.bindings)).catch(() => setBindings([]));
    api.get<AccountUsage>(`/accounts/${id}/usage`).then(setUsage).catch(() => setUsage(null));
    api.get<{ activity: ActivityItem[] }>(`/activity?resource_id=${encodeURIComponent(id)}&per_page=50`)
      .then((r) => setActivity(r.activity))
      .catch(() => setActivity([]));
  }, []);

  useEffect(load, [load]);

  // Back to page 1 whenever the result set definition changes.
  useEffect(() => { setPage(1); }, [filter, query, perPage]);
  useEffect(() => {
    if (meta && meta.total_pages > 0 && page > meta.total_pages) setPage(meta.total_pages);
  }, [meta, page]);

  useEffect(() => {
    if (!workspace) return;
    api.get<{ agents: Agent[] }>("/agents?per_page=100").then((r) => setAllAgents(r.agents)).catch(() => setAllAgents([]));
  }, [workspace]);

  // Load full detail (incl. masked hint), bindings, usage, and account log.
  useEffect(() => {
    if (!selectedId) { setDetail(null); return; }
    loadDetail(selectedId);
  }, [selectedId, loadDetail]);
  useEffect(() => {
    if (selectedId && window.innerWidth < 768) {
      const t = window.setTimeout(
        () => document.getElementById("account-detail-panel")?.scrollIntoView({ behavior: "smooth", block: "start" }),
        250,
      );
      return () => window.clearTimeout(t);
    }
  }, [selectedId]);

  // KPI figures come from the backend summary (full workspace), not the
  // current page, so they stay correct while paging.
  const totalCount = summary?.total ?? meta?.total_items ?? 0;
  const activeCount = summary?.connected ?? 0;
  const limitCount = summary?.near_limit ?? 0;
  const totalAgents = summary?.bound_agents ?? 0;
  const avgQuota = summary?.avg_quota_percent ?? null;
  const onlinePct = totalCount ? Math.round((activeCount / totalCount) * 100) : 0;

  async function connect(e: React.FormEvent) {
    e.preventDefault();
    setError(""); setBusy("connect");
    try {
      const acc = await api.post<Account>("/accounts/connect", { credential });
      setOpen(false); setCredential("");
      setSelectedId(acc.id); setTab("overview");
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal menghubungkan"); }
    finally { setBusy(""); }
  }

  async function act(id: string, action: "health-check" | "reconnect" | "disconnect") {
    setError(""); setBusy(id + action);
    try {
      await api.post(`/accounts/${id}/${action}`);
      if (action === "disconnect") setSelectedId(null);
      load();
      if (selectedId === id && action !== "disconnect") loadDetail(id);
    } catch (err) { setError(err instanceof Error ? err.message : `Aksi ${action} gagal`); }
    finally { setBusy(""); }
  }

  function unlink(id: string) {
    if (!window.confirm("Putuskan akun ini? Kredensial terenkripsi akan dicabut dari vault.")) return;
    void act(id, "disconnect");
  }

  function openReconnect(acc: Account) {
    setReconnectTarget(acc);
    setReconnectCred("");
  }

  async function submitReconnect(e: React.FormEvent) {
    e.preventDefault();
    if (!reconnectTarget) return;
    setError(""); setBusy(reconnectTarget.id + "reconnect");
    try {
      const cred = reconnectCred.trim();
      const acc = await api.post<Account>(`/accounts/${reconnectTarget.id}/reconnect`, cred ? { credential: cred } : {});
      if (selectedId === reconnectTarget.id) {
        setDetail(acc);
        loadDetail(reconnectTarget.id);
      }
      setReconnectTarget(null);
      setReconnectCred("");
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Reconnect gagal"); }
    finally { setBusy(""); }
  }

  // S804: two-way binding from the account side. Mutations go through the
  // agent binding replace-set so both views stay consistent.
  async function mutateAgentBindings(agentId: string, mutate: (bindings: AgentBindingRow[]) => AgentBindingRow[]) {
    const r = await api.get<{ bindings: AgentBindingRow[] }>(`/agents/${agentId}/accounts?per_page=100`);
    const next = mutate(r.bindings).map((b) => ({
      account_id: b.account_id, role: b.role, priority: b.priority ?? 0, enabled: b.enabled,
    }));
    await api.put(`/agents/${agentId}/accounts`, { bindings: next });
    load();
    if (selectedId) loadDetail(selectedId);
  }

  async function bindFromAccount() {
    if (!detail || !bindAgentId) return;
    setError(""); setBusy("bind-account");
    try {
      await mutateAgentBindings(bindAgentId, (bs) => [
        ...bs.filter((b) => b.account_id !== detail.id),
        { account_id: detail.id, role: bindRole, priority: bs.length, enabled: true },
      ]);
      setBindAgentId("");
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal bind agent"); }
    finally { setBusy(""); }
  }

  async function unbindFromAccount(agentId: string) {
    if (!detail) return;
    setError(""); setBusy("unbind-" + agentId);
    try {
      await mutateAgentBindings(agentId, (bs) => bs.filter((b) => b.account_id !== detail.id));
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal unbind agent"); }
    finally { setBusy(""); }
  }

  async function removeAccount(id: string) {
    if (!window.confirm("Hapus akun ini dari daftar? Kredensial di vault akan dicabut dan akun diarsipkan.")) return;
    setError(""); setBusy(id + "delete");
    try {
      await api.del(`/accounts/${id}`);
      if (selectedId === id) setSelectedId(null);
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal menghapus akun"); }
    finally { setBusy(""); }
  }

  return (
    <div>
      <HeroBand
        title="Manajemen Akun Muse"
        description="Kelola banyak akun Muse, pantau kuota & kesehatan cookie sesi, dan distribusikan ke seluruh agent aktif."
        actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Tambah Akun</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Kpi label="Total Akun" value={String(totalCount)} right={<span className="text-[12px] text-text-muted">Pool Akun Muse</span>} />
        <Kpi label="Akun Aktif" value={String(activeCount)} right={<span className="rounded-full bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">{onlinePct}% Online</span>} />
        <Kpi label="Agent Terhubung" value={String(totalAgents)} right={<span className="text-[12px] text-text-muted">Terdistribusi</span>} />
        <Kpi label="Rata-rata Kuota" value={avgQuota == null ? "—" : `${avgQuota}%`} right={<span className="text-[12px] text-text-muted">dari semua akun</span>} />
      </div>

      <form
        className="mt-4 md:hidden"
        onSubmit={(e) => {
          e.preventDefault();
          const next = new URLSearchParams(searchParams);
          if (searchDraft.trim()) next.set("q", searchDraft.trim());
          else next.delete("q");
          setSearchParams(next);
        }}
      >
        <label className="flex min-h-[48px] items-center gap-2 rounded-full border border-border bg-surface px-4">
          <Search className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
          <input
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
            placeholder="Cari akun Muse atau email…"
            aria-label="Cari akun Muse atau email"
            className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none"
          />
        </label>
      </form>

      <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
        <div className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:overflow-visible md:px-0">
          <Chip active={filter === "all"} onClick={() => setFilter("all")}>Semua ({totalCount})</Chip>
          <Chip active={filter === "active"} onClick={() => setFilter("active")}>Aktif ({activeCount})</Chip>
          <Chip active={filter === "limit"} onClick={() => setFilter("limit")}>Mendekati Batas ({limitCount})</Chip>
        </div>
      </div>

      {/* Mobile: account cards (Stitch 02m) instead of the wide table */}
      <div className="mt-4 flex flex-col gap-3 md:hidden">
        {accounts.length === 0 ? (
          <Card className="py-10 text-center text-sm text-text-muted">
            {totalCount === 0 ? "Belum ada akun. Hubungkan akun pertama Anda." : "Tidak ada akun yang cocok dengan filter saat ini."}
          </Card>
        ) : accounts.map((a, i) => {
          const pct = a.quota?.percent_used;
          const nearLimit = pct != null && pct >= 80;
          return (
            <Card key={a.id} className={`p-4 ${selectedId === a.id ? "border-brand-700/50" : ""}`}>
              <div className="flex items-start gap-3">
                <span className={`flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-[15px] font-bold ${AVATAR_BG[i % AVATAR_BG.length]}`}>
                  {a.label.slice(0, 1).toUpperCase()}
                </span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[15px] font-bold text-text">{a.label}</p>
                  <p className="truncate text-[12px] text-text-muted">
                    {a.email ?? a.display_identity ?? "—"} · {authType(a.provider_key)}
                  </p>
                </div>
                {nearLimit && a.connection_status === "connected" ? (
                  <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-warning/15 px-2.5 py-1 text-[12px] font-semibold text-warning">
                    <span className="h-1.5 w-1.5 rounded-full bg-warning" aria-hidden="true" /> Mendekati Batas
                  </span>
                ) : (
                  <StatusPill status={a.connection_status} />
                )}
              </div>
              <div className="mt-3">
                <div className="flex items-center justify-between gap-3 text-[12px]">
                  <span className="min-w-0 truncate text-text-muted">
                    Kuota{a.quota?.text ? `: ${a.quota.text}` : a.quota?.plan_value ? `: ${a.quota.plan_value}` : ""}
                  </span>
                  <span className="shrink-0 font-semibold text-text">
                    {pct != null ? `${pct}%` : a.quota?.state === "UNLIMITED" ? "∞" : "—"}
                  </span>
                </div>
                {pct != null && (
                  <div className="mt-1.5 h-2 w-full rounded-full bg-surface-muted">
                    <div className={`h-2 rounded-full ${nearLimit ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${Math.min(100, pct)}%` }} />
                  </div>
                )}
                {a.last_error && <p className="mt-2 break-words text-[12px] text-danger">{a.last_error}</p>}
                {healthLine(a) && <p className={`mt-1 text-[12px] font-medium ${healthTone(a)}`}>{healthLine(a)}</p>}
                <p className="mt-2"><EgressBadge acc={a} /></p>
              </div>
              <div className="mt-3 flex items-center gap-2 border-t border-border pt-3">
                <p className="min-w-0 flex-1 truncate text-[12px] text-text-muted">
                  {a.bound_count} Agent · {relTime(a.health_checked_at)}
                </p>
                <button
                  type="button"
                  title="Health check"
                  aria-label={`Health check ${a.label}`}
                  onClick={() => void act(a.id, "health-check")}
                  className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface text-text-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  {busy === a.id + "health-check" ? <RefreshCw className="h-4 w-4 animate-spin" /> : <Zap className="h-4 w-4" />}
                </button>
                <button
                  type="button"
                  onClick={() => { setSelectedId(a.id); setTab("overview"); }}
                  className="flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-md bg-brand-100 px-4 text-[13px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  Detail
                </button>
              </div>
            </Card>
          );
        })}
      </div>

      <Card className="mt-4 hidden overflow-x-auto p-0 md:block">
        {accounts.length === 0 ? (
          <p className="p-8 text-center text-sm text-text-muted">{totalCount === 0 ? "Belum ada akun. Hubungkan akun pertama Anda." : "Tidak ada akun yang cocok dengan filter saat ini."}</p>
        ) : (
          <table className="w-full min-w-[860px] text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
              <tr>
                <th className="px-4 py-3 font-semibold">Akun</th>
                <th className="px-4 py-3 font-semibold">Email / Autentikasi</th>
                <th className="px-4 py-3 font-semibold">Status</th>
                <th className="px-4 py-3 font-semibold">Kuota</th>
                <th className="px-4 py-3 font-semibold">Agent</th>
                <th className="px-4 py-3 font-semibold">Aktivitas Terakhir</th>
                <th className="px-4 py-3 font-semibold">Aksi</th>
              </tr>
            </thead>
            <tbody>
              {accounts.map((a, i) => (
                <tr key={a.id} onClick={() => { setSelectedId(a.id); setTab("overview"); }} className={`cursor-pointer border-b border-border last:border-0 ${selectedId === a.id ? "bg-brand-50" : "hover:bg-surface-muted/60"}`}>
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2.5">
                      <AccountInitials acc={a} index={(page - 1) * perPage + i} />
                      <span className="font-bold text-text">{a.label}</span>
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <p className="text-text">{a.email ?? a.display_identity ?? "—"}</p>
                    <p className="text-[11px] text-text-muted">{authType(a.provider_key)}</p>
                  </td>
                  <td className="px-4 py-3">
                    <StatusPill status={a.connection_status} />
                    {healthLine(a) && <p className={`mt-1 text-[11px] font-medium ${healthTone(a)}`}>{healthLine(a)}</p>}
                    <p className="mt-1"><EgressBadge acc={a} /></p>
                  </td>
                  <td className="px-4 py-3">
                    {a.quota?.plan_label && <p className="font-semibold text-text">{a.quota.plan_label}</p>}
                    <p className="text-text">{a.quota?.text ?? a.quota?.plan_value ?? "—"}</p>
                    {a.quota?.plan_subtext && <p className="text-[11px] text-text-muted">{a.quota.plan_subtext}</p>}
                    <div className="mt-1.5 flex items-center gap-2">
                      <div className="h-1.5 w-24 rounded-full bg-surface-muted"><div className={`h-1.5 rounded-full ${(a.quota?.percent_used ?? 0) >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${a.quota?.percent_used ?? 0}%` }} /></div>
                      <span className="text-[12px] text-text-muted">{a.quota?.percent_used != null ? `${a.quota.percent_used}%` : a.quota?.state === "UNLIMITED" ? "∞" : "—"}</span>
                    </div>
                    {a.quota?.extra_label && (
                      <p className="mt-1.5 text-[12px] text-text-muted">
                        <span className="font-semibold text-text">{a.quota.extra_label}:</span>{" "}
                        {a.quota.extra_value ?? (a.quota.extra_used_percent != null ? `${a.quota.extra_used_percent}% used` : "")}
                      </p>
                    )}
                  </td>
                  <td className="px-4 py-3 text-text-muted">{a.bound_count} Agent</td>
                  <td className={`px-4 py-3 text-[13px] ${a.connection_status === "connected" ? "text-brand-700" : "text-text-muted"}`}>{relTime(a.health_checked_at)}</td>
                  <td className="px-4 py-3" onClick={(e) => e.stopPropagation()}>
                    <div className="flex gap-1">
                      <IconBtn title="Health check" loading={busy === a.id + "health-check"} onClick={() => act(a.id, "health-check")}><Zap className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Reconnect" loading={busy === a.id + "reconnect"} onClick={() => openReconnect(a)}><RotateCw className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Putuskan (unlink)" onClick={() => unlink(a.id)}><Link2Off className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Hapus akun" loading={busy === a.id + "delete"} onClick={() => void removeAccount(a.id)}><Trash2 className="h-3.5 w-3.5 text-danger" /></IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>

      {meta && meta.total_items > 0 && isMobile && (
        <LoadMore shown={accounts.length} total={meta.total_items} noun="akun" onLoadMore={() => setPage((pg) => pg + 1)} />
      )}
      {meta && meta.total_items > 0 && !isMobile && (
        <div className="mt-5">
          <Pagination
            page={meta.page}
            pageCount={Math.max(1, meta.total_pages)}
            total={meta.total_items}
            noun="akun"
            pageSize={meta.per_page}
            pageSizeOptions={[10, 20, 50]}
            onPage={setPage}
            onPageSize={(n) => setPerPage(n)}
          />
        </div>
      )}

      {detail && (
        <Card className="mt-4 scroll-mt-20 p-0"><div id="account-detail-panel" className="scroll-mt-20" />
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3">
            <div className="flex items-center gap-3">
              <AccountInitials acc={detail} index={0} />
              <h3 className="min-w-0 break-words text-[16px] font-bold text-text">Detail Akun: {detail.label}</h3>
              <code className="rounded-md bg-surface-muted px-2 py-0.5 text-[11px] text-text-muted">acc_{detail.id.slice(0, 12)}</code>
            </div>
            <button type="button" onClick={() => setSelectedId(null)} className="-mr-2 flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted md:mr-0 md:h-8 md:w-8" aria-label="Tutup detail"><X className="h-5 w-5 md:h-4 md:w-4" /></button>
          </div>
          <div className="flex gap-1 overflow-x-auto border-b border-border px-5">
            {([["overview", "Overview"], ["agents", "Agent Terhubung"], ["quota", "Kuota & Pemakaian"], ["session", "Sesi & Kredensial"], ["egress", "Egress / Proxy"], ["log", "Log Aktivitas"]] as const).map(([key, lbl]) => (
              <button key={key} type="button" onClick={() => setTab(key)} className={`flex min-h-[44px] shrink-0 cursor-pointer items-center whitespace-nowrap border-b-2 px-3 text-[13px] font-semibold focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${tab === key ? "border-brand-700 text-brand-700" : "border-transparent text-text-muted hover:text-text"}`}>{lbl}</button>
            ))}
          </div>
          <div className="p-4 md:p-5">
            {tab === "overview" && (
              <div className="grid gap-4 lg:grid-cols-3">
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Identitas & Kredensial</p>
                  {detail.email && <p className="mt-2 break-all text-sm font-semibold text-text">{detail.email}</p>}
                  <p className="mt-2 break-words text-sm text-text">{detail.display_identity ?? "—"}</p>
                  <div className="mt-2 flex items-center justify-between rounded-md border border-border bg-surface px-3 py-2">
                    <code className="text-[12px] text-text-muted">{detail.masked_hint ?? "••••"}</code>
                    <Lock className="h-3.5 w-3.5 text-text-muted" />
                  </div>
                </div>
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Kesehatan Sesi</p>
                  <div className="mt-2 flex items-center justify-between">
                    <p className="text-sm font-bold text-success">{detail.connection_status === "connected" ? "Valid & Terhubung" : detail.connection_status.replace(/_/g, " ")}</p>
                  </div>
                  <p className="mt-2 text-[12px] text-text-muted">Validasi terakhir {relTime(detail.health_checked_at)}.</p>
                  {healthLine(detail) && <p className={`mt-1 text-[12px] font-medium ${healthTone(detail)}`}>{healthLine(detail)}</p>}
                  {detail.last_health_error && <p className="mt-1 break-words text-[12px] text-danger">Error terakhir: {detail.last_health_error}</p>}
                  <p className="mt-1 text-[12px] text-text-muted">Health-check berkala aktif (ringan + penuh, diatur di Pengaturan). Tombol health check membersihkan cooldown bila sukses.</p>
                  <p className="mt-2 flex items-center gap-2 text-[12px] font-medium text-text"><EgressBadge acc={detail} /><span className="text-text-muted">fail-closed</span></p>
                </div>
                <div className="rounded-xl bg-surface-muted p-4">
                  <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Agent Terhubung ({bindings.length})</p>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {bindings.length === 0 ? <span className="text-[12px] text-text-muted">Belum ada agent.</span> : bindings.map((b) => (<span key={b.agent_id} className="rounded-md border border-border bg-surface px-2 py-0.5 text-[12px] font-semibold text-text">{b.agent_name || b.agent_id.slice(0, 8)} <span className="capitalize text-text-muted">({b.role})</span></span>))}
                  </div>
                </div>
              </div>
            )}
            {tab === "agents" && (
              <div className="space-y-5">
                {bindings.length === 0 ? (
                  <p className="text-sm text-text-muted">Belum ada agent yang terhubung dari akun ini.</p>
                ) : (
                  <ul className="space-y-2 text-sm">
                    {bindings.map((b) => (
                      <li key={b.agent_id} className="flex items-center justify-between gap-3">
                        <span className="font-semibold text-text">{b.agent_name || b.agent_id.slice(0, 8)} <span className="capitalize font-normal text-text-muted">({b.role}{b.enabled ? "" : ", nonaktif"})</span></span>
                        <Button variant="secondary" loading={busy === "unbind-" + b.agent_id} onClick={() => void unbindFromAccount(b.agent_id)}>Lepas binding</Button>
                      </li>
                    ))}
                  </ul>
                )}
                <div className="space-y-3 rounded-xl bg-surface-muted p-4">
                  <p className="text-sm font-bold text-text">Hubungkan agent lain</p>
                  {allAgents.filter((a) => !bindings.some((b) => b.agent_id === a.id)).length === 0 ? (
                    <p className="text-[13px] text-text-muted">Semua agent sudah terhubung ke akun ini, atau belum ada agent. Buat agent di halaman Agent.</p>
                  ) : (
                    <div className="flex flex-wrap items-end gap-2">
                      <div className="min-w-[200px] flex-1">
                        <label htmlFor="acc-bind-agent" className="mb-0.5 block text-[13px] font-semibold text-text">Agent</label>
                        <select id="acc-bind-agent" value={bindAgentId} onChange={(e) => setBindAgentId(e.target.value)} className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                          <option value="">— pilih agent —</option>
                          {allAgents.filter((a) => !bindings.some((b) => b.agent_id === a.id)).map((a) => (
                            <option key={a.id} value={a.id}>{a.display_name}</option>
                          ))}
                        </select>
                      </div>
                      <div>
                        <label htmlFor="acc-bind-role" className="mb-0.5 block text-[13px] font-semibold text-text">Role</label>
                        <select id="acc-bind-role" value={bindRole} onChange={(e) => setBindRole(e.target.value)} className="h-11 cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                          <option value="primary">primary</option>
                          <option value="fallback">fallback</option>
                        </select>
                      </div>
                      <Button loading={busy === "bind-account"} disabled={!bindAgentId} onClick={() => void bindFromAccount()}>Bind</Button>
                    </div>
                  )}
                  <p className="text-[12px] text-text-muted">Perubahan binding langsung tercermin di sisi agent (modal binding & halaman detail agent).</p>
                </div>
              </div>
            )}
            {tab === "quota" && (
              <div className="max-w-md space-y-3">
                <div className="flex items-center gap-3">
                  <div className="h-2 flex-1 rounded-full bg-surface-muted"><div className={`h-2 rounded-full ${(usage?.quota?.percent_used ?? 0) >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${usage?.quota?.percent_used ?? 0}%` }} /></div>
                  <span className="text-sm font-bold text-text">{usage?.quota?.percent_used != null ? `${usage.quota.percent_used}%` : usage?.quota?.state === "UNLIMITED" ? "∞" : "—"}</span>
                </div>
                <p className="text-[12px] text-text-muted">{usage?.quota?.text ?? "Kuota provider."} · sumber: {usage?.source ?? "—"}{usage?.checked_at ? ` · diperbarui ${relTime(usage.checked_at)}` : ""}</p>
                {usage?.quota?.plan_label && (
                  <p className="text-sm"><span className="text-text-muted">Paket:</span> <span className="font-semibold text-text">{usage.quota.plan_label}</span>{usage.quota.plan_subtext ? <span className="text-text-muted"> · {usage.quota.plan_subtext}</span> : null}</p>
                )}
                {usage?.quota?.resets_at ? (
                  <p className="text-sm"><span className="text-text-muted">Reset kuota:</span> <span className="font-semibold text-text">{formatReset(usage.quota.resets_at)}</span></p>
                ) : null}
                {usage?.quota?.extra_label && (
                  <div className="rounded-xl bg-surface-muted p-3">
                    <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">{usage.quota.extra_label}</p>
                    <p className="mt-1 text-sm text-text">{usage.quota.extra_value ?? "—"}{usage.quota.extra_subtext ? <span className="text-text-muted"> · {usage.quota.extra_subtext}</span> : null}</p>
                    {usage.quota.extra_used_percent != null && <p className="text-[12px] text-text-muted">{usage.quota.extra_used_percent}% terpakai</p>}
                  </div>
                )}
              </div>
            )}
            {tab === "session" && (
              <div className="space-y-3">
                <div className="grid gap-3 text-sm sm:grid-cols-2">
                  <p>Metode: <span className="font-semibold text-text">{authType(detail.provider_key)}</span></p>
                  <p>Status: <span className="font-semibold capitalize text-text">{detail.connection_status.replace(/_/g, " ")}</span></p>
                  <p>Masked: <code className="font-semibold text-text">{detail.masked_hint ?? "••••"}</code></p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button variant="secondary" loading={busy === detail.id + "reconnect"} onClick={() => openReconnect(detail)}><RotateCw className="h-4 w-4" /> Reconnect</Button>
                  <Button variant="secondary" className="text-danger" onClick={() => unlink(detail.id)}><Link2Off className="h-4 w-4" /> Putuskan</Button>
                  <Button variant="secondary" className="text-danger" loading={busy === detail.id + "delete"} onClick={() => void removeAccount(detail.id)}><Trash2 className="h-4 w-4" /> Hapus</Button>
                </div>
              </div>
            )}
            {tab === "egress" && (
              <EgressTab
                detail={detail}
                onSaved={() => { load(); loadDetail(detail.id); }}
              />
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
          <p className="text-[12px] text-text-muted">Cukup tempel cookie. Nama dan email akun diambil langsung dari akun Muse.</p>
          <div>
            <label htmlFor="acc-cred" className="mb-0.5 block text-[13px] font-semibold text-text">Cookie Sesi Muse.ai</label>
            <textarea
              id="acc-cred"
              value={credential}
              onChange={(e) => setCredential(e.target.value)}
              rows={3}
              required
              placeholder="Tempel header Cookie dari sesi login muse.ai (write-only, terenkripsi)"
              className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
            <p className="mt-1 text-[11px] text-text-muted">Backend memvalidasi langsung ke muse.ai/api/auth/check dan menyimpan cookie terenkripsi (envelope).</p>
          </div>
          <Button type="submit" loading={busy === "connect"} className="w-full">Hubungkan</Button>
        </form>
      </Modal>

      <Modal open={reconnectTarget !== null} title={`Sambungkan Ulang: ${reconnectTarget?.label ?? ""}`} onClose={() => setReconnectTarget(null)}>
        <form onSubmit={submitReconnect} className="space-y-4">
          <div>
            <label htmlFor="rec-cred" className="mb-0.5 block text-[13px] font-semibold text-text">Cookie / Kredensial Baru (opsional)</label>
            <textarea
              id="rec-cred"
              value={reconnectCred}
              onChange={(e) => setReconnectCred(e.target.value)}
              rows={3}
              placeholder="Tempel cookie baru jika sesi expired, atau kosongkan untuk memvalidasi ulang kredensial tersimpan"
              className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
            <p className="mt-1 text-[11px] text-text-muted">Backend memvalidasi ulang ke provider serta memperbarui identitas, status, dan kuota terbaru ke database.</p>
          </div>
          <Button type="submit" loading={reconnectTarget ? busy === reconnectTarget.id + "reconnect" : false} className="w-full">Sambungkan Ulang</Button>
        </form>
      </Modal>
    </div>
  );
}

// EgressTab is the per-account proxy form (M8-C). Credentials are
// write-only: blank fields keep the stored vault credential, the
// clear checkbox removes it. "Uji Egress" dials out for real through
// the saved policy and reports the observed exit IP or a fail-closed
// error — it never retries direct.
function EgressTab({ detail, onSaved }: { detail: Account; onSaved: () => void }) {
  const eg = detail.egress;
  const [mode, setMode] = useState<"direct" | "proxy">(eg?.mode === "proxy" ? "proxy" : "direct");
  const [scheme, setScheme] = useState(eg?.scheme ?? "http");
  const [host, setHost] = useState(eg?.host ?? "");
  const [port, setPort] = useState(eg?.port ? String(eg.port) : "");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [clearCreds, setClearCreds] = useState(false);
  const [expectedCountry, setExpectedCountry] = useState(eg?.expected_country ?? "");
  const [expectedAsn, setExpectedAsn] = useState(eg?.expected_asn ?? "");
  const [note, setNote] = useState(eg?.note ?? "");
  const [busy, setBusy] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [test, setTest] = useState<EgressTestResult | null>(null);

  // Re-seed when switching accounts (detail identity changes).
  useEffect(() => {
    const e = detail.egress;
    setMode(e?.mode === "proxy" ? "proxy" : "direct");
    setScheme(e?.scheme ?? "http");
    setHost(e?.host ?? "");
    setPort(e?.port ? String(e.port) : "");
    setUsername(""); setPassword(""); setClearCreds(false);
    setExpectedCountry(e?.expected_country ?? "");
    setExpectedAsn(e?.expected_asn ?? "");
    setNote(e?.note ?? "");
    setTest(null); setMsg(""); setErr("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detail.id]);

  const dirty = mode !== (eg?.mode === "proxy" ? "proxy" : "direct")
    || (mode === "proxy" && (scheme !== (eg?.scheme ?? "http") || host !== (eg?.host ?? "")
      || port !== (eg?.port ? String(eg.port) : "") || username !== "" || password !== "" || clearCreds));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setErr(""); setMsg(""); setBusy("save");
    try {
      const body: Record<string, unknown> = {
        mode,
        scheme: mode === "proxy" ? scheme : "",
        host: mode === "proxy" ? host.trim() : "",
        port: mode === "proxy" ? Number(port) : 0,
        expected_country: expectedCountry.trim(),
        expected_asn: expectedAsn.trim(),
        note: note.trim(),
      };
      if (mode === "proxy") {
        if (clearCreds) { body.username = ""; body.password = ""; }
        else if (username !== "" || password !== "") { body.username = username; body.password = password; }
      }
      await api.put(`/accounts/${detail.id}/egress`, body);
      setUsername(""); setPassword(""); setClearCreds(false);
      setMsg(mode === "proxy"
        ? "Egress proxy tersimpan. Semua trafik akun ini kini keluar lewat proxy (fail-closed)."
        : "Egress langsung tersimpan. Kredensial proxy lama dicabut dari vault.");
      onSaved();
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Gagal menyimpan egress");
    } finally { setBusy(""); }
  }

  async function runTest() {
    setErr(""); setMsg(""); setTest(null); setBusy("test");
    try {
      const res = await api.post<EgressTestResult>(`/accounts/${detail.id}/egress/test`);
      setTest(res);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Uji egress gagal");
    } finally { setBusy(""); }
  }

  const inputCls = "h-11 w-full rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20";
  const labelCls = "mb-0.5 block text-[13px] font-semibold text-text";

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <EgressBadge acc={detail} />
        <span className="inline-flex items-center gap-1 text-[12px] font-medium text-text-muted">
          <ShieldCheck className="h-3.5 w-3.5 text-brand-700" aria-hidden="true" />
          Fail-closed: proxy mati/salah = run gagal jelas, tidak pernah diam-diam direct.
        </span>
      </div>
      <p className="text-[13px] text-text-muted">
        Semua trafik akun ini — HTTP muse.ai, WebSocket Noise (termasuk fallback gateway),
        approval sentinel, health-check, dan profile-fetch — keluar lewat jalur ini.
        Kredensial proxy tersimpan terenkripsi di vault dan tidak pernah ditampilkan lagi.
      </p>
      {err && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">{err}</p>}
      {msg && <p className="rounded-md border border-brand-700/30 bg-brand-50 px-3 py-2 text-sm text-brand-800">{msg}</p>}
      <form onSubmit={save} className="space-y-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <div>
            <label htmlFor="eg-mode" className={labelCls}>Mode egress</label>
            <select id="eg-mode" value={mode} onChange={(e) => setMode(e.target.value as "direct" | "proxy")} className={`${inputCls} cursor-pointer`}>
              <option value="direct">Langsung (tanpa proxy)</option>
              <option value="proxy">Lewat proxy per akun</option>
            </select>
          </div>
          {mode === "proxy" && (
            <div>
              <label htmlFor="eg-scheme" className={labelCls}>Skema proxy</label>
              <select id="eg-scheme" value={scheme} onChange={(e) => setScheme(e.target.value)} className={`${inputCls} cursor-pointer`}>
                <option value="http">HTTP CONNECT</option>
                <option value="socks5">SOCKS5</option>
              </select>
            </div>
          )}
        </div>
        {mode === "proxy" && (
          <>
            <div className="grid gap-3 sm:grid-cols-[1fr_140px]">
              <div>
                <label htmlFor="eg-host" className={labelCls}>Host proxy</label>
                <input id="eg-host" value={host} onChange={(e) => setHost(e.target.value)} required
                  placeholder="proxy.example.com atau 203.0.113.10" autoComplete="off" className={inputCls} />
              </div>
              <div>
                <label htmlFor="eg-port" className={labelCls}>Port</label>
                <input id="eg-port" value={port} onChange={(e) => setPort(e.target.value)} required
                  inputMode="numeric" placeholder="8080" autoComplete="off" className={inputCls} />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <label htmlFor="eg-username" className={labelCls}>Username proxy (opsional)</label>
                <input id="eg-username" value={username} onChange={(e) => setUsername(e.target.value)}
                  placeholder={eg?.has_credentials ? `tersimpan (${eg.credential_hint ?? "••••"}) — kosongkan untuk mempertahankan` : "kosongkan bila proxy tanpa autentikasi"}
                  autoComplete="off" className={inputCls} />
              </div>
              <div>
                <label htmlFor="eg-password" className={labelCls}>Password proxy (write-only)</label>
                <input id="eg-password" type="password" value={password} onChange={(e) => setPassword(e.target.value)}
                  placeholder={eg?.has_credentials ? "tersimpan di vault — kosongkan untuk mempertahankan" : "password proxy"}
                  autoComplete="new-password" className={inputCls} />
              </div>
            </div>
            {eg?.has_credentials && (
              <label className="flex min-h-[44px] cursor-pointer items-center gap-2 text-[13px] font-medium text-text">
                <input type="checkbox" checked={clearCreds} onChange={(e) => setClearCreds(e.target.checked)}
                  className="h-4 w-4 accent-brand-700" />
                Hapus kredensial proxy tersimpan (proxy tanpa autentikasi)
              </label>
            )}
            <div className="grid gap-3 sm:grid-cols-3">
              <div>
                <label htmlFor="eg-country" className={labelCls}>Negara diharapkan</label>
                <input id="eg-country" value={expectedCountry} onChange={(e) => setExpectedCountry(e.target.value)}
                  placeholder="ID" autoComplete="off" className={inputCls} />
              </div>
              <div>
                <label htmlFor="eg-asn" className={labelCls}>ASN diharapkan</label>
                <input id="eg-asn" value={expectedAsn} onChange={(e) => setExpectedAsn(e.target.value)}
                  placeholder="AS12345" autoComplete="off" className={inputCls} />
              </div>
              <div>
                <label htmlFor="eg-note" className={labelCls}>Catatan</label>
                <input id="eg-note" value={note} onChange={(e) => setNote(e.target.value)}
                  placeholder="mis. proxy Jakarta" autoComplete="off" className={inputCls} />
              </div>
            </div>
          </>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" loading={busy === "save"} className="min-h-[44px]">Simpan Egress</Button>
          <Button type="button" variant="secondary" loading={busy === "test"} disabled={dirty} onClick={() => void runTest()} className="min-h-[44px]">
            <Globe className="h-4 w-4" /> Uji Egress
          </Button>
          {dirty && <span className="text-[12px] text-text-muted">Simpan dulu sebelum menguji — uji memakai policy tersimpan.</span>}
        </div>
      </form>
      {test && (
        <div className={`rounded-xl p-4 text-sm ${test.ok ? "bg-brand-50 text-brand-800" : "border border-danger/30 bg-danger/5 text-danger"}`} role="status">
          {test.ok ? (
            <p>
              <span className="font-bold">Egress OK.</span>{" "}
              IP keluar terdeteksi <code className="font-bold">{test.exit_ip}</code>
              {" "}lewat {test.mode === "proxy" ? `proxy ${test.scheme} ${test.host}:${test.port}` : "jalur langsung"}
              {" "}· latensi {test.latency_ms} ms.
            </p>
          ) : (
            <p>
              <span className="font-bold">Uji egress gagal (fail-closed).</span>{" "}
              {test.error} Trafik akun tidak dialihkan ke jalur langsung.
            </p>
          )}
        </div>
      )}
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
    <button type="button" onClick={onClick} className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>{children}</button>
  );
}

function IconBtn({ title, onClick, loading, children }: { title: string; onClick?: () => void; loading?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" title={title} onClick={onClick} className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-text-muted transition-colors hover:bg-surface-muted hover:text-text">
      {loading ? <RefreshCw className="h-3.5 w-3.5 animate-spin" /> : children}
    </button>
  );
}