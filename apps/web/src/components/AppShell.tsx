import { NavLink, useNavigate } from "react-router-dom";
import {
  LayoutDashboard,
  Bot,
  Users,
  Network,
  MessagesSquare,
  Workflow,
  Plug,
  BookOpen,
  BarChart3,
  Settings,
  LogOut,
} from "lucide-react";
import { useSession } from "../lib/session";
import { setAccessToken } from "../lib/auth";

const NAV_SECTIONS = [
  {
    label: "Workspace",
    items: [
      { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
      { to: "/agents", label: "Agents", icon: Bot },
      { to: "/accounts", label: "Multi Account", icon: Users },
      { to: "/gateway", label: "Gateway", icon: Network },
    ],
  },
  {
    label: "Collaboration",
    items: [
      { to: "/conversations", label: "Conversations", icon: MessagesSquare },
      { to: "/workflows", label: "Workflows", icon: Workflow },
    ],
  },
  {
    label: "Integrations",
    items: [
      { to: "/mcp", label: "MCP Tools", icon: Plug },
      { to: "/knowledge", label: "Knowledge", icon: BookOpen },
    ],
  },
  {
    label: "Insights",
    items: [{ to: "/analytics", label: "Analytics", icon: BarChart3 }],
  },
  {
    label: "System",
    items: [{ to: "/settings", label: "Settings", icon: Settings }],
  },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const { user, workspaces, workspace, selectWorkspace } = useSession();
  const navigate = useNavigate();

  function logout() {
    setAccessToken(null);
    navigate("/login");
  }

  return (
    <div className="flex min-h-screen bg-bg">
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-60 flex-col border-r border-border bg-surface md:flex">
        <div className="flex h-16 items-center gap-2.5 px-5">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-brand-700 text-white">
            <Bot className="h-5 w-5" />
          </span>
          <span className="leading-tight">
            <span className="block text-sm font-extrabold text-text">Muse Agent</span>
            <span className="block text-[11px] text-text-muted">Multi Account Platform</span>
          </span>
        </div>

        <nav className="flex-1 space-y-4 overflow-y-auto px-3 py-3">
          {NAV_SECTIONS.map((section) => (
            <div key={section.label}>
              <p className="mb-1 px-2 text-[10px] font-bold uppercase tracking-wider text-text-muted">
                {section.label}
              </p>
              <div className="space-y-0.5">
                {section.items.map((item) => (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.end}
                    className={({ isActive }) =>
                      `flex items-center gap-2.5 rounded-md px-2.5 py-2 text-[13px] font-medium transition-colors ${
                        isActive
                          ? "bg-brand-100 text-brand-800"
                          : "text-text-muted hover:bg-surface-muted hover:text-text"
                      }`
                    }
                  >
                    <item.icon className="h-4 w-4" />
                    {item.label}
                  </NavLink>
                ))}
              </div>
            </div>
          ))}
        </nav>

        <div className="border-t border-border p-3">
          <select
            aria-label="Pilih workspace"
            value={workspace?.id ?? ""}
            onChange={(e) => selectWorkspace(e.target.value || null)}
            className="mb-2 w-full cursor-pointer rounded-md border border-border bg-surface px-2 py-1.5 text-[13px] font-medium text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
          >
            {workspaces.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </select>
          <div className="flex items-center gap-2 px-1">
            <span className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-100 text-xs font-bold text-brand-800">
              {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
            </span>
            <span className="min-w-0 flex-1 leading-tight">
              <span className="block truncate text-[13px] font-semibold text-text">
                {user?.display_name}
              </span>
              <span className="block truncate text-[11px] text-text-muted">
                {workspace?.role ?? "member"} · {workspace?.name ?? "—"}
              </span>
            </span>
            <button
              type="button"
              onClick={logout}
              aria-label="Keluar"
              className="cursor-pointer rounded-md p-1.5 text-text-muted hover:bg-surface-muted hover:text-text"
            >
              <LogOut className="h-4 w-4" />
            </button>
          </div>
        </div>
      </aside>

      <main className="min-w-0 flex-1 md:ml-60">
        <div className="mx-auto max-w-6xl p-5 sm:p-8">{children}</div>
      </main>
    </div>
  );
}

export function PageHeader({
  crumbs,
  title,
  description,
  actions,
}: {
  crumbs: string[];
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        <p className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-text-muted">
          {crumbs.join("  /  ")}
        </p>
        <h1 className="text-2xl font-extrabold tracking-tight text-text">{title}</h1>
        {description && <p className="mt-1 max-w-xl text-sm text-text-muted">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}