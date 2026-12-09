import { getAccessToken, getRefreshToken, setAccessToken, setRefreshToken, clearTokens } from "./auth";

const BASE_URL = import.meta.env.VITE_API_BASE_URL ?? "/api/v1";

const WS_KEY = "mcl:workspace-id";
let workspaceId: string | null = sessionStorage.getItem(WS_KEY);

export function setWorkspaceId(id: string | null): void {
  workspaceId = id;
  if (id) sessionStorage.setItem(WS_KEY, id);
  else sessionStorage.removeItem(WS_KEY);
}

export function getWorkspaceId(): string | null {
  return workspaceId;
}

export class ApiError extends Error {
  code: string;
  status: number;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

let refreshInFlight: Promise<boolean> | null = null;

// tryRefresh exchanges the stored refresh token for a rotated access+refresh
// pair. Concurrent 401s share a single in-flight refresh.
async function tryRefresh(): Promise<boolean> {
  const rt = getRefreshToken();
  if (!rt) return false;
  if (!refreshInFlight) {
    refreshInFlight = (async () => {
      try {
        const res = await fetch(`${BASE_URL}/auth/refresh`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ refresh_token: rt }),
        });
        if (!res.ok) return false;
        const b = await res.json();
        setAccessToken(b.access_token);
        setRefreshToken(b.refresh_token);
        return true;
      } catch {
        return false;
      } finally {
        refreshInFlight = null;
      }
    })();
  }
  return refreshInFlight;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const send = () => {
    const headers = new Headers(init.headers ?? {});
    if (init.body !== undefined) headers.set("Content-Type", "application/json");
    const token = getAccessToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    if (workspaceId) headers.set("X-Workspace-ID", workspaceId);
    return fetch(`${BASE_URL}${path}`, { ...init, headers });
  };

  let res = await send();

  // Auto-refresh once on expired access token (skip auth endpoints).
  if (res.status === 401 && !path.startsWith("/auth/")) {
    const refreshed = await tryRefresh();
    if (refreshed) {
      res = await send();
    } else {
      clearTokens();
      window.location.assign("/login");
      throw new ApiError(401, "UNAUTHENTICATED", "Sesi berakhir, silakan masuk kembali");
    }
  }

  const body = await res.json().catch(() => null);
  if (!res.ok) {
    const code = body?.error?.code ?? "UNKNOWN";
    const message = body?.error?.message ?? res.statusText;
    throw new ApiError(res.status, code, message);
  }
  return body as T;
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "POST", body: JSON.stringify(body ?? {}) }),
  put: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "PUT", body: JSON.stringify(body ?? {}) }),
  del: <T>(path: string) => request<T>(path, { method: "DELETE" }),
};

// --- Types ---

export interface User {
  id: string;
  email: string;
  display_name: string;
}

export interface Workspace {
  id: string;
  name: string;
  slug: string;
  role?: string;
}

export interface AuthResponse {
  user_id: string;
  access_token: string;
  access_expires_at: number;
  refresh_token: string;
  user: User;
}

export interface QuotaSnapshot {
  percent_used?: number;
  text?: string;
  plan_label?: string;
  plan_value?: string;
  plan_subtext?: string;
  plan_used_percent?: number;
  state?: string;
  quota_status?: string;
  resets_at?: number;
  extra_label?: string | null;
  extra_value?: string | null;
  extra_subtext?: string | null;
  extra_used_percent?: number | null;
  topup_balance?: number;
  topup_total?: number;
}

export interface Account {
  id: string;
  provider_key: string;
  label: string;
  display_identity?: string;
  avatar_url?: string;
  email?: string;
  connection_status: string;
  health_checked_at?: string;
  quota?: QuotaSnapshot;
  last_error?: string;
  masked_hint?: string;
  bound_agents: { id: string; name: string }[];
  bound_count: number;
}

export interface AccountBinding {
  agent_id: string;
  agent_name?: string;
  role: string;
  enabled: boolean;
}

export interface AccountUsage {
  account_id: string;
  provider: string;
  quota?: QuotaSnapshot;
  source: string;
  checked_at?: string;
}

export interface Agent {
  id: string;
  slug: string;
  display_name: string;
  description?: string;
  role_key?: string;
  status: string;
  active_version_id?: string;
  account_label?: string;
  capacity_percent?: number;
}

export interface AgentVersion {
  id: string;
  version_no: number;
  persona_name: string;
  provider_key: string;
  model_key: string;
  config_hash: string;
}

export interface ActivityItem {
  action: string;
  resource_type: string;
  resource_id: string;
  result: string;
  created_at: string;
}

export interface DashboardPresence {
  id: string;
  name: string;
  role?: string;
  description?: string;
  persona: string;
  status: string;
  account_label?: string;
}

export interface DashboardSummary {
  counts: {
    active_agents: number;
    total_agents: number;
    connected_accounts: number;
    healthy_accounts: number;
  };
  presence: DashboardPresence[];
  accounts: Account[];
}