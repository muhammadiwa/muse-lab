import { useCallback, useEffect, useMemo, useState } from "react";
import { Archive, Pencil, Plus, Search, Sparkles } from "lucide-react";
import { api, type PaginationMeta, type Skill } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Input, Modal, Pagination, StatusPill } from "../components/ui";

const PAGE_SIZE = 10;

// Archived skills are excluded by the list endpoint, so there is no
// archived filter to offer.
type StatusFilter = "all" | "draft" | "active";

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

function slugify(name: string): string {
  return name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 64);
}

interface SkillForm {
  name: string;
  slug: string;
  description: string;
  contentRef: string;
  status: string;
  version: string;
}

const EMPTY_FORM: SkillForm = { name: "", slug: "", description: "", contentRef: "", status: "draft", version: "1" };

export function Skills() {
  const { workspace } = useSession();
  const [skills, setSkills] = useState<Skill[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<StatusFilter>("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Skill | null>(null);
  const [form, setForm] = useState<SkillForm>(EMPTY_FORM);
  const [slugTouched, setSlugTouched] = useState(false);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");
  const [archiving, setArchiving] = useState<Skill | null>(null);

  // The list endpoint has no status/search filter, so fetch the largest
  // page the API allows and filter client-side.
  const load = useCallback(() => {
    if (!workspace) return;
    setLoading(true);
    api.get<{ skills: Skill[]; pagination: PaginationMeta }>("/skills?per_page=100")
      .then((r) => { setSkills(r.skills); setTotal(r.pagination.total_items); })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat skill"))
      .finally(() => setLoading(false));
  }, [workspace]);

  useEffect(load, [load]);
  useEffect(() => { setPage(1); }, [filter, query]);

  const counts = useMemo(() => ({
    all: skills.length,
    draft: skills.filter((s) => s.status === "draft").length,
    active: skills.filter((s) => s.status === "active").length,
  }), [skills]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return skills.filter((s) =>
      (filter === "all" || s.status === filter) &&
      (q === "" || s.name.toLowerCase().includes(q) || s.slug.includes(q) || (s.description ?? "").toLowerCase().includes(q)));
  }, [skills, filter, query]);

  const pageCount = Math.max(1, Math.ceil(visible.length / PAGE_SIZE));
  const pageItems = visible.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  function openCreate() {
    setEditing(null);
    setForm(EMPTY_FORM);
    setSlugTouched(false);
    setFormError("");
    setFormOpen(true);
  }

  function openEdit(skill: Skill) {
    setEditing(skill);
    setForm({
      name: skill.name,
      slug: skill.slug,
      description: skill.description ?? "",
      contentRef: skill.content_ref,
      status: skill.status,
      version: String(skill.version),
    });
    setSlugTouched(true);
    setFormError("");
    setFormOpen(true);
  }

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setFormError("");
    try {
      if (editing) {
        await api.patch(`/skills/${editing.id}`, {
          name: form.name.trim(),
          description: form.description.trim(),
          content_ref: form.contentRef.trim(),
          status: form.status,
          version: Number(form.version) || editing.version,
        });
      } else {
        await api.post("/skills", {
          name: form.name.trim(),
          slug: form.slug.trim(),
          description: form.description.trim() || undefined,
          content_ref: form.contentRef.trim(),
        });
      }
      setFormOpen(false);
      load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Gagal menyimpan skill");
    } finally {
      setSaving(false);
    }
  }

  async function archive() {
    if (!archiving) return;
    setError("");
    try {
      await api.del(`/skills/${archiving.id}`);
      setArchiving(null);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengarsipkan skill");
      setArchiving(null);
    }
  }

  return (
    <div>
      <HeroBand
        title="Skills"
        description="Definisi skill yang bisa diikat ke versi agent. Skill baru berstatus draf; aktifkan setelah siap dipakai."
        actions={<Button onClick={openCreate}><Plus className="h-4 w-4" /> Buat Skill</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-2">
          <Pill active={filter === "all"} onClick={() => setFilter("all")}>Semua ({counts.all})</Pill>
          <Pill active={filter === "active"} onClick={() => setFilter("active")}>Aktif ({counts.active})</Pill>
          <Pill active={filter === "draft"} onClick={() => setFilter("draft")}>Draf ({counts.draft})</Pill>
        </div>
        <label className="flex min-h-[48px] w-full items-center gap-2 rounded-full border border-border bg-surface px-3.5 md:min-h-0 md:w-auto md:py-2">
          <Search className="h-4 w-4 shrink-0 text-text-muted" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Cari skill…"
            aria-label="Cari skill"
            className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none md:w-44 md:text-[13px]"
          />
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat skill…</Card>
      ) : visible.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <Sparkles className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {skills.length === 0
            ? "Belum ada skill. Klik \"Buat Skill\" untuk memulai."
            : "Tidak ada skill yang cocok dengan filter saat ini."}
        </Card>
      ) : (
        <>
        <ul className="mt-4 flex flex-col gap-3 md:hidden">
          {pageItems.map((sk) => (
            <li key={sk.id}>
              <Card className="p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-[15px] font-bold text-text">{sk.name}</p>
                    <p className="truncate text-[12px] text-text-muted">/{sk.slug}{sk.description ? ` · ${sk.description}` : ""}</p>
                  </div>
                  <StatusPill status={sk.status} />
                </div>
                <p className="mt-2 truncate font-mono text-[12px] text-text-muted" title={sk.content_ref}>{sk.content_ref}</p>
                <p className="mt-1 text-[12px] text-text-muted">v{sk.version} · {fmtDate(sk.updated_at ?? sk.created_at)}</p>
                <div className="mt-3 flex gap-2">
                  <button type="button" disabled={sk.status === "archived"} onClick={() => openEdit(sk)}
                    className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md bg-brand-100 px-3 text-[13px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40">
                    <Pencil className="h-4 w-4" aria-hidden="true" /> Edit
                  </button>
                  <button type="button" disabled={sk.status === "archived"} onClick={() => setArchiving(sk)}
                    className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-border px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40">
                    <Archive className="h-4 w-4" aria-hidden="true" /> Arsipkan
                  </button>
                </div>
              </Card>
            </li>
          ))}
        </ul>
        <Card className="mt-4 hidden overflow-x-auto p-0 md:block">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-3">Skill</th><th className="px-4 py-3">Status</th><th className="px-4 py-3">Versi</th><th className="px-4 py-3">Content Ref</th><th className="px-4 py-3">Diperbarui</th><th className="px-4 py-3">Aksi</th>
            </tr></thead>
            <tbody>
              {pageItems.map((s) => (
                <tr key={s.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                  <td className="px-4 py-3">
                    <p className="font-semibold text-text">{s.name}</p>
                    <p className="text-[11px] text-text-muted">/{s.slug}{s.description ? ` · ${s.description}` : ""}</p>
                  </td>
                  <td className="px-4 py-3"><StatusPill status={s.status} /></td>
                  <td className="px-4 py-3 text-text-muted">v{s.version}</td>
                  <td className="max-w-[220px] truncate px-4 py-3 font-mono text-[12px] text-text-muted" title={s.content_ref}>{s.content_ref}</td>
                  <td className="whitespace-nowrap px-4 py-3 text-[13px] text-text-muted">{fmtDate(s.updated_at ?? s.created_at)}</td>
                  <td className="px-4 py-3">
                    <div className="flex gap-1">
                      <IconBtn title="Edit skill" disabled={s.status === "archived"} onClick={() => openEdit(s)}><Pencil className="h-3.5 w-3.5" /></IconBtn>
                      <IconBtn title="Arsipkan skill" disabled={s.status === "archived"} onClick={() => setArchiving(s)}><Archive className="h-3.5 w-3.5" /></IconBtn>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        </>
      )}

      {total > skills.length && (
        <p className="mt-3 text-[12px] text-text-muted">
          Menampilkan {skills.length} dari {total} skill (batas satu halaman API); filter bekerja pada data yang termuat.
        </p>
      )}

      {visible.length > 0 && (
        <div className="mt-5">
          <Pagination page={Math.min(page, pageCount)} pageCount={pageCount} total={visible.length} noun="skill" pageSize={PAGE_SIZE} onPage={setPage} />
        </div>
      )}

      <Modal open={formOpen} title={editing ? `Edit Skill — ${editing.name}` : "Buat Skill"} onClose={() => setFormOpen(false)}>
        <form onSubmit={save} className="space-y-3">
          {formError && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">{formError}</p>}
          <Input
            id="skill-name" label="Nama" required value={form.name}
            onChange={(v) => setForm((f) => ({ ...f, name: v, slug: editing || slugTouched ? f.slug : slugify(v) }))}
            placeholder="mis. Riset Pasar"
          />
          {editing ? (
            <p className="text-[13px] text-text-muted">Slug: <span className="font-mono font-semibold text-text">/{editing.slug}</span> (tidak bisa diubah)</p>
          ) : (
            <Input
              id="skill-slug" label="Slug" required value={form.slug}
              onChange={(v) => { setSlugTouched(true); setForm((f) => ({ ...f, slug: v })); }}
              placeholder="riset-pasar"
            />
          )}
          <Input
            id="skill-description" label="Deskripsi" value={form.description}
            onChange={(v) => setForm((f) => ({ ...f, description: v }))}
            placeholder="Kegunaan skill ini"
          />
          <Input
            id="skill-content-ref" label="Content Ref" required value={form.contentRef}
            onChange={(v) => setForm((f) => ({ ...f, contentRef: v }))}
            placeholder="skills/riset-pasar.md"
          />
          <p className="-mt-1 text-[12px] text-text-muted">Referensi relatif ke berkas konten skill (bukan URL, bukan berkas eksekutabel).</p>
          {editing && (
            <div className="grid gap-3 min-[480px]:grid-cols-2">
              <div>
                <label htmlFor="skill-status" className="mb-0.5 block text-[13px] font-semibold text-text">Status</label>
                <select
                  id="skill-status" value={form.status}
                  onChange={(e) => setForm((f) => ({ ...f, status: e.target.value }))}
                  className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                >
                  <option value="draft">Draf</option>
                  <option value="active">Aktif</option>
                  <option value="archived">Arsip</option>
                </select>
              </div>
              <Input
                id="skill-version" label="Versi" type="number" value={form.version}
                onChange={(v) => setForm((f) => ({ ...f, version: v }))}
              />
            </div>
          )}
          <div className="flex gap-2 pt-1">
            <Button type="submit" loading={saving} className="flex-1">{editing ? "Simpan Perubahan" : "Buat Skill"}</Button>
            <Button variant="secondary" onClick={() => setFormOpen(false)}>Batal</Button>
          </div>
        </form>
      </Modal>

      <Modal open={archiving !== null} title="Arsipkan Skill" onClose={() => setArchiving(null)}>
        <p className="text-sm text-text-muted">
          Skill <span className="font-semibold text-text">{archiving?.name}</span> akan diarsipkan, hilang dari daftar ini,
          dan tidak bisa diedit lagi. Binding yang sudah ada pada versi agent tidak berubah.
        </p>
        <div className="mt-4 flex gap-2">
          <Button className="flex-1" onClick={archive}>Arsipkan</Button>
          <Button variant="secondary" onClick={() => setArchiving(null)}>Batal</Button>
        </div>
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
    <button type="button" title={title} aria-label={title} onClick={onClick} disabled={disabled} className="flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg border border-border bg-surface text-text-muted transition-colors hover:bg-surface-muted hover:text-text disabled:cursor-not-allowed disabled:opacity-40">{children}</button>
  );
}
