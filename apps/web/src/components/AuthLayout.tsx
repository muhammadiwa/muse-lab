import { type ReactNode } from "react";
import { Bot, Layers, Share2 } from "lucide-react";
import { BrandLogo } from "./BrandLogo";
import { OrganicWaveBackground } from "./OrganicWaveBackground";

/**
 * Single authentication shell shared by Login and Register.
 * Outer card dimensions are fixed and identical for both pages; only the
 * inner content slot varies. On exceptionally short viewports the content
 * slot scrolls internally instead of clipping or hiding fields.
 */
export function AuthLayout({
  children,
  mascotSrc,
}: {
  children: ReactNode;
  mascotSrc: string;
}) {
  return (
    <div className="relative flex min-h-[100svh] items-center justify-center bg-bg px-4 py-6">
      <OrganicWaveBackground />

      <div
        className="relative z-10 flex w-full max-w-[480px] flex-col overflow-hidden rounded-card border border-border/60 bg-surface p-6 shadow-auth sm:px-8 sm:py-7"
        style={{ height: "min(740px, calc(100svh - 48px))" }}
      >
        <BrandLogo />

        <div className="perspective-600 relative mx-auto mt-3 h-[120px] w-full max-w-[260px] sm:h-[128px]">
          {/* mint wave band inside the card, behind the mascot */}
          <svg
            className="absolute -inset-x-24 bottom-0 h-12 w-[calc(100%+192px)]"
            viewBox="0 0 480 48"
            preserveAspectRatio="none"
            fill="none"
            aria-hidden="true"
          >
            <g className="wave-a">
              <path
                d="M-80 30C80 8 150 40 240 24C330 10 400 4 560 18V48H-80Z"
                fill="#DDF5E6"
                opacity="0.9"
              />
            </g>
            <g className="wave-b">
              <path
                d="M-80 38C90 26 180 44 260 36C340 28 410 22 560 32V48H-80Z"
                fill="#B9EBCB"
                opacity="0.55"
              />
            </g>
          </svg>

          <img
            src={mascotSrc}
            alt=""
            aria-hidden="true"
            className="relative h-full w-full object-contain motion-safe:animate-[fade-up_0.5s_ease-out]"
          />
          <span
            className="chip-3d absolute -left-8 top-3 rounded-xl bg-brand-100/90 p-2.5 shadow-card"
            style={{ "--tilt": "-6deg", animationDuration: "5.5s" } as React.CSSProperties}
          >
            <Bot className="h-5 w-5 text-brand-700" />
          </span>
          <span
            className="chip-3d absolute -right-8 top-0 rounded-xl bg-brand-100/90 p-2.5 shadow-card"
            style={{ "--tilt": "6deg", animationDuration: "6.5s", animationDelay: "-2s" } as React.CSSProperties}
          >
            <Layers className="h-5 w-5 text-brand-700" />
          </span>
          <span
            className="chip-3d absolute -right-12 bottom-6 rounded-xl bg-brand-100/90 p-2.5 shadow-card"
            style={{ "--tilt": "3deg", animationDuration: "7s", animationDelay: "-4s" } as React.CSSProperties}
          >
            <Share2 className="h-5 w-5 text-brand-700" />
          </span>
        </div>

        {/* mint waves inside the card bottom, behind the footer */}
        <svg
          className="pointer-events-none absolute inset-x-0 bottom-0 h-16 w-full"
          viewBox="0 0 480 64"
          preserveAspectRatio="none"
          fill="none"
          aria-hidden="true"
        >
          <g className="wave-a">
            <path
              d="M-80 34C90 18 170 44 260 34C350 24 420 14 560 26V64H-80Z"
              fill="#DDF5E6"
              opacity="0.8"
            />
          </g>
          <g className="wave-b">
            <path
              d="M-80 46C100 36 200 54 300 46C380 40 430 34 560 42V64H-80Z"
              fill="#B9EBCB"
              opacity="0.5"
            />
          </g>
        </svg>

        <div
          key={mascotSrc}
          className="relative z-10 mt-2 flex min-h-0 flex-1 flex-col overflow-y-auto motion-safe:animate-[fade-up_0.35s_ease-out]"
        >
          {children}
        </div>
      </div>
    </div>
  );
}