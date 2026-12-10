import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, AtSign, Plus, Search, Send, Settings as SettingsIcon, Users, X } from "lucide-react";
import {
  api, type Agent, type Orchestration, type OrchestrationChild, type PaginationMeta, type RelayResult,
  type Room, type RoomMessage, type RunEventRow,
} from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Input, Modal, Pagination, StatusPill } from "../components/ui";
import {
  MEMBER_ROLE_LABEL, MEMBER_ROLES, MemberPicker, agentNameMap, clockTime,
  loadAgentCatalog, relTime, type MemberRole,
} from "./Rooms";

const MESSAGE_STATUS_LABEL: Record<string, string> = {
  queued: "Antre dieksekusi",
  sent: "Terkirim",
  streaming: "Berlangsung",
  completed: "Selesai",
  failed: "Gagal",
};

const ROOM_STATUS_LABEL: Record<string, string> = {
  active: "Aktif",
  paused: "Dijeda",
  archived: "Diarsipkan",
};

const INTENT_LABEL: Record<string, string> = {
  delegate: "Delegasi",
  inform: "Informasi",
  review: "Review",
  result: "Hasil",
};

const RELAY_REASON_LABEL: Record<string, string> = {
  secret_in_payload: "Payload terdeteksi berisi kredensial atau rahasia.",
  ttl_expired: "Masa berlaku relay sudah lewat.",
  hop_limit_exceeded: "Batas hop relay sudah tercapai.",
  not_room_member: "Pengirim atau penerima bukan anggota aktif room.",
  permission_escalation: "Relay meminta role di atas role penerima.",
  loop_detected: "Relay membentuk loop antar-agent.",
  recipient_not_ready: "Penerima belum memiliki versi agent aktif.",
};

function metaStrings(m: RoomMessage, key: string): string[] {
  const raw = m.metadata?.[key];
  if (!Array.isArray(raw)) return [];
  return raw.filter((v): v is string => typeof v === "string");
}

function metaString(m: RoomMessage, key: string): string | undefined {
  const raw = m.metadata?.[key];
  return typeof raw === "string" && raw ? raw : undefined;
}

function visibilityLabel(v: string): string {
  return v === "workspace" ? "Workspace" : "Privat";
}

interface RelayRequest {
  message: RoomMessage;
  senderAgentId: string;
  sourceText: string;
  initialBody: string;
}

const ONLINE = new Set(["ready", "idle", "busy"]);

export function RoomDetail() {
  const { roomId } = useParams<{ roomId: string }>();
  const { workspace, user } = useSession();
  const navigate = useNavigate();

  const [room, setRoom] = useState<Room | null>(null);
  const [catalog, setCatalog] = useState<Agent[]>([]);
  const [loadError, setLoadError] = useState("");
  const [tab, setTab] = useState<"chat" | "activity">("chat");

  const [switcherRooms, setSwitcherRooms] = useState<Room[]>([]);
  const [switcherQuery, setSwitcherQuery] = useState("");

  const [messages, setMessages] = useState<RoomMessage[]>([]);
  const [orchByTask, setOrchByTask] = useState<Record<string, Orchestration>>({});
  const orchRef = useRef<Record<string, Orchestration>>({});
  const [chatLoading, setChatLoading] = useState(true);
  const [draft, setDraft] = useState("");
  const [mode, setMode] = useState("");
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState("");
  const [replyTo, setReplyTo] = useState<RoomMessage | null>(null);
  const [mentionOpen, setMentionOpen] = useState(false);
  const [notice, setNotice] = useState("");

  const [membersOpen, setMembersOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [relayFor, setRelayFor] = useState<RelayRequest | null>(null);
  const [orchestrationTaskId, setOrchestrationTaskId] = useState<string | null>(null);

  const cursorRef = useRef<string>("");
  const idemKey = useRef<string>(crypto.randomUUID());
  const scrollRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const forceScroll = useRef(false);

  const names = agentNameMap(catalog);
  const archived = room?.status === "archived";
  const members = room?.members ?? [];
  const activeMembers = members.filter((m) => m.is_active);
  const inactiveMembers = members.filter((m) => !m.is_active);

  const loadRoom = useCallback(() => {
    if (!workspace || !roomId) return;
    api
      .get<Room>(`/rooms/${roomId}`)
      .then((r) => { setRoom(r); setLoadError(""); })
      .catch((e) => setLoadError(e instanceof Error ? e.message : "Gagal memuat room"));
  }, [workspace, roomId]);

  const loadSwitcher = useCallback(() => {
    if (!workspace) return;
    api
      .get<{ rooms: Room[] }>("/rooms?per_page=100")
      .then((r) => setSwitcherRooms(r.rooms))
      .catch(() => {});
  }, [workspace]);

  useEffect(() => { loadRoom(); loadSwitcher(); }, [loadRoom, loadSwitcher]);
  useEffect(() => { loadAgentCatalog().then(setCatalog); }, []);

  // Reset chat state when switching rooms via the left rail.
  useEffect(() => {
    setMessages([]);
    setOrchByTask({});
    orchRef.current = {};
    setChatLoading(true);
    setDraft("");
    setReplyTo(null);
    setSendError("");
    setNotice("");
    cursorRef.current = "";
    idemKey.current = crypto.randomUUID();
    forceScroll.current = true;
  }, [roomId]);

  const appendMessages = useCallback((incoming: RoomMessage[]) => {
    if (incoming.length === 0) return;
    setMessages((prev) => {
      const seen = new Set(prev.map((m) => m.id));
      const fresh = incoming.filter((m) => !seen.has(m.id));
      return fresh.length ? [...prev, ...fresh] : prev;
    });
  }, []);

  // Initial chat load walks forward pages (cursor = next_cursor) so the
  // list ends at the newest messages, oldest first.
  useEffect(() => {
    if (!workspace || !roomId) return;
    let cancelled = false;
    (async () => {
      try {
        const all: RoomMessage[] = [];
        let cursor = "";
        for (let i = 0; i < 6; i++) {
          const q = new URLSearchParams({ limit: "50" });
          if (cursor) q.set("cursor", cursor);
          const r = await api.get<{ messages: RoomMessage[]; next_cursor?: string }>(`/rooms/${roomId}/messages?${q}`);
          all.push(...r.messages);
          cursorRef.current = r.next_cursor ?? "";
          if (!r.next_cursor || r.messages.length < 50) break;
          cursor = r.next_cursor;
        }
        if (!cancelled) {
          setMessages(all);
          forceScroll.current = true;
        }
      } catch (e) {
        if (!cancelled) setSendError(e instanceof Error ? e.message : "Gagal memuat pesan");
      } finally {
        if (!cancelled) setChatLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [workspace, roomId]);

  // Poll for new messages from the last cursor while the chat tab is open.
  useEffect(() => {
    if (!workspace || !roomId || archived || tab !== "chat") return;
    const timer = setInterval(() => {
      if (document.hidden || !cursorRef.current) return;
      const q = new URLSearchParams({ limit: "50", cursor: cursorRef.current });
      api
        .get<{ messages: RoomMessage[]; next_cursor?: string }>(`/rooms/${roomId}/messages?${q}`)
        .then((r) => {
          if (r.next_cursor) cursorRef.current = r.next_cursor;
          appendMessages(r.messages);
        })
        .catch(() => {});
    }, 4000);
    return () => clearInterval(timer);
  }, [workspace, roomId, archived, tab, appendMessages]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 160;
    if (forceScroll.current || nearBottom) {
      el.scrollTop = el.scrollHeight;
      forceScroll.current = false;
    }
  }, [messages.length]);

  function senderLabel(m: RoomMessage): string {
    if (m.sender_type === "agent") {
      const a = m.sender_agent_id ? names.get(m.sender_agent_id) : undefined;
      return a?.display_name ?? (m.sender_agent_id ? `Agent ${m.sender_agent_id.slice(0, 8)}` : "Agent");
    }
    if (m.sender_type === "user") {
      return user && m.sender_user_id === user.id ? "Anda" : "Pengguna";
    }
    if (m.sender_type === "system") return "Sistem";
    if (m.sender_type === "tool") return "Tool";
    return m.sender_type;
  }

  function insertMention(token: string) {
    const insert = `@${token} `;
    const ta = textareaRef.current;
    if (!ta) {
      setDraft((d) => (d && !d.endsWith(" ") ? `${d} ${insert}` : d + insert));
      setMentionOpen(false);
      return;
    }
    const start = ta.selectionStart ?? draft.length;
    const end = ta.selectionEnd ?? start;
    const pad = start > 0 && !/\s/.test(draft[start - 1]) ? " " : "";
    const next = draft.slice(0, start) + pad + insert + draft.slice(end);
    setDraft(next);
    setMentionOpen(false);
    requestAnimationFrame(() => {
      const pos = start + pad.length + insert.length;
      ta.focus();
      ta.setSelectionRange(pos, pos);
    });
  }

  async function send() {
    if (!roomId) return;
    const body = draft.trim();
    if (!body || sending) return;
    setSending(true);
    setSendError("");
    try {
      const payload: Record<string, unknown> = { body, idempotency_key: idemKey.current };
      if (mode) payload.execution_mode = mode;
      const res = replyTo
        ? await api.post<{ message: RoomMessage }>(`/rooms/${roomId}/messages/${replyTo.id}/reply`, payload)
        : await api.post<{ message: RoomMessage }>(`/rooms/${roomId}/messages`, payload);
      appendMessages([res.message]);
      idemKey.current = crypto.randomUUID();
      setDraft("");
      setReplyTo(null);
      forceScroll.current = true;
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Gagal mengirim pesan");
    } finally {
      setSending(false);
    }
  }

  // Agent results are not room messages: the worker only stores them on
  // runs (result_summary) and flips the parent message status. The chat
  // therefore renders each dispatched task's child runs under its message,
  // fetched from the orchestration endpoint and refreshed while pending.
  orchRef.current = orchByTask;
  const taskIds = useMemo(
    () => [...new Set(messages.map((m) => metaString(m, "task_id")).filter((v): v is string => Boolean(v)))],
    [messages],
  );

  const fetchOrchestrations = useCallback(async (ids: string[]) => {
    const results = await Promise.all(
      ids.map((id) => api.get<Orchestration>(`/tasks/${id}/orchestration`).catch(() => null)),
    );
    setOrchByTask((prev) => {
      const next = { ...prev };
      results.forEach((r, i) => { if (r) next[ids[i]] = r; });
      return next;
    });
  }, []);

  useEffect(() => {
    const need = taskIds.filter((id) => {
      const o = orchRef.current[id];
      return !o || !o.all_terminal;
    });
    if (need.length) void fetchOrchestrations(need);
  }, [taskIds, fetchOrchestrations]);

  useEffect(() => {
    if (!workspace || !roomId || archived || tab !== "chat") return;
    const timer = setInterval(() => {
      if (document.hidden) return;
      const need = taskIds.filter((id) => {
        const o = orchRef.current[id];
        return o && !o.all_terminal;
      });
      if (need.length) void fetchOrchestrations(need);
    }, 4000);
    return () => clearInterval(timer);
  }, [workspace, roomId, archived, tab, taskIds, fetchOrchestrations]);

  const filteredSwitcher = switcherRooms.filter((r) =>
    r.name.toLowerCase().includes(switcherQuery.trim().toLowerCase()),
  );
  const byId = new Map(messages.map((m) => [m.id, m]));
  const brief = typeof room?.settings?.brief === "string" ? room.settings.brief : "";

  if (loadError && !room) {
    return (
      <div>
        <BackLink onClick={() => navigate("/rooms")} />
        <Card className="mt-4 flex flex-col items-start gap-3">
          <p className="text-sm text-danger">{loadError}</p>
          <Button variant="secondary" onClick={loadRoom}>Coba lagi</Button>
        </Card>
      </div>
    );
  }

  if (!room) {
    return (
      <div>
        <BackLink onClick={() => navigate("/rooms")} />
        <p className="py-16 text-center text-sm text-text-muted">Memuat room…</p>
      </div>
    );
  }

  return (
    <div>
      <BackLink onClick={() => navigate("/rooms")} />

      <div className="mt-3 grid items-start gap-4 xl:grid-cols-[280px_minmax(0,1fr)_300px] lg:grid-cols-[260px_minmax(0,1fr)]">
        {/* Left rail: room switcher (design 05) */}
        <aside className="hidden lg:block">
          <Card className="p-0">
            <div className="border-b border-border p-3">
              <Button className="mb-3 w-full" onClick={() => navigate("/rooms/new")}>
                <Plus className="h-4 w-4" /> Buat Room
              </Button>
              <div className="flex items-center gap-2 rounded-full border border-border bg-surface-muted px-3 py-2">
                <Search className="h-3.5 w-3.5 shrink-0 text-text-muted" />
                <input
                  value={switcherQuery}
                  onChange={(e) => setSwitcherQuery(e.target.value)}
                  placeholder="Cari room…"
                  aria-label="Cari room"
                  className="w-full bg-transparent text-[13px] text-text placeholder:text-text-muted focus:outline-none"
                />
              </div>
            </div>
            <div className="max-h-[520px] overflow-y-auto p-2">
              {filteredSwitcher.length === 0 ? (
                <p className="px-2 py-4 text-[13px] text-text-muted">
                  {switcherQuery.trim() ? "Tidak ada room yang cocok." : "Belum ada room lain."}
                </p>
              ) : (
                filteredSwitcher.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => r.id !== roomId && navigate(`/rooms/${r.id}`)}
                    aria-current={r.id === roomId ? "true" : undefined}
                    className={`mb-1 w-full cursor-pointer rounded-lg px-3 py-2.5 text-left transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                      r.id === roomId ? "bg-brand-50 ring-1 ring-brand-700/30" : "hover:bg-surface-muted"
                    }`}
                  >
                    <span className="flex items-baseline justify-between gap-2">
                      <span className="truncate text-[13px] font-bold text-text">{r.name}</span>
                      <span className="shrink-0 text-[11px] text-text-muted">{relTime(r.updated_at)}</span>
                    </span>
                    <span className="mt-0.5 block text-[12px] text-text-muted">
                      {r.member_count} Agent · {ROOM_STATUS_LABEL[r.status] ?? r.status}
                    </span>
                    {r.description && (
                      <span className="mt-1 line-clamp-1 block text-[12px] text-text-muted">{r.description}</span>
                    )}
                  </button>
                ))
              )}
            </div>
          </Card>
        </aside>

        {/* Center: chat / activity */}
        <section className="min-w-0">
          <Card className="p-0">
            <div className="border-b border-border px-5 pb-3 pt-4">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="text-[18px] font-extrabold tracking-tight text-text">{room.name}</h1>
                <StatusPill status={room.status} />
              </div>
              <p className="mt-1 text-[13px] text-text-muted">
                {activeMembers.length} Agent · {visibilityLabel(room.visibility)} · Diperbarui {relTime(room.updated_at)}
              </p>
              <div className="mt-3 flex gap-1" role="tablist" aria-label="Bagian room">
                <TabButton active={tab === "chat"} onClick={() => setTab("chat")}>Percakapan</TabButton>
                <TabButton active={tab === "activity"} onClick={() => setTab("activity")}>Aktivitas</TabButton>
              </div>
            </div>

            {notice && (
              <div className="mx-5 mt-3 flex items-center justify-between gap-3 rounded-lg bg-brand-50 px-4 py-2.5 text-[13px] text-brand-800">
                <span>{notice}</span>
                <button type="button" aria-label="Tutup pemberitahuan" onClick={() => setNotice("")} className="cursor-pointer text-brand-800 hover:text-text">
                  <X className="h-4 w-4" />
                </button>
              </div>
            )}

            {archived && (
              <p className="mx-5 mt-3 rounded-lg bg-surface-muted px-4 py-2.5 text-[13px] text-text-muted">
                Room ini diarsipkan. Pesan tidak dapat dikirim dan anggota tidak dapat diubah.
              </p>
            )}

            {tab === "chat" ? (
              <>
                <div ref={scrollRef} className="h-[480px] space-y-4 overflow-y-auto px-5 py-4 lg:h-[520px]" aria-label="Pesan room">
                  {chatLoading ? (
                    <p className="py-10 text-center text-sm text-text-muted">Memuat pesan…</p>
                  ) : messages.length === 0 ? (
                    <p className="mx-auto max-w-sm py-10 text-center text-sm text-text-muted">
                      Belum ada pesan di room ini. Kirim pesan pertama — sebut agent dengan tombol Mention Agent,
                      atau kirim tanpa mention untuk mengaktifkan semua agent aktif.
                    </p>
                  ) : (
                    messages.map((m) => (
                      <MessageBubble
                        key={m.id}
                        message={m}
                        senderLabel={senderLabel(m)}
                        parent={m.thread_id ? byId.get(m.thread_id) : undefined}
                        orchestration={metaString(m, "task_id") ? orchByTask[metaString(m, "task_id")!] : undefined}
                        onReply={() => { setReplyTo(m); textareaRef.current?.focus(); }}
                        onRelay={m.sender_type === "agent" && m.sender_agent_id && !archived
                          ? () => setRelayFor({ message: m, senderAgentId: m.sender_agent_id!, sourceText: m.content, initialBody: "" })
                          : undefined}
                        onRelayRun={archived ? undefined : (child) =>
                          setRelayFor({
                            message: m,
                            senderAgentId: child.agent_id,
                            sourceText: child.result_summary ?? m.content,
                            initialBody: child.result_summary ?? "",
                          })}
                        onOrchestration={metaString(m, "task_id") ? (tid) => setOrchestrationTaskId(tid) : undefined}
                      />
                    ))
                  )}
                </div>

                <div className="border-t border-border px-5 py-4">
                  {replyTo && (
                    <div className="mb-3 flex items-center justify-between gap-3 rounded-lg bg-surface-muted px-3 py-2 text-[13px] text-text-muted">
                      <span className="min-w-0 truncate">
                        Membalas <strong className="text-text">{senderLabel(replyTo)}</strong>: {replyTo.content}
                      </span>
                      <button type="button" aria-label="Batal membalas" onClick={() => setReplyTo(null)} className="cursor-pointer shrink-0 text-text-muted hover:text-text">
                        <X className="h-4 w-4" />
                      </button>
                    </div>
                  )}
                  {sendError && <p className="mb-3 rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{sendError}</p>}
                  <div className="relative">
                    {mentionOpen && (
                      <div className="absolute bottom-full left-0 z-20 mb-2 w-72 rounded-xl border border-border bg-surface p-1.5 shadow-popover" role="menu" aria-label="Pilih agent">
                        <button type="button" role="menuitem" onClick={() => insertMention("team")} className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[13px] hover:bg-surface-muted">
                          <span className="font-bold text-brand-800">@team</span>
                          <span className="text-text-muted">semua agent aktif di room</span>
                        </button>
                        {activeMembers.map((mem) => {
                          const a = names.get(mem.agent_id);
                          return (
                            <button key={mem.agent_id} type="button" role="menuitem" onClick={() => insertMention(a?.slug ?? mem.agent_id)}
                              className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[13px] hover:bg-surface-muted">
                              <span className="font-bold text-brand-800">@{a?.slug ?? mem.agent_id.slice(0, 8)}</span>
                              <span className="truncate text-text-muted">{a?.display_name ?? mem.agent_id.slice(0, 8)}</span>
                            </button>
                          );
                        })}
                        {activeMembers.length === 0 && (
                          <p className="px-2.5 py-2 text-[12px] text-text-muted">Belum ada agent aktif di room. Tambahkan lewat Kelola Anggota.</p>
                        )}
                      </div>
                    )}
                    <div className="flex flex-wrap items-end gap-2">
                      <div className="relative">
                        <Button variant="secondary" onClick={() => setMentionOpen((v) => !v)} disabled={archived} className="h-[46px]">
                          <AtSign className="h-4 w-4" /> Mention Agent
                        </Button>
                      </div>
                      <textarea
                        ref={textareaRef}
                        value={draft}
                        onChange={(e) => setDraft(e.target.value)}
                        rows={2}
                        disabled={archived}
                        placeholder={archived ? "Room diarsipkan" : "Ketik pesan ke semua agent…"}
                        aria-label="Isi pesan room"
                        onKeyDown={(e) => {
                          if (e.key === "Enter" && !e.shiftKey) {
                            e.preventDefault();
                            void send();
                          }
                        }}
                        className="min-w-[200px] flex-1 rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:cursor-not-allowed disabled:opacity-50"
                      />
                      <select
                        aria-label="Mode eksekusi"
                        value={mode}
                        disabled={archived}
                        onChange={(e) => setMode(e.target.value)}
                        className="h-[46px] cursor-pointer rounded-md border border-border bg-surface px-2 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30 disabled:cursor-not-allowed"
                      >
                        <option value="">Otomatis</option>
                        <option value="parallel">Paralel</option>
                        <option value="sequential_review">Berurutan + review</option>
                      </select>
                      <Button onClick={() => void send()} disabled={archived || !draft.trim()} loading={sending}>
                        <Send className="h-4 w-4" /> Kirim
                      </Button>
                    </div>
                  </div>
                  <p className="mt-2 text-[12px] text-text-muted">
                    Enter untuk kirim, Shift+Enter baris baru. Tanpa @mention, pesan dikirim ke semua agent aktif.
                    {room.status === "paused" && " Room sedang dijeda, tetapi pesan tetap dapat dikirim."}
                  </p>
                </div>
              </>
            ) : (
              <RoomActivity roomId={room.id} />
            )}
          </Card>
        </section>

        {/* Right rail: Info Room (design 05) */}
        <aside className="min-w-0 lg:col-span-2 xl:col-span-1">
          <Card>
            <h2 className="mb-3 text-[15px] font-bold text-text">Info Room</h2>
            {room.description && <p className="mb-3 text-[13px] text-text-muted">{room.description}</p>}
            <dl className="space-y-2 text-[13px]">
              <InfoRow label="Slug" value={room.slug} />
              <InfoRow label="Visibilitas" value={visibilityLabel(room.visibility)} />
              <InfoRow label="Status" value={ROOM_STATUS_LABEL[room.status] ?? room.status} />
              <InfoRow label="Jumlah Agent" value={`${activeMembers.length} aktif`} />
              <InfoRow label="Dibuat" value={new Date(room.created_at).toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" })} />
              {typeof room.settings?.max_hops === "number" && (
                <InfoRow label="Batas Hop" value={String(room.settings.max_hops)} />
              )}
            </dl>
            {brief && (
              <div className="mt-3">
                <p className="text-[11px] font-bold uppercase tracking-wide text-text-muted">Brief Awal</p>
                <p className="mt-1 whitespace-pre-wrap rounded-lg bg-surface-muted p-3 text-[13px] text-text">{brief}</p>
              </div>
            )}

            <div className="mt-5 border-t border-border pt-4">
              <h3 className="mb-2 flex items-center gap-2 text-[13px] font-bold text-text">
                <Users className="h-4 w-4 text-text-muted" /> Anggota ({activeMembers.length})
              </h3>
              <div className="space-y-1.5">
                {activeMembers.map((mem) => {
                  const a = names.get(mem.agent_id);
                  const online = a ? ONLINE.has(a.presence ?? a.status) : false;
                  return (
                    <div key={mem.agent_id} className="flex items-center gap-2.5 rounded-lg px-1 py-1.5">
                      <span className="relative flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-brand-100 text-[12px] font-bold text-brand-800">
                        {(a?.display_name ?? "?").slice(0, 1).toUpperCase()}
                        {online && <span className="absolute -bottom-0.5 -right-0.5 h-2.5 w-2.5 rounded-full border-2 border-surface bg-brand-700" aria-label="Online" />}
                      </span>
                      <span className="min-w-0 leading-tight">
                        <span className="block truncate text-[13px] font-semibold text-text">{a?.display_name ?? mem.agent_id.slice(0, 8)}</span>
                        <span className="block text-[11px] text-text-muted">{MEMBER_ROLE_LABEL[mem.member_role as MemberRole] ?? mem.member_role}</span>
                      </span>
                    </div>
                  );
                })}
                {activeMembers.length === 0 && <p className="text-[13px] text-text-muted">Belum ada agent aktif.</p>}
              </div>
              {inactiveMembers.length > 0 && (
                <p className="mt-2 text-[12px] text-text-muted">
                  Tidak aktif: {inactiveMembers.map((mem) => names.get(mem.agent_id)?.display_name ?? mem.agent_id.slice(0, 8)).join(", ")}
                </p>
              )}
            </div>

            <div className="mt-5 space-y-2 border-t border-border pt-4">
              <Button variant="secondary" className="w-full" disabled={archived} onClick={() => setMembersOpen(true)}>
                <Users className="h-4 w-4" /> Kelola Anggota
              </Button>
              <Button variant="secondary" className="w-full" disabled={archived} onClick={() => setSettingsOpen(true)}>
                <SettingsIcon className="h-4 w-4" /> Pengaturan Room
              </Button>
            </div>
          </Card>
        </aside>
      </div>

      <MembersModal
        open={membersOpen}
        room={room}
        catalog={catalog}
        onClose={() => setMembersOpen(false)}
        onSaved={() => { setMembersOpen(false); loadRoom(); loadSwitcher(); setNotice("Anggota room diperbarui."); }}
      />
      <SettingsModal
        open={settingsOpen}
        room={room}
        onClose={() => setSettingsOpen(false)}
        onSaved={() => { setSettingsOpen(false); loadRoom(); loadSwitcher(); setNotice("Pengaturan room disimpan."); }}
        onArchived={() => navigate("/rooms")}
      />
      {relayFor && (
        <RelayModal
          request={relayFor}
          activeMembers={activeMembers}
          names={names}
          onClose={() => setRelayFor(null)}
          onRelayed={(msg, note) => {
            appendMessages([msg]);
            setRelayFor(null);
            setNotice(note);
            forceScroll.current = true;
          }}
        />
      )}
      {orchestrationTaskId && (
        <OrchestrationModal taskId={orchestrationTaskId} onClose={() => setOrchestrationTaskId(null)} />
      )}
    </div>
  );
}

function BackLink({ onClick }: { onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="inline-flex cursor-pointer items-center gap-1.5 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
      <ArrowLeft className="h-4 w-4" /> Semua Room
    </button>
  );
}

function TabButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={`cursor-pointer rounded-md px-3 py-1.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
        active ? "bg-brand-700 text-white" : "text-text-muted hover:bg-surface-muted hover:text-text"
      }`}
    >
      {children}
    </button>
  );
}

function InfoRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="text-text-muted">{label}</dt>
      <dd className="truncate font-semibold text-text">{value}</dd>
    </div>
  );
}

function MessageBubble({
  message: m,
  senderLabel,
  parent,
  orchestration,
  onReply,
  onRelay,
  onRelayRun,
  onOrchestration,
}: {
  message: RoomMessage;
  senderLabel: string;
  parent?: RoomMessage;
  orchestration?: Orchestration;
  onReply: () => void;
  onRelay?: () => void;
  onRelayRun?: (child: OrchestrationChild) => void;
  onOrchestration?: (taskId: string) => void;
}) {
  const isUser = m.sender_type === "user";
  const targets = metaStrings(m, "mentioned_agent_ids");
  const unresolved = metaStrings(m, "mention_unresolved");
  const taskId = metaString(m, "task_id");
  const intent = metaString(m, "intent");
  const statusLabel = MESSAGE_STATUS_LABEL[m.status];

  return (
    <div className={`flex ${isUser ? "justify-end" : "justify-start"}`}>
      <div className="max-w-[85%] sm:max-w-[75%]">
        <div className={`flex items-center gap-2 px-1 ${isUser ? "flex-row-reverse" : ""}`}>
          {!isUser && (
            <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-brand-100 text-[11px] font-bold text-brand-800">
              {senderLabel.slice(0, 1).toUpperCase()}
            </span>
          )}
          <span className="text-[12px] font-bold text-text">{senderLabel}</span>
          <span className="text-[11px] tabular-nums text-text-muted">{clockTime(m.created_at)}</span>
          {intent && (
            <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
              Relay · {INTENT_LABEL[intent] ?? intent}
            </span>
          )}
        </div>

        <div
          className={`mt-1.5 rounded-2xl px-4 py-3 text-sm leading-relaxed ${
            isUser
              ? "rounded-br-md bg-brand-700 text-white"
              : "rounded-bl-md border border-border bg-surface text-text"
          }`}
        >
          {parent && (
            <p className={`mb-2 line-clamp-2 rounded-lg px-2.5 py-1.5 text-[12px] ${isUser ? "bg-white/15 text-white/90" : "bg-surface-muted text-text-muted"}`}>
              Membalas: {parent.content}
            </p>
          )}
          <p className="whitespace-pre-wrap break-words">{m.content}</p>
        </div>

        <div className={`mt-1.5 flex flex-wrap items-center gap-1.5 px-1 ${isUser ? "flex-row-reverse" : ""}`}>
          {statusLabel && !(m.status === "sent" && !isUser) && (
            <span className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${m.status === "failed" ? "bg-danger/10 text-danger" : "bg-surface-muted text-text-muted"}`}>
              {statusLabel}
            </span>
          )}
          {isUser && targets.length > 0 && (
            <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
              Ke {targets.length} agent
            </span>
          )}
          {unresolved.length > 0 && (
            <span className="rounded-full bg-warning/10 px-2 py-0.5 text-[11px] font-semibold text-warning">
              Mention tak dikenal: {unresolved.map((t) => `@${t}`).join(", ")}
            </span>
          )}
          <button type="button" onClick={onReply} className="cursor-pointer rounded-full px-2 py-0.5 text-[11px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
            Balas
          </button>
          {onRelay && (
            <button type="button" onClick={onRelay} className="cursor-pointer rounded-full px-2 py-0.5 text-[11px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
              Teruskan ke agent
            </button>
          )}
          {taskId && onOrchestration && (
            <button type="button" onClick={() => onOrchestration(taskId)} className="cursor-pointer rounded-full px-2 py-0.5 text-[11px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
              Orkestrasi
            </button>
          )}
        </div>

        {orchestration && orchestration.children.length > 0 && (
          <div className="mt-2 space-y-2 pl-2 sm:pl-8">
            {orchestration.children.map((c) => (
              <div key={c.run_id} className="rounded-xl border border-border bg-surface px-3.5 py-2.5 text-text">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-brand-100 text-[10px] font-bold text-brand-800">
                    {c.agent_name.slice(0, 1).toUpperCase()}
                  </span>
                  <span className="text-[12px] font-bold">{c.agent_name}</span>
                  <span className="text-[11px] text-text-muted">run #{c.run_no}</span>
                  <span className="ml-auto flex items-center gap-1.5">
                    <StatusPill status={c.status} />
                    {onRelayRun && (
                      <button type="button" onClick={() => onRelayRun(c)} className="cursor-pointer rounded-full px-2 py-0.5 text-[11px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                        Teruskan hasil
                      </button>
                    )}
                  </span>
                </div>
                {c.result_summary ? (
                  <p className="mt-1.5 whitespace-pre-wrap break-words text-[13px] leading-relaxed">{c.result_summary}</p>
                ) : c.error_code ? (
                  <p className="mt-1.5 text-[13px] font-semibold text-danger">Gagal: {c.error_code}</p>
                ) : (
                  <p className="mt-1.5 text-[13px] text-text-muted">
                    {c.status === "queued" ? "Antre dieksekusi…" : c.status === "waiting_approval" ? "Menunggu approval…" : "Sedang berjalan…"}
                  </p>
                )}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function RoomActivity({ roomId }: { roomId: string }) {
  const [events, setEvents] = useState<RunEventRow[]>([]);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [page, setPage] = useState(1);
  const [perPage] = useState(20);

  const load = useCallback(() => {
    setLoading(true);
    const q = new URLSearchParams({ page: String(page), per_page: String(perPage) });
    api
      .get<{ events: RunEventRow[]; pagination: PaginationMeta }>(`/rooms/${roomId}/activity?${q}`)
      .then((r) => { setEvents(r.events); setMeta(r.pagination); setError(""); })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat aktivitas"))
      .finally(() => setLoading(false));
  }, [roomId, page, perPage]);

  useEffect(load, [load]);

  function payloadText(ev: RunEventRow): string {
    const p = ev.payload ?? {};
    const parts: string[] = [];
    if (typeof p.message === "string") parts.push(p.message);
    if (typeof p.status === "string") parts.push(`status: ${p.status}`);
    if (typeof p.error === "string") parts.push(`error: ${p.error}`);
    if (typeof p.error_code === "string") parts.push(`error: ${p.error_code}`);
    if (parts.length) return parts.join(" · ");
    const keys = Object.keys(p);
    return keys.length ? `${keys.length} field payload` : "";
  }

  return (
    <div className="px-5 py-4">
      {error && (
        <div className="mb-3 flex flex-wrap items-center gap-3 rounded-lg border border-danger/30 bg-danger/5 px-4 py-3 text-sm text-danger">
          <span>{error}</span>
          <button type="button" onClick={load} className="cursor-pointer font-semibold underline">Coba lagi</button>
        </div>
      )}
      {loading && events.length === 0 ? (
        <p className="py-10 text-center text-sm text-text-muted">Memuat aktivitas…</p>
      ) : events.length === 0 && !error ? (
        <p className="py-10 text-center text-sm text-text-muted">
          Belum ada aktivitas run di room ini. Aktivitas muncul setelah pesan dikirim ke agent.
        </p>
      ) : (
        <>
          <ol className="divide-y divide-border">
            {events.map((ev, i) => (
              <li key={`${ev.run_id}-${ev.sequence_no}-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5 text-[13px]">
                <span className="tabular-nums text-text-muted">{clockTime(ev.created_at)}</span>
                <span className="font-semibold capitalize text-text">{ev.event_type.replace(/_/g, " ")}</span>
                <span className="text-[11px] text-text-muted">run {ev.run_id.slice(0, 8)} · #{ev.sequence_no}</span>
                {payloadText(ev) && <span className="min-w-0 truncate text-text-muted">{payloadText(ev)}</span>}
              </li>
            ))}
          </ol>
          {meta && (
            <div className="mt-4">
              <Pagination page={meta.page} pageCount={meta.total_pages} total={meta.total_items} noun="event" pageSize={perPage} onPage={setPage} />
            </div>
          )}
        </>
      )}
    </div>
  );
}

function seedSelection(room: Room): Record<string, MemberRole> {
  const out: Record<string, MemberRole> = {};
  for (const m of room.members ?? []) {
    if (!m.is_active) continue;
    out[m.agent_id] = (MEMBER_ROLES as readonly string[]).includes(m.member_role)
      ? (m.member_role as MemberRole)
      : "member";
  }
  return out;
}

function MembersModal({
  open,
  room,
  catalog,
  onClose,
  onSaved,
}: {
  open: boolean;
  room: Room;
  catalog: Agent[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [selected, setSelected] = useState<Record<string, MemberRole>>({});
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (open) {
      setSelected(seedSelection(room));
      setError("");
    }
  }, [open, room]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    try {
      await api.put(`/rooms/${room.id}/members`, {
        members: Object.entries(selected).map(([agent_id, role]) => ({ agent_id, role })),
      });
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan anggota");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal open={open} title="Kelola Anggota" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <MemberPicker catalog={catalog} selected={selected} onChange={setSelected} />
        <p className="text-[12px] text-text-muted">
          Agent yang tidak dicentang dikeluarkan dari room dan berhenti menjadi target mention.
          Perubahan role langsung berlaku untuk relay antar-agent.
        </p>
        {error && <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button type="submit" loading={saving}>Simpan Anggota</Button>
        </div>
      </form>
    </Modal>
  );
}

function SettingsModal({
  open,
  room,
  onClose,
  onSaved,
  onArchived,
}: {
  open: boolean;
  room: Room;
  onClose: () => void;
  onSaved: () => void;
  onArchived: () => void;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<"private" | "workspace">("private");
  const [status, setStatus] = useState<"active" | "paused">("active");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [archiving, setArchiving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName(room.name);
    setDescription(room.description ?? "");
    setVisibility(room.visibility === "workspace" ? "workspace" : "private");
    setStatus(room.status === "paused" ? "paused" : "active");
    setError("");
    setConfirmArchive(false);
  }, [open, room]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError("Nama room wajib diisi.");
      return;
    }
    setSaving(true);
    setError("");
    try {
      await api.patch(`/rooms/${room.id}`, {
        name: name.trim(),
        description: description.trim(),
        visibility,
        status,
      });
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan pengaturan");
    } finally {
      setSaving(false);
    }
  }

  async function archive() {
    if (!confirmArchive) {
      setConfirmArchive(true);
      return;
    }
    setArchiving(true);
    setError("");
    try {
      await api.del(`/rooms/${room.id}`);
      onArchived();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengarsipkan room");
      setArchiving(false);
    }
  }

  return (
    <Modal open={open} title="Pengaturan Room" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <Input id="settings-name" label="Nama room" value={name} onChange={setName} required />
        <div>
          <label htmlFor="settings-desc" className="mb-0.5 block text-[13px] font-semibold text-text">Tujuan kolaborasi</label>
          <textarea
            id="settings-desc"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            rows={3}
            className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label htmlFor="settings-vis" className="mb-0.5 block text-[13px] font-semibold text-text">Visibilitas</label>
            <select
              id="settings-vis"
              value={visibility}
              onChange={(e) => setVisibility(e.target.value as "private" | "workspace")}
              className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
            >
              <option value="private">Privat</option>
              <option value="workspace">Workspace</option>
            </select>
          </div>
          <div>
            <label htmlFor="settings-status" className="mb-0.5 block text-[13px] font-semibold text-text">Status</label>
            <select
              id="settings-status"
              value={status}
              onChange={(e) => setStatus(e.target.value as "active" | "paused")}
              className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
            >
              <option value="active">Aktif</option>
              <option value="paused">Dijeda</option>
            </select>
          </div>
        </div>
        {error && <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button type="submit" loading={saving}>Simpan</Button>
        </div>
      </form>
      <div className="mt-5 border-t border-border pt-4">
        <p className="mb-2 text-[13px] font-semibold text-danger">Arsipkan room</p>
        <p className="mb-3 text-[12px] text-text-muted">
          Room diarsipkan tidak bisa menerima pesan lagi dan anggota tidak bisa diubah.
        </p>
        <button
          type="button"
          onClick={() => void archive()}
          disabled={archiving}
          className="cursor-pointer rounded-md border border-danger/40 px-3.5 py-2 text-[13px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {archiving ? "Mengarsipkan…" : confirmArchive ? "Klik lagi untuk mengarsipkan" : "Arsipkan Room"}
        </button>
        {confirmArchive && !archiving && (
          <button type="button" onClick={() => setConfirmArchive(false)} className="ml-2 cursor-pointer text-[13px] font-semibold text-text-muted hover:text-text">
            Batal
          </button>
        )}
      </div>
    </Modal>
  );
}

function RelayModal({
  request,
  activeMembers,
  names,
  onClose,
  onRelayed,
}: {
  request: RelayRequest;
  activeMembers: { agent_id: string }[];
  names: Map<string, Agent>;
  onClose: () => void;
  onRelayed: (msg: RoomMessage, note: string) => void;
}) {
  const message = request.message;
  const senderId = request.senderAgentId;
  const recipients = activeMembers.filter((mem) => mem.agent_id !== senderId);
  const [recipient, setRecipient] = useState(recipients[0]?.agent_id ?? "");
  const [intent, setIntent] = useState("delegate");
  const [body, setBody] = useState(request.initialBody);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!recipient) {
      setError("Pilih agent penerima relay.");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const res = await api.post<RelayResult>(`/rooms/${message.room_id}/relay`, {
        message_id: message.id,
        correlation_id: message.correlation_id || undefined,
        task_id: metaString(message, "task_id"),
        sender_agent_id: senderId,
        recipient_agent_id: recipient,
        intent,
        ttl_seconds: 300,
        payload: body.trim() ? { body: body.trim() } : {},
      });
      if (res.relay.status === "rejected") {
        const reason = RELAY_REASON_LABEL[res.relay.reason ?? ""] ?? res.relay.reason ?? "Relay ditolak backend.";
        setError(`Relay ditolak: ${reason}`);
        return;
      }
      const toName = names.get(recipient)?.display_name ?? recipient.slice(0, 8);
      const note = res.deduped
        ? `Pesan ini sudah pernah direlay sebelumnya (dedupe backend).`
        : `Relay ${INTENT_LABEL[intent] ?? intent} ke ${toName} terkirim.`;
      if (res.message) {
        onRelayed(res.message, note);
      } else {
        onRelayed(request.message, note);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengirim relay");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal open title="Teruskan ke Agent (Relay)" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <p className="rounded-lg bg-surface-muted p-3 text-[13px] text-text-muted">
          <span className="font-semibold text-text">{names.get(senderId)?.display_name ?? senderId.slice(0, 8)}</span>
          {" · "}
          {request.sourceText.length > 120 ? `${request.sourceText.slice(0, 120)}…` : request.sourceText}
        </p>
        <div>
          <label htmlFor="relay-recipient" className="mb-0.5 block text-[13px] font-semibold text-text">Penerima</label>
          <select
            id="relay-recipient"
            value={recipient}
            onChange={(e) => setRecipient(e.target.value)}
            className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
          >
            {recipients.map((mem) => (
              <option key={mem.agent_id} value={mem.agent_id}>
                {names.get(mem.agent_id)?.display_name ?? mem.agent_id.slice(0, 8)}
              </option>
            ))}
          </select>
          {recipients.length === 0 && <p className="mt-1 text-[12px] text-warning">Tidak ada agent aktif lain di room untuk menerima relay.</p>}
        </div>
        <div>
          <label htmlFor="relay-intent" className="mb-0.5 block text-[13px] font-semibold text-text">Intent</label>
          <select
            id="relay-intent"
            value={intent}
            onChange={(e) => setIntent(e.target.value)}
            className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
          >
            {Object.entries(INTENT_LABEL).map(([value, label]) => (
              <option key={value} value={value}>{label}</option>
            ))}
          </select>
        </div>
        <div>
          <label htmlFor="relay-body" className="mb-0.5 block text-[13px] font-semibold text-text">Isi pesan relay (opsional)</label>
          <textarea
            id="relay-body"
            value={body}
            onChange={(e) => setBody(e.target.value)}
            rows={3}
            placeholder="Kosongkan untuk meneruskan pesan sumber apa adanya…"
            className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
        </div>
        <p className="text-[12px] text-text-muted">
          Satu pesan sumber hanya bisa direlay sekali; pengiriman ulang ke pesan yang sama
          mengembalikan record relay lama (dedupe backend).
        </p>
        {error && <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button type="submit" loading={saving} disabled={recipients.length === 0}>Kirim Relay</Button>
        </div>
      </form>
    </Modal>
  );
}

function OrchestrationModal({ taskId, onClose }: { taskId: string; onClose: () => void }) {
  const [data, setData] = useState<Orchestration | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    api
      .get<Orchestration>(`/tasks/${taskId}/orchestration`)
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat orkestrasi"));
  }, [taskId]);

  return (
    <Modal open title="Orkestrasi Tugas" onClose={onClose}>
      {error ? (
        <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>
      ) : !data ? (
        <p className="py-4 text-center text-sm text-text-muted">Memuat orkestrasi…</p>
      ) : (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2 text-[13px]">
            <span className="rounded-full bg-surface-muted px-2.5 py-1 font-semibold text-text">
              Mode: {data.mode.replace(/_/g, " ")}
            </span>
            <span className={`rounded-full px-2.5 py-1 font-semibold ${data.all_terminal ? "bg-brand-100 text-brand-800" : "bg-warning/10 text-warning"}`}>
              {data.all_terminal ? "Semua run selesai" : "Masih berjalan"}
            </span>
          </div>
          {Object.keys(data.summary).length > 0 && (
            <dl className="space-y-1 text-[13px]">
              {Object.entries(data.summary).map(([k, v]) => (
                <div key={k} className="flex justify-between gap-3">
                  <dt className="text-text-muted">{k.replace(/_/g, " ")}</dt>
                  <dd className="font-semibold text-text">{String(v)}</dd>
                </div>
              ))}
            </dl>
          )}
          <ol className="space-y-2">
            {data.children.map((c) => (
              <li key={c.run_id} className="rounded-lg border border-border px-3.5 py-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-[13px] font-bold text-text">{c.agent_name}</span>
                  <span className="text-[11px] text-text-muted">run #{c.run_no}</span>
                  <span className="ml-auto"><StatusPill status={c.status} /></span>
                </div>
                {c.result_summary && <p className="mt-1 line-clamp-3 text-[12px] text-text-muted">{c.result_summary}</p>}
                {c.error_code && <p className="mt-1 text-[12px] font-semibold text-danger">{c.error_code}</p>}
              </li>
            ))}
            {data.children.length === 0 && <p className="text-[13px] text-text-muted">Belum ada child run pada tugas ini.</p>}
          </ol>
        </div>
      )}
    </Modal>
  );
}
