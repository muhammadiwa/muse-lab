import { useCallback, useEffect, useState } from "react";
import { ScrollText } from "lucide-react";
import { api, type AuditEntry, type PaginationMeta } from "../lib/api";
import { useSession } from "../lib/session";
import { Card, HeroBand, Pagination } from "../components/ui";

const PAGE_SIZES = [10, 20, 50];

// Action groups map to the backend prefix filter (action ending in a dot
// matches every action in the group).
const ACTION_GROUPS: { value: string; label: string }[] = [
  { value: "", label: "Semua aksi" },
  { value: "account.", label: "Akun" },
  { value: "agent.", label: "Agent" },
  { value: "approval.", label: "Persetujuan" },
  { value: "mcp_server.", label: "MCP Server" },
  { value: "mcp_tool.", label: "MCP Tool" },
  { value: "room.", label: "Room" },
  { value: "run.", label: "Run" },
  { value: "skill.", label: "Skill" },
  { value: "task.", label: "Task" },
];

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit",
  });
}

function resultClass(result: string): string {
  switch (result) {
    case "success": return "bg-brand-100 text-brand-800";
    case "failed": return "bg-danger/10 text-danger";
    case "denied": return "bg-warning/10 text-warning";
    default: return "bg-surface-muted text-text-muted";
  }
}

export function Audit() {
  const { workspace } = useSession();
  const [items, setItems] = useState<AuditEntry[]>([]);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [action, setAction] = useState("");
  const [resourceType, setResourceType] = useState("");
  const [result, setResult] = useState("");
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(20);

  const load = useCallback(() => {
    if (!workspace) return;
    setLoading(true);
    const query = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    if (action) query.set("action", action);
    if (resourceType.trim()) query.set("resource_type", resourceType.trim());
    if (result) query.set("result", result);
    api.get<{ audit: AuditEntry[]; pagination: PaginationMeta }>(`/audit?${query}`)
      .then((r) => { setItems(r.audit); setMeta(r.pagination); })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat log audit"))
      .finally(() => setLoading(false));
  }, [workspace, page, perPage, action, resourceType, result]);

  useEffect(load, [load]);
  useEffect(() => { setPage(1); }, [action, resourceType, result, perPage]);

  const selectClass =
    "min-h-[44px] cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 md:min-h-0 md:py-1.5";

  return (
    <div>
      <HeroBand
        title="Logs & Audit"
        description="Catatan append-only setiap mutasi sensitif di workspace ini: siapa melakukan apa, pada resource mana, dan hasilnya."
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-2 text-[13px] text-text-muted">
          Aksi
          <select aria-label="Filter aksi" value={action} onChange={(e) => setAction(e.target.value)} className={selectClass}>
            {ACTION_GROUPS.map((g) => <option key={g.value} value={g.value}>{g.label}</option>)}
          </select>
        </label>
        <label className="flex items-center gap-2 text-[13px] text-text-muted">
          Hasil
          <select aria-label="Filter hasil" value={result} onChange={(e) => setResult(e.target.value)} className={selectClass}>
            <option value="">Semua</option>
            <option value="success">Success</option>
            <option value="failed">Failed</option>
            <option value="denied">Denied</option>
          </select>
        </label>
        <label className="flex items-center gap-2 text-[13px] text-text-muted">
          Resource
          <input
            value={resourceType}
            onChange={(e) => setResourceType(e.target.value)}
            placeholder="mis. skill, agent, room"
            aria-label="Filter tipe resource"
            className="min-h-[44px] w-full min-w-0 flex-1 rounded-md border border-border bg-surface px-2.5 text-[13px] text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/30 md:min-h-0 md:w-48 md:flex-none md:py-1.5"
          />
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat log audit…</Card>
      ) : items.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <ScrollText className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          Tidak ada event audit yang cocok dengan filter saat ini.
        </Card>
      ) : (
        <>
        <ul className="mt-4 flex flex-col gap-3 md:hidden">
          {items.map((a) => (
            <li key={a.id}>
              <Card className="p-4">
                <div className="flex items-start justify-between gap-3">
                  <p className="min-w-0 break-all font-mono text-[13px] font-semibold text-text">{a.action}</p>
                  <span className={`shrink-0 rounded-full px-2.5 py-1 text-[12px] font-semibold capitalize ${resultClass(a.result)}`}>{a.result}</span>
                </div>
                <p className="mt-1 text-[12px] text-text-muted">{fmtDate(a.created_at)}</p>
                <dl className="mt-2 space-y-1 text-[12px]">
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Resource</dt><dd className="min-w-0 break-all text-right font-semibold text-text">{a.resource_type} · {a.resource_id}</dd></div>
                  <div className="flex justify-between gap-3"><dt className="shrink-0 text-text-muted">Aktor</dt><dd className="min-w-0 break-all text-right font-semibold capitalize text-text">{a.actor_type} · {a.actor_id}</dd></div>
                </dl>
              </Card>
            </li>
          ))}
        </ul>
        <Card className="mt-4 hidden overflow-x-auto p-0 md:block">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-3">Waktu</th><th className="px-4 py-3">Aksi</th><th className="px-4 py-3">Resource</th><th className="px-4 py-3">Aktor</th><th className="px-4 py-3">Hasil</th>
            </tr></thead>
            <tbody>
              {items.map((a) => (
                <tr key={a.id} className="border-b border-border last:border-0 hover:bg-surface-muted/50">
                  <td className="whitespace-nowrap px-4 py-3 text-[13px] text-text-muted">{fmtDate(a.created_at)}</td>
                  <td className="px-4 py-3 font-mono text-[12px] font-semibold text-text">{a.action}</td>
                  <td className="px-4 py-3">
                    <span className="text-text">{a.resource_type}</span>
                    <span className="block max-w-[200px] truncate font-mono text-[11px] text-text-muted" title={a.resource_id}>{a.resource_id}</span>
                  </td>
                  <td className="px-4 py-3">
                    <span className="capitalize text-text">{a.actor_type}</span>
                    <span className="block max-w-[160px] truncate font-mono text-[11px] text-text-muted" title={a.actor_id}>{a.actor_id}</span>
                  </td>
                  <td className="px-4 py-3">
                    <span className={`inline-flex rounded-full px-2 py-0.5 text-[11px] font-semibold capitalize ${resultClass(a.result)}`}>{a.result}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        </>
      )}

      {meta && meta.total_items > 0 && (
        <div className="mt-5">
          <Pagination
            page={meta.page}
            pageCount={Math.max(1, meta.total_pages)}
            total={meta.total_items}
            noun="event"
            pageSize={meta.per_page}
            pageSizeOptions={PAGE_SIZES}
            onPage={setPage}
            onPageSize={setPerPage}
          />
        </div>
      )}
    </div>
  );
}
