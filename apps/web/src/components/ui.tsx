import { useEffect, type ReactNode } from "react";
import { Loader2, X } from "lucide-react";

export function Button({
  children,
  onClick,
  type = "button",
  variant = "primary",
  disabled,
  loading,
  className = "",
  ariaLabel,
  title,
  testId,
}: {
  children: ReactNode;
  onClick?: () => void;
  type?: "button" | "submit";
  variant?: "primary" | "secondary" | "ghost";
  disabled?: boolean;
  loading?: boolean;
  className?: string;
  ariaLabel?: string;
  title?: string;
  testId?: string;
}) {
  const base =
    "inline-flex h-[46px] cursor-pointer items-center justify-center gap-2 whitespace-nowrap rounded-md px-3 text-[14px] font-semibold sm:px-4 sm:text-[15px] transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50";
  const variants = {
    primary:
      "bg-gradient-to-r from-brand-700 to-brand-800 text-white shadow-[0_6px_14px_-3px_rgba(7,132,67,0.34)] hover:opacity-95 active:scale-[0.99]",
    secondary:
      "border border-border bg-surface text-text hover:bg-surface-muted active:scale-[0.99]",
    ghost: "text-brand-700 hover:bg-brand-50",
  };
  return (
    <button
      type={type}
      onClick={onClick}
      disabled={disabled || loading}
      aria-label={ariaLabel}
      title={title}
      data-testid={testId}
      className={`${base} ${variants[variant]} ${className}`}
    >
      {loading && <Loader2 className="h-4 w-4 animate-spin" />}
      {children}
    </button>
  );
}

export function Input({
  id,
  label,
  type = "text",
  value,
  onChange,
  placeholder,
  required,
  autoComplete,
  error,
  icon,
  endAdornment,
}: {
  id: string;
  label: string;
  type?: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  required?: boolean;
  autoComplete?: string;
  error?: string;
  icon?: ReactNode;
  endAdornment?: ReactNode;
}) {
  return (
    <div>
      <label htmlFor={id} className="mb-0.5 block text-[13px] font-semibold text-text">
        {label}
      </label>
      <div className="relative">
        {icon && (
          <span className="pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3.5 text-text-muted">
            {icon}
          </span>
        )}
        <input
          id={id}
          type={type}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          required={required}
          autoComplete={autoComplete}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? `${id}-error` : undefined}
          className={`h-11 w-full rounded-md border bg-surface text-base text-text md:text-sm placeholder:text-text-muted/70 transition-colors duration-150 focus:outline-none focus:ring-2 ${
            error
              ? "border-danger focus:ring-danger/30"
              : "border-border hover:border-brand-700/40 focus:border-brand-700 focus:ring-brand-700/20"
          } ${icon ? "pl-10" : "pl-3.5"} ${endAdornment ? "pr-12" : "pr-3.5"}`}
        />
        {endAdornment && (
          <div className="absolute inset-y-0 right-0 flex items-center pr-1">
            {endAdornment}
          </div>
        )}
      </div>
      {error && (
        <p id={`${id}-error`} className="mt-1 text-xs text-danger">
          {error}
        </p>
      )}
    </div>
  );
}

export function Checkbox({
  id,
  checked,
  onChange,
  disabled,
  children,
}: {
  id: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  disabled?: boolean;
  children: ReactNode;
}) {
  return (
    <label
      htmlFor={id}
      className={`flex min-h-[44px] items-center gap-2.5 py-1 text-[13px] leading-snug text-text md:min-h-0 md:py-0 ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
    >
      <input
        id={id}
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
        className="h-5 w-5 shrink-0 cursor-pointer rounded accent-brand-700 disabled:cursor-not-allowed"
      />
      <span>{children}</span>
    </label>
  );
}

// HeroBand is the page header card from the Stitch designs (gradient
// surface with wave decoration, display title, description, actions).
export function HeroBand({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: ReactNode;
}) {
  return (
    <div className="relative mb-5 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
      <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
        <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
        <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
      </svg>
      <div className="relative flex flex-col gap-3 px-4 py-5 lg:flex-row lg:items-start lg:justify-between lg:px-6">
        <div className="min-w-0">
          <h1 className="text-[22px] font-bold leading-[28px] tracking-[-0.3px] text-text md:text-[24px] md:leading-[30px]">{title}</h1>
          {description && (
            <p className="mt-1 hidden max-w-xl text-[14px] leading-[21px] text-text-muted sm:block">{description}</p>
          )}
        </div>
        {actions && (
          <div className="flex shrink-0 flex-wrap items-center gap-2 max-lg:w-full max-lg:[&>*]:flex-1 max-lg:[&>a]:flex max-lg:[&>a>button]:w-full">
            {actions}
          </div>
        )}
      </div>
    </div>
  );
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <div className={`rounded-lg border border-border bg-surface p-5 shadow-card ${className}`}>
      {children}
    </div>
  );
}

export function Modal({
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
    <div
      className="fixed inset-0 z-50 flex items-end justify-center bg-text/30 md:items-center md:p-4"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onClick={onClose}
    >
      <div
        className="max-h-[88dvh] w-full max-w-md overflow-y-auto rounded-t-[20px] border border-border bg-surface p-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))] shadow-popover md:max-h-[calc(100dvh-2rem)] md:rounded-2xl md:p-6"
        onClick={(e) => e.stopPropagation()}
      >
        <span className="mx-auto mb-2 block h-1.5 w-10 rounded-full bg-border md:hidden" aria-hidden="true" />
        <div className="mb-4 flex items-start justify-between gap-3">
          <h2 className="min-w-0 break-words text-lg font-bold text-text">{title}</h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Tutup"
            className="-mr-2 flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-full text-text-muted hover:bg-surface-muted hover:text-text md:mr-0 md:h-8 md:w-8"
          >
            <X className="h-5 w-5 md:h-4 md:w-4" />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

function pageWindow(page: number, pageCount: number): (number | "…")[] {
  if (pageCount <= 7) return Array.from({ length: pageCount }, (_, i) => i + 1);
  const pages = new Set<number>([1, 2, pageCount - 1, pageCount, page - 1, page, page + 1]);
  const sorted = [...pages].filter((p) => p >= 1 && p <= pageCount).sort((x, y) => x - y);
  const out: (number | "…")[] = [];
  let prev = 0;
  for (const p of sorted) {
    if (prev && p - prev > 1) out.push("…");
    out.push(p);
    prev = p;
  }
  return out;
}

// Pagination renders range text, numbered pages, prev/next, and an
// optional page-size selector. Renders nothing when a single page
// fits and no size selector is offered.
export function Pagination({
  page,
  pageCount,
  total,
  noun = "item",
  pageSize,
  pageSizeOptions,
  onPage,
  onPageSize,
}: {
  page: number;
  pageCount: number;
  total: number;
  noun?: string;
  pageSize?: number;
  pageSizeOptions?: number[];
  onPage: (page: number) => void;
  onPageSize?: (size: number) => void;
}) {
  if (total === 0 || (pageCount <= 1 && !onPageSize)) return null;
  const size = pageSize ?? 10;
  const from = (page - 1) * size + 1;
  const to = Math.min(page * size, total);
  // Idle and active styles are mutually exclusive class sets. Mixing a
  // base bg/text color with active overrides makes the stylesheet order
  // decide the winner, which left the active page number white on white.
  const btnBase = "inline-flex min-h-[44px] items-center justify-center rounded-md border px-3.5 py-1.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40 md:min-h-0 md:px-2.5 md:text-[12px]";
  const btnIdle = "cursor-pointer border-border bg-surface text-text-muted hover:bg-surface-muted hover:text-text";
  const btnActive = "border-brand-700 bg-brand-700 font-bold text-white";
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 text-[13px] text-text-muted">
      <span>
        Menampilkan {from}–{to} dari {total} {noun}
        {onPageSize && pageSizeOptions && (
          <span className="ml-3 inline-flex items-center gap-1.5">
            per halaman
            <select aria-label="Ukuran halaman" value={size} onChange={(e) => onPageSize(Number(e.target.value))}
              className="min-h-[44px] cursor-pointer rounded-md border border-border bg-surface px-2 py-1 text-[12px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 md:min-h-0 md:px-1.5">
              {pageSizeOptions.map((n) => <option key={n} value={n}>{n}</option>)}
            </select>
          </span>
        )}
      </span>
      <div className="flex items-center gap-1">
        <button type="button" className={`${btnBase} ${btnIdle}`} disabled={page <= 1} onClick={() => onPage(page - 1)}>Sebelumnya</button>
        {pageWindow(page, pageCount).map((p, i) =>
          p === "…" ? (
            <span key={`gap-${i}`} className="hidden px-1 text-text-muted md:inline">…</span>
          ) : p === page ? (
            <span key={p} aria-current="page" className={`${btnBase} ${btnActive} hidden cursor-default md:inline-flex`}>{p}</span>
          ) : (
            <button key={p} type="button" onClick={() => onPage(p)}
              className={`${btnBase} ${btnIdle} hidden md:inline-flex`}>{p}</button>
          ),
        )}
        <button type="button" className={`${btnBase} ${btnIdle}`} disabled={page >= pageCount} onClick={() => onPage(page + 1)}>Berikutnya</button>
      </div>
    </div>
  );
}

export function StatusPill({ status }: { status: string }) {
  const ok = ["connected", "ready", "idle", "online", "active", "succeeded", "published"].includes(status);
  const warn = ["degraded", "reconnect_required", "busy", "running", "queued", "pending", "waiting_approval"].includes(status);
  const bad = ["failed", "cancelled", "error", "denied"].includes(status);
  const cls = ok
    ? "bg-brand-100 text-brand-800"
    : bad
      ? "bg-danger/10 text-danger"
      : warn
        ? "bg-warning/10 text-warning"
        : "bg-surface-muted text-text-muted";
  const label = status.replace(/_/g, " ");
  return (
    <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[12px] font-semibold capitalize md:text-[11px] ${cls}`}>
      <span className={`h-1.5 w-1.5 rounded-full ${ok ? "bg-brand-700" : bad ? "bg-danger" : warn ? "bg-warning" : "bg-text-muted"}`} />
      {label}
    </span>
  );
}