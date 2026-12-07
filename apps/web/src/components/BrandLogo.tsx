export function BrandLogo({ className = "" }: { className?: string }) {
  return (
    <div className={`flex items-center justify-center gap-2.5 ${className}`}>
      <svg viewBox="0 0 28 24" className="h-7 w-8" aria-hidden="true">
        <defs>
          <linearGradient id="brand-m" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0" stopColor="#2FA866" />
            <stop offset="1" stopColor="#0B7A4B" />
          </linearGradient>
        </defs>
        <path
          d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20"
          fill="none"
          stroke="url(#brand-m)"
          strokeWidth="4"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
      <div className="text-left leading-tight">
        <p className="text-sm font-extrabold tracking-wide text-text">MUSE</p>
        <p className="text-sm font-extrabold tracking-wide text-text">CREATIVE LAB</p>
      </div>
    </div>
  );
}