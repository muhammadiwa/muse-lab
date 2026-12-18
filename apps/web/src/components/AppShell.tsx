import { useEffect, useRef, useState } from "react";
import { NavLink, useLocation, useNavigate } from "react-router-dom";
import {
  LayoutDashboard, Bot, Users, MessagesSquare, Plug, Network, Workflow,
  BookOpen, BarChart3, ShieldCheck, Settings, LogOut, Bell, Search, ChevronDown, ChevronRight, User,
  Sparkles, ListTodo, Stamp, DatabaseBackup,
} from "lucide-react";
import { useSession } from "../lib/session";
import { clearTokens } from "../lib/auth";
import { api, type AppNotification } from "../lib/api";

const NAV_SECTIONS = [
  {
    label: "Workspace",
    items: [
      { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
      { to: "/agents", label: "Agent", icon: Bot },
      { to: "/accounts", label: "Multi Account", icon: Users },
      { to: "/rooms", label: "Agent Room", icon: MessagesSquare },
      { to: "/skills", label: "Skills", icon: Sparkles },
    ],
  },
  {
    label: "Orchestration",
    items: [
      { to: "/tasks", label: "Tasks & Runs", icon: ListTodo },
      { to: "/approvals", label: "Persetujuan", icon: Stamp },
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
      { to: "/notifications", label: "Notifikasi", icon: Bell },
      { to: "/audit", label: "Logs & Audit", icon: ShieldCheck },
    ],
  },
  {
    label: "System",
    items: [
      { to: "/backup", label: "Backup & Restore", icon: DatabaseBackup },
      { to: "/settings", label: "Pengaturan", icon: Settings },
    ],
  },
];


export function AppShell({ children }: { children: React.ReactNode }) {
  const { user, workspace } = useSession();
  const navigate = useNavigate();
  const location = useLocation();
  const [search, setSearch] = useState("");
  const [bellOpen, setBellOpen] = useState(false);
  const [userOpen, setUserOpen] = useState(false);
  const [notifications, setNotifications] = useState<AppNotification[]>([]);
  const [unread, setUnread] = useState(0);
  const bellRef = useRef<HTMLDivElement>(null);
  const userRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!workspace) return;
    const loadNotifications = () => {
      api.get<{ notifications: AppNotification[]; unread_count: number }>("/notifications?per_page=8")
        .then((r) => { setNotifications(r.notifications); setUnread(r.unread_count); })
        .catch(() => {});
    };
    loadNotifications();
    const t = setInterval(loadNotifications, 30_000);
    return () => clearInterval(t);
  }, [workspace, location.pathname]);

  useEffect(() => {
    function onClickOutside(e: MouseEvent) {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) setBellOpen(false);
      if (userRef.current && !userRef.current.contains(e.target as Node)) setUserOpen(false);
    }
    function onEscape(e: KeyboardEvent) {
      if (e.key === "Escape") { setBellOpen(false); setUserOpen(false); }
    }
    document.addEventListener("mousedown", onClickOutside);
    document.addEventListener("keydown", onEscape);
    return () => {
      document.removeEventListener("mousedown", onClickOutside);
      document.removeEventListener("keydown", onEscape);
    };
  }, []);

  function searchSubmit(e: React.FormEvent) {
    e.preventDefault();
    const q = search.trim();
    const target = location.pathname === "/accounts" ? "/accounts" : "/agents";
    navigate(q ? `${target}?q=${encodeURIComponent(q)}` : target);
  }

  async function logout() {
    // Server-side logout: revoke access+refresh tokens and clear the
    // HttpOnly refresh cookie, then drop the local access token.
    try {
      await api.post("/auth/logout", {});
    } catch {
      // Even if the request fails, local state must not keep the session.
    }
    clearTokens();
    navigate("/login");
  }

  const searchPlaceholder =
    location.pathname === "/accounts" ? "Cari akun Muse atau email…" : "Cari agent, akun, room…";

  return (
    <div className="relative flex min-h-screen bg-gradient-to-b from-white via-[#F4F6F3] to-[#F1F8F3]">
      {/* Continuous full-viewport organic wave connecting sidebar and main content */}
      <svg
        className="pointer-events-none fixed inset-0 z-0 h-full w-full"
        viewBox="0 0 1440 900"
        fill="none"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <defs>
          <linearGradient id="app-wave-1" x1="0" y1="380" x2="1440" y2="900" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stopColor="#E7F6ED" stopOpacity="0.85" />
            <stop offset="100%" stopColor="#D4F2E0" stopOpacity="0.45" />
          </linearGradient>
          <linearGradient id="app-wave-2" x1="0" y1="480" x2="1440" y2="900" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stopColor="#BCECD0" stopOpacity="0.62" />
            <stop offset="100%" stopColor="#E7F6ED" stopOpacity="0.32" />
          </linearGradient>
          <linearGradient id="app-wave-3" x1="0" y1="580" x2="1440" y2="900" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stopColor="#6DD09A" stopOpacity="0.52" />
            <stop offset="50%" stopColor="#8EDCAE" stopOpacity="0.36" />
            <stop offset="100%" stopColor="#C8EED8" stopOpacity="0.45" />
          </linearGradient>
          <linearGradient id="app-wave-4" x1="0" y1="680" x2="1440" y2="900" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stopColor="#078443" stopOpacity="0.09" />
            <stop offset="100%" stopColor="#078443" stopOpacity="0.03" />
          </linearGradient>
        </defs>
        <path d="M0 430C180 450 340 520 560 440C820 345 1120 260 1440 110V900H0V430Z" fill="url(#app-wave-1)" />
        <path d="M0 520C200 540 390 610 650 510C900 415 1160 320 1440 190V900H0V520Z" fill="url(#app-wave-2)" />
        <path d="M0 610C190 640 360 720 640 620C910 525 1180 430 1440 310V900H0V610Z" fill="url(#app-wave-3)" />
        <path d="M0 730C240 690 480 760 780 680C1050 610 1260 560 1440 480V900H0V730Z" fill="url(#app-wave-4)" />
      </svg>

      {/* Sidebar */}
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-[264px] flex-col overflow-hidden border-r border-border/70 bg-gradient-to-b from-surface via-surface/95 to-surface/15 md:flex">

        <div className="relative z-10 flex h-16 items-center gap-2.5 px-5">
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

        <nav className="relative z-10 flex-1 space-y-4 overflow-y-auto px-3 py-3">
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

      </aside>

      {/* Main column */}
      <div className="relative z-10 flex min-w-0 flex-1 flex-col md:ml-[264px]">
        <header className="sticky top-0 z-30 flex h-14 items-center gap-3 border-b border-border bg-surface px-5 sm:px-8">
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
              {unread > 0 && (
                <span className="absolute -right-1.5 -top-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-danger px-1 text-[10px] font-bold text-white">
                  {unread > 99 ? "99+" : unread}
                </span>
              )}
            </button>
            {bellOpen && (
              <div className="absolute right-0 top-11 w-80 rounded-xl border border-border bg-surface p-2 shadow-popover">
                <div className="flex items-center justify-between px-2 py-1">
                  <p className="text-[11px] font-bold uppercase text-text-muted">Notifikasi</p>
                  <button type="button" onClick={() => { setBellOpen(false); navigate("/notifications"); }}
                    className="cursor-pointer text-[11px] font-semibold text-brand-700 hover:underline">
                    Lihat semua
                  </button>
                </div>
                {notifications.length === 0 ? (
                  <p className="px-2 py-3 text-sm text-text-muted">Belum ada notifikasi.</p>
                ) : (
                  notifications.map((n) => (
                    <button key={n.id} type="button"
                      onClick={() => { setBellOpen(false); navigate(n.link ?? "/notifications"); }}
                      className="flex w-full cursor-pointer gap-2 rounded-lg px-2 py-1.5 text-left text-[13px] hover:bg-surface-muted">
                      <span className={`mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full ${n.read_at ? "bg-border" : "bg-brand-700"}`} />
                      <span className="min-w-0">
                        <span className="block truncate font-medium text-text">{n.title}</span>
                        {n.body && <span className="block truncate text-[11px] text-text-muted">{n.body}</span>}
                        <span className="block text-[11px] text-text-muted">
                          {new Date(n.created_at).toLocaleString("id-ID", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}
                        </span>
                      </span>
                    </button>
                  ))
                )}
              </div>
            )}
          </div>
          <div className="relative" ref={userRef}>
            <button
              type="button"
              aria-label="Menu akun"
              aria-haspopup="menu"
              aria-expanded={userOpen}
              onClick={() => setUserOpen((v) => !v)}
              className="flex cursor-pointer items-center gap-1.5 rounded-full border border-border p-1 pr-2 transition-colors hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <span className="flex h-7 w-7 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
                {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
              </span>
              <ChevronDown className="h-3.5 w-3.5 text-text-muted" />
            </button>
            {userOpen && (
              <div role="menu" aria-label="Menu akun" className="absolute right-0 top-11 w-64 rounded-xl border border-border bg-surface p-1.5 shadow-popover">
                <div className="flex items-center gap-2.5 px-2.5 py-2">
                  <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-brand-700 text-xs font-bold text-white">
                    {(user?.display_name ?? "?").split(" ").map((p) => p[0]).join("").slice(0, 2).toUpperCase()}
                  </span>
                  <span className="min-w-0 leading-tight">
                    <span className="block truncate text-[13px] font-bold text-text">{user?.display_name}</span>
                    <span className="block truncate text-[11px] text-text-muted">{user?.email}</span>
                    <span className="block truncate text-[11px] capitalize text-text-muted">{workspace?.name ?? "—"} · {workspace?.role ?? "member"}</span>
                  </span>
                </div>
                <div className="mx-2 my-1 border-t border-border" />
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => { setUserOpen(false); navigate("/settings"); }}
                  className="flex min-h-[44px] w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 text-[13px] font-medium text-text transition-colors hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  <User className="h-4 w-4 shrink-0 text-text-muted" /> Profil
                </button>
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => { setUserOpen(false); void logout(); }}
                  className="flex min-h-[44px] w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 text-[13px] font-medium text-danger transition-colors hover:bg-danger/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
                >
                  <LogOut className="h-4 w-4 shrink-0" /> Keluar
                </button>
              </div>
            )}
          </div>
        </header>

        <main className="relative min-w-0 flex-1">
          <div className="relative p-5 sm:p-7">{children}</div>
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