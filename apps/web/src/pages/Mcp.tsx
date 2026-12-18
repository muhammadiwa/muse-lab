import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { AlertTriangle, Cog, Loader2, Lock, MoreHorizontal, Plug, Plus, ShieldCheck, XCircle } from "lucide-react";
import { ApiError, api, type Approval, type GatewayOverview, type McpInvocation, type McpServer, type PaginationMeta } from "../lib/api";
import { LoadMore, useIsMobile } from "../components/mobile";
import { Button, Card, HeroBand, Input, Modal, Pagination } from "../components/ui";

const TRANSPORT_LABEL: Record<string, string> = {
  streamable_http: "Streamable HTTP",
  http: "HTTP",
  sse: "SSE",
  stdio: "STDIO",
};

function transportLabel(t: string): string {
  return TRANSPORT_LABEL[t] ?? t;
}

function statusBadge(status: string): { label: string; cls: string; dot: string } {
  switch (status) {
    case "connected":
      return { label: "Terhubung", cls: "bg-brand-100 text-brand-800", dot: "bg-brand-700" };
    case "degraded":
      return { label: "Degraded", cls: "bg-warning/15 text-warning", dot: "bg-warning" };
    case "error":
      return { label: "Error", cls: "bg-danger/10 text-danger", dot: "bg-danger" };
    case "disabled":
      return { label: "Disabled", cls: "bg-surface-muted text-text-muted", dot: "bg-text-muted" };
    default:
      return { label: "Belum Probe", cls: "bg-surface-muted text-text-muted", dot: "bg-text-muted" };
  }
}

function endpointHost(s: McpServer): string {
  if (!s.endpoint) return "Tanpa endpoint";
  try {
    return new URL(s.endpoint).host;
  } catch {
    return s.endpoint;
  }
}

function fmtTime(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("id-ID", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function fmtClock(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

type ServerFilter = "all" | "connected" | "draft" | "error" | "degraded" | "disabled";

const FILTERS: { key: ServerFilter; label: string }[] = [
  { key: "all", label: "Semua Server" },
  { key: "connected", label: "Terhubung" },
  { key: "draft", label: "Belum Probe" },
  { key: "error", label: "Error" },
  { key: "degraded", label: "Degraded" },
  { key: "disabled", label: "Disabled" },
];

export function McpManagement() {
  const navigate = useNavigate();
  const isMobile = useIsMobile();
  const [gateway, setGateway] = useState<GatewayOverview | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [servers, setServers] = useState<McpServer[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [filter, setFilter] = useState<ServerFilter>("all");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(6);
  const [countAll, setCountAll] = useState(0);
  const [countConnected, setCountConnected] = useState(0);
  const [countDraft, setCountDraft] = useState(0);
  const [toolCounts, setToolCounts] = useState<Record<string, { total: number; enabled: number }>>({});
  const [countsTick, setCountsTick] = useState(0);
  const [menuFor, setMenuFor] = useState<string | null>(null);

  useEffect(() => {
    if (!menuFor) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuFor(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [menuFor]);
  const [editTarget, setEditTarget] = useState<McpServer | null>(null);
  const [archiveTarget, setArchiveTarget] = useState<McpServer | null>(null);
  const [busyId, setBusyId] = useState("");

  const [invocations, setInvocations] = useState<McpInvocation[]>([]);
  const [invTotal, setInvTotal] = useState(0);
  const [invFilter, setInvFilter] = useState("all");
  const [invPage, setInvPage] = useState(1);
  const invPageSize = 10;
  const [invDetail, setInvDetail] = useState<McpInvocation | null>(null);
  const [bottomTab, setBottomTab] = useState<"logs" | "rules">("logs");

  const serversSeq = useRef(0);
  const invSeq = useRef(0);

  async function loadServers() {
    const seq = ++serversSeq.current;
    const q = new URLSearchParams({ page: String(page), per_page: String(pageSize) });
    if (filter !== "all") q.set("status", filter);
    const r = await api.get<{ servers: McpServer[]; pagination: PaginationMeta }>(`/mcp/servers?${q}`);
    if (seq !== serversSeq.current) return;
    setServers((prev) => {
      if (!isMobile || page <= 1) return r.servers ?? [];
      const seen = new Set(prev.map((x) => x.id));
      return [...prev, ...(r.servers ?? []).filter((x) => !seen.has(x.id))];
    });
    setTotal(r.pagination?.total_items ?? r.servers?.length ?? 0);
  }

  async function loadInvocations() {
    const seq = ++invSeq.current;
    const q = new URLSearchParams({ page: String(invPage), per_page: String(invPageSize) });
    if (invFilter !== "all") q.set("status", invFilter);
    const r = await api.get<{ invocations: McpInvocation[]; pagination: PaginationMeta }>(`/mcp/invocations?${q}`);
    if (seq !== invSeq.current) return;
    setInvocations((prev) => {
      if (!isMobile || invPage <= 1) return r.invocations ?? [];
      const seen = new Set(prev.map((x) => x.id));
      return [...prev, ...(r.invocations ?? []).filter((x) => !seen.has(x.id))];
    });
    setInvTotal(r.pagination?.total_items ?? r.invocations?.length ?? 0);
  }

  async function loadCounts() {
    const totalOf = async (path: string) => {
      const r = await api.get<{ pagination: PaginationMeta }>(path);
      return r.pagination?.total_items ?? 0;
    };
    const [all, connected, draft] = await Promise.all([
      totalOf("/mcp/servers?per_page=1"),
      totalOf("/mcp/servers?status=connected&per_page=1"),
      totalOf("/mcp/servers?status=draft&per_page=1"),
    ]);
    setCountAll(all);
    setCountConnected(connected);
    setCountDraft(draft);
  }

  async function load() {
    setLoading(true);
    setError("");
    try {
      await Promise.all([
        loadServers(), loadInvocations(), loadCounts(),
        api.get<GatewayOverview>("/gateway/overview").then(setGateway).catch(() => {}),
      ]);
      setUpdatedAt(new Date());
      setCountsTick((t) => t + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat data MCP.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    setPage(1);
  }, [filter]);

  useEffect(() => {
    void loadServers().catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat server MCP."));
    void loadCounts().catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filter, page, pageSize]);

  useEffect(() => {
    setInvPage(1);
  }, [invFilter]);

  useEffect(() => {
    void loadInvocations().catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat invocation logs."));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [invFilter, invPage]);

  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(page, pageCount);
  const visible = servers;

  useEffect(() => {
    if (!loading && total > 0 && page > pageCount) setPage(pageCount);
  }, [loading, total, page, pageCount]);

  useEffect(() => {
    if (visible.length === 0) return;
    let cancelled = false;
    (async () => {
      const entries = await Promise.all(
        visible.map(async (s) => {
          try {
            const [all, enabled] = await Promise.all([
              api.get<{ pagination: PaginationMeta }>(`/mcp/servers/${s.id}/tools?per_page=1`),
              api.get<{ pagination: PaginationMeta }>(`/mcp/servers/${s.id}/tools?enabled=true&per_page=1`),
            ]);
            return [s.id, { total: all.pagination?.total_items ?? 0, enabled: enabled.pagination?.total_items ?? 0 }] as const;
          } catch {
            return [s.id, { total: 0, enabled: 0 }] as const;
          }
        }),
      );
      if (!cancelled && entries.length > 0) {
        setToolCounts((prev) => ({ ...prev, ...Object.fromEntries(entries) }));
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visible.map((s) => s.id).join(","), countsTick]);

  const stats = {
    total: countAll,
    connected: countConnected,
    draft: countDraft,
    invocations: invTotal,
  };

  async function setServerStatus(s: McpServer, status: string) {
    setBusyId(s.id);
    setNotice("");
    try {
      await api.patch(`/mcp/servers/${s.id}`, { status });
      setNotice(status === "disabled" ? `Server ${s.name} dinonaktifkan.` : `Server ${s.name} diaktifkan kembali sebagai draft.`);
      await load();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengubah status server.");
    } finally {
      setBusyId("");
      setMenuFor(null);
    }
  }

  async function probeServer(s: McpServer) {
    setBusyId(s.id);
    setNotice("");
    try {
      const r = await api.post<{ server: McpServer; probe: { ok: boolean; latency_ms: number; server_name: string; protocol_version: string; error: string } }>(
        `/mcp/servers/${s.id}/probe`,
      );
      if (r.probe.ok) {
        setNotice(`Probe ${s.name} berhasil: ${r.probe.server_name || "server"} (${r.probe.protocol_version || "-"}, ${r.probe.latency_ms} ms).`);
      } else {
        setNotice(`Probe ${s.name} gagal: ${r.probe.error || "tidak dapat terhubung"}.`);
      }
      await load();
    } catch (e) {
      setNotice(e instanceof ApiError ? e.message : "Gagal menjalankan probe server.");
    } finally {
      setBusyId("");
      setMenuFor(null);
    }
  }

  async function archiveServer(s: McpServer) {
    setBusyId(s.id);
    try {
      await api.del(`/mcp/servers/${s.id}`);
      setNotice(`Server ${s.name} diarsipkan.`);
      setArchiveTarget(null);
      await load();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengarsipkan server.");
    } finally {
      setBusyId("");
    }
  }

  const invPageCount = Math.max(1, Math.ceil(invTotal / invPageSize));
  const safeInvPage = Math.min(invPage, invPageCount);
  const visibleInv = invocations;

  return (
    <div>
      <HeroBand
        title="Manajemen MCP"
        description="Hubungkan MCP server via Streamable HTTP di belakang Policy Gateway untuk agent riset, konten, dan publish."
        actions={
          <Button onClick={() => navigate("/mcp/new")} ariaLabel="Tambah MCP Server">
            <Plus className="h-4 w-4" /> Tambah MCP Server
          </Button>
        }
      />

      {error && (
        <Card className="mb-4 flex flex-wrap items-center justify-between gap-3 border-danger/40">
          <p className="text-sm text-danger">{error}</p>
          <Button variant="secondary" onClick={() => void load()}>Coba Lagi</Button>
        </Card>
      )}
      {notice && (
        <div className="mb-4 rounded-md border border-brand-100 bg-brand-50 px-4 py-3 text-sm text-brand-800" role="status">
          {notice}
        </div>
      )}

      <section aria-label="Statistik MCP" className="mb-5 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label="Server Terdaftar" value={loading ? "…" : String(stats.total)} />
        <StatCard label="Tools Aktif" value={gateway ? String(gateway.mcp_tools_enabled) : "—"} accent />
        <StatCard label="Calls (24j)" value={gateway ? gateway.invocations_24h.toLocaleString("id-ID") : "—"} />
        <button
          type="button"
          onClick={() => navigate("/approvals")}
          aria-label={`Perlu approval: ${gateway?.pending_approvals ?? 0}. Buka persetujuan`}
          className="cursor-pointer rounded-lg text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
        >
          <StatCard label="Perlu Approval" value={gateway ? String(gateway.pending_approvals) : "—"} warn={(gateway?.pending_approvals ?? 0) > 0} />
        </button>
      </section>
      {updatedAt && (
        <p className="-mt-2 mb-3 text-[12px] text-text-muted md:hidden">
          Diperbarui {updatedAt.toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" })} · {stats.connected} terhubung · {stats.draft} belum probe
        </p>
      )}

      <div className="no-scrollbar -mx-4 mb-4 flex gap-2 overflow-x-auto px-4 pb-1 md:mx-0 md:px-0" role="tablist" aria-label="Filter status server">
        {FILTERS.map((f) => (
          <button
            key={f.key}
            type="button"
            role="tab"
            aria-selected={filter === f.key}
            onClick={() => setFilter(f.key)}
            className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${
              filter === f.key
                ? "bg-brand-700 text-white"
                : "border border-border bg-surface text-text-muted hover:border-brand-700/50 hover:text-text"
            }`}
          >
            {f.label}
            {f.key === "all" ? ` (${countAll})` : f.key === "connected" ? ` (${countConnected})` : f.key === "draft" ? ` (${countDraft})` : ""}
          </button>
        ))}
      </div>

      {loading ? (
        <Card className="flex items-center gap-3 py-10 text-sm text-text-muted">
          <Loader2 className="h-4 w-4 animate-spin" /> Memuat server MCP…
        </Card>
      ) : total === 0 ? (
        <Card className="flex flex-col items-center gap-3 py-12 text-center">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-brand-50 text-brand-700">
            <Plug className="h-6 w-6" />
          </span>
          <p className="text-base font-bold text-text">Belum ada MCP server</p>
          <p className="max-w-sm text-sm text-text-muted">Daftarkan server MCP pertama lewat Streamable HTTP, lalu tool-nya dapat diikat ke versi agent.</p>
          <Button onClick={() => navigate("/mcp/new")}>
            <Plus className="h-4 w-4" /> Tambah MCP Server
          </Button>
        </Card>
      ) : servers.length === 0 ? (
        <Card className="flex flex-col items-center gap-3 py-12 text-center">
          <p className="text-base font-bold text-text">Tidak ada server dengan status ini</p>
          <p className="text-sm text-text-muted">Coba filter status lain untuk melihat server yang terdaftar.</p>
          <Button variant="secondary" onClick={() => setFilter("all")}>Lihat Semua Server</Button>
        </Card>
      ) : (
        <>
          <section aria-label="Daftar server MCP" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {visible.map((s) => {
              const badge = statusBadge(s.status);
              const counts = toolCounts[s.id];
              return (
                <Card key={s.id} className="relative flex flex-col gap-3 p-4">
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-3">
                      <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-md bg-brand-50 text-brand-700">
                        <Plug className="h-5 w-5" />
                      </span>
                      <div className="min-w-0">
                        <h2 className="truncate text-[15px] font-bold text-text">{s.name}</h2>
                        <p className="truncate font-mono text-[12px] text-text-muted">
                          {transportLabel(s.transport)} · {endpointHost(s)}
                          {s.has_secret && (
                            <span className="ml-1.5 inline-flex items-center gap-0.5 font-sans font-semibold text-text-muted" title="Secret tersimpan di vault">
                              <Lock className="h-3 w-3" /> vault
                            </span>
                          )}
                        </p>
                      </div>
                    </div>
                    <span className={`inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-1 text-[12px] font-semibold ${badge.cls}`}>
                      <span className={`h-1.5 w-1.5 rounded-full ${badge.dot}`} />
                      {badge.label}
                    </span>
                  </div>

                  <p className="truncate font-mono text-[12px] text-text-muted" title={s.endpoint ?? undefined}>
                    {s.endpoint ?? "Tanpa endpoint"}
                  </p>

                  {s.status === "error" && (
                    <div className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2.5">
                      <p className="break-words text-[12px] font-medium text-danger">
                        {s.last_probe_error || "Probe terakhir gagal. Periksa endpoint dan transport."}
                      </p>
                      {s.last_probe_at && <p className="mt-0.5 text-[12px] text-text-muted">Probe terakhir {fmtTime(s.last_probe_at)}</p>}
                    </div>
                  )}
                  {s.status === "connected" && s.last_probe_at && (
                    <p className="text-[12px] text-text-muted">Probe terakhir {fmtTime(s.last_probe_at)}</p>
                  )}
                  {s.status === "degraded" && (
                    <p className="text-[12px] text-warning">Server terdegradasi. Periksa kembali endpoint sebelum dipakai agent.</p>
                  )}

                  <div className="mt-auto flex items-center justify-between gap-2 border-t border-border pt-3">
                    <span className="text-[12px] font-medium tabular-nums text-text-muted">
                      {counts ? `${counts.total} Tools · ${counts.enabled} aktif` : "Memuat tools…"}
                    </span>
                    <div className="relative flex items-center gap-1">
                      <button
                        type="button"
                        onClick={() => navigate(`/mcp/${s.id}`)}
                        className="flex min-h-[44px] cursor-pointer items-center rounded-md bg-brand-100 px-3.5 text-[13px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:bg-transparent md:px-2 md:py-1.5"
                      >
                        Detail &amp; Tools
                      </button>
                      <button
                        type="button"
                        aria-label={`Menu server ${s.name}`}
                        aria-haspopup="menu"
                        aria-expanded={menuFor === s.id}
                        onClick={() => setMenuFor(menuFor === s.id ? null : s.id)}
                        className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-9 md:w-9"
                      >
                        <MoreHorizontal className="h-5 w-5" />
                      </button>
                      {menuFor === s.id && (
                        <>
                          <button type="button" aria-label="Tutup menu" className="fixed inset-0 z-20 cursor-default" onClick={() => setMenuFor(null)} />
                          <div role="menu" aria-label={`Menu server ${s.name}`} className="absolute bottom-full right-0 z-30 mb-1 w-52 rounded-lg border border-border bg-surface p-1.5 shadow-popover">
                            <MenuItem onClick={() => { setMenuFor(null); navigate(`/mcp/${s.id}`); }}>Detail &amp; Tools</MenuItem>
                            <MenuItem disabled={busyId === s.id} onClick={() => void probeServer(s)}>Probe Sekarang</MenuItem>
                            <MenuItem onClick={() => { setMenuFor(null); setEditTarget(s); }}>Edit Server</MenuItem>
                            {s.status === "disabled" ? (
                              <MenuItem disabled={busyId === s.id} onClick={() => void setServerStatus(s, "draft")}>Aktifkan Server</MenuItem>
                            ) : (
                              <MenuItem disabled={busyId === s.id} onClick={() => void setServerStatus(s, "disabled")}>Nonaktifkan Server</MenuItem>
                            )}
                            <div className="my-1 border-t border-border" />
                            <MenuItem danger onClick={() => { setMenuFor(null); setArchiveTarget(s); }}>Arsipkan Server</MenuItem>
                          </div>
                        </>
                      )}
                    </div>
                  </div>
                </Card>
              );
            })}
          </section>
          {isMobile ? (
            <LoadMore shown={visible.length} total={total} noun="server" onLoadMore={() => setPage((pg) => pg + 1)} />
          ) : (
          <div className="mt-4">
            <Pagination
              page={safePage}
              pageCount={pageCount}
              total={total}
              noun="server"
              pageSize={pageSize}
              onPage={setPage}
              onPageSize={(s) => {
                setPageSize(s);
                setPage(1);
              }}
            />
          </div>
          )}
        </>
      )}

      <Card className="mt-5 p-0">
        <div className="flex flex-wrap items-start justify-between gap-3 border-b border-border px-4 py-4 md:px-5">
          <div>
            <h2 className="flex flex-wrap items-center gap-2 text-[16px] font-bold text-text">
              MCP Invocation Logs
              <span className="hidden rounded-md bg-surface-muted px-2 py-0.5 font-mono text-[11px] font-medium text-text-muted md:inline">GET /mcp/invocations</span>
            </h2>
            <p className="mt-1 max-w-xl text-[13px] text-text-muted">
              Jejak eksekusi nyata di belakang Policy Gateway (redaksi output, validasi input_schema, dan gate approval).
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {bottomTab === "logs" && (
              <label className="flex items-center gap-2 text-[12px] font-medium text-text-muted">
                <span className="sr-only">Filter status invocation</span>
                <select
                  aria-label="Filter status invocation"
                  value={invFilter}
                  onChange={(e) => setInvFilter(e.target.value)}
                  className="min-h-[44px] cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 md:h-9 md:min-h-0"
                >
                  <option value="all">Semua Status</option>
                  <option value="succeeded">succeeded</option>
                  <option value="pending">pending</option>
                  <option value="approved">approved</option>
                  <option value="running">running</option>
                  <option value="denied">denied</option>
                  <option value="failed">failed</option>
                  <option value="timed_out">timed_out</option>
                </select>
              </label>
            )}
            <button
              type="button"
              onClick={() => setBottomTab("logs")}
              aria-pressed={bottomTab === "logs"}
              className={`flex min-h-[44px] cursor-pointer items-center rounded-md px-3 text-[13px] font-semibold focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-2 ${bottomTab === "logs" ? "bg-brand-100 text-brand-800" : "text-text-muted hover:text-text"}`}
            >
              Invocation Logs ({invTotal}{invFilter !== "all" ? " hasil filter" : ""})
            </button>
            <button
              type="button"
              onClick={() => setBottomTab("rules")}
              aria-pressed={bottomTab === "rules"}
              className={`flex min-h-[44px] cursor-pointer items-center rounded-md px-3 text-[13px] font-semibold focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-2 ${bottomTab === "rules" ? "bg-brand-100 text-brand-800" : "text-text-muted hover:text-text"}`}
            >
              Gateway Rules
            </button>
          </div>
        </div>

        {bottomTab === "logs" ? (
          <div className="px-4 py-4 md:px-5">
            {loading ? (
              <p className="flex items-center gap-2 py-6 text-sm text-text-muted"><Loader2 className="h-4 w-4 animate-spin" /> Memuat invocation logs…</p>
            ) : invocations.length === 0 ? (
              <p className="py-8 text-center text-sm text-text-muted">Belum ada invocation dalam daftar ini. Invocation muncul setelah agent menjalankan tool melalui gateway.</p>
            ) : (
              <>
                <ul className="divide-y divide-border/70 md:hidden">
                  {visibleInv.map((inv) => (
                    <li key={inv.id}>
                      <button
                        type="button"
                        onClick={() => setInvDetail(inv)}
                        aria-label={`Detail invocation ${inv.tool_name}, status ${inv.status}`}
                        className="flex min-h-[56px] w-full cursor-pointer items-center gap-3 py-3 text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-brand-700/40"
                      >
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-mono text-[13px] font-semibold text-text">{inv.tool_name}</span>
                          <span className="mt-0.5 block truncate text-[12px] text-text-muted">
                            {fmtClock(inv.created_at)} · {inv.agent_id ? `agent ${inv.agent_id.slice(0, 8)}` : "Test Manual"}
                            {inv.duration_ms != null ? ` · ${inv.duration_ms} ms` : ""}
                          </span>
                        </span>
                        <InvocationStatusPill status={inv.status} />
                      </button>
                    </li>
                  ))}
                </ul>
                <div className="hidden overflow-x-auto md:block">
                  <table className="w-full min-w-[720px] text-left text-[13px]">
                    <thead>
                      <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                        <th className="py-2 pr-3 font-semibold">Waktu</th>
                        <th className="py-2 pr-3 font-semibold">Tool</th>
                        <th className="py-2 pr-3 font-semibold">Agent</th>
                        <th className="py-2 pr-3 font-semibold">Status Gateway</th>
                        <th className="py-2 pr-3 font-semibold">Latensi</th>
                        <th className="py-2 font-semibold">Output Guard</th>
                      </tr>
                    </thead>
                    <tbody>
                      {visibleInv.map((inv) => (
                        <tr
                          key={inv.id}
                          tabIndex={0}
                          onClick={() => setInvDetail(inv)}
                          onKeyDown={(e) => {
                            if (e.key === "Enter" || e.key === " ") {
                              e.preventDefault();
                              setInvDetail(inv);
                            }
                          }}
                          className="cursor-pointer border-b border-border/60 last:border-0 hover:bg-surface-low focus:bg-surface-low focus:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-brand-700/40"
                          title="Lihat detail invocation"
                        >
                          <td className="whitespace-nowrap py-2.5 pr-3 tabular-nums text-text-muted">{fmtClock(inv.created_at)}</td>
                          <td className="py-2.5 pr-3 font-mono text-[12px] font-medium text-text">{inv.tool_name}</td>
                          <td className="py-2.5 pr-3 font-mono text-[12px] text-text-muted">{inv.agent_id ? inv.agent_id.slice(0, 8) : "Test Manual"}</td>
                          <td className="py-2.5 pr-3"><InvocationStatusPill status={inv.status} /></td>
                          <td className="whitespace-nowrap py-2.5 pr-3 tabular-nums text-text-muted">{inv.duration_ms != null ? `${inv.duration_ms} ms` : "—"}</td>
                          <td className="py-2.5"><OutputGuard inv={inv} /></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {isMobile ? (
                  <LoadMore shown={visibleInv.length} total={invTotal} noun="invocation" onLoadMore={() => setInvPage((pg) => pg + 1)} />
                ) : (
                  <div className="mt-4">
                    <Pagination page={safeInvPage} pageCount={invPageCount} total={invTotal} noun="invocation" pageSize={invPageSize} onPage={setInvPage} />
                  </div>
                )}
              </>
            )}
          </div>
        ) : (
          <div className="grid gap-3 px-5 py-4 sm:grid-cols-2 xl:grid-cols-4">
            <RuleCard
              icon={<ShieldCheck className="h-4 w-4" />}
              title="Egress & Timeout Guard"
              text="Target privat pada argumen tool ditolak Policy Gateway. Deadline eksekusi mengikuti timeout per server."
            />
            <RuleCard
              icon={<Plug className="h-4 w-4" />}
              title="Discovery Default Disabled"
              text="Tool hasil discovery maupun manual selalu masuk disabled sampai diaktifkan setelah diperiksa. Tool yang hilang dari server tidak pernah dihapus otomatis."
            />
            <RuleCard
              icon={<AlertTriangle className="h-4 w-4" />}
              title="Approval Floor & Untrusted"
              text="Aksi Critical/Write mengunci lantai Always Approve. Semua output luar ditandai untrusted dan diredaksi."
            />
            <Card className="bg-surface-low p-4">
              <span className="flex h-8 w-8 items-center justify-center rounded-md bg-brand-50 text-brand-700"><Cog className="h-4 w-4" /></span>
              <h3 className="mt-2 text-[14px] font-bold text-text">Limits Workspace</h3>
              <dl className="mt-2 space-y-1.5 text-[13px]">
                <div className="flex items-center justify-between"><dt className="text-text-muted">Maks tool calls per run</dt><dd className="font-semibold tabular-nums text-text">10 (default)</dd></div>
                <div className="flex items-center justify-between"><dt className="text-text-muted">Maks output</dt><dd className="font-semibold tabular-nums text-text">64 KiB (default)</dd></div>
                <div className="flex items-center justify-between"><dt className="text-text-muted">Timeout eksekusi</dt><dd className="font-semibold tabular-nums text-text">Per server</dd></div>
              </dl>
              <p className="mt-2 text-[12px] text-text-muted">Nilai default gateway. Batas per binding diatur di versi agent.</p>
            </Card>
          </div>
        )}
      </Card>

      <EditServerModal
        server={editTarget}
        onClose={() => setEditTarget(null)}
        onSaved={async (name) => {
          setEditTarget(null);
          setNotice(`Server ${name} diperbarui.`);
          await load();
        }}
      />

      <Modal open={archiveTarget !== null} title={archiveTarget ? `Arsipkan ${archiveTarget.name}?` : "Arsipkan server"} onClose={() => setArchiveTarget(null)}>
        <p className="text-sm text-text-muted">
          Server dan tool-nya tidak dapat dipanggil lagi. Invocation logs tetap tersimpan untuk audit.
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setArchiveTarget(null)}>Batal</Button>
          <button
            type="button"
            disabled={busyId === archiveTarget?.id}
            onClick={() => archiveTarget && void archiveServer(archiveTarget)}
            className="inline-flex h-[46px] cursor-pointer items-center justify-center gap-2 rounded-md border border-danger px-4 text-[15px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {busyId === archiveTarget?.id && <Loader2 className="h-4 w-4 animate-spin" />}
            Ya, Arsipkan
          </button>
        </div>
      </Modal>

      <InvocationDetailModal
        inv={invDetail}
        onClose={() => setInvDetail(null)}
        onDecided={async () => {
          await load();
        }}
      />
    </div>
  );
}

function RuleCard({ icon, title, text }: { icon: React.ReactNode; title: string; text: string }) {
  return (
    <Card className="bg-surface-low p-4">
      <span className="flex h-8 w-8 items-center justify-center rounded-md bg-brand-50 text-brand-700">{icon}</span>
      <h3 className="mt-2 text-[14px] font-bold text-text">{title}</h3>
      <p className="mt-1 text-[13px] leading-relaxed text-text-muted">{text}</p>
    </Card>
  );
}

function InvocationStatusPill({ status }: { status: string }) {
  const map: Record<string, string> = {
    succeeded: "bg-brand-100 text-brand-800",
    pending: "bg-warning/15 text-warning",
    approved: "bg-warning/15 text-warning",
    running: "bg-info/10 text-info",
    denied: "bg-danger/10 text-danger",
    failed: "bg-danger/10 text-danger",
    timed_out: "bg-danger/10 text-danger",
  };
  return (
    <span className={`inline-flex rounded-full px-2.5 py-1 text-[11px] font-semibold ${map[status] ?? "bg-surface-muted text-text-muted"}`}>
      {status}
    </span>
  );
}

function OutputGuard({ inv }: { inv: McpInvocation }) {
  if (inv.violation) return <span className="text-danger">Ditolak policy{inv.error_code ? ` · ${inv.error_code}` : ""}</span>;
  if (inv.status === "pending" || inv.status === "approved") return <span className="text-warning">Menunggu approval</span>;
  if (inv.error_code) return <span className="text-danger">{inv.error_code}</span>;
  if (inv.status === "succeeded") return <span className="text-text-muted">Untrusted · Redacted</span>;
  return <span className="text-text-muted">—</span>;
}

function JsonBlock({ title, value }: { title: string; value?: Record<string, unknown> }) {
  return (
    <div>
      <p className="mb-1.5 text-[12px] font-semibold text-text-muted">{title}</p>
      <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-surface-low p-3 font-mono text-[12px] leading-relaxed text-text">
        {value && Object.keys(value).length > 0 ? JSON.stringify(value, null, 2) : "Belum ada data."}
      </pre>
    </div>
  );
}

function InvocationDetailModal({
  inv,
  onClose,
  onDecided,
}: {
  inv: McpInvocation | null;
  onClose: () => void;
  onDecided: () => Promise<void>;
}) {
  const [approval, setApproval] = useState<Approval | null>(null);
  const [approvalError, setApprovalError] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  async function loadApproval(id: string) {
    setApprovalError("");
    try {
      setApproval(await api.get<Approval>(`/approvals/${id}`));
    } catch (e) {
      setApproval(null);
      setApprovalError(e instanceof Error ? e.message : "Gagal memuat approval.");
    }
  }

  useEffect(() => {
    setApproval(null);
    setApprovalError("");
    setNote("");
    if (!inv?.approval_id) return;
    void loadApproval(inv.approval_id);
  }, [inv?.approval_id]);

  async function decide(decision: "approved" | "rejected") {
    if (!approval) return;
    setBusy(true);
    setNote("");
    try {
      await api.patch(`/approvals/${approval.id}`, { decision });
      setNote(decision === "approved" ? "Approval disetujui. Tool dapat dilanjutkan gateway." : "Approval ditolak. Tool dibatalkan.");
      const r = await api.get<Approval>(`/approvals/${approval.id}`).catch(() => null);
      if (r) setApproval(r);
      await onDecided();
    } catch (e) {
      setNote(e instanceof Error ? e.message : "Gagal memutuskan approval.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal open={inv !== null} title="Detail Invocation" onClose={onClose}>
      {inv && (
        <div className="space-y-4">
          <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-[13px]">
            <DetailField label="Waktu" value={fmtTime(inv.created_at)} />
            <DetailField label="Latensi" value={inv.duration_ms != null ? `${inv.duration_ms} ms` : "—"} />
            <DetailField label="Server :: Tool" value={inv.tool_name} mono />
            <DetailField label="Agent" value={inv.agent_id ? inv.agent_id.slice(0, 8) : "Test manual (tanpa agent)"} mono />
            <DetailField label="Status Gateway" value={inv.status} />
            <DetailField label="Trace ID" value={inv.tool_call_id || "—"} mono />
          </dl>
          {inv.error_code && (
            <p className="flex items-center gap-2 text-[13px] text-danger">
              <XCircle className="h-4 w-4 shrink-0" /> {inv.error_code}
              {inv.violation ? " · dicatat sebagai pelanggaran policy" : ""}
            </p>
          )}
          <JsonBlock title="Input (Redacted)" value={inv.input_redacted} />
          <JsonBlock title="Output (Redacted)" value={inv.output_redacted} />
          {inv.approval_id && (
            <div className="rounded-md border border-border bg-surface-low p-3">
              <p className="text-[13px] font-semibold text-text">Keputusan approval</p>
              {approvalError ? (
                <div className="mt-1">
                  <p className="text-[13px] text-danger" role="alert">Gagal memuat approval: {approvalError}</p>
                  <Button variant="secondary" className="mt-2" onClick={() => inv.approval_id && void loadApproval(inv.approval_id)}>
                    Muat Ulang Approval
                  </Button>
                </div>
              ) : !approval ? (
                <p className="mt-1 flex items-center gap-2 text-[13px] text-text-muted"><Loader2 className="h-3.5 w-3.5 animate-spin" /> Memuat approval…</p>
              ) : approval.status === "pending" ? (
                <>
                  <p className="mt-1 text-[13px] text-text-muted">{approval.action_summary} · Risiko {approval.risk_level} · Menunggu keputusan</p>
                  <div className="mt-3 flex gap-2">
                    <Button className="flex-1 sm:flex-none" loading={busy} onClick={() => void decide("approved")}>Setujui</Button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void decide("rejected")}
                      className="inline-flex h-[46px] cursor-pointer items-center justify-center rounded-md border border-danger px-4 text-[15px] font-semibold text-danger hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      Tolak
                    </button>
                  </div>
                </>
              ) : (
                <p className="mt-1 text-[13px] text-text-muted">Status approval: <span className="font-semibold capitalize text-text">{approval.status}</span></p>
              )}
              {note && <p className="mt-2 text-[13px] text-text-muted" role="status">{note}</p>}
            </div>
          )}
        </div>
      )}
    </Modal>
  );
}

function DetailField({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="min-w-0">
      <dt className="text-[12px] font-semibold uppercase tracking-wide text-text-muted">{label}</dt>
      <dd className={`mt-0.5 truncate text-text ${mono ? "font-mono text-[12px]" : "text-[13px] font-medium"}`} title={value}>{value}</dd>
    </div>
  );
}

function isPrivateEditHost(h: string): boolean {
  const host = h.toLowerCase();
  if (host === "localhost" || host.endsWith(".localhost") || host.endsWith(".local")) return true;
  if (!host.includes(".") && !host.includes(":")) return true;
  const m = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (m) {
    const a = Number(m[1]);
    const b = Number(m[2]);
    return a === 10 || a === 127 || a === 0 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b <= 127);
  }
  return host === "::1";
}

function EditServerModal({
  server,
  onClose,
  onSaved,
}: {
  server: McpServer | null;
  onClose: () => void;
  onSaved: (name: string) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [transport, setTransport] = useState("streamable_http");
  const [endpoint, setEndpoint] = useState("");
  const [timeoutSec, setTimeoutSec] = useState("30");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!server) return;
    setName(server.name);
    setTransport(server.transport);
    setEndpoint(server.endpoint ?? "");
    setTimeoutSec(String(Math.round((server.timeout_ms || 30000) / 1000)));
    setErr("");
  }, [server]);

  async function save() {
    if (!server) return;
    if (!name.trim()) {
      setErr("Nama server wajib diisi.");
      return;
    }
    const ep = endpoint.trim();
    if (!ep) {
      setErr("Endpoint URL wajib diisi.");
      return;
    }
    try {
      const u = new URL(ep);
      if (u.username || u.password) {
        setErr("Endpoint tidak boleh mengandung kredensial userinfo.");
        return;
      }
      const allowLocal = (server.egress_policy as Record<string, unknown> | undefined)?.allow_local === true;
      if (u.protocol !== "https:" && !(u.protocol === "http:" && allowLocal)) {
        setErr("Endpoint harus HTTPS (HTTP hanya bila target privat diizinkan di egress policy).");
        return;
      }
      if (u.protocol === "https:" && isPrivateEditHost(u.hostname) && !allowLocal) {
        setErr("Endpoint HTTPS ke host privat hanya diizinkan bila target privat diizinkan di egress policy.");
        return;
      }
    } catch {
      setErr("Endpoint bukan URL yang valid.");
      return;
    }
    const timeout = Number(timeoutSec);
    if (!Number.isFinite(timeout) || timeout < 1 || timeout > 300) {
      setErr("Timeout harus antara 1 dan 300 detik.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await api.patch(`/mcp/servers/${server.id}`, {
        name: name.trim(),
        transport,
        endpoint: ep,
        timeout_ms: Math.round(timeout) * 1000,
      });
      await onSaved(name.trim());
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Gagal menyimpan server.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal open={server !== null} title="Edit Server" onClose={onClose}>
      <div className="space-y-4">
        <Input id="edit-mcp-name" label="Nama Server" value={name} onChange={setName} required />
        <div>
          <label htmlFor="edit-mcp-transport" className="mb-0.5 block text-[13px] font-semibold text-text">Transport</label>
          <select
            id="edit-mcp-transport"
            value={transport}
            onChange={(e) => setTransport(e.target.value)}
            className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          >
            <option value="streamable_http">Streamable HTTP (JSON-RPC)</option>
            {transport === "http" && <option value="http">HTTP (legacy)</option>}
          </select>
          <p className="mt-1 text-[12px] text-text-muted">Transport legacy SSE dan STDIO tidak dijalankan gateway, jadi tidak ditawarkan.</p>
        </div>
        <Input id="edit-mcp-endpoint" label="Endpoint URL" value={endpoint} onChange={setEndpoint} placeholder="https://mcp.example.com/v1" />
        <Input id="edit-mcp-timeout" label="Timeout (detik)" type="number" value={timeoutSec} onChange={setTimeoutSec} />
        <p className="text-[12px] text-text-muted">Status koneksi dan secret server diatur terpisah. Perubahan endpoint tidak otomatis menjalankan probe.</p>
        {err && <p className="text-sm text-danger" role="alert">{err}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button loading={busy} onClick={() => void save()}>Simpan Server</Button>
        </div>
      </div>
    </Modal>
  );
}

function MenuItem({
  children,
  onClick,
  disabled,
  danger,
}: {
  children: React.ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  danger?: boolean;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className={`flex min-h-[44px] w-full cursor-pointer items-center rounded-md px-2.5 text-left text-[13px] font-medium transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50 md:min-h-0 md:py-2 ${
        danger ? "text-danger hover:bg-danger/5" : "text-text hover:bg-surface-muted"
      }`}
    >
      {children}
    </button>
  );
}

function StatCard({ label, value, accent, warn }: { label: string; value: string; accent?: boolean; warn?: boolean }) {
  return (
    <Card className="h-full p-4">
      <p className="text-[12px] font-medium text-text-muted">{label}</p>
      <p className={`mt-1 text-[26px] font-bold tabular-nums leading-none ${warn ? "text-warning" : accent ? "text-brand-700" : "text-text"}`}>{value}</p>
    </Card>
  );
}
