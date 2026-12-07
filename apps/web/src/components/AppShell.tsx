import { useNavigate } from "react-router-dom";
import { LayoutDashboard, Bot, Users, MessagesSquare, Plug, Network, Workflow, ScrollText, Settings } from "lucide-react";
import { setAccessToken } from "../lib/auth";

const NAV = [
  { label: "Dashboard", icon: LayoutDashboard, active: true },
  { label: "Agents", icon: Bot },
  { label: "Multi Account", icon: Users },
  { label: "Agent Room", icon: MessagesSquare },
  { label: "MCP Tools", icon: Plug },
  { label: "Gateway", icon: Network },
  { label: "Workflow", icon: Workflow },
  { label: "Logs & Monitor", icon: ScrollText },
  { label: "Settings", icon: Settings },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const navigate = useNavigate();

  function logout() {
    setAccessToken(null);
    navigate("/login");
  }

  return (
    <div className="flex min-h-screen">
      <aside className="fixed inset-y-0 left-0 hidden w-60 flex-col border-r border-border bg-surface md:flex">
        <div className="flex h-14 items-center px-4">
          <span className="font-bold text-brand-800">Muse Creative Lab</span>
        </div>
        <nav className="flex-1 space-y-1 px-2 py-2">
          {NAV.map((item) => (
            <button
              key={item.label}
              className={`flex w-full items-center gap-3 rounded-md px-3 py-2 text-sm ${
                item.active
                  ? "bg-brand-50 text-brand-800 font-medium"
                  : "text-text-muted hover:bg-surface-muted"
              }`}
            >
              <item.icon className="h-4 w-4" />
              {item.label}
            </button>
          ))}
        </nav>
        <div className="border-t border-border p-3">
          <button onClick={logout} className="w-full rounded-md px-3 py-2 text-left text-sm text-text-muted hover:bg-surface-muted">
            Keluar
          </button>
        </div>
      </aside>

      <main className="flex-1 md:ml-60">
        <div className="p-6">{children}</div>
      </main>
    </div>
  );
}