import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { MessagesSquare, Plus } from "lucide-react";
import { api, type Agent, type PaginationMeta, type Room } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, Pagination, StatusPill } from "../components/ui";

const ROOM_STATUS_LABEL: Record<string, string> = {
  active: "Aktif",
  paused: "Dijeda",
  archived: "Diarsipkan",
};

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
          <div key={a.id} className="flex items-center gap-2 rounded-md px-1.5 py-1.5 hover:bg-surface-muted">
            <Checkbox id={`member-${a.id}`} checked={picked} onChange={(v) => toggle(a, v)}>
              <span className="font-semibold text-text">{a.display_name}</span>
            </Checkbox>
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

function lastMessagePreview(room: Room, names: Map<string, Agent>): string | null {
  const lm = room.last_message;
  if (!lm) return null;
  if (lm.status === "queued" && lm.sender_type === "user") return "Menunggu balasan agent…";
  const who =
    lm.sender_type === "user"
      ? "Anda"
      : lm.sender_type === "agent"
        ? lm.sender_agent_id
          ? (names.get(lm.sender_agent_id)?.display_name ?? "Agent")
          : "Agent"
        : lm.sender_type;
  return `${who}: ${lm.content}`;
}

export function Rooms() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [rooms, setRooms] = useState<Room[]>([]);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(12);
  const [catalog, setCatalog] = useState<Agent[]>([]);

  useEffect(() => {
    loadAgentCatalog().then(setCatalog);
  }, []);
  const names = agentNameMap(catalog);

  const load = useCallback(() => {
    if (!workspace) return;
    setLoading(true);
    const q = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    api
      .get<{ rooms: Room[]; pagination: PaginationMeta }>(`/rooms?${q}`)
      .then((r) => {
        setRooms(r.rooms);
        setMeta(r.pagination);
        setError("");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat room"))
      .finally(() => setLoading(false));
  }, [workspace, page, perPage]);

  useEffect(load, [load]);

  useEffect(() => {
    if (meta && meta.total_pages > 0 && page > meta.total_pages) setPage(meta.total_pages);
  }, [meta, page]);

  return (
    <div>
      {/* Hero band (Stitch design 05) */}
      <div className="relative mb-5 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex flex-col gap-3 px-4 py-5 sm:flex-row sm:items-center sm:justify-between lg:px-6">
          <div>
            <h1 className="text-[24px] font-bold leading-[30px] tracking-[-0.3px] text-text">Agent Room &amp; Multi-Agent Chat</h1>
            <p className="mt-1 max-w-xl text-[14px] leading-[21px] text-text-muted">
              Kolaborasi multi-agent real-time, eksekusi MCP tools, dan handoff tugas dalam satu ruang.
            </p>
          </div>
          <Button onClick={() => navigate("/rooms/new")} className="shrink-0">
            <Plus className="h-4 w-4" /> Buat Room
          </Button>
        </div>
      </div>

      {error && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-danger/30 bg-danger/5 px-4 py-3 text-sm text-danger">
          <span>{error}</span>
          <button type="button" onClick={load} className="cursor-pointer font-semibold underline">Coba lagi</button>
        </div>
      )}

      {loading && rooms.length === 0 ? (
        <p className="py-10 text-center text-sm text-text-muted">Memuat room…</p>
      ) : rooms.length === 0 && !error ? (
        <Card className="flex flex-col items-center gap-3 py-12 text-center">
          <MessagesSquare className="h-8 w-8 text-text-muted" />
          <p className="max-w-md text-sm text-text-muted">
            Belum ada room. Buat room pertama, tambahkan agent sebagai anggota, lalu mulai kolaborasi dari sana.
          </p>
          <Button onClick={() => navigate("/rooms/new")}>
            <Plus className="h-4 w-4" /> Buat Room Pertama
          </Button>
        </Card>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {rooms.map((room) => (
              <button
                key={room.id}
                type="button"
                onClick={() => navigate(`/rooms/${room.id}`)}
                className="cursor-pointer rounded-lg border border-border bg-surface p-4 text-left shadow-card transition-colors hover:border-brand-700/40 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
              >
                <span className="flex items-start gap-3">
                  <span className="flex shrink-0 -space-x-2 pt-0.5" aria-hidden="true">
                    {(room.members ?? []).filter((m) => m.is_active).slice(0, 4).map((mem) => (
                      <span
                        key={mem.agent_id}
                        className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-100 text-[12px] font-bold text-brand-800 ring-2 ring-surface"
                      >
                        {(names.get(mem.agent_id)?.display_name ?? "?").slice(0, 1).toUpperCase()}
                      </span>
                    ))}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center justify-between gap-2">
                      <span className="flex min-w-0 items-center gap-1.5">
                        <span className="truncate text-[14px] font-semibold text-text">{room.name}</span>
                        {roomHasUnread(room) && (
                          <span className="h-2 w-2 shrink-0 rounded-full bg-brand-700" title="Belum dibaca" aria-label="Belum dibaca" />
                        )}
                      </span>
                      <span className="shrink-0 text-[11px] tabular-nums text-text-muted">{relTime(room.last_message?.created_at ?? room.updated_at)}</span>
                    </span>
                    <span className="mt-0.5 block text-[11px] font-medium text-text-muted">
                      {room.member_count} Agent · {ROOM_STATUS_LABEL[room.status] ?? room.status}
                    </span>
                    {(lastMessagePreview(room, names) ?? room.description) && (
                      <span className="mt-1 line-clamp-2 block text-[13px] leading-relaxed text-text-muted">
                        {lastMessagePreview(room, names) ?? room.description}
                      </span>
                    )}
                  </span>
                </span>
              </button>
            ))}
          </div>
          {meta && (
            <div className="mt-5">
              <Pagination
                page={meta.page}
                pageCount={meta.total_pages}
                total={meta.total_items}
                noun="room"
                pageSize={perPage}
                pageSizeOptions={[6, 12, 24]}
                onPage={setPage}
                onPageSize={(n) => { setPerPage(n); setPage(1); }}
              />
            </div>
          )}
        </>
      )}

    </div>
  );
}

