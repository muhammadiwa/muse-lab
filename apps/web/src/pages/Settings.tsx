import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Bell, Lock, Save, ShieldAlert } from "lucide-react";
import {
  api, type Account, type GatewayOverview, type McpServer, type WorkspaceSettings,
} from "../lib/api";
import { clearTokens, setAccessToken } from "../lib/auth";
import { useSession } from "../lib/session";
import { Button, Card, Checkbox, HeroBand, Input, Modal, StatusPill } from "../components/ui";

// Pengaturan & Integrasi (Stitch 10, adapted): every control persists to
// the backend and is enforced — timezone reschedules workflow triggers,
// strategy drives account selection, destructive approval gates the MCP
// gateway, quota alert creates notifications, retention drives the
// purge. Token masking is locked system behaviour, not a fake toggle.
// Locale is a stored preference (UI stays Indonesian today).

type Tab = "umum" | "akun" | "gateway" | "mcp" | "keamanan";
const TABS: { key: Tab; label: string }[] = [
  { key: "umum", label: "Umum" },
  { key: "akun", label: "Akun Muse" },
  { key: "gateway", label: "Gateway" },
  { key: "mcp", label: "MCP" },
  { key: "keamanan", label: "Keamanan" },
];

const TIMEZONES = [
  "Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura", "Asia/Singapore",
  "Asia/Tokyo", "Europe/London", "America/New_York", "UTC",
];

interface Form {
  workspaceName: string;
  timezone: string;
  locale: string;
  strategy: string;
  destructiveApproval: boolean;
  quotaAlertEnabled: boolean;
  quotaAlertThreshold: string;
  retentionDays: string;
  healthLightSeconds: string;
  healthFullSeconds: string;
  failoverMaxAccounts: string;
}

export function Settings() {
  const { workspace, refresh } = useSession();
  const navigate = useNavigate();
  const [tab, setTab] = useState<Tab>("umum");
  const [data, setData] = useState<WorkspaceSettings | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [servers, setServers] = useState<McpServer[]>([]);
  const [gateway, setGateway] = useState<GatewayOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [displayName, setDisplayName] = useState("");
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [revokeOpen, setRevokeOpen] = useState(false);
  const [mfa, setMfa] = useState<{ enabled: boolean; pending: boolean; recovery_codes_left: number } | null>(null);
  const [mfaPassword, setMfaPassword] = useState("");
  const [mfaSecret, setMfaSecret] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [revoking, setRevoking] = useState(false);
  // Form yang sudah diubah user tidak boleh ditimpa load() yang lambat
  // (mount/refresh sesi) — race ini membuat pilihan timezone hilang.
  const formDirty = useRef(false);
  const updateForm = (patch: Partial<NonNullable<typeof form>>) => {
    formDirty.current = true;
    setForm((f) => (f ? { ...f, ...patch } : f));
  };

  const load = useCallback(async () => {
    if (!workspace) return;
    setLoading(true);
    try {
      const [settings, accRes, srvRes, gw] = await Promise.all([
        api.get<WorkspaceSettings>("/settings"),
        api.get<{ accounts: Account[] }>("/accounts?per_page=100").catch(() => ({ accounts: [] })),
        api.get<{ servers: McpServer[] }>("/mcp/servers?per_page=100").catch(() => ({ servers: [] })),
        api.get<GatewayOverview>("/gateway/overview").catch(() => null),
      ]);
      setData(settings);
      if (!formDirty.current) setForm({
        workspaceName: settings.workspace_name,
        timezone: settings.timezone,
        locale: settings.locale,
        strategy: settings.multi_account_strategy,
        destructiveApproval: settings.mcp_destructive_approval,
        quotaAlertEnabled: settings.quota_alert_enabled,
        quotaAlertThreshold: String(settings.quota_alert_threshold),
        retentionDays: String(settings.notification_retention_days),
        healthLightSeconds: String(settings.health_check_light_seconds ?? 300),
        healthFullSeconds: String(settings.health_check_full_seconds ?? 3600),
        failoverMaxAccounts: String(settings.failover_max_accounts ?? 2),
      });
      setDisplayName(settings.profile?.display_name ?? "");
      api.get<{ enabled: boolean; pending: boolean; recovery_codes_left: number }>("/me/mfa")
        .then(setMfa).catch(() => setMfa(null));
      setAccounts(accRes.accounts);
      setServers(srvRes.servers);
      setGateway(gw);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Gagal memuat pengaturan");
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  useEffect(() => { void load(); }, [load]);

  async function save(e?: FormEvent) {
    e?.preventDefault();
    if (!form) return;
    setSaving(true);
    setError("");
    try {
      await api.patch("/settings", {
        workspace_name: form.workspaceName,
        timezone: form.timezone,
        locale: form.locale,
        multi_account_strategy: form.strategy,
        mcp_destructive_approval: form.destructiveApproval,
        quota_alert_enabled: form.quotaAlertEnabled,
        quota_alert_threshold: Number(form.quotaAlertThreshold),
        notification_retention_days: Number(form.retentionDays),
        health_check_light_seconds: Number(form.healthLightSeconds),
        health_check_full_seconds: Number(form.healthFullSeconds),
        failover_max_accounts: Number(form.failoverMaxAccounts),
      });
      setNotice("Pengaturan tersimpan dan langsung berlaku.");
      formDirty.current = false;
      await load();
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan pengaturan");
    } finally {
      setSaving(false);
    }
  }

  async function saveProfile() {
    try {
      await api.patch("/me", { display_name: displayName });
      setNotice("Profil tersimpan.");
      await load();
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan profil");
    }
  }

  async function changePassword() {
    try {
      const res = await api.post<{ access_token: string }>("/me/password", {
        current_password: currentPassword, new_password: newPassword,
      });
      // Other sessions are revoked; this session continues with the
      // fresh token pair the API issued.
      setAccessToken(res.access_token);
      setCurrentPassword("");
      setNewPassword("");
      setNotice("Password diganti. Sesi login lain dicabut; sesi ini tetap aktif.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal mengganti password");
    }
  }

  async function setupMfa() {
    try {
      const res = await api.post<{ secret: string; otpauth_uri: string }>("/me/mfa/setup", { password: mfaPassword });
      setMfaSecret(res.secret);
      setNotice("Secret MFA dibuat. Tambahkan ke aplikasi authenticator, lalu masukkan kode 6 digit untuk mengaktifkan.");
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal memulai setup MFA");
    }
  }

  async function enableMfa() {
    try {
      const res = await api.post<{ recovery_codes: string[] }>("/me/mfa/enable", { code: mfaCode.trim() });
      setRecoveryCodes(res.recovery_codes);
      setMfaSecret("");
      setMfaCode("");
      setMfaPassword("");
      setMfa({ enabled: true, pending: false, recovery_codes_left: res.recovery_codes.length });
      setNotice("MFA aktif. Simpan recovery code di bawah — hanya ditampilkan sekali.");
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Kode MFA tidak valid");
    }
  }

  async function disableMfa() {
    try {
      await api.post("/me/mfa/disable", {
        password: mfaPassword,
        ...(mfaCode.trim().length === 6 ? { code: mfaCode.trim() } : { recovery_code: mfaCode.trim() }),
      });
      setMfa({ enabled: false, pending: false, recovery_codes_left: 0 });
      setMfaPassword("");
      setMfaCode("");
      setRecoveryCodes([]);
      setNotice("MFA dinonaktifkan.");
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menonaktifkan MFA");
    }
  }

  async function purgeNow() {
    try {
      const res = await api.post<{ deleted: number; days: number }>("/notifications/retention/purge", {});
      setNotice(`Retensi dijalankan: ${res.deleted} notifikasi terbaca lebih dari ${res.days} hari dihapus.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Retensi gagal");
    }
  }

  async function confirmRevoke() {
    setRevoking(true);
    try {
      await api.post("/settings/revoke-sessions", {});
      clearTokens();
      navigate("/login", { replace: true });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Revoke sesi gagal");
      setRevoking(false);
      setRevokeOpen(false);
    }
  }

  const selectCls = "h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20";
  const labelCls = "mb-0.5 block text-[13px] font-semibold text-text";

  const policyRows = form ? (
    <div className="divide-y divide-border/70">
      <div className="flex items-start justify-between gap-4 py-3.5">
        <div>
          <p className="flex items-center gap-1.5 text-[14px] font-semibold text-text">
            Token Masking <Lock className="h-3.5 w-3.5 text-text-muted" />
          </p>
          <p className="text-[12px] leading-5 text-text-muted">
            API key dan session token selalu disembunyikan dari log aktivitas dan catatan invokasi.
            Ini perilaku sistem yang terkunci, bukan pilihan.
          </p>
        </div>
        <span className="shrink-0 rounded-full bg-brand-50 px-3 py-1 text-[12px] font-bold text-brand-800">
          {data?.token_masking
            ? `${data.token_masking.enabled ? "Aktif" : "Nonaktif"}${data.token_masking.locked ? " · Terkunci" : ""}`
            : "—"}
        </span>
      </div>
      <div className="py-3.5">
        <Checkbox id="set-destructive" checked={form.destructiveApproval}
          onChange={(v) => updateForm({ destructiveApproval: v })}>
          <span className="font-semibold">Approval untuk MCP Destructive Tools</span>
          <span className="block text-[12px] leading-5 text-text-muted">
            Minta konfirmasi manual sebelum agent menjalankan tool berisiko high/critical,
            apa pun mode approval binding-nya.
          </span>
        </Checkbox>
      </div>
      <div className="py-3.5">
        <Checkbox id="set-quota-alert" checked={form.quotaAlertEnabled}
          onChange={(v) => updateForm({ quotaAlertEnabled: v })}>
          <span className="font-semibold">Alert Kuota Akun Muse</span>
          <span className="block text-[12px] leading-5 text-text-muted">
            Kirim notifikasi ke anggota workspace saat kuota terukur melewati ambang.
          </span>
        </Checkbox>
        <div className="ml-7 mt-2 flex items-center gap-2">
          <label htmlFor="set-quota-threshold" className="text-[13px] text-text-muted">Ambang</label>
          <input id="set-quota-threshold" type="number" min={1} max={100}
            value={form.quotaAlertThreshold} disabled={!form.quotaAlertEnabled}
            onChange={(e) => updateForm({ quotaAlertThreshold: e.target.value })}
            className="h-9 w-20 rounded-md border border-border bg-surface px-2 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20 disabled:opacity-50" />
          <span className="text-[13px] text-text-muted">% terpakai</span>
        </div>
      </div>
    </div>
  ) : null;

  const revokeCard = (
    <Card className="mt-4 border-danger/40 bg-danger/5">
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0 flex-1 sm:min-w-[240px]">
          <p className="flex items-center gap-1.5 text-[15px] font-bold text-danger">
            <ShieldAlert className="h-4 w-4" /> Revoke All Gateway Sessions
          </p>
          <p className="text-[13px] leading-5 text-text-muted">
            Putuskan seluruh sesi login anggota workspace dan sesi akun Muse yang sedang aktif
            secara paksa. Anda akan keluar dan harus masuk kembali.
          </p>
        </div>
        <button type="button" onClick={() => setRevokeOpen(true)}
          className="min-h-[46px] cursor-pointer rounded-md border border-danger/50 bg-surface px-4 py-2.5 text-[14px] font-semibold text-danger transition-colors hover:bg-danger/10">
          Revoke Sessions
        </button>
      </div>
    </Card>
  );

  return (
    <div>
      <HeroBand
        title="Pengaturan & Integrasi"
        description="Kelola konfigurasi sistem, keamanan gateway, integrasi MCP, dan preferensi workspace."
        actions={<Button onClick={() => void save()} loading={saving}><Save className="h-4 w-4" /> Simpan Perubahan</Button>}
      />

      <div className="no-scrollbar -mx-4 mb-4 flex gap-1.5 overflow-x-auto px-4 pb-1 md:mx-0 md:flex-wrap md:overflow-visible md:px-0" role="tablist" aria-label="Tab pengaturan">
        {TABS.map((t) => (
          <button key={t.key} type="button" role="tab" aria-selected={tab === t.key}
            onClick={() => setTab(t.key)}
            className={`flex min-h-[44px] shrink-0 cursor-pointer items-center rounded-full px-3.5 text-[13px] font-semibold transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0 md:py-1.5 ${tab === t.key ? "bg-brand-700 text-white" : "border border-border bg-surface text-text-muted hover:bg-surface-muted"}`}>
            {t.label}
          </button>
        ))}
      </div>

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-brand-800">{notice}</Card>}

      {loading && !data ? (
        <Card className="py-12 text-center text-sm text-text-muted">Memuat pengaturan…</Card>
      ) : !data || !form ? (
        <Card className="py-12 text-center text-sm text-text-muted">Pengaturan belum tersedia.</Card>
      ) : (
        <form onSubmit={save}>
          {tab === "umum" && (
            <div className="grid items-start gap-4 xl:grid-cols-[1fr_340px]">
              <div>
                <Card>
                  <h2 className="mb-4 text-[16px] font-bold text-text">Informasi Workspace</h2>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Input id="set-ws-name" label="Nama Workspace" value={form.workspaceName} required
                      onChange={(v) => updateForm({ workspaceName: v })} />
                    <div>
                      <label htmlFor="set-tz" className={labelCls}>Zona Waktu</label>
                      <select id="set-tz" value={form.timezone} className={selectCls}
                        onChange={(e) => updateForm({ timezone: e.target.value })}>
                        {TIMEZONES.map((tz) => <option key={tz} value={tz}>{tz}</option>)}
                        {!TIMEZONES.includes(form.timezone) && <option value={form.timezone}>{form.timezone}</option>}
                      </select>
                      <p className="mt-1 text-[12px] text-text-muted">
                        Mengubah zona waktu menjadwal ulang trigger harian workflow ke zona baru.
                      </p>
                    </div>
                    <div>
                      <label htmlFor="set-locale" className={labelCls}>Bahasa Antarmuka</label>
                      <select id="set-locale" value={form.locale} className={selectCls}
                        onChange={(e) => updateForm({ locale: e.target.value })}>
                        <option value="id-ID">Bahasa Indonesia</option>
                        <option value="en-US">English (US)</option>
                      </select>
                      <p className="mt-1 text-[12px] text-text-muted">
                        Preferensi tersimpan; antarmuka saat ini berbahasa Indonesia.
                      </p>
                    </div>
                    <div>
                      <label htmlFor="set-strategy" className={labelCls}>Strategi Multi Akun</label>
                      <select id="set-strategy" value={form.strategy} className={selectCls}
                        onChange={(e) => updateForm({ strategy: e.target.value })}>
                        <option value="manual">Manual (akun primary binding)</option>
                        <option value="quota_priority">Auto-Failover (Prioritas Kuota)</option>
                      </select>
                      <p className="mt-1 text-[12px] text-text-muted">
                        Prioritas kuota memilih akun terikat dengan pemakaian terendah saat run dimulai.
                      </p>
                    </div>
                  </div>
                </Card>

                <Card className="mt-4">
                  <h2 className="text-[16px] font-bold text-text">Keamanan &amp; Kebijakan Gateway</h2>
                  {policyRows}
                </Card>

                {revokeCard}
              </div>

              <Card>
                <div className="flex items-center gap-3">
                  <span className="flex h-12 w-12 items-center justify-center rounded-full bg-brand-700 text-[16px] font-bold text-white">
                    {(data.profile?.display_name ?? "?").split(" ").map((w) => w[0]).slice(0, 2).join("").toUpperCase()}
                  </span>
                  <div className="min-w-0">
                    <p className="truncate text-[15px] font-bold text-text">{data.profile?.display_name}</p>
                    <p className="truncate text-[12px] text-text-muted">{data.profile?.email} · {data.workspace_name}</p>
                  </div>
                </div>
                <div className="mt-4 rounded-md border border-border bg-surface-low p-3.5">
                  <p className="mb-2 text-[11px] font-bold uppercase tracking-wide text-text-muted">Status Workspace</p>
                  <dl className="space-y-1.5 text-[13px]">
                    <div className="flex justify-between">
                      <dt className="text-text-muted">Gateway</dt>
                      <dd className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 md:min-h-0">
                        {gateway ? `${gateway.agents_ready}/${gateway.agents_total} agent siap` : "—"}
                      </dd>
                    </div>
                    <div className="flex justify-between">
                      <dt className="text-text-muted">Akun Muse</dt>
                      <dd className="font-bold text-text">
                        {data.status ? `${data.status.accounts_connected} Terhubung` : "—"}
                      </dd>
                    </div>
                    <div className="flex justify-between">
                      <dt className="text-text-muted">Agent Aktif</dt>
                      <dd className="font-bold text-text">
                        {data.status ? `${data.status.agents_ready} Agent` : "—"}
                      </dd>
                    </div>
                    <div className="flex justify-between">
                      <dt className="text-text-muted">MCP Server</dt>
                      <dd className="font-bold text-text">
                        {data.status ? `${data.status.mcp_servers_connected}/${data.status.mcp_servers_total} terhubung` : "—"}
                      </dd>
                    </div>
                  </dl>
                </div>
              </Card>
            </div>
          )}

          {tab === "akun" && (
            <div className="space-y-4">
              <Card>
                <h2 className="mb-1 text-[16px] font-bold text-text">Strategi Multi Akun</h2>
                <p className="mb-3 text-[13px] text-text-muted">
                  Menentukan akun Muse yang dipakai saat agent menjalankan task.
                </p>
                <div className="max-w-md">
                  <label htmlFor="set-strategy-akun" className={labelCls}>Strategi</label>
                  <select id="set-strategy-akun" value={form.strategy} className={selectCls}
                    onChange={(e) => updateForm({ strategy: e.target.value })}>
                    <option value="manual">Manual (akun primary binding)</option>
                    <option value="quota_priority">Auto-Failover (Prioritas Kuota)</option>
                  </select>
                </div>
                {policyRows}
              </Card>
              <Card>
                <h2 className="mb-1 text-[16px] font-bold text-text">Health-Check Berkala &amp; Failover</h2>
                <p className="mb-3 text-[13px] text-text-muted">
                  Akun dicek berkala: cek ringan (sesi saja) sering, cek penuh (kuota + profil) jarang.
                  Kegagalan transient membuat akun degraded + cooldown; sesi mati menjadi reconnect required.
                  Run yang akunnya gagal sebelum teks keluar berpindah ke akun terikat lain, maksimal sejumlah cap di bawah.
                </p>
                <div className="grid max-w-2xl gap-3 sm:grid-cols-3">
                  <div>
                    <label htmlFor="set-health-light" className={labelCls}>Cek ringan (detik)</label>
                    <input id="set-health-light" type="number" min={10} max={86400} className={selectCls}
                      value={form.healthLightSeconds}
                      onChange={(e) => updateForm({ healthLightSeconds: e.target.value })} />
                  </div>
                  <div>
                    <label htmlFor="set-health-full" className={labelCls}>Cek penuh (detik)</label>
                    <input id="set-health-full" type="number" min={60} max={604800} className={selectCls}
                      value={form.healthFullSeconds}
                      onChange={(e) => updateForm({ healthFullSeconds: e.target.value })} />
                  </div>
                  <div>
                    <label htmlFor="set-failover-cap" className={labelCls}>Maks akun per run</label>
                    <input id="set-failover-cap" type="number" min={1} max={5} className={selectCls}
                      value={form.failoverMaxAccounts}
                      onChange={(e) => updateForm({ failoverMaxAccounts: e.target.value })} />
                  </div>
                </div>
              </Card>
              <Card className="!p-0">
                <div className="flex flex-wrap items-center justify-between gap-2 px-5 pb-2 pt-4">
                  <h2 className="text-[16px] font-bold text-text">Akun Muse Terhubung</h2>
                  <Link to="/accounts" className="flex min-h-[44px] items-center px-1 text-[13px] font-semibold text-brand-700 md:min-h-0">Kelola akun →</Link>
                </div>
                <ul className="divide-y divide-border/60 md:hidden">
                  {accounts.map((a) => (
                    <li key={a.id} className="px-5 py-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <p className="min-w-0 break-words text-[13px] font-semibold text-text">{a.label}{a.email && <span className="block break-all text-[12px] font-normal text-text-muted">{a.email}</span>}</p>
                        <StatusPill status={a.connection_status} />
                      </div>
                      <p className="mt-1 text-[12px] text-text-muted">Kuota {a.quota?.percent_used !== undefined ? `${Math.round(a.quota.percent_used)}%` : "—"} · {a.bound_count} agent terikat</p>
                    </li>
                  ))}
                  {accounts.length === 0 && <li className="px-5 py-8 text-center text-[13px] text-text-muted">Belum ada akun Muse terhubung.</li>}
                </ul>
                <div className="hidden overflow-x-auto md:block">
                <table className="w-full min-w-[640px] text-left text-[13px]">
                  <thead>
                    <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                      <th className="px-4 py-3 font-semibold">Akun</th>
                      <th className="px-4 py-3 font-semibold">Status</th>
                      <th className="px-4 py-3 font-semibold">Kuota Terpakai</th>
                      <th className="px-4 py-3 font-semibold">Agent Terikat</th>
                    </tr>
                  </thead>
                  <tbody>
                    {accounts.map((a) => (
                      <tr key={a.id} className="border-b border-border/60 last:border-0">
                        <td className="px-4 py-3 font-semibold text-text">
                          {a.label}
                          {a.email && <span className="block text-[12px] font-normal text-text-muted">{a.email}</span>}
                        </td>
                        <td className="px-4 py-3"><StatusPill status={a.connection_status} /></td>
                        <td className="px-4 py-3 text-text-muted">
                          {a.quota?.percent_used !== undefined ? `${Math.round(a.quota.percent_used)}%` : "—"}
                        </td>
                        <td className="px-4 py-3 text-text-muted">{a.bound_count}</td>
                      </tr>
                    ))}
                    {accounts.length === 0 && (
                      <tr><td colSpan={4} className="px-4 py-8 text-center text-text-muted">Belum ada akun Muse terhubung.</td></tr>
                    )}
                  </tbody>
                </table>
                </div>
              </Card>
            </div>
          )}

          {tab === "gateway" && (
            <div>
              <Card>
                <h2 className="text-[16px] font-bold text-text">Keamanan &amp; Kebijakan Gateway</h2>
                {policyRows}
                {gateway && (
                  <div className="mt-2 grid gap-3 border-t border-border/70 pt-4 sm:grid-cols-3">
                    <div>
                      <p className="text-[12px] font-medium text-text-muted">Approval binding aktif</p>
                      <p className="text-[14px] font-bold text-text">
                        {gateway.policy.bindings_approval_always} always · {gateway.policy.bindings_approval_auto} auto · {gateway.policy.bindings_approval_never} never
                      </p>
                    </div>
                    <div>
                      <p className="text-[12px] font-medium text-text-muted">Egress</p>
                      <p className="text-[14px] font-bold text-text">
                        {gateway.policy.servers_allow_local} server izinkan lokal · {gateway.policy.servers_with_allowlist} allowlist
                      </p>
                    </div>
                    <div>
                      <p className="text-[12px] font-medium text-text-muted">Persetujuan menunggu</p>
                      <p className="text-[14px] font-bold text-text">{gateway.pending_approvals}</p>
                    </div>
                  </div>
                )}
                <p className="mt-3 text-[13px]">
                  <Link to="/gateway" className="inline-flex min-h-[44px] items-center px-1 font-semibold text-brand-700 md:min-h-0">Lihat keadaan gateway →</Link>
                </p>
              </Card>
              {revokeCard}
            </div>
          )}

          {tab === "mcp" && (
            <div className="space-y-4">
              <Card>
                <h2 className="text-[16px] font-bold text-text">Kebijakan MCP</h2>
                {policyRows}
              </Card>
              <Card>
                <h2 className="mb-1 text-[16px] font-bold text-text">Health-Check Berkala &amp; Failover</h2>
                <p className="mb-3 text-[13px] text-text-muted">
                  Akun dicek berkala: cek ringan (sesi saja) sering, cek penuh (kuota + profil) jarang.
                  Kegagalan transient membuat akun degraded + cooldown; sesi mati menjadi reconnect required.
                  Run yang akunnya gagal sebelum teks keluar berpindah ke akun terikat lain, maksimal sejumlah cap di bawah.
                </p>
                <div className="grid max-w-2xl gap-3 sm:grid-cols-3">
                  <div>
                    <label htmlFor="set-health-light" className={labelCls}>Cek ringan (detik)</label>
                    <input id="set-health-light" type="number" min={10} max={86400} className={selectCls}
                      value={form.healthLightSeconds}
                      onChange={(e) => updateForm({ healthLightSeconds: e.target.value })} />
                  </div>
                  <div>
                    <label htmlFor="set-health-full" className={labelCls}>Cek penuh (detik)</label>
                    <input id="set-health-full" type="number" min={60} max={604800} className={selectCls}
                      value={form.healthFullSeconds}
                      onChange={(e) => updateForm({ healthFullSeconds: e.target.value })} />
                  </div>
                  <div>
                    <label htmlFor="set-failover-cap" className={labelCls}>Maks akun per run</label>
                    <input id="set-failover-cap" type="number" min={1} max={5} className={selectCls}
                      value={form.failoverMaxAccounts}
                      onChange={(e) => updateForm({ failoverMaxAccounts: e.target.value })} />
                  </div>
                </div>
              </Card>
              <Card className="!p-0">
                <div className="flex flex-wrap items-center justify-between gap-2 px-5 pb-2 pt-4">
                  <h2 className="text-[16px] font-bold text-text">MCP Server</h2>
                  <Link to="/mcp" className="flex min-h-[44px] items-center px-1 text-[13px] font-semibold text-brand-700 md:min-h-0">Kelola MCP →</Link>
                </div>
                <ul className="divide-y divide-border/60 md:hidden">
                  {servers.map((srv) => (
                    <li key={srv.id} className="px-5 py-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <Link to={`/mcp/${srv.id}`} className="flex min-h-[44px] min-w-0 items-center break-words text-[13px] font-semibold text-text">{srv.name}</Link>
                        <StatusPill status={srv.status} />
                      </div>
                      <p className="break-all text-[12px] text-text-muted">{srv.endpoint || "—"}</p>
                      <p className="mt-0.5 text-[12px] text-text-muted">{srv.transport} · secret {srv.has_secret ? "tersimpan (terenkripsi)" : "—"}</p>
                    </li>
                  ))}
                  {servers.length === 0 && <li className="px-5 py-8 text-center text-[13px] text-text-muted">Belum ada MCP server.</li>}
                </ul>
                <div className="hidden overflow-x-auto md:block">
                <table className="w-full min-w-[640px] text-left text-[13px]">
                  <thead>
                    <tr className="border-b border-border text-[11px] uppercase tracking-wide text-text-muted">
                      <th className="px-4 py-3 font-semibold">Server</th>
                      <th className="px-4 py-3 font-semibold">Transport</th>
                      <th className="px-4 py-3 font-semibold">Status</th>
                      <th className="px-4 py-3 font-semibold">Secret</th>
                    </tr>
                  </thead>
                  <tbody>
                    {servers.map((srv) => (
                      <tr key={srv.id} className="border-b border-border/60 last:border-0">
                        <td className="px-4 py-3">
                          <Link to={`/mcp/${srv.id}`} className="font-semibold text-text hover:text-brand-700">{srv.name}</Link>
                          <span className="block max-w-[320px] truncate text-[12px] text-text-muted">{srv.endpoint || "—"}</span>
                        </td>
                        <td className="px-4 py-3 text-text-muted">{srv.transport}</td>
                        <td className="px-4 py-3"><StatusPill status={srv.status} /></td>
                        <td className="px-4 py-3 text-text-muted">{srv.has_secret ? "tersimpan (terenkripsi)" : "—"}</td>
                      </tr>
                    ))}
                    {servers.length === 0 && (
                      <tr><td colSpan={4} className="px-4 py-8 text-center text-text-muted">Belum ada MCP server.</td></tr>
                    )}
                  </tbody>
                </table>
                </div>
              </Card>
            </div>
          )}

          {tab === "keamanan" && (
            <div className="grid items-start gap-4 lg:grid-cols-2">
              <div className="space-y-4">
                <Card>
                  <h2 className="mb-3 text-[16px] font-bold text-text">Profil User</h2>
                  <div className="space-y-3">
                    <Input id="set-display-name" label="Nama tampilan" value={displayName}
                      onChange={setDisplayName} />
                    <div>
                      <span className={labelCls}>Email</span>
                      <p className="text-sm text-text-muted">{data.profile?.email}</p>
                    </div>
                    <Button variant="secondary" onClick={() => void saveProfile()}>
                      Simpan Profil
                    </Button>
                  </div>
                </Card>
                <Card>
                  <h2 className="mb-1 text-[16px] font-bold text-text">Ganti Password</h2>
                  <p className="mb-3 text-[13px] text-text-muted">
                    Mengganti password mencabut sesi login lain; sesi ini tetap aktif dengan token baru.
                  </p>
                  <div className="space-y-3">
                    <Input id="set-current-password" label="Password saat ini" type="password"
                      value={currentPassword} onChange={setCurrentPassword} autoComplete="current-password" />
                    <Input id="set-new-password" label="Password baru (min. 8 karakter)" type="password"
                      value={newPassword} onChange={setNewPassword} autoComplete="new-password" />
                    <Button variant="secondary" onClick={() => void changePassword()}>
                      Ganti Password
                    </Button>
                  </div>
                </Card>
                <Card>
                  <h2 className="mb-1 text-[16px] font-bold text-text">MFA (TOTP)</h2>
                  <p className="mb-3 text-[13px] text-text-muted">
                    {mfa?.enabled
                      ? `MFA aktif. Recovery code tersisa: ${mfa.recovery_codes_left}. Login berikutnya meminta kode 6 digit dari aplikasi authenticator.`
                      : "Aktifkan verifikasi dua langkah dengan aplikasi authenticator (TOTP). Tidak butuh layanan eksternal."}
                  </p>
                  <div className="space-y-3">
                    <Input id="set-mfa-password" label="Password saat ini" type="password"
                      value={mfaPassword} onChange={setMfaPassword} autoComplete="current-password" />
                    {!mfa?.enabled && !mfaSecret && (
                      <Button variant="secondary" onClick={() => void setupMfa()}>
                        Mulai Setup MFA
                      </Button>
                    )}
                    {mfaSecret && (
                      <>
                        <div className="rounded-md border border-border bg-surface-low p-3 text-[13px]">
                          <p className="font-semibold text-text">Secret (tampilkan sekali)</p>
                          <p className="mt-1 break-all font-mono text-[12px]">{mfaSecret}</p>
                          <p className="mt-1 text-text-muted">Masukkan secret ini ke aplikasi authenticator Anda (akun: Muse Lab), lalu verifikasi kodenya.</p>
                        </div>
                        <Input id="set-mfa-code" label="Kode 6 digit" value={mfaCode}
                          onChange={setMfaCode} autoComplete="one-time-code" />
                        <Button variant="secondary" onClick={() => void enableMfa()}>
                          Aktifkan MFA
                        </Button>
                      </>
                    )}
                    {mfa?.enabled && (
                      <>
                        <Input id="set-mfa-disable-code" label="Kode MFA / Recovery Code" value={mfaCode}
                          onChange={setMfaCode} autoComplete="one-time-code" />
                        <Button variant="secondary" onClick={() => void disableMfa()}>
                          Nonaktifkan MFA
                        </Button>
                      </>
                    )}
                    {recoveryCodes.length > 0 && (
                      <div className="rounded-md border border-warning/40 bg-warning/5 p-3 text-[13px]">
                        <p className="font-semibold text-text">Recovery code (simpan sekarang, hanya sekali tampil)</p>
                        <ul className="mt-1 grid grid-cols-2 gap-1 font-mono text-[12px]">
                          {recoveryCodes.map((code) => <li key={code}>{code}</li>)}
                        </ul>
                      </div>
                    )}
                  </div>
                </Card>
              </div>
              <div className="space-y-4">
                <Card>
                  <h2 className="mb-1 flex items-center gap-2 text-[16px] font-bold text-text">
                    <Bell className="h-5 w-5 text-brand-700" /> Notifikasi
                  </h2>
                  <p className="mb-3 text-[13px] text-text-muted">
                    Retensi menghapus notifikasi yang sudah dibaca melewati batas hari.
                  </p>
                  <div className="flex flex-wrap items-end gap-3">
                    <div>
                      <label htmlFor="set-retention" className={labelCls}>Retensi notifikasi terbaca (hari)</label>
                      <input id="set-retention" type="number" min={7} max={3650}
                        value={form.retentionDays}
                        onChange={(e) => updateForm({ retentionDays: e.target.value })}
                        className="h-11 w-28 rounded-md border border-border bg-surface px-3 text-sm text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20" />
                    </div>
                    <Button variant="secondary" onClick={() => void purgeNow()}>Jalankan Retensi Sekarang</Button>
                  </div>
                  <div className="mt-4 rounded-md border border-border bg-surface-low p-3.5 text-[13px]">
                    <p className="font-semibold text-text">Web Push (VAPID)</p>
                    <p className="mt-0.5 text-text-muted">
                      {data.push?.sending_active
                        ? `Pengiriman push aktif · ${data.push.subscription_count} subscription browser Anda.`
                        : data.push?.vapid_configured
                          ? `Kunci VAPID terkonfigurasi · ${data.push.subscription_count} subscription browser Anda — tetapi pengiriman push belum aktif (pengirim belum diimplementasikan).`
                          : "Pengiriman push belum aktif: pengirim belum diimplementasikan dan VAPID keys kosong — subscription dapat disimpan, tetapi push belum terkirim."}
                    </p>
                    <Link to="/notifications" className="mt-1 inline-block font-semibold text-brand-700">
                      Kelola notifikasi →
                    </Link>
                  </div>
                </Card>
                {revokeCard}
              </div>
            </div>
          )}
                  <div className="sticky bottom-[calc(4.75rem+env(safe-area-inset-bottom))] z-30 mt-4 md:hidden">
            <Button type="submit" loading={saving} className="w-full shadow-popover">
              <Save className="h-4 w-4" /> Simpan Perubahan
            </Button>
          </div>
        </form>
      )}

      <Modal open={revokeOpen} title="Revoke semua sesi?" onClose={() => setRevokeOpen(false)}>
        <p className="text-sm leading-6 text-text-muted">
          Semua sesi login anggota workspace akan dicabut dan seluruh akun Muse diputuskan.
          Anda akan keluar dari aplikasi dan harus masuk kembali, lalu menghubungkan ulang akun Muse.
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setRevokeOpen(false)}>Batal</Button>
          <button type="button" onClick={() => void confirmRevoke()} disabled={revoking}
            className="cursor-pointer rounded-md bg-danger px-4 py-2.5 text-[14px] font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-50">
            {revoking ? "Mencabut…" : "Ya, Revoke Semua Sesi"}
          </button>
        </div>
      </Modal>
    </div>
  );
}
