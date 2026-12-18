import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Activity, ArrowLeft, Check, Info, Loader2, Lock, Pencil, Play, Plus, Search, X } from "lucide-react";
import {
  ApiError,
  api,
  type McpDiscoveryPreview,
  type McpServer,
  type McpTestResult,
  type McpTool,
  type McpToolBindingInfo,
  type PaginationMeta,
} from "../lib/api";
import { Button, Card, Checkbox, Input, Modal, Pagination } from "../components/ui";
import { LoadMore, useIsMobile } from "../components/mobile";
import type { GatewayOverview } from "../lib/api";
import { Copy } from "lucide-react";

const TRANSPORT_LABEL: Record<string, string> = {
  streamable_http: "Streamable HTTP",
  http: "HTTP",
  sse: "SSE",
  stdio: "STDIO",
};

const STATUS_OPTIONS: { value: string; label: string }[] = [
  { value: "draft", label: "Draft (Belum Probe)" },
  { value: "disabled", label: "Nonaktif" },
];

function statusMeta(status: string): { label: string; cls: string; dot: string } {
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

function riskCls(risk: string): string {
  switch (risk) {
    case "critical":
      return "bg-danger/10 text-danger";
    case "high":
      return "bg-warning/15 text-warning";
    case "medium":
      return "bg-warning/10 text-warning";
    default:
      return "bg-brand-100 text-brand-800";
  }
}

function floorText(risk: string): string {
  if (risk === "critical") return "Critical · Always Approve (Locked)";
  if (risk === "high") return "High · Auto memaksa approval";
  return "Sesuai mode binding";
}

function prettySchema(v?: Record<string, unknown>): string {
  if (!v || Object.keys(v).length === 0) return "";
  return JSON.stringify(v, null, 2);
}

function fmtDateTime(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("id-ID", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function payloadSkeleton(tool: McpTool | null): string {
  if (!tool?.input_schema) return "{}";
  const required = Array.isArray(tool.input_schema.required) ? (tool.input_schema.required as unknown[]) : [];
  const obj: Record<string, unknown> = {};
  for (const k of required) {
    if (typeof k === "string") obj[k] = "";
  }
  return JSON.stringify(obj, null, 2);
}

type DetailTab = "schema" | "test" | "vault";

export function McpDetail() {
  const { serverId } = useParams();
  const navigate = useNavigate();
  const isMobile = useIsMobile();
  const [gatewayRow, setGatewayRow] = useState<GatewayOverview["mcp_servers"][number] | null>(null);
  const [server, setServer] = useState<McpServer | null>(null);
  const [tools, setTools] = useState<McpTool[]>([]);
  const [toolsTotal, setToolsTotal] = useState(0);
  const [enabledTotal, setEnabledTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [selectedToolId, setSelectedToolId] = useState("");
  const [tab, setTab] = useState<DetailTab>("schema");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [toolModal, setToolModal] = useState<{ mode: "create" | "edit"; tool?: McpTool } | null>(null);
  const [archiveOpen, setArchiveOpen] = useState(false);
  const [busy, setBusy] = useState("");
  const [statusDraft, setStatusDraft] = useState("draft");
  const [allowedHosts, setAllowedHosts] = useState<string[]>([]);
  const [hostDraft, setHostDraft] = useState("");
  const [allowPrivate, setAllowPrivate] = useState(false);
  const [discoverOpen, setDiscoverOpen] = useState(false);
  const [discoverPreview, setDiscoverPreview] = useState<McpDiscoveryPreview | null>(null);
  const [discoverChecked, setDiscoverChecked] = useState<Record<string, boolean>>({});
  const [discoverRisk, setDiscoverRisk] = useState<Record<string, string>>({});
  const [testPayload, setTestPayload] = useState("{}");
  const [testResult, setTestResult] = useState<McpTestResult | null>(null);
  const [testError, setTestError] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [bindings, setBindings] = useState<McpToolBindingInfo[] | null>(null);
  const [bindingsError, setBindingsError] = useState(false);
  const toolsSeq = useRef(0);
  const selectedToolIdRef = useRef(selectedToolId);
  const [secretDraft, setSecretDraft] = useState("");
  const [authMode, setAuthMode] = useState("bearer");
  const [authHeader, setAuthHeader] = useState("X-Api-Key");

  async function loadTools(pg: number, size: number) {
    if (!serverId) return;
    const seq = ++toolsSeq.current;
    const r = await api.get<{ tools: McpTool[]; pagination: PaginationMeta }>(
      `/mcp/servers/${serverId}/tools?page=${pg}&per_page=${size}`,
    );
    if (seq !== toolsSeq.current) return;
    const items = r.tools ?? [];
    setTools((prev) => {
      if (!isMobile || pg <= 1) return items;
      const seen = new Set(prev.map((t) => t.id));
      return [...prev, ...items.filter((t) => !seen.has(t.id))];
    });
    setToolsTotal(r.pagination?.total_items ?? items.length);
    setSelectedToolId((prev) => (prev && items.some((t) => t.id === prev) ? prev : items[0]?.id ?? ""));
  }

  async function loadEnabledCount() {
    if (!serverId) return;
    const r = await api.get<{ pagination: PaginationMeta }>(`/mcp/servers/${serverId}/tools?enabled=true&per_page=1`);
    setEnabledTotal(r.pagination?.total_items ?? 0);
  }

  async function load() {
    if (!serverId) return;
    setLoading(true);
    setError("");
    try {
      const srv = await api.get<McpServer>(`/mcp/servers/${serverId}`);
      setServer(srv);
      setStatusDraft(srv.status);
      const egress = (srv.egress_policy ?? {}) as Record<string, unknown>;
      setAllowedHosts(Array.isArray(egress.allowed_hosts) ? (egress.allowed_hosts.filter((x) => typeof x === "string") as string[]) : []);
      setAllowPrivate(egress.allow_local === true);
      if (typeof egress.auth_mode === "string" && egress.auth_mode) setAuthMode(egress.auth_mode);
      if (typeof egress.auth_header === "string" && egress.auth_header) setAuthHeader(egress.auth_header);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat detail server MCP.");
    } finally {
      setLoading(false);
    }
    void Promise.allSettled([loadTools(page, pageSize), loadEnabledCount()]);
    api.get<GatewayOverview>("/gateway/overview")
      .then((g) => setGatewayRow(g.mcp_servers.find((m) => m.id === serverId) ?? null))
      .catch(() => {});
  }

  useEffect(() => {
    setPage(1);
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serverId]);

  useEffect(() => {
    selectedToolIdRef.current = selectedToolId;
  }, [selectedToolId]);

  useEffect(() => {
    void loadTools(page, pageSize).catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize]);

  const selectedTool = useMemo(
    () => tools.find((t) => t.id === selectedToolId) ?? tools[0] ?? null,
    [tools, selectedToolId],
  );
  const enabledCount = enabledTotal;
  const activeBinding = bindings?.find((b) => b.is_active_version) ?? null;
  const bindingLimits = activeBinding?.limits ?? {};
  const pageCount = Math.max(1, Math.ceil(toolsTotal / pageSize));
  const safePage = Math.min(page, pageCount);
  const visibleTools = tools;

  useEffect(() => {
    setTestPayload(payloadSkeleton(selectedTool));
    setTestResult(null);
    setTestError("");
  }, [selectedToolId]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!selectedTool) {
      setBindings(null);
      return;
    }
    let cancelled = false;
    setBindings(null);
    setBindingsError(false);
    api
      .get<{ bindings: McpToolBindingInfo[] }>(`/mcp/tools/${selectedTool.id}/bindings`)
      .then((r) => {
        if (!cancelled) setBindings(r.bindings ?? []);
      })
      .catch(() => {
        if (!cancelled) {
          setBindings([]);
          setBindingsError(true);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedTool?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  async function probeServer() {
    if (!server) return;
    setBusy("probe");
    setNotice("");
    try {
      const r = await api.post<{ server: McpServer; probe: { ok: boolean; latency_ms: number; server_name: string; protocol_version: string; error: string } }>(
        `/mcp/servers/${server.id}/probe`,
      );
      setServer(r.server);
      setStatusDraft(r.server.status);
      setNotice(
        r.probe.ok
          ? `Probe berhasil: ${r.probe.server_name || "server"} (${r.probe.protocol_version || "-"}, ${r.probe.latency_ms} ms).`
          : `Probe gagal: ${r.probe.error || "tidak dapat terhubung"}.`,
      );
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menjalankan probe server.");
    } finally {
      setBusy("");
    }
  }

  async function runDiscover() {
    if (!server) return;
    setDiscoverOpen(true);
    setDiscoverPreview(null);
    setBusy("discover");
    try {
      const preview = await api.post<McpDiscoveryPreview>(`/mcp/servers/${server.id}/discover`);
      if (!preview) throw new Error("Respons discovery kosong dari server.");
      setDiscoverPreview(preview);
      const checked: Record<string, boolean> = {};
      const risks: Record<string, string> = {};
      for (const t of preview.new_tools ?? []) {
        checked[t.tool_name] = true;
        risks[t.tool_name] = t.suggested_risk || "medium";
      }
      for (const t of preview.changed_tools ?? []) {
        checked[t.tool_name] = true;
      }
      setDiscoverChecked(checked);
      setDiscoverRisk(risks);
    } catch (e) {
      setDiscoverPreview(null);
      setNotice(e instanceof Error ? e.message : "Gagal menjalankan discovery server.");
      setDiscoverOpen(false);
    } finally {
      setBusy("");
    }
  }

  async function applyDiscovery() {
    if (!server) return;
    const selections = Object.entries(discoverChecked)
      .filter(([, v]) => v)
      .map(([toolName]) =>
        discoverRisk[toolName]
          ? { tool_name: toolName, risk_level: discoverRisk[toolName] }
          : { tool_name: toolName },
      );
    if (selections.length === 0) return;
    setBusy("apply");
    try {
      const r = await api.post<{ created: number; updated: number; disabled: number }>(`/mcp/servers/${server.id}/discover/apply`, { tools: selections });
      setDiscoverOpen(false);
      setNotice(
        `Discovery diterapkan: ${r.created} tool baru (disabled), ${r.updated} tool diperbarui` +
          `${r.disabled > 0 ? `, ${r.disabled} tool dinonaktifkan karena tidak ada lagi di server` : ""}.`,
      );
      await load();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menerapkan hasil discovery.");
    } finally {
      setBusy("");
    }
  }

  async function runTest(confirm: boolean) {
    if (!server || !selectedTool) return;
    let args: Record<string, unknown>;
    try {
      const parsed = JSON.parse(testPayload || "{}") as unknown;
      if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) throw new Error("Payload harus berupa object JSON.");
      args = parsed as Record<string, unknown>;
    } catch (e) {
      setTestError(e instanceof Error ? e.message : "Payload bukan JSON yang valid.");
      setTestResult(null);
      return;
    }
    if (!confirm && (selectedTool.risk_level === "high" || selectedTool.risk_level === "critical")) {
      setConfirmOpen(true);
      return;
    }
    const runToolId = selectedTool.id;
    const runServerId = server.id;
    setBusy("test");
    setTestError("");
    try {
      const res = await api.post<McpTestResult>(`/mcp/servers/${runServerId}/tools/${runToolId}/test`, {
        arguments: args,
        confirm,
      });
      if (selectedToolIdRef.current !== runToolId) return;
      setTestResult(res);
    } catch (e) {
      if (selectedToolIdRef.current !== runToolId) return;
      if (e instanceof ApiError && e.code === "approval_required") {
        setConfirmOpen(true);
      } else {
        setTestError(e instanceof Error ? e.message : "Test tool gagal dijalankan.");
      }
      setTestResult(null);
    } finally {
      setBusy("");
    }
  }

  async function saveSecret() {
    if (!server) return;
    const egress = (server.egress_policy ?? {}) as Record<string, unknown>;
    const currentMode = typeof egress.auth_mode === "string" && egress.auth_mode ? egress.auth_mode : "bearer";
    const currentHeader = typeof egress.auth_header === "string" && egress.auth_header ? egress.auth_header : "X-Api-Key";
    const authDirty =
      authMode !== currentMode || (authMode === "custom_header" && authHeader.trim() !== currentHeader);
    if (!secretDraft.trim() && !authDirty) {
      setNotice("Secret baru wajib diisi, atau ubah mode/header auth untuk menyimpannya tanpa secret baru.");
      return;
    }
    setBusy("secret");
    setNotice("");
    try {
      const updated = await api.put<McpServer>(`/mcp/servers/${server.id}/secret`, {
        secret: secretDraft,
        auth_mode: authMode,
        auth_header: authMode === "custom_header" ? authHeader.trim() || "X-Api-Key" : undefined,
      });
      setServer(updated);
      setSecretDraft("");
      setNotice("Secret server disimpan terenkripsi di vault.");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menyimpan secret server.");
    } finally {
      setBusy("");
    }
  }

  async function toggleTool(tool: McpTool) {
    setBusy(tool.id);
    setNotice("");
    try {
      await api.patch(`/mcp/tools/${tool.id}`, { enabled: !tool.enabled });
      setTools((prev) => prev.map((t) => (t.id === tool.id ? { ...t, enabled: !tool.enabled } : t)));
      void loadEnabledCount().catch(() => undefined);
      setNotice(tool.enabled ? `Tool ${tool.tool_name} dinonaktifkan.` : `Tool ${tool.tool_name} diaktifkan.`);
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengubah status tool.");
    } finally {
      setBusy("");
    }
  }

  async function saveStatus() {
    if (!server) return;
    setBusy("status");
    setNotice("");
    try {
      await api.patch(`/mcp/servers/${server.id}`, { status: statusDraft });
      setServer({ ...server, status: statusDraft });
      setNotice("Status server diperbarui.");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menyimpan status server.");
    } finally {
      setBusy("");
    }
  }

  async function saveEgress() {
    if (!server) return;
    setBusy("egress");
    setNotice("");
    try {
      const egress: Record<string, unknown> = { allowed_hosts: allowedHosts };
      if (allowPrivate) egress.allow_local = true;
      // Preserve vault auth settings: egress_policy is replaced as a
      // whole, so dropping these keys would silently unauthenticated
      // this server.
      const current = (server.egress_policy ?? {}) as Record<string, unknown>;
      if (typeof current.auth_mode === "string" && current.auth_mode) egress.auth_mode = current.auth_mode;
      if (typeof current.auth_header === "string" && current.auth_header) egress.auth_header = current.auth_header;
      await api.patch(`/mcp/servers/${server.id}`, { egress_policy: egress });
      setNotice("Egress policy diperbarui.");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal menyimpan egress policy.");
    } finally {
      setBusy("");
    }
  }

  async function archiveServer() {
    if (!server) return;
    setBusy("archive");
    try {
      await api.del(`/mcp/servers/${server.id}`);
      navigate("/mcp");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengarsipkan server.");
      setBusy("");
    }
  }

  function addHost() {
    const v = hostDraft.trim().toLowerCase();
    if (!v) return;
    if (!allowedHosts.includes(v)) setAllowedHosts((prev) => [...prev, v]);
    setHostDraft("");
  }

  if (loading) {
    return (
      <div>
        <BackLink />
        <Card className="flex items-center gap-3 py-12 text-sm text-text-muted">
          <Loader2 className="h-4 w-4 animate-spin" /> Memuat detail server MCP…
        </Card>
      </div>
    );
  }

  if (error || !server) {
    return (
      <div>
        <BackLink />
        <Card className="flex flex-wrap items-center justify-between gap-3 border-danger/40">
          <p className="text-sm text-danger">{error || "Server MCP tidak ditemukan."}</p>
          <Button variant="secondary" onClick={() => void load()}>Coba Lagi</Button>
        </Card>
      </div>
    );
  }

  const badge = statusMeta(server.status);
  const timeoutSec = Math.round((server.timeout_ms || 0) / 1000);

  return (
    <div>
      <BackLink />
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="hidden text-[11px] font-semibold uppercase tracking-wide text-text-muted md:block">MCP Tools &gt; {server.name}</p>
          <div className="mt-1 flex flex-wrap items-center gap-2.5">
            <h1 className="break-all font-mono text-[20px] font-bold tracking-[-0.3px] text-text md:text-[24px]">{server.name}</h1>
            <span className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[11px] font-semibold ${badge.cls}`}>
              <span className={`h-1.5 w-1.5 rounded-full ${badge.dot}`} />
              {badge.label} · {TRANSPORT_LABEL[server.transport] ?? server.transport}
            </span>
          </div>
          <p className="mt-1 break-all font-mono text-[13px] text-text-muted">{server.endpoint ?? "Tanpa endpoint"}</p>
        </div>
        <div className="grid w-full grid-cols-2 gap-2 sm:flex sm:w-auto sm:flex-wrap">
          <Button variant="secondary" loading={busy === "probe"} onClick={() => void probeServer()}>
            <Activity className="h-4 w-4" /> Test Probe
          </Button>
          <Button loading={busy === "discover"} onClick={() => void runDiscover()}>
            <Search className="h-4 w-4" /> Discover Tools
          </Button>
        </div>
      </div>

      {server.last_probe_error ? (
        <div className="mt-4 flex gap-3 rounded-md border border-danger/30 bg-danger/5 px-4 py-3" role="status">
          <Info className="mt-0.5 h-4 w-4 shrink-0 text-danger" />
          <p className="break-words text-[13px] leading-relaxed text-text">
            Probe terakhir gagal{server.last_probe_at ? ` (${fmtDateTime(server.last_probe_at)})` : ""}: {server.last_probe_error}
          </p>
        </div>
      ) : server.last_probe_at ? (
        <p className="mt-3 text-[12px] text-text-muted">Probe terakhir berhasil {fmtDateTime(server.last_probe_at)}.</p>
      ) : (
        <div className="mt-4 flex gap-3 rounded-md border border-warning/30 bg-warning/5 px-4 py-3" role="status">
          <Info className="mt-0.5 h-4 w-4 shrink-0 text-warning" />
          <p className="text-[13px] leading-relaxed text-text">
            Server ini belum pernah di-probe. Jalankan Test Probe untuk memverifikasi koneksi, lalu Discover Tools
            untuk mengimpor katalog. Tool baru selalu masuk disabled sampai diaktifkan setelah diperiksa.
          </p>
        </div>
      )}

      {notice && (
        <div className="mt-3 rounded-md border border-brand-100 bg-brand-50 px-4 py-3 text-sm text-brand-800" role="status">
          {notice}
        </div>
      )}

      <section aria-label="Ringkasan server" className="mt-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label="Tools Aktif" value={`${enabledCount} / ${toolsTotal}`} accent />
        <StatCard label="Calls (24j)" value={gatewayRow ? String(gatewayRow.invocations_24h) : "—"} />
        <StatCard
          label="Timeout / Latency"
          value={`${timeoutSec > 0 ? `${timeoutSec}s` : "—"} · ${gatewayRow?.avg_latency_ms != null ? `${Math.round(gatewayRow.avg_latency_ms)} ms` : "—"}`}
        />
        <StatCard label="Disabled" value={String(toolsTotal - enabledCount)} />
      </section>

      <div className="mt-4 grid min-w-0 items-start gap-4 xl:grid-cols-[380px_minmax(0,1fr)]">
        <Card className="p-0">
          <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-3">
            <h2 className="text-[15px] font-bold text-text">Katalog (server :: tool)</h2>
            <button
              type="button"
              onClick={() => setToolModal({ mode: "create" })}
              className="inline-flex min-h-[44px] shrink-0 cursor-pointer items-center gap-1 rounded-md bg-brand-50 px-3 text-[12px] font-semibold text-brand-800 transition-colors hover:bg-brand-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2.5 md:py-1.5"
            >
              <Plus className="h-3.5 w-3.5" /> Tool Manual
            </button>
          </div>
          <p className="px-4 pt-2.5 text-[12px] text-text-muted">Default enabled=false. Tool baru harus diaktifkan manual setelah diperiksa.</p>
          {tools.length === 0 ? (
            <div className="px-4 py-8 text-center">
              <p className="text-sm font-semibold text-text">Belum ada tool di server ini</p>
              <p className="mt-1 text-[13px] text-text-muted">Impor katalog langsung dari server lewat discovery, atau daftarkan tool secara manual.</p>
              <div className="mt-3 flex flex-wrap justify-center gap-2">
                <Button loading={busy === "discover"} onClick={() => void runDiscover()}>
                  <Search className="h-4 w-4" /> Temukan Tools
                </Button>
                <Button variant="secondary" onClick={() => setToolModal({ mode: "create" })}>
                  <Plus className="h-4 w-4" /> Tambah Tool Manual
                </Button>
              </div>
            </div>
          ) : (
            <>
              <ul className="divide-y divide-border/60 px-2 py-2">
                {visibleTools.map((t) => {
                  const selected = selectedTool?.id === t.id;
                  return (
                    <li key={t.id}>
                      <div
                        className={`flex w-full items-center gap-2 rounded-md px-2.5 py-2.5 transition-colors ${selected ? "bg-brand-50" : "hover:bg-surface-low"}`}
                      >
                        <button
                          type="button"
                          onClick={() => setSelectedToolId(t.id)}
                          aria-pressed={selected}
                          className="flex min-h-[44px] min-w-0 flex-1 cursor-pointer flex-col justify-center text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0"
                        >
                          <span className="block truncate font-mono text-[12px] font-semibold text-text">
                            {server.name} :: {t.tool_name}
                          </span>
                          <span className="block truncate text-[12px] text-text-muted">{t.description || "Tanpa deskripsi"}</span>
                        </button>
                        <span className={`shrink-0 rounded-full px-2 py-0.5 text-[12px] font-bold uppercase md:text-[10px] ${riskCls(t.risk_level)}`}>
                          {t.risk_level}
                        </span>
                        <button
                          type="button"
                          aria-label={`${t.enabled ? "Nonaktifkan" : "Aktifkan"} tool ${t.tool_name}`}
                          aria-pressed={t.enabled}
                          disabled={busy === t.id}
                          onClick={() => void toggleTool(t)}
                          className="flex h-11 w-12 shrink-0 cursor-pointer items-center justify-center rounded-full focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50 md:h-6 md:w-11"
                        >
                          <span className={`relative h-6 w-11 rounded-full transition-colors ${t.enabled ? "bg-brand-700" : "bg-border"}`}>
                            <span className={`absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all ${t.enabled ? "left-[22px]" : "left-0.5"}`} />
                          </span>
                        </button>
                        <button
                          type="button"
                          aria-label={`Ubah tool ${t.tool_name}`}
                          onClick={() => setToolModal({ mode: "edit", tool: t })}
                          className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-8 md:w-8"
                        >
                          <Pencil className="h-4 w-4" />
                        </button>
                      </div>
                    </li>
                  );
                })}
              </ul>
              {isMobile ? (
                <div className="border-t border-border px-4 py-3">
                  <LoadMore shown={visibleTools.length} total={toolsTotal} noun="tool" onLoadMore={() => setPage((pg) => pg + 1)} />
                </div>
              ) : (
              <div className="border-t border-border px-4 py-3">
                <Pagination
                  page={safePage}
                  pageCount={pageCount}
                  total={toolsTotal}
                  noun="tool"
                  pageSize={pageSize}
                  pageSizeOptions={[10, 25, 50]}
                  onPage={setPage}
                  onPageSize={(n) => {
                    setPageSize(n);
                    setPage(1);
                  }}
                />
              </div>
              )}
            </>
          )}
        </Card>

        <Card className="p-0">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3.5 md:px-5">
            <h2 className="break-all font-mono text-[15px] font-bold text-text">
              {selectedTool ? `${server.name} :: ${selectedTool.tool_name}` : server.name}
            </h2>
            {selectedTool && <span className="text-[12px] font-medium text-text-muted">{floorText(selectedTool.risk_level)}</span>}
          </div>
          <div className="no-scrollbar flex gap-1 overflow-x-auto border-b border-border px-3 py-2" role="tablist" aria-label="Panel detail tool">
            <TabButton active={tab === "schema"} onClick={() => setTab("schema")}>Schema &amp; Policy</TabButton>
            <TabButton active={tab === "test"} onClick={() => setTab("test")}>Test Tool (Live)</TabButton>
            <TabButton active={tab === "vault"} onClick={() => setTab("vault")}>Connection &amp; Secret Vault</TabButton>
          </div>
          {!selectedTool && tab !== "vault" ? (
            <p className="px-5 py-10 text-center text-sm text-text-muted">Pilih tool dari katalog untuk melihat schema dan policy-nya.</p>
          ) : (
            <>

              {selectedTool && tab === "schema" && (
                <div className="space-y-5 px-4 py-4 md:px-5" role="tabpanel" aria-label="Schema dan policy">
                  <SchemaBlock title="Input Schema" value={selectedTool.input_schema} />
                  <SchemaBlock title="Output Schema" value={selectedTool.output_schema} />
                  <p className="text-[12px] text-text-muted">
                    Gateway memvalidasi argumen terhadap input schema ini sebelum eksekusi dan approval (required, tipe, batas panjang dan angka, pattern, enum, items, additionalProperties), dan memvalidasi output terhadap output schema. Input tidak valid ditolak sebagai denied (schema_invalid), bukan pelanggaran policy.
                  </p>

                  <div>
                    <h3 className="text-[14px] font-bold text-text">Approval Mode (Risk Floor)</h3>
                    <div className="mt-2 space-y-1.5">
                      <FloorRow
                        active={selectedTool.risk_level === "critical"}
                        locked={selectedTool.risk_level === "critical"}
                        text="Always Approve (Wajib untuk Critical)"
                      />
                      <FloorRow
                        active={selectedTool.risk_level === "high"}
                        locked={selectedTool.risk_level === "high"}
                        text="Auto memaksa approval untuk High dan Critical"
                      />
                      <FloorRow
                        active={selectedTool.risk_level === "critical"}
                        locked={selectedTool.risk_level === "critical"}
                        disabledText
                        text="Never (Dilarang untuk Critical)"
                      />
                    </div>
                    <p className="mt-2 text-[12px] text-text-muted">Mode approval efektif diatur per binding versi agent. Lantai risiko di atas tidak dapat diturunkan untuk tool Critical.</p>
                  </div>

                  <div className="grid gap-4 xl:grid-cols-2">
                    <div className="rounded-md border border-border bg-surface-low p-4">
                      <h3 className="text-[14px] font-bold text-text">Terikat ke Agent (Versi)</h3>
                      {bindings === null ? (
                        <p className="mt-1.5 flex items-center gap-2 text-[13px] text-text-muted">
                          <Loader2 className="h-3.5 w-3.5 animate-spin" /> Memuat binding…
                        </p>
                      ) : bindingsError ? (
                        <p className="mt-1.5 text-[13px] leading-relaxed text-danger" role="alert">
                          Gagal memuat binding tool ini. Ini berbeda dari tool yang belum terikat — coba muat ulang halaman.
                        </p>
                      ) : bindings.length === 0 ? (
                        <p className="mt-1.5 text-[13px] leading-relaxed text-text-muted">
                          Tool ini belum diikat ke versi agent mana pun. Binding dikelola per versi agent yang immutable: ikat dari halaman Agent saat versi masih draft, lalu publish versinya.
                        </p>
                      ) : (
                        <ul className="mt-2 space-y-1.5">
                          {bindings.map((b) => (
                            <li key={b.agent_version_id} className="flex flex-wrap items-center gap-1.5 rounded-md border border-border bg-surface px-2.5 py-1.5 text-[12px]">
                              <span className="font-semibold text-text">{b.agent_name}</span>
                              <span className="text-text-muted">v{b.version_no}</span>
                              {b.is_active_version && (
                                <span className="rounded-full bg-brand-100 px-1.5 py-0.5 text-[10px] font-bold uppercase text-brand-800">Aktif</span>
                              )}
                              <span className={b.enabled ? "text-brand-800" : "text-text-muted"}>{b.enabled ? "enabled" : "disabled"}</span>
                              <span className="text-text-muted">· {b.approval_mode}</span>
                            </li>
                          ))}
                        </ul>
                      )}
                      <Button variant="secondary" className="mt-3" onClick={() => navigate("/agents")}>
                        Kelola Binding di Detail Agent
                      </Button>
                    </div>
                    <div className="rounded-md border border-border bg-surface-low p-4">
                      <h3 className="text-[14px] font-bold text-text">Limits Eksekusi</h3>
                      <dl className="mt-2 space-y-1.5 text-[13px]">
                        {activeBinding && Object.keys(bindingLimits).length > 0 ? (
                          Object.entries(bindingLimits).map(([k, v]) => (
                            <div key={k} className="flex items-center justify-between">
                              <dt className="font-mono text-text-muted">{k}</dt>
                              <dd className="font-semibold tabular-nums text-text">{String(v)}</dd>
                            </div>
                          ))
                        ) : (
                          <>
                            <div className="flex items-center justify-between"><dt className="text-text-muted">Maks panggilan per run</dt><dd className="font-semibold tabular-nums text-text">10 (default gateway)</dd></div>
                            <div className="flex items-center justify-between"><dt className="text-text-muted">Maks output</dt><dd className="font-semibold tabular-nums text-text">64 KiB (default gateway)</dd></div>
                          </>
                        )}
                        <div className="flex items-center justify-between"><dt className="text-text-muted">Timeout deadline</dt><dd className="font-semibold tabular-nums text-text">{timeoutSec > 0 ? `${timeoutSec} detik` : "—"}</dd></div>
                      </dl>
                      <p className="mt-2 text-[12px] text-text-muted">
                        Batas per binding diatur di versi agent{activeBinding ? " (limits binding aktif ditampilkan)" : ""}. Perubahan hanya lewat versi draft baru.
                      </p>
                    </div>
                  </div>

                  <div className="rounded-md border border-border bg-surface-low p-4">
                    <h3 className="text-[14px] font-bold text-text">Scope Agent &amp; Room</h3>
                    <p className="mt-1.5 text-[13px] leading-relaxed text-text-muted">
                      Tool hanya dapat dipanggil dari run agent yang versinya mengikat tool ini dalam workspace yang sama.
                      Scope per room belum tersedia di API, jadi batas room mengikuti keanggotaan agent di room.
                    </p>
                  </div>
                </div>
              )}

              {selectedTool && tab === "test" && (
                <div className="space-y-4 px-4 py-4 md:px-5" role="tabpanel" aria-label="Test tool">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="rounded-full bg-brand-100 px-2.5 py-1 text-[11px] font-semibold text-brand-800">Live tools/call</span>
                    <span className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase ${riskCls(selectedTool.risk_level)}`}>
                      Risiko {selectedTool.risk_level}
                    </span>
                  </div>
                  <div className="flex gap-3 rounded-md border border-warning/30 bg-warning/5 px-4 py-3">
                    <Info className="mt-0.5 h-4 w-4 shrink-0 text-warning" />
                    <p className="text-[13px] leading-relaxed text-text">
                      Test menjalankan tools/call asli ke server MCP ini. Argumen divalidasi terhadap input schema
                      terlebih dahulu; output ditandai Untrusted dan diredaksi sebelum disimpan. Setiap test tercatat
                      di invocation logs sebagai test manual tanpa agent. Tool berisiko High atau Critical meminta
                      konfirmasi eksplisit sebelum dijalankan.
                    </p>
                  </div>
                  <div>
                    <label htmlFor="mcp-test-payload" className="mb-1.5 block text-[13px] font-semibold text-text">Payload Uji (JSON)</label>
                    <textarea
                      id="mcp-test-payload"
                      value={testPayload}
                      onChange={(e) => setTestPayload(e.target.value)}
                      rows={5}
                      spellCheck={false}
                      className="w-full rounded-md border border-border bg-surface px-3 py-2.5 font-mono text-[12px] leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                    />
                    <p className="mt-1.5 text-[12px] text-text-muted">Berangkat dari required fields pada input schema untuk tool terpilih. Ubah nilai sesuai kebutuhan uji.</p>
                  </div>
                  {testError && (
                    <p className="text-sm text-danger" role="alert">{testError}</p>
                  )}
                  <Button loading={busy === "test"} onClick={() => void runTest(false)}>
                    <Play className="h-4 w-4" /> Run Test tools/call
                  </Button>
                  {testResult && (
                    <div className="rounded-md border border-border bg-surface-low p-4">
                      <div className="flex flex-wrap items-center gap-2">
                        <span
                          className={`inline-flex rounded-full px-2.5 py-1 text-[11px] font-semibold ${
                            testResult.status === "succeeded"
                              ? "bg-brand-100 text-brand-800"
                              : "bg-danger/10 text-danger"
                          }`}
                        >
                          {testResult.status}
                        </span>
                        <span className="text-[12px] tabular-nums text-text-muted">{testResult.duration_ms} ms</span>
                        <span className="font-mono text-[11px] text-text-muted">invocation {testResult.invocation_id.slice(0, 8)}</span>
                      </div>
                      {testResult.error_code && (
                        <p className="mt-2 text-[13px] text-danger">
                          {testResult.error_code}
                          {testResult.error_message ? ` · ${testResult.error_message}` : ""}
                        </p>
                      )}
                      {testResult.field_errors && testResult.field_errors.length > 0 && (
                        <ul className="mt-2 space-y-1" role="alert">
                          {testResult.field_errors.map((fe, i) => (
                            <li key={i} className="text-[13px] text-danger">
                              <span className="font-mono font-semibold">{fe.field}</span>: {fe.message}
                            </li>
                          ))}
                        </ul>
                      )}
                      {testResult.output && Object.keys(testResult.output).length > 0 && (
                        <div className="mt-3">
                          <p className="mb-1.5 text-[12px] font-semibold text-text-muted">Output (Untrusted · Redacted)</p>
                          <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-surface p-3 font-mono text-[12px] leading-relaxed text-text">
                            {JSON.stringify(testResult.output, null, 2)}
                          </pre>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}

              {tab === "vault" && (
                <div className="space-y-5 px-4 py-4 md:px-5" role="tabpanel" aria-label="Connection dan secret vault">
                  <div className="grid gap-4 sm:grid-cols-2">
                    <div>
                      <p className="mb-1.5 text-[13px] font-semibold text-text">Endpoint URL</p>
                      <p className="break-all rounded-md border border-border bg-surface-low px-3 py-2.5 font-mono text-[12px] text-text">{server.endpoint ?? "Tanpa endpoint"}</p>
                    </div>
                    <div>
                      <p className="mb-1.5 text-[13px] font-semibold text-text">Timeout Deadline (detik)</p>
                      <p className="rounded-md border border-border bg-surface-low px-3 py-2.5 text-sm tabular-nums text-text">{timeoutSec > 0 ? timeoutSec : "—"}</p>
                    </div>
                  </div>

                  <div className="rounded-md border border-border bg-surface-low p-4">
                    <p className="flex items-center gap-1.5 text-[13px] font-semibold text-text">
                      <Lock className="h-4 w-4 text-text-muted" /> Secret Vault
                    </p>
                    <p className="mt-1 text-[13px] leading-relaxed text-text-muted">
                      {server.has_secret
                        ? "Secret tersimpan terenkripsi di vault dan dikirim ke server ini sebagai header auth sesuai mode auth di bawah. Nilai tidak pernah ditampilkan kembali."
                        : "Server ini belum memakai secret. Probe, discovery, dan eksekusi berjalan tanpa header auth sampai secret disimpan."}
                    </p>
                    <dl className="mt-2 space-y-1 text-[12px] text-text-muted">
                      <div className="flex gap-2">
                        <dt className="font-semibold">Terakhir probe</dt>
                        <dd>{server.last_probe_at ? fmtDateTime(server.last_probe_at) : "Belum pernah"}</dd>
                      </div>
                      {server.last_probe_error && (
                        <div className="flex gap-2">
                          <dt className="font-semibold text-danger">Error probe</dt>
                          <dd className="break-words text-danger">{server.last_probe_error}</dd>
                        </div>
                      )}
                    </dl>
                    <div className="mt-3 grid gap-3 sm:grid-cols-2">
                      <Input
                        id="mcp-vault-secret"
                        label={server.has_secret ? "Secret Baru (rotasi)" : "Secret / API Key"}
                        type="password"
                        autoComplete="new-password"
                        value={secretDraft}
                        onChange={setSecretDraft}
                        placeholder="Nilai baru; kosong = tidak diubah"
                      />
                      <div>
                        <label htmlFor="mcp-vault-auth-mode" className="mb-0.5 block text-[13px] font-semibold text-text">Mode Auth</label>
                        <select
                          id="mcp-vault-auth-mode"
                          value={authMode}
                          onChange={(e) => setAuthMode(e.target.value)}
                          className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                        >
                          <option value="bearer">Bearer Token</option>
                          <option value="custom_header">Header Kustom</option>
                          <option value="none">Tanpa Header (secret tetap disimpan)</option>
                        </select>
                      </div>
                      {authMode === "custom_header" && (
                        <Input id="mcp-vault-auth-header" label="Nama Header" value={authHeader} onChange={setAuthHeader} placeholder="X-Api-Key" />
                      )}
                    </div>
                    <div className="mt-3">
                      <Button loading={busy === "secret"} onClick={() => void saveSecret()}>
                        <Lock className="h-4 w-4" /> Simpan Secret di Vault
                      </Button>
                    </div>
                  </div>

                  <div>
                    <label htmlFor="mcp-status" className="mb-1.5 block text-[13px] font-semibold text-text">Status Server</label>
                    <div className="flex flex-wrap gap-2">
                      <select
                        id="mcp-status"
                        value={statusDraft}
                        onChange={(e) => setStatusDraft(e.target.value)}
                        className="h-11 cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                      >
                        {STATUS_OPTIONS.map((o) => (
                          <option key={o.value} value={o.value}>{o.label}</option>
                        ))}
                        {statusDraft !== "draft" && statusDraft !== "disabled" && (
                          <option value={statusDraft} disabled>
                            {statusMeta(statusDraft).label} (dari probe)
                          </option>
                        )}
                      </select>
                      <Button loading={busy === "status"} onClick={() => void saveStatus()}>Simpan Status</Button>
                    </div>
                    <p className="mt-1.5 text-[12px] text-text-muted">Hanya Draft dan Nonaktif yang bisa disimpan manual. Terhubung dan Error mengikuti hasil probe terakhir.</p>
                  </div>

                  <div>
                    <p className="text-[13px] font-semibold text-text">Egress Policy</p>
                    <p className="mt-1 text-[12px] text-text-muted">Allowed Hosts</p>
                    <div className="mt-2 flex flex-wrap items-center gap-2">
                      {allowedHosts.map((host) => (
                        <span key={host} className="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface-low py-1 pl-3 pr-1.5 font-mono text-[12px] text-text">
                          {host}
                          <button
                            type="button"
                            aria-label={`Hapus host ${host}`}
                            onClick={() => setAllowedHosts((prev) => prev.filter((h) => h !== host))}
                            className="relative flex h-5 w-5 cursor-pointer items-center justify-center rounded-full text-text-muted after:absolute after:-inset-3 after:content-[''] hover:bg-surface-muted hover:text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                          >
                            <X className="h-3 w-3" />
                          </button>
                        </span>
                      ))}
                    </div>
                    <div className="mt-2 flex gap-2">
                      <input
                        aria-label="Host baru"
                        value={hostDraft}
                        onChange={(e) => setHostDraft(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            e.preventDefault();
                            addHost();
                          }
                        }}
                        placeholder="Tambah host (mis. api.threads.net)"
                        className="h-11 min-w-0 flex-1 rounded-md border border-border bg-surface px-3 font-mono text-[13px] text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20 md:h-10"
                      />
                      <button
                        type="button"
                        onClick={addHost}
                        aria-label="Tambah host"
                        className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface text-text-muted transition-colors hover:border-brand-700/50 hover:text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-10 md:w-10"
                      >
                        <Plus className="h-4 w-4" />
                      </button>
                    </div>
                    <div className="mt-3">
                      <Checkbox id="mcp-allow-private" checked={allowPrivate} onChange={setAllowPrivate}>
                        Izinkan target privat (localhost / IP privat)
                      </Checkbox>
                      <p className="mt-1 pl-[26px] text-[12px] text-text-muted">Nonaktif demi keamanan. Mengaktifkan ini membuat gateway mengizinkan target privat pada argumen tool untuk server ini.</p>
                    </div>
                    <div className="mt-3">
                      <Button variant="secondary" loading={busy === "egress"} onClick={() => void saveEgress()}>Simpan Egress Policy</Button>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 border-t border-border pt-4">
                    {server.status === "disabled" ? (
                      <Button
                        variant="secondary"
                        loading={busy === "lifecycle"}
                        onClick={async () => {
                          setBusy("lifecycle");
                          try {
                            await api.patch(`/mcp/servers/${server.id}`, { status: "draft" });
                            setServer({ ...server, status: "draft" });
                            setStatusDraft("draft");
                            setNotice(`Server ${server.name} diaktifkan kembali sebagai draft.`);
                          } catch (e) {
                            setNotice(e instanceof Error ? e.message : "Gagal mengaktifkan server.");
                          } finally {
                            setBusy("");
                          }
                        }}
                      >
                        Aktifkan Server
                      </Button>
                    ) : (
                      <Button
                        variant="secondary"
                        loading={busy === "lifecycle"}
                        onClick={async () => {
                          setBusy("lifecycle");
                          try {
                            await api.patch(`/mcp/servers/${server.id}`, { status: "disabled" });
                            setServer({ ...server, status: "disabled" });
                            setStatusDraft("disabled");
                            setNotice(`Server ${server.name} dinonaktifkan.`);
                          } catch (e) {
                            setNotice(e instanceof Error ? e.message : "Gagal menonaktifkan server.");
                          } finally {
                            setBusy("");
                          }
                        }}
                      >
                        Nonaktifkan Server
                      </Button>
                    )}
                    <button
                      type="button"
                      onClick={() => setArchiveOpen(true)}
                      className="inline-flex h-[46px] cursor-pointer items-center justify-center rounded-md border border-danger px-4 text-[15px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                    >
                      Arsipkan Server
                    </button>
                  </div>
                </div>
              )}
            </>
          )}
        </Card>
      </div>

      <Modal open={discoverOpen} title="Temukan Tools di Server" onClose={() => setDiscoverOpen(false)}>
        {busy === "discover" || !discoverPreview ? (
          <p className="flex items-center gap-2 py-6 text-sm text-text-muted">
            <Loader2 className="h-4 w-4 animate-spin" /> Memanggil tools/list ke server…
          </p>
        ) : (
          <div className="space-y-5">
            {(discoverPreview.new_tools ?? []).length > 0 && (
              <div>
                <h3 className="text-[13px] font-bold text-text">Tool Baru {(discoverPreview.new_tools ?? []).length}</h3>
                <p className="mt-0.5 text-[12px] text-text-muted">Diterapkan sebagai disabled dengan risiko terpilih. Aktifkan manual setelah diperiksa.</p>
                <ul className="mt-2 space-y-1.5">
                  {(discoverPreview.new_tools ?? []).map((t) => (
                    <li key={t.tool_name} className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-low px-3 py-2">
                      <Checkbox
                        id={`disc-new-${t.tool_name}`}
                        checked={discoverChecked[t.tool_name] ?? false}
                        onChange={(v) => setDiscoverChecked((prev) => ({ ...prev, [t.tool_name]: v }))}
                      >
                        <span className="font-mono text-[12px] font-semibold text-text">{t.tool_name}</span>
                      </Checkbox>
                      <span className="min-w-0 flex-1 truncate text-[12px] text-text-muted">{t.description || "Tanpa deskripsi"}</span>
                      <select
                        aria-label={`Risiko untuk ${t.tool_name}`}
                        value={discoverRisk[t.tool_name] ?? t.suggested_risk ?? "medium"}
                        onChange={(e) => setDiscoverRisk((prev) => ({ ...prev, [t.tool_name]: e.target.value }))}
                        className="h-9 cursor-pointer rounded-md border border-border bg-surface px-2 text-[12px] capitalize text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                      >
                        <option value="low">Low</option>
                        <option value="medium">Medium</option>
                        <option value="high">High</option>
                        <option value="critical">Critical</option>
                      </select>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {(discoverPreview.changed_tools ?? []).length > 0 && (
              <div>
                <h3 className="text-[13px] font-bold text-text">Berubah di Server {(discoverPreview.changed_tools ?? []).length}</h3>
                <p className="mt-0.5 text-[12px] text-text-muted">Deskripsi dan schema diperbarui dari server. Status enabled dan risk yang sudah disimpan tidak berubah.</p>
                <ul className="mt-2 space-y-1.5">
                  {(discoverPreview.changed_tools ?? []).map((t) => (
                    <li key={t.tool_name} className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-low px-3 py-2">
                      <Checkbox
                        id={`disc-changed-${t.tool_name}`}
                        checked={discoverChecked[t.tool_name] ?? false}
                        onChange={(v) => setDiscoverChecked((prev) => ({ ...prev, [t.tool_name]: v }))}
                      >
                        <span className="font-mono text-[12px] font-semibold text-text">{t.tool_name}</span>
                      </Checkbox>
                      {(t.fields ?? []).map((f) => (
                        <span key={f} className="rounded-full bg-surface-muted px-2 py-0.5 font-mono text-[11px] text-text-muted">{f}</span>
                      ))}
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {(discoverPreview.removed_tools ?? []).length > 0 && (
              <div className="rounded-md border border-warning/30 bg-warning/5 px-3 py-2.5">
                <h3 className="text-[13px] font-bold text-text">Tidak Ada Lagi di Server {(discoverPreview.removed_tools ?? []).length}</h3>
                <p className="mt-0.5 text-[12px] text-text-muted">
                  Tool berikut tidak muncul lagi di tools/list. Discovery tidak pernah menghapus tool, tetapi apply akan menonaktifkannya agar tidak bisa dieksekusi lewat binding lama. Centang untuk menonaktifkannya lewat apply tanpa perubahan lain.
                </p>
                <ul className="mt-2 space-y-1.5">
                  {(discoverPreview.removed_tools ?? []).map((name) => (
                    <li key={name} className="flex items-center gap-2 rounded-md border border-border bg-surface px-3 py-2">
                      <Checkbox
                        id={`disc-removed-${name}`}
                        checked={discoverChecked[name] ?? false}
                        onChange={(v) => setDiscoverChecked((prev) => ({ ...prev, [name]: v }))}
                      >
                        <span className="font-mono text-[12px] font-semibold text-text">{name}</span>
                      </Checkbox>
                      <span className="text-[12px] text-text-muted">akan dinonaktifkan</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {(discoverPreview.new_tools ?? []).length === 0 &&
              (discoverPreview.changed_tools ?? []).length === 0 &&
              (discoverPreview.removed_tools ?? []).length === 0 && (
                <p className="py-4 text-center text-sm text-text-muted">Katalog di server sama persis dengan yang tersimpan. Tidak ada yang berubah.</p>
              )}

            <div className="flex justify-end gap-2 border-t border-border pt-4">
              <Button variant="secondary" onClick={() => setDiscoverOpen(false)}>Batal</Button>
              <Button
                loading={busy === "apply"}
                disabled={Object.values(discoverChecked).filter(Boolean).length === 0}
                onClick={() => void applyDiscovery()}
              >
                Terapkan Pilihan
              </Button>
            </div>
          </div>
        )}
      </Modal>

      <Modal open={confirmOpen} title="Konfirmasi Test Tool Berisiko Tinggi" onClose={() => setConfirmOpen(false)}>
        <p className="text-sm leading-relaxed text-text-muted">
          Tool <span className="font-mono font-semibold text-text">{selectedTool?.tool_name}</span> berisiko{" "}
          <span className="font-semibold text-text">{selectedTool?.risk_level}</span>. Test ini menjalankan tools/call asli ke server dan tercatat di invocation logs.
          Lanjutkan?
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOpen(false)}>Batal</Button>
          <Button
            loading={busy === "test"}
            onClick={async () => {
              setConfirmOpen(false);
              await runTest(true);
            }}
          >
            Ya, Jalankan Test
          </Button>
        </div>
      </Modal>

      <ToolModal
        serverId={server.id}
        state={toolModal}
        onClose={() => setToolModal(null)}
        onSaved={async (tool) => {
          setToolModal(null);
          setNotice(`Tool ${tool.tool_name} disimpan dalam keadaan ${tool.enabled ? "aktif" : "disabled"}.`);
          await load();
          setSelectedToolId(tool.id);
        }}
      />

      <Modal open={archiveOpen} title={`Arsipkan ${server.name}?`} onClose={() => setArchiveOpen(false)}>
        <p className="text-sm text-text-muted">
          Server dan tool-nya tidak dapat dipanggil lagi. Invocation logs tetap tersimpan untuk audit.
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setArchiveOpen(false)}>Batal</Button>
          <button
            type="button"
            disabled={busy === "archive"}
            onClick={() => void archiveServer()}
            className="inline-flex h-[46px] cursor-pointer items-center justify-center gap-2 rounded-md border border-danger px-4 text-[15px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {busy === "archive" && <Loader2 className="h-4 w-4 animate-spin" />}
            Ya, Arsipkan
          </button>
        </div>
      </Modal>
    </div>
  );
}

function BackLink() {
  const navigate = useNavigate();
  return (
    <button
      type="button"
      onClick={() => navigate("/mcp")}
      className="mb-1 inline-flex min-h-[44px] cursor-pointer items-center gap-1.5 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:mb-3 md:min-h-0"
    >
      <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen MCP
    </button>
  );
}

function StatCard({ label, value, accent }: { label: string; value: string; accent?: boolean }) {
  return (
    <Card className="p-4">
      <p className="text-[12px] font-medium text-text-muted">{label}</p>
      <p className={`mt-1 truncate text-[22px] font-bold tabular-nums leading-none ${accent ? "text-brand-700" : "text-text"}`} title={value}>{value}</p>
    </Card>
  );
}

function TabButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={`flex min-h-[44px] shrink-0 cursor-pointer items-center whitespace-nowrap rounded-md px-3 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-2 ${
        active ? "bg-brand-100 text-brand-800" : "text-text-muted hover:text-text"
      }`}
    >
      {children}
    </button>
  );
}

function SchemaBlock({ title, value }: { title: string; value?: Record<string, unknown> }) {
  const text = prettySchema(value);
  const [copied, setCopied] = useState(false);
  return (
    <div>
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[13px] font-bold uppercase tracking-wide text-text-muted">{title}</h3>
        {text && (
          <button
            type="button"
            onClick={() => {
              void navigator.clipboard?.writeText(text).then(() => {
                setCopied(true);
                window.setTimeout(() => setCopied(false), 1500);
              }).catch(() => {});
            }}
            className="flex min-h-[44px] cursor-pointer items-center gap-1 rounded-md px-2 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1"
          >
            <Copy className="h-3.5 w-3.5" aria-hidden="true" /> {copied ? "Tersalin" : "Salin"}
          </button>
        )}
      </div>
      {text ? (
        <pre className="mt-2 max-h-72 overflow-auto whitespace-pre rounded-md border border-border bg-surface-low p-3 font-mono text-[12px] leading-relaxed text-text">{text}</pre>
      ) : (
        <p className="mt-2 rounded-md border border-border bg-surface-low px-3 py-2.5 text-[13px] text-text-muted">Schema belum didaftarkan untuk tool ini.</p>
      )}
    </div>
  );
}

function FloorRow({
  active,
  locked,
  disabledText,
  text,
}: {
  active: boolean;
  locked: boolean;
  disabledText?: boolean;
  text: string;
}) {
  return (
    <div
      className={`flex items-center justify-between gap-3 rounded-md border px-3 py-2.5 text-[13px] ${
        active ? "border-brand-100 bg-brand-50 font-semibold text-brand-800" : "border-border bg-surface text-text-muted"
      } ${disabledText && active ? "line-through decoration-danger/60" : ""}`}
    >
      <span>{text}</span>
      {locked && active && <Lock className="h-4 w-4 shrink-0 text-brand-700" aria-label="Terkunci" />}
      {active && !disabledText && <Check className="h-4 w-4 shrink-0 text-brand-700" aria-hidden="true" />}
    </div>
  );
}

function ToolModal({
  serverId,
  state,
  onClose,
  onSaved,
}: {
  serverId: string;
  state: { mode: "create" | "edit"; tool?: McpTool } | null;
  onClose: () => void;
  onSaved: (tool: McpTool) => Promise<void>;
}) {
  const [toolName, setToolName] = useState("");
  const [description, setDescription] = useState("");
  const [risk, setRisk] = useState("medium");
  const [inputSchema, setInputSchema] = useState("{}");
  const [outputSchema, setOutputSchema] = useState("{}");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!state) return;
    setErr("");
    if (state.mode === "edit" && state.tool) {
      setToolName(state.tool.tool_name);
      setDescription(state.tool.description ?? "");
      setRisk(state.tool.risk_level);
      setInputSchema(prettySchema(state.tool.input_schema) || "{}");
      setOutputSchema(prettySchema(state.tool.output_schema) || "{}");
    } else {
      setToolName("");
      setDescription("");
      setRisk("medium");
      setInputSchema("{}");
      setOutputSchema("{}");
    }
  }, [state]);

  const isObjectSchema = (text: string): boolean => {
    try {
      const parsed = JSON.parse(text || "{}") as unknown;
      return typeof parsed === "object" && parsed !== null && !Array.isArray(parsed);
    } catch {
      return false;
    }
  };
  const inputValid = useMemo(() => isObjectSchema(inputSchema), [inputSchema]);
  const outputValid = useMemo(() => isObjectSchema(outputSchema), [outputSchema]);

  async function save() {
    if (!state) return;
    if (state.mode === "create" && !toolName.trim()) {
      setErr("Nama tool wajib diisi.");
      return;
    }
    if (!inputValid || !outputValid) {
      setErr("Schema harus JSON yang valid.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      if (state.mode === "create") {
        const created = await api.post<McpTool>(`/mcp/servers/${serverId}/tools`, {
          tool_name: toolName.trim(),
          description: description.trim(),
          risk_level: risk,
          input_schema: JSON.parse(inputSchema || "{}"),
          output_schema: JSON.parse(outputSchema || "{}"),
        });
        await onSaved(created);
      } else if (state.tool) {
        const updated = await api.patch<McpTool>(`/mcp/tools/${state.tool.id}`, {
          description: description.trim(),
          risk_level: risk,
        });
        await onSaved(updated);
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Gagal menyimpan tool.");
    } finally {
      setBusy(false);
    }
  }

  const isEdit = state?.mode === "edit";

  return (
    <Modal open={state !== null} title={isEdit ? "Ubah Tool" : "Tambah Tool Manual"} onClose={onClose}>
      <div className="space-y-4">
        {isEdit ? (
          <div>
            <p className="mb-0.5 text-[13px] font-semibold text-text">Nama Tool</p>
            <p className="break-all rounded-md border border-border bg-surface-low px-3 py-2.5 font-mono text-[13px] text-text">{toolName}</p>
            <p className="mt-1 text-[12px] text-text-muted">Nama tool tidak dapat diubah lewat API saat ini.</p>
          </div>
        ) : (
          <Input
            id="tool-name"
            label="Nama Tool"
            value={toolName}
            onChange={setToolName}
            placeholder="cth. threads_post"
            required
            error={err && !toolName.trim() ? "Nama tool wajib diisi." : undefined}
          />
        )}
        <Input id="tool-desc" label="Deskripsi" value={description} onChange={setDescription} placeholder="Jelaskan fungsi tool ini secara singkat" />
        <div>
          <label htmlFor="tool-risk" className="mb-0.5 block text-[13px] font-semibold text-text">Risk Level</label>
          <select
            id="tool-risk"
            value={risk}
            onChange={(e) => setRisk(e.target.value)}
            className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm capitalize text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          >
            <option value="low" disabled={isEdit && state?.tool?.risk_level === "critical"}>Low</option>
            <option value="medium" disabled={isEdit && state?.tool?.risk_level === "critical"}>Medium</option>
            <option value="high" disabled={isEdit && state?.tool?.risk_level === "critical"}>High</option>
            <option value="critical">Critical</option>
          </select>
          {isEdit && state?.tool?.risk_level === "critical" && (
            <p className="mt-1 text-[12px] text-text-muted">Risk Critical tidak dapat diturunkan.</p>
          )}
        </div>
        <SchemaEditor
          id="tool-input-schema"
          label="Input Schema (JSON)"
          value={inputSchema}
          valid={inputValid}
          disabled={isEdit}
          onChange={setInputSchema}
        />
        <SchemaEditor
          id="tool-output-schema"
          label="Output Schema (JSON)"
          value={outputSchema}
          valid={outputValid}
          disabled={isEdit}
          onChange={setOutputSchema}
        />
        {isEdit && <p className="text-[12px] text-text-muted">Schema tidak dapat diubah lewat API saat ini. Perubahan schema membutuhkan tool baru.</p>}
        <p className="text-[12px] text-text-muted">Tool baru selalu masuk dalam keadaan Disabled sampai diaktifkan manual.</p>
        {err && <p className="text-sm text-danger" role="alert">{err}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button loading={busy} onClick={() => void save()}>{isEdit ? "Simpan Perubahan" : "Simpan Tool"}</Button>
        </div>
      </div>
    </Modal>
  );
}

function SchemaEditor({
  id,
  label,
  value,
  valid,
  disabled,
  onChange,
}: {
  id: string;
  label: string;
  value: string;
  valid: boolean;
  disabled?: boolean;
  onChange: (v: string) => void;
}) {
  return (
    <div>
      <div className="mb-1.5 flex items-center justify-between gap-2">
        <label htmlFor={id} className="text-[13px] font-semibold text-text">{label}</label>
        <span className={`inline-flex items-center gap-1 text-[11px] font-semibold ${valid ? "text-brand-700" : "text-danger"}`}>
          {valid ? <Check className="h-3.5 w-3.5" /> : <X className="h-3.5 w-3.5" />}
          {valid ? "JSON valid" : "JSON tidak valid"}
        </span>
      </div>
      <textarea
        id={id}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        rows={5}
        spellCheck={false}
        className="w-full rounded-md border border-border bg-surface px-3 py-2.5 font-mono text-[12px] leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:cursor-not-allowed disabled:bg-surface-low disabled:text-text-muted"
      />
    </div>
  );
}
