export function OrganicWaveBackground() {
  return (
    <div className="pointer-events-none absolute inset-0 overflow-hidden" aria-hidden="true">
      {/* top-right corner accent */}
      <svg
        className="absolute -right-28 -top-28 h-80 w-80 opacity-40"
        viewBox="0 0 320 320"
        fill="none"
      >
        <path
          d="M160 20c60 10 120 50 130 110s-30 130-90 150-140-10-160-70S100 10 160 20Z"
          fill="#DDF5E6"
        />
        <path
          d="M180 60c40 8 80 36 86 76s-22 88-62 100-94-8-108-48S140 52 180 60Z"
          fill="#B9EBCB"
          opacity="0.5"
        />
      </svg>

      {/* bottom layered waves */}
      <svg
        className="absolute inset-x-0 bottom-0 h-[42vh] min-h-[220px] w-full"
        viewBox="0 0 1440 420"
        preserveAspectRatio="none"
        fill="none"
      >
        <path
          d="M0 180C240 120 420 260 720 220C1020 180 1200 80 1440 140V420H0Z"
          fill="#DDF5E6"
          opacity="0.85"
        />
        <g className="wave-drift">
          <path
            d="M-40 260C260 200 520 320 820 280C1120 240 1280 180 1480 220V420H-40Z"
            fill="#B9EBCB"
            opacity="0.5"
          />
        </g>
        <path
          d="M0 340C300 300 600 380 900 350C1150 325 1300 300 1440 320V420H0Z"
          fill="#078443"
          opacity="0.1"
        />
      </svg>
    </div>
  );
}