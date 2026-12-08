import { useCallback, useEffect, useState } from "react";
import { HeartPulse, Plus, ShieldOff, Users } from "lucide-react";
import { api, type Account } from "../lib/api";
import { useSession } from "../lib/session";
import { PageHeader } from "../components/AppShell";
import { Button, Card, Input, Modal, StatusPill } from "../components/ui";

export function Accounts() {
  const { workspace } = useSession();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const [label, setLabel] = useState("");
  const [credential, setCredential] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(() => {
    if (!workspace) return;
    api
      .get<{ accounts: Account[] }>("/accounts")
      .then((r) => setAccounts(r.accounts))
      .catch((e) => setError(e instanceof Error ? e.message : "Gagal memuat"));
  }, [workspace]);

  useEffect(load, [load]);

  async function connect(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy("connect");
    try {
      await api.post("/accounts/connect", {
        provider_key: "mock",
        label,
        credential,
      });
      setOpen(false);
      setLabel("");
      setCredential("");
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menghubungkan akun");
    } finally {
      setBusy("");
    }
  }

  async function health(id: string) {
    setError("");
    setBusy(id);
    try {
      await api.post(`/accounts/${id}/health-check`);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Health check gagal");
    } finally {
      setBusy("");
    }
  }

  async function disable(id: string) {
    setError("");
    setBusy(id);
    try {
      await api.post(`/accounts/${id}/disable`);
      load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menonaktifkan");
    } finally {
      setBusy("");
    }
  }

  return (
    <div>
      <PageHeader
        crumbs={["AI AGENT PLATFORM", (workspace?.name ?? "").toUpperCase(), "MULTI ACCOUNT"]}
        title="Multi-Account Muse"
        description="Hubungkan akun provider yang Anda miliki. Kredensial disimpan terenkripsi dan tidak pernah ditampilkan kembali."
        actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Hubungkan Akun</Button>}
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}

      {accounts.length === 0 ? (
        <Card className="py-12 text-center text-sm text-text-muted">
          Belum ada akun terhubung. Hubungkan akun pertama Anda (mock provider untuk M1).
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {accounts.map((a) => (
            <Card key={a.id} className="flex flex-col p-4">
              <div className="flex items-start justify-between gap-2">
                <span className="flex h-10 w-10 items-center justify-center rounded-full bg-info/10 text-info">
                  <Users className="h-4 w-4" />
                </span>
                <StatusPill status={a.connection_status} />
              </div>
              <h3 className="mt-3 text-[15px] font-bold text-text">{a.label}</h3>
              <p className="text-[12px] text-text-muted">
                {a.provider_key} · {a.display_identity ?? "—"}
              </p>
              <p className="mt-2 text-[12px] text-text-muted">
                Kuota:{" "}
                <span className="font-semibold text-text">
                  {a.quota?.percent_used != null ? `${a.quota.percent_used}% terpakai` : "—"}
                </span>
              </p>
              {a.health_checked_at && (
                <p className="text-[11px] text-text-muted">Health check: {a.health_checked_at}</p>
              )}
              <div className="mt-auto grid grid-cols-2 gap-2 pt-4">
                <Button
                  variant="secondary"
                  className="h-9 text-[12px]"
                  loading={busy === a.id}
                  onClick={() => health(a.id)}
                >
                  <HeartPulse className="h-3.5 w-3.5" /> Health
                </Button>
                <Button
                  variant="secondary"
                  className="h-9 text-[12px]"
                  loading={busy === a.id}
                  onClick={() => disable(a.id)}
                >
                  <ShieldOff className="h-3.5 w-3.5" /> Disable
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}

      <Modal open={open} title="Hubungkan Akun" onClose={() => setOpen(false)}>
        <form onSubmit={connect} className="space-y-4">
          <Input id="acc-label" label="Label" value={label} onChange={setLabel} placeholder="Akun Utama" required />
          <div>
            <label htmlFor="acc-cred" className="mb-0.5 block text-[13px] font-semibold text-text">
              Kredensial (cookie / token)
            </label>
            <textarea
              id="acc-cred"
              value={credential}
              onChange={(e) => setCredential(e.target.value)}
              rows={3}
              required
              placeholder="Tempel credential provider (write-only, tidak ditampilkan lagi)"
              className="w-full rounded-md border border-border bg-surface px-3.5 py-2.5 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20"
            />
            <p className="mt-1 text-[11px] text-text-muted">
              M1 memakai mock provider. Integrasi Muse asli (M5) akan memakai jalur resmi.
            </p>
          </div>
          <Button type="submit" loading={busy === "connect"} className="w-full">
            Hubungkan
          </Button>
        </form>
      </Modal>
    </div>
  );
}