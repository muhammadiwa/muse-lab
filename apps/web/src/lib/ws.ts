import { API_BASE_URL, api } from "./api";

// Run streaming over the single-use WS ticket flow (S402/S803).
// Disconnects reconnect with a fresh ticket and resume after the last
// sequence the client saw, so no delta is duplicated or lost.

export interface RunStreamFrame {
  type: string;
  sequence: number;
  data?: {
    text?: string;
    kind?: string;
    status?: string;
    code?: string;
    usage?: Record<string, unknown>;
    [key: string]: unknown;
  };
}

const TERMINAL_TYPES = new Set(["run.completed", "run.failed", "run.cancelled"]);

export interface RunStreamHandle {
  close: () => void;
}

export async function streamRun(
  runId: string,
  opts: {
    after?: number;
    onFrame: (frame: RunStreamFrame) => void;
    onTerminal: (status: string) => void;
    onStalled?: () => void;
    maxReconnects?: number;
  },
): Promise<RunStreamHandle> {
  let closed = false;
  let socket: WebSocket | null = null;
  let lastSeq = opts.after ?? 0;
  let reconnects = 0;
  const maxReconnects = opts.maxReconnects ?? 10;

  function wsBase(): string {
    if (API_BASE_URL.startsWith("http")) return API_BASE_URL.replace(/^http/, "ws");
    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    return `${proto}//${window.location.host}${API_BASE_URL}`;
  }

  async function connect(): Promise<void> {
    if (closed) return;
    let ticket: string;
    try {
      const res = await api.post<{ ticket: string }>("/ws/ticket");
      ticket = res.ticket;
    } catch {
      scheduleReconnect();
      return;
    }
    if (closed) return;
    const url = `${wsBase()}/ws?run_id=${encodeURIComponent(runId)}&ticket=${encodeURIComponent(ticket)}&after=${lastSeq}`;
    socket = new WebSocket(url);
    socket.onmessage = (ev) => {
      let frame: RunStreamFrame;
      try {
        frame = JSON.parse(String(ev.data)) as RunStreamFrame;
      } catch {
        return;
      }
      if (typeof frame.sequence === "number" && frame.sequence > lastSeq) {
        lastSeq = frame.sequence;
      }
      opts.onFrame(frame);
      if (TERMINAL_TYPES.has(frame.type)) {
        const status = frame.data?.status ?? frame.type.replace("run.", "").replace("completed", "succeeded");
        closed = true;
        try { socket?.close(); } catch { /* already closing */ }
        opts.onTerminal(status);
      }
    };
    socket.onclose = () => {
      socket = null;
      if (!closed) scheduleReconnect();
    };
    socket.onerror = () => {
      try { socket?.close(); } catch { /* socket will close next */ }
    };
  }

  function scheduleReconnect(): void {
    if (closed) return;
    reconnects += 1;
    if (reconnects > maxReconnects) {
      closed = true;
      opts.onStalled?.();
      return;
    }
    window.setTimeout(() => { void connect(); }, 500);
  }

  void connect();

  return {
    close: () => {
      closed = true;
      try { socket?.close(); } catch { /* ignore */ }
      socket = null;
    },
  };
}
