import { type ReactNode } from "react";
import { Sparkles, Bot, Users, MessagesSquare } from "lucide-react";

const FEATURES = [
  { icon: Bot, label: "Kelola agent & persona dalam satu tempat" },
  { icon: MessagesSquare, label: "Ruang kolaborasi multi-agent" },
  { icon: Users, label: "Hubungkan akun Muse Anda dengan aman" },
];

export function AuthLayout({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-screen">
      {/* Brand panel */}
      <div className="relative hidden w-1/2 overflow-hidden bg-brand-900 lg:block">
        <div className="absolute inset-0">
          <div className="absolute -left-24 -top-24 h-96 w-96 rounded-full bg-brand-700/40 blur-3xl" />
          <div className="absolute -bottom-32 -right-16 h-[28rem] w-[28rem] rounded-full bg-brand-700/30 blur-3xl" />
          <div className="absolute inset-0 bg-[radial-gradient(circle_at_top_right,rgba(255,255,255,0.06),transparent_60%)]" />
        </div>

        <div className="relative z-10 flex h-full flex-col justify-between p-12 text-white">
          <div className="flex items-center gap-2">
            <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-white/10">
              <Sparkles className="h-5 w-5" />
            </span>
            <span className="text-lg font-semibold tracking-tight">
              Muse Creative Lab
            </span>
          </div>

          <div>
            <h1 className="max-w-md text-4xl font-bold leading-tight tracking-tight">
              Orkestrasi tim AI agent Anda dari satu dashboard
            </h1>
            <p className="mt-4 max-w-md text-brand-100/90">
              Buat persona, bentuk agent room, dan pantau hasil serta penggunaan
              resource dengan kontrol penuh.
            </p>
            <ul className="mt-8 space-y-3">
              {FEATURES.map((f) => (
                <li key={f.label} className="flex items-center gap-3 text-sm text-brand-100/90">
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-white/10">
                    <f.icon className="h-4 w-4" />
                  </span>
                  {f.label}
                </li>
              ))}
            </ul>
          </div>

          <p className="text-xs text-brand-100/60">
            Account bukan Agent. Room bukan Process.
          </p>
        </div>
      </div>

      {/* Form panel */}
      <div className="flex w-full items-center justify-center bg-bg px-4 py-12 lg:w-1/2">
        <div className="w-full max-w-sm motion-safe:animate-[fade-up_0.4s_ease-out]">
          {children}
        </div>
      </div>
    </div>
  );
}