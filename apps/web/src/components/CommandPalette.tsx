import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ListTodo, MessagesSquare, Search, Sparkles, Workflow, X } from "lucide-react";
import { api, type SearchHit, type SearchResponse } from "../lib/api";

// CommandPalette is the real ⌘K conversation search (M8-A): full-text
// over room messages, agent replies (task_runs.result_summary), tasks,
// and workflow step results, grouped by type with keyboard navigation
// and deep links to the exact message/task/run.

const TYPE_ORDER: SearchHit["type"][] = ["message", "run", "task", "workflow"];
const TYPE_LABEL: Record<SearchHit["type"], string> = {
  message: "Pesan room",
  run: "Jawaban agent",
  task: "Task",
  workflow: "Workflow",
};
const TYPE_ICON: Record<SearchHit["type"], typeof Search> = {
  message: MessagesSquare,
  run: Sparkles,
  task: ListTodo,
  workflow: Workflow,
};

// Snippets arrive HTML-escaped from the server; decode entities and let
// React render them as text (never innerHTML).
function decodeEntities(s: string): string {
  return s
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&");
}

function Highlighted({ text, query }: { text: string; query: string }) {
  const terms = query.toLowerCase().split(/\s+/).filter((t) => t.length >= 3);
  if (terms.length === 0) return <>{text}</>;
  const pattern = new RegExp(`(${terms.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "ig");
  const parts = text.split(pattern);
  return (
    <>
      {parts.map((part, i) =>
        terms.includes(part.toLowerCase()) ? (
          <mark key={i} className="rounded-sm bg-brand-100 px-0.5 font-semibold text-brand-800">{part}</mark>
        ) : (
          <span key={i}>{part}</span>
        ),
      )}
    </>
  );
}

export function CommandPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (open) {
      setQuery("");
      setHits([]);
      setError("");
      setActive(0);
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open ]);

  useEffect(() => {
    if (!open) return;
    const q = query.trim();
    if (q.length < 3) {
      setHits([]);
      setLoading(false);
      setError("");
      return;
    }
    setLoading(true);
    const timer = setTimeout(() => {
      api
        .get<SearchResponse>(`/search?q=${encodeURIComponent(q)}&limit=30`)
        .then((r) => {
          setHits(r.results);
          setActive(0);
          setError("");
        })
        .catch((e) => {
          setHits([]);
          setError(e instanceof Error ? e.message : "Pencarian gagal");
        })
        .finally(() => setLoading(false));
    }, 250);
    return () => clearTimeout(timer);
  }, [query, open]);

  const grouped = useMemo(() => {
    const flat: SearchHit[] = [];
    const groups: { type: SearchHit["type"]; hits: SearchHit[] }[] = [];
    for (const type of TYPE_ORDER) {
      const ofType = hits.filter((h) => h.type === type);
      if (ofType.length) {
        groups.push({ type, hits: ofType });
        flat.push(...ofType);
      }
    }
    return { groups, flat };
  }, [hits]);

  useEffect(() => {
    listRef.current
      ?.querySelector(`[data-hit-index="${active}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [active]);

  if (!open) return null;

  function choose(hit: SearchHit) {
    onClose();
    navigate(hit.deep_link);
  }

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((a) => Math.min(a + 1, grouped.flat.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      const hit = grouped.flat[active];
      if (hit) choose(hit);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  }

  let flatIndex = -1;
  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/40 px-3 pt-[8dvh] md:pt-[12dvh]"
      role="dialog"
      aria-modal="true"
      aria-label="Pencarian percakapan"
      onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}
    >
      <div className="flex max-h-[76dvh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-border bg-surface shadow-popover">
        <div className="flex items-center gap-2.5 border-b border-border px-4 py-3">
          <Search className="h-5 w-5 shrink-0 text-text-muted" aria-hidden="true" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Cari isi percakapan, jawaban agent, task, workflow…"
            aria-label="Cari percakapan"
            className="min-h-[44px] w-full bg-transparent text-[15px] text-text placeholder:text-text-muted focus:outline-none md:min-h-0"
          />
          <button
            type="button"
            aria-label="Tutup pencarian"
            onClick={onClose}
            className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-8 md:w-8"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div ref={listRef} className="min-h-0 flex-1 overflow-y-auto p-2" role="listbox" aria-label="Hasil pencarian">
          {query.trim().length < 3 ? (
            <p className="px-3 py-8 text-center text-sm text-text-muted">
              Ketik minimal 3 karakter untuk mencari di semua percakapan.
            </p>
          ) : loading ? (
            <p className="px-3 py-8 text-center text-sm text-text-muted">Mencari…</p>
          ) : error ? (
            <p className="px-3 py-8 text-center text-sm text-danger">{error}</p>
          ) : grouped.flat.length === 0 ? (
            <p className="px-3 py-8 text-center text-sm text-text-muted">
              Tidak ada hasil untuk “{query.trim()}”.
            </p>
          ) : (
            grouped.groups.map((group) => (
              <div key={group.type} className="mb-1">
                <p className="px-3 pb-1 pt-2 text-[11px] font-bold uppercase tracking-wider text-text-muted">
                  {TYPE_LABEL[group.type]}
                </p>
                {group.hits.map((hit) => {
                  flatIndex += 1;
                  const idx = flatIndex;
                  const Icon = TYPE_ICON[hit.type];
                  const meta = [
                    hit.room_name,
                    hit.agent_name,
                    new Date(hit.created_at).toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" }),
                  ].filter(Boolean).join(" · ");
                  return (
                    <button
                      key={`${hit.type}-${hit.id}`}
                      type="button"
                      role="option"
                      aria-selected={idx === active}
                      data-hit-index={idx}
                      onMouseEnter={() => setActive(idx)}
                      onClick={() => choose(hit)}
                      className={`flex min-h-[52px] w-full cursor-pointer items-start gap-3 rounded-lg px-3 py-2.5 text-left transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                        idx === active ? "bg-brand-50" : "hover:bg-surface-muted"
                      }`}
                    >
                      <Icon className="mt-0.5 h-4 w-4 shrink-0 text-brand-700" aria-hidden="true" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13px] font-semibold text-text">{hit.title}</span>
                        <span className="mt-0.5 line-clamp-2 block text-[13px] text-text-muted">
                          <Highlighted text={decodeEntities(hit.snippet)} query={query} />
                        </span>
                        {meta && <span className="mt-0.5 block truncate text-[11px] text-text-muted">{meta}</span>}
                      </span>
                    </button>
                  );
                })}
              </div>
            ))
          )}
        </div>

        <div className="border-t border-border px-4 py-2 text-[11px] text-text-muted">
          ↑↓ navigasi · Enter buka · Esc tutup. Jawaban agent terindeks dari teks tersimpan (maks 20.000 karakter).
        </div>
      </div>
    </div>
  );
}
