import {
  createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode,
} from "react";
import { api, setWorkspaceId, tryRefresh, type User, type Workspace } from "./api";
import { isAuthenticated, mayHaveRefreshCookie } from "./auth";

interface SessionState {
  user: User | null;
  workspace: Workspace | null;
  loading: boolean;
  refresh: () => Promise<void>;
}

const SessionContext = createContext<SessionState | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [workspace, setWorkspace] = useState<Workspace | null>(null);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    if (!isAuthenticated()) {
      // Tab was closed/reopened: sessionStorage is empty but the
      // HttpOnly refresh cookie may still be valid.
      const restored = mayHaveRefreshCookie() ? await tryRefresh() : false;
      if (!restored) {
        setLoading(false);
        return;
      }
    }
    try {
      const me = await api.get<User>("/me");
      setUser(me);
      const res = await api.get<{ workspaces: Workspace[] }>("/workspaces?per_page=100");
      // Single-tenant UX: the user has exactly one workspace.
      const ws = res.workspaces[0] ?? null;
      setWorkspace(ws);
      setWorkspaceId(ws ? ws.id : null);
    } catch {
      setUser(null);
      setWorkspace(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const value = useMemo(
    () => ({ user, workspace, loading, refresh }),
    [user, workspace, loading, refresh],
  );

  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): SessionState {
  const ctx = useContext(SessionContext);
  if (!ctx) {
    throw new Error("useSession must be used within SessionProvider");
  }
  return ctx;
}