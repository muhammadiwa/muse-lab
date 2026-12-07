export function Mascot({ className = "" }: { className?: string }) {
  return (
    <svg viewBox="0 0 220 170" className={className} aria-hidden="true">
      {/* hoodie / body */}
      <path d="M70 152c0-26 18-40 40-40s40 14 40 40v8H70v-8z" fill="#EAD9C4" />
      {/* head */}
      <circle cx="110" cy="78" r="34" fill="#F6E3CA" />
      {/* headphone band */}
      <path d="M76 74a34 34 0 0 1 68 0" fill="none" stroke="#2F9E63" strokeWidth="8" strokeLinecap="round" />
      {/* ear cups */}
      <rect x="68" y="70" width="12" height="22" rx="6" fill="#2F9E63" />
      <rect x="140" y="70" width="12" height="22" rx="6" fill="#2F9E63" />
      {/* eyes */}
      <circle cx="98" cy="78" r="3.4" fill="#3B2F2A" />
      <circle cx="122" cy="78" r="3.4" fill="#3B2F2A" />
      {/* blush */}
      <circle cx="92" cy="88" r="4" fill="#F3C7B0" opacity="0.8" />
      <circle cx="128" cy="88" r="4" fill="#F3C7B0" opacity="0.8" />
      {/* smile */}
      <path d="M104 90q6 5 12 0" fill="none" stroke="#3B2F2A" strokeWidth="2.4" strokeLinecap="round" />
      {/* laptop screen */}
      <rect x="78" y="118" width="64" height="40" rx="6" fill="#DDE3E0" />
      <rect x="82" y="122" width="56" height="32" rx="4" fill="#F4F7F5" />
      {/* M on screen */}
      <path
        d="M98 146l6-14 5 9 5-9 6 14"
        fill="none"
        stroke="#1B8A4C"
        strokeWidth="4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      {/* laptop base */}
      <rect x="70" y="156" width="80" height="7" rx="3.5" fill="#C9D2CD" />
    </svg>
  );
}