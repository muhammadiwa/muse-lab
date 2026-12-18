import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Check, ShieldQuestion, X } from "lucide-react";
import { api, type Agent, type Approval, type PaginationMeta } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Modal, Pagination, StatusPill } from "../components/ui";

const PAGE_SIZES = [10, 20, 50];

type StatusFilter = "pending" | "approved" | "rejected" | "expired" | "cancelled" | "all";

const STATUS_LABELS: Record<StatusFilter, string> = {
  pending: "Menunggu",
  approved: "Disetujui",
  rejected: "Ditolak",
  expired: "Kedaluwarsa",
  cancelled: "Dibatalkan",
  all: "Semua",
};

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

function riskClass(risk: string): string {
  switch (risk) {
    case "critical": return "bg-danger/10 text-danger";
    case "high": return "bg-warning/10 text-warning";
    case "medium": return "bg-brand-100 text-brand-800";
    default: return "bg-surface-muted text-text-muted";
  }
}

export function Approvals() {
  const { workspace } = useSession();
  const [items, setItems] = useState<Approval[]>([]);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [agentNames, setAgentNames] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [status, setStatus] = useState<StatusFilter>("pending");
  const [risk, setRisk] = useState("");
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(10);
  const [pendingCount, setPendingCount] = useState(0);

  const [deciding, setDeciding] = useState<{ approval: Approval; decision: "approved" | "rejected" } | null>(null);
  const [reviewing, setReviewing] = useState<Approval | null>(null);
  const [searchParams, setSearchParams] = useSearchParams();
  const focusHandled = useRef("");
  const [note, setNote] = useState("");
  const [saving, setSaving] = useState(false);
  const [decideError, setDecideError] = useState("");

  const load = useCallback(() => {
    if (!workspace) return;
    setLoading(true);
    const query = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    if (status !== "all") query.set("status", status);
    if (risk) query.set("risk_level", risk);
    api.get<{ approvals: Approval[]; pagination: PaginationMeta }>(`/approvals?${query}`)
      .then((r) => { setItems(r.approvals); setMeta(r.pagination); })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat persetujuan"))
      .finally(() => setLoading(false));
    api.get<{ pagination: PaginationMeta }>("/approvals?status=pending&per_page=1")
      .then((r) => setPendingCount(r.pagination.total_items))
      .catch(() => {});
  }, [workspace, page, perPage, status, risk]);

  useEffect(load, [load]);

  // ?focus=<id> (from the dashboard urgency block) opens the review
  // detail for that approval; deciding happens inside the detail,
  // never directly from a card.
  useEffect(() => {
    const focus = searchParams.get("focus");
    if (!focus || focusHandled.current === focus) return;
    focusHandled.current = focus;
    api.get<Approval>(`/approvals/${focus}`)
      .then((a) => setReviewing(a))
      .catch(() => {});
  }, [searchParams]);

  function closeReview() {
    setReviewing(null);
    if (searchParams.get("focus")) {
      const next = new URLSearchParams(searchParams);
      next.delete("focus");
      setSearchParams(next, { replace: true });
    }
  }
  useEffect(() => { setPage(1); }, [status, risk, perPage]);
  useEffect(() => {
    if (!workspace) return;
    api.get<{ agents: Agent[] }>("/agents?per_page=100")
      .then((r) => setAgentNames(Object.fromEntries(r.agents.map((a) => [a.id, a.display_name]))))
      .catch(() => {});
  }, [workspace]);

  async function decide() {
    if (!deciding) return;
    setSaving(true);
    setDecideError("");
    try {
      await api.patch(`/approvals/${deciding.approval.id}`, {
        decision: deciding.decision,
        note: note.trim() || undefined,
      });
      setDeciding(null);
      setNote("");
      load();
    } catch (err) {
      setDecideError(err instanceof Error ? err.message : "Gagal menyimpan keputusan");
    } finally {
      setSaving(false);
    }
  }

  return (
    <div>
      <HeroBand
        title="Persetujuan"
        description="Permintaan izin eksekusi berisiko dari agent dan tool gateway. Keputusanmu melanjutkan atau membatalkan eksekusi yang menunggu."
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:overflow-visible md:px-0">
          {(Object.keys(STATUS_LABELS) as StatusFilter[]).map((s) => (
            <Pill key={s} active={status === s} onClick={() => setStatus(s)}>
              {STATUS_LABELS[s]}{s === "pending" && pendingCount > 0 ? ` (${pendingCount})` : ""}
            </Pill>
          ))}
        </div>
        <label className="flex items-center gap-2 text-[13px] text-text-muted">
          Risiko
          <select
            aria-label="Filter risiko" value={risk} onChange={(e) => setRisk(e.target.value)}
            className="min-h-[44px] cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 md:min-h-0 md:py-1.5"
          >
            <option value="">Semua</option>
            <option value="low">Low</option>
            <option value="medium">Medium</option>
            <option value="high">High</option>
            <option value="critical">Critical</option>
          </select>
        </label>
      </div>

      {loading ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">Memuat persetujuan…</Card>
      ) : items.length === 0 ? (
        <Card className="mt-4 py-12 text-center text-sm text-text-muted">
          <ShieldQuestion className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {status === "pending"
            ? "Tidak ada persetujuan yang menunggu. Eksekusi berisiko akan muncul di sini."
            : "Tidak ada persetujuan dengan filter saat ini."}
        </Card>
      ) : (
        <div className="mt-4 space-y-3">
          {items.map((a) => (
            <Card key={a.id} className="p-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <StatusPill status={a.status} />
                    <span className={`inline-flex rounded-full px-2 py-0.5 text-[11px] font-semibold capitalize ${riskClass(a.risk_level)}`}>
                      risiko {a.risk_level}
                    </span>
                    <span className="text-[11px] uppercase tracking-wide text-text-muted">{a.resource_type.replace(/_/g, " ")}</span>
                  </div>
                  <p className="mt-2 break-words text-sm font-semibold text-text">{a.action_summary}</p>
                  <p className="mt-1 text-[12px] text-text-muted">
                    {a.requested_by_agent_id
                      ? `Diminta agent ${agentNames[a.requested_by_agent_id] ?? a.requested_by_agent_id.slice(0, 8)}`
                      : "Diminta sistem"}
                    {` · ${fmtDate(a.created_at)}`}
                    {a.expires_at && a.status === "pending" ? ` · kedaluwarsa ${fmtDate(a.expires_at)}` : ""}
                    {a.decided_at ? ` · diputuskan ${fmtDate(a.decided_at)}` : ""}
                  </p>
                  {a.decision_note && (
                    <p className="mt-1 break-words text-[12px] italic text-text-muted">Catatan: {a.decision_note}</p>
                  )}
                </div>
                {a.status === "pending" && (
                  <div className="flex w-full shrink-0 gap-2 lg:w-auto">
                    <Button className="flex-1 lg:flex-none" onClick={() => setReviewing(a)}>
                      Tinjau Detail
                    </Button>
                    <Button variant="secondary" className="hidden lg:inline-flex" onClick={() => { setDeciding({ approval: a, decision: "approved" }); setNote(""); setDecideError(""); }}>
                      <Check className="h-4 w-4" /> Setujui
                    </Button>
                    <Button variant="secondary" className="hidden lg:inline-flex" onClick={() => { setDeciding({ approval: a, decision: "rejected" }); setNote(""); setDecideError(""); }}>
                      <X className="h-4 w-4" /> Tolak
                    </Button>
                  </div>
                )}
              </div>
            </Card>
          ))}
        </div>
      )}

      {meta && meta.total_items > 0 && (
        <div className="mt-5">
          <Pagination
            page={meta.page}
            pageCount={Math.max(1, meta.total_pages)}
            total={meta.total_items}
            noun="persetujuan"
            pageSize={meta.per_page}
            pageSizeOptions={PAGE_SIZES}
            onPage={setPage}
            onPageSize={setPerPage}
          />
        </div>
      )}

      <Modal open={reviewing !== null} title="Detail Persetujuan" onClose={closeReview}>
        {reviewing && (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <StatusPill status={reviewing.status} />
              <span className={`inline-flex rounded-full px-2.5 py-1 text-[12px] font-semibold capitalize ${riskClass(reviewing.risk_level)}`}>
                risiko {reviewing.risk_level}
              </span>
              <span className="text-[12px] uppercase tracking-wide text-text-muted">{reviewing.resource_type.replace(/_/g, " ")}</span>
            </div>
            <p className="break-words text-[15px] font-semibold leading-[22px] text-text">{reviewing.action_summary}</p>
            <dl className="space-y-1.5 rounded-lg bg-surface-muted p-3 text-[13px]">
              <div className="flex justify-between gap-3"><dt className="text-text-muted">Diminta oleh</dt><dd className="text-right font-semibold text-text">{reviewing.requested_by_agent_id ? (agentNames[reviewing.requested_by_agent_id] ?? reviewing.requested_by_agent_id.slice(0, 8)) : "Sistem"}</dd></div>
              <div className="flex justify-between gap-3"><dt className="text-text-muted">Dibuat</dt><dd className="font-semibold text-text">{fmtDate(reviewing.created_at)}</dd></div>
              {reviewing.expires_at && <div className="flex justify-between gap-3"><dt className="text-text-muted">Kedaluwarsa</dt><dd className="font-semibold text-text">{fmtDate(reviewing.expires_at)}</dd></div>}
              <div className="flex justify-between gap-3"><dt className="text-text-muted">Resource</dt><dd className="break-all text-right font-mono text-[12px] text-text">{reviewing.resource_id}</dd></div>
            </dl>
            <p className="text-[12px] leading-[18px] text-text-muted">
              Menyetujui akan melanjutkan eksekusi yang menunggu; menolak akan membatalkannya.
              Periksa ringkasan aksi dan risikonya sebelum memutuskan.
            </p>
            {reviewing.status === "pending" ? (
              <div className="flex gap-2">
                <Button className="flex-1" onClick={() => { setDeciding({ approval: reviewing, decision: "approved" }); setNote(""); setDecideError(""); closeReview(); }}>
                  <Check className="h-4 w-4" /> Setujui
                </Button>
                <Button variant="secondary" className="flex-1" onClick={() => { setDeciding({ approval: reviewing, decision: "rejected" }); setNote(""); setDecideError(""); closeReview(); }}>
                  <X className="h-4 w-4" /> Tolak
                </Button>
              </div>
            ) : (
              <Button variant="secondary" className="w-full" onClick={closeReview}>Tutup</Button>
            )}
          </div>
        )}
      </Modal>

      <Modal
        open={deciding !== null}
        title={deciding?.decision === "approved" ? "Setujui Permintaan" : "Tolak Permintaan"}
        onClose={() => setDeciding(null)}
      >
        {deciding && (
          <div className="space-y-3">
            {decideError && <p className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-[13px] text-danger">{decideError}</p>}
            <p className="text-sm text-text">{deciding.approval.action_summary}</p>
            <p className="text-[12px] text-text-muted">
              Risiko {deciding.approval.risk_level} · {deciding.approval.resource_type.replace(/_/g, " ")}
              {deciding.decision === "approved"
                ? " — eksekusi yang menunggu akan dilanjutkan."
                : " — eksekusi yang menunggu akan dibatalkan."}
            </p>
            <div>
              <label htmlFor="approval-note" className="mb-0.5 block text-[13px] font-semibold text-text">Catatan (opsional)</label>
              <textarea
                id="approval-note" value={note} onChange={(e) => setNote(e.target.value)} rows={3}
                placeholder="Alasan keputusan…"
                className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
            </div>
            <div className="flex gap-2">
              <Button loading={saving} className="flex-1" onClick={decide}>
                {deciding.decision === "approved" ? "Ya, Setujui" : "Ya, Tolak"}
              </Button>
              <Button variant="secondary" onClick={() => setDeciding(null)}>Batal</Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}

function Pill({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-3 md:py-1.5 ${active ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>{children}</button>
  );
}
