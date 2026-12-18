import { useEffect, useState, type ReactNode } from "react";
import { ChevronDown, Loader2, X } from "lucide-react";

// Shared mobile primitives (<768px). Desktop keeps its existing layout;
// these only render below the md breakpoint or when a page explicitly
// switches to its mobile presentation via useIsMobile().

export function useIsMobile(): boolean {
  const [mobile, setMobile] = useState(
    () => typeof window !== "undefined" && window.matchMedia("(max-width: 767px)").matches,
  );
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 767px)");
    const onChange = () => setMobile(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);
  return mobile;
}

export function CountBadge({ count, label }: { count: number; label: string }) {
  if (count <= 0) return null;
  return (
    <span
      aria-label={`${count} ${label}`}
      className="absolute -right-1 -top-1 flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-danger px-1 text-[11px] font-bold leading-none text-white ring-2 ring-surface"
    >
      {count > 99 ? "99+" : count}
    </span>
  );
}

// Bottom sheet used for "Lainnya", account menu, and MCP invocation
// detail on mobile. Only opens on demand, always closable (scrim,
// handle area button, Escape), and respects the safe-area inset.
export function MobileSheet({
  open,
  title,
  onClose,
  children,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div className="fixed inset-0 z-[80] md:hidden" role="dialog" aria-modal="true" aria-label={title}>
      <button
        type="button"
        aria-label="Tutup"
        onClick={onClose}
        className="absolute inset-0 h-full w-full cursor-pointer bg-text/40"
      />
      <div className="absolute inset-x-0 bottom-0 flex max-h-[88dvh] flex-col rounded-t-[20px] border-t border-border bg-surface shadow-popover">
        <div className="shrink-0 px-4 pb-1 pt-2">
          <span className="mx-auto block h-1.5 w-10 rounded-full bg-border" aria-hidden="true" />
          <div className="flex items-center justify-between gap-3">
            <h2 className="text-[16px] font-bold text-text">{title}</h2>
            <button
              type="button"
              onClick={onClose}
              aria-label="Tutup panel"
              className="-mr-2 flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <X className="h-5 w-5" />
            </button>
          </div>
        </div>
        <div className="min-h-0 overflow-y-auto px-4 pb-[calc(1rem+env(safe-area-inset-bottom))]">
          {children}
        </div>
      </div>
    </div>
  );
}

// "Muat lebih banyak" replaces numbered pagination on mobile lists:
// items accumulate instead of jumping between pages.
export function LoadMore({
  shown,
  total,
  noun,
  loading,
  onLoadMore,
}: {
  shown: number;
  total: number;
  noun: string;
  loading?: boolean;
  onLoadMore: () => void;
}) {
  if (total <= 0) return null;
  return (
    <div className="mt-4">
      <p className="mb-2 text-center text-[12px] text-text-muted" aria-live="polite">
        Menampilkan {shown} dari {total} {noun}
      </p>
      {shown < total && (
        <button
          type="button"
          onClick={onLoadMore}
          disabled={loading}
          className="flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-2 rounded-md border border-border bg-surface px-4 text-[14px] font-semibold text-brand-800 transition-colors hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : <ChevronDown className="h-4 w-4" />}
          {loading ? "Memuat…" : "Muat lebih banyak"}
        </button>
      )}
    </div>
  );
}

export function relTimeShort(iso?: string): string {
  if (!iso) return "—";
  const diff = Date.now() - new Date(iso).getTime();
  const m = Math.floor(diff / 60000);
  if (m < 1) return "baru saja";
  if (m < 60) return `${m} mnt lalu`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h} jam lalu`;
  const d = Math.floor(h / 24);
  if (d < 30) return `${d} hari lalu`;
  return new Date(iso).toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" });
}

export function clockLabel(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const today = new Date();
  const sameDay = d.toDateString() === today.toDateString();
  const time = d.toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" });
  return sameDay
    ? time
    : `${d.toLocaleDateString("id-ID", { day: "numeric", month: "short" })} ${time}`;
}
