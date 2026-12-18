import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft, RefreshCw, Search } from "lucide-react";
import { api, type KnowledgeChunk, type KnowledgeSearch, type KnowledgeSource } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand } from "../components/ui";

// Knowledge source detail (Stitch 08b, adapted): "Embedding Model" from
// the design becomes the honest full-text index label; query hits and
// last indexed are recorded values; re-index really rebuilds chunks.

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit",
  });
}

export function KnowledgeDetail() {
  const { sourceId } = useParams();
  const { workspace } = useSession();
  const [src, setSrc] = useState<KnowledgeSource | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [reindexing, setReindexing] = useState(false);
  const [selected, setSelected] = useState<KnowledgeChunk | null>(null);

  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [results, setResults] = useState<KnowledgeChunk[] | null>(null);

  const load = useCallback(async () => {
    if (!workspace || !sourceId) return;
    setLoading(true);
    try {
      const detail = await api.get<KnowledgeSource>(`/knowledge/${sourceId}`);
      setSrc(detail);
      setSelected((prev) => prev ?? detail.chunks?.[0] ?? null);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat sumber knowledge");
    } finally {
      setLoading(false);
    }
  }, [workspace, sourceId]);

  useEffect(() => { void load(); }, [load]);

  async function reindex() {
    if (!sourceId) return;
    setReindexing(true);
    try {
      await api.post(`/knowledge/${sourceId}/reindex`, {});
      setNotice("Sumber berhasil diindeks ulang.");
      setSelected(null);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Re-index gagal");
    } finally {
      setReindexing(false);
    }
  }

  async function testRetrieval(e: FormEvent) {
    e.preventDefault();
    if (!query.trim() || !sourceId) return;
    setSearching(true);
    try {
      const res = await api.post<KnowledgeSearch>("/knowledge/search", {
        query, source_id: sourceId, top_k: 3,
      });
      setResults(res.results);
      if (res.results[0]) setSelected(res.results[0]);
      setError("");
      void load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Pencarian gagal");
    } finally {
      setSearching(false);
    }
  }

  if (loading && !src) {
    return <Card className="py-12 text-center text-sm text-text-muted">Memuat sumber knowledge…</Card>;
  }
  if (!src) {
    return (
      <div>
        <Link to="/knowledge" className="mb-3 inline-flex min-h-[44px] items-center gap-1 pr-2 text-[13px] font-semibold text-brand-700 md:min-h-0">
          <ArrowLeft className="h-4 w-4" /> Kembali ke Knowledge &amp; Skill Base
        </Link>
        <Card className="border-danger/30 bg-danger/5 text-sm text-danger">{error || "Sumber tidak ditemukan."}</Card>
      </div>
    );
  }

  const chunks = src.chunks ?? [];

  return (
    <div>
      <Link to="/knowledge" className="mb-3 inline-flex min-h-[44px] items-center gap-1 pr-2 text-[13px] font-semibold text-brand-700 md:min-h-0">
        <ArrowLeft className="h-4 w-4" /> Kembali ke Knowledge &amp; Skill Base
      </Link>
      <HeroBand
        title={src.name}
        description={src.description || `${src.collection} · ${src.source_type}`}
        actions={
          <Button onClick={() => void reindex()} loading={reindexing}>
            <RefreshCw className="h-4 w-4" /> Re-index Source
          </Button>
        }
      />
      <p className="-mt-2 mb-4">
        <span className={`rounded-full px-2.5 py-1 text-[12px] font-semibold ${src.status === "indexed" ? "bg-brand-50 text-brand-800" : "bg-surface-muted text-text-muted"}`}>
          ● {src.status === "indexed" ? "Terindeks" : "Arsip"}
        </span>
      </p>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-brand-800">{notice}</Card>}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Total Chunks</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-text">{src.chunk_count}</p>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Indeks Pencarian</p>
          <p className="mt-1 break-words text-[15px] font-bold leading-6 text-text md:text-[17px] md:leading-8">Full-text (PostgreSQL)</p>
          <p className="text-[12px] text-text-muted">bukan embedding semantik</p>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Query Hits (24j)</p>
          <p className="mt-1 text-[26px] font-bold leading-8 text-text">{src.query_hits_24h}</p>
          <p className="text-[12px] text-text-muted">total {src.query_hits} tercatat</p>
        </Card>
        <Card className="!p-4">
          <p className="text-[12px] font-medium text-text-muted">Last Indexed</p>
          <p className="mt-1 text-[17px] font-bold leading-8 text-brand-700">{fmtDate(src.last_indexed_at)}</p>
        </Card>
      </div>

      <Card className="mt-4 !p-3">
        <form onSubmit={testRetrieval} className="flex flex-col gap-2 sm:flex-row">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted" />
            <input
              aria-label="Query uji retrieval sumber ini"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Uji retrieval pada sumber ini…"
              className="h-11 w-full rounded-md border border-border bg-surface pl-10 pr-3 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
          </div>
          <Button type="submit" variant="secondary" loading={searching}>
            <Search className="h-4 w-4" /> Test Retrieval
          </Button>
        </form>
      </Card>

      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <Card className="!p-0">
          <div className="flex items-baseline justify-between px-5 pb-2 pt-4">
            <h2 className="text-[16px] font-bold text-text">
              {results !== null ? "Top Matched Chunks" : "Semua Chunks"}
            </h2>
            <span className="text-[12px] text-text-muted">
              {results !== null ? `Top ${results.length}` : `${chunks.length} chunks`}
            </span>
          </div>
          <div className="max-h-[560px] overflow-y-auto px-2 pb-2">
            {(results ?? chunks).map((c) => (
              <button key={c.id} type="button" onClick={() => {
                setSelected(c);
                if (window.innerWidth < 1024) {
                  window.setTimeout(() => document.getElementById("knowledge-chunk-content")?.scrollIntoView({ behavior: "smooth", block: "start" }), 60);
                }
              }}
                className={`block min-h-[52px] w-full cursor-pointer rounded-md px-3 py-2.5 text-left transition-colors ${selected?.id === c.id ? "bg-brand-50" : "hover:bg-surface-muted"}`}>
                <span className="flex items-center gap-2">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-mono text-[13px] font-semibold text-text">
                      Chunk #{String(c.chunk_index).padStart(3, "0")}{c.heading ? ` · ${c.heading}` : ""}
                    </span>
                    <span className="line-clamp-1 block text-[12px] text-text-muted">{c.content}</span>
                  </span>
                  {results !== null && (
                    <span className="shrink-0 rounded-full border border-brand-700/30 px-2 py-0.5 text-[11px] font-bold text-brand-800">
                      {c.score.toFixed(2)}
                    </span>
                  )}
                </span>
              </button>
            ))}
            {(results ?? chunks).length === 0 && (
              <p className="px-3 py-8 text-center text-sm text-text-muted">
                {results !== null ? "Tidak ada chunk yang cocok." : "Sumber ini belum punya chunk."}
              </p>
            )}
          </div>
        </Card>

        <Card>
          {selected ? (
            <>
              <div className="mb-3 flex flex-wrap items-center gap-2">
                <h2 className="text-[16px] font-bold text-text">
                  Chunk #{String(selected.chunk_index).padStart(3, "0")}
                  {selected.heading ? ` · ${selected.heading}` : ""}
                </h2>
                <span className="ml-auto rounded-full bg-brand-50 px-2.5 py-1 text-[11px] font-semibold text-brand-800">
                  ~{selected.token_estimate} tokens
                </span>
              </div>
              <div id="knowledge-chunk-content" className="scroll-mt-24 whitespace-pre-wrap break-words rounded-md border border-border bg-surface-low p-4 text-[14px] leading-6 text-text">
                {selected.content}
              </div>
            </>
          ) : (
            <p className="py-8 text-center text-sm text-text-muted">Pilih chunk untuk melihat isinya.</p>
          )}
          <h3 className="mb-2 mt-5 text-[13px] font-bold text-text">Muse Agents Terhubung</h3>
          {src.agent_names.length === 0 ? (
            <p className="text-[13px] text-text-muted">
              Belum ada agent yang ditugaskan — chunk sumber ini belum disuntikkan ke run mana pun.
            </p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {src.agent_names.map((name, i) => (
                <Link key={src.agent_ids[i]} to={`/agents/${src.agent_ids[i]}`}
                  className="flex min-h-[44px] items-center rounded-full border border-border bg-surface px-3 py-1 text-[12px] font-semibold text-text hover:bg-surface-muted md:min-h-0">
                  {name}
                </Link>
              ))}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
