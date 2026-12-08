import { useEffect, useRef, useState } from "react";
import { NavLink, useNavigate } from "react-router-dom";
import {
  LayoutDashboard, Bot, Users, MessagesSquare, Plug, Network, Workflow,
  BookOpen, BarChart3, ShieldCheck, Settings, LogOut, Bell, Search, ChevronDown,
} from "lucide-react";
import { useSession } from "../lib/session";
import { setAccessToken } from "../lib/auth";
import { api, type ActivityItem } from "../lib/api";

const NAV_SECTIONS = [
  {
    label: "Workspace",
    items: [
      { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
      { to: "/agents", label: "Agent", icon: Bot },
      { to: "/accounts", label: "Multi Account", icon: Users },
      { to: "/conversations", label: "Agent Room", icon: MessagesSquare },
    ],
  },
  {
    label: "Orchestration",
    items: [
      { to: "/mcp", label: "MCP Tools", icon: Plug },
      { to: "/gateway", label: "Gateway", icon: Network },
      { to: "/workflows", label: "Workflow", icon: Workflow },
      { to: "/knowledge", label: "Knowledge", icon: BookOpen },
    ],
  },
  {
    label: "Monitoring",
    items: [
      { to: "/analytics", label: "Analytics", icon: BarChart3 },
      { to: "/audit", label: "Logs & Audit", icon: ShieldCheck },
    ],
  },
  {
    label: "System",
    items: [{ to: "/settings", label: "Pengaturan", icon: Settings }],
  },
];

function activityLabel(item: ActivityItem): string {
  const action = item.action.split(".").slice(-1)[0];
  const type = item.resource_type;
  return `${action.replace(/_/g, " ")} ${type}`;
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const { user, workspace } = useSession();
  const navigate = useNavigate();
  const [search, setSearch] = useState("");
  const [bellOpen, setBellOpen] = useState(false);
  const [userOpen, setUserOpen] = useState(false);
  const [activity, setActivity] = useState<ActivityItem[]>([]);
  const bellRef = useRef<HTMLDivElement>(null);
  const userRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (workspace) {
      api.get<{ activity: ActivityItem[] }>("/activity?limit=8").then((r) => setActivity(r.activity)).catch(() => {});
    }
  }, [workspace]);

  function searchSubmit(e: React.FormEvent) {
    e.preventDefault();
    const q = search.trim();
    navigate(q ? `/agents?q=${encodeURIComponent(q)}` : "/agents");
  }

  function logout() {
    setAccessToken(null);
    navigate("/login");
  }

  return (
    <div className="flex min-h-screen bg-bg">
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-64 flex-col border-r border-border bg-surface md:flex">
        <div className="flex h-16 items-center gap-2.5 px-5">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-brand-700 text-white">
            <Bot className="h-5 w-5" />
          </span>
          <span className="leading-tight">
            <span className="block text-sm font-extrabold text-text">Muse Lab</span>
            <span className="block text-[11px] text-text-muted">Muse Agent Platform</span>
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
                      `flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] font-medium transition-colors ${
                        isActive
                          ? "bg-brand-700 text-white"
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

        <div className="space-y-2 border-t border-border p-3">
          <div className="rounded-lg border border-border p-2.5">
            <p className="text-[11px] font-semibold text-text-muted">Workspace</p>
            <p className="text-[13px] font-semibold text-text">{workspace?.name ?? "—"}</p>
          </div>
          <div className="flex items-center gap-2.5 rounded-lg border border-border p-2.5">
            <span className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
              {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
            </span>
            <span className="min-w-0 flex-1 leading-tight">
              <span className="block truncate text-[13px] font-semibold text-text">{user?.display_name}</span>
              <span className="block truncate text-[11px] capitalize text-text-muted">{workspace?.role ?? "member"}</span>
            </span>
            <LogOut className="h-4 w-4 cursor-pointer text-text-muted hover:text-text" onClick={logout} />
          </div>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col md:ml-64">
        {/* topbar */}
        <header className="sticky top-0 z-10 flex items-center gap-3 border-b border-border bg-surface px-5 py-2.5 sm:px-8">
          <p className="hidden text-[11px] font-semibold uppercase tracking-wider text-text-muted sm:block">
            AI AGENT PLATFORM &nbsp;/&nbsp; {(workspace?.name ?? "").toUpperCase()}
          </p>
          <form onSubmit={searchSubmit} className="ml-auto flex items-center gap-2 rounded-full border border-border bg-surface-muted px-3 py-1.5">
            <Search className="h-3.5 w-3.5 text-text-muted" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Cari agent, akun, room…"
              className="w-40 bg-transparent text-[13px] text-text placeholder:text-text-muted focus:outline-none sm:w-64"
            />
            <kbd className="rounded border border-border bg-surface px-1.5 text-[10px] text-text-muted">⌘K</kbd>
          </form>

          <div className="relative" ref={bellRef}>
            <button
              type="button"
              aria-label="Notifikasi"
              onClick={() => setBellOpen((v) => !v)}
              className="relative cursor-pointer rounded-lg border border-border p-2 text-text-muted hover:bg-surface-muted"
            >
              <Bell className="h-4 w-4" />
              <span className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full bg-danger" />
            </button>
            {bellOpen && (
              <div className="absolute right-0 top-10 w-80 rounded-xl border border-border bg-surface p-2 shadow-popover">
                <p className="px-2 py-1 text-[11px] font-bold uppercase text-text-muted">Aktivitas Terbaru</p>
                {activity.length === 0 ? (
                  <p className="px-2 py-3 text-sm text-text-muted">Belum ada aktivitas.</p>
                ) : (
                  activity.map((a, i) => (
                    <div key={i} className="flex gap-2 rounded-lg px-2 py-1.5 text-[13px]">
                      <span className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-brand-700" />
                      <div>
                        <p className="capitalize text-text">{activityLabel(a)}</p>
                        <p className="text-[11px] text-text-muted">{a.created_at}</p>
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}
          </div>

          <div className="relative" ref={userRef}>
            <button
              type="button"
              onClick={() => setUserOpen((v) => !v)}
              className="flex cursor-pointer items-center gap-2 rounded-lg border border-border p-1.5"
            >
              <span className="flex h-7 w-7 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
                {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
              </span>
              <ChevronDown className="h-3.5 w-3.5 text-text-muted" />
            </button>
            {userOpen && (
              <div className="absolute right-0 top-11 w-48 rounded-xl border border-border bg-surface p-1.5 shadow-popover">
                <p className="px-2 py-1.5 text-[13px] font-semibold text-text">{user?.display_name}</p>
                <p className="px-2 pb-1.5 text-[11px] text-text-muted">{user?.email}</p>
                <button
                  type="button"
                  onClick={logout}
                  className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-[13px] text-danger hover:bg-danger/5"
                >
                  <LogOut className="h-3.5 w-3.5" /> Keluar
                </button>
              </div>
            )}
          </div>
        </header>

        <main className="min-w-0 flex-1">
          <div className="mx-auto max-w-6xl p-5 sm:p-8">{children}</div>
        </main>
      </div>
    </div>
  );
}

export function PageHeader({
  crumbs,
  title,
  description,
  actions,
}: {
  crumbs?: string[];
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        {crumbs && crumbs.length > 0 && (
          <p className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-text-muted">
            {crumbs.join("  /  ")}
          </p>
        )}
        <h1 className="text-2xl font-extrabold tracking-tight text-text">{title}</h1>
        {description && <p className="mt-1 max-w-xl text-sm text-text-muted">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}