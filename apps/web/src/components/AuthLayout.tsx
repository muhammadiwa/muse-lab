import { type ReactNode } from "react";
import { Bot, Layers, Share2 } from "lucide-react";
import { BrandLogo } from "./BrandLogo";

export function AuthLayout({
  children,
  mascotSrc,
}: {
  children: ReactNode;
  mascotSrc: string;
}) {
  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-hidden bg-gradient-to-b from-[#F5FBF7] via-[#EDF8F0] to-[#E3F4E9] px-4 py-10">
      {/* ambient blobs */}
      <div className="pointer-events-none absolute -right-24 -top-24 h-96 w-96 rounded-full bg-brand-100/60 blur-3xl" />
      <div className="pointer-events-none absolute -left-24 bottom-0 h-80 w-80 rounded-full bg-brand-100/50 blur-3xl" />

      {/* waves */}
      <svg
        className="pointer-events-none absolute inset-x-0 bottom-0 h-56 w-full"
        viewBox="0 0 1440 320"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <path
          d="M0,224 C240,160 480,288 720,256 C960,224 1200,96 1440,160 L1440,320 L0,320 Z"
          fill="#DFF2E5"
          opacity="0.7"
        />
        <path
          d="M0,288 C320,224 640,320 960,288 C1200,264 1320,224 1440,240 L1440,320 L0,320 Z"
          fill="#CFEBD8"
          opacity="0.9"
        />
      </svg>

      <div className="relative z-10 w-full max-w-md motion-safe:animate-[fade-up_0.45s_ease-out]">
        <div className="rounded-3xl bg-white/95 px-8 py-10 shadow-popover backdrop-blur-sm sm:px-10">
          <BrandLogo />

          {/* mascot + floating chips */}
          <div className="relative mx-auto mt-6 h-44 w-56">
            <img
              src={mascotSrc}
              alt=""
              aria-hidden="true"
              className="h-full w-full object-contain drop-shadow-sm"
            />
            <span className="absolute -left-6 top-4 animate-float rounded-xl bg-brand-50 p-2.5 shadow-card">
              <Bot className="h-5 w-5 text-brand-700" />
            </span>
            <span className="absolute -right-7 top-0 animate-float-slow rounded-xl bg-brand-50 p-2.5 shadow-card">
              <Layers className="h-5 w-5 text-brand-700" />
            </span>
            <span className="absolute -right-4 bottom-6 animate-float rounded-xl bg-brand-50 p-2.5 shadow-card">
              <Share2 className="h-5 w-5 text-brand-700" />
            </span>
          </div>

          <div className="mt-6">{children}</div>
        </div>
      </div>
    </div>
  );
}