import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowLeft, Check } from "lucide-react";
import { api, type Agent, type Room } from "../lib/api";
import { Button, Card, Input } from "../components/ui";
import { MemberPicker, loadAgentCatalog, type MemberRole } from "./Rooms";

// True wizard: exactly one step is rendered at a time (same pattern as
// AgentWizard). Step 1 identity + orchestration mode, step 2 members,
// step 3 shared context. A live summary rail stays visible on wide
// screens so the layout fills the workspace instead of centering a
// narrow column with empty sides.
const STEPS = [
  { key: "identity", label: "Identitas & Tujuan" },
  { key: "members", label: "Peserta Agent" },
  { key: "context", label: "Konteks & Ringkasan" },
] as const;

const WORKFLOW_MODES = [
  { value: "parallel", title: "Paralel", desc: "Semua agent target berjalan bersamaan." },
  { value: "sequential_review", title: "Review Berurutan", desc: "Agent berikutnya me-review hasil agent sebelumnya." },
  { value: "a2a_relay", title: "A2A Relay", desc: "Hasil agent diteruskan antar-agent secara berantai." },
] as const;

const VISIBILITY_OPTIONS = [
  { value: "private", title: "Privat", desc: "Hanya anggota room yang bisa melihat room ini." },
  { value: "workspace", title: "Workspace", desc: "Semua member workspace bisa melihat room ini." },
] as const;

export function RoomsNew() {
  const navigate = useNavigate();
  const [stepIdx, setStepIdx] = useState(0);
  const [name, setName] = useState("");
  const [nameError, setNameError] = useState<string | undefined>(undefined);
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<"private" | "workspace">("private");
  const [workflowMode, setWorkflowMode] = useState<string>("parallel");
  const [catalog, setCatalog] = useState<Agent[]>([]);
  const [selected, setSelected] = useState<Record<string, MemberRole>>({});
  const [pickerQuery, setPickerQuery] = useState("");
  const [brief, setBrief] = useState("");
  const [maxHops, setMaxHops] = useState("4");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    loadAgentCatalog().then(setCatalog);
  }, []);

  const isLastStep = stepIdx === STEPS.length - 1;
  const selectedIds = Object.keys(selected);
  const selectedCount = selectedIds.length;
  const filteredCatalog = useMemo(() => {
    const q = pickerQuery.trim().toLowerCase();
    if (!q) return catalog;
    return catalog.filter(
      (a) => a.display_name.toLowerCase().includes(q) || a.slug.toLowerCase().includes(q),
    );
  }, [catalog, pickerQuery]);
  const selectedNames = useMemo(
    () =>
      selectedIds.map((id) => catalog.find((a) => a.id === id)?.display_name ?? "…"),
    [selectedIds, catalog],
  );

  function nextStep() {
    if (stepIdx === 0 && !name.trim()) {
      setNameError("Nama room wajib diisi.");
      document.getElementById("room-name")?.focus();
      return;
    }
    setError("");
    setStepIdx((i) => Math.min(i + 1, STEPS.length - 1));
  }

  function goStep(idx: number) {
    setStepIdx(idx);
    setError("");
  }

  async function create() {
    setError("");
    if (!name.trim()) {
      setNameError("Nama room wajib diisi.");
      setStepIdx(0);
      return;
    }
    let hops = 4;
    if (workflowMode === "a2a_relay") {
      const parsed = Number.parseInt(maxHops, 10);
      if (!Number.isInteger(parsed) || parsed < 1 || parsed > 20) {
        setError("Batas hop antar agent harus bilangan 1 sampai 20.");
        document.getElementById("room-max-hops")?.focus();
        return;
      }
      hops = parsed;
    }
    setSaving(true);
    try {
      const settings: Record<string, unknown> = { max_hops: hops, workflow_mode: workflowMode };
      if (brief.trim()) settings.brief = brief.trim();
      const room = await api.post<Room>("/rooms", {
        name: name.trim(),
        description: description.trim() || undefined,
        visibility,
        settings,
        member_agent_ids: Object.keys(selected),
      });
      const needsRoles = Object.entries(selected).some(([, role]) => role !== "member");
      if (needsRoles) {
        await api.put(`/rooms/${room.id}/members`, {
          members: Object.entries(selected).map(([agent_id, role]) => ({ agent_id, role })),
        });
      }
      navigate(`/rooms/${room.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat room");
    } finally {
      setSaving(false);
    }
  }

  const modeMeta = WORKFLOW_MODES.find((m) => m.value === workflowMode);
  const visibilityMeta = VISIBILITY_OPTIONS.find((v) => v.value === visibility);

  return (
    <div className="mx-auto w-full max-w-[1400px]">
      <button type="button" onClick={() => navigate("/rooms")} className="mb-4 flex cursor-pointer items-center gap-1 text-[13px] font-semibold text-text-muted hover:text-text">
        <ArrowLeft className="h-4 w-4" aria-hidden="true" /> Kembali ke daftar room
      </button>
      <div className="mb-6">
        <h1 className="text-2xl font-extrabold tracking-tight text-text">Buat Multi-Agent Room</h1>
        <p className="mt-1 text-sm text-text-muted">Atur identitas, peserta, dan guardrails room. Room langsung terbuka setelah dibuat.</p>
      </div>

      {/* stepper: jump between steps; only the active step is rendered */}
      <nav aria-label="Langkah pembuatan room" className="mb-6 grid grid-cols-3 gap-2">
        {STEPS.map((s, i) => (
          <button key={s.key} type="button" onClick={() => goStep(i)} aria-current={stepIdx === i ? "step" : undefined}
            className={`flex cursor-pointer items-center gap-2.5 rounded-lg border px-3.5 py-2.5 text-left transition-colors ${stepIdx === i ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted"}`}>
            <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[12px] font-bold ${stepIdx === i ? "bg-brand-700 text-white" : i < stepIdx ? "bg-brand-100 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
              {i < stepIdx ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : i + 1}
            </span>
            <span className={`text-[13px] font-semibold ${stepIdx === i ? "text-brand-800" : "text-text"}`}>{s.label}</span>
          </button>
        ))}
      </nav>

      {error && (
        <Card className="mb-4 border-danger/30 bg-danger/5">
          <p className="text-sm text-danger">{error}</p>
        </Card>
      )}

      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_340px]">
        <form noValidate onSubmit={(e) => { e.preventDefault(); if (!isLastStep) nextStep(); else { void create(); } }} className="min-w-0">
        {stepIdx === 0 && (
          <Card className="space-y-4">
            <h2 className="text-[15px] font-bold text-text">Identitas &amp; Tujuan</h2>
            <Input id="room-name" label="Nama Room" value={name} error={nameError}
              onChange={(v) => { setName(v); setNameError(undefined); }}
              placeholder="Launch Campaign Q1" required />
            <div>
              <label htmlFor="room-desc" className="mb-0.5 block text-[13px] font-semibold text-text">
                Tujuan Kolaborasi
              </label>
              <textarea
                id="room-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                rows={3}
                placeholder="Koordinasikan riset, produksi, dan QA konten dalam satu room…"
                className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
            </div>
            <div>
              <span className="mb-1.5 block text-[13px] font-semibold text-text" id="room-visibility-label">Visibilitas</span>
              <div role="radiogroup" aria-labelledby="room-visibility-label" className="flex rounded-lg border border-border bg-surface-muted p-1 sm:max-w-md">
                {VISIBILITY_OPTIONS.map((v) => (
                  <button
                    key={v.value}
                    type="button"
                    role="radio"
                    aria-checked={visibility === v.value}
                    onClick={() => setVisibility(v.value)}
                    className={`flex-1 cursor-pointer rounded-md px-3 py-2 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${visibility === v.value ? "bg-surface text-brand-800 shadow-sm ring-1 ring-brand-700/30" : "text-text-muted hover:text-text"}`}
                  >
                    {v.title}
                  </button>
                ))}
              </div>
              <p className="mt-1 text-[12px] text-text-muted">{visibilityMeta?.desc}</p>
            </div>
            <div>
              <span className="mb-1.5 block text-[13px] font-semibold text-text" id="room-workflow-label">Mode Orkestrasi</span>
              <div role="radiogroup" aria-labelledby="room-workflow-label" className="grid gap-2 sm:grid-cols-3">
                {WORKFLOW_MODES.map((m) => {
                  const active = workflowMode === m.value;
                  return (
                    <button
                      key={m.value}
                      type="button"
                      role="radio"
                      aria-checked={active}
                      onClick={() => setWorkflowMode(m.value)}
                      className={`flex w-full cursor-pointer items-start gap-3 rounded-lg border px-3.5 py-3 text-left transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${active ? "border-brand-700 bg-brand-50" : "border-border bg-surface hover:bg-surface-muted"}`}
                    >
                      <span className={`mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border ${active ? "border-brand-700" : "border-border"}`} aria-hidden="true">
                        {active && <span className="h-2 w-2 rounded-full bg-brand-700" />}
                      </span>
                      <span>
                        <span className="block text-[13px] font-bold text-text">{m.title}</span>
                        <span className="block text-[12px] text-text-muted">{m.desc}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
              <p className="mt-1 text-[12px] text-text-muted">
                Mode ini menjadi default composer room dan bisa diubah per pesan saat mengirim.
              </p>
            </div>
          </Card>
        )}

        {stepIdx === 1 && (
          <Card>
            <h2 className="mb-1 text-[15px] font-bold text-text">Peserta Muse Agents</h2>
            <p className="mb-4 text-[13px] text-text-muted">
              Agent yang dicentang menjadi anggota aktif dan bisa disebut dengan @slug di room.
            </p>
            <Input
              id="room-member-search"
              label="Cari agent"
              value={pickerQuery}
              onChange={setPickerQuery}
              placeholder="Ketik nama atau slug agent…"
            />
            <div className="mt-3">
              <MemberPicker catalog={filteredCatalog} selected={selected} onChange={setSelected} />
            </div>
            <p className="mt-3 text-[12px] font-semibold text-text-muted" aria-live="polite">
              {selectedCount === 0
                ? "Belum ada agent dipilih. Room tanpa peserta tetap bisa dibuat, agent ditambahkan belakangan."
                : `${selectedCount} agent dipilih.`}
            </p>
          </Card>
        )}

        {stepIdx === 2 && (
          <Card className="space-y-4">
            <h2 className="text-[15px] font-bold text-text">Konteks &amp; Guardrails</h2>
            <div>
              <label htmlFor="room-brief" className="mb-0.5 block text-[13px] font-semibold text-text">
                Brief Awal &amp; Konteks
              </label>
              <textarea
                id="room-brief"
                value={brief}
                onChange={(e) => setBrief(e.target.value)}
                rows={4}
                placeholder="Tuliskan konteks kolaborasi di room ini — tujuan, batasan, dan output yang diharapkan…"
                className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
              <p className="mt-1 text-[12px] text-text-muted">Brief tersimpan di room dan tampil di panel Info Room.</p>
            </div>
            {workflowMode === "a2a_relay" && (
              <div className="max-w-xs">
                <Input
                  id="room-max-hops"
                  label="Batas Hop Antar Agent"
                  type="number"
                  value={maxHops}
                  onChange={setMaxHops}
                />
                <p className="mt-1 text-[12px] text-text-muted">
                  Jumlah maksimum relay berantai antar-agent di room ini. Default backend: 4.
                </p>
              </div>
            )}
            <p className="text-[12px] text-text-muted">
              Periksa kembali isianmu, lalu klik Buat &amp; Buka Room.
            </p>
          </Card>
        )}

        <div className="mt-5 flex flex-wrap items-center gap-2 pb-4">
          <Button variant="secondary" onClick={() => navigate("/rooms")}>Batal</Button>
          <div className="ml-auto flex gap-2">
            {stepIdx > 0 && (
              <Button variant="ghost" onClick={() => goStep(stepIdx - 1)}>Kembali</Button>
            )}
            {!isLastStep ? (
              <Button onClick={nextStep}>Berikutnya</Button>
            ) : (
              <Button loading={saving} onClick={() => { void create(); }}>Buat &amp; Buka Room</Button>
            )}
          </div>
        </div>
        </form>

        <aside aria-label="Ringkasan room" className="min-w-0 lg:sticky lg:top-24">
          <Card>
            <h2 className="mb-3 text-[15px] font-bold text-text">Ringkasan room</h2>
            <dl className="space-y-2.5 text-[13px]">
              <SummaryRow label="Nama" value={name.trim() || "—"} />
              <SummaryRow label="Tujuan" value={description.trim() || "—"} truncate />
              <SummaryRow label="Visibilitas" value={visibilityMeta?.title ?? "—"} />
              <SummaryRow label="Mode orkestrasi" value={modeMeta?.title ?? "—"} />
              {workflowMode === "a2a_relay" && <SummaryRow label="Batas hop" value={maxHops || "—"} />}
              <div>
                <dt className="text-text-muted">Peserta</dt>
                <dd className="mt-0.5 font-semibold text-text">
                  {selectedCount === 0
                    ? "Belum dipilih"
                    : `${selectedCount} agent: ${selectedNames.slice(0, 3).join(", ")}${selectedCount > 3 ? `, dan ${selectedCount - 3} lainnya` : ""}`}
                </dd>
              </div>
              <SummaryRow label="Brief awal" value={brief.trim() ? "Diisi" : "Tidak diisi"} />
            </dl>
            <p className="mt-4 border-t border-border pt-3 text-[12px] leading-snug text-text-muted">
              Room langsung terbuka setelah dibuat dan bisa diatur ulang dari Pengaturan Room.
            </p>
          </Card>
        </aside>
      </div>
    </div>
  );
}

function SummaryRow({ label, value, truncate = false }: { label: string; value: string; truncate?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="shrink-0 text-text-muted">{label}</dt>
      <dd className={`text-right font-semibold text-text ${truncate ? "line-clamp-2" : ""}`}>{value}</dd>
    </div>
  );
}
