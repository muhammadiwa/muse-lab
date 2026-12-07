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

      {/* left mid organic swell */}
      <svg
        className="absolute -left-44 top-[36%] h-[420px] w-[420px] opacity-60"
        viewBox="0 0 420 420"
        fill="none"
      >
        <path
          d="M60 210c0-90 70-160 160-160s150 60 150 150-60 170-150 170S60 300 60 210Z"
          fill="#DDF5E6"
        />
        <path
          d="M110 220c0-60 45-105 105-105s100 40 100 100-45 115-100 115S110 280 110 220Z"
          fill="#B9EBCB"
          opacity="0.5"
        />
      </svg>

      {/* right mid organic swell */}
      <svg
        className="absolute -right-44 top-[16%] h-[380px] w-[380px] opacity-50"
        viewBox="0 0 380 380"
        fill="none"
      >
        <path
          d="M50 190c0-80 65-140 145-140s135 55 135 135-55 155-135 155S50 270 50 190Z"
          fill="#DDF5E6"
        />
      </svg>

      {/* bottom layered waves */}
      <svg
        className="absolute inset-x-0 bottom-0 h-[42vh] min-h-[220px] w-full"
        viewBox="0 0 1440 420"
        preserveAspectRatio="none"
        fill="none"
      >
        <g className="wave-a">
          <path
            d="M-80 180C240 120 420 260 720 220C1020 180 1200 80 1520 140V420H-80Z"
            fill="#DDF5E6"
            opacity="0.85"
          />
        </g>
        <g className="wave-b">
          <path
            d="M-80 260C260 200 520 320 820 280C1120 240 1280 180 1520 220V420H-80Z"
            fill="#B9EBCB"
            opacity="0.5"
          />
        </g>
        {/* saturated emerald swell, bottom-left */}
        <g className="wave-c">
          <path
            d="M-80 300C160 260 320 340 520 330C700 322 820 300 960 320V420H-80Z"
            fill="#35B36A"
            opacity="0.35"
          />
        </g>
        <g className="wave-b">
          <path
            d="M-80 360C220 330 460 392 760 368C1040 346 1240 330 1520 350V420H-80Z"
            fill="#078443"
            opacity="0.12"
          />
        </g>
      </svg>
    </div>
  );
}