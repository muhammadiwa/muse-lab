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
        className="relative z-10 flex w-full max-w-[480px] flex-col rounded-card border border-border/60 bg-surface p-6 shadow-auth sm:px-8 sm:py-7"
        style={{ height: "min(780px, calc(100svh - 48px))" }}
      >
        <BrandLogo />

        <div className="relative mx-auto mt-3 h-[96px] w-full max-w-[240px] sm:h-[100px]">
          <img
            src={mascotSrc}
            alt=""
            aria-hidden="true"
            className="h-full w-full object-contain motion-safe:animate-[fade-up_0.5s_ease-out]"
          />
          <span className="absolute -left-3 top-2 rounded-lg bg-brand-100/80 p-2">
            <Bot className="h-4 w-4 text-brand-700" />
          </span>
          <span className="absolute -right-3 top-0 rounded-lg bg-brand-100/80 p-2">
            <Layers className="h-4 w-4 text-brand-700" />
          </span>
          <span className="absolute -right-5 bottom-2 rounded-lg bg-brand-100/80 p-2">
            <Share2 className="h-4 w-4 text-brand-700" />
          </span>
        </div>

        <div
          key={mascotSrc}
          className="mt-2 flex min-h-0 flex-1 flex-col overflow-y-auto motion-safe:animate-[fade-up_0.35s_ease-out]"
        >
          {children}
        </div>
      </div>
    </div>
  );
}