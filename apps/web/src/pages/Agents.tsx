import { useCallback, useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  Bot, Plus, Play, Pause, MessagesSquare, Settings, Grid, List, Link2, GitCommitVertical, Upload,
} from "lucide-react";
import { api, resolveAgentRoomId, type Account, type AccountListSummary, type Agent, type AgentVersion, type PaginationMeta } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Modal, Pagination, StatusPill } from "../components/ui";
import { LoadMore, useIsMobile } from "../components/mobile";
import { Search } from "lucide-react";

const PAGE_SIZES = [6, 12, 24];

const ONLINE = new Set(["ready", "idle", "busy", "degraded", "error"]);

// sessionLabel maps the computed presence/status to the session wording
// used on the card (design: "Sesi" row). Values come from backend state.
function sessionLabel(a: Agent): string {
  const s = a.presence ?? a.status;
  if (ONLINE.has(s)) return "Aktif";
  if (s === "disabled") return "Berhenti";
  if (s === "draft") return "Draf";
  return s;
}

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

export function Agents() {
  const { workspace } = useSession();
  const isMobile = useIsMobile();
  const [params, setParams] = useSearchParams();
  const [searchDraft, setSearchDraft] = useState(params.get("q") ?? "");
  const navigate = useNavigate();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<"all" | "online" | "paused" | "draft">("all");
  const [view, setView] = useState<"grid" | "table">("grid");
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(6);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [counts, setCounts] = useState({ all: 0, online: 0, paused: 0, draft: 0 });
  const [accountSummary, setAccountSummary] = useState<AccountListSummary | null>(null);

  const [bindFor, setBindFor] = useState<Agent | null>(null);
  const [selected, setSelected] = useState<Record<string, string>>({});

  const q = params.get("q")?.toLowerCase() ?? "";

  // Server-side paging: the backend filters by status/q and returns one
  // page plus its pagination meta.
  const loadPage = useCallback(() => {
    if (!workspace) return;
    const query = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    if (filter !== "all") query.set("status", filter);
    if (q) query.set("q", q);
    api.get<{ agents: Agent[]; pagination: PaginationMeta }>(`/agents?${query}`)
      .then((r) => {
        setAgents((prev) => {
          if (!isMobile || page <= 1) return r.agents;
          const seen = new Set(prev.map((a) => a.id));
          return [...prev, ...r.agents.filter((a) => !seen.has(a.id))];
        });
        setMeta(r.pagination);
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace, page, perPage, filter, q, isMobile]);

  const loadCounts = useCallback(() => {
    if (!workspace) return;
    const fetchCount = (status?: string) =>
      api.get<{ pagination: PaginationMeta }>(`/agents?per_page=1${status ? `&status=${status}` : ""}`)
        .then((r) => r.pagination.total_items).catch(() => 0);
    Promise.all([fetchCount(), fetchCount("online"), fetchCount("paused"), fetchCount("draft")])
      .then(([all, online, paused, draft]) => setCounts({ all, online, paused, draft }));
  }, [workspace]);

  const loadAccounts = useCallback(() => {
    if (!workspace) return;
    api.get<{ accounts: Account[]; summary: AccountListSummary }>("/accounts?per_page=100")
      .then((r) => { setAccounts(r.accounts); setAccountSummary(r.summary); })
      .catch(() => {});
  }, [workspace]);

  // reload refreshes page, counts, and accounts after mutations.
  const load = useCallback(() => { loadPage(); loadCounts(); loadAccounts(); }, [loadPage, loadCounts, loadAccounts]);

  useEffect(loadPage, [loadPage]);
  useEffect(() => { loadCounts(); loadAccounts(); }, [loadCounts, loadAccounts]);

  // Keep the current page valid when filters, search, or page size
  // shrink the result set underneath it.
  useEffect(() => { setPage(1); }, [filter, q, perPage]);
  useEffect(() => {
    if (meta && meta.total_pages > 0 && page > meta.total_pages) setPage(meta.total_pages);
  }, [meta, page]);

  async function publish(agent: Agent) {
    setError("");
    try {
      const { versions } = await api.get<{ versions: AgentVersion[] }>(`/agents/${agent.id}/versions?per_page=100`);
      if (versions.length === 0) { setError("Buat versi terlebih dahulu sebelum publish."); return; }
      const latest = [...versions].sort((x, y) => y.version_no - x.version_no)[0];
      await api.post(`/agents/${agent.id}/publish`, { version_id: latest.id });
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal publish"); }
  }

  async function setStatus(agent: Agent, next: string) {
    setError("");
    try {
      await api.post(`/agents/${agent.id}/status`, { status: next });
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal mengubah status"); }
  }

  function openBind(agent: Agent) {
    setBindFor(agent);
    setSelected({});
    api.get<{ bindings: { account_id: string; role: string }[] }>(`/agents/${agent.id}/accounts?per_page=100`)
      .then((r) => {
        const cur: Record<string, string> = {};
        for (const b of r.bindings) cur[b.account_id] = b.role;
        setSelected(cur);
      })
      .catch(() => setSelected({}));
  }

  async function saveBindings() {
    if (!bindFor) return;
    setError("");
    const bindings = Object.entries(selected).map(([accountId, role]) => ({ account_id: accountId, role, priority: 0 }));
    try {
      await api.put(`/agents/${bindFor.id}/accounts`, { bindings });
      setBindFor(null);
      load();
    } catch (err) { setError(err instanceof Error ? err.message : "Gagal menyimpan binding"); }
  }

  return (
    <div>
      <HeroBand
        title="Manajemen Agent"
        description="Kelola seluruh agent aktif, sesi akun Muse, dan integrasi MCP tools."
        actions={<Button onClick={() => navigate("/agents/new")}><Plus className="h-4 w-4" /> Buat Agent</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <p className="-mt-2 mb-3 text-[13px] text-text-muted md:hidden">
        {counts.all} agent terdaftar · {counts.online} online
      </p>
      <form
        className="mb-3 md:hidden"
        onSubmit={(e) => {
          e.preventDefault();
          const next = new URLSearchParams(params);
          if (searchDraft.trim()) next.set("q", searchDraft.trim());
          else next.delete("q");
          setParams(next);
        }}
      >
        <label className="flex min-h-[48px] items-center gap-2 rounded-full border border-border bg-surface px-4">
          <Search className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
          <input
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
            placeholder="Cari agent atau role…"
            aria-label="Cari agent atau role"
            className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none"
          />
        </label>
      </form>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:overflow-visible md:px-0">
          <Pill active={filter === "all"} onClick={() => setFilter("all")}>Semua ({counts.all})</Pill>
          <Pill active={filter === "online"} onClick={() => setFilter("online")}>Online ({counts.online})</Pill>
          <Pill active={filter === "paused"} onClick={() => setFilter("paused")}>Paused ({counts.paused})</Pill>
          <Pill active={filter === "draft"} onClick={() => setFilter("draft")}>Draft ({counts.draft})</Pill>
        </div>
        <div className="hidden items-center gap-2 md:flex">
          <span className="text-[12px] text-text-muted">{accountSummary ? `${accountSummary.total} Akun Muse · ${accountSummary.connected} terhubung` : `${accounts.length} Akun Muse`}</span>
          <button type="button" onClick={() => setView("grid")} className={`flex h-11 w-11 cursor-pointer items-center justify-center rounded-lg border md:h-auto md:w-auto md:p-2 ${view === "grid" ? "bg-brand-700 text-white" : "border-border text-text-muted"}`} aria-label="Grid"><Grid className="h-4 w-4" /></button>
          <button type="button" onClick={() => setView("table")} className={`flex h-11 w-11 cursor-pointer items-center justify-center rounded-lg border md:h-auto md:w-auto md:p-2 ${view === "table" ? "bg-brand-700 text-white" : "border-border text-text-muted"}`} aria-label="Tabel"><List className="h-4 w-4" /></button>
        </div>
      </div>

      {agents.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          {counts.all === 0 ? "Belum ada agent. Klik \"Buat Agent\" untuk memulai." : "Tidak ada agent yang cocok dengan filter saat ini."}
        </Card>
      ) : view === "table" && !isMobile ? (
        <Card className="mt-4 overflow-x-auto p-0">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-3">Agent</th><th className="px-4 py-3">Role</th><th className="px-4 py-3">Status</th><th className="px-4 py-3">Akun</th><th className="px-4 py-3">Terakhir Aktif</th><th className="px-4 py-3">Aksi</th>
            </tr></thead>
            <tbody>
              {agents.map((a) => (
                <tr key={a.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2.5">
                      <span className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-100 text-xs font-bold text-brand-800">{a.display_name.slice(0, 1).toUpperCase()}</span>
                      <button type="button" onClick={() => navigate(`/agents/${a.id}`)} className="cursor-pointer text-left">
                        <p className="font-semibold text-text hover:text-brand-700">{a.display_name}</p>
                        <p className="text-[11px] text-text-muted">/{a.slug}</p>
                      </button>
                    </div>
                  </td>
                  <td className="px-4 py-3 text-text-muted">{a.role_key ?? "—"}</td>
                  <td className="px-4 py-3"><StatusPill status={a.presence ?? a.status} /></td>
                  <td className="px-4 py-3 text-text-muted">{a.account_label ?? "belum di-bind"}</td>
                  <td className="px-4 py-3 whitespace-nowrap text-[13px] text-text-muted">{a.last_heartbeat_at ? fmtDate(a.last_heartbeat_at) : "—"}</td>
                  <td className="px-4 py-3">
                    <div className="flex gap-1">
                      {a.status === "disabled" ? (
                        <IconBtn title="Resume" onClick={() => void setStatus(a, "ready")}><Play className="h-3.5 w-3.5" /></IconBtn>
                      ) : ONLINE.has(a.status) || a.status === "degraded" || a.status === "error" ? (
                        <IconBtn title="Pause" onClick={() => void setStatus(a, "disabled")}><Pause className="h-3.5 w-3.5" /></IconBtn>
                      ) : (
                        <IconBtn title="Pause tersedia setelah publish" disabled><Pause className="h-3.5 w-3.5" /></IconBtn>
                      )}
                      <IconBtn title="Versi" onClick={() => navigate(`/agents/${a.id}?tab=versions`)}><GitCommitVertical className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Publish versi terbaru" onClick={() => publish(a)}><Upload className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Binding" onClick={() => openBind(a)}><Link2 className="h-3.5 w-3.5" /></IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      ) : (
        <div className="mt-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {agents.map((a) => (
            <Card key={a.id} className="flex min-w-0 flex-col p-4">
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-brand-100 text-base font-bold text-brand-800">{a.display_name.slice(0, 1).toUpperCase()}</span>
                  <div className="min-w-0 flex-1">
                    <button type="button" onClick={() => navigate(`/agents/${a.id}`)} className="block max-w-full cursor-pointer text-left">
                      <h3 className="truncate text-[15px] font-bold text-text hover:text-brand-700">{a.display_name}</h3>
                    </button>
                    <p className="truncate text-[12px] text-text-muted">{a.role_key ?? "—"}</p>
                  </div>
                </div>
                <span className="shrink-0"><StatusPill status={a.presence ?? a.status} /></span>
              </div>
              {a.description && <p className="mt-2.5 line-clamp-2 text-[12px] text-text-muted">{a.description}</p>}
              {a.capacity_percent != null && (
                <div className="mt-3">
                  <div className="flex items-center justify-between text-[12px]"><span className="text-text-muted">Kapasitas</span><span className="font-semibold text-text">{a.capacity_percent}% terpakai</span></div>
                  <div className="mt-1 h-1.5 w-full rounded-full bg-surface-muted"><div className={`h-1.5 rounded-full ${a.capacity_percent >= 80 ? "bg-warning" : "bg-brand-700"}`} style={{ width: `${Math.min(100, a.capacity_percent)}%` }} /></div>
                </div>
              )}
              <div className="mt-3 space-y-1 text-[12px]">
                <p className="flex items-center justify-between gap-3"><span className="shrink-0 text-text-muted">Sesi</span><span className="truncate text-right font-semibold text-text">{sessionLabel(a)}</span></p>
                <p className="flex items-center justify-between gap-3"><span className="shrink-0 text-text-muted">Akun</span><span className="truncate text-right font-semibold text-text">{a.account_label ?? "belum di-bind"}</span></p>
              </div>
              <p className="mt-2 text-[12px] leading-relaxed text-text-muted">
                {a.last_heartbeat_at ? `Heartbeat terakhir ${fmtDate(a.last_heartbeat_at)}` : "Belum ada heartbeat"}
                {a.created_at ? ` · Dibuat ${fmtDate(a.created_at)}` : ""}
              </p>
              <div className="mt-auto flex gap-2 pt-4">
                <button
                  type="button"
                  onClick={() => { void (async () => { try { navigate(`/rooms/${await resolveAgentRoomId(a.id, a.display_name)}`); } catch { navigate("/rooms"); } })(); }}
                  className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md bg-brand-100 px-3 text-[13px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:hidden"
                >
                  <MessagesSquare className="h-4 w-4" aria-hidden="true" /> Chat
                </button>
                <button
                  type="button"
                  onClick={() => navigate(`/agents/${a.id}`)}
                  className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center rounded-md border border-border bg-surface px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:hidden"
                >
                  Detail
                </button>
                {a.status === "disabled" ? (
                  <IconBtn title="Resume" onClick={() => void setStatus(a, "ready")}><Play className="h-4 w-4" /></IconBtn>
                ) : ONLINE.has(a.status) || a.status === "degraded" || a.status === "error" ? (
                  <IconBtn title="Pause" onClick={() => void setStatus(a, "disabled")}><Pause className="h-4 w-4" /></IconBtn>
                ) : (
                  <IconBtn title="Pause tersedia setelah publish" disabled><Pause className="h-4 w-4" /></IconBtn>
                )}
                <span className="hidden md:contents">
                  <IconBtn title="Buka room agent ini" onClick={() => { void (async () => { try { navigate(`/rooms/${await resolveAgentRoomId(a.id, a.display_name)}`); } catch { navigate("/rooms"); } })(); }}><MessagesSquare className="h-4 w-4" /></IconBtn>
                  <IconBtn title="Detail & versi" onClick={() => navigate(`/agents/${a.id}?tab=versions`)}><Settings className="h-4 w-4" /></IconBtn>
                </span>
              </div>
            </Card>
          ))}
        </div>
      )}

      {meta && meta.total_items > 0 && isMobile && (
        <LoadMore
          shown={agents.length}
          total={meta.total_items}
          noun="agent"
          onLoadMore={() => setPage((p) => p + 1)}
        />
      )}
      {meta && meta.total_items > 0 && !isMobile && (
        <div className="mt-5">
          <Pagination
            page={meta.page}
            pageCount={Math.max(1, meta.total_pages)}
            total={meta.total_items}
            noun="agent"
            pageSize={meta.per_page}
            pageSizeOptions={PAGE_SIZES}
            onPage={setPage}
            onPageSize={(n) => setPerPage(n)}
          />
        </div>
      )}

      <Modal open={bindFor !== null} title={`Binding akun — ${bindFor?.display_name ?? ""}`} onClose={() => setBindFor(null)}>
        {accounts.length === 0 ? (
          <p className="text-sm text-text-muted">Belum ada akun terhubung. Hubungkan akun di halaman Multi Account.</p>
        ) : (
          <div className="space-y-3">
            {accounts.map((acc) => (
              <div key={acc.id} className="flex items-center justify-between gap-3">
                <span className="flex items-center gap-2 text-sm text-text"><Bot className="h-4 w-4 text-text-muted" /> {acc.label}</span>
                <select aria-label={`Role binding ${acc.label}`} value={selected[acc.id] ?? ""} onChange={(e) => setSelected((prev) => { const n = { ...prev }; if (e.target.value === "") delete n[acc.id]; else n[acc.id] = e.target.value; return n; })} className="cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] focus:outline-none focus:ring-2 focus:ring-brand-700/30">
                  <option value="">— tidak di-bind</option>
                  <option value="primary">primary</option>
                  <option value="fallback">fallback</option>
                </select>
              </div>
            ))}
            <Button className="w-full" onClick={saveBindings}>Simpan Binding</Button>
          </div>
        )}
      </Modal>
    </div>
  );
}

function Pill({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-3 md:py-1.5 ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>{children}</button>
  );
}

function IconBtn({ title, onClick, disabled, children }: { title: string; onClick?: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" title={title} aria-label={title} onClick={onClick} disabled={disabled} className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text disabled:cursor-not-allowed disabled:opacity-40 md:h-9 md:w-9">{children}</button>
  );
}