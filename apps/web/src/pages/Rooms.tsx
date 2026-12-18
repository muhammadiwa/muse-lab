import { api, type Agent, type Room } from "../lib/api";
import { Checkbox, StatusPill } from "../components/ui";

export const MEMBER_ROLES = ["owner", "lead", "member", "viewer"] as const;
export type MemberRole = (typeof MEMBER_ROLES)[number];

export const MEMBER_ROLE_LABEL: Record<MemberRole, string> = {
  owner: "Pemilik",
  lead: "Lead",
  member: "Anggota",
  viewer: "Pengamat",
};

export function relTime(iso?: string): string {
  if (!iso) return "—";
  const diff = Date.now() - new Date(iso).getTime();
  const menit = Math.floor(diff / 60000);
  if (menit < 1) return "baru saja";
  if (menit < 60) return `${menit} menit lalu`;
  const jam = Math.floor(menit / 60);
  if (jam < 24) return `${jam} jam lalu`;
  const hari = Math.floor(jam / 24);
  if (hari < 30) return `${hari} hari lalu`;
  return new Date(iso).toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" });
}

export function clockTime(iso?: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" });
}

// loadAgentCatalog fetches the workspace agent catalog (one page of 100)
// used to name room members and pick new ones.
export function loadAgentCatalog(): Promise<Agent[]> {
  return api
    .get<{ agents: Agent[] }>("/agents?per_page=100")
    .then((r) => r.agents)
    .catch(() => []);
}

export function agentNameMap(catalog: Agent[]): Map<string, Agent> {
  return new Map(catalog.map((a) => [a.id, a]));
}

// Room read markers are device-local (localStorage): last time the user
// opened the room detail. Used for the unread dot on list cards/rail rows.
const READ_KEY_PREFIX = "mcl:room-read:";

export function getRoomReadAt(roomId: string): number {
  const raw = localStorage.getItem(READ_KEY_PREFIX + roomId);
  const t = raw ? Date.parse(raw) : NaN;
  return Number.isNaN(t) ? 0 : t;
}

export function markRoomRead(roomId: string): void {
  localStorage.setItem(READ_KEY_PREFIX + roomId, new Date().toISOString());
}

export function roomHasUnread(room: Room): boolean {
  const last = room.last_message?.created_at ?? room.updated_at;
  const t = last ? Date.parse(last) : 0;
  return t > getRoomReadAt(room.id);
}

// MemberPicker lists catalog agents with a checkbox each and a role select
// that enables once the agent is picked. Selection is agent id -> role.
export function MemberPicker({
  catalog,
  selected,
  onChange,
}: {
  catalog: Agent[];
  selected: Record<string, MemberRole>;
  onChange: (next: Record<string, MemberRole>) => void;
}) {
  function toggle(agent: Agent, checked: boolean) {
    const next = { ...selected };
    if (checked) next[agent.id] = next[agent.id] ?? "member";
    else delete next[agent.id];
    onChange(next);
  }

  function setRole(agentId: string, role: MemberRole) {
    onChange({ ...selected, [agentId]: role });
  }

  if (catalog.length === 0) {
    return (
      <p className="rounded-lg bg-surface-muted p-3 text-[13px] text-text-muted">
        Belum ada agent di workspace ini. Buat agent dulu dari menu Agent, lalu tambahkan ke room.
      </p>
    );
  }

  return (
    <div className="max-h-64 space-y-1 overflow-y-auto rounded-lg border border-border p-2">
      {catalog.map((a) => {
        const picked = a.id in selected;
        return (
          <div key={a.id} className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-md px-1.5 py-1.5 hover:bg-surface-muted">
            <span className="min-w-0 flex-1">
              <Checkbox id={`member-${a.id}`} checked={picked} onChange={(v) => toggle(a, v)}>
                <span className="break-words font-semibold text-text">{a.display_name}</span>
              </Checkbox>
            </span>
            <span className="ml-auto flex items-center gap-2">
              <StatusPill status={a.presence ?? a.status} />
              <select
                aria-label={`Role ${a.display_name} di room`}
                value={selected[a.id] ?? "member"}
                disabled={!picked}
                onChange={(e) => setRole(a.id, e.target.value as MemberRole)}
                className="cursor-pointer rounded-md border border-border bg-surface px-1.5 py-1 text-[12px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 disabled:cursor-not-allowed disabled:opacity-40"
              >
                {MEMBER_ROLES.map((r) => (
                  <option key={r} value={r}>{MEMBER_ROLE_LABEL[r]}</option>
                ))}
              </select>
            </span>
          </div>
        );
      })}
    </div>
  );
}
