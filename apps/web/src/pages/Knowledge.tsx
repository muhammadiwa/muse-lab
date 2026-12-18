import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Archive, BookOpen, Plus, RotateCcw, Search, Trash2 } from "lucide-react";
import {
  api, type Agent, type KnowledgeChunk, type KnowledgeList, type KnowledgeSearch, type KnowledgeSource,
} from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, HeroBand, Input, Modal } from "../components/ui";

// Knowledge & Skill Base (Stitch 08, adapted): sources are ingested text
// indexed with PostgreSQL full-text search — labelled honestly, not
// semantic embedding. Agent Skills stay their own feature (/skills) and
// are only counted/linked here.

const TYPE_LABEL: Record<string, string> = {
  document: "Dokumen", playbook: "Playbook", dataset: "Dataset", sop: "SOP",
};
const TYPE_CLS: Record<string, string> = {
  document: "bg-surface-muted text-text-muted",
  playbook: "bg-info/10 text-info",
  dataset: "bg-warning/10 text-warning",
  sop: "bg-brand-50 text-brand-800",
};

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

type Filter = "all" | "document" | "playbook" | "sop" | "dataset" | "archived";

export function Knowledge() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [data, setData] = useState<KnowledgeList | null>(null);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [filter, setFilter] = useState<Filter>("all");

  const [formOpen, setFormOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");
  const [form, setForm] = useState({ name: "", sourceType: "document", collection: "", description: "", content: "" });
  const [formAgents, setFormAgents] = useState<string[]>([]);
  const [file, setFile] = useState<File | null>(null);
  const [deleting, setDeleting] = useState<KnowledgeSource | null>(null);

  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [results, setResults] = useState<KnowledgeChunk[] | null>(null);
  const [searchMs, setSearchMs] = useState<number | null>(null);

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      const params = filter === "archived" ? "?status=archived"
        : filter === "all" ? "?status=indexed" : `?status=indexed&type=${filter}`;
      const [list, agentRes] = await Promise.all([
        api.get<KnowledgeList>(`/knowledge${params}`),
        api.get<{ agents: Agent[] }>("/agents?per_page=100").catch(() => ({ agents: [] })),
      ]);
      setData(list);
      setAgents(agentRes.agents);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat knowledge");
    } finally {
      setLoading(false);
    }
  }, [workspace, filter]);

  useEffect(() => { void load(); }, [load]);

  async function submitForm(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setFormError("");
    try {
      if (file) {
        await api.upload("/knowledge/upload", file, {
          name: form.name, source_type: form.sourceType,
          collection: form.collection, description: form.description,
          agent_ids: formAgents.join(","),
        });
      } else {
        await api.post("/knowledge", {
          name: form.name, source_type: form.sourceType, collection: form.collection,
          description: form.description, content: form.content, agent_ids: formAgents,
        });
      }
      setFormOpen(false);
      setForm({ name: "", sourceType: "document", collection: "", description: "", content: "" });
      setFormAgents([]);
      setFile(null);
      setNotice("Sumber knowledge ditambahkan dan terindeks (full-text).");
      await load();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Gagal menyimpan sumber");
    } finally {
      setSaving(false);
    }
  }

  async function setStatus(src: KnowledgeSource, status: string) {
    try {
      await api.patch(`/knowledge/${src.id}`, { status });
      setNotice(status === "archived" ? `"${src.name}" diarsipkan.` : `"${src.name}" diaktifkan lagi.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengubah status");
    }
  }

  async function confirmDelete() {
    if (!deleting) return;
    try {
      await api.del(`/knowledge/${deleting.id}`);
      setNotice(`"${deleting.name}" dihapus.`);
      setDeleting(null);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menghapus");
      setDeleting(null);
    }
  }

  async function testQuery(e: FormEvent) {
    e.preventDefault();
    if (!query.trim()) return;
    setSearching(true);
    try {
      const res = await api.post<KnowledgeSearch>("/knowledge/search", { query, top_k: 3 });
      setResults(res.results);
      setSearchMs(res.duration_ms);
      setError("");
      void load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Pencarian gagal");
    } finally {
      setSearching(false);
    }
  }

  const stats = data?.stats;
  const chips: { key: Filter; label: string; count?: number }[] = [
    { key: "all", label: "Semua", count: stats?.total_sources },
    { key: "document", label: "Dokumen & Specs", count: stats?.by_type.document ?? 0 },
    { key: "playbook", label: "Playbook", count: stats?.by_type.playbook ?? 0 },
    { key: "sop", label: "SOP", count: stats?.by_type.sop ?? 0 },
    { key: "dataset", label: "Dataset & Riset", count: stats?.by_type.dataset ?? 0 },
    { key: "archived", label: "Arsip" },
  ];

  return (
    <div>
      <HeroBand
        title="Knowledge & Skill Base"
        description="Kelola dokumen, playbook, SOP, dan dataset pendukung agent. Pencarian teks (full-text) PostgreSQL — chunk teratas disuntikkan ke run agent yang ditugaskan."
        actions={<Button onClick={() => setFormOpen(true)}><Plus className="h-4 w-4" /> Tambah Knowledge</Button>}
      />

      <div className="mb-4 flex flex-wrap gap-1.5" role="group" aria-label="Filter tipe sumber">
        {chips.map((c) => (
          <button key={c.key} type="button" onClick={() => setFilter(c.key)}
            className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${filter === c.key ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
            {c.label}{c.count !== undefined ? ` (${c.count})` : ""}
          </button>
        ))}
        <Link to="/skills"
          className="flex min-h-[44px] items-center rounded-full border border-border bg-surface px-3.5 py-1.5 text-[13px] font-semibold text-text-muted transition-colors hover:bg-surface-muted md:min-h-0">
          Agent Skills ({stats?.skills_active ?? 0}) →
        </Link>
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-brand-800">{notice}</Card>}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Total Sumber</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-text">{stats?.total_sources ?? "—"}</p>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Agent Skills Aktif</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-brand-700">{stats?.skills_active ?? "—"}</p>
          <Link to="/skills" className="flex min-h-[44px] items-center text-[12px] font-semibold text-brand-700 md:min-h-0">Kelola di Skills →</Link>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Indexed Chunks</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-text">{stats ? stats.indexed_chunks.toLocaleString("id-ID") : "—"}</p>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Avg Retrieval</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-brand-700">
            {stats?.avg_retrieval_ms != null ? `${Math.round(stats.avg_retrieval_ms)} ms` : "—"}
          </p>
          <p className="text-[12px] text-text-muted">
            {stats && stats.retrieval_queries > 0 ? `dari ${stats.retrieval_queries} query terukur` : "belum ada query terukur"}
          </p>
        </Card>
      </div>

      <ul className="mt-4 flex flex-col gap-3 md:hidden">
        {loading && !data ? (
          <Card className="py-10 text-center text-sm text-text-muted">Memuat knowledge…</Card>
        ) : (data?.sources.length ?? 0) === 0 ? (
          <Card className="py-10 text-center text-sm text-text-muted">
            <BookOpen className="mx-auto mb-2 h-6 w-6" aria-hidden="true" />
            Belum ada sumber knowledge. Tambah dokumen, playbook, SOP, atau dataset teks pertama.
          </Card>
        ) : (data?.sources ?? []).map((src) => (
          <li key={src.id}>
            <Card className="p-4">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <button type="button" onClick={() => navigate(`/knowledge/${src.id}`)} className="flex min-h-[44px] max-w-full cursor-pointer items-center truncate text-left text-[15px] font-bold text-text">
                    {src.name}
                  </button>
                  {src.description && <p className="mt-0.5 line-clamp-2 text-[12px] text-text-muted">{src.description}</p>}
                </div>
                <span className={`shrink-0 rounded-full px-2.5 py-1 text-[12px] font-semibold ${src.status === "indexed" ? "bg-brand-50 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
                  {src.status === "indexed" ? "Indexed" : "Arsip"}
                </span>
              </div>
              <div className="mt-2 flex flex-wrap gap-1.5">
                <span className={`rounded-full px-2.5 py-1 text-[12px] font-semibold ${TYPE_CLS[src.source_type] ?? TYPE_CLS.document}`}>
                  {TYPE_LABEL[src.source_type] ?? src.source_type}
                </span>
                <span className="rounded-full bg-surface-muted px-2.5 py-1 text-[12px] font-semibold text-text-muted">{src.collection}</span>
                <span className="rounded-full bg-surface-muted px-2.5 py-1 text-[12px] font-semibold text-text-muted">{src.chunk_count} chunks</span>
              </div>
              <p className="mt-2 truncate text-[12px] text-text-muted">
                {src.agent_names.length ? src.agent_names.join(", ") : "Belum di-assign ke agent"} · {fmtDate(src.updated_at)}
              </p>
              <div className="mt-3 flex gap-2">
                <button
                  type="button"
                  onClick={() => navigate(`/knowledge/${src.id}`)}
                  className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center rounded-md bg-brand-100 px-3 text-[13px] font-semibold text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  Detail
                </button>
                {src.status === "indexed" ? (
                  <button type="button" aria-label={`Arsipkan ${src.name}`} onClick={() => void setStatus(src, "archived")}
                    className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-border px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                    <Archive className="h-4 w-4" aria-hidden="true" /> Arsipkan
                  </button>
                ) : (
                  <button type="button" aria-label={`Aktifkan ${src.name}`} onClick={() => void setStatus(src, "indexed")}
                    className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-border px-3 text-[13px] font-semibold text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                    <RotateCcw className="h-4 w-4" aria-hidden="true" /> Aktifkan
                  </button>
                )}
                <button type="button" aria-label={`Hapus ${src.name}`} onClick={() => setDeleting(src)}
                  className="flex min-h-[44px] flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-danger/30 px-3 text-[13px] font-semibold text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40">
                  <Trash2 className="h-4 w-4" aria-hidden="true" /> Hapus
                </button>
              </div>
            </Card>
          </li>
        ))}
      </ul>

      <Card className="mt-4 hidden overflow-x-auto !p-0 md:block">
        <table className="w-full min-w-[820px] text-left text-[13px]">
          <thead>
            <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
              <th className="px-4 py-3 font-semibold">Nama Sumber</th>
              <th className="px-4 py-3 font-semibold">Tipe</th>
              <th className="px-4 py-3 font-semibold">Koleksi</th>
              <th className="px-4 py-3 font-semibold">Chunks</th>
              <th className="px-4 py-3 font-semibold">Assigned Agents</th>
              <th className="px-4 py-3 font-semibold">Status</th>
              <th className="px-4 py-3 font-semibold">Updated</th>
              <th className="px-4 py-3 font-semibold">Aksi</th>
            </tr>
          </thead>
          <tbody>
            {(data?.sources ?? []).map((src) => (
              <tr key={src.id} className="border-b border-border/60 last:border-0">
                <td className="px-4 py-3">
                  <button type="button" onClick={() => navigate(`/knowledge/${src.id}`)}
                    className="cursor-pointer text-left font-semibold text-text hover:text-brand-700">
                    {src.name}
                  </button>
                  {src.description && <span className="block max-w-[300px] truncate text-[12px] text-text-muted">{src.description}</span>}
                </td>
                <td className="px-4 py-3">
                  <span className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${TYPE_CLS[src.source_type] ?? TYPE_CLS.document}`}>
                    {TYPE_LABEL[src.source_type] ?? src.source_type}
                  </span>
                </td>
                <td className="px-4 py-3 text-text-muted">{src.collection}</td>
                <td className="px-4 py-3 text-text-muted">{src.chunk_count} chunks</td>
                <td className="px-4 py-3 text-text-muted">{src.agent_names.length ? src.agent_names.join(", ") : "—"}</td>
                <td className="px-4 py-3">
                  <span className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${src.status === "indexed" ? "bg-brand-50 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
                    {src.status === "indexed" ? "Indexed" : "Arsip"}
                  </span>
                </td>
                <td className="px-4 py-3 text-text-muted">{fmtDate(src.updated_at)}</td>
                <td className="px-4 py-3">
                  <div className="flex gap-1">
                    {src.status === "indexed" ? (
                      <button type="button" title="Arsipkan" aria-label={`Arsipkan ${src.name}`}
                        onClick={() => void setStatus(src, "archived")}
                        className="cursor-pointer rounded-md p-1.5 text-text-muted hover:bg-surface-muted hover:text-text">
                        <Archive className="h-4 w-4" />
                      </button>
                    ) : (
                      <button type="button" title="Aktifkan lagi" aria-label={`Aktifkan ${src.name}`}
                        onClick={() => void setStatus(src, "indexed")}
                        className="cursor-pointer rounded-md p-1.5 text-text-muted hover:bg-surface-muted hover:text-text">
                        <RotateCcw className="h-4 w-4" />
                      </button>
                    )}
                    <button type="button" title="Hapus" aria-label={`Hapus ${src.name}`}
                      onClick={() => setDeleting(src)}
                      className="cursor-pointer rounded-md p-1.5 text-text-muted hover:bg-danger/10 hover:text-danger">
                      <Trash2 className="h-4 w-4" />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!loading && (data?.sources.length ?? 0) === 0 && (
              <tr>
                <td colSpan={8} className="px-4 py-10 text-center text-text-muted">
                  <BookOpen className="mx-auto mb-2 h-6 w-6" />
                  Belum ada sumber knowledge. Tambah dokumen, playbook, SOP, atau dataset teks pertama.
                </td>
              </tr>
            )}
            {loading && !data && (
              <tr><td colSpan={8} className="px-4 py-10 text-center text-text-muted">Memuat knowledge…</td></tr>
            )}
          </tbody>
        </table>
      </Card>

      <Card className="mt-4">
        <div className="mb-3 flex flex-wrap items-baseline gap-2">
          <h2 className="text-[16px] font-bold text-text">Knowledge Inspector</h2>
          <span className="ml-auto text-[12px] text-text-muted">
            Top-K = 3 · Pencarian teks (full-text){searchMs !== null ? ` · ${Math.round(searchMs)} ms terukur` : ""}
          </span>
        </div>
        <form onSubmit={testQuery} className="flex flex-col gap-2 sm:flex-row">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted" />
            <input
              aria-label="Query uji knowledge"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Contoh: aturan failover kuota akun standby"
              className="h-11 w-full rounded-md border border-border bg-surface pl-10 pr-3 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
          </div>
          <Button type="submit" loading={searching}>Test Query</Button>
        </form>
        {results !== null && (
          results.length === 0 ? (
            <p className="mt-4 text-sm text-text-muted">Tidak ada chunk yang cocok dengan query tersebut.</p>
          ) : (
            <div className="mt-4 grid gap-3 md:grid-cols-2 xl:grid-cols-3">
              {results.map((c) => (
                <div key={c.id} className="rounded-md border border-border bg-surface-low p-3">
                  <div className="mb-1.5 flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-mono text-[12px] font-semibold text-text">
                      {c.source_name} · #chunk-{c.chunk_index}
                    </span>
                    <span className="shrink-0 rounded-full bg-brand-50 px-2 py-0.5 text-[11px] font-bold text-brand-800">
                      Score {c.score.toFixed(2)}
                    </span>
                  </div>
                  <p className="line-clamp-4 text-[13px] leading-5 text-text-muted">{c.content}</p>
                </div>
              ))}
            </div>
          )
        )}
      </Card>

      <Modal open={formOpen} title="Tambah Knowledge" onClose={() => setFormOpen(false)}>
        <form onSubmit={submitForm} className="space-y-3">
          <Input id="kb-name" label="Nama sumber" value={form.name} required
            onChange={(v) => setForm({ ...form, name: v })} placeholder="mis. SOP Failover Kuota" />
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label htmlFor="kb-type" className="mb-0.5 block text-[13px] font-semibold text-text">Tipe</label>
              <select id="kb-type" value={form.sourceType}
                onChange={(e) => setForm({ ...form, sourceType: e.target.value })}
                className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
                <option value="document">Dokumen</option>
                <option value="playbook">Playbook</option>
                <option value="sop">SOP</option>
                <option value="dataset">Dataset</option>
              </select>
            </div>
            <Input id="kb-collection" label="Koleksi" value={form.collection}
              onChange={(v) => setForm({ ...form, collection: v })} placeholder="otomatis dari tipe" />
          </div>
          <Input id="kb-desc" label="Deskripsi" value={form.description}
            onChange={(v) => setForm({ ...form, description: v })} placeholder="ringkasan singkat sumber" />
          <div>
            <label htmlFor="kb-file" className="mb-0.5 block text-[13px] font-semibold text-text">
              File teks (.txt/.md/.csv/.json/.yaml, maks 2 MiB)
            </label>
            <input id="kb-file" type="file" accept=".txt,.md,.markdown,.csv,.json,.yaml,.yml,.log"
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              className="w-full cursor-pointer rounded-md border border-border bg-surface px-3 py-2 text-sm text-text file:mr-3 file:cursor-pointer file:rounded-md file:border-0 file:bg-brand-50 file:px-3 file:py-1 file:text-[13px] file:font-semibold file:text-brand-800" />
          </div>
          {!file && (
            <div>
              <label htmlFor="kb-content" className="mb-0.5 block text-[13px] font-semibold text-text">
                Isi teks / markdown
              </label>
              <textarea id="kb-content" required value={form.content} rows={7}
                onChange={(e) => setForm({ ...form, content: e.target.value })}
                placeholder={"# Judul\n\nIsi dokumen…"}
                className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
            </div>
          )}
          <fieldset>
            <legend className="mb-1 text-[13px] font-semibold text-text">
              Assigned agents (chunk relevan disuntikkan saat run)
            </legend>
            {agents.length === 0 ? (
              <p className="text-[13px] text-text-muted">Belum ada agent.</p>
            ) : (
              <div className="max-h-36 space-y-1.5 overflow-y-auto">
                {agents.map((a) => (
                  <Checkbox key={a.id} id={`kb-agent-${a.id}`}
                    checked={formAgents.includes(a.id)}
                    onChange={(v) => setFormAgents(v ? [...formAgents, a.id] : formAgents.filter((id) => id !== a.id))}>
                    {a.display_name}
                  </Checkbox>
                ))}
              </div>
            )}
          </fieldset>
          {formError && <p className="text-sm text-danger">{formError}</p>}
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" onClick={() => setFormOpen(false)}>Batal</Button>
            <Button type="submit" loading={saving}>Simpan &amp; Indeks</Button>
          </div>
        </form>
      </Modal>

      <Modal open={deleting !== null} title="Hapus sumber knowledge?" onClose={() => setDeleting(null)}>
        <p className="text-sm leading-6 text-text-muted">
          “{deleting?.name}” beserta seluruh chunk-nya akan dihapus permanen dan tidak lagi
          disuntikkan ke run agent.
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setDeleting(null)}>Batal</Button>
          <Button onClick={() => void confirmDelete()}>Hapus Permanen</Button>
        </div>
      </Modal>
    </div>
  );
}
