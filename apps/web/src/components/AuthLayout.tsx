import { type ReactNode } from "react";
import { Bot, Layers, Share2 } from "lucide-react";
import { BrandLogo } from "./BrandLogo";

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
      <div
        className="relative z-10 flex w-full max-w-[480px] flex-col overflow-hidden rounded-card border border-border/60 bg-surface p-6 shadow-auth sm:px-8 sm:py-7"
        style={{ height: "min(740px, calc(100svh - 48px))" }}
      >
        <BrandLogo />

        {/* full-card-width mascot row with ocean wave band */}
        <div className="relative -mx-6 mt-3 h-[120px] sm:-mx-8 sm:h-[128px]">
          <svg
            className="absolute inset-x-0 bottom-0 h-12 w-full"
            viewBox="0 0 480 48"
            preserveAspectRatio="none"
            fill="none"
            aria-hidden="true"
          >
            <g className="wave-a">
              <path
                d="M-40 30C0 14 40 40 80 30C120 20 160 42 200 30C240 18 280 40 320 28C360 18 400 36 440 26C470 20 500 30 520 26V48H-40Z"
                fill="#DDF5E6"
                opacity="0.9"
              />
            </g>
            <g className="wave-b">
              <path
                d="M-40 38C10 28 50 46 100 38C150 30 190 48 240 38C290 28 330 46 380 36C410 30 450 40 520 32V48H-40Z"
                fill="#B9EBCB"
                opacity="0.55"
              />
            </g>
          </svg>

          <div className="perspective-600 relative mx-auto h-full w-[240px] sm:w-[260px]">
            <img
              src={mascotSrc}
              alt=""
              aria-hidden="true"
              className="h-full w-full object-contain motion-safe:animate-[fade-up_0.5s_ease-out]"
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
        </div>

        {/* ocean waves inside the card bottom, full card width */}
        <svg
          className="pointer-events-none absolute inset-x-0 bottom-0 h-20 w-full"
          viewBox="0 0 480 80"
          preserveAspectRatio="none"
          fill="none"
          aria-hidden="true"
        >
          <g className="wave-a">
            <path
              d="M-40 40C0 20 40 48 80 34C120 20 160 50 200 36C240 22 280 50 320 34C360 20 400 46 440 32C470 22 500 36 520 30V80H-40Z"
              fill="#DDF5E6"
              opacity="0.85"
            />
          </g>
          <g className="wave-b">
            <path
              d="M-40 56C20 44 60 64 120 52C180 40 220 64 280 52C340 40 380 62 440 50C470 44 500 52 520 48V80H-40Z"
              fill="#B9EBCB"
              opacity="0.5"
            />
          </g>
          <g className="wave-c">
            <path
              d="M-40 68C30 60 70 74 130 66C190 58 230 74 290 66C350 58 390 72 450 64C480 60 500 66 520 62V80H-40Z"
              fill="#35B36A"
              opacity="0.25"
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