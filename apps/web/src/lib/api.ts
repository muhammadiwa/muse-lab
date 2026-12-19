import { getAccessToken, setAccessToken, clearTokens } from "./auth";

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

export interface ApiFieldError {
  field: string;
  reason: string;
}

export class ApiError extends Error {
  code: string;
  status: number;
  details?: ApiFieldError[];

  constructor(status: number, code: string, message: string, details?: ApiFieldError[]) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

let refreshInFlight: Promise<boolean> | null = null;

// tryRefresh exchanges the HttpOnly refresh cookie for a rotated
// access token (the API rotates the cookie in the same response).
// Concurrent 401s share a single in-flight refresh.
export async function tryRefresh(): Promise<boolean> {
  if (!refreshInFlight) {
    refreshInFlight = (async () => {
      try {
        const res = await fetch(`${BASE_URL}/auth/refresh`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          credentials: "include",
          body: JSON.stringify({}),
        });
        if (!res.ok) return false;
        const b = await res.json();
        setAccessToken(b.access_token);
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

// authedFetch sends one request with bearer + workspace headers and
// refreshes the token pair once on a 401 (skipped for auth endpoints).
async function authedFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const send = () => {
    const headers = new Headers(init.headers ?? {});
    const token = getAccessToken();
    if (token) headers.set("Authorization", `Bearer ${token}`);
    if (workspaceId) headers.set("X-Workspace-ID", workspaceId);
    return fetch(`${BASE_URL}${path}`, { ...init, headers, credentials: "include" });
  };

  let res = await send();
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
  return res;
}

async function toApiError(res: Response): Promise<ApiError> {
  const body = await res.json().catch(() => null);
  const code = body?.error?.code ?? "UNKNOWN";
  const message = body?.error?.message ?? res.statusText;
  const details = Array.isArray(body?.details)
    ? (body.details.filter((d: unknown) => typeof d === "object" && d !== null) as ApiFieldError[])
    : undefined;
  return new ApiError(res.status, code, message, details);
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers ?? {});
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  const res = await authedFetch(path, { ...init, headers });
  if (!res.ok) throw await toApiError(res);
  return (await res.json().catch(() => null)) as T;
}

export const API_BASE_URL = BASE_URL;

// startWorkflowRun submits a manual workflow run with an idempotency
// key. Concurrent submits for the same workflow (double click, form
// resubmit while the first request is in flight) share one request and
// one key, so the server creates exactly one run.
const workflowRunInFlight = new Map<string, Promise<WorkflowRun>>();
export function startWorkflowRun(workflowId: string, input: Record<string, unknown>): Promise<WorkflowRun> {
  const existing = workflowRunInFlight.get(workflowId);
  if (existing) return existing;
  const promise = api.post<WorkflowRun>(`/workflows/${workflowId}/runs`, {
    input,
    idempotency_key: crypto.randomUUID(),
  }).finally(() => {
    workflowRunInFlight.delete(workflowId);
  });
  workflowRunInFlight.set(workflowId, promise);
  return promise;
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "POST", body: JSON.stringify(body ?? {}) }),
  put: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "PUT", body: JSON.stringify(body ?? {}) }),
  patch: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "PATCH", body: JSON.stringify(body ?? {}) }),
  del: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "DELETE", body: body === undefined ? undefined : JSON.stringify(body) }),
  // Authenticated binary fetch (room attachments): bytes never travel
  // through a public URL; the API enforces workspace ACL.
  getBlob: async (path: string): Promise<Blob> => {
    const res = await authedFetch(path);
    if (!res.ok) throw await toApiError(res);
    return res.blob();
  },
  // Authenticated POST returning a file download (backup export).
  postBlob: async (path: string, body: unknown): Promise<{ blob: Blob; filename: string }> => {
    const res = await authedFetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body ?? {}),
    });
    if (!res.ok) throw await toApiError(res);
    const disposition = res.headers.get("Content-Disposition") ?? "";
    const match = disposition.match(/filename="([^"]+)"/);
    return { blob: await res.blob(), filename: match?.[1] ?? "muse-lab-backup.json" };
  },
  // Multipart single-file upload; the browser sets the boundary header.
  upload: async <T>(path: string, file: File, fields?: Record<string, string>): Promise<T> => {
    const form = new FormData();
    form.append("file", file);
    for (const [k, v] of Object.entries(fields ?? {})) form.append(k, v);
    const res = await authedFetch(path, { method: "POST", body: form });
    if (!res.ok) throw await toApiError(res);
    return (await res.json().catch(() => null)) as T;
  },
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

export interface AccountEgress {
  mode: "direct" | "proxy";
  scheme?: string;
  host?: string;
  port?: number;
  has_credentials: boolean;
  credential_hint?: string;
  pinned?: boolean;
  fail_closed: boolean;
  expected_country?: string;
  expected_asn?: string;
  note?: string;
}

export interface EgressTestResult {
  ok: boolean;
  mode: string;
  scheme?: string;
  host?: string;
  port?: number;
  exit_ip?: string;
  latency_ms: number;
  error?: string;
}

export interface Account {
  id: string;
  provider_key: string;
  label: string;
  display_identity?: string;
  email?: string;
  connection_status: string;
  health_checked_at?: string;
  next_check_at?: string;
  cooldown_until?: string;
  consecutive_failures?: number;
  last_health_error?: string;
  quota?: QuotaSnapshot;
  last_error?: string;
  masked_hint?: string;
  egress: AccountEgress;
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

// PaginationMeta mirrors the backend ?page/?per_page contract: every list
// response carries this block next to its items.
export interface PaginationMeta {
  page: number;
  per_page: number;
  total_items: number;
  total_pages: number;
}

export interface AccountListSummary {
  total: number;
  connected: number;
  near_limit: number;
  bound_agents: number;
  avg_quota_percent: number | null;
}

export interface Agent {
  id: string;
  slug: string;
  display_name: string;
  description?: string;
  role_key?: string;
  status: string;
  presence?: string;
  last_heartbeat_at?: string;
  active_version_id?: string;
  account_label?: string;
  capacity_percent?: number;
  created_at?: string;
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

export interface AgentVersionFull {
  id: string;
  version_no: number;
  persona_name: string;
  system_instruction: string;
  provider_key: string;
  model_key: string;
  temperature?: number;
  max_output_tokens?: number;
  timeout_seconds: number;
  max_concurrency: number;
  fallback_policy: Record<string, unknown>;
  tool_policy: Record<string, unknown>;
  context_policy: Record<string, unknown>;
  config_hash: string;
  created_at: string;
}

export interface AgentBindingRow {
  account_id: string;
  role: string;
  priority: number;
  enabled: boolean;
}

export interface VersionSkillRow {
  skill_id: string;
  skill_name: string;
  skill_slug: string;
  skill_status: string;
  enabled: boolean;
  config?: Record<string, unknown>;
}

export interface AgentToolBindingRow {
  tool_id: string;
  enabled: boolean;
  approval_mode: string;
  limits?: Record<string, unknown>;
}

export interface Skill {
  id: string;
  name: string;
  slug: string;
  description?: string;
  content_ref: string;
  version: number;
  status: string; // draft | active | archived
  created_at?: string;
  updated_at?: string;
}

export interface AgentTaskEntry {
  id: string;
  title: string;
  status: string;
  execution_mode: string;
  room_id?: string;
  run_count: number;
  latest_run_status?: string;
  created_at: string;
}

export interface RunEventRow {
  run_id: string;
  sequence_no: number;
  event_type: string;
  payload: Record<string, unknown>;
  created_at: string;
}

export interface AgentMetrics {
  agent_id: string;
  total_runs: number;
  by_status: Record<string, number>;
  tasks_count: number;
  last_run_at?: string;
}

export interface RunRow {
  id: string;
  task_id: string;
  agent_id: string;
  agent_version_id: string;
  run_no: number;
  status: string;
  result_summary?: string;
  error_code?: string;
  usage?: Record<string, unknown>;
}

export interface McpServer {
  id: string;
  name: string;
  transport: string;
  endpoint?: string;
  secret_ref_id?: string;
  has_secret: boolean;
  status: string;
  timeout_ms: number;
  egress_policy?: Record<string, unknown>;
  last_probe_at?: string;
  last_probe_error?: string;
  created_at?: string;
}

export interface McpProbeInfo {
  ok: boolean;
  latency_ms: number;
  server_name: string;
  protocol_version: string;
  error: string;
}

export interface McpDiscoveryNewTool {
  tool_name: string;
  description: string;
  input_schema?: Record<string, unknown>;
  output_schema?: Record<string, unknown>;
  suggested_risk: string;
}

export interface McpDiscoveryChangedTool {
  tool_name: string;
  fields: string[];
}

export interface McpDiscoveryPreview {
  new_tools: McpDiscoveryNewTool[];
  changed_tools: McpDiscoveryChangedTool[];
  removed_tools: string[];
  discovered_at: string;
}

export interface McpTestFieldError {
  field: string;
  message: string;
}

export interface McpTestResult {
  status: string;
  output?: Record<string, unknown>;
  error_code?: string;
  error_message?: string;
  duration_ms: number;
  invocation_id: string;
  field_errors?: McpTestFieldError[];
}

export interface McpToolBindingInfo {
  agent_id: string;
  agent_name: string;
  agent_version_id: string;
  version_no: number;
  is_active_version: boolean;
  enabled: boolean;
  approval_mode: string;
  limits?: Record<string, unknown>;
}

export interface McpTool {
  id: string;
  server_id: string;
  tool_name: string;
  description?: string;
  input_schema?: Record<string, unknown>;
  output_schema?: Record<string, unknown>;
  enabled: boolean;
  risk_level: string;
}

export interface McpInvocation {
  id: string;
  run_id?: string;
  // Null for manual test calls from the MCP detail page.
  agent_id: string | null;
  tool_id?: string;
  tool_name: string;
  tool_call_id: string;
  status: string;
  input_redacted?: Record<string, unknown>;
  output_redacted?: Record<string, unknown>;
  error_code?: string;
  violation: boolean;
  approval_id?: string;
  duration_ms?: number;
  created_at: string;
  finished_at?: string;
}

export interface Approval {
  id: string;
  resource_type: string; // run | tool_invocation | workflow_run
  resource_id: string;
  requested_by_agent_id?: string;
  action_summary: string;
  risk_level: string; // low | medium | high | critical
  status: string; // pending | approved | rejected | expired | cancelled
  decided_by?: string;
  decision_note?: string;
  expires_at?: string;
  created_at: string;
  decided_at?: string;
}

export interface Task {
  id: string;
  title: string;
  description?: string;
  status: string;
  execution_mode: string;
  assigned_agent_id?: string;
  priority: number;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface TaskRun {
  id: string;
  task_id: string;
  agent_id: string;
  agent_version_id: string;
  run_no: number;
  status: string;
  attempt: number;
  result_summary?: string;
  error_code?: string;
  usage?: Record<string, unknown>;
  started_at?: string;
  finished_at?: string;
  created_at: string;
}

export interface AuditEntry {
  id: number;
  actor_type: string;
  actor_id: string;
  action: string;
  resource_type: string;
  resource_id: string;
  result: string; // success | failed | denied
  created_at: string;
}

export interface RoomMember {
  agent_id: string;
  member_role: string;
  is_active: boolean;
  joined_at: string;
}

export interface RoomLastMessage {
  content: string;
  sender_type: string;
  sender_agent_id?: string;
  status: string;
  created_at: string;
}

export interface Room {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  description?: string;
  room_type?: string;
  visibility: string;
  status: string;
  settings: Record<string, unknown>;
  created_by?: string;
  created_at: string;
  updated_at: string;
  member_count: number;
  members?: RoomMember[];
  last_message?: RoomLastMessage;
}

export interface RoomSharedSkill {
  name: string;
  content: string;
  enabled: boolean;
}

export interface ApprovalRow {
  id: string;
  resource_type: string;
  resource_id: string;
  requested_by_agent_id?: string;
  action_summary: string;
  risk_level: string;
  status: string;
  expires_at?: string;
  created_at: string;
}

export interface RoomFileUpload {
  id: string;
  room_id: string;
  message_id?: string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
  created_at: string;
}

// Attachment descriptor frozen into a message's metadata at post time.
export interface RoomAttachment {
  id: string;
  name: string;
  mime_type: string;
  size_bytes: number;
}

// resolveAgentRoomId finds the room where the agent is an active member
// (most recently updated wins) or creates a one-agent room named after
// the agent, so chat entry points always land in an Agent Room.
export async function resolveAgentRoomId(agentId: string, agentName: string): Promise<string> {
  const res = await api.get<{ rooms: Room[] }>("/rooms?per_page=100");
  const mine = res.rooms
    .filter((r) => (r.members ?? []).some((m) => m.agent_id === agentId && m.is_active))
    .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at));
  if (mine[0]) return mine[0].id;
  const created = await api.post<Room>("/rooms", {
    name: `Chat ${agentName}`,
    member_agent_ids: [agentId],
  });
  return created.id;
}

export interface RoomMessage {
  id: string;
  room_id: string;
  thread_id?: string;
  sender_type: string; // user | agent | system | tool
  sender_user_id?: string;
  sender_agent_id?: string;
  content: string;
  status: string; // queued | sent | streaming | completed | failed
  metadata: Record<string, unknown>;
  correlation_id: string;
  created_at: string;
}

export interface RelayRecord {
  id: string;
  message_id: string;
  room_message_id?: string;
  sender_agent_id: string;
  recipient_agent_id: string;
  intent: string;
  hop_count: number;
  status: string; // dispatched | rejected
  reason?: string;
}

export interface RelayResult {
  relay: RelayRecord;
  deduped: boolean;
  message?: RoomMessage;
}

export interface OrchestrationChild {
  run_id: string;
  agent_id: string;
  agent_name: string;
  run_no: number;
  status: string;
  parent_run_id?: string;
  result_summary?: string;
  error_code?: string;
}

export interface Orchestration {
  task_id: string;
  mode: string;
  all_terminal: boolean;
  summary: Record<string, unknown>;
  children: OrchestrationChild[];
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
export interface WorkflowStep {
  id: string;
  step_key: string;
  position: number;
  name: string;
  kind: string; // agent | approval | mcp | adapter | condition
  agent_id?: string;
  agent_name?: string;
  account_label?: string;
  prompt_template: string;
  depends_on: string[];
  timeout_seconds: number;
  max_retry: number;
  on_error: string; // stop | continue | escalate
  output_artifact?: string;
  config: Record<string, unknown>;
  pos_x: number;
  pos_y: number;
  retry_backoff_seconds: number;
  escalate_to?: string;
}

export interface WorkflowTrigger {
  type: string; // manual | schedule | webhook | github
  schedule_kind?: string; // daily | interval
  schedule_time?: string;
  schedule_interval_minutes?: number;
  schedule_timezone: string;
  next_run_at?: string;
  last_triggered_at?: string;
  webhook_secret_hint?: string;
  webhook_path?: string;
  github_events?: string[];
  github_secret_hint?: string;
  github_path?: string;
}

export interface WorkflowStickyNote {
  id: string;
  text: string;
  color: string; // kuning | hijau | biru | pink | ungu | abu
  pos_x: number;
  pos_y: number;
  width: number;
  height: number;
}

export interface WorkflowPinnedData {
  step_key: string;
  data: unknown;
  source: string; // manual | last_run
  source_run_id?: string;
  updated_at: string;
}

export interface Workflow {
  id: string;
  slug: string;
  name: string;
  description?: string;
  status: string; // draft | published | archived
  version: number;
  // Draft-vs-live: live snapshot version + draft edited since publish.
  published_version?: number;
  has_unpublished_changes?: boolean;
  steps: WorkflowStep[];
  run_count: number;
  runs_succeeded: number;
  runs_failed: number;
  success_rate_percent?: number;
  last_run_at?: string;
  last_run_status?: string;
  trigger: WorkflowTrigger;
  sticky_notes: WorkflowStickyNote[];
  pinned_data: WorkflowPinnedData[];
  created_at: string;
  updated_at: string;
}

export interface WorkflowToolCall {
  id: string;
  tool_name: string;
  status: string;
  duration_ms?: number;
  error_code?: string;
  input?: Record<string, unknown>;
  created_at: string;
  finished_at?: string;
}

export interface WorkflowRunStep {
  id: string;
  step_key: string;
  position: number;
  name: string;
  kind: string;
  agent_id?: string;
  agent_name?: string;
  account_label?: string;
  prompt_template: string;
  depends_on: string[];
  timeout_seconds: number;
  max_retry: number;
  on_error: string;
  output_artifact?: string;
  config: Record<string, unknown>;
  retry_backoff_seconds: number;
  escalate_to?: string;
  status: string; // pending | running | succeeded | failed | skipped | cancelled
  attempt: number;
  data_source?: string; // pinned | reused (absent = executed)
  branch_result?: boolean;
  iteration: number;
  next_attempt_at?: string;
  last_backoff_seconds: number;
  approval_id?: string;
  task_id?: string;
  task_run_id?: string;
  result_summary?: string;
  error_code?: string;
  started_at?: string;
  finished_at?: string;
  duration_ms?: number;
  tokens?: number;
  tool_calls: WorkflowToolCall[];
}

export interface WorkflowRun {
  id: string;
  workflow_id: string;
  workflow_name?: string;
  status: string; // queued | running | succeeded | failed | cancelled
  trigger_source: string; // manual | schedule | webhook | test | github | partial
  partial_from_step_key?: string;
  input: Record<string, unknown>;
  error_code?: string;
  retry_of_id?: string;
  steps: WorkflowRunStep[];
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
}

export interface WorkflowRevision {
  id: string;
  version: number;
  name: string;
  step_count: number;
  created_at: string;
}

export interface AnalyticsSummary {
  days: number;
  since: string;
  generated_at: string;
  accounts: {
    total: number;
    by_status: Record<string, number>;
    avg_quota_percent: number | null;
    near_limit: number;
    rows: {
      account_id: string; label: string; provider_key: string; status: string;
      quota_percent: number | null; health_checked_at?: string; bound_agents: number;
    }[];
  };
  agents: { total: number; by_status: Record<string, number> };
  runs: {
    tasks_total: number; total: number; by_status: Record<string, number>;
    success_rate_percent: number | null; avg_duration_seconds: number | null;
    daily: { day: string; succeeded: number; failed: number; other: number }[];
    by_agent: { agent_id: string; agent_name: string; total: number; succeeded: number; failed: number }[];
  };
  workflows: { total: number; published: number; runs_by_status: Record<string, number> };
  mcp: {
    servers_total: number; servers_by_status: Record<string, number>;
    invocations_total: number; invocations_by_status: Record<string, number>;
    violations: number;
    top_tools: { tool_name: string; total: number; succeeded: number; failed: number; denied: number }[];
  };
  approvals: { pending: number; by_status: Record<string, number> };
  rooms: { total: number; messages: number };
}

export interface AppNotification {
  id: string;
  type: string;
  title: string;
  body: string;
  resource_type?: string;
  resource_id?: string;
  link?: string;
  read_at?: string;
  created_at: string;
}

export interface PushStatus {
  // configured/sending_active stay false until a real push sender exists;
  // vapid_configured only means keys are present on the server.
  configured: boolean;
  vapid_configured: boolean;
  sending_active: boolean;
  vapid_public_key: string;
  subscription_count: number;
}

export interface BackupReport {
  skills_created: number;
  skills_updated: number;
  accounts_created: number;
  accounts_existing: number;
  agents_created: number;
  agents_updated: number;
  agents_unchanged: number;
  mcp_servers_upserted: number;
  mcp_tools_upserted: number;
  workflows_created: number;
  workflows_updated: number;
  secrets_skipped: number;
  history_rows?: Record<string, number>;
  history_skipped?: number;
  room_files?: number;
  warnings: string[];
}

export interface BackupHistoryItem {
  id: string;
  kind: string;
  status: string;
  counts: Record<string, unknown>;
  created_at: string;
}

// --- Gateway / Knowledge / Settings (Stitch 04/08/08b/10) ---

export interface GatewayAgentRow {
  id: string; name: string; slug: string; status: string; role_key: string;
  account_label: string; quota_percent: number | null; tools_enabled: number;
  last_heartbeat_at?: string;
}
export interface GatewaySessionRow {
  kind: string; id: string; name: string; status: string; detail: string; updated_at: string;
}
export interface GatewayMcpRow {
  id: string; name: string; transport: string; status: string; endpoint: string;
  tools_total: number; tools_enabled: number; invocations_24h: number; errors_24h: number;
  avg_latency_ms: number | null; last_probe_at?: string;
  allow_local: boolean; allowed_hosts: string[];
}
export interface GatewayOverview {
  agents_total: number; agents_ready: number; agents_by_status: Record<string, number>;
  rooms_active: number; runs_active: number; workflow_runs_active: number; workflows_published: number;
  accounts_total: number; accounts_connected: number;
  mcp_servers_total: number; mcp_servers_connected: number;
  mcp_tools_total: number; mcp_tools_enabled: number;
  invocations_24h: number; invocation_errors_24h: number;
  error_rate_percent: number | null; avg_latency_ms: number | null;
  pending_approvals: number; relays_24h: number; messages_24h: number;
  policy: {
    destructive_approval: boolean;
    bindings_approval_always: number; bindings_approval_auto: number; bindings_approval_never: number;
    servers_allow_local: number; servers_with_allowlist: number;
  };
  agents: GatewayAgentRow[]; sessions: GatewaySessionRow[]; mcp_servers: GatewayMcpRow[];
}

export interface KnowledgeSource {
  id: string; name: string; source_type: string; collection: string; description: string;
  status: string; chunk_count: number; query_hits: number; query_hits_24h: number;
  last_indexed_at?: string; agent_ids: string[]; agent_names: string[];
  content?: string; chunks?: KnowledgeChunk[];
  created_at: string; updated_at: string;
}
export interface KnowledgeChunk {
  id: string; source_id: string; source_name: string; chunk_index: number;
  heading: string; content: string; token_estimate: number; score: number;
}
export interface KnowledgeList {
  sources: KnowledgeSource[];
  stats: {
    total_sources: number; skills_active: number; indexed_chunks: number;
    avg_retrieval_ms: number | null; retrieval_queries: number;
    by_type: Record<string, number>;
  };
}
export interface KnowledgeSearch {
  results: KnowledgeChunk[]; duration_ms: number; mode: string;
}

export interface WorkspaceSettings {
  workspace_id: string; workspace_name: string; slug: string;
  timezone: string; locale: string;
  multi_account_strategy: string; mcp_destructive_approval: boolean;
  quota_alert_enabled: boolean; quota_alert_threshold: number;
  notification_retention_days: number;
  health_check_light_seconds: number; health_check_full_seconds: number;
  failover_max_accounts: number;
  profile?: { id: string; email: string; display_name: string; last_login_at?: string; created_at: string };
  status?: {
    accounts_total: number; accounts_connected: number;
    agents_total: number; agents_ready: number;
    mcp_servers_total: number; mcp_servers_connected: number;
    pending_approvals: number;
  };
  push?: { configured: boolean; vapid_configured: boolean; sending_active: boolean; subscription_count: number };
  token_masking?: { enabled: boolean; locked: boolean };
}


// downloadFile fetches an authenticated file (Markdown export) and saves
// it via a temporary anchor, honoring the server filename.
export async function downloadFile(path: string, fallbackName: string): Promise<void> {
  const res = await authedFetch(path);
  if (!res.ok) throw await toApiError(res);
  const disposition = res.headers.get("Content-Disposition") ?? "";
  const match = disposition.match(/filename="([^"]+)"/);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = match?.[1] ?? fallbackName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

// --- Conversation search (M8-A) ---

export interface SearchHit {
  type: "message" | "run" | "task" | "workflow";
  id: string;
  title: string;
  snippet: string;
  score: number;
  created_at: string;
  room_id?: string;
  room_name?: string;
  task_id?: string;
  task_title?: string;
  message_id?: string;
  agent_name?: string;
  workflow_id?: string;
  workflow_run_id?: string;
  status?: string;
  deep_link: string;
}

export interface SearchResponse {
  results: SearchHit[];
  next_cursor: string;
}
