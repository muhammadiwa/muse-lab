import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { createPortal } from "react-dom";
import { ArrowLeft, AtSign, BookOpen, Command, Copy, Download, FileText, MessagesSquare, Paperclip, Pin, Plus, RotateCcw, Search, Send, Settings as SettingsIcon, SlidersHorizontal, UserPlus, Users, X } from "lucide-react";
import {
  api, downloadFile, type Agent, type ApprovalRow, type Orchestration, type OrchestrationChild, type PaginationMeta, type RelayResult,
  type Room, type RoomAttachment, type RoomFileUpload, type RoomMessage, type RoomSharedSkill, type RunEventRow,
} from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, Input, Modal, Pagination, StatusPill } from "../components/ui";
import { MobileSheet, clockLabel, useIsMobile } from "../components/mobile";
import { ChevronLeft } from "lucide-react";
import {
  MEMBER_ROLE_LABEL, MEMBER_ROLES, MemberPicker, agentNameMap, clockTime,
  loadAgentCatalog, markRoomRead, relTime, roomHasUnread, type MemberRole,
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

function attachmentsOf(m: RoomMessage): RoomAttachment[] {
  const raw = m.metadata?.attachments;
  if (!Array.isArray(raw)) return [];
  const out: RoomAttachment[] = [];
  for (const item of raw) {
    if (!item || typeof item !== "object") continue;
    const o = item as Record<string, unknown>;
    if (typeof o.id !== "string" || typeof o.name !== "string") continue;
    out.push({
      id: o.id,
      name: o.name,
      mime_type: typeof o.mime_type === "string" ? o.mime_type : "application/octet-stream",
      size_bytes: typeof o.size_bytes === "number" ? o.size_bytes : 0,
    });
  }
  return out;
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

interface PendingFile {
  id: string;
  name: string;
  mime: string;
  size: number;
  previewUrl?: string;
}

async function downloadRoomFile(roomId: string, att: RoomAttachment): Promise<void> {
  const blob = await api.getBlob(`/rooms/${roomId}/files/${att.id}`);
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = att.name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

interface RelayRequest {
  message: RoomMessage;
  senderAgentId: string;
  sourceText: string;
  initialBody: string;
}

const MENTION_RE = /@([A-Za-z0-9_.-]+)/g;

// encodeRoomCursor mirrors the backend room cursor format:
// base64url(`${unixNano}|${messageId}`). Millisecond precision from the
// API timestamp may refetch the boundary message; append de-dupes by id.
function encodeRoomCursor(iso: string, id: string): string {
  const nanos = (BigInt(Date.parse(iso)) * 1000000n).toString();
  return btoa(`${nanos}|${id}`).replace(/\+/g, "-").replace(/\//g, "_").replace(/=/g, "");
}

function extractMentionTokens(text: string): string[] {
  const out: string[] = [];
  for (const m of text.matchAll(MENTION_RE)) {
    const token = m[1].replace(/\.+$/, "");
    if (token) out.push(token);
  }
  return out;
}

// renderTextWithMentions highlights @slug/@team tokens that resolve to a
// room member (or team) so mentions read as mentions in the timeline.
function renderTextWithMentions(
  text: string,
  tokens: Set<string>,
  dark: boolean,
): React.ReactNode {
  const parts: React.ReactNode[] = [];
  let last = 0;
  let key = 0;
  for (const m of text.matchAll(MENTION_RE)) {
    const idx = m.index ?? 0;
    const token = m[1].replace(/\.+$/, "");
    if (!token || !tokens.has(token.toLowerCase())) continue;
    if (idx > last) parts.push(text.slice(last, idx));
    parts.push(
      <span key={key++} className={dark ? "font-bold text-white underline decoration-white/60" : "font-bold text-brand-800"}>
        @{token}
      </span>,
    );
    last = idx + 1 + m[1].length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return parts.length ? parts : text;
}

function dividerLabel(iso: string): string {
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit",
  });
}

const WORKFLOW_MODES = new Set(["parallel", "sequential_review", "a2a_relay"]);

function workflowModeOf(room: Room | null): string {
  const raw = room?.settings?.workflow_mode;
  return typeof raw === "string" && WORKFLOW_MODES.has(raw) ? raw : "";
}

const DRAFT_KEY_PREFIX = "mcl:room-draft:";

interface PromptTemplate {
  shortcut: string;
  title: string;
  content: string;
}

const STARTER_TEMPLATES: PromptTemplate[] = [
  {
    shortcut: "brief",
    title: "Brief konten",
    content: "Buatkan brief konten: topik, target audiens, hook pembuka, struktur isi, dan CTA di akhir.",
  },
  {
    shortcut: "seo",
    title: "Kerangka SEO",
    content: "Susun kerangka SEO: kata kunci utama, subheading, maksud pencarian, dan internal linking yang disarankan.",
  },
  {
    shortcut: "review",
    title: "Checklist review",
    content: "Review hasil ini terhadap: akurasi fakta, kesesuaian brand, kejelasan copy, dan aturan platform. Sebutkan yang kurang.",
  },
];

const TEMPLATES_KEY_PREFIX = "mcl:templates:";
function loadTemplates(workspaceId?: string): PromptTemplate[] {
  if (!workspaceId) return STARTER_TEMPLATES;
  const raw = localStorage.getItem(TEMPLATES_KEY_PREFIX + workspaceId);
  if (!raw) return STARTER_TEMPLATES;
  try {
    const v = JSON.parse(raw);
    if (!Array.isArray(v)) return STARTER_TEMPLATES;
    const out = v.filter(
      (t): t is PromptTemplate =>
        typeof t?.shortcut === "string" && typeof t?.title === "string" && typeof t?.content === "string",
    );
    return out;
  } catch {
    return STARTER_TEMPLATES;
  }
}

function parseSharedSkillsSetting(settings: Record<string, unknown> | undefined): RoomSharedSkill[] {
  const raw = settings?.shared_skills;
  if (!Array.isArray(raw)) return [];
  const out: RoomSharedSkill[] = [];
  for (const item of raw) {
    if (typeof item !== "object" || item === null) continue;
    const m = item as Record<string, unknown>;
    const name = typeof m.name === "string" ? m.name : "";
    const content = typeof m.content === "string" ? m.content : "";
    if (!name.trim() || !content.trim()) continue;
    out.push({ name, content, enabled: m.enabled !== false });
  }
  return out;
}

const ONLINE = new Set(["ready", "idle", "busy"]);

export function RoomDetail({
  roomId: roomIdProp,
  embedded = false,
  onRoomChange,
  onRoomArchived,
}: {
  roomId?: string;
  embedded?: boolean;
  onRoomChange?: (id: string) => void;
  onRoomArchived?: () => void;
} = {}) {
  const params = useParams<{ roomId?: string }>();
  const roomId = roomIdProp ?? params.roomId;
  const [searchParams] = useSearchParams();
  // Deep-link anchor from conversation search (M8-A): ?message=<id>
  const anchorMessageId = searchParams.get("message");
  const [exportBusy, setExportBusy] = useState(false);
  const anchorDoneRef = useRef<string>("");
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
  const [hasOlder, setHasOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [mention, setMention] = useState<{ start: number; end: number; query: string } | null>(null);
  const [mentionIdx, setMentionIdx] = useState(0);
  const [slash, setSlash] = useState<{ start: number; end: number; query: string } | null>(null);
  const [slashIdx, setSlashIdx] = useState(0);
  const [templates, setTemplates] = useState<PromptTemplate[]>(() => loadTemplates(workspace?.id));
  const [templatesOpen, setTemplatesOpen] = useState(false);
  const [contextOpen, setContextOpen] = useState(false);
  const [infoOpen, setInfoOpen] = useState(false);
  const [approvals, setApprovals] = useState<ApprovalRow[]>([]);
  const [pinBusy, setPinBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [pendingFiles, setPendingFiles] = useState<PendingFile[]>([]);
  const [fileBusy, setFileBusy] = useState(false);

  const [membersOpen, setMembersOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [relayFor, setRelayFor] = useState<RelayRequest | null>(null);
  const [orchestrationTaskId, setOrchestrationTaskId] = useState<string | null>(null);

  const cursorRef = useRef<string>("");
  const idemKey = useRef<string>(crypto.randomUUID());
  const scrollRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const forceScroll = useRef(false);

  const names = agentNameMap(catalog);
  const archived = room?.status === "archived";
  const members = useMemo(() => room?.members ?? [], [room?.members]);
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
    setApprovals([]);
    setChatLoading(true);
    setDraft(roomId ? (localStorage.getItem(DRAFT_KEY_PREFIX + roomId) ?? "") : "");
    setReplyTo(null);
    setHasOlder(false);
    setSearchOpen(false);
    setSearchQuery("");
    setMention(null);
    setSlash(null);
    setInfoOpen(false);
    setPendingFiles((prev) => {
      prev.forEach((f) => { if (f.previewUrl) URL.revokeObjectURL(f.previewUrl); });
      return [];
    });
    setFileBusy(false);
    setMode("");
    setSendError("");
    setNotice("");
    cursorRef.current = "";
    idemKey.current = crypto.randomUUID();
    forceScroll.current = true;
    if (roomId) markRoomRead(roomId);
  }, [roomId]);

  // Persist composer draft per room (device-local).
  useEffect(() => {
    if (roomId) localStorage.setItem(DRAFT_KEY_PREFIX + roomId, draft);
  }, [draft, roomId]);

  useEffect(() => {
    setTemplates(loadTemplates(workspace?.id));
  }, [workspace?.id]);

  // Composer default mode follows the room workflow mode until the user
  // picks a per-message override.
  const roomIdRef = room?.id;
  useEffect(() => {
    if (room) setMode(workflowModeOf(room));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [roomIdRef]);

  const appendMessages = useCallback((incoming: RoomMessage[]) => {
    if (incoming.length === 0) return;
    setMessages((prev) => {
      const seen = new Set(prev.map((m) => m.id));
      const fresh = incoming.filter((m) => !seen.has(m.id));
      return fresh.length ? [...prev, ...fresh] : prev;
    });
    if (roomId) markRoomRead(roomId);
  }, [roomId]);

  // Initial chat load fetches the newest page (before=latest) in
  // ascending order; older pages load on demand via "Muat lebih lama".
  useEffect(() => {
    if (!workspace || !roomId) return;
    let cancelled = false;
    (async () => {
      try {
        const r = await api.get<{ messages: RoomMessage[]; has_more?: boolean }>(
          `/rooms/${roomId}/messages?before=latest&limit=50`,
        );
        if (cancelled) return;
        setMessages(r.messages);
        setHasOlder(Boolean(r.has_more));
        const last = r.messages[r.messages.length - 1];
        cursorRef.current = last ? encodeRoomCursor(last.created_at, last.id) : "";
        forceScroll.current = true;
      } catch (e) {
        if (!cancelled) setSendError(e instanceof Error ? e.message : "Gagal memuat pesan");
      } finally {
        if (!cancelled) setChatLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [workspace, roomId]);

  async function loadOlder() {
    if (!roomId || loadingOlder || messages.length === 0) return;
    const first = messages[0];
    const scroller = scrollRef.current;
    const prevHeight = scroller?.scrollHeight ?? 0;
    setLoadingOlder(true);
    try {
      const cursor = encodeRoomCursor(first.created_at, first.id);
      const r = await api.get<{ messages: RoomMessage[]; has_more?: boolean }>(
        `/rooms/${roomId}/messages?before=${cursor}&limit=50`,
      );
      setMessages((prev) => {
        const seen = new Set(prev.map((m) => m.id));
        return [...r.messages.filter((m) => !seen.has(m.id)), ...prev];
      });
      setHasOlder(Boolean(r.has_more));
      requestAnimationFrame(() => {
        if (scroller) scroller.scrollTop = scroller.scrollHeight - prevHeight;
      });
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Gagal memuat pesan lama");
    } finally {
      setLoadingOlder(false);
    }
  }


  async function exportRoom() {
    if (!roomId || exportBusy) return;
    setExportBusy(true);
    try {
      await downloadFile(`/rooms/${roomId}/export?format=md`, "room-percakapan.md");
      setNotice("Ekspor Markdown diunduh.");
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Ekspor gagal");
    } finally {
      setExportBusy(false);
    }
  }

  // Search deep-link: load older pages until the anchored message is in
  // the timeline, then scroll to it and highlight it.
  useEffect(() => {
    if (!anchorMessageId || chatLoading || anchorDoneRef.current === anchorMessageId) return;
    if (messages.some((m) => m.id === anchorMessageId)) {
      anchorDoneRef.current = anchorMessageId;
      forceScroll.current = false;
      requestAnimationFrame(() => {
        document.getElementById(`message-${anchorMessageId}`)
          ?.scrollIntoView({ behavior: "smooth", block: "center" });
      });
    } else if (hasOlder && !loadingOlder) {
      void loadOlder();
    } else if (!hasOlder && messages.length > 0) {
      anchorDoneRef.current = anchorMessageId;
      setNotice("Pesan hasil pencarian tidak ditemukan di room ini.");
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [anchorMessageId, chatLoading, messages, hasOlder, loadingOlder]);

  // Poll for new messages from the last cursor while the chat tab is open.
  useEffect(() => {
    if (!workspace || !roomId || archived || tab !== "chat") return;
    const timer = setInterval(() => {
      if (document.hidden || !cursorRef.current) return;
      const q = new URLSearchParams({ limit: "50", cursor: cursorRef.current });
      api
        .get<{ messages: RoomMessage[]; next_cursor?: string }>(`/rooms/${roomId}/messages?${q}`)
        .then((r) => {
          if (r.next_cursor) {
            cursorRef.current = r.next_cursor;
          } else if (r.messages.length) {
            const last = r.messages[r.messages.length - 1];
            cursorRef.current = encodeRoomCursor(last.created_at, last.id);
          }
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

  function syncMentionFromValue(value: string, pos: number) {
    const before = value.slice(0, pos);
    const m = /(?:^|\s)@([A-Za-z0-9_.-]*)$/.exec(before);
    if (!m) {
      setMention(null);
      return;
    }
    setMention({ start: pos - m[1].length - 1, end: pos, query: m[1] });
    setMentionIdx(0);
  }

  function applyMention(candidate: { token: string }) {
    if (!mention) return;
    const insert = `@${candidate.token} `;
    const next = draft.slice(0, mention.start) + insert + draft.slice(mention.end);
    setDraft(next);
    setMention(null);
    const pos = mention.start + insert.length;
    requestAnimationFrame(() => {
      const ta = textareaRef.current;
      if (ta) {
        ta.focus();
        ta.setSelectionRange(pos, pos);
      }
    });
  }

  function insertMentionAtCaret() {
    const ta = textareaRef.current;
    if (!ta) {
      setDraft((d) => (d && !/\s$/.test(d) ? `${d} @` : `${d}@`));
      return;
    }
    const start = ta.selectionStart ?? draft.length;
    const end = ta.selectionEnd ?? start;
    const pad = start > 0 && !/\s/.test(draft[start - 1]) ? " " : "";
    const next = draft.slice(0, start) + pad + "@" + draft.slice(end);
    const pos = start + pad.length + 1;
    setDraft(next);
    syncMentionFromValue(next, pos);
    requestAnimationFrame(() => {
      ta.focus();
      ta.setSelectionRange(pos, pos);
    });
  }

  function autoLabelFor(m: RoomMessage): string | undefined {
    const role = metaString(m, "auto_routed_channel");
    if (!role) return undefined;
    const agentId = metaString(m, "auto_routed_agent_id");
    const name = agentId ? names.get(agentId)?.display_name : undefined;
    return name ? `Auto · ${role} → ${name}` : `Auto · ${role}`;
  }

  function syncSlashFromValue(value: string, pos: number) {
    const before = value.slice(0, pos);
    const m = /(?:^|\s)\/([A-Za-z0-9_.-]*)$/.exec(before);
    if (!m) {
      setSlash(null);
      return;
    }
    setSlash({ start: pos - m[1].length - 1, end: pos, query: m[1] });
    setSlashIdx(0);
  }

  function syncComposerMenus(ta: HTMLTextAreaElement | null) {
    if (!ta) {
      setMention(null);
      setSlash(null);
      return;
    }
    syncMentionFromValue(ta.value, ta.selectionStart ?? ta.value.length);
    syncSlashFromValue(ta.value, ta.selectionStart ?? ta.value.length);
  }

  function applySlash(template: PromptTemplate) {
    if (!slash) return;
    const next = draft.slice(0, slash.start) + template.content + draft.slice(slash.end);
    setDraft(next);
    setSlash(null);
    const pos = slash.start + template.content.length;
    requestAnimationFrame(() => {
      const ta = textareaRef.current;
      if (ta) {
        ta.focus();
        ta.setSelectionRange(pos, pos);
      }
    });
  }

  function insertSlashAtCaret() {
    const ta = textareaRef.current;
    if (!ta) {
      setDraft((d) => (d && !/\s$/.test(d) ? `${d} /` : `${d}/`));
      return;
    }
    const start = ta.selectionStart ?? draft.length;
    const end = ta.selectionEnd ?? start;
    const pad = start > 0 && !/\s/.test(draft[start - 1]) ? " " : "";
    const next = draft.slice(0, start) + pad + "/" + draft.slice(end);
    const pos = start + pad.length + 1;
    setDraft(next);
    syncSlashFromValue(next, pos);
    requestAnimationFrame(() => {
      ta.focus();
      ta.setSelectionRange(pos, pos);
    });
  }

  function saveTemplatesState(list: PromptTemplate[]) {
    setTemplates(list);
    if (workspace?.id) {
      localStorage.setItem(TEMPLATES_KEY_PREFIX + workspace.id, JSON.stringify(list));
    }
  }

  // Composer routing hint mirrors the reference group-chat semantics:
  // inline @mentions select specific agents; without any mention the
  // message broadcasts to all active members.
  function composerHint(): string {
    const wf = workflowModeOf(room);
    const hops = typeof room?.settings?.max_hops === "number" ? room.settings.max_hops : null;
    const modeSuffix =
      wf === "sequential_review"
        ? " · mode workspace: review berurutan"
        : wf === "a2a_relay"
          ? ` · mode workspace: A2A relay${hops ? ` (maks ${hops} hop)` : ""}`
          : wf === "parallel"
            ? " · mode workspace: paralel"
            : "";
    const tokens = extractMentionTokens(draft);
    if (tokens.length > 0) {
      const labels = [...new Set(tokens)].map((t) => `@${t}`).join(", ");
      return `Terdeteksi ${labels}: hanya agent yang disebut yang menerima pesan${modeSuffix}.`;
    }
    if (wf === "sequential_review") {
      return "Mode review workspace: tanpa @, semua anggota berjalan berurutan mengikuti urutan anggota room.";
    }
    if (wf === "a2a_relay") {
      return `Mode A2A workspace: pesan ke semua anggota; relay antar-agent dapat berantai${hops ? ` hingga ${hops} hop` : ""}.`;
    }
    return `Kirim ke semua agent aktif${modeSuffix}. Ketik @ untuk menyebut agent.`;
  }

  const MAX_ATTACHMENTS = 3;
  const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024;

  async function onPickFiles(files: FileList | null) {
    if (!files?.length || !roomId) return;
    const room = MAX_ATTACHMENTS - pendingFiles.length;
    if (room <= 0) {
      setSendError(`Maksimal ${MAX_ATTACHMENTS} lampiran per pesan.`);
      return;
    }
    setFileBusy(true);
    setSendError("");
    for (const f of Array.from(files).slice(0, room)) {
      if (f.size > MAX_ATTACHMENT_BYTES) {
        setSendError(`“${f.name}” melebihi 10 MiB.`);
        continue;
      }
      try {
        const res = await api.upload<{ file: RoomFileUpload }>(`/rooms/${roomId}/files`, f);
        setPendingFiles((prev) => [
          ...prev,
          {
            id: res.file.id,
            name: res.file.original_name,
            mime: res.file.mime_type,
            size: res.file.size_bytes,
            previewUrl: res.file.mime_type.startsWith("image/") ? URL.createObjectURL(f) : undefined,
          },
        ]);
      } catch (e) {
        setSendError(e instanceof Error ? e.message : `Gagal mengunggah “${f.name}”`);
      }
    }
    setFileBusy(false);
  }

  function removePending(id: string) {
    setPendingFiles((prev) => {
      const hit = prev.find((f) => f.id === id);
      if (hit?.previewUrl) URL.revokeObjectURL(hit.previewUrl);
      return prev.filter((f) => f.id !== id);
    });
  }

  async function send() {
    if (!roomId) return;
    const body = draft.trim();
    if (sending) return;
    if (!body && pendingFiles.length === 0) return;
    if (!body) {
      setSendError("Tulis pesan singkat untuk mengirim lampiran.");
      return;
    }
    setSending(true);
    setSendError("");
    try {
      const payload: Record<string, unknown> = { body, idempotency_key: idemKey.current };
      if (pendingFiles.length > 0) payload.attachment_ids = pendingFiles.map((f) => f.id);
      if (mode) payload.execution_mode = mode;
      const res = replyTo
        ? await api.post<{ message: RoomMessage }>(`/rooms/${roomId}/messages/${replyTo.id}/reply`, payload)
        : await api.post<{ message: RoomMessage }>(`/rooms/${roomId}/messages`, payload);
      appendMessages([res.message]);
      idemKey.current = crypto.randomUUID();
      setPendingFiles((prev) => {
        prev.forEach((f) => { if (f.previewUrl) URL.revokeObjectURL(f.previewUrl); });
        return [];
      });
      setDraft("");
      setMention(null);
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

  const slashCandidates = useMemo(() => {
    const q = (slash?.query ?? "").toLowerCase();
    if (!q) return templates;
    return templates.filter(
      (t) =>
        t.shortcut.toLowerCase().includes(q) ||
        t.title.toLowerCase().includes(q) ||
        t.content.toLowerCase().includes(q),
    );
  }, [slash, templates]);

  const mentionCandidates = useMemo(() => {
    const q = (mention?.query ?? "").toLowerCase();
    const all = [
      { token: "team", label: "@team", sub: "semua agent aktif di room" },
      ...activeMembers.map((mem) => {
        const a = names.get(mem.agent_id);
        const slug = a?.slug ?? mem.agent_id.slice(0, 8);
        return { token: slug, label: `@${slug}`, sub: a?.display_name ?? slug };
      }),
    ];
    return all.filter((c) => !q || c.token.toLowerCase().includes(q) || c.sub.toLowerCase().includes(q));
  }, [mention, activeMembers, names]);

  // Mention/slash popovers render through a body portal positioned from
  // the textarea rect: inside the composer's scroll container they are
  // clipped at its edges and can paint underneath the chat stream. They
  // always open above the textarea, anchored by their bottom edge so the
  // popover hugs the textarea and grows upward at its natural height.
  const [popoverPos, setPopoverPos] = useState<{ bottom: number; left: number; width: number; maxHeight: number } | null>(null);

  useEffect(() => {
    const slashOpen = Boolean(slash && (slashCandidates.length > 0 || templates.length === 0));
    const mentionOpen = Boolean(mention && mentionCandidates.length > 0);
    if (!slashOpen && !mentionOpen) {
      setPopoverPos(null);
      return;
    }
    const place = () => {
      const ta = textareaRef.current;
      if (!ta) return;
      const rect = ta.getBoundingClientRect();
      const desired = slashOpen ? 320 : 288;
      const width = Math.min(desired, window.innerWidth - 16);
      const cap = slashOpen ? 288 : 256;
      const left = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8));
      setPopoverPos({
        bottom: window.innerHeight - rect.top + 8,
        maxHeight: Math.min(cap, Math.max(64, rect.top - 16)),
        left,
        width,
      });
    };
    place();
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, true);
    };
  }, [mention, slash, mentionCandidates, slashCandidates, templates.length]);

  // Latest per-agent run state derived from loaded orchestration children:
  // busy while any run is non-terminal, needsAuth after a needs_auth error.
  const memberRunState = useMemo(() => {
    const map = new Map<string, { busy: boolean; needsAuth: boolean }>();
    for (const o of Object.values(orchByTask)) {
      for (const c of o.children) {
        const cur = map.get(c.agent_id) ?? { busy: false, needsAuth: false };
        cur.busy = !["succeeded", "failed", "cancelled"].includes(c.status);
        cur.needsAuth = c.error_code === "needs_auth";
        map.set(c.agent_id, cur);
      }
    }
    return map;
  }, [orchByTask]);

  const memberRoleByAgent = useMemo(() => {
    const map = new Map<string, string>();
    for (const mem of members) {
      map.set(mem.agent_id, MEMBER_ROLE_LABEL[mem.member_role as MemberRole] ?? mem.member_role);
    }
    return map;
  }, [members]);

  const anyOnline = activeMembers.some((mem) => {
    const a = names.get(mem.agent_id);
    return a ? ONLINE.has(a.presence ?? a.status) : false;
  });

  const needApprovals = useMemo(
    () => Object.values(orchByTask).some((o) => o.children.some((c) => c.status === "waiting_approval")),
    [orchByTask],
  );

  const refreshApprovals = useCallback(() => {
    api
      .get<{ approvals: ApprovalRow[] }>("/approvals?status=pending&per_page=100")
      .then((r) => setApprovals(r.approvals))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (needApprovals) refreshApprovals();
  }, [needApprovals, refreshApprovals]);

  async function retryFailedRuns(taskId: string) {
    const orch = orchByTask[taskId];
    if (!orch) return;
    const failed = orch.children.filter((c) => c.status === "failed" || c.status === "cancelled");
    if (failed.length === 0) return;
    const results = await Promise.allSettled(failed.map((c) => api.post(`/runs/${c.run_id}/retry`, {})));
    const ok = results.filter((r) => r.status === "fulfilled").length;
    setNotice(ok > 0 ? `${ok} run diulangi. Hasilnya akan muncul di percakapan bila berhasil.` : "Gagal mengulangi run.");
    void fetchOrchestrations([taskId]);
  }

  const pendingApprovalTaskId = useMemo(() => {
    for (const [tid, o] of Object.entries(orchByTask)) {
      if (o.children.some((c) => approvals.some((a) => a.resource_type === "run" && a.resource_id === c.run_id))) return tid;
    }
    return null;
  }, [orchByTask, approvals]);

  // Pin appends a snippet to the room brief (shared context), mirroring
  // the reference append-to-shared-context action. Settings are replaced
  // wholesale by the backend, so the full map is sent back merged.
  async function pinToBrief(senderText: string, content: string) {
    if (!room || pinBusy) return;
    const snippet = `[${senderText}] ${content.trim().slice(0, 500)}`;
    const prevBrief = typeof room.settings?.brief === "string" ? room.settings.brief : "";
    const nextBrief = prevBrief ? `${prevBrief}\n${snippet}` : snippet;
    setPinBusy(true);
    try {
      const settings = { ...room.settings, brief: nextBrief };
      await api.patch(`/rooms/${room.id}`, { settings });
      setRoom((r) => (r ? { ...r, settings } : r));
      setNotice("Disematkan ke brief room (panel Info Room).");
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Gagal menyematkan pesan");
    } finally {
      setPinBusy(false);
    }
  }

  async function saveRoomContext(brief: string, skills: RoomSharedSkill[]) {
    if (!room) return;
    try {
      const settings = { ...room.settings, brief: brief.trim(), shared_skills: skills };
      await api.patch(`/rooms/${room.id}`, { settings });
      setRoom((r) => (r ? { ...r, settings } : r));
      setContextOpen(false);
      setNotice("Konteks bersama disimpan. Berlaku untuk dispatch berikutnya.");
    } catch (e) {
      setSendError(e instanceof Error ? e.message : "Gagal menyimpan konteks bersama");
    }
  }

  const mentionTokenSet = useMemo(() => {
    const s = new Set<string>(["team"]);
    for (const mem of activeMembers) {
      const a = names.get(mem.agent_id);
      if (a) s.add(a.slug.toLowerCase());
    }
    return s;
  }, [activeMembers, names]);

  const visibleMessages = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return messages;
    return messages.filter(
      (m) => m.content.toLowerCase().includes(q) || senderLabel(m).toLowerCase().includes(q),
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [messages, searchQuery, catalog, user?.id]);

  const filteredSwitcher = switcherRooms.filter((r) =>
    r.name.toLowerCase().includes(switcherQuery.trim().toLowerCase()),
  );
  const byId = new Map(messages.map((m) => [m.id, m]));
  const brief = typeof room?.settings?.brief === "string" ? room.settings.brief : "";
  const sharedSkillsCount = parseSharedSkillsSetting(room?.settings).filter((s) => s.enabled).length;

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

  const infoPanel = (<>
            <div className="flex flex-col gap-1">
              <h2 className="text-[14px] font-semibold text-text">Info Room</h2>
              {room.description && <p className="break-words text-[13px] leading-relaxed text-text-muted">{room.description}</p>}
            </div>

            <div className="mt-4 border-t border-border pt-3">
              <h3 className="text-[11px] font-semibold uppercase tracking-wider text-text-muted">
                Anggota Room ({activeMembers.length})
              </h3>
              <div className="mt-2 space-y-0.5">
                {activeMembers.map((mem) => {
                  const a = names.get(mem.agent_id);
                  const online = a ? ONLINE.has(a.presence ?? a.status) : false;
                  return (
                    <div key={mem.agent_id} className="flex items-center justify-between gap-2 py-1">
                      <span className="flex min-w-0 items-center gap-2">
                        <span className="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-full border border-border bg-brand-100 text-[11px] font-bold text-brand-800">
                          {(a?.display_name ?? "?").slice(0, 1).toUpperCase()}
                          {online && <span className="absolute -bottom-0.5 -right-0.5 h-2 w-2 rounded-full border-2 border-surface bg-brand-700" aria-label="Online" />}
                        </span>
                        <span className="min-w-0 leading-tight">
                          <span className="block truncate text-[13px] font-medium text-text">{a?.display_name ?? mem.agent_id.slice(0, 8)}</span>
                          {memberRunState.get(mem.agent_id)?.needsAuth ? (
                            <span className="block text-[11px] font-semibold text-warning">Perlu login ulang</span>
                          ) : memberRunState.get(mem.agent_id)?.busy ? (
                            <span className="block text-[11px] text-text-muted">Sedang berjalan</span>
                          ) : null}
                        </span>
                      </span>
                      <span className="shrink-0 text-[11px] text-text-muted">{MEMBER_ROLE_LABEL[mem.member_role as MemberRole] ?? mem.member_role}</span>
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

            {brief && (
              <div className="mt-4 border-t border-border pt-3">
                <p className="text-[11px] font-semibold uppercase tracking-wider text-text-muted">Brief Awal</p>
                <p className="mt-2 whitespace-pre-wrap break-words rounded-md border border-border bg-surface-low p-3 text-[13px] leading-relaxed text-text">{brief}</p>
              </div>
            )}

            <div className="mt-4 border-t border-border pt-3">
              <p className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-text-muted">Detail Room</p>
              <dl className="space-y-2 text-[13px]">
                <InfoRow label="Slug" value={room.slug} />
                <InfoRow label="Status" value={ROOM_STATUS_LABEL[room.status] ?? room.status} />
                <InfoRow label="Jumlah Agent" value={`${activeMembers.length} aktif`} />
                <InfoRow label="Dibuat" value={new Date(room.created_at).toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" })} />
                {typeof room.settings?.max_hops === "number" && (
                  <InfoRow label="Batas Hop" value={String(room.settings.max_hops)} />
                )}
                {sharedSkillsCount > 0 && (
                  <InfoRow label="Skill Bersama" value={`${sharedSkillsCount} aktif`} />
                )}
                {workflowModeOf(room) && (
                  <InfoRow
                    label="Mode Orkestrasi"
                    value={
                      workflowModeOf(room) === "sequential_review"
                        ? "Review berurutan"
                        : workflowModeOf(room) === "a2a_relay"
                          ? "A2A relay"
                          : "Paralel"
                    }
                  />
                )}
              </dl>
            </div>

            <div className="mt-5 space-y-2 border-t border-border pt-4">
              <Button variant="secondary" className="w-full" disabled={archived} onClick={() => { setInfoOpen(false); setContextOpen(true); }}>
                <BookOpen className="h-4 w-4" /> Konteks &amp; Skill Bersama
              </Button>
              <Button variant="secondary" className="w-full" disabled={archived} onClick={() => { setInfoOpen(false); setMembersOpen(true); }}>
                <Users className="h-4 w-4" /> Kelola Anggota
              </Button>
              <Button variant="secondary" className="w-full" disabled={archived} onClick={() => { setInfoOpen(false); setSettingsOpen(true); }}>
                <SettingsIcon className="h-4 w-4" /> Pengaturan Room
              </Button>
              <Button variant="secondary" className="w-full" disabled={exportBusy} onClick={() => void exportRoom()}>
                <Download className="h-4 w-4" /> {exportBusy ? "Mengekspor…" : "Ekspor Markdown"}
              </Button>
            </div>

  </>);

  return (
    <div className={embedded ? "flex min-h-0 flex-1 flex-col" : "flex h-[100dvh] flex-col md:h-[calc(100dvh-7rem)]"}>
      {!embedded && (
        <div className="hidden shrink-0 md:block">
          <BackLink onClick={() => navigate("/rooms")} />
        </div>
      )}
      {embedded && (
        <select
          aria-label="Pilih room"
          value={roomId ?? ""}
          onChange={(e) => onRoomChange?.(e.target.value)}
          className="mb-3 h-[42px] shrink-0 cursor-pointer rounded-md border border-border bg-surface px-3 text-[13px] font-semibold text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 lg:hidden"
        >
          {switcherRooms.map((r) => (
            <option key={r.id} value={r.id}>{r.name}</option>
          ))}
        </select>
      )}

      <div className={`${embedded ? "grid-rows-[minmax(0,1fr)]" : "md:mt-3"} grid min-h-0 flex-1 grid-rows-[minmax(0,1fr)] items-stretch gap-4 overflow-hidden md:overflow-y-auto lg:overflow-hidden xl:grid-cols-[260px_minmax(0,1fr)_280px] lg:grid-cols-[240px_minmax(0,1fr)]`}>
        {/* Left rail: room switcher (design 05) */}
        <aside className="hidden min-h-0 lg:flex lg:flex-col">
          <Card className="flex h-full min-h-0 flex-col p-0">
            <div className="shrink-0 border-b border-border p-3">
              <div className="flex items-center gap-2 rounded-full border border-border bg-surface-low px-3 py-2">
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
            <div className="min-h-0 flex-1 overflow-y-auto p-2">
              {filteredSwitcher.length === 0 ? (
                <p className="px-2 py-4 text-[13px] text-text-muted">
                  {switcherQuery.trim() ? "Tidak ada room yang cocok." : "Belum ada room lain."}
                </p>
              ) : (
                filteredSwitcher.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => {
                      if (r.id === roomId) return;
                      if (embedded && onRoomChange) onRoomChange(r.id);
                      else navigate(`/rooms/${r.id}`);
                    }}
                    aria-current={r.id === roomId ? "true" : undefined}
                    className={`mb-1 w-full cursor-pointer rounded-md border px-3 py-3 text-left transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 ${
                      r.id === roomId
                        ? "border-brand-700/40 bg-brand-50/70"
                        : "border-transparent hover:bg-surface-low"
                    }`}
                  >
                    <span className="flex items-center justify-between gap-2">
                      <span className={`flex min-w-0 items-center gap-1.5 text-[14px] font-semibold ${r.id === roomId ? "text-brand-900" : "text-text"}`}>
                        <span className="truncate">{r.name}</span>
                        {r.id !== roomId && roomHasUnread(r) && (
                          <span className="h-2 w-2 shrink-0 rounded-full bg-brand-700" title="Belum dibaca" aria-label="Belum dibaca" />
                        )}
                      </span>
                      <span className="shrink-0 text-[11px] tabular-nums text-text-muted">{relTime(r.last_message?.created_at ?? r.updated_at)}</span>
                    </span>
                    <span className={`mt-0.5 block text-[11px] font-medium ${r.id === roomId ? "text-brand-800" : "text-text-muted"}`}>
                      {r.member_count} Agent · {ROOM_STATUS_LABEL[r.status] ?? r.status}
                    </span>
                    {r.last_message && (
                      <span className={`mt-0.5 line-clamp-1 block text-[13px] ${r.id === roomId ? "text-brand-900/80" : "text-text-muted"}`}>
                        {r.last_message.sender_type === "user" ? "Anda" : r.last_message.sender_type === "agent" ? (names.get(r.last_message.sender_agent_id ?? "")?.display_name ?? "Agent") : r.last_message.sender_type}: {r.last_message.content}
                      </span>
                    )}
                  </button>
                ))
              )}
            </div>
          </Card>
        </aside>

        {/* Center: chat / activity */}
        <section className={`flex min-w-0 flex-col lg:h-full lg:min-h-0 ${embedded ? "h-full min-h-0" : "h-full min-h-0 md:h-[calc(100dvh-9.5rem)]"}`}>
          <Card className="flex h-full min-h-0 flex-col rounded-none border-0 p-0 shadow-none md:rounded-lg md:border md:shadow-card">
            <div className="shrink-0 border-b border-border px-3 pb-3 pt-[calc(0.5rem+env(safe-area-inset-top))] md:px-4 md:pt-3 lg:px-5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                {!embedded && (
                  <button
                    type="button"
                    onClick={() => navigate("/rooms")}
                    aria-label="Kembali ke daftar room"
                    className="-ml-1 flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-full text-text transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:hidden"
                  >
                    <ChevronLeft className="h-6 w-6" aria-hidden="true" />
                  </button>
                )}
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <div className="flex shrink-0 -space-x-2" aria-hidden="true">
                    {activeMembers.slice(0, 4).map((mem) => (
                      <span
                        key={mem.agent_id}
                        title={names.get(mem.agent_id)?.display_name ?? mem.agent_id}
                        className="flex h-8 w-8 items-center justify-center rounded-full bg-brand-100 text-[12px] font-bold text-brand-800 ring-2 ring-surface"
                      >
                        {(names.get(mem.agent_id)?.display_name ?? "?").slice(0, 1).toUpperCase()}
                      </span>
                    ))}
                    {activeMembers.length > 4 && (
                      <span className="flex h-8 w-8 items-center justify-center rounded-full bg-surface-muted text-[11px] font-bold text-text-muted ring-2 ring-surface">
                        +{activeMembers.length - 4}
                      </span>
                    )}
                  </div>
                  <div className="min-w-0">
                    <h1 className="truncate text-[15px] font-semibold text-text">{room.name}</h1>
                    <p className="text-[12px] font-medium text-brand-800">
                      {activeMembers.length} Agent · {anyOnline ? "Online" : (ROOM_STATUS_LABEL[room.status] ?? room.status)}
                    </p>
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <button
                    type="button"
                    aria-label="Tambah Agent"
                    onClick={() => setMembersOpen(true)}
                    disabled={archived}
                    className="inline-flex min-h-[44px] cursor-pointer items-center gap-1.5 rounded-md border border-border bg-surface-low px-3 text-[12px] font-semibold text-text transition-colors hover:border-brand-700/50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40 md:min-h-0 md:rounded-sm md:py-1.5"
                  >
                    <UserPlus className="h-4 w-4 text-brand-700" aria-hidden="true" /> <span className="hidden sm:inline">Tambah Agent</span>
                  </button>
                  <button
                    type="button"
                    aria-label="Pengaturan room"
                    title="Pengaturan room"
                    onClick={() => setSettingsOpen(true)}
                    disabled={archived}
                    className="inline-flex h-11 w-11 cursor-pointer items-center justify-center rounded-md border border-border bg-surface-low text-text-muted transition-colors hover:border-brand-700/50 hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40 md:h-auto md:w-auto md:rounded-sm md:p-2"
                  >
                    <SlidersHorizontal className="h-4 w-4" aria-hidden="true" />
                  </button>
                </div>
              </div>
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <div className="flex gap-1" role="tablist" aria-label="Bagian room">
                  <TabButton active={tab === "chat"} onClick={() => setTab("chat")}>Percakapan</TabButton>
                  <TabButton active={tab === "activity"} onClick={() => setTab("activity")}>Aktivitas</TabButton>
                </div>
                <div className="ml-auto flex items-center gap-1.5">
                  {tab === "chat" && (
                    <button
                      type="button"
                      aria-label="Cari di percakapan"
                      aria-expanded={searchOpen}
                      onClick={() => { setSearchOpen((v) => !v); if (searchOpen) setSearchQuery(""); }}
                      className={`flex h-11 w-11 cursor-pointer items-center justify-center rounded-md border transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-auto md:w-auto md:p-2 ${searchOpen ? "border-brand-700 bg-brand-700 text-white" : "border-border text-text-muted hover:bg-surface-muted hover:text-text"}`}
                    >
                      <Search className="h-4 w-4" />
                    </button>
                  )}
                  <button
                    type="button"
                    aria-label="Ekspor percakapan Markdown"
                    title="Ekspor percakapan Markdown"
                    disabled={exportBusy}
                    onClick={() => void exportRoom()}
                    className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-md border border-border text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50 md:h-auto md:w-auto md:p-2"
                  >
                    <Download className="h-4 w-4" />
                  </button>
                  <button
                    type="button"
                    aria-expanded={infoOpen}
                    onClick={() => setInfoOpen((v) => !v)}
                    className="inline-flex min-h-[44px] cursor-pointer items-center gap-1.5 rounded-md border border-border px-2.5 text-[12px] font-semibold text-text-muted transition-colors hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-2 xl:hidden"
                  >
                    <Users className="h-4 w-4" /> Info &amp; Anggota
                  </button>
                </div>
              </div>
              {searchOpen && tab === "chat" && (
                <div className="mt-3 flex items-center gap-2">
                  <div className="flex flex-1 items-center gap-2 rounded-full border border-border bg-surface-low px-3 py-2">
                    <Search className="h-3.5 w-3.5 shrink-0 text-text-muted" />
                    <input
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                      placeholder="Cari isi pesan atau nama pengirim (pesan termuat)…"
                      aria-label="Cari di percakapan"
                      className="w-full bg-transparent text-[13px] text-text placeholder:text-text-muted focus:outline-none"
                    />
                  </div>
                  {searchQuery && (
                    <button type="button" onClick={() => setSearchQuery("")} className="cursor-pointer text-[12px] font-semibold text-brand-800 hover:underline">
                      Bersihkan
                    </button>
                  )}
                </div>
              )}
            </div>

            {notice && (
              <div className="mx-5 mt-3 flex items-center justify-between gap-3 rounded-lg bg-brand-50 px-4 py-2.5 text-[13px] text-brand-800">
                <span>{notice}</span>
                <button type="button" aria-label="Tutup pemberitahuan" onClick={() => setNotice("")} className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-full text-brand-800 hover:text-text md:h-auto md:w-auto">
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
                <div ref={scrollRef} className={`flex-1 space-y-4 overflow-y-auto bg-surface-low px-4 py-4 lg:px-5 ${embedded ? "min-h-0" : "min-h-[120px]"}`} aria-label="Pesan room">
                  {chatLoading ? (
                    <p className="py-10 text-center text-sm text-text-muted">Memuat pesan…</p>
                  ) : messages.length === 0 ? (
                    <p className="mx-auto max-w-sm py-10 text-center text-sm text-text-muted">
                      Belum ada pesan di room ini. Kirim pesan pertama — ketik @ untuk menyebut agent,
                      atau kirim tanpa mention untuk mengaktifkan semua agent aktif.
                    </p>
                  ) : (
                    <>
                      {hasOlder && (
                        <div className="text-center">
                          <button
                            type="button"
                            onClick={() => void loadOlder()}
                            disabled={loadingOlder}
                            className="min-h-[44px] cursor-pointer rounded-full border border-border bg-surface px-4 py-1.5 text-[12px] font-semibold text-brand-800 md:min-h-0 transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            {loadingOlder ? "Memuat…" : "Muat pesan lebih lama"}
                          </button>
                        </div>
                      )}
                      {searchQuery.trim() && visibleMessages.length === 0 ? (
                        <p className="py-10 text-center text-sm text-text-muted">
                          Tidak ada pesan termuat yang cocok dengan “{searchQuery.trim()}”.
                        </p>
                      ) : (
                        visibleMessages.map((m, i) => {
                          const prev = visibleMessages[i - 1];
                          const showDivider =
                            !prev || Date.parse(m.created_at) - Date.parse(prev.created_at) > 30 * 60 * 1000;
                          const taskId = metaString(m, "task_id");
                          return (
                            <Fragment key={m.id}>
                              {showDivider && (
                                <div className="flex items-center gap-3 py-1" aria-hidden="true">
                                  <span className="h-px flex-1 bg-border" />
                                  <span className="text-[11px] font-semibold text-text-muted">{dividerLabel(m.created_at)}</span>
                                  <span className="h-px flex-1 bg-border" />
                                </div>
                              )}
                              <div
                                id={`message-${m.id}`}
                                className={anchorMessageId === m.id ? "rounded-xl ring-2 ring-brand-700/60 ring-offset-2" : undefined}
                              >
                              <MessageBubble
                                message={m}
                                senderLabel={senderLabel(m)}
                                roleLabel={m.sender_agent_id ? memberRoleByAgent.get(m.sender_agent_id) : undefined}
                                autoLabel={autoLabelFor(m)}
                                parent={m.thread_id ? byId.get(m.thread_id) : undefined}
                                orchestration={taskId ? orchByTask[taskId] : undefined}
                                mentionTokens={mentionTokenSet}
                                onReply={() => { setReplyTo(m); textareaRef.current?.focus(); }}
                                onPin={archived ? undefined : () => void pinToBrief(senderLabel(m), m.content)}
                                pinDisabled={pinBusy}
                                onRelay={m.sender_type === "agent" && m.sender_agent_id && !archived
                                  ? () => setRelayFor({ message: m, senderAgentId: m.sender_agent_id!, sourceText: m.content, initialBody: "" })
                                  : undefined}
                                roleByAgent={memberRoleByAgent}
                                onRelayRun={archived ? undefined : (child) =>
                                  setRelayFor({
                                    message: m,
                                    senderAgentId: child.agent_id,
                                    sourceText: child.result_summary ?? m.content,
                                    initialBody: child.result_summary ?? "",
                                  })}
                                onRetryTask={taskId && !archived ? () => void retryFailedRuns(taskId) : undefined}
                                onOrchestration={taskId ? (tid) => setOrchestrationTaskId(tid) : undefined}
                              />
                              </div>
                            </Fragment>
                          );
                        })
                      )}
                    </>
                  )}
                </div>

                <div className="max-h-[50dvh] shrink-0 overflow-y-auto border-t border-border bg-surface px-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))] pt-3 md:pb-3 lg:px-4">
                  {approvals.length > 0 && pendingApprovalTaskId && (
                    <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/30 bg-warning/10 px-3 py-2 text-[13px] text-text">
                      <span>
                        <strong className="font-semibold text-warning">{approvals.length} approval menunggu keputusan.</strong>{" "}
                        Run terkait berhenti sampai diputuskan.
                      </span>
                      <button
                        type="button"
                        onClick={() => setOrchestrationTaskId(pendingApprovalTaskId)}
                        className="min-h-[44px] cursor-pointer rounded-md bg-surface px-3 py-1 text-[12px] font-semibold text-text md:min-h-0 md:px-2.5 transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                      >
                        Tinjau approval
                      </button>
                    </div>
                  )}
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
                  {pendingFiles.length > 0 && (
                    <div className="mb-3 flex flex-wrap gap-2" aria-label="Lampiran menunggu dikirim">
                      {pendingFiles.map((f) => (
                        <span key={f.id} className="inline-flex max-w-full items-center gap-2 rounded-full border border-border bg-surface-muted py-1 pl-1.5 pr-2 text-[12px] font-semibold text-text">
                          {f.previewUrl ? (
                            <img src={f.previewUrl} alt="" className="h-6 w-6 shrink-0 rounded-full object-cover" />
                          ) : (
                            <FileText className="h-3.5 w-3.5 shrink-0 text-text-muted" aria-hidden="true" />
                          )}
                          <span className="max-w-[180px] truncate">{f.name}</span>
                          <span className="tabular-nums font-normal text-text-muted">{formatBytes(f.size)}</span>
                          <button type="button" aria-label={`Hapus lampiran ${f.name}`} onClick={() => removePending(f.id)} className="cursor-pointer shrink-0 text-text-muted hover:text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
                            <X className="h-3.5 w-3.5" aria-hidden="true" />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}
                  <div className="mb-2 flex items-center justify-end gap-3">
                    <button
                      type="button"
                      onClick={insertMentionAtCaret}
                      disabled={archived}
                      className="inline-flex min-h-[44px] cursor-pointer items-center gap-1 px-1 text-[12px] font-semibold text-brand-800 transition-colors hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40 md:min-h-0"
                    >
                      <AtSign className="h-3.5 w-3.5" aria-hidden="true" /> Mention Agent
                    </button>
                    <button
                      type="button"
                      onClick={insertSlashAtCaret}
                      disabled={archived}
                      className="inline-flex min-h-[44px] cursor-pointer items-center gap-1 px-1 text-[12px] font-semibold text-brand-800 transition-colors hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40 md:min-h-0"
                    >
                      <Command className="h-3.5 w-3.5" aria-hidden="true" /> Template
                    </button>
                  </div>
                  <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    hidden
                    accept="image/png,image/jpeg,image/gif,image/webp,text/plain,text/markdown,.md,application/pdf"
                    aria-label="Pilih file lampiran"
                    onChange={(e) => {
                      void onPickFiles(e.target.files);
                      e.target.value = "";
                    }}
                  />
                  <div className="flex flex-wrap items-start gap-2">
                    <button
                      type="button"
                      aria-label={fileBusy ? "Mengunggah lampiran" : "Lampiran"}
                      title={fileBusy ? "Mengunggah…" : "Lampiran"}
                      onClick={() => fileInputRef.current?.click()}
                      disabled={archived || fileBusy}
                      className="inline-flex h-[46px] w-[46px] shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface-low text-text-muted transition-colors hover:border-brand-700/50 hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      <Paperclip className="h-4 w-4" aria-hidden="true" />
                    </button>
                    <div className="relative min-w-[160px] flex-1">
                    <textarea
                      ref={textareaRef}
                      value={draft}
                      onChange={(e) => {
                        setDraft(e.target.value);
                        syncComposerMenus(e.currentTarget);
                      }}
                      onClick={(e) => syncComposerMenus(e.currentTarget)}
                      onKeyUp={(e) => {
                        if (e.key.startsWith("Arrow")) syncComposerMenus(e.currentTarget);
                      }}
                      onBlur={() =>
                        window.setTimeout(() => {
                          setMention(null);
                          setSlash(null);
                        }, 120)
                      }
                      rows={2}
                      disabled={archived}
                      placeholder={archived ? "Room diarsipkan" : "Ketik pesan ke semua agent…"}
                      aria-label="Isi pesan room"
                      onKeyDown={(e) => {
                        if (mention && mentionCandidates.length > 0) {
                          if (e.key === "ArrowDown") {
                            e.preventDefault();
                            setMentionIdx((i) => (i + 1) % mentionCandidates.length);
                            return;
                          }
                          if (e.key === "ArrowUp") {
                            e.preventDefault();
                            setMentionIdx((i) => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
                            return;
                          }
                          if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") {
                            e.preventDefault();
                            applyMention(mentionCandidates[Math.min(mentionIdx, mentionCandidates.length - 1)]);
                            return;
                          }
                          if (e.key === "Escape") {
                            e.preventDefault();
                            setMention(null);
                            return;
                          }
                        }
                        if (slash && slashCandidates.length > 0) {
                          if (e.key === "ArrowDown") {
                            e.preventDefault();
                            setSlashIdx((i) => (i + 1) % slashCandidates.length);
                            return;
                          }
                          if (e.key === "ArrowUp") {
                            e.preventDefault();
                            setSlashIdx((i) => (i - 1 + slashCandidates.length) % slashCandidates.length);
                            return;
                          }
                          if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") {
                            e.preventDefault();
                            applySlash(slashCandidates[Math.min(slashIdx, slashCandidates.length - 1)]);
                            return;
                          }
                          if (e.key === "Escape") {
                            e.preventDefault();
                            setSlash(null);
                            return;
                          }
                        }
                        if (e.key === "Enter" && !e.shiftKey) {
                          e.preventDefault();
                          void send();
                        }
                      }}
                      className="w-full rounded-[22px] border border-border bg-surface-low px-4 py-2.5 text-sm text-text placeholder:text-text-muted/70 transition-colors focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:cursor-not-allowed disabled:opacity-50"
                    />
                    </div>
                    <select
                      aria-label="Mode eksekusi"
                      value={mode}
                      disabled={archived}
                      onChange={(e) => setMode(e.target.value)}
                      className="h-[46px] w-[104px] shrink-0 cursor-pointer rounded-md border border-border bg-surface-low px-2 text-[13px] text-text transition-colors focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:cursor-not-allowed disabled:opacity-50 max-md:order-4 max-md:w-full"
                    >
                      <option value="">Otomatis</option>
                      <option value="parallel">Paralel</option>
                      <option value="sequential_review">Review berurutan</option>
                      <option value="a2a_relay">A2A relay</option>
                    </select>
                    <Button onClick={() => void send()} disabled={archived || (!draft.trim() && pendingFiles.length === 0)} loading={sending} className="shrink-0 max-sm:order-3 max-sm:ml-auto">
                      <Send className="h-4 w-4" aria-hidden="true" /> Kirim
                    </Button>
                  </div>
                  <p className="mt-1.5 text-[12px] leading-snug text-text-muted">{composerHint()}</p>
                  {mention && mentionCandidates.length > 0 && popoverPos &&
                    createPortal(
                      <div
                        className="fixed z-[70] max-h-64 overflow-y-auto rounded-xl border border-border bg-surface p-1.5 shadow-popover"
                        style={popoverPos}
                        role="listbox"
                        aria-label="Pilih agent yang disebut"
                      >
                        {mentionCandidates.map((c, i) => (
                          <button
                            key={c.token}
                            type="button"
                            role="option"
                            aria-selected={i === mentionIdx}
                            onMouseDown={(e) => {
                              e.preventDefault();
                              applyMention(c);
                            }}
                            onMouseEnter={() => setMentionIdx(i)}
                            className={`flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[13px] ${i === mentionIdx ? "bg-brand-50" : "hover:bg-surface-muted"}`}
                          >
                            <span className="font-bold text-brand-800">{c.label}</span>
                            <span className="truncate text-text-muted">{c.sub}</span>
                          </button>
                        ))}
                      </div>,
                      document.body,
                    )}
                  {slash && (slashCandidates.length > 0 || templates.length === 0) && popoverPos &&
                    createPortal(
                      <div
                        className="fixed z-[70] max-h-72 overflow-y-auto rounded-xl border border-border bg-surface p-1.5 shadow-popover"
                        style={popoverPos}
                        role="listbox"
                        aria-label="Pilih template prompt"
                      >
                        {slashCandidates.map((t, i) => (
                          <button
                            key={t.shortcut}
                            type="button"
                            role="option"
                            aria-selected={i === slashIdx}
                            onMouseDown={(e) => {
                              e.preventDefault();
                              applySlash(t);
                            }}
                            onMouseEnter={() => setSlashIdx(i)}
                            className={`flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[13px] ${i === slashIdx ? "bg-brand-50" : "hover:bg-surface-muted"}`}
                          >
                            <span className="shrink-0 font-bold text-brand-800">/{t.shortcut}</span>
                            <span className="truncate text-text-muted">{t.title}</span>
                          </button>
                        ))}
                        {slashCandidates.length === 0 && (
                          <p className="px-2.5 py-2 text-[12px] text-text-muted">Tidak ada template yang cocok.</p>
                        )}
                        <button
                          type="button"
                          onMouseDown={(e) => {
                            e.preventDefault();
                            setTemplatesOpen(true);
                          }}
                          className="mt-1 w-full cursor-pointer rounded-lg border-t border-border px-2.5 py-2 text-left text-[12px] font-semibold text-brand-800 hover:bg-brand-50"
                        >
                          Kelola template…
                        </button>
                      </div>,
                      document.body,
                    )}
                  {room.status === "paused" && (
                    <p className="mt-2 text-[12px] text-text-muted">Room sedang dijeda, tetapi pesan tetap dapat dikirim.</p>
                  )}
                </div>
              </>
            ) : (
              <div className="min-h-0 flex-1 overflow-y-auto bg-surface-low px-4 py-4 lg:px-5">
                <RoomActivity roomId={room.id} />
              </div>
            )}
          </Card>
        </section>

        {/* Right rail: Info Room (design 05). Di mobile panel ini jadi
            bottom sheet (di bawah) agar chat+composer tidak menyusut. */}
        <aside className={`hidden min-h-0 min-w-0 lg:col-span-2 xl:col-span-1 ${infoOpen ? "lg:block" : ""} xl:block`}>
          <Card className="h-full overflow-y-auto p-4">{infoPanel}</Card>
        </aside>
      </div>

      <MobileSheet open={infoOpen} title="Info & Anggota" onClose={() => setInfoOpen(false)}>
        <div className="pb-2">{infoPanel}</div>
      </MobileSheet>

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
        onArchived={() => {
          if (embedded && onRoomArchived) onRoomArchived();
          else navigate("/rooms");
        }}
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
        <OrchestrationModal
          taskId={orchestrationTaskId}
          onClose={() => setOrchestrationTaskId(null)}
          onChanged={() => {
            void fetchOrchestrations([orchestrationTaskId]);
            refreshApprovals();
          }}
        />
      )}
      <TemplatesModal
        open={templatesOpen}
        templates={templates}
        onClose={() => setTemplatesOpen(false)}
        onSave={(list) => {
          saveTemplatesState(list);
          setTemplatesOpen(false);
          setSlash(null);
        }}
      />
      {contextOpen && (
        <ContextModal
          room={room}
          onClose={() => setContextOpen(false)}
          onSave={saveRoomContext}
        />
      )}
    </div>
  );
}

function BackLink({ onClick }: { onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="inline-flex min-h-[44px] cursor-pointer items-center gap-1.5 pr-2 text-[13px] font-semibold text-brand-800 hover:underline md:min-h-0 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40">
      <ArrowLeft className="h-4 w-4" /> Semua Room
    </button>
  );
}

// RoomsWorkspace is the /rooms page: hero band (Stitch design 05) above the
// three-panel workspace with the first room already open, so the chat appears
// immediately without a separate list page. Room clicks swap the embedded
// RoomDetail in place; /rooms/:id deep-links render the same workspace
// standalone.
export function RoomsWorkspace() {
  const isMobile = useIsMobile();
  if (isMobile) return <MobileRoomsList />;
  return <DesktopRoomsWorkspace />;
}

// MobileRoomsList is the phone entry to Agent Room (the Stitch design
// jumped straight into one conversation; with more than one room the
// user first needs this list). Data: /rooms (member_count, members,
// last_message) + the agent catalog for member names/presence; unread
// comes from the same device-local read markers as desktop.
function MobileRoomsList() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [rooms, setRooms] = useState<Room[] | null>(null);
  const [catalog, setCatalog] = useState<Agent[]>([]);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");

  const load = useCallback(() => {
    if (!workspace) return;
    setError("");
    api.get<{ rooms: Room[] }>("/rooms?per_page=100")
      .then((r) => setRooms(r.rooms))
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat room"));
    loadAgentCatalog().then(setCatalog);
  }, [workspace]);

  useEffect(load, [load]);

  const names = agentNameMap(catalog);
  const visible = (rooms ?? [])
    .filter((r) => r.name.toLowerCase().includes(query.trim().toLowerCase()))
    .sort((a, b) => Date.parse(b.last_message?.created_at ?? b.updated_at) - Date.parse(a.last_message?.created_at ?? a.updated_at));

  return (
    <div>
      <div className="mb-4 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-[22px] font-extrabold tracking-tight text-text">Agent Room</h1>
          <p className="mt-0.5 text-[13px] text-text-muted">
            {rooms ? `${rooms.filter((r) => r.status !== "archived").length} room aktif` : "Kolaborasi multi-agent dalam satu ruang."}
          </p>
        </div>
        <button
          type="button"
          onClick={() => navigate("/rooms/new")}
          className="flex min-h-[48px] shrink-0 cursor-pointer items-center gap-1.5 rounded-md bg-gradient-to-r from-brand-700 to-brand-800 px-4 text-[14px] font-semibold text-white shadow-[0_6px_14px_-3px_rgba(7,132,67,0.34)] focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
        >
          <Plus className="h-4 w-4" aria-hidden="true" /> Buat Room
        </button>
      </div>

      <label className="mb-3 flex min-h-[48px] items-center gap-2 rounded-full border border-border bg-surface px-4">
        <Search className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
        <input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Cari room…"
          aria-label="Cari room"
          className="w-full bg-transparent text-[14px] text-text placeholder:text-text-muted focus:outline-none"
        />
      </label>

      {error ? (
        <Card className="flex flex-col items-start gap-3 border-danger/30 bg-danger/5">
          <p className="text-sm text-danger">{error}</p>
          <Button variant="secondary" onClick={load}>Coba lagi</Button>
        </Card>
      ) : rooms === null ? (
        <p className="py-12 text-center text-sm text-text-muted">Memuat room…</p>
      ) : visible.length === 0 ? (
        <Card className="flex flex-col items-center gap-3 py-12 text-center">
          <MessagesSquare className="h-8 w-8 text-text-muted" aria-hidden="true" />
          <p className="max-w-xs text-sm text-text-muted">
            {query.trim()
              ? "Tidak ada room yang cocok dengan pencarian."
              : "Belum ada room. Buat room pertama, tambahkan agent sebagai anggota, lalu mulai kolaborasi."}
          </p>
          {!query.trim() && (
            <Button onClick={() => navigate("/rooms/new")}>
              <Plus className="h-4 w-4" /> Buat Room Pertama
            </Button>
          )}
        </Card>
      ) : (
        <ul className="flex flex-col gap-3">
          {visible.map((r) => {
            const members = (r.members ?? []).filter((m) => m.is_active);
            const unread = roomHasUnread(r);
            const last = r.last_message;
            const senderName = last?.sender_agent_id
              ? names.get(last.sender_agent_id)?.display_name
              : last?.sender_type === "user" ? "Anda" : undefined;
            return (
              <li key={r.id}>
                <button
                  type="button"
                  onClick={() => navigate(`/rooms/${r.id}`)}
                  aria-label={`Buka room ${r.name}${unread ? ", ada pesan belum dibaca" : ""}`}
                  className="w-full cursor-pointer rounded-lg border border-border bg-surface p-4 text-left shadow-card transition-colors hover:border-brand-700/40 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                >
                  <span className="flex items-start gap-3">
                    <span className="flex shrink-0 -space-x-2" aria-hidden="true">
                      {members.slice(0, 3).map((mem) => (
                        <span
                          key={mem.agent_id}
                          className="flex h-10 w-10 items-center justify-center rounded-full bg-brand-100 text-[13px] font-bold text-brand-800 ring-2 ring-surface"
                        >
                          {(names.get(mem.agent_id)?.display_name ?? "?").slice(0, 1).toUpperCase()}
                        </span>
                      ))}
                      {members.length === 0 && (
                        <span className="flex h-10 w-10 items-center justify-center rounded-full bg-surface-muted text-text-muted ring-2 ring-surface">
                          <MessagesSquare className="h-5 w-5" />
                        </span>
                      )}
                      {members.length > 3 && (
                        <span className="flex h-10 w-10 items-center justify-center rounded-full bg-surface-muted text-[12px] font-bold text-text-muted ring-2 ring-surface">
                          +{members.length - 3}
                        </span>
                      )}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-2">
                        <span className={`min-w-0 flex-1 truncate text-[15px] text-text ${unread ? "font-extrabold" : "font-bold"}`}>{r.name}</span>
                        <span className="shrink-0 text-[12px] tabular-nums text-text-muted">
                          {clockLabel(last?.created_at ?? r.updated_at)}
                        </span>
                      </span>
                      <span className="mt-0.5 flex items-center gap-2">
                        <span className={`min-w-0 flex-1 truncate text-[13px] ${unread ? "font-semibold text-text" : "text-text-muted"}`}>
                          {last ? `${senderName ? `${senderName}: ` : ""}${last.content}` : r.description || "Belum ada pesan"}
                        </span>
                        {unread && <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-brand-700" aria-hidden="true" />}
                      </span>
                      <span className="mt-1 block text-[12px] text-text-muted">
                        {r.member_count} agent{r.status === "archived" ? " · diarsipkan" : r.status === "paused" ? " · dijeda" : ""}
                      </span>
                    </span>
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

function DesktopRoomsWorkspace() {
  const { workspace } = useSession();
  const navigate = useNavigate();
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);
  const [error, setError] = useState("");

  const pickFirst = useCallback(() => {
    if (!workspace) return;
    setChecked(false);
    api
      .get<{ rooms: Room[] }>("/rooms?per_page=100")
      .then((r) => {
        const first = r.rooms.find((x) => x.status !== "archived") ?? r.rooms[0];
        setSelectedId(first?.id ?? null);
        setError("");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat room"))
      .finally(() => setChecked(true));
  }, [workspace]);

  useEffect(() => {
    pickFirst();
  }, [pickFirst]);

  return (
    <div className="flex h-[calc(100dvh-6rem)] flex-col sm:h-[calc(100dvh-7rem)]">
      {/* Hero band (Stitch design 05) */}
      <div className="relative mb-4 shrink-0 overflow-hidden rounded-lg border border-border bg-gradient-to-b from-surface via-surface-low to-bg">
        <svg className="pointer-events-none absolute right-0 top-0 h-full w-full lg:w-[70%]" viewBox="0 0 1100 128" fill="none" preserveAspectRatio="none" aria-hidden="true">
          <path d="M160 128C310 80 460 102 640 68C790 40 920 54 1100 8V128H160Z" fill="#E7F6ED" fillOpacity="0.9" />
          <path d="M420 128C540 90 650 106 790 76C910 50 1000 58 1100 28V128H420Z" fill="#078443" fillOpacity="0.10" />
        </svg>
        <div className="relative flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-start sm:justify-between lg:px-6">
          <div>
            <h1 className="text-[24px] font-bold leading-[30px] tracking-[-0.3px] text-text">Agent Room &amp; Multi-Agent Chat</h1>
            <p className="mt-1 hidden max-w-xl text-[14px] leading-[21px] text-text-muted sm:block">
              Kolaborasi multi-agent real-time, eksekusi MCP tools, dan handoff tugas dalam satu ruang.
            </p>
          </div>
          <Button onClick={() => navigate("/rooms/new")} className="shrink-0 max-sm:self-start">
            <Plus className="h-4 w-4" /> Buat Room
          </Button>
        </div>
      </div>

      {error && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-danger/30 bg-danger/5 px-4 py-3 text-sm text-danger">
          <span>{error}</span>
          <button type="button" onClick={pickFirst} className="cursor-pointer font-semibold underline">Coba lagi</button>
        </div>
      )}

      {!selectedId ? (
        checked && !error ? (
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
          <p className="py-10 text-center text-sm text-text-muted">Memuat room…</p>
        )
      ) : (
        <RoomDetail
          key={selectedId}
          roomId={selectedId}
          embedded
          onRoomChange={setSelectedId}
          onRoomArchived={pickFirst}
        />
      )}
    </div>
  );
}

function TabButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={`flex min-h-[44px] cursor-pointer items-center rounded-md px-3 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${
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

function AttachmentView({ roomId, att }: { roomId: string; att: RoomAttachment }) {
  const isImage = att.mime_type.startsWith("image/");
  const [url, setUrl] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!isImage) return;
    let cancelled = false;
    let objectUrl: string | null = null;
    api
      .getBlob(`/rooms/${roomId}/files/${att.id}`)
      .then((blob) => {
        if (cancelled) return;
        objectUrl = URL.createObjectURL(blob);
        setUrl(objectUrl);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [roomId, att.id, isImage]);

  async function download() {
    setBusy(true);
    try {
      await downloadRoomFile(roomId, att);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  if (isImage) {
    if (failed) return <p className="text-[12px] opacity-80">Gambar “{att.name}” gagal dimuat.</p>;
    if (!url) return <p className="text-[12px] opacity-70">Memuat gambar…</p>;
    return (
      <button
        type="button"
        onClick={() => void download()}
        disabled={busy}
        title={`Unduh ${att.name}`}
        aria-label={`Unduh ${att.name}`}
        className="cursor-pointer disabled:cursor-not-allowed disabled:opacity-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-white/70"
      >
        <img src={url} alt={att.name} className="max-h-44 max-w-full rounded-lg object-contain" />
      </button>
    );
  }

  return (
    <button
      type="button"
      onClick={() => void download()}
      disabled={busy}
      title={`Unduh ${att.name}`}
      className="inline-flex max-w-full cursor-pointer items-center gap-2 rounded-lg border border-border bg-surface px-3 py-2 text-left text-[12px] font-semibold text-text transition-colors hover:bg-surface-muted disabled:cursor-not-allowed disabled:opacity-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
    >
      <FileText className="h-4 w-4 shrink-0 text-text-muted" aria-hidden="true" />
      <span className="min-w-0">
        <span className="block max-w-[220px] truncate">{att.name}</span>
        <span className="block tabular-nums font-normal text-text-muted">
          {failed ? "Gagal diunduh — coba lagi" : formatBytes(att.size_bytes)}
        </span>
      </span>
      <Download className="h-3.5 w-3.5 shrink-0 text-text-muted" aria-hidden="true" />
    </button>
  );
}

function MessageBubble({
  message: m,
  senderLabel,
  roleLabel,
  autoLabel,
  parent,
  orchestration,
  mentionTokens,
  onReply,
  onPin,
  pinDisabled,
  onRelay,
  onRelayRun,
  onRetryTask,
  onOrchestration,
  roleByAgent,
}: {
  message: RoomMessage;
  senderLabel: string;
  roleLabel?: string;
  autoLabel?: string;
  parent?: RoomMessage;
  orchestration?: Orchestration;
  mentionTokens: Set<string>;
  onReply: () => void;
  onPin?: () => void;
  pinDisabled?: boolean;
  onRelay?: () => void;
  onRelayRun?: (child: OrchestrationChild) => void;
  onRetryTask?: () => void;
  onOrchestration?: (taskId: string) => void;
  roleByAgent?: Map<string, string>;
}) {
  const [copied, setCopied] = useState(false);
  const [retryBusy, setRetryBusy] = useState(false);
  const isUser = m.sender_type === "user";

  async function copyText(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard unavailable; nothing else to surface for a copy action.
    }
  }

  const attachments = attachmentsOf(m);
  const targets = metaStrings(m, "mentioned_agent_ids");
  const unresolved = metaStrings(m, "mention_unresolved");
  const taskId = metaString(m, "task_id");
  const failedChildren = (orchestration?.children ?? []).filter((c) => c.status === "failed" || c.status === "cancelled").length;
  const showRetry = isUser && Boolean(taskId) && failedChildren > 0 && Boolean(onRetryTask);
  const intent = metaString(m, "intent");
  const statusLabel = MESSAGE_STATUS_LABEL[m.status];

  // Successful child results read as ordinary agent replies in the
  // conversation; queued/running/failed/waiting runs stay in the
  // Aktivitas tab and the orchestration modal.
  const replies = (orchestration?.children ?? [])
    .filter((c): c is OrchestrationChild & { result_summary: string } => c.status === "succeeded" && Boolean(c.result_summary))
    .map((c) => (
      <div key={c.run_id} className="mt-3 flex justify-start">
        <div className="max-w-[85%] sm:max-w-[75%]">
          <div className="flex items-center gap-2 px-1">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-border bg-brand-100 text-[13px] font-bold text-brand-800">
              {c.agent_name.slice(0, 1).toUpperCase()}
            </span>
            <span className="text-[13px] font-semibold text-text">{c.agent_name}</span>
            {roleByAgent?.get(c.agent_id) && (
              <span className="rounded-sm border border-border bg-surface px-2 py-0.5 text-[11px] font-medium text-text-muted">
                {roleByAgent.get(c.agent_id)}
              </span>
            )}
          </div>
          <div className="mt-1.5 rounded-lg border border-border bg-surface px-4 py-3 text-sm leading-relaxed text-text shadow-card">
            <p className="whitespace-pre-wrap break-words">{renderTextWithMentions(c.result_summary, mentionTokens, false)}</p>
          </div>
          {onRelayRun && (
            <div className="mt-1.5 flex items-center gap-1.5 px-1">
              <button
                type="button"
                onClick={() => onRelayRun(c)}
                className="flex min-h-[44px] cursor-pointer items-center rounded-full px-2.5 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px]"
              >
                Teruskan hasil
              </button>
            </div>
          )}
        </div>
      </div>
    ));

  return (
    <>
    <div className={`flex ${isUser ? "justify-end" : "justify-start"}`}>
      <div className="max-w-[85%] sm:max-w-[75%]">
        <div className={`flex items-center gap-2 px-1 ${isUser ? "flex-row-reverse" : ""}`}>
          {!isUser && (
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-border bg-brand-100 text-[13px] font-bold text-brand-800">
              {senderLabel.slice(0, 1).toUpperCase()}
            </span>
          )}
          <span className="text-[13px] font-semibold text-text">{senderLabel}</span>
          {roleLabel && !isUser && (
            <span className="rounded-sm border border-border bg-surface px-2 py-0.5 text-[11px] font-medium text-text-muted">
              {roleLabel}
            </span>
          )}
          <span className="text-[12px] tabular-nums text-text-muted md:text-[11px]">{clockTime(m.created_at)}</span>
          {intent && (
            <span className="rounded-sm bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
              Relay · {INTENT_LABEL[intent] ?? intent}
            </span>
          )}
          {autoLabel && (
            <span className="rounded-sm bg-brand-100 px-2 py-0.5 text-[11px] font-semibold text-brand-800">
              {autoLabel}
            </span>
          )}
        </div>

        <div
          className={`mt-1.5 rounded-lg px-4 py-3 text-sm leading-relaxed ${
            isUser
              ? "bg-brand-700 text-white shadow-[0_2px_8px_-2px_rgba(7,132,67,0.28)]"
              : "border border-border bg-surface text-text shadow-card"
          }`}
        >
          {parent && (
            <p className={`mb-2 line-clamp-2 rounded-md px-2.5 py-1.5 text-[12px] ${isUser ? "bg-white/15 text-white/90" : "bg-surface-muted text-text-muted"}`}>
              Membalas: {parent.content}
            </p>
          )}
          <p className="whitespace-pre-wrap break-words">{renderTextWithMentions(m.content, mentionTokens, isUser)}</p>
          {attachments.length > 0 && (
            <div className="mt-2.5 flex flex-wrap gap-2">
              {attachments.map((a) => (
                <AttachmentView key={a.id} roomId={m.room_id} att={a} />
              ))}
            </div>
          )}
        </div>

        <div className={`mt-1.5 flex flex-wrap items-center gap-1.5 px-1 ${isUser ? "flex-row-reverse" : ""}`}>
          {statusLabel && !(m.status === "sent" && !isUser) && (
            <span className={`rounded-sm px-2 py-0.5 text-[11px] font-semibold ${m.status === "failed" ? "bg-danger/10 text-danger" : "bg-surface-muted text-text-muted"}`}>
              {statusLabel}
            </span>
          )}
          {showRetry ? (
            <button
              type="button"
              aria-label="Ulangi pengiriman"
              title="Ulangi run yang gagal"
              disabled={retryBusy}
              onClick={() => {
                setRetryBusy(true);
                onRetryTask?.();
                window.setTimeout(() => setRetryBusy(false), 2500);
              }}
              className="inline-flex min-h-[44px] cursor-pointer items-center gap-1 rounded-sm bg-danger/10 px-2.5 text-[12px] font-semibold text-danger md:min-h-0 md:px-2 md:py-0.5 md:text-[11px] transition-colors hover:bg-danger/15 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <RotateCcw className="h-3 w-3" aria-hidden="true" /> {retryBusy ? "Mengulangi…" : "Ulangi"}
            </button>
          ) : isUser && targets.length > 0 && (
            <span className="rounded-sm bg-surface-muted px-2 py-0.5 text-[11px] font-semibold text-text-muted">
              Ke {targets.length} agent
            </span>
          )}
          {unresolved.length > 0 && (
            <span className="rounded-full bg-warning/10 px-2 py-0.5 text-[11px] font-semibold text-warning">
              Mention tak dikenal: {unresolved.map((t) => `@${t}`).join(", ")}
            </span>
          )}
          <button type="button" onClick={onReply} className="flex min-h-[44px] cursor-pointer items-center rounded-full px-2.5 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px]">
            Balas
          </button>
          <button type="button" onClick={() => void copyText(m.content)} className="inline-flex min-h-[44px] cursor-pointer items-center gap-1 rounded-full px-2.5 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px]">
            <Copy className="h-3 w-3" /> {copied ? "Tersalin" : "Salin"}
          </button>
          {onPin && (
            <button type="button" onClick={onPin} disabled={pinDisabled} className="inline-flex min-h-[44px] cursor-pointer items-center gap-1 rounded-full px-2.5 text-[12px] font-semibold text-brand-800 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px] hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-40">
              <Pin className="h-3 w-3" /> Sematkan ke brief
            </button>
          )}
          {onRelay && (
            <button type="button" onClick={onRelay} className="flex min-h-[44px] cursor-pointer items-center rounded-full px-2.5 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px]">
              Teruskan ke agent
            </button>
          )}
          {taskId && onOrchestration && (
            <button type="button" onClick={() => onOrchestration(taskId)} className="flex min-h-[44px] cursor-pointer items-center rounded-full px-2.5 text-[12px] font-semibold text-brand-800 hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2 md:py-0.5 md:text-[11px]">
              Orkestrasi
            </button>
          )}
        </div>

        {/* Run process state stays out of the stream (Aktivitas tab and the orchestration modal); successful results render below as replies. */}
      </div>
    </div>
    {replies}
    </>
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
  const [status, setStatus] = useState<"active" | "paused">("active");
  const [workflow, setWorkflow] = useState("parallel");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [archiving, setArchiving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName(room.name);
    setDescription(room.description ?? "");
    setStatus(room.status === "paused" ? "paused" : "active");
    setWorkflow(workflowModeOf(room) || "parallel");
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
        status,
        settings: { ...room.settings, workflow_mode: workflow },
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
            <label htmlFor="settings-workflow" className="mb-0.5 block text-[13px] font-semibold text-text">Mode Orkestrasi</label>
            <select
              id="settings-workflow"
              value={workflow}
              onChange={(e) => setWorkflow(e.target.value)}
              className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/30"
            >
              <option value="parallel">Paralel</option>
              <option value="sequential_review">Review berurutan</option>
              <option value="a2a_relay">A2A relay</option>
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

function humanErrorText(code: string): string {
  if (code === "provider_unavailable") return "Gateway Muse tidak tersedia (lease VM gagal). Coba ulangi beberapa saat lagi.";
  if (code === "gateway_error") return "Gateway Muse menolak dengan kesalahan permanen. Periksa kembali koneksi akun di Multi Account.";
  if (code === "unsupported_cvm") return "Akun memakai VM confidential yang belum didukung jalur eksekusi ini.";
  if (code === "noise_disabled") return "Transport chat gateway nonaktif di server ini.";
  if (code === "run_timeout") return "Run melewati batas waktu eksekusi.";
  return `Gagal: ${code}`;
}

function OrchestrationModal({ taskId, onClose, onChanged }: { taskId: string; onClose: () => void; onChanged?: () => void }) {
  const navigate = useNavigate();
  const [data, setData] = useState<Orchestration | null>(null);
  const [approvals, setApprovals] = useState<ApprovalRow[]>([]);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  const load = useCallback(() => {
    api
      .get<Orchestration>(`/tasks/${taskId}/orchestration`)
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat orkestrasi"));
    api
      .get<{ approvals: ApprovalRow[] }>("/approvals?status=pending&per_page=100")
      .then((r) => setApprovals(r.approvals))
      .catch(() => {});
  }, [taskId]);

  useEffect(() => {
    load();
  }, [load]);

  function approvalFor(c: OrchestrationChild): ApprovalRow | undefined {
    return (
      approvals.find((a) => a.resource_type === "run" && a.resource_id === c.run_id) ??
      approvals
        .filter((a) => a.requested_by_agent_id === c.agent_id)
        .sort((x, y) => y.created_at.localeCompare(x.created_at))[0]
    );
  }

  async function decide(appr: ApprovalRow, decision: "approved" | "rejected") {
    setBusyId(appr.id);
    setNote("");
    setError("");
    try {
      await api.patch(`/approvals/${appr.id}`, { decision });
      setNote(decision === "approved" ? "Approval disetujui. Run dilanjutkan." : "Approval ditolak. Run dibatalkan.");
      load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memutuskan approval");
    } finally {
      setBusyId(null);
    }
  }

  async function retry(c: OrchestrationChild) {
    setBusyId(c.run_id);
    setNote("");
    setError("");
    try {
      await api.post(`/runs/${c.run_id}/retry`, {});
      setNote("Run diulangi. Hasilnya akan muncul di percakapan bila berhasil.");
      load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal mengulangi run");
    } finally {
      setBusyId(null);
    }
  }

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
          {note && <p className="rounded-md bg-brand-50 px-3 py-2 text-[13px] text-brand-900">{note}</p>}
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
            {data.children.map((c) => {
              const appr = c.status === "waiting_approval" ? approvalFor(c) : undefined;
              const needsAuth = c.error_code === "needs_auth";
              return (
                <li key={c.run_id} className="rounded-lg border border-border px-3.5 py-2.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[13px] font-bold text-text">{c.agent_name}</span>
                    <span className="text-[11px] text-text-muted">run #{c.run_no}</span>
                    <span className="ml-auto"><StatusPill status={c.status} /></span>
                  </div>
                  {c.result_summary && <p className="mt-1 line-clamp-3 text-[12px] text-text-muted">{c.result_summary}</p>}
                  {needsAuth && (
                    <div className="mt-1.5 rounded-md bg-warning/10 px-3 py-2 text-[12px] text-warning">
                      <span className="font-semibold">Sesi akun agent ini perlu login ulang.</span> Koneksikan ulang cookie
                      akunnya di Multi Account, lalu ulangi run.
                      <span className="mt-1.5 flex flex-wrap gap-2">
                        <button
                          type="button"
                          onClick={() => { onClose(); navigate("/accounts"); }}
                          className="min-h-[44px] cursor-pointer rounded-md bg-surface px-3 py-1 text-[12px] font-semibold text-text md:min-h-0 md:px-2.5 transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                        >
                          Reconnect di Multi Account
                        </button>
                        <button
                          type="button"
                          disabled={busyId === c.run_id}
                          onClick={() => void retry(c)}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-md bg-surface px-2.5 py-1 text-[12px] font-semibold text-text transition-colors hover:bg-surface-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                        >
                          <RotateCcw className="h-3 w-3" aria-hidden="true" /> Ulangi
                        </button>
                      </span>
                    </div>
                  )}
                  {!needsAuth && c.error_code && (
                    <p className="mt-1 flex flex-wrap items-center gap-2 text-[12px] font-semibold text-danger">
                      <span>{humanErrorText(c.error_code)}</span>
                      {c.status === "failed" && (
                        <button
                          type="button"
                          disabled={busyId === c.run_id}
                          onClick={() => void retry(c)}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-sm bg-surface px-2 py-0.5 text-[11px] font-semibold text-brand-800 transition-colors hover:bg-brand-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                        >
                          <RotateCcw className="h-3 w-3" aria-hidden="true" /> Ulangi
                        </button>
                      )}
                    </p>
                  )}
                  {c.status === "waiting_approval" &&
                    (appr ? (
                      <div className="mt-1.5 rounded-md bg-warning/10 px-3 py-2 text-[12px] text-text">
                        <p className="font-semibold text-warning">Menunggu approval</p>
                        <p className="mt-0.5">{appr.action_summary}</p>
                        <p className="mt-0.5 text-[11px] text-text-muted">
                          Risiko: {appr.risk_level}
                          {appr.expires_at ? ` · kedaluwarsa ${dividerLabel(appr.expires_at)}` : ""}
                        </p>
                        <span className="mt-2 flex flex-wrap gap-2">
                          <button
                            type="button"
                            disabled={busyId === appr.id}
                            onClick={() => void decide(appr, "approved")}
                            className="cursor-pointer rounded-md bg-brand-700 px-3 py-1.5 text-[12px] font-semibold text-white transition-opacity hover:opacity-90 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            Setujui
                          </button>
                          <button
                            type="button"
                            disabled={busyId === appr.id}
                            onClick={() => void decide(appr, "rejected")}
                            className="cursor-pointer rounded-md border border-danger/40 px-3 py-1.5 text-[12px] font-semibold text-danger transition-colors hover:bg-danger/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-danger/40 disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            Tolak
                          </button>
                        </span>
                      </div>
                    ) : (
                      <p className="mt-1 text-[12px] text-text-muted">Menunggu approval…</p>
                    ))}
                </li>
              );
            })}
            {data.children.length === 0 && <p className="text-[13px] text-text-muted">Belum ada child run pada tugas ini.</p>}
          </ol>
        </div>
      )}
    </Modal>
  );
}

function TemplatesModal({
  open,
  templates,
  onClose,
  onSave,
}: {
  open: boolean;
  templates: PromptTemplate[];
  onClose: () => void;
  onSave: (list: PromptTemplate[]) => void;
}) {
  const [rows, setRows] = useState<PromptTemplate[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open) {
      setRows(templates.map((t) => ({ ...t })));
      setError("");
    }
  }, [open, templates]);

  function update(idx: number, patch: Partial<PromptTemplate>) {
    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, ...patch } : r)));
  }

  function submit(e: React.FormEvent) {
    e.preventDefault();
    const cleaned = rows.map((r) => ({
      shortcut: r.shortcut.trim().replace(/^\//, ""),
      title: r.title.trim(),
      content: r.content.trim(),
    }));
    if (cleaned.some((r) => !r.shortcut || !r.title || !r.content)) {
      setError("Shortcut, judul, dan isi wajib diisi pada setiap baris. Hapus baris kosong bila tidak dipakai.");
      return;
    }
    if (cleaned.some((r) => !/^[A-Za-z0-9_.-]+$/.test(r.shortcut))) {
      setError("Shortcut hanya boleh huruf, angka, titik, strip, dan underscore.");
      return;
    }
    if (new Set(cleaned.map((r) => r.shortcut.toLowerCase())).size !== cleaned.length) {
      setError("Shortcut ganda ditemukan.");
      return;
    }
    onSave(cleaned);
  }

  const inputCls =
    "h-10 w-full rounded-md border border-border bg-surface px-3 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20";

  return (
    <Modal open={open} title="Template Prompt" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <p className="text-[12px] text-text-muted">
          Template tersimpan di perangkat ini per workspace. Ketik <span className="font-bold text-text">/shortcut</span> di
          composer lalu pilih untuk menyisipkannya ke draf.
        </p>
        <div className="max-h-80 space-y-3 overflow-y-auto pr-1">
          {rows.map((r, i) => (
            <div key={i} className="space-y-2 rounded-lg border border-border p-3">
              <div className="flex gap-2">
                <input
                  aria-label={`Shortcut template ${i + 1}`}
                  value={r.shortcut}
                  onChange={(e) => update(i, { shortcut: e.target.value })}
                  placeholder="brief"
                  className={`${inputCls} max-w-32`}
                />
                <input
                  aria-label={`Judul template ${i + 1}`}
                  value={r.title}
                  onChange={(e) => update(i, { title: e.target.value })}
                  placeholder="Judul template"
                  className={`${inputCls} flex-1`}
                />
                <button
                  type="button"
                  aria-label={`Hapus template ${i + 1}`}
                  onClick={() => setRows((prev) => prev.filter((_, x) => x !== i))}
                  className="cursor-pointer px-1 text-text-muted hover:text-danger"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
              <textarea
                aria-label={`Isi template ${i + 1}`}
                value={r.content}
                onChange={(e) => update(i, { content: e.target.value })}
                rows={2}
                placeholder="Isi prompt template…"
                className="w-full rounded-md border border-border bg-surface px-3 py-2 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
              />
            </div>
          ))}
          {rows.length === 0 && <p className="text-[13px] text-text-muted">Belum ada template. Tambahkan template pertama.</p>}
        </div>
        <button
          type="button"
          onClick={() => setRows((prev) => [...prev, { shortcut: "", title: "", content: "" }])}
          className="cursor-pointer text-[13px] font-semibold text-brand-800 hover:underline"
        >
          Tambah Template
        </button>
        {error && <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button type="submit">Simpan Template</Button>
        </div>
      </form>
    </Modal>
  );
}

function ContextModal({
  room,
  onClose,
  onSave,
}: {
  room: Room;
  onClose: () => void;
  onSave: (brief: string, skills: RoomSharedSkill[]) => Promise<void>;
}) {
  const [briefText, setBriefText] = useState("");
  const [skills, setSkills] = useState<RoomSharedSkill[]>([]);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setBriefText(typeof room.settings?.brief === "string" ? room.settings.brief : "");
    setSkills(parseSharedSkillsSetting(room.settings).map((s) => ({ ...s })));
    setError("");
  }, [room]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    const hasHalfRow = skills.some(
      (s) => (s.name.trim() && !s.content.trim()) || (!s.name.trim() && s.content.trim()),
    );
    if (hasHalfRow) {
      setError("Setiap skill wajib memiliki nama dan isi sekaligus.");
      return;
    }
    const cleaned = skills
      .filter((s) => s.name.trim() && s.content.trim())
      .map((s) => ({ name: s.name.trim(), content: s.content.trim(), enabled: s.enabled }));
    setSaving(true);
    setError("");
    try {
      await onSave(briefText, cleaned);
    } catch {
      setError("Gagal menyimpan konteks bersama.");
    } finally {
      setSaving(false);
    }
  }

  function updateSkill(idx: number, patch: Partial<RoomSharedSkill>) {
    setSkills((prev) => prev.map((s, i) => (i === idx ? { ...s, ...patch } : s)));
  }

  const inputCls =
    "h-10 w-full rounded-md border border-border bg-surface px-3 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20";

  return (
    <Modal open title="Konteks & Skill Bersama" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <div>
          <label htmlFor="ctx-brief" className="mb-0.5 block text-[13px] font-semibold text-text">
            Brief / Konteks Bersama
          </label>
          <textarea
            id="ctx-brief"
            value={briefText}
            onChange={(e) => setBriefText(e.target.value)}
            rows={4}
            placeholder="Konteks yang dibaca semua agent di room ini pada setiap dispatch…"
            className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
          />
          <p className="mt-1 text-[12px] text-text-muted">
            Brief dibekukan ke setiap tugas room saat dispatch (maks 8.000 karakter terbaca) dan tercatat di snapshot run.
          </p>
        </div>
        <div>
          <p className="mb-2 text-[13px] font-semibold text-text">Skill Bersama Room</p>
          <div className="max-h-72 space-y-3 overflow-y-auto pr-1">
            {skills.map((s, i) => (
              <div key={i} className="space-y-2 rounded-lg border border-border p-3">
                <div className="flex items-center gap-2">
                  <input
                    aria-label={`Nama skill bersama ${i + 1}`}
                    value={s.name}
                    onChange={(e) => updateSkill(i, { name: e.target.value })}
                    placeholder="Nama skill"
                    className={`${inputCls} flex-1`}
                  />
                  <Checkbox id={`skill-on-${i}`} checked={s.enabled} onChange={(v) => updateSkill(i, { enabled: v })}>
                    Aktif
                  </Checkbox>
                  <button
                    type="button"
                    aria-label={`Hapus skill bersama ${i + 1}`}
                    onClick={() => setSkills((prev) => prev.filter((_, x) => x !== i))}
                    className="cursor-pointer px-1 text-text-muted hover:text-danger"
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
                <textarea
                  aria-label={`Isi skill bersama ${i + 1}`}
                  value={s.content}
                  onChange={(e) => updateSkill(i, { content: e.target.value })}
                  rows={3}
                  placeholder="Isi instruksi skill yang dibaca semua agent…"
                  className="w-full rounded-md border border-border bg-surface px-3 py-2 text-sm text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                />
              </div>
            ))}
            {skills.length === 0 && (
              <p className="text-[13px] text-text-muted">Belum ada skill bersama. Tambahkan skill pertama.</p>
            )}
          </div>
          <button
            type="button"
            onClick={() => setSkills((prev) => [...prev, { name: "", content: "", enabled: true }])}
            className="mt-2 cursor-pointer text-[13px] font-semibold text-brand-800 hover:underline"
          >
            Tambah Skill
          </button>
        </div>
        {error && <p className="rounded-lg bg-danger/5 px-3 py-2 text-[13px] text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>Batal</Button>
          <Button type="submit" loading={saving}>Simpan Konteks</Button>
        </div>
      </form>
    </Modal>
  );
}
