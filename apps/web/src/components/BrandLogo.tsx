export function BrandLogo({ className = "" }: { className?: string }) {
  return (
    <div className={`flex items-center justify-center gap-3 ${className}`}>
      <svg viewBox="0 0 28 24" className="h-9 w-10" aria-hidden="true">
        <defs>
          <linearGradient id="brand-m" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0" stopColor="#2FA866" />
            <stop offset="1" stopColor="#078443" />
          </linearGradient>
        </defs>
        <path
          d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20"
          fill="none"
          stroke="url(#brand-m)"
          strokeWidth="4.5"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
      <div className="text-left leading-[1.15]">
        <p className="text-[16px] font-extrabold tracking-wide text-text">MUSE</p>
        <p className="text-[16px] font-extrabold tracking-wide text-text">CREATIVE LAB</p>
      </div>
    </div>
  );
}