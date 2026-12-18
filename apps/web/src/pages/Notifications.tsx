import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Bell, BellRing, CheckCheck, Trash2 } from "lucide-react";
import { api, type AppNotification, type PaginationMeta, type PushStatus } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Pagination } from "../components/ui";

const PAGE_SIZE = 15;

const TYPE_LABEL: Record<string, string> = {
  approval_pending: "Persetujuan",
  run_succeeded: "Run selesai",
  run_failed: "Run gagal",
  run_cancelled: "Run dibatalkan",
  workflow_succeeded: "Workflow selesai",
  workflow_failed: "Workflow gagal",
  workflow_cancelled: "Workflow dibatalkan",
  account_attention: "Akun",
  backup_completed: "Backup",
  backup_imported: "Restore",
};

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit",
  });
}

function urlBase64ToUint8Array(base64: string): Uint8Array {
  const padding = "=".repeat((4 - (base64.length % 4)) % 4);
  const raw = atob((base64 + padding).replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

export function Notifications() {
  const { workspace } = useSession();
  const [rows, setRows] = useState<AppNotification[]>([]);
  const [meta, setMeta] = useState<PaginationMeta | null>(null);
  const [unread, setUnread] = useState(0);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [push, setPush] = useState<PushStatus | null>(null);
  const [pushBusy, setPushBusy] = useState(false);

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      const [list, pushStatus] = await Promise.all([
        api.get<{ notifications: AppNotification[]; unread_count: number; pagination: PaginationMeta }>(
          `/notifications?page=${page}&per_page=${PAGE_SIZE}${unreadOnly ? "&unread=1" : ""}`),
        api.get<PushStatus>("/notifications/push").catch(() => null),
      ]);
      setRows(list.notifications);
      setMeta(list.pagination);
      setUnread(list.unread_count);
      setPush(pushStatus);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat notifikasi");
    } finally {
      setLoading(false);
    }
  }, [workspace, page, unreadOnly]);

  useEffect(() => { void load(); }, [load]);
  useEffect(() => { setPage(1); }, [unreadOnly]);

  async function markRead(n: AppNotification) {
    if (n.read_at) return;
    try {
      const res = await api.patch<{ unread_count: number }>(`/notifications/${n.id}/read`, {});
      setUnread(res.unread_count);
      setRows((prev) => prev.map((x) => x.id === n.id ? { ...x, read_at: new Date().toISOString() } : x));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menandai dibaca");
    }
  }

  async function markAll() {
    try {
      await api.post("/notifications/read-all", {});
      setNotice("Semua notifikasi ditandai dibaca.");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menandai semua dibaca");
    }
  }

  async function purge() {
    try {
      const res = await api.post<{ deleted: number }>("/notifications/retention/purge", { days: 90 });
      setNotice(`Retensi: ${res.deleted} notifikasi terbaca lebih dari 90 hari dihapus.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menjalankan retensi");
    }
  }

  async function enablePush() {
    if (!push?.vapid_public_key) return;
    setPushBusy(true);
    setError("");
    try {
      if (!("serviceWorker" in navigator) || !("PushManager" in window)) {
        throw new Error("Browser ini tidak mendukung Web Push.");
      }
      const permission = await Notification.requestPermission();
      if (permission !== "granted") throw new Error("Izin notifikasi browser ditolak.");
      const reg = await navigator.serviceWorker.register("/sw.js");
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(push.vapid_public_key) as BufferSource,
      });
      await api.post("/notifications/push-subscriptions", sub.toJSON());
      setNotice("Subscription browser ini tersimpan. Pengiriman push belum aktif di server.");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengaktifkan Web Push");
    } finally {
      setPushBusy(false);
    }
  }

  return (
    <div>
      <HeroBand
        title="Notifikasi"
        description="Event nyata workspace: persetujuan menunggu, run dan workflow selesai/gagal, serta sesi akun yang perlu perhatian."
        actions={
          <div className="grid w-full grid-cols-1 gap-2 sm:flex sm:w-auto sm:items-center">
            {unread > 0 && (
              <Button variant="secondary" onClick={() => void markAll()}>
                <CheckCheck className="h-4 w-4" /> Tandai Semua Dibaca ({unread})
              </Button>
            )}
            <Button variant="secondary" onClick={() => void purge()}>
              <Trash2 className="h-4 w-4" /> Retensi 90 Hari
            </Button>
          </div>
        }
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-text">{notice}</Card>}

      <Card className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 basis-64 items-start gap-3">
          <BellRing className="mt-0.5 h-5 w-5 shrink-0 text-brand-700" />
          <div className="min-w-0">
            <p className="text-sm font-semibold text-text">Web Push</p>
            <p className="text-[13px] text-text-muted">
              {push?.sending_active
                ? `Pengiriman push aktif · ${push.subscription_count} subscription tersimpan.`
                : push?.vapid_configured
                  ? `Kunci VAPID terkonfigurasi dan subscription dapat disimpan (${push.subscription_count} tersimpan), tetapi pengiriman push belum aktif: pengirim push belum diimplementasikan di server. Notifikasi in-app tetap berjalan.`
                  : "Pengiriman push belum aktif: pengirim push belum diimplementasikan dan kunci VAPID (VAPID_PUBLIC_KEY/VAPID_PRIVATE_KEY) belum dikonfigurasi. Subscription tetap dapat disimpan bila kunci tersedia. Notifikasi in-app tetap berjalan."}
            </p>
          </div>
        </div>
        <Button variant="secondary" disabled={!push?.vapid_public_key} loading={pushBusy} onClick={() => void enablePush()}>
          Aktifkan di Browser Ini
        </Button>
      </Card>

      <div className="mb-3 flex gap-2">
        {[{ key: false, label: "Semua" }, { key: true, label: `Belum Dibaca (${unread})` }].map((f) => (
          <button key={String(f.key)} type="button" onClick={() => setUnreadOnly(f.key)}
            className={`flex min-h-[44px] cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-3 md:py-1.5 ${unreadOnly === f.key ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
            {f.label}
          </button>
        ))}
      </div>

      {loading ? (
        <Card className="py-12 text-center text-sm text-text-muted">Memuat notifikasi…</Card>
      ) : rows.length === 0 ? (
        <Card className="py-12 text-center text-sm text-text-muted">
          <Bell className="mx-auto mb-2 h-6 w-6 text-text-muted" />
          {unreadOnly ? "Tidak ada notifikasi yang belum dibaca." : "Belum ada notifikasi. Event run, workflow, persetujuan, dan akun akan muncul di sini."}
        </Card>
      ) : (
        <Card className="p-0">
          <ul className="divide-y divide-border">
            {rows.map((n) => (
              <li key={n.id} className={`flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-start sm:gap-3 ${n.read_at ? "" : "bg-brand-50/60"}`}>
                <div className="flex min-w-0 flex-1 items-start gap-3">
                <span className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${n.read_at ? "bg-border" : "bg-brand-700"}`} />
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-semibold text-text">
                    {n.title}
                    <span className="ml-2 rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-semibold text-text-muted">
                      {TYPE_LABEL[n.type] ?? n.type}
                    </span>
                  </p>
                  {n.body && <p className="mt-0.5 break-words text-[13px] text-text-muted">{n.body}</p>}
                  <p className="mt-0.5 text-[12px] text-text-muted">{fmtDate(n.created_at)}{n.read_at ? " · dibaca" : ""}</p>
                </div>
                </div>
                <div className="flex shrink-0 gap-2 pl-5 sm:pl-0">
                  {n.link && (
                    <Link to={n.link} onClick={() => void markRead(n)}
                      className="flex min-h-[44px] items-center rounded-lg border border-border px-3.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2.5 md:py-1.5">
                      Buka
                    </Link>
                  )}
                  {!n.read_at && (
                    <button type="button" onClick={() => void markRead(n)}
                      className="flex min-h-[44px] cursor-pointer items-center rounded-lg border border-border px-3.5 text-[12px] font-semibold text-text-muted hover:bg-surface-muted hover:text-text focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:px-2.5 md:py-1.5">
                      Tandai Dibaca
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        </Card>
      )}

      {meta && meta.total_items > 0 && (
        <div className="mt-5">
          <Pagination page={page} pageCount={Math.max(1, meta.total_pages)} total={meta.total_items}
            noun="notifikasi" pageSize={PAGE_SIZE} onPage={setPage} />
        </div>
      )}
    </div>
  );
}
