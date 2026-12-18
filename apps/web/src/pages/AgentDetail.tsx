import { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { ArrowLeft, Bot, GitCommitVertical, Link2, MessagesSquare, Pause, Play } from "lucide-react";
import {
  api, resolveAgentRoomId, type Account, type Agent, type AgentBindingRow, type AgentMetrics,
  type AgentTaskEntry, type AgentToolBindingRow, type AgentVersion, type PaginationMeta,
  type AgentVersionFull, type McpServer, type McpTool, type RunEventRow,
  type Skill, type VersionSkillRow,
} from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Checkbox, Input, Pagination, StatusPill } from "../components/ui";

type Tab = "overview" | "versions" | "skills" | "tools" | "tasks" | "logs" | "metrics";
const TABS: { key: Tab; label: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "versions", label: "Versi & Konfigurasi" },
  { key: "skills", label: "Skills" },
  { key: "tools", label: "Tools" },
  { key: "tasks", label: "Riwayat Tugas" },
  { key: "logs", label: "Log" },
  { key: "metrics", label: "Metrik" },
];

const PAUSABLE = new Set(["ready", "idle", "busy", "degraded", "error"]);

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID");
}

function eventSnippet(ev: RunEventRow): string {
  const p = ev.payload ?? {};
  if (typeof p.text === "string" && p.text) return p.text;
  if (typeof p.kind === "string") return `kind: ${p.kind}`;
  const s = JSON.stringify(p);
  return s.length > 180 ? s.slice(0, 180) + "…" : s;
}

export function AgentDetail() {
  const { agentId = "" } = useParams();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const { workspace } = useSession();

  const initialTab = (TABS.some((t) => t.key === params.get("tab")) ? params.get("tab") : "overview") as Tab;
  const [tab, setTab] = useState<Tab>(initialTab);
  const [agent, setAgent] = useState<Agent | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");

  const [versions, setVersions] = useState<AgentVersion[]>([]);
  const [selectedVersionId, setSelectedVersionId] = useState("");
  const [fullVersion, setFullVersion] = useState<AgentVersionFull | null>(null);

  // identity edit
  const [displayName, setDisplayName] = useState("");
  const [description, setDescription] = useState("");
  const [roleKey, setRoleKey] = useState("");

  // account bindings
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [bindingRoles, setBindingRoles] = useState<Record<string, string>>({});
  const [bindingPriority, setBindingPriority] = useState<Record<string, number>>({});

  // new version draft form (persona name follows the agent name, provider
  // is always muse on the bound account; neither is asked again)
  const [draftInstruction, setDraftInstruction] = useState("");
  const [draftTemp, setDraftTemp] = useState("");
  const [draftMaxTokens, setDraftMaxTokens] = useState("");

  // skills tab
  const [skillCatalog, setSkillCatalog] = useState<Skill[]>([]);
  const [versionSkills, setVersionSkills] = useState<VersionSkillRow[]>([]);
  const [skillChecked, setSkillChecked] = useState<Record<string, boolean>>({});

  // tools tab
  const [toolCatalog, setToolCatalog] = useState<{ tool: McpTool; serverName: string }[]>([]);
  const [versionTools, setVersionTools] = useState<AgentToolBindingRow[]>([]);
  const [toolSelections, setToolSelections] = useState<Record<string, { enabled: boolean; approval_mode: string }>>({});

  // tasks/logs/metrics tabs
  const [tasks, setTasks] = useState<AgentTaskEntry[]>([]);
  const [logs, setLogs] = useState<RunEventRow[]>([]);
  const [tasksPage, setTasksPage] = useState(1);
  const [logsPage, setLogsPage] = useState(1);
  const [tasksMeta, setTasksMeta] = useState<PaginationMeta | null>(null);
  const [logsMeta, setLogsMeta] = useState<PaginationMeta | null>(null);
  const [metrics, setMetrics] = useState<AgentMetrics | null>(null);

  useEffect(() => { setTasksPage(1); setLogsPage(1); }, [agentId]);

  const loadAgent = useCallback(() => {
    if (!workspace || !agentId) return;
    api.get<Agent>(`/agents/${agentId}`)
      .then((a) => {
        setAgent(a);
        setDisplayName(a.display_name);
        setDescription(a.description ?? "");
        setRoleKey(a.role_key ?? "");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat agent"));
  }, [workspace, agentId]);

  const loadVersions = useCallback(() => {
    if (!workspace || !agentId) return;
    api.get<{ versions: AgentVersion[] }>(`/agents/${agentId}/versions?per_page=100`)
      .then((r) => setVersions(r.versions))
      .catch(() => setVersions([]));
  }, [workspace, agentId]);

  const loadBindings = useCallback(() => {
    if (!workspace || !agentId) return;
    api.get<{ bindings: AgentBindingRow[] }>(`/agents/${agentId}/accounts?per_page=100`)
      .then((r) => {
        const roles: Record<string, string> = {};
        const prio: Record<string, number> = {};
        for (const b of r.bindings) { roles[b.account_id] = b.role; prio[b.account_id] = b.priority ?? 0; }
        setBindingRoles(roles);
        setBindingPriority(prio);
      })
      .catch(() => { setBindingRoles({}); setBindingPriority({}); });
    api.get<{ accounts: Account[] }>("/accounts?per_page=100").then((r) => setAccounts(r.accounts)).catch(() => setAccounts([]));
  }, [workspace, agentId]);

  useEffect(() => { loadAgent(); loadVersions(); loadBindings(); }, [loadAgent, loadVersions, loadBindings]);

  // default selected version = active, else newest listed
  useEffect(() => {
    if (selectedVersionId || versions.length === 0) return;
    const active = agent?.active_version_id;
    const pick = versions.find((v) => v.id === active) ?? versions[0];
    if (pick) setSelectedVersionId(pick.id);
  }, [agent, versions, selectedVersionId]);

  useEffect(() => {
    if (!workspace || !agentId || !selectedVersionId) { setFullVersion(null); return; }
    api.get<AgentVersionFull>(`/agents/${agentId}/versions/${selectedVersionId}`)
      .then(setFullVersion).catch(() => setFullVersion(null));
    api.get<{ skills: VersionSkillRow[] }>(`/agents/${agentId}/skills?version_id=${selectedVersionId}&per_page=100`)
      .then((r) => {
        setVersionSkills(r.skills);
        const checked: Record<string, boolean> = {};
        for (const s of r.skills) checked[s.skill_id] = s.enabled;
        setSkillChecked(checked);
      }).catch(() => setVersionSkills([]));
    api.get<{ tools: AgentToolBindingRow[] }>(`/agents/${agentId}/tools?version_id=${selectedVersionId}&per_page=100`)
      .then((r) => {
        setVersionTools(r.tools);
        const sel: Record<string, { enabled: boolean; approval_mode: string }> = {};
        for (const b of r.tools) sel[b.tool_id] = { enabled: b.enabled, approval_mode: b.approval_mode || "never" };
        setToolSelections(sel);
      }).catch(() => setVersionTools([]));
  }, [workspace, agentId, selectedVersionId]);

  // lazy catalogs/history per tab
  useEffect(() => {
    if (!workspace || !agentId) return;
    if (tab === "skills" && skillCatalog.length === 0) {
      api.get<{ skills: Skill[] }>("/skills?per_page=100")
        .then((r) => setSkillCatalog(r.skills.filter((s) => s.status === "active")))
        .catch(() => setSkillCatalog([]));
    }
    if (tab === "tools" && toolCatalog.length === 0) {
      api.get<{ servers: McpServer[] }>("/mcp/servers?per_page=100")
        .then(async (r) => {
          const all: { tool: McpTool; serverName: string }[] = [];
          for (const srv of r.servers) {
            try {
              const t = await api.get<{ tools: McpTool[] }>(`/mcp/servers/${srv.id}/tools?per_page=100`);
              for (const tool of t.tools) all.push({ tool, serverName: srv.name });
            } catch { /* server tanpa katalog dilewati */ }
          }
          setToolCatalog(all);
        })
        .catch(() => setToolCatalog([]));
    }
    if (tab === "tasks") {
      api.get<{ tasks: AgentTaskEntry[]; pagination: PaginationMeta }>(`/agents/${agentId}/tasks?page=${tasksPage}&per_page=10`)
        .then((r) => { setTasks(r.tasks); setTasksMeta(r.pagination); }).catch(() => { setTasks([]); setTasksMeta(null); });
    }
    if (tab === "logs") {
      api.get<{ events: RunEventRow[]; pagination: PaginationMeta }>(`/agents/${agentId}/logs?page=${logsPage}&per_page=20`)
        .then((r) => { setLogs(r.events); setLogsMeta(r.pagination); }).catch(() => { setLogs([]); setLogsMeta(null); });
    }
    if (tab === "metrics") {
      api.get<AgentMetrics>(`/agents/${agentId}/metrics`)
        .then(setMetrics).catch(() => setMetrics(null));
    }
  }, [workspace, agentId, tab, skillCatalog.length, toolCatalog.length, tasksPage, logsPage]);

  // Clamp pages when the server total shrinks beneath the current page.
  useEffect(() => {
    if (tasksMeta && tasksMeta.total_pages > 0 && tasksPage > tasksMeta.total_pages) setTasksPage(tasksMeta.total_pages);
  }, [tasksMeta, tasksPage]);
  useEffect(() => {
    if (logsMeta && logsMeta.total_pages > 0 && logsPage > logsMeta.total_pages) setLogsPage(logsMeta.total_pages);
  }, [logsMeta, logsPage]);

  const selectedVersion = useMemo(
    () => versions.find((v) => v.id === selectedVersionId) ?? null,
    [versions, selectedVersionId],
  );
  const isActiveVersion = selectedVersionId !== "" && selectedVersionId === agent?.active_version_id;

  async function runBusy(key: string, fn: () => Promise<void>, okMsg?: string) {
    setError(""); setNotice(""); setBusy(key);
    try {
      await fn();
      if (okMsg) setNotice(okMsg);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Operasi gagal");
    } finally { setBusy(""); }
  }

  async function saveIdentity(e: React.FormEvent) {
    e.preventDefault();
    await runBusy("identity", async () => {
      await api.patch(`/agents/${agentId}`, { display_name: displayName, description, role_key: roleKey });
      loadAgent();
    }, "Identitas tersimpan.");
  }

  async function setStatus(next: string) {
    await runBusy("status-" + next, async () => {
      await api.post(`/agents/${agentId}/status`, { status: next });
      loadAgent();
    }, next === "disabled" ? "Agent di-pause." : "Agent di-resume.");
  }

  async function saveBindings() {
    await runBusy("bindings", async () => {
      const bindings = Object.entries(bindingRoles)
        .filter(([, role]) => role !== "")
        .map(([account_id, role]) => ({ account_id, role, priority: bindingPriority[account_id] ?? 0 }));
      await api.put(`/agents/${agentId}/accounts`, { bindings });
      loadBindings();
      loadAgent();
    }, "Binding akun tersimpan.");
  }

  if (!agent) {
    return (
      <div>
        {error ? <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>
          : <Card className="py-12 text-center text-sm text-text-muted">Memuat agent…</Card>}
      </div>
    );
  }

  return (
    <div>
      <button type="button" onClick={() => navigate("/agents")} className="mb-4 flex min-h-[44px] cursor-pointer items-center gap-1 pr-2 text-[13px] font-semibold text-text-muted hover:text-text md:min-h-0">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen Agent
      </button>
      <PageHeader
        title={agent.display_name}
        description={`${agent.slug}${agent.role_key ? ` · ${agent.role_key}` : ""}`}
        actions={(
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => { void (async () => { try { navigate(`/rooms/${await resolveAgentRoomId(agent.id, agent.display_name)}`); } catch { navigate("/rooms"); } })(); }}><MessagesSquare className="h-4 w-4" /> Chat</Button>
            {agent.status === "disabled" ? (
              <Button loading={busy === "status-ready"} onClick={() => void setStatus("ready")}><Play className="h-4 w-4" /> Resume</Button>
            ) : PAUSABLE.has(agent.status) ? (
              <Button variant="secondary" loading={busy === "status-disabled"} onClick={() => void setStatus("disabled")}><Pause className="h-4 w-4" /> Pause</Button>
            ) : (
              <span title="Publish versi aktif terlebih dahulu agar agent dapat di-pause"><Button variant="secondary" disabled><Pause className="h-4 w-4" /> Pause</Button></span>
            )}
          </div>
        )}
      />
      <div className="mb-4 flex flex-wrap items-center gap-x-2 gap-y-1">
        <StatusPill status={agent.presence ?? agent.status} />
        {agent.last_heartbeat_at && <span className="text-[12px] text-text-muted">heartbeat terakhir {fmtDate(agent.last_heartbeat_at)}</span>}
        <span className="text-[12px] text-text-muted">Akun: {agent.account_label ?? (Object.keys(bindingRoles).length > 0 ? `${Object.keys(bindingRoles).length} akun terhubung` : "belum di-bind")}</span>
        {agent.status === "draft" && <span className="text-[12px] text-text-muted">· publish versi terlebih dahulu agar agent dapat di-pause/resume</span>}
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-brand-800">{notice}</Card>}

      <div className="relative mb-5">
        <div className="no-scrollbar flex gap-1 overflow-x-auto border-b border-border pr-8 md:pr-0">
        {TABS.map((t) => (
          <button key={t.key} type="button" onClick={() => setTab(t.key)}
            className={`min-h-[44px] whitespace-nowrap cursor-pointer border-b-2 px-3 py-2.5 text-[13px] font-semibold md:min-h-0 ${tab === t.key ? "border-brand-700 text-brand-700" : "border-transparent text-text-muted hover:text-text"}`}>
            {t.label}
          </button>
        ))}
        </div>
        <span aria-hidden="true" className="pointer-events-none absolute inset-y-0 right-0 w-10 bg-gradient-to-l from-bg to-transparent md:hidden" />
      </div>

      {tab === "overview" && (
        <div className="grid gap-4 lg:grid-cols-2">
          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Bot className="h-4 w-4 text-brand-700" /> Identitas</h2>
            <form onSubmit={saveIdentity} className="space-y-4">
              <Input id="detail-name" label="Nama Agent" value={displayName} onChange={setDisplayName} required />
              <Input id="detail-role" label="Role / Jabatan" value={roleKey} onChange={setRoleKey} placeholder="AI Coordinator" />
              <div>
                <label htmlFor="detail-desc" className="mb-0.5 block text-[13px] font-semibold text-text">Deskripsi</label>
                <textarea id="detail-desc" value={description} onChange={(e) => setDescription(e.target.value)} rows={3}
                  className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
              </div>
              <Button type="submit" loading={busy === "identity"}>Simpan Identitas</Button>
            </form>
            <div className="space-y-1.5 rounded-lg bg-surface-muted p-3 text-[13px]">
              <p><span className="text-text-muted">Slug:</span> <span className="font-semibold text-text">{agent.slug}</span></p>
              <p><span className="text-text-muted">Status:</span> <span className="font-semibold capitalize text-text">{agent.status}</span></p>
              <p><span className="text-text-muted">Versi aktif:</span> <span className="font-semibold text-text">{selectedVersion && agent.active_version_id === selectedVersion.id ? `v${selectedVersion.version_no} — ${selectedVersion.persona_name}` : agent.active_version_id ? agent.active_version_id.slice(0, 8) + "…" : "belum ada"}</span></p>
            </div>
          </Card>

          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><Link2 className="h-4 w-4 text-brand-700" /> Binding Akun Provider</h2>
            {accounts.length === 0 ? (
              <p className="text-sm text-text-muted">Belum ada akun terhubung. Hubungkan akun di halaman Multi Account.</p>
            ) : (
              <>
                <div className="space-y-3">
                  {accounts.map((acc) => (
                    <div key={acc.id} className="flex flex-wrap items-center justify-between gap-3">
                      <span className="flex min-w-0 items-center gap-2 break-words text-sm text-text"><Bot className="h-4 w-4 shrink-0 text-text-muted" /> {acc.label}</span>
                      <select aria-label={`Role binding ${acc.label}`} value={bindingRoles[acc.id] ?? ""}
                        onChange={(e) => setBindingRoles((prev) => { const n = { ...prev }; if (e.target.value === "") delete n[acc.id]; else n[acc.id] = e.target.value; return n; })}
                        className="cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] focus:outline-none focus:ring-2 focus:ring-brand-700/30">
                        <option value="">— tidak di-bind</option>
                        <option value="primary">primary</option>
                        <option value="fallback">fallback</option>
                      </select>
                    </div>
                  ))}
                </div>
                <Button loading={busy === "bindings"} onClick={() => void saveBindings()}>Simpan Binding</Button>
              </>
            )}
          </Card>
        </div>
      )}

      {tab === "versions" && (
        <div className="grid gap-4 lg:grid-cols-2">
          <Card className="space-y-4">
            <h2 className="flex items-center gap-2 text-[15px] font-bold text-text"><GitCommitVertical className="h-4 w-4 text-brand-700" /> Versi</h2>
            {versions.length === 0 ? (
              <p className="text-sm text-text-muted">Belum ada versi. Buat versi pertama lewat formulir di samping.</p>
            ) : versions.map((v) => (
              <button key={v.id} type="button" onClick={() => setSelectedVersionId(v.id)}
                className={`w-full cursor-pointer rounded-lg border px-3.5 py-3 text-left ${v.id === selectedVersionId ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted"}`}>
                <span className="flex items-center justify-between">
                  <span className="text-sm font-bold text-text">v{v.version_no} — {v.persona_name}</span>
                  {v.id === agent.active_version_id && <StatusPill status="active" />}
                </span>
                <span className="mt-0.5 block text-[12px] text-text-muted">{v.provider_key} · {v.model_key} · hash {v.config_hash.slice(0, 10)}</span>
              </button>
            ))}
            {fullVersion && (
              <div className="space-y-2 rounded-lg bg-surface-muted p-3.5 text-[13px]">
                <p className="font-bold text-text">Konfigurasi terpilih (v{fullVersion.version_no})</p>
                <p><span className="text-text-muted">Persona:</span> <span className="font-semibold text-text">{fullVersion.persona_name}</span></p>
                <p><span className="text-text-muted">Provider/model:</span> <span className="font-semibold text-text">{fullVersion.provider_key} / {fullVersion.model_key}</span></p>
                <p><span className="text-text-muted">Temperature:</span> <span className="font-semibold text-text">{fullVersion.temperature ?? "—"}</span></p>
                <p><span className="text-text-muted">Max output tokens:</span> <span className="font-semibold text-text">{fullVersion.max_output_tokens ?? "—"}</span></p>
                <p><span className="text-text-muted">Timeout:</span> <span className="font-semibold text-text">{fullVersion.timeout_seconds}s</span></p>
                <div>
                  <p className="text-text-muted">Instruksi Persona:</p>
                  <p className="mt-0.5 text-[11px] leading-snug text-text-muted">Teks ini menjadi system prompt saat agent dijalankan. Diisi saat agent dibuat atau lewat draft versi baru.</p>
                  <pre className="mt-1 max-h-44 overflow-auto whitespace-pre-wrap break-words rounded-md bg-surface p-2.5 text-[12px] text-text">{fullVersion.system_instruction}</pre>
                </div>
                <div className="flex flex-wrap gap-2 pt-1">
                  {!isActiveVersion && selectedVersionId && (
                    <Button loading={busy === "publish"} onClick={() => void runBusy("publish", async () => {
                      await api.post(`/agents/${agentId}/publish`, { version_id: selectedVersionId });
                      loadAgent(); loadVersions();
                    }, "Versi diterbitkan sebagai versi aktif.")}>Publish versi ini</Button>
                  )}
                  <Button variant="secondary" onClick={() => {
                    setDraftInstruction(fullVersion.system_instruction);
                    setDraftTemp(fullVersion.temperature != null ? String(fullVersion.temperature) : "");
                    setDraftMaxTokens(fullVersion.max_output_tokens != null ? String(fullVersion.max_output_tokens) : "");
                  }}>Jadikan dasar versi baru</Button>
                </div>
              </div>
            )}
          </Card>

          <Card className="space-y-4">
            <h2 className="text-[15px] font-bold text-text">Buat versi draft baru</h2>
            <p className="text-[13px] text-text-muted">Perubahan disimpan sebagai versi draft; versi aktif tidak berubah sampai versi ini di-publish.</p>
            <form className="space-y-4" onSubmit={(e) => {
              e.preventDefault();
              void runBusy("new-version", async () => {
                const body: Record<string, unknown> = {
                  persona_name: (agent?.display_name ?? "").trim() || "Persona",
                  system_instruction: draftInstruction,
                  provider_key: "muse", model_key: "muse-default",
                };
                if (draftTemp.trim() !== "") body.temperature = Number(draftTemp);
                if (draftMaxTokens.trim() !== "") body.max_output_tokens = Number(draftMaxTokens);
                const created = await api.post<{ id: string }>(`/agents/${agentId}/versions`, body);
                setSelectedVersionId(created.id);
                loadVersions();
              }, "Versi draft dibuat. Publish untuk mengaktifkannya.");
            }}>
              <div>
                <label htmlFor="draft-instruction" className="mb-0.5 block text-[13px] font-semibold text-text">Instruksi Persona</label>
                <p className="mb-1.5 text-[12px] text-text-muted">Nama persona mengikuti nama agent ({agent?.display_name ?? "—"}). Instruksi ini menjadi system prompt versi baru saat dijalankan lewat provider muse pada akun terikat.</p>
                <textarea id="draft-instruction" value={draftInstruction} onChange={(e) => setDraftInstruction(e.target.value)} rows={5}
                  className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <Input id="draft-temp" label="Temperature (opsional)" type="number" value={draftTemp} onChange={setDraftTemp} placeholder="0.7" />
                <Input id="draft-tokens" label="Max output tokens (opsional)" type="number" value={draftMaxTokens} onChange={setDraftMaxTokens} placeholder="4096" />
              </div>
              <Button type="submit" loading={busy === "new-version"}>Buat Versi Draft</Button>
            </form>
          </Card>
        </div>
      )}

      {tab === "skills" && (
        <Card className="space-y-4">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div>
              <h2 className="text-[15px] font-bold text-text">Skills untuk versi {selectedVersion ? `v${selectedVersion.version_no}` : "—"}</h2>
              <p className="mt-1 text-[13px] text-text-muted">
                {isActiveVersion
                  ? "Versi aktif tidak dapat diubah (immutable). Buat versi draft baru untuk mengubah skills."
                  : "Pilih skill aktif workspace yang diikat ke versi draft terpilih."}
              </p>
            </div>
            {!isActiveVersion && selectedVersionId && (
              <Button loading={busy === "skills"} onClick={() => void runBusy("skills", async () => {
                const skills = Object.entries(skillChecked)
                  .filter(([, on]) => on)
                  .map(([skill_id]) => ({ skill_id, enabled: true }));
                await api.put(`/agents/${agentId}/skills`, { version_id: selectedVersionId, skills });
              }, "Skills versi tersimpan.")}>Simpan Skills</Button>
            )}
          </div>
          {skillCatalog.length === 0 ? (
            <p className="text-sm text-text-muted">Belum ada skill aktif di workspace. Skill baru dibuat dari katalog skill.</p>
          ) : (
            <div className="space-y-3">
              {skillCatalog.map((s) => (
                <Checkbox key={s.id} id={`skill-${s.id}`} checked={Boolean(skillChecked[s.id])} disabled={isActiveVersion}
                  onChange={(on) => setSkillChecked((prev) => ({ ...prev, [s.id]: on }))}>
                  <span className="font-semibold text-text">{s.name}</span>
                  <span className="text-text-muted"> — {s.slug}{s.description ? ` · ${s.description}` : ""}</span>
                </Checkbox>
              ))}
            </div>
          )}
          {versionSkills.length > 0 && (
            <p className="text-[12px] text-text-muted">Terikat saat ini: {versionSkills.map((s) => `${s.skill_name} (${s.enabled ? "aktif" : "nonaktif"})`).join(", ")}</p>
          )}
        </Card>
      )}

      {tab === "tools" && (
        <Card className="space-y-4">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div>
              <h2 className="text-[15px] font-bold text-text">MCP Tools untuk versi {selectedVersion ? `v${selectedVersion.version_no}` : "—"}</h2>
              <p className="mt-1 text-[13px] text-text-muted">
                {isActiveVersion
                  ? "Versi aktif tidak dapat diubah (immutable). Buat versi draft baru untuk mengubah tools."
                  : "Tool terikat diatur per versi. Mode approval: never langsung jalan, auto hanya high/critical, always selalu minta approval."}
              </p>
            </div>
            {!isActiveVersion && selectedVersionId && (
              <Button loading={busy === "tools"} onClick={() => void runBusy("tools", async () => {
                const tools = Object.entries(toolSelections)
                  .filter(([, sel]) => sel.enabled)
                  .map(([tool_id, sel]) => ({ tool_id, approval_mode: sel.approval_mode, enabled: true }));
                await api.put(`/agents/${agentId}/tools`, { version_id: selectedVersionId, tools });
              }, "Tools versi tersimpan.")}>Simpan Tools</Button>
            )}
          </div>
          {toolCatalog.length === 0 ? (
            <p className="text-sm text-text-muted">Belum ada MCP server/tool di workspace. Tool dibuat dari halaman MCP setelah server terdaftar.</p>
          ) : (
            <div className="space-y-3">
              {toolCatalog.map(({ tool, serverName }) => {
                const sel = toolSelections[tool.id] ?? { enabled: false, approval_mode: "never" };
                return (
                  <div key={tool.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border px-3.5 py-2.5">
                    <Checkbox id={`tool-${tool.id}`} checked={sel.enabled} disabled={isActiveVersion || !tool.enabled}
                      onChange={(on) => setToolSelections((prev) => ({ ...prev, [tool.id]: { ...sel, enabled: on } }))}>
                      <span className="font-semibold text-text">{tool.tool_name}</span>
                      <span className="text-text-muted"> — {serverName} · risk {tool.risk_level}{tool.enabled ? "" : " · nonaktif"}</span>
                    </Checkbox>
                    <select aria-label={`Approval mode ${tool.tool_name}`} value={sel.approval_mode} disabled={isActiveVersion || !sel.enabled}
                      onChange={(e) => setToolSelections((prev) => ({ ...prev, [tool.id]: { ...sel, approval_mode: e.target.value } }))}
                      className="cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] focus:outline-none focus:ring-2 focus:ring-brand-700/30 disabled:cursor-not-allowed disabled:opacity-50">
                      <option value="never">Langsung jalan (never)</option>
                      <option value="auto">Tanya sensitif (auto)</option>
                      <option value="always">Selalu tanya (always)</option>
                    </select>
                  </div>
                );
              })}
            </div>
          )}
          {versionTools.length > 0 && (
            <p className="text-[12px] text-text-muted">Terikat saat ini: {versionTools.length} tool ({versionTools.filter((b) => b.enabled).length} aktif).</p>
          )}
        </Card>
      )}

      {tab === "tasks" && (
        <div className="space-y-4">
        <Card className="p-0">
          {tasks.length === 0 ? (
            <p className="p-8 text-center text-sm text-text-muted">Belum ada tugas untuk agent ini.</p>
          ) : (
            <>
            <ul className="divide-y divide-border md:hidden">
              {tasks.map((t) => (
                <li key={t.id} className="px-4 py-3">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <p className="min-w-0 break-words text-sm font-semibold text-text">{t.title} <span className="block text-[11px] font-normal text-text-muted">{t.id.slice(0, 8)} · {fmtDate(t.created_at)}</span></p>
                    <StatusPill status={t.status} />
                  </div>
                  <p className="mt-1 flex flex-wrap items-center gap-2 text-[12px] text-text-muted">
                    <span className="capitalize">{t.execution_mode.replace(/_/g, " ")}</span>·<span>{t.run_count} run</span>
                    {t.latest_run_status && <StatusPill status={t.latest_run_status} />}
                  </p>
                </li>
              ))}
            </ul>
            <div className="hidden overflow-x-auto md:block">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
                <th className="px-4 py-3">Tugas</th><th className="px-4 py-3">Status</th><th className="px-4 py-3">Mode</th><th className="px-4 py-3">Run agent</th><th className="px-4 py-3">Run terakhir</th><th className="px-4 py-3">Dibuat</th>
              </tr></thead>
              <tbody>
                {tasks.map((t) => (
                  <tr key={t.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                    <td className="max-w-[320px] px-4 py-3"><p className="truncate font-semibold text-text">{t.title}</p><p className="text-[11px] text-text-muted">{t.id.slice(0, 8)}</p></td>
                    <td className="px-4 py-3"><StatusPill status={t.status} /></td>
                    <td className="px-4 py-3 text-text-muted">{t.execution_mode.replace(/_/g, " ")}</td>
                    <td className="px-4 py-3 text-text">{t.run_count}</td>
                    <td className="px-4 py-3">{t.latest_run_status ? <StatusPill status={t.latest_run_status} /> : "—"}</td>
                    <td className="px-4 py-3 text-[13px] text-text-muted">{fmtDate(t.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            </div>
            </>
          )}
        </Card>
        <Pagination page={tasksMeta?.page ?? tasksPage} pageCount={Math.max(1, tasksMeta?.total_pages ?? 1)} total={tasksMeta?.total_items ?? tasks.length} noun="tugas" pageSize={tasksMeta?.per_page ?? 10} onPage={setTasksPage} />
        </div>
      )}

      {tab === "logs" && (
        <div className="space-y-4">
        <Card className="space-y-2">
          {logs.length === 0 ? (
            <p className="py-6 text-center text-sm text-text-muted">Belum ada log run untuk agent ini.</p>
          ) : logs.map((ev, i) => (
            <div key={`${ev.run_id}-${ev.sequence_no}-${i}`} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-b border-border pb-2 text-[13px] last:border-0">
              <span className="text-text-muted">{fmtDate(ev.created_at)}</span>
              <span className="font-semibold capitalize text-text">{ev.event_type.replace(/_/g, " ")}</span>
              <span className="text-text-muted">run {ev.run_id.slice(0, 8)} · seq {ev.sequence_no}</span>
              <span className="min-w-0 flex-1 truncate text-text">{eventSnippet(ev)}</span>
            </div>
          ))}
        </Card>
        <Pagination page={logsMeta?.page ?? logsPage} pageCount={Math.max(1, logsMeta?.total_pages ?? 1)} total={logsMeta?.total_items ?? logs.length} noun="event log" pageSize={logsMeta?.per_page ?? 20} onPage={setLogsPage} />
        </div>
      )}

      {tab === "metrics" && (
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-3">
            <Card className="p-4">
              <p className="text-[13px] font-medium text-text-muted">Total Run</p>
              <p className="mt-1 text-3xl font-extrabold tracking-tight text-text">{metrics?.total_runs ?? 0}</p>
            </Card>
            <Card className="p-4">
              <p className="text-[13px] font-medium text-text-muted">Total Tugas</p>
              <p className="mt-1 text-3xl font-extrabold tracking-tight text-text">{metrics?.tasks_count ?? 0}</p>
            </Card>
            <Card className="p-4">
              <p className="text-[13px] font-medium text-text-muted">Run Terakhir</p>
              <p className="mt-2 text-sm font-bold text-text">{fmtDate(metrics?.last_run_at)}</p>
            </Card>
          </div>
          <Card className="p-0">
            <p className="border-b border-border px-5 py-3 text-[15px] font-bold text-text">Run per Status</p>
            {metrics && metrics.total_runs > 0 ? (
              <div className="space-y-3 px-5 py-4">
                {Object.entries(metrics.by_status).sort((a, b) => b[1] - a[1]).map(([status, n]) => (
                  <div key={status} className="flex items-center gap-3 text-sm">
                    <span className="w-24 shrink-0 capitalize text-text md:w-32">{status.replace(/_/g, " ")}</span>
                    <div className="h-2 flex-1 rounded-full bg-surface-muted">
                      <div className="h-2 rounded-full bg-brand-700" style={{ width: `${Math.max(2, Math.round((n / metrics.total_runs) * 100))}%` }} />
                    </div>
                    <span className="w-10 text-right font-semibold text-text">{n}</span>
                  </div>
                ))}
              </div>
            ) : (
              <p className="px-5 py-8 text-center text-sm text-text-muted">Belum ada run untuk agent ini.</p>
            )}
          </Card>
        </div>
      )}
    </div>
  );
}
