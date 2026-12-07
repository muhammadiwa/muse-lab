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
            <g className="wave-run-rev">
              <path
                d="M-480 26C-454 19 -426 19 -400 26C-374 33 -346 33 -320 26C-294 19 -266 19 -240 26C-214 33 -186 33 -160 26C-134 19 -106 19 -80 26C-54 33 -26 33 0 26C26 19 54 19 80 26C106 33 134 33 160 26C186 19 214 19 240 26C266 33 294 33 320 26C346 19 374 19 400 26C426 33 454 33 480 26C506 19 534 19 560 26C586 33 614 33 640 26C666 19 694 19 720 26C746 33 774 33 800 26C826 19 854 19 880 26C906 33 934 33 960 26V48H-480Z"
                fill="#DDF5E6"
                opacity="0.9"
              />
            </g>
            <g className="wave-run">
              <path
                d="M-480 34C-454 39 -426 39 -400 34C-374 29 -346 29 -320 34C-294 39 -266 39 -240 34C-214 29 -186 29 -160 34C-134 39 -106 39 -80 34C-54 29 -26 29 0 34C26 39 54 39 80 34C106 29 134 29 160 34C186 39 214 39 240 34C266 29 294 29 320 34C346 39 374 39 400 34C426 29 454 29 480 34C506 39 534 39 560 34C586 29 614 29 640 34C666 39 694 39 720 34C746 29 774 29 800 34C826 39 854 39 880 34C906 29 934 29 960 34V48H-480Z"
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
          <g className="wave-run-slow">
            <path
              d="M-480 34C-454 24 -426 24 -400 34C-374 44 -346 44 -320 34C-294 24 -266 24 -240 34C-214 44 -186 44 -160 34C-134 24 -106 24 -80 34C-54 44 -26 44 0 34C26 24 54 24 80 34C106 44 134 44 160 34C186 24 214 24 240 34C266 44 294 44 320 34C346 24 374 24 400 34C426 44 454 44 480 34C506 24 534 24 560 34C586 44 614 44 640 34C666 24 694 24 720 34C746 44 774 44 800 34C826 24 854 24 880 34C906 44 934 44 960 34V80H-480Z"
              fill="#DDF5E6"
              opacity="0.85"
            />
          </g>
          <g className="wave-run-rev">
            <path
              d="M-480 46C-454 54 -426 54 -400 46C-374 38 -346 38 -320 46C-294 54 -266 54 -240 46C-214 38 -186 38 -160 46C-134 54 -106 54 -80 46C-54 38 -26 38 0 46C26 54 54 54 80 46C106 38 134 38 160 46C186 54 214 54 240 46C266 38 294 38 320 46C346 54 374 54 400 46C426 38 454 38 480 46C506 54 534 54 560 46C586 38 614 38 640 46C666 54 694 54 720 46C746 38 774 38 800 46C826 54 854 54 880 46C906 38 934 38 960 46V80H-480Z"
              fill="#B9EBCB"
              opacity="0.5"
            />
          </g>
          <g className="wave-run">
            <path
              d="M-480 60C-454 54 -426 54 -400 60C-374 66 -346 66 -320 60C-294 54 -266 54 -240 60C-214 66 -186 66 -160 60C-134 54 -106 54 -80 60C-54 66 -26 66 0 60C26 54 54 54 80 60C106 66 134 66 160 60C186 54 214 54 240 60C266 66 294 66 320 60C346 54 374 54 400 60C426 66 454 66 480 60C506 54 534 54 560 60C586 66 614 66 640 60C666 54 694 54 720 60C746 66 774 66 800 60C826 54 854 54 880 60C906 66 934 66 960 60V80H-480Z"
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