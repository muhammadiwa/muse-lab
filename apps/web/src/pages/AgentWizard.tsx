import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowLeft, Check } from "lucide-react";
import { api, type Account, type Agent, type McpServer, type McpTool, type Skill } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, Input, StatusPill } from "../components/ui";

// True wizard: exactly one step is rendered at a time. Step 1 identity,
// step 2 Muse account binding plus persona instruction, step 3 MCP tools,
// skills, and approval modes. Production agents always execute through the
// muse provider on a bound Muse account, so there is no provider or model
// choice to make here.
const STEPS = [
  { key: "identitas", label: "Identitas" },
  { key: "akun", label: "Akun Muse & Persona" },
  { key: "tools", label: "MCP, Skill & Approval" },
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
  const [stepIdx, setStepIdx] = useState(0);

  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [desc, setDesc] = useState("");
  const [accountId, setAccountId] = useState("");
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

  useEffect(() => {
    if (!workspace) return;
    api.get<{ accounts: Account[] }>("/accounts?per_page=100").then((r) => setAccounts(r.accounts)).catch(() => setAccounts([]));
    api.get<{ skills: Skill[] }>("/skills?per_page=100")
      .then((r) => setSkillCatalog(r.skills.filter((s) => s.status === "active")))
      .catch(() => setSkillCatalog([]));
    api.get<{ servers: McpServer[] }>("/mcp/servers?per_page=100")
      .then(async (r) => {
        const out: ToolOption[] = [];
        for (const srv of r.servers) {
          try {
            const t = await api.get<{ tools: McpTool[] }>(`/mcp/servers/${srv.id}/tools?per_page=100`);
            for (const tool of t.tools) out.push({ tool, serverName: srv.name });
          } catch { /* server tanpa tools dilewati */ }
        }
        setToolCatalog(out);
      })
      .catch(() => setToolCatalog([]));
  }, [workspace]);

  function changeDefaultApproval(mode: string) {
    setDefaultApproval(mode);
    setToolSelections((prev) => {
      const next: typeof prev = {};
      for (const [toolId, sel] of Object.entries(prev)) next[toolId] = { ...sel, approval_mode: mode };
      return next;
    });
  }

  // Field errors per step. Step 0 needs the agent name, step 1 needs the
  // persona instruction when a version must be created.
  function stepErrors(idx: number, requireInstruction: boolean): Record<string, string> {
    const errs: Record<string, string> = {};
    if (idx === 0 && !name.trim()) errs.name = "Nama agent wajib diisi.";
    if (idx === 1 && requireInstruction && !instruction.trim()) errs.instruction = "Instruksi persona wajib diisi.";
    return errs;
  }

  function focusField(field: string) {
    document.getElementById(field)?.focus();
  }

  function nextStep() {
    const errs = stepErrors(stepIdx, true);
    if (Object.keys(errs).length > 0) {
      setErrors(errs);
      focusField(errs.name ? "wiz-name" : "wiz-instruction");
      return;
    }
    setStepIdx((i) => Math.min(i + 1, STEPS.length - 1));
  }

  function goStep(idx: number) {
    setStepIdx(idx);
    setError("");
  }

  // buildAgent runs identity, version, skill/tool/account bindings, then
  // publish last so a mid-flow failure leaves a recoverable draft instead
  // of a published agent with missing bindings. createdAgentId is kept so
  // a retry after partial failure continues on the detail page instead of
  // creating a duplicate agent. The persona name is the agent name; there
  // is no separate persona naming step.
  async function buildAgent(publishIt: boolean): Promise<string> {
    const agent = await api.post<Agent>("/agents", {
      slug: slugify(name),
      display_name: name.trim(),
      description: desc.trim(),
      role_key: role.trim(),
    });
    setCreatedAgentId(agent.id);

    const withVersion = publishIt || instruction.trim() !== "";
    if (withVersion) {
      const version = await api.post<{ id: string }>(`/agents/${agent.id}/versions`, {
        persona_name: name.trim(),
        system_instruction: instruction.trim(),
        provider_key: "muse",
        model_key: "muse-default",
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
    const errs = stepErrors(0, false);
    if (Object.keys(errs).length > 0) {
      setErrors(errs);
      goStep(0);
      focusField("wiz-name");
      return;
    }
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

  // No type=submit button is ever rendered in the footer: the last-step
  // action is a plain button, and form submission (Enter key) routes to
  // nextStep or createAndConnect depending on the current step.
  async function createAndConnect() {
    setError("");
    if (createdAgentId) {
      navigate(`/agents/${createdAgentId}`);
      return;
    }
    for (let i = 0; i < STEPS.length; i++) {
      const errs = stepErrors(i, true);
      if (Object.keys(errs).length > 0) {
        setErrors(errs);
        setStepIdx(i);
        focusField(errs.name ? "wiz-name" : "wiz-instruction");
        return;
      }
    }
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

  const ready = Boolean(name.trim() && instruction.trim());
  const selectedTools = toolCatalog.filter((o) => toolSelections[o.tool.id]?.enabled);
  const selectedSkills = skillCatalog.filter((s) => skillChecked[s.id]);
  const selectedAccount = accounts.find((a) => a.id === accountId);
  const isLastStep = stepIdx === STEPS.length - 1;

  return (
    <div>
      <button type="button" onClick={() => navigate("/agents")} className="mb-4 flex min-h-[44px] md:min-h-0 cursor-pointer items-center gap-1 pr-2 text-[13px] font-semibold text-text-muted hover:text-text">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen Agent
      </button>
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-extrabold tracking-tight text-text">Buat Muse Agent Baru</h1>
          <p className="mt-1 text-sm text-text-muted">Konfigurasikan identitas, binding akun Muse Agent, skill, dan akses MCP tools.</p>
        </div>
        <Button variant="secondary" loading={busy === "draft"} onClick={() => { void saveDraft(); }}>Simpan Draft</Button>
      </div>

      {/* stepper: jump between steps; only the active step is rendered */}
      <nav aria-label="Langkah pembuatan agent" className="mb-6 grid grid-cols-3 gap-2">
        {STEPS.map((s, i) => (
          <button key={s.key} type="button" onClick={() => goStep(i)} aria-current={stepIdx === i ? "step" : undefined}
            className={`flex min-h-[44px] cursor-pointer items-center gap-2.5 rounded-lg border px-3.5 py-2.5 text-left transition-colors ${stepIdx === i ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted"}`}>
            <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[12px] font-bold ${stepIdx === i ? "bg-brand-700 text-white" : i < stepIdx ? "bg-brand-100 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
              {i < stepIdx ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : i + 1}
            </span>
            <span className={`text-[13px] font-semibold ${stepIdx === i ? "text-brand-800" : "text-text max-[479px]:hidden"}`}>{s.label}</span>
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

      <div className="grid gap-6 xl:grid-cols-3">
        <form noValidate onSubmit={(e) => { e.preventDefault(); if (!isLastStep) nextStep(); else { void createAndConnect(); } }} className="min-w-0 space-y-6 xl:col-span-2">
          {stepIdx === 0 && (
            <Card className="space-y-4">
              <h2 className="text-[15px] font-bold text-text">Identitas Agent</h2>
              <div className="grid gap-4 sm:grid-cols-2">
                <Input id="wiz-name" label="Nama Agent" value={name} error={errors.name}
                  onChange={(v) => { setName(v); setErrors((p) => ({ ...p, name: undefined })); }}
                  placeholder="Security Auditor" />
                <Input id="wiz-role" label="Role / Jabatan" value={role} onChange={setRole}
                  placeholder="Compliance & Policy Guard" />
              </div>
              <Input id="wiz-desc" label="Deskripsi" value={desc} onChange={setDesc}
                placeholder="Audit setiap perubahan konfigurasi sebelum dieksekusi agent lain." />
            </Card>
          )}

          {stepIdx === 1 && (
            <Card className="space-y-4">
              <h2 className="text-[15px] font-bold text-text">Akun Muse &amp; Persona</h2>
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
              <div>
                <label htmlFor="wiz-instruction" className="mb-0.5 block text-[13px] font-semibold text-text">Instruksi Persona</label>
                <p className="mb-1.5 text-[12px] text-text-muted">Instruksi ini menjadi system prompt saat agent dijalankan. Nama persona mengikuti nama agent.</p>
                <textarea id="wiz-instruction" value={instruction}
                  onChange={(e) => { setInstruction(e.target.value); setErrors((p) => ({ ...p, instruction: undefined })); }}
                  rows={6} placeholder="Kamu adalah coordinator yang mendelegasikan tugas ke agent lain dan memeriksa hasilnya sebelum melapor."
                  aria-invalid={errors.instruction ? true : undefined}
                  aria-describedby={errors.instruction ? "wiz-instruction-error" : undefined}
                  className={`w-full rounded-md border bg-surface px-3.5 py-2.5 text-sm text-text focus:outline-none focus:ring-2 ${errors.instruction ? "border-danger focus:ring-danger/30" : "border-border hover:border-brand-700/40 focus:border-brand-700 focus:ring-brand-700/20"}`} />
                {errors.instruction && <p id="wiz-instruction-error" className="mt-1 text-xs text-danger">{errors.instruction}</p>}
              </div>
            </Card>
          )}

          {stepIdx === 2 && (
            <Card className="space-y-5">
              <h2 className="text-[15px] font-bold text-text">MCP Tools, Skills &amp; Approval</h2>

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
          )}

          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => navigate("/agents")}>Batal</Button>
            <div className="flex flex-1 flex-wrap justify-end gap-2">
              {stepIdx > 0 && (
                <Button variant="secondary" onClick={() => goStep(stepIdx - 1)}>Kembali</Button>
              )}
              {!isLastStep ? (
                <Button onClick={nextStep}>Berikutnya</Button>
              ) : (
                <Button loading={busy === "connect"} onClick={() => { void createAndConnect(); }}>
                  <Check className="h-4 w-4" /> {createdAgentId ? "Lanjutkan ke Halaman Detail" : "Buat & Hubungkan Agent"}
                </Button>
              )}
            </div>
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
              <div className="flex justify-between gap-3"><span className="text-text-muted">Persona</span><span className="font-semibold text-text">{name.trim() || "—"}</span></div>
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

