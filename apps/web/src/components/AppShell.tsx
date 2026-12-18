import { useEffect, useRef, useState } from "react";
import { NavLink, useLocation, useNavigate } from "react-router-dom";
import {
  LayoutDashboard, Bot, Users, MessagesSquare, Plug, Network, Workflow,
  BookOpen, BarChart3, ShieldCheck, Settings, LogOut, Bell, Search, ChevronDown, ChevronRight, User,
  Sparkles, ListTodo, Stamp, DatabaseBackup, Home, LayoutGrid,
} from "lucide-react";
import { CountBadge, MobileSheet } from "./mobile";
import { CommandPalette } from "./CommandPalette";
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

// Mobile bottom navigation (<768px): the four primary destinations from
// the Stitch mobile design plus "Lainnya", which opens a sheet with every
// other route so no page is orphaned on a phone.
const MOBILE_PRIMARY = [
  { to: "/", label: "Home", icon: Home, end: true },
  { to: "/agents", label: "Agent", icon: Bot },
  { to: "/rooms", label: "Room", icon: MessagesSquare },
  { to: "/gateway", label: "Gateway", icon: Network },
];

const MOBILE_MORE: {
  to: string; label: string; icon: typeof LayoutDashboard; end?: boolean;
  badge?: "approvals" | "unread";
}[] = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
  { to: "/accounts", label: "Multi Account", icon: Users },
  { to: "/mcp", label: "MCP Tools", icon: Plug },
  { to: "/workflows", label: "Workflow", icon: Workflow },
  { to: "/knowledge", label: "Knowledge", icon: BookOpen },
  { to: "/approvals", label: "Persetujuan", icon: Stamp, badge: "approvals" },
  { to: "/tasks", label: "Tasks & Runs", icon: ListTodo },
  { to: "/analytics", label: "Analytics", icon: BarChart3 },
  { to: "/audit", label: "Logs & Audit", icon: ShieldCheck },
  { to: "/notifications", label: "Notifikasi", icon: Bell, badge: "unread" },
  { to: "/backup", label: "Backup & Restore", icon: DatabaseBackup },
  { to: "/settings", label: "Pengaturan", icon: Settings },
  { to: "/skills", label: "Skills", icon: Sparkles },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const { user, workspace } = useSession();
  const navigate = useNavigate();
  const location = useLocation();
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [bellOpen, setBellOpen] = useState(false);
  const [userOpen, setUserOpen] = useState(false);
  const [notifications, setNotifications] = useState<AppNotification[]>([]);
  const [unread, setUnread] = useState(0);
  const [pendingApprovals, setPendingApprovals] = useState(0);
  const [moreOpen, setMoreOpen] = useState(false);
  const [accountOpen, setAccountOpen] = useState(false);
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
    const loadApprovals = () => {
      api.get<{ pagination: { total_items: number } }>("/approvals?status=pending&per_page=1")
        .then((r) => setPendingApprovals(r.pagination?.total_items ?? 0))
        .catch(() => {});
    };
    loadApprovals();
    const t = setInterval(() => { loadNotifications(); loadApprovals(); }, 30_000);
    return () => clearInterval(t);
  }, [workspace, location.pathname]);

  // Real ⌘K conversation search (M8-A).
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  useEffect(() => {
    function onClickOutside(e: MouseEvent) {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) setBellOpen(false);
      if (userRef.current && !userRef.current.contains(e.target as Node)) setUserOpen(false);
    }
    function onEscape(e: KeyboardEvent) {
      if (e.key === "Escape") { setBellOpen(false); setUserOpen(false); setMoreOpen(false); setAccountOpen(false); }
    }
    document.addEventListener("mousedown", onClickOutside);
    document.addEventListener("keydown", onEscape);
    return () => {
      document.removeEventListener("mousedown", onClickOutside);
      document.removeEventListener("keydown", onEscape);
    };
  }, []);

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

  const searchPlaceholder = "Cari percakapan, task, workflow…";

  // A room conversation is a full-screen chat on mobile: it carries its
  // own header (back to the room list) and sticky composer, so the shell
  // top bar and bottom navigation step aside there.
  const isRoomChat = /^\/rooms\/[^/]+$/.test(location.pathname) && location.pathname !== "/rooms/new";
  const moreActive = MOBILE_MORE.some((item) =>
    item.end ? location.pathname === item.to : location.pathname.startsWith(item.to),
  ) && !MOBILE_PRIMARY.some((item) =>
    item.end ? location.pathname === item.to : location.pathname.startsWith(item.to),
  );

  useEffect(() => {
    setMoreOpen(false);
    setAccountOpen(false);
  }, [location.pathname]);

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
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-[72px] flex-col overflow-hidden border-r border-border/70 bg-gradient-to-b from-surface via-surface/95 to-surface/15 md:flex lg:w-[264px]">

        <div className="relative z-10 flex h-16 items-center justify-center gap-2.5 px-2 lg:justify-start lg:px-5">
          <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-brand-700">
            <svg viewBox="0 0 28 24" className="h-5 w-6" aria-hidden="true">
              <path d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </span>
          <span className="hidden leading-tight lg:block">
            <span className="block text-[15px] font-extrabold text-text">Muse Lab</span>
            <span className="block text-[11px] text-text-muted">Muse Agent Platform</span>
          </span>
        </div>

        <nav className="relative z-10 flex-1 space-y-4 overflow-y-auto px-2 py-3 lg:px-3">
          {NAV_SECTIONS.map((section) => (
            <div key={section.label}>
              <p className="mb-1 hidden px-2 text-[10px] font-bold uppercase tracking-wider text-text-muted lg:block">
                {section.label}
              </p>
              <div className="space-y-0.5">
                {section.items.map((item) => (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.end}
                    title={item.label}
                    aria-label={item.label}
                    className={({ isActive }) =>
                      `flex min-h-[44px] items-center justify-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] font-medium transition-colors lg:justify-start ${
                        isActive
                          ? "bg-brand-700 text-white shadow-sm"
                          : "text-text-muted hover:bg-surface-muted hover:text-text"
                      }`
                    }
                  >
                    <item.icon className="h-5 w-5 shrink-0 lg:h-4 lg:w-4" />
                    <span className="hidden lg:inline">{item.label}</span>
                  </NavLink>
                ))}
              </div>
            </div>
          ))}
          <div className="pt-1">
            <button
              type="button"
              onClick={() => setPaletteOpen(true)}
              aria-haspopup="dialog"
              title="Cari Percakapan"
              aria-label="Cari Percakapan"
              className="flex min-h-[44px] w-full cursor-pointer items-center justify-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] font-medium text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 lg:justify-start"
            >
              <Search className="h-5 w-5 shrink-0 lg:h-4 lg:w-4" />
              <span className="hidden lg:inline">Cari Percakapan</span>
              <kbd className="ml-auto hidden shrink-0 rounded border border-border bg-surface px-1.5 py-0.5 text-[10px] text-text-muted lg:block">⌘K</kbd>
            </button>
          </div>
        </nav>

      </aside>

      {/* Main column */}
      <div className="relative z-10 flex min-w-0 flex-1 flex-col md:ml-[72px] lg:ml-[264px]">
        {/* Mobile top bar: logo, search, bell with real unread badge, avatar menu */}
        {!isRoomChat && (
          <header className="sticky top-0 z-30 border-b border-border bg-surface/95 backdrop-blur md:hidden">
            <div className="flex h-14 items-center gap-1 px-3">
              <button
                type="button"
                onClick={() => navigate("/")}
                aria-label="Muse Lab — ke Dashboard"
                className="flex min-h-[44px] min-w-0 cursor-pointer items-center gap-2.5 rounded-md px-1 text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
              >
                <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-brand-700">
                  <svg viewBox="0 0 28 24" className="h-5 w-6" aria-hidden="true">
                    <path d="M4 20 L9.5 5 L14 13 L18.5 5 L24 20" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" />
                  </svg>
                </span>
                <span className="min-w-0 leading-tight">
                  <span className="block truncate text-[15px] font-extrabold text-text">Muse Lab</span>
                  <span className="block truncate text-[12px] text-text-muted">{workspace?.name ?? "Muse Agent Platform"}</span>
                </span>
              </button>
              <span className="ml-auto flex items-center">
                <button
                  type="button"
                  aria-label="Cari percakapan"
                  aria-haspopup="dialog"
                  onClick={() => setPaletteOpen(true)}
                  className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  <Search className="h-5 w-5" />
                </button>
                <button
                  type="button"
                  aria-label={unread > 0 ? `Notifikasi, ${unread} belum dibaca` : "Notifikasi"}
                  onClick={() => navigate("/notifications")}
                  className="relative flex h-11 w-11 cursor-pointer items-center justify-center rounded-full text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  <Bell className="h-5 w-5" />
                  <CountBadge count={unread} label="notifikasi belum dibaca" />
                </button>
                <button
                  type="button"
                  aria-label="Menu akun"
                  aria-haspopup="dialog"
                  onClick={() => setAccountOpen(true)}
                  className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  <span className="flex h-9 w-9 items-center justify-center rounded-full bg-brand-700 text-[13px] font-bold text-white">
                    {(user?.display_name ?? "?").slice(0, 1).toUpperCase()}
                  </span>
                </button>
              </span>
            </div>
          </header>
        )}

        <header className="sticky top-0 z-30 hidden h-14 items-center gap-3 border-b border-border bg-surface px-5 md:flex lg:px-8">
          <p className="hidden items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-text-muted lg:flex">
            AI AGENT PLATFORM
            <ChevronRight className="h-3 w-3" />
            <span className="font-bold text-text">{(workspace?.name ?? "").toUpperCase()}</span>
          </p>
          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            aria-haspopup="dialog"
            aria-label="Cari percakapan (⌘K)"
            className="ml-auto flex w-full max-w-sm cursor-pointer items-center gap-2 rounded-full border border-border bg-surface-muted px-3.5 py-2 text-left transition-colors hover:border-brand-700/50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
          >
            <Search className="h-4 w-4 shrink-0 text-text-muted" />
            <span className="w-full truncate text-[13px] text-text-muted">{searchPlaceholder}</span>
            <kbd className="hidden shrink-0 rounded border border-border bg-surface px-1.5 py-0.5 text-[10px] text-text-muted sm:block">⌘K</kbd>
          </button>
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
          <div
            className={
              isRoomChat
                ? "relative p-0 md:p-5 lg:p-7"
                : "relative px-4 pb-[calc(6rem+env(safe-area-inset-bottom))] pt-4 md:p-5 lg:p-7"
            }
          >
            {children}
          </div>
        </main>

        {/* Mobile bottom navigation: fixed, safe-area aware, labelled,
            active pill in the Stitch primary-container green. */}
        {!isRoomChat && (
          <nav
            aria-label="Navigasi mobile"
            className="fixed inset-x-0 bottom-0 z-40 border-t border-border bg-surface/95 pb-[env(safe-area-inset-bottom)] backdrop-blur md:hidden"
          >
            <div className="grid grid-cols-5 gap-1 px-2 py-1.5">
              {MOBILE_PRIMARY.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    `flex min-h-[52px] cursor-pointer flex-col items-center justify-center gap-0.5 rounded-md px-1 py-1 text-[11px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                      isActive ? "bg-brand-100 text-brand-800" : "text-text-muted hover:bg-surface-muted hover:text-text"
                    }`
                  }
                >
                  <item.icon className="h-5 w-5" aria-hidden="true" />
                  {item.label}
                </NavLink>
              ))}
              <button
                type="button"
                onClick={() => setMoreOpen(true)}
                aria-haspopup="dialog"
                aria-expanded={moreOpen}
                aria-current={moreActive ? "page" : undefined}
                className={`relative flex min-h-[52px] cursor-pointer flex-col items-center justify-center gap-0.5 rounded-md px-1 py-1 text-[11px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                  moreActive ? "bg-brand-100 text-brand-800" : "text-text-muted hover:bg-surface-muted hover:text-text"
                }`}
              >
                <span className="relative">
                  <LayoutGrid className="h-5 w-5" aria-hidden="true" />
                  <CountBadge count={pendingApprovals} label="persetujuan menunggu" />
                </span>
                Lainnya
              </button>
            </div>
          </nav>
        )}

        <MobileSheet open={moreOpen} title="Semua Menu" onClose={() => setMoreOpen(false)}>
          <div className="grid grid-cols-3 gap-2 pb-2">
            <button
              type="button"
              onClick={() => { setMoreOpen(false); setPaletteOpen(true); }}
              aria-haspopup="dialog"
              className="relative flex min-h-[76px] cursor-pointer flex-col items-center justify-center gap-1.5 rounded-lg border border-border bg-surface px-2 py-3 text-center text-[12px] font-semibold text-text transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <Search className="h-6 w-6" aria-hidden="true" />
              Cari Percakapan
            </button>
            {MOBILE_MORE.map((item) => {
              const badge = item.badge === "approvals" ? pendingApprovals : item.badge === "unread" ? unread : 0;
              const active = item.end
                ? location.pathname === item.to
                : location.pathname.startsWith(item.to);
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  onClick={() => setMoreOpen(false)}
                  className={`relative flex min-h-[76px] cursor-pointer flex-col items-center justify-center gap-1.5 rounded-lg border px-2 py-3 text-center text-[12px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                    active
                      ? "border-brand-700/40 bg-brand-100 text-brand-800"
                      : "border-border bg-surface text-text hover:bg-surface-muted"
                  }`}
                >
                  <span className="relative">
                    <item.icon className="h-6 w-6" aria-hidden="true" />
                    <CountBadge
                      count={badge}
                      label={item.badge === "approvals" ? "persetujuan menunggu" : "notifikasi belum dibaca"}
                    />
                  </span>
                  {item.label}
                </NavLink>
              );
            })}
          </div>
        </MobileSheet>

        <MobileSheet open={accountOpen} title="Akun" onClose={() => setAccountOpen(false)}>
          <div className="flex items-center gap-3 pb-3">
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-brand-700 text-[15px] font-bold text-white">
              {(user?.display_name ?? "?").split(" ").map((part) => part[0]).join("").slice(0, 2).toUpperCase()}
            </span>
            <span className="min-w-0 leading-tight">
              <span className="block truncate text-[15px] font-bold text-text">{user?.display_name}</span>
              <span className="block truncate text-[12px] text-text-muted">{user?.email}</span>
              <span className="block truncate text-[12px] capitalize text-text-muted">
                {workspace?.name ?? "—"} · {workspace?.role ?? "member"}
              </span>
            </span>
          </div>
          <div className="space-y-1 pb-2">
            <button
              type="button"
              onClick={() => { setAccountOpen(false); navigate("/settings"); }}
              className="flex min-h-[52px] w-full cursor-pointer items-center gap-3 rounded-md px-3 text-left text-[14px] font-medium text-text transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
            >
              <Settings className="h-5 w-5 shrink-0 text-text-muted" aria-hidden="true" /> Pengaturan
            </button>
            <button
              type="button"
              onClick={() => { setAccountOpen(false); void logout(); }}
              className="flex min-h-[52px] w-full cursor-pointer items-center gap-3 rounded-md px-3 text-left text-[14px] font-medium text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40"
            >
              <LogOut className="h-5 w-5 shrink-0" aria-hidden="true" /> Keluar
            </button>
          </div>
        </MobileSheet>
      </div>
      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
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
    <div className="mb-5 flex flex-wrap items-start justify-between gap-3 md:mb-6 md:gap-4">
      <div className="min-w-0">
        <h1 className="text-[22px] font-extrabold tracking-tight text-text md:text-[26px]">{title}</h1>
        {description && <p className="mt-1 max-w-xl text-[13px] text-text-muted md:text-sm">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2 max-lg:w-full max-lg:[&>*]:flex-1">{actions}</div>}
    </div>
  );
}