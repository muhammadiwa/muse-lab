import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, type Agent, type Room } from "../lib/api";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Input } from "../components/ui";
import { MemberPicker, loadAgentCatalog, type MemberRole } from "./Rooms";

export function RoomsNew() {
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<"private" | "workspace">("private");
  const [workflowMode, setWorkflowMode] = useState("parallel");
  const [catalog, setCatalog] = useState<Agent[]>([]);
  const [selected, setSelected] = useState<Record<string, MemberRole>>({});
  const [brief, setBrief] = useState("");
  const [maxHops, setMaxHops] = useState("4");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    loadAgentCatalog().then(setCatalog);
  }, []);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError("Nama room wajib diisi.");
      return;
    }
    const hops = Number.parseInt(maxHops, 10);
    if (!Number.isInteger(hops) || hops < 1 || hops > 20) {
      setError("Batas hop antar agent harus bilangan 1 sampai 20.");
      return;
    }
    setSaving(true);
    setError("");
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

  return (
    <div className="mx-auto max-w-3xl">
      <PageHeader
        title="Buat Multi-Agent Room"
        description="Atur identitas, peserta, dan guardrails room. Room langsung terbuka setelah dibuat."
      />
      <form onSubmit={submit} className="space-y-5">
        <Card>
          <h2 className="mb-4 text-[15px] font-bold text-text">1. Identitas &amp; Tujuan Room</h2>
          <div className="space-y-4">
            <Input id="room-name" label="Nama Room" value={name} onChange={setName} placeholder="Launch Campaign Q1" required />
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
              <label htmlFor="room-workflow" className="mb-0.5 block text-[13px] font-semibold text-text">Mode Orkestrasi</label>
              <select
                id="room-workflow"
                value={workflowMode}
                onChange={(e) => setWorkflowMode(e.target.value)}
                className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
              >
                <option value="parallel">Paralel — semua agent target berjalan bersamaan</option>
                <option value="sequential_review">Review berurutan — agent berikutnya me-review hasil sebelumnya</option>
                <option value="a2a_relay">A2A relay — hasil agent diteruskan antar-agent</option>
              </select>
              <p className="mt-1 text-[12px] text-text-muted">
                Mode ini menjadi default composer room dan bisa diubah per pesan saat mengirim.
              </p>
            </div>
            <div>
              <label htmlFor="room-visibility" className="mb-0.5 block text-[13px] font-semibold text-text">Visibilitas</label>
              <select
                id="room-visibility"
                value={visibility}
                onChange={(e) => setVisibility(e.target.value as "private" | "workspace")}
                className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
              >
                <option value="private">Privat — hanya anggota room</option>
                <option value="workspace">Workspace — terlihat semua member workspace</option>
              </select>
            </div>
          </div>
        </Card>

        <Card>
          <h2 className="mb-1 text-[15px] font-bold text-text">2. Peserta Muse Agents</h2>
          <p className="mb-4 text-[13px] text-text-muted">
            Agent yang dicentang menjadi anggota aktif dan bisa disebut dengan @slug di room.
          </p>
          <MemberPicker catalog={catalog} selected={selected} onChange={setSelected} />
        </Card>

        <Card>
          <h2 className="mb-4 text-[15px] font-bold text-text">3. Shared Context &amp; Guardrails</h2>
          <div className="space-y-4">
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
          </div>
        </Card>

        {error && <p className="rounded-lg bg-danger/5 px-4 py-3 text-sm text-danger">{error}</p>}

        <div className="flex flex-wrap items-center justify-end gap-2 pb-4">
          <Button variant="secondary" onClick={() => navigate("/rooms")}>Batal</Button>
          <Button type="submit" loading={saving}>Buat &amp; Buka Room</Button>
        </div>
      </form>
    </div>
  );
}
