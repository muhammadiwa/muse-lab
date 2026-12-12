import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Archive, Loader2, Plus, Search, Workflow as WorkflowIcon } from "lucide-react";
import { api, type PaginationMeta, type Workflow } from "../lib/api";
import { Button, Card, HeroBand, Input, Modal, Pagination } from "../components/ui";

function statusPill(status: string): { label: string; cls: string } {
  switch (status) {
    case "published":
      return { label: "Published", cls: "bg-brand-100 text-brand-800" };
    case "paused":
      return { label: "Paused", cls: "bg-warning/15 text-warning" };
    case "archived":
      return { label: "Archived", cls: "bg-surface-muted text-text-muted" };
    default:
      return { label: "Draft", cls: "bg-surface-muted text-text-muted" };
  }
}

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString("id-ID", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function StatCard({ label, value, accent }: { label: string; value: string; accent?: boolean }) {
  return (
    <Card className="p-4">
      <p className="text-[12px] font-medium text-text-muted">{label}</p>
      <p className={`mt-1 truncate text-[22px] font-bold tabular-nums leading-none ${accent ? "text-brand-700" : "text-text"}`} title={value}>{value}</p>
    </Card>
  );
}

export function Workflows() {
  const navigate = useNavigate();
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  const [total, setTotal] = useState(0);
  const [counts, setCounts] = useState({ all: 0, published: 0, draft: 0, paused: 0 });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [filter, setFilter] = useState("all");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [confirmArchive, setConfirmArchive] = useState<Workflow | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [busy, setBusy] = useState("");
  const [formError, setFormError] = useState("");
  const seqRef = useRef(0);

  async function loadList() {
    const seq = ++seqRef.current;
    const q = new URLSearchParams({ page: String(page), per_page: String(pageSize) });
    if (filter !== "all") q.set("status", filter);
    const r = await api.get<{ workflows: Workflow[]; pagination: PaginationMeta }>(`/workflows?${q}`);
    if (seq !== seqRef.current) return;
    setWorkflows(r.workflows ?? []);
    setTotal(r.pagination?.total_items ?? r.workflows?.length ?? 0);
  }

  async function loadCounts() {
    const totalOf = async (path: string) => {
      const r = await api.get<{ pagination: PaginationMeta }>(path);
      return r.pagination?.total_items ?? 0;
    };
    const [all, published, draft, paused] = await Promise.all([
      totalOf("/workflows?per_page=1"),
      totalOf("/workflows?status=published&per_page=1"),
      totalOf("/workflows?status=draft&per_page=1"),
      totalOf("/workflows?status=paused&per_page=1"),
    ]);
    setCounts({ all, published, draft, paused });
  }

  async function load() {
    setLoading(true);
    setError("");
    try {
      await Promise.all([loadList(), loadCounts()]);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat workflow.");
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
    void loadList().catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat workflow."));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filter, page, pageSize]);

  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(page, pageCount);

  useEffect(() => {
    if (!loading && total > 0 && page > pageCount) setPage(pageCount);
  }, [loading, total, page, pageCount]);

  const visible = search.trim()
    ? workflows.filter((w) => w.name.toLowerCase().includes(search.trim().toLowerCase()))
    : workflows;

  async function createWorkflow() {
    if (!name.trim()) {
      setFormError("Nama workflow wajib diisi.");
      return;
    }
    setBusy("create");
    setFormError("");
    try {
      const r = await api.post<{ workflow: Workflow }>(`/workflows`, {
        name: name.trim(),
        description: description.trim(),
      });
      setCreateOpen(false);
      setName("");
      setDescription("");
      navigate(`/workflows/${r.workflow.id}`);
    } catch (e) {
      setFormError(e instanceof Error ? e.message : "Gagal membuat workflow.");
    } finally {
      setBusy("");
    }
  }

  async function archiveWorkflow(w: Workflow) {
    setBusy(w.id);
    setNotice("");
    try {
      await api.patch(`/workflows/${w.id}`, { status: "archived" });
      setNotice(`Workflow ${w.name} diarsipkan.`);
      await load();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Gagal mengarsipkan workflow.");
    } finally {
      setBusy("");
    }
  }

  return (
    <div>
      <HeroBand
        title="Workflow & Automation"
        description="Otomatisasi multi-step antar agent: susun langkah dari Mulai sampai Selesai, validasi DAG, publish versinya, lalu jalankan. Setiap run tercatat dan bisa dibatalkan."
        actions={
          <Button onClick={() => { setCreateOpen(true); setFormError(""); }}>
            <Plus className="h-4 w-4" /> Tambah Workflow
          </Button>
        }
      />

      <section aria-label="Ringkasan workflow" className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard label="Total Workflow" value={String(counts.all)} />
        <StatCard label="Published" value={String(counts.published)} accent />
        <StatCard label="Draft" value={String(counts.draft)} />
        <StatCard label="Paused" value={String(counts.paused)} />
      </section>

      {error && (
        <div className="mt-4 rounded-md border border-danger/30 bg-danger/5 px-4 py-3 text-sm text-danger" role="alert">
          {error}
        </div>
      )}
      {notice && (
        <div className="mt-4 rounded-md border border-brand-100 bg-brand-50 px-4 py-3 text-sm text-brand-800" role="status">
          {notice}
        </div>
      )}

      <Card className="mt-4 p-0">
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <h2 className="text-[15px] font-bold text-text">Daftar Workflow</h2>
          <span className="text-[12px] text-text-muted">({total})</span>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <label className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted" aria-hidden="true" />
              <span className="sr-only">Cari workflow di halaman ini</span>
              <input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Cari nama di halaman ini"
                aria-label="Cari workflow di halaman ini"
                className="h-9 w-52 rounded-md border border-border bg-surface pl-8 pr-2 text-[13px] text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
            </label>
            <select
              aria-label="Filter status workflow"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              className="h-9 cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
            >
              <option value="all">Semua Status</option>
              <option value="draft">draft</option>
              <option value="published">published</option>
              <option value="paused">paused</option>
            </select>
          </div>
        </div>

        {loading ? (
          <p className="flex items-center gap-2 px-5 py-10 text-sm text-text-muted">
            <Loader2 className="h-4 w-4 animate-spin" /> Memuat workflow…
          </p>
        ) : visible.length === 0 ? (
          <div className="px-5 py-12 text-center">
            <WorkflowIcon className="mx-auto h-8 w-8 text-text-muted" aria-hidden="true" />
            <p className="mt-3 text-sm font-semibold text-text">Belum ada workflow</p>
            <p className="mt-1 text-[13px] text-text-muted">
              {search.trim()
                ? "Tidak ada nama yang cocok di halaman ini. Pencarian hanya bekerja pada halaman yang sedang ditampilkan; gunakan filter status atau pindah halaman."
                : filter !== "all"
                  ? "Tidak ada workflow dengan status ini."
                  : "Buat workflow pertama untuk menyusun otomatisasi multi-step antar agent."}
            </p>
            {!search.trim() && filter === "all" && (
              <Button className="mt-4" onClick={() => setCreateOpen(true)}>
                <Plus className="h-4 w-4" /> Tambah Workflow
              </Button>
            )}
          </div>
        ) : (
          <>
            <ul className="grid gap-3 p-4 md:grid-cols-2">
              {visible.map((w) => {
                const pill = statusPill(w.status);
                return (
                  <li key={w.id} className="rounded-lg border border-border bg-surface-low p-4">
                    <div className="flex items-start justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => navigate(`/workflows/${w.id}`)}
                        className="min-w-0 flex-1 cursor-pointer text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                      >
                        <span className="block truncate text-[15px] font-bold text-text">{w.name}</span>
                        <span className="mt-0.5 block truncate text-[13px] text-text-muted">{w.description || "Tanpa deskripsi"}</span>
                      </button>
                      <span className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-bold uppercase ${pill.cls}`}>{pill.label}</span>
                    </div>
                    <div className="mt-3 flex items-center justify-between gap-2 border-t border-border/60 pt-3">
                      <span className="text-[12px] text-text-muted">Diperbarui {fmtDate(w.updated_at)}</span>
                      <button
                        type="button"
                        disabled={busy === w.id}
                        onClick={() => setConfirmArchive(w)}
                        aria-label={`Arsipkan workflow ${w.name}`}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-1 text-[12px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
                      >
                        <Archive className="h-3.5 w-3.5" /> Arsipkan
                      </button>
                    </div>
                  </li>
                );
              })}
            </ul>
            <div className="border-t border-border px-4 py-3">
              <Pagination
                page={safePage}
                pageCount={pageCount}
                total={total}
                noun="workflow"
                pageSize={pageSize}
                pageSizeOptions={[10, 25, 50]}
                onPage={setPage}
                onPageSize={(n) => {
                  setPageSize(n);
                  setPage(1);
                }}
              />
            </div>
          </>
        )}
      </Card>

      <Modal open={confirmArchive !== null} title="Arsipkan Workflow" onClose={() => setConfirmArchive(null)}>
        <div className="space-y-4">
          <p className="text-sm leading-relaxed text-text">
            Arsipkan workflow <span className="font-semibold">{confirmArchive?.name}</span>? Workflow terarsip tidak lagi muncul di daftar dan tidak dapat dijalankan. Tindakan ini tidak dapat dibatalkan dari UI.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setConfirmArchive(null)}>Tidak</Button>
            <Button
              loading={busy === confirmArchive?.id}
              onClick={() => {
                if (confirmArchive) void archiveWorkflow(confirmArchive).then(() => setConfirmArchive(null));
              }}
            >
              Arsipkan
            </Button>
          </div>
        </div>
      </Modal>

      <Modal open={createOpen} title="Tambah Workflow" onClose={() => setCreateOpen(false)}>
        <div className="space-y-4">
          <Input id="wf-name" label="Nama Workflow" value={name} onChange={setName} placeholder="cth. Riset lalu tulis konten" required />
          <div>
            <label htmlFor="wf-desc" className="mb-1.5 block text-[13px] font-semibold text-text">Deskripsi</label>
            <textarea
              id="wf-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={3}
              placeholder="Jelaskan tujuan otomatisasi ini secara singkat"
              className="w-full rounded-md border border-border bg-surface px-3 py-2.5 text-sm leading-relaxed text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
          </div>
          <p className="text-[12px] text-text-muted">Workflow baru mulai sebagai draft dengan langkah Mulai ke Selesai. Susun langkahnya di halaman detail, lalu publish.</p>
          {formError && <p className="text-sm text-danger" role="alert">{formError}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setCreateOpen(false)}>Batal</Button>
            <Button loading={busy === "create"} onClick={() => void createWorkflow()}>Buat Workflow</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
