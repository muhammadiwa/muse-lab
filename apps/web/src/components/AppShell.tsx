import { useEffect, useRef, useState } from "react";
import { NavLink, useLocation, useNavigate } from "react-router-dom";
import {
  LayoutDashboard, Bot, Users, MessagesSquare, Plug, Network, Workflow,
  BookOpen, BarChart3, ShieldCheck, Settings, LogOut, Bell, Search, ChevronDown, ChevronRight, Boxes,
} from "lucide-react";
import { useSession } from "../lib/session";
import { clearTokens } from "../lib/auth";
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
  const action = item.action.split(".").slice(-1)[0].replace(/_/g, " ");
  return `${action} ${item.resource_type}`;
}

export function AppShell({ children }: { children: React.ReactNode }) {
  const { user, workspace } = useSession();
  const navigate = useNavigate();
  const location = useLocation();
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

  useEffect(() => {
    function onClickOutside(e: MouseEvent) {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) setBellOpen(false);
      if (userRef.current && !userRef.current.contains(e.target as Node)) setUserOpen(false);
    }
    document.addEventListener("mousedown", onClickOutside);
    return () => document.removeEventListener("mousedown", onClickOutside);
  }, []);

  function searchSubmit(e: React.FormEvent) {
    e.preventDefault();
    const q = search.trim();
    const target = location.pathname === "/accounts" ? "/accounts" : "/agents";
    navigate(q ? `${target}?q=${encodeURIComponent(q)}` : target);
  }

  function logout() {
    clearTokens();
    navigate("/login");
  }

  const searchPlaceholder =
    location.pathname === "/accounts" ? "Cari akun Muse atau email…" : "Cari agent, akun, room…";

  return (
    <div className="flex min-h-screen bg-[#F1F8F3]">
      {/* Sidebar */}
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-[264px] flex-col border-r border-border bg-surface md:flex">
        <div className="flex h-16 items-center gap-2.5 px-5">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-brand-700">
            <svg viewBox="0 0 28 24" className="h-5 w-6" aria-hidden="true">
              <path d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </span>
          <span className="leading-tight">
            <span className="block text-[15px] font-extrabold text-text">Muse Lab</span>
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
                          ? "bg-brand-700 text-white shadow-sm"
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

        {/* bottom: decorative wave + user & workspace cards */}
        <div className="relative p-3">
          <svg className="pointer-events-none absolute -left-10 bottom-0 h-44 w-64 opacity-70" viewBox="0 0 256 176" fill="none" aria-hidden="true">
            <path d="M0 96C48 64 96 112 144 88C192 64 224 48 256 64V176H0Z" fill="#DDF5E6" />
            <path d="M0 136C64 112 128 152 192 132C224 122 240 116 256 122V176H0Z" fill="#B9EBCB" opacity="0.6" />
          </svg>
          <div className="relative space-y-2">
            <div className="relative" ref={userRef}>
              <button
                type="button"
                onClick={() => setUserOpen((v) => !v)}
                className="flex w-full cursor-pointer items-center gap-2.5 rounded-xl border border-border bg-surface p-2.5 text-left hover:bg-surface-muted"
              >
                <span className="flex h-9 w-9 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
                  {(user?.display_name ?? "?").split(" ").map((p) => p[0]).join("").slice(0, 2).toUpperCase()}
                </span>
                <span className="min-w-0 flex-1 leading-tight">
                  <span className="block truncate text-[13px] font-bold text-text">{user?.display_name}</span>
                  <span className="block truncate text-[11px] capitalize text-text-muted">{workspace?.role ?? "member"}</span>
                </span>
                <ChevronDown className="h-4 w-4 shrink-0 text-text-muted" />
              </button>
              {userOpen && (
                <div className="absolute bottom-full left-0 z-30 mb-1 w-full rounded-xl border border-border bg-surface p-1.5 shadow-popover">
                  <p className="px-2 py-1 text-[11px] text-text-muted">{user?.email}</p>
                  <button type="button" onClick={logout} className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-[13px] text-danger hover:bg-danger/5">
                    <LogOut className="h-3.5 w-3.5" /> Keluar
                  </button>
                </div>
              )}
            </div>

            <button
              type="button"
              onClick={() => navigate("/")}
              className="flex w-full cursor-pointer items-center gap-2.5 rounded-xl border border-border bg-surface p-2.5 text-left hover:bg-surface-muted"
            >
              <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-brand-100 text-brand-700">
                <Boxes className="h-4 w-4" />
              </span>
              <span className="min-w-0 flex-1 truncate text-[13px] font-semibold text-text">{workspace?.name ?? "—"}</span>
              <ChevronDown className="h-4 w-4 shrink-0 text-text-muted" />
            </button>
          </div>
        </div>
      </aside>

      {/* Main column */}
      <div className="flex min-w-0 flex-1 flex-col md:ml-[264px]">
        <header className="sticky top-0 z-10 flex h-14 items-center gap-3 border-b border-border bg-surface px-5 sm:px-8">
          <p className="hidden items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-text-muted sm:flex">
            AI AGENT PLATFORM
            <ChevronRight className="h-3 w-3" />
            <span className="font-bold text-text">{(workspace?.name ?? "").toUpperCase()}</span>
          </p>
          <form onSubmit={searchSubmit} className="ml-auto flex w-full max-w-sm items-center gap-2 rounded-full border border-border bg-surface-muted px-3.5 py-2">
            <Search className="h-4 w-4 shrink-0 text-text-muted" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={searchPlaceholder}
              className="w-full bg-transparent text-[13px] text-text placeholder:text-text-muted focus:outline-none"
            />
            <kbd className="hidden shrink-0 rounded border border-border bg-surface px-1.5 py-0.5 text-[10px] text-text-muted sm:block">⌘K</kbd>
          </form>
          <div className="relative" ref={bellRef}>
            <button type="button" aria-label="Notifikasi" onClick={() => setBellOpen((v) => !v)} className="relative cursor-pointer rounded-lg border border-border p-2 text-text-muted hover:bg-surface-muted">
              <Bell className="h-4 w-4" />
              <span className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full bg-danger" />
            </button>
            {bellOpen && (
              <div className="absolute right-0 top-11 w-80 rounded-xl border border-border bg-surface p-2 shadow-popover">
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
          <button type="button" onClick={() => setUserOpen((v) => !v)} className="flex cursor-pointer items-center gap-1.5 rounded-full border border-border p-1 pr-2">
            <span className="flex h-7 w-7 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
              {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
            </span>
            <ChevronDown className="h-3.5 w-3.5 text-text-muted" />
          </button>
        </header>

        <main className="min-w-0 flex-1">
          <div className="p-5 sm:p-7">{children}</div>
        </main>
      </div>
    </div>
  );
}

export function PageHeader({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-[26px] font-extrabold tracking-tight text-text">{title}</h1>
        {description && <p className="mt-1 max-w-xl text-sm text-text-muted">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}