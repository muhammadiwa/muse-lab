import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Bot, Send, Square } from "lucide-react";
import { api, type Agent, type AgentTaskEntry, type RunRow } from "../lib/api";
import { streamRun, type RunStreamHandle } from "../lib/ws";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, StatusPill } from "../components/ui";

interface ChatMessage {
  id: string;
  role: "user" | "agent";
  text: string;
  status?: string;
}

const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);

export function Conversations() {
  const { workspace } = useSession();
  const [params] = useSearchParams();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [agentId, setAgentId] = useState(params.get("agent_id") ?? "");
  const [history, setHistory] = useState<AgentTaskEntry[]>([]);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [prompt, setPrompt] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [activeRunId, setActiveRunId] = useState<string | null>(null);

  const streamRef = useRef<RunStreamHandle | null>(null);
  const pollRef = useRef<number | null>(null);
  const seqRef = useRef(0);

  const selectedAgent = agents.find((a) => a.id === agentId) ?? null;
  const canSend = Boolean(selectedAgent?.active_version_id) && prompt.trim() !== "" && !busy;

  const stopStream = useCallback(() => {
    streamRef.current?.close();
    streamRef.current = null;
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  }, []);

  useEffect(() => stopStream, [stopStream]);

  const loadHistory = useCallback((id: string) => {
    if (!id) { setHistory([]); return; }
    api.get<{ tasks: AgentTaskEntry[] }>(`/agents/${id}/tasks?page=1&per_page=30`)
      .then((r) => setHistory(r.tasks))
      .catch(() => setHistory([]));
  }, []);

  useEffect(() => {
    if (!workspace) return;
    api.get<{ agents: Agent[] }>("/agents?per_page=100")
      .then((r) => {
        setAgents(r.agents);
        if (!agentId) {
          const first = r.agents.find((a) => a.active_version_id) ?? r.agents[0];
          if (first) setAgentId(first.id);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat agent"));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspace]);

  useEffect(() => {
    stopStream();
    setActiveRunId(null);
    setMessages([]);
    seqRef.current = 0;
    loadHistory(agentId);
  }, [agentId, loadHistory, stopStream]);

  const appendToAgentMessage = useCallback((msgId: string, delta: string) => {
    setMessages((prev) => prev.map((m) => (m.id === msgId ? { ...m, text: m.text + delta } : m)));
  }, []);

  const finalizeAgentMessage = useCallback((msgId: string, status: string, fallbackText?: string) => {
    setMessages((prev) => prev.map((m) => {
      if (m.id !== msgId) return m;
      const text = m.text.trim() !== "" ? m.text : (fallbackText ?? m.text);
      return { ...m, text, status };
    }));
    setBusy(false);
    setActiveRunId(null);
    if (agentId) loadHistory(agentId);
  }, [agentId, loadHistory]);

  const pollRun = useCallback((runId: string, msgId: string) => {
    stopStream();
    pollRef.current = window.setInterval(async () => {
      try {
        const detail = await api.get<{ run: RunRow; events: { sequence_no: number; payload: { text?: string } }[] }>(`/runs/${runId}`);
        const text = detail.events
          .filter((e) => typeof e.payload?.text === "string")
          .map((e) => e.payload.text as string)
          .join("");
        seqRef.current = detail.events.reduce((mx, e) => Math.max(mx, e.sequence_no), seqRef.current);
        setMessages((prev) => prev.map((m) => (m.id === msgId ? { ...m, text } : m)));
        if (TERMINAL.has(detail.run.status)) {
          if (pollRef.current !== null) window.clearInterval(pollRef.current);
          pollRef.current = null;
          finalizeAgentMessage(msgId, detail.run.status, detail.run.result_summary);
        }
      } catch { /* keep polling until terminal or unmount */ }
    }, 1000);
  }, [finalizeAgentMessage, stopStream]);

  const attachStream = useCallback(async (runId: string, msgId: string, after: number) => {
    seqRef.current = after;
    streamRef.current = await streamRun(runId, {
      after,
      onFrame: (frame) => {
        if (frame.type === "run.output.delta" && typeof frame.data?.text === "string") {
          appendToAgentMessage(msgId, frame.data.text);
        }
      },
      onTerminal: async (status) => {
        streamRef.current = null;
        let fallback: string | undefined;
        if (status === "succeeded") {
          try {
            const detail = await api.get<{ run: RunRow }>(`/runs/${runId}`);
            fallback = detail.run.result_summary;
          } catch { /* text already streamed */ }
        }
        finalizeAgentMessage(msgId, status, fallback);
      },
      onStalled: () => pollRun(runId, msgId),
    });
  }, [appendToAgentMessage, finalizeAgentMessage, pollRun]);

  async function send() {
    if (!canSend || !selectedAgent) return;
    setError("");
    const text = prompt.trim();
    setPrompt("");
    setBusy(true);
    const userMsg: ChatMessage = { id: `u-${Date.now()}`, role: "user", text };
    const agentMsg: ChatMessage = { id: `a-${Date.now()}`, role: "agent", text: "", status: "queued" };
    setMessages((prev) => [...prev, userMsg, agentMsg]);
    try {
      const res = await api.post<{ run: RunRow }>("/tasks", {
        agent_id: selectedAgent.id,
        input: { prompt: text },
        idempotency_key: crypto.randomUUID(),
      });
      setActiveRunId(res.run.id);
      setMessages((prev) => prev.map((m) => (m.id === agentMsg.id ? { ...m, status: "streaming" } : m)));
      void attachStream(res.run.id, agentMsg.id, 0);
    } catch (err) {
      setBusy(false);
      setMessages((prev) => prev.map((m) => (m.id === agentMsg.id ? { ...m, status: "failed", text: m.text || "Gagal mengirim tugas." } : m)));
      setError(err instanceof Error ? err.message : "Gagal mengirim tugas");
    }
  }

  async function openHistory(task: AgentTaskEntry) {
    setError("");
    stopStream();
    try {
      const runsRes = await api.get<{ runs: RunRow[] }>(`/tasks/${task.id}/runs?per_page=100`);
      const mine = runsRes.runs.filter((r) => r.agent_id === agentId);
      const run = [...mine].sort((a, b) => b.run_no - a.run_no)[0] ?? runsRes.runs[0];
      if (!run) { setError("Tugas ini belum memiliki run."); return; }
      const detail = await api.get<{ run: RunRow; events: { sequence_no: number; payload: { text?: string } }[] }>(`/runs/${run.id}`);
      const text = detail.events
        .filter((e) => typeof e.payload?.text === "string")
        .map((e) => e.payload.text as string)
        .join("");
      const after = detail.events.reduce((mx, e) => Math.max(mx, e.sequence_no), 0);
      const agentMsg: ChatMessage = {
        id: `a-${run.id}`,
        role: "agent",
        text: text || detail.run.result_summary || "",
        status: detail.run.status,
      };
      setMessages([agentMsg]);
      if (!TERMINAL.has(detail.run.status)) {
        setBusy(true);
        setActiveRunId(run.id);
        void attachStream(run.id, agentMsg.id, after);
      } else {
        setBusy(false);
        setActiveRunId(null);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuka riwayat");
    }
  }

  async function cancelActive() {
    if (!activeRunId) return;
    try {
      await api.post(`/runs/${activeRunId}/cancel`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membatalkan run");
    }
  }

  return (
    <div>
      <PageHeader
        title="Conversations"
        description="Chat dan eksekusi agent dengan streaming langsung; koneksi terputus dilanjutkan dari sequence terakhir."
      />
      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      <div className="mb-4 max-w-md">
        <label htmlFor="conv-agent" className="mb-0.5 block text-[13px] font-semibold text-text">Agent</label>
        <select id="conv-agent" value={agentId} onChange={(e) => setAgentId(e.target.value)} className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20">
          <option value="">— pilih agent —</option>
          {agents.map((a) => (
            <option key={a.id} value={a.id} disabled={!a.active_version_id}>
              {a.display_name}{a.active_version_id ? "" : " (belum ada versi aktif)"}
            </option>
          ))}
        </select>
        {agents.length > 0 && !agents.some((a) => a.active_version_id) && (
          <p className="mt-1.5 text-[12px] text-text-muted">Belum ada agent dengan versi aktif. Publish versi agent terlebih dahulu agar dapat di-chat.</p>
        )}
      </div>

      <div className="grid gap-4 lg:grid-cols-[300px_1fr]">
        <Card className="max-h-[560px] space-y-1 overflow-y-auto p-3">
          <p className="px-2 pb-1 text-[11px] font-bold uppercase tracking-wider text-text-muted">Riwayat tugas</p>
          {history.length === 0 ? (
            <p className="px-2 py-4 text-[13px] text-text-muted">Belum ada tugas untuk agent ini.</p>
          ) : history.map((t) => (
            <button key={t.id} type="button" onClick={() => void openHistory(t)}
              className="w-full cursor-pointer rounded-lg px-2.5 py-2 text-left hover:bg-surface-muted">
              <span className="block truncate text-[13px] font-semibold text-text">{t.title}</span>
              <span className="mt-1 flex items-center gap-2">
                {t.latest_run_status && <StatusPill status={t.latest_run_status} />}
                <span className="text-[11px] text-text-muted">{new Date(t.created_at).toLocaleDateString("id-ID")}</span>
              </span>
            </button>
          ))}
        </Card>

        <Card className="flex flex-col p-0">
          <div className="h-[420px] space-y-3 overflow-y-auto px-5 py-4">
            {messages.length === 0 ? (
              <div className="flex h-full flex-col items-center justify-center text-center">
                <Bot className="h-8 w-8 text-text-muted" />
                <p className="mt-3 max-w-sm text-sm text-text-muted">
                  {selectedAgent?.active_version_id
                    ? "Kirim pesan untuk menjalankan agent. Jawaban mengalir lewat streaming."
                    : "Pilih agent dengan versi aktif untuk mulai chat."}
                </p>
              </div>
            ) : messages.map((m) => (
              <div key={m.id} className={`flex ${m.role === "user" ? "justify-end" : "justify-start"}`}>
                <div className={`max-w-[75%] rounded-2xl px-4 py-3 text-sm ${m.role === "user" ? "bg-brand-700 text-white" : "bg-surface-muted text-text"}`}>
                  <p className="whitespace-pre-wrap">{m.text || (m.status === "streaming" ? "…" : "")}</p>
                  {m.role === "agent" && m.status && (
                    <p className="mt-1.5 text-[11px] text-text-muted">
                      {m.status === "streaming" ? "streaming…" : m.status.replace(/_/g, " ")}
                    </p>
                  )}
                </div>
              </div>
            ))}
          </div>
          <div className="flex gap-2 border-t border-border px-4 py-3">
            <textarea
              aria-label="Pesan untuk agent"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); void send(); } }}
              rows={2}
              placeholder={selectedAgent?.active_version_id ? "Tulis tugas untuk agent…" : "Pilih agent dengan versi aktif dahulu"}
              disabled={!selectedAgent?.active_version_id}
              className="flex-1 resize-none rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text placeholder:text-text-muted/70 focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:cursor-not-allowed disabled:opacity-60"
            />
            {busy && activeRunId ? (
              <Button variant="secondary" onClick={() => void cancelActive()}><Square className="h-4 w-4" /> Batalkan</Button>
            ) : null}
            <Button onClick={() => void send()} disabled={!canSend} loading={busy && !activeRunId}><Send className="h-4 w-4" /> Kirim</Button>
          </div>
        </Card>
      </div>
    </div>
  );
}
