import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { api, setWorkspaceId, type User, type Workspace } from "./api";
import { isAuthenticated } from "./auth";

const WS_STORAGE_KEY = "mcl:workspace-id";

interface SessionState {
  user: User | null;
  workspaces: Workspace[];
  workspace: Workspace | null;
  loading: boolean;
  selectWorkspace: (id: string | null) => void;
  refresh: () => Promise<void>;
}

const SessionContext = createContext<SessionState | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [workspaceId, setWsId] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    if (!isAuthenticated()) {
      setLoading(false);
      return;
    }
    try {
      const me = await api.get<User>("/me");
      setUser(me);
      // Workspace list does not need X-Workspace-ID.
      setWorkspaceId(null);
      const res = await api.get<{ workspaces: Workspace[] }>("/workspaces");
      setWorkspaces(res.workspaces);
      setWsId((prev) => {
        const stored = prev ?? localStorage.getItem(WS_STORAGE_KEY);
        const valid = res.workspaces.find((w) => w.id === stored);
        return valid ? valid.id : null;
      });
    } catch {
      setUser(null);
      setWorkspaces([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    setWorkspaceId(workspaceId);
    if (workspaceId) {
      localStorage.setItem(WS_STORAGE_KEY, workspaceId);
    } else {
      localStorage.removeItem(WS_STORAGE_KEY);
    }
  }, [workspaceId]);

  const workspace = useMemo(
    () => workspaces.find((w) => w.id === workspaceId) ?? null,
    [workspaces, workspaceId],
  );

  const selectWorkspace = useCallback((id: string | null) => {
    setWsId(id);
  }, []);

  const value = useMemo(
    () => ({ user, workspaces, workspace, loading, selectWorkspace, refresh }),
    [user, workspaces, workspace, loading, selectWorkspace, refresh],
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