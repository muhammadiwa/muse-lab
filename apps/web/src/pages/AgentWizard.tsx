import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowLeft, Check } from "lucide-react";
import { api, type Account, type Agent, type McpServer, type McpTool, type Skill } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, Input, StatusPill } from "../components/ui";

const SECTIONS = [
  { id: "wiz-sec-identitas", label: "Identitas" },
  { id: "wiz-sec-akun", label: "Akun Muse" },
  { id: "wiz-sec-persona", label: "Persona" },
  { id: "wiz-sec-tools", label: "MCP & Skill" },
];

// Role presets mirror the Stitch wizard design. Selecting one fills the
// role_key and the Role / Jabatan field; the agent name stays free text.
const ROLE_PRESETS = [
  "QA", "Manager", "R&D", "Product", "Security",
  "Developer", "Analyst", "Creative", "DevOps", "Support",
];

const APPROVAL_OPTIONS = [
  { value: "never", label: "Langsung jalan", hint: "Tool berjalan tanpa approval dari Anda." },
  { value: "auto", label: "Tanya untuk aksi sensitif", hint: "Hanya tool berisiko high dan critical yang menunggu approval." },
  { value: "always", label: "Selalu tanya", hint: "Semua tool menunggu approval Anda sebelum berjalan." },
];

const selectCls =
  "h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20";

interface ToolOption {
  tool: McpTool;
  serverName: string;
}

function slugify(name: string): string {
  const s = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
  return s || `agent-${Date.now()}`;
}

export function AgentWizard() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [activeSection, setActiveSection] = useState(SECTIONS[0].id);

  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [rolePreset, setRolePreset] = useState("");
  const [desc, setDesc] = useState("");
  const [accountId, setAccountId] = useState("");
  const [provider, setProvider] = useState("mock");
  const [model, setModel] = useState("mock-default");
  const [persona, setPersona] = useState("");
  const [instruction, setInstruction] = useState("");
  const [skillCatalog, setSkillCatalog] = useState<Skill[]>([]);
  const [skillChecked, setSkillChecked] = useState<Record<string, boolean>>({});
  const [toolCatalog, setToolCatalog] = useState<ToolOption[]>([]);
  const [toolSelections, setToolSelections] = useState<Record<string, { enabled: boolean; approval_mode: string }>>({});
  const [defaultApproval, setDefaultApproval] = useState("auto");
  const [errors, setErrors] = useState<Record<string, string | undefined>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [createdAgentId, setCreatedAgentId] = useState("");
  const formRef = useRef<HTMLFormElement>(null);

  useEffect(() => {
    if (!workspace) return;
    api.get<{ accounts: Account[] }>("/accounts").then((r) => setAccounts(r.accounts)).catch(() => setAccounts([]));
    api.get<{ skills: Skill[] }>("/skills")
      .then((r) => setSkillCatalog(r.skills.filter((s) => s.status === "active")))
      .catch(() => setSkillCatalog([]));
    api.get<{ servers: McpServer[] }>("/mcp/servers")
      .then(async (r) => {
        const out: ToolOption[] = [];
        for (const srv of r.servers) {
          try {
            const t = await api.get<{ tools: McpTool[] }>(`/mcp/servers/${srv.id}/tools`);
            for (const tool of t.tools) out.push({ tool, serverName: srv.name });
          } catch { /* server tanpa tools dilewati */ }
        }
        setToolCatalog(out);
      })
      .catch(() => setToolCatalog([]));
  }, [workspace]);

  // Stepper follows the section currently in view while scrolling.
  useEffect(() => {
    const els = SECTIONS.map((s) => document.getElementById(s.id)).filter((el): el is HTMLElement => el !== null);
    if (els.length === 0) return;
    const obs = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) setActiveSection(e.target.id);
      },
      { rootMargin: "-30% 0px -55% 0px" },
    );
    els.forEach((el) => obs.observe(el));
    return () => obs.disconnect();
  }, []);

  function goSection(id: string) {
    setActiveSection(id);
    document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function changeProvider(next: string) {
    setProvider(next);
    setModel(next === "mock" ? "mock-default" : "");
  }

  function pickRolePreset(preset: string) {
    setRolePreset(preset);
    setRole(preset);
  }

  function changeDefaultApproval(mode: string) {
    setDefaultApproval(mode);
    setToolSelections((prev) => {
      const next: typeof prev = {};
      for (const [toolId, sel] of Object.entries(prev)) next[toolId] = { ...sel, approval_mode: mode };
      return next;
    });
  }

  // validate returns field errors; requireFull is true for publish flow.
  function validate(requireFull: boolean): Record<string, string> {
    const errs: Record<string, string> = {};
    if (!name.trim()) errs.name = "Nama agent wajib diisi.";
    const withVersion = requireFull || (persona.trim() !== "" && instruction.trim() !== "");
    if (withVersion && !persona.trim()) errs.persona = "Nama persona wajib diisi.";
    if (withVersion && !instruction.trim()) errs.instruction = "Instruksi persona wajib diisi.";
    if (withVersion && provider === "muse" && !model.trim()) errs.model = "Model key wajib diisi untuk provider muse.";
    return errs;
  }

  function showErrors(errs: Record<string, string>): boolean {
    if (Object.keys(errs).length === 0) return false;
    setErrors(errs);
    const firstField = errs.name ? "wiz-name" : errs.model ? "wiz-model" : errs.persona ? "wiz-persona" : "wiz-instruction";
    const section = SECTIONS.find((s) => document.getElementById(firstField)?.closest(`#${s.id}`)) ?? SECTIONS[0];
    goSection(section.id);
    document.getElementById(firstField)?.focus({ preventScroll: true });
    return true;
  }

  // buildAgent runs identity, version, skill/tool/account bindings, then
  // publish last so a mid-flow failure leaves a recoverable draft instead
  // of a published agent with missing bindings. createdAgentId is kept so
  // a retry after partial failure continues on the detail page instead of
  // creating a duplicate agent.
  async function buildAgent(publishIt: boolean): Promise<string> {
    const agent = await api.post<Agent>("/agents", {
      slug: slugify(name),
      display_name: name.trim(),
      description: desc.trim(),
      role_key: rolePreset || role.trim(),
    });
    setCreatedAgentId(agent.id);

    const withVersion = publishIt || (persona.trim() !== "" && instruction.trim() !== "");
    if (withVersion) {
      const version = await api.post<{ id: string }>(`/agents/${agent.id}/versions`, {
        persona_name: persona.trim(),
        system_instruction: instruction.trim(),
        provider_key: provider,
        model_key: model.trim() || "mock-default",
      });
      const chosenSkills = Object.entries(skillChecked)
        .filter(([, on]) => on)
        .map(([skill_id]) => ({ skill_id, enabled: true }));
      if (chosenSkills.length > 0) {
        await api.put(`/agents/${agent.id}/skills`, { version_id: version.id, skills: chosenSkills });
      }
      const chosenTools = Object.entries(toolSelections)
        .filter(([, sel]) => sel.enabled)
        .map(([tool_id, sel]) => ({ tool_id, approval_mode: sel.approval_mode, enabled: true }));
      if (chosenTools.length > 0) {
        await api.put(`/agents/${agent.id}/tools`, { version_id: version.id, tools: chosenTools });
      }
      if (accountId) {
        await api.put(`/agents/${agent.id}/accounts`, { bindings: [{ account_id: accountId, role: "primary", priority: 0 }] });
      }
      if (publishIt) {
        await api.post(`/agents/${agent.id}/publish`, { version_id: version.id });
      }
    }
    return agent.id;
  }

  async function saveDraft() {
    setError("");
    if (showErrors(validate(false))) return;
    setBusy("draft");
    try {
      const id = await buildAgent(false);
      navigate(`/agents/${id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan draft");
    } finally {
      setBusy("");
    }
  }

  async function createAndConnect(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    if (createdAgentId) {
      navigate(`/agents/${createdAgentId}`);
      return;
    }
    if (showErrors(validate(true))) return;
    setBusy("connect");
    try {
      await buildAgent(true);
      navigate("/agents");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat agent");
    } finally {
      setBusy("");
    }
  }

  const ready = Boolean(name.trim() && persona.trim() && instruction.trim() && (provider !== "muse" || model.trim()));
  const selectedTools = toolCatalog.filter((o) => toolSelections[o.tool.id]?.enabled);
  const selectedSkills = skillCatalog.filter((s) => skillChecked[s.id]);
  const selectedAccount = accounts.find((a) => a.id === accountId);

  return (
    <div>
      <button type="button" onClick={() => navigate("/agents")} className="mb-4 flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-text-muted hover:text-text">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen Agent
      </button>
      <div className="mb-4 flex items-start justify-between gap-4">
        <div>
          <h1 className="text-2xl font-extrabold tracking-tight text-text">Buat Muse Agent Baru</h1>
          <p className="mt-1 text-sm text-text-muted">Konfigurasikan identitas, binding akun Muse Agent, skill, dan akses MCP tools.</p>
        </div>
        <Button variant="secondary" loading={busy === "draft"} onClick={() => { void saveDraft(); }}>Simpan Draft</Button>
      </div>

      {/* stepper: anchor navigation to each section on this page */}
      <nav aria-label="Langkah pembuatan agent" className="mb-6 grid grid-cols-2 gap-2 lg:grid-cols-4">
        {SECTIONS.map((s, i) => (
          <button key={s.id} type="button" onClick={() => goSection(s.id)} aria-current={activeSection === s.id ? "step" : undefined}
            className={`flex cursor-pointer items-center gap-2.5 rounded-lg border px-3.5 py-2.5 text-left transition-colors ${activeSection === s.id ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted"}`}>
            <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[12px] font-bold ${activeSection === s.id ? "bg-brand-700 text-white" : "bg-surface-muted text-text-muted"}`}>{i + 1}</span>
            <span className={`text-[13px] font-semibold ${activeSection === s.id ? "text-brand-800" : "text-text"}`}>{s.label}</span>
          </button>
        ))}
      </nav>

      {error && (
        <Card className="mb-4 border-danger/30 bg-danger/5">
          <p className="text-sm text-danger">{error}</p>
          {createdAgentId && (
            <p className="mt-2 text-[13px] text-text">
              Agent sudah terbuat sebagai draft. Lengkapi sisanya dari halaman detail, perubahan tidak perlu diulang dari awal.{" "}
              <button type="button" onClick={() => navigate(`/agents/${createdAgentId}`)} className="cursor-pointer font-semibold text-brand-700 underline hover:text-brand-800">
                Lanjutkan di halaman detail
              </button>
            </p>
          )}
        </Card>
      )}

      <div className="grid gap-6 lg:grid-cols-3">
        <form ref={formRef} noValidate onSubmit={(e) => { void createAndConnect(e); }} className="space-y-6 lg:col-span-2">
          <section id="wiz-sec-identitas" className="scroll-mt-24">
            <Card className="space-y-4">
              <h2 className="text-[15px] font-bold text-text">1. Identitas &amp; Role</h2>
              <div>
                <p className="mb-2 text-[13px] font-semibold text-text">Pilih Role</p>
                <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="Preset role">
                  {ROLE_PRESETS.map((r) => (
                    <button key={r} type="button" role="radio" aria-checked={rolePreset === r} onClick={() => pickRolePreset(r)}
                      className={`cursor-pointer rounded-full border px-3.5 py-1.5 text-[13px] font-semibold transition-colors ${rolePreset === r ? "border-brand-700 bg-brand-700 text-white" : "border-border bg-surface text-text hover:bg-surface-muted"}`}>
                      {r}
                    </button>
                  ))}
                </div>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <Input id="wiz-name" label="Nama Agent" value={name} error={errors.name}
                  onChange={(v) => { setName(v); setErrors((p) => ({ ...p, name: undefined })); }}
                  placeholder="Security Auditor" />
                <Input id="wiz-role" label="Role / Jabatan" value={role}
                  onChange={(v) => { setRole(v); if (v !== rolePreset) setRolePreset(""); }}
                  placeholder="Compliance & Policy Guard" />
              </div>
              <Input id="wiz-desc" label="Deskripsi" value={desc} onChange={setDesc}
                placeholder="Audit setiap perubahan konfigurasi sebelum dieksekusi agent lain." />
            </Card>
          </section>

          <section id="wiz-sec-akun" className="scroll-mt-24">
            <Card className="space-y-4">
              <h2 className="text-[15px] font-bold text-text">2. Akun Muse Agent &amp; Provider</h2>
              {accounts.length === 0 ? (
                <div className="rounded-lg bg-surface-muted p-3.5 text-[13px] text-text-muted">
                  Belum ada akun Muse di workspace.{" "}
                  <button type="button" onClick={() => navigate("/accounts")} className="cursor-pointer font-semibold text-brand-700 underline hover:text-brand-800">
                    Hubungkan akun Muse dulu
                  </button>{" "}
                  atau buat agent tanpa binding akun, akun dapat diikat belakangan dari halaman detail.
                </div>
              ) : (
                <div>
                  <label htmlFor="wiz-account" className="mb-0.5 block text-[13px] font-semibold text-text">Akun Muse Agent</label>
                  <select id="wiz-account" value={accountId} onChange={(e) => setAccountId(e.target.value)} className={selectCls}>
                    <option value="">Tanpa binding akun (opsional)</option>
                    {accounts.map((a) => (
                      <option key={a.id} value={a.id}>
                        {a.label}{a.email ? ` · ${a.email}` : ""} ({a.connection_status}{a.bound_count > 0 ? `, ${a.bound_count} agent terikat` : ""})
                      </option>
                    ))}
                  </select>
                </div>
              )}
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label htmlFor="wiz-provider" className="mb-0.5 block text-[13px] font-semibold text-text">Provider Eksekusi</label>
                  <select id="wiz-provider" value={provider} onChange={(e) => changeProvider(e.target.value)} className={selectCls}>
                    <option value="mock">mock (lokal, untuk pengujian)</option>
                    <option value="muse">muse (akun Muse terhubung)</option>
                  </select>
                </div>
                <Input id="wiz-model" label="Model key" value={model} error={errors.model}
                  onChange={(v) => { setModel(v); setErrors((p) => ({ ...p, model: undefined })); }}
                  placeholder={provider === "mock" ? "mock-default" : "mis. claude-sonnet"} />
              </div>
              <p className="text-[12px] text-text-muted">Provider muse mengeksekusi lewat akun Muse yang diikat ke agent ini. Provider mock hanya untuk pengujian lokal dan tidak memakai akun.</p>
            </Card>
          </section>

          <section id="wiz-sec-persona" className="scroll-mt-24">
            <Card className="space-y-4">
              <h2 className="text-[15px] font-bold text-text">3. Persona</h2>
              <Input id="wiz-persona" label="Nama Persona" value={persona} error={errors.persona}
                onChange={(v) => { setPersona(v); setErrors((p) => ({ ...p, persona: undefined })); }}
                placeholder="Manager" />
              <div>
                <label htmlFor="wiz-instruction" className="mb-0.5 block text-[13px] font-semibold text-text">Instruksi Persona</label>
                <textarea id="wiz-instruction" value={instruction}
                  onChange={(e) => { setInstruction(e.target.value); setErrors((p) => ({ ...p, instruction: undefined })); }}
                  rows={5} placeholder="Kamu adalah coordinator yang mendelegasikan tugas ke agent lain dan memeriksa hasilnya sebelum melapor."
                  aria-invalid={errors.instruction ? true : undefined}
                  aria-describedby={errors.instruction ? "wiz-instruction-error" : undefined}
                  className={`w-full rounded-md border bg-surface px-3.5 py-2.5 text-sm text-text focus:outline-none focus:ring-2 ${errors.instruction ? "border-danger focus:ring-danger/30" : "border-border hover:border-brand-700/40 focus:border-brand-700 focus:ring-brand-700/20"}`} />
                {errors.instruction && <p id="wiz-instruction-error" className="mt-1 text-xs text-danger">{errors.instruction}</p>}
              </div>
            </Card>
          </section>

          <section id="wiz-sec-tools" className="scroll-mt-24">
            <Card className="space-y-5">
              <h2 className="text-[15px] font-bold text-text">4. MCP Tools, Skills &amp; Approval</h2>

              <div>
                <p className="text-[13px] font-semibold text-text">Mode approval default</p>
                <p className="mt-0.5 text-[12px] text-text-muted">Berlaku untuk tool yang Anda pilih di bawah. Mode per tool tetap bisa diubah sendiri.</p>
                <div className="mt-2.5 space-y-2" role="radiogroup" aria-label="Mode approval default">
                  {APPROVAL_OPTIONS.map((o) => (
                    <label key={o.value} className={`flex cursor-pointer items-start gap-2.5 rounded-lg border px-3.5 py-2.5 ${defaultApproval === o.value ? "border-brand-700 bg-brand-50" : "border-border hover:bg-surface-muted"}`}>
                      <input type="radio" name="wiz-approval-default" value={o.value} checked={defaultApproval === o.value}
                        onChange={() => changeDefaultApproval(o.value)}
                        className="mt-0.5 h-[18px] w-[18px] shrink-0 cursor-pointer accent-brand-700" />
                      <span>
                        <span className="block text-[13px] font-semibold text-text">{o.label}</span>
                        <span className="block text-[12px] text-text-muted">{o.hint}</span>
                      </span>
                    </label>
                  ))}
                </div>
              </div>

              <div>
                <p className="mb-2 text-[13px] font-semibold text-text">MCP Tools</p>
                {toolCatalog.length === 0 ? (
                  <p className="text-[13px] text-text-muted">Belum ada MCP tool di workspace. Tool dapat diikat belakangan dari tab MCP Tools di halaman detail agent.</p>
                ) : (
                  <div className="space-y-2">
                    {toolCatalog.map(({ tool, serverName }) => {
                      const sel = toolSelections[tool.id] ?? { enabled: false, approval_mode: defaultApproval };
                      return (
                        <div key={tool.id} className={`flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 ${sel.enabled ? "border-brand-700/50 bg-brand-50/50" : "border-border"}`}>
                          <Checkbox id={`wiz-tool-${tool.id}`} checked={sel.enabled} disabled={!tool.enabled}
                            onChange={(on) => setToolSelections((prev) => ({ ...prev, [tool.id]: { ...sel, enabled: on } }))}>
                            <span className="font-semibold text-text">{tool.tool_name}</span>
                            <span className="text-text-muted"> — {serverName} · risk {tool.risk_level}{tool.enabled ? "" : " · nonaktif"}</span>
                          </Checkbox>
                          <select aria-label={`Mode approval ${tool.tool_name}`} value={sel.approval_mode} disabled={!sel.enabled}
                            onChange={(e) => setToolSelections((prev) => ({ ...prev, [tool.id]: { ...sel, approval_mode: e.target.value } }))}
                            className="cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] focus:outline-none focus:ring-2 focus:ring-brand-700/30 disabled:cursor-not-allowed disabled:opacity-50">
                            {APPROVAL_OPTIONS.map((o) => <option key={o.value} value={o.value}>{o.label} ({o.value})</option>)}
                          </select>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>

              <div>
                <p className="mb-2 text-[13px] font-semibold text-text">Skills</p>
                {skillCatalog.length === 0 ? (
                  <p className="text-[13px] text-text-muted">Belum ada skill aktif di workspace. Skill dapat diikat belakangan dari halaman detail agent.</p>
                ) : (
                  <div className="space-y-2.5">
                    {skillCatalog.map((s) => (
                      <Checkbox key={s.id} id={`wiz-skill-${s.id}`} checked={Boolean(skillChecked[s.id])}
                        onChange={(on) => setSkillChecked((prev) => ({ ...prev, [s.id]: on }))}>
                        <span className="font-semibold text-text">{s.name}</span>
                        <span className="text-text-muted"> — {s.slug}{s.description ? ` · ${s.description}` : ""}</span>
                      </Checkbox>
                    ))}
                  </div>
                )}
              </div>
            </Card>
          </section>

          <div className="flex gap-2">
            <Button variant="secondary" onClick={() => navigate("/agents")}>Batal</Button>
            <Button type="submit" loading={busy === "connect"} className="flex-1">
              <Check className="h-4 w-4" /> {createdAgentId ? "Lanjutkan ke Halaman Detail" : "Buat & Hubungkan Agent"}
            </Button>
          </div>
        </form>

        {/* live preview */}
        <div>
          <Card className="sticky top-20">
            <h3 className="text-[11px] font-bold uppercase tracking-wider text-text-muted">Live Preview</h3>
            <div className="mt-4 flex items-center gap-3">
              <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-brand-100 text-lg font-bold text-brand-800">{(name.trim() || "A").slice(0, 1).toUpperCase()}</span>
              <div className="min-w-0">
                <p className="truncate font-bold text-text">{name.trim() || "Nama Agent"}</p>
                <StatusPill status={ready ? "ready" : "draft"} />
              </div>
            </div>
            <p className="mt-3 text-[13px] text-text-muted">{role.trim() || "Role / jabatan"}</p>
            <div className="mt-4 space-y-2 rounded-lg bg-surface-muted p-3 text-[13px]">
              <div className="flex justify-between gap-3"><span className="text-text-muted">Akun Muse</span><span className="font-semibold text-text">{selectedAccount ? selectedAccount.label : "belum dipilih"}</span></div>
              <div className="flex justify-between gap-3"><span className="text-text-muted">Provider</span><span className="font-semibold text-text">{provider} · {model.trim() || "—"}</span></div>
              <div className="flex justify-between gap-3"><span className="text-text-muted">Persona</span><span className="font-semibold text-text">{persona.trim() || "—"}</span></div>
              <div className="flex justify-between gap-3"><span className="text-text-muted">Approval default</span><span className="font-semibold text-text">{APPROVAL_OPTIONS.find((o) => o.value === defaultApproval)?.label ?? defaultApproval}</span></div>
            </div>
            {(selectedTools.length > 0 || selectedSkills.length > 0) && (
              <div className="mt-3 flex flex-wrap gap-1.5">
                {selectedTools.map((o) => (
                  <span key={o.tool.id} className="rounded-full bg-brand-100 px-2.5 py-0.5 text-[11px] font-semibold text-brand-800">{o.tool.tool_name}</span>
                ))}
                {selectedSkills.map((s) => (
                  <span key={s.id} className="rounded-full bg-brand-100 px-2.5 py-0.5 text-[11px] font-semibold text-brand-800">Skill: {s.name}</span>
                ))}
              </div>
            )}
          </Card>
        </div>
      </div>
    </div>
  );
}


