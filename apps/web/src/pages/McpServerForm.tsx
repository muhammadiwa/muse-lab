import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowLeft, Lock, Plus, ShieldCheck, X } from "lucide-react";
import { api, type McpServer } from "../lib/api";
import { Button, Card, Checkbox, Input } from "../components/ui";

function isPrivateHost(h: string): boolean {
  const host = h.toLowerCase();
  if (host === "localhost" || host.endsWith(".localhost") || host.endsWith(".local")) return true;
  if (!host.includes(".") && !host.includes(":")) return true;
  const m = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (m) {
    const a = Number(m[1]);
    const b = Number(m[2]);
    return a === 10 || a === 127 || a === 0 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b <= 127);
  }
  if (host === "::1") return true;
  return false;
}

export function McpServerForm() {
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [transport, setTransport] = useState("streamable_http");
  const [timeoutSec, setTimeoutSec] = useState("30");
  const [endpoint, setEndpoint] = useState("");
  const [allowedHosts, setAllowedHosts] = useState<string[]>([]);
  const [hostDraft, setHostDraft] = useState("");
  const [allowPrivate, setAllowPrivate] = useState(false);
  const [secret, setSecret] = useState("");
  const [authMode, setAuthMode] = useState("bearer");
  const [authHeader, setAuthHeader] = useState("X-Api-Key");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState("");
  const [busy, setBusy] = useState(false);

  const [hostError, setHostError] = useState("");

  function addHost() {
    const v = hostDraft.trim().toLowerCase();
    if (!v) return;
    const hostPart = v.includes(":") ? v.split(":")[0] : v;
    const labels = hostPart.replace(/^\./, "").split(".");
    const valid =
      !v.includes("://") &&
      !/[\s/@*\\]/.test(v) &&
      labels.every((l) => /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(l));
    if (!valid) {
      setHostError("Host tidak valid. Gunakan hostname polos atau awalan titik untuk subdomain, tanpa skema, path, atau wildcard.");
      return;
    }
    setHostError("");
    if (!allowedHosts.includes(v)) setAllowedHosts((prev) => [...prev, v]);
    setHostDraft("");
  }

  async function submit() {
    const errs: Record<string, string> = {};
    if (!name.trim()) errs.name = "Nama server wajib diisi.";
    const ep = endpoint.trim();
    if (!ep) {
      errs.endpoint = "Endpoint URL wajib diisi.";
    } else {
      try {
        const u = new URL(ep);
        if (u.username || u.password) {
          errs.endpoint = "Endpoint tidak boleh mengandung kredensial userinfo.";
        } else if (u.protocol === "https:" && isPrivateHost(u.hostname) && !allowPrivate) {
          errs.endpoint = "Endpoint HTTPS ke host privat hanya diizinkan bersama opsi target privat.";
        } else if (u.protocol === "https:") {
          // Public endpoint OK.
        } else if (u.protocol === "http:" && allowPrivate) {
          // HTTP only allowed together with the allow-private egress flag.
        } else if (u.protocol === "http:") {
          errs.endpoint = "Endpoint HTTP hanya diizinkan bersama opsi target privat. Untuk endpoint publik gunakan HTTPS.";
        } else {
          errs.endpoint = "Endpoint harus URL HTTPS publik.";
        }
      } catch {
        errs.endpoint = "Endpoint bukan URL yang valid.";
      }
    }
    const timeout = Number(timeoutSec);
    if (!Number.isFinite(timeout) || timeout < 1 || timeout > 300) {
      errs.timeout = "Timeout harus antara 1 dan 300 detik.";
    }
    setErrors(errs);
    if (Object.keys(errs).length > 0) return;

    setBusy(true);
    setFormError("");
    try {
      const egress: Record<string, unknown> = {};
      if (allowedHosts.length > 0) egress.allowed_hosts = allowedHosts;
      if (allowPrivate) egress.allow_local = true;
      const body: Record<string, unknown> = {
        name: name.trim(),
        transport,
        endpoint: ep,
        timeout_ms: Math.round(timeout) * 1000,
        egress_policy: egress,
      };
      if (secret.trim()) {
        body.secret = secret;
        body.auth_mode = authMode;
        if (authMode === "custom_header") body.auth_header = authHeader.trim() || "X-Api-Key";
      }
      const created = await api.post<{ server?: McpServer } & McpServer>("/mcp/servers", body);
      const id = created.server?.id ?? created.id;
      navigate(id ? `/mcp/${id}` : "/mcp");
    } catch (e) {
      setFormError(e instanceof Error ? e.message : "Gagal menyimpan server MCP.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <button
        type="button"
        onClick={() => navigate("/mcp")}
        className="mb-3 inline-flex min-h-[44px] cursor-pointer items-center gap-1.5 pr-2 text-[13px] font-semibold text-brand-800 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:min-h-0"
      >
        <ArrowLeft className="h-4 w-4" /> Kembali ke Manajemen MCP
      </button>
      <h1 className="text-[24px] font-bold tracking-[-0.3px] text-text">Tambah MCP Server</h1>
      <p className="mt-1 max-w-2xl text-sm text-text-muted">
        Daftarkan server MCP baru via Streamable HTTP, atur egress policy dan secret, lalu probe dan discovery tool dari halaman detail.
      </p>

      <form
        className="mt-5 grid gap-4 lg:grid-cols-3"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <div className="flex flex-col gap-4 lg:col-span-2">
          <Card>
            <div className="mb-4 flex items-center justify-between gap-2">
              <h2 className="text-[16px] font-bold text-text">1. Identitas &amp; Transport Server</h2>
              <span className="rounded-full bg-brand-100 px-2.5 py-1 text-[11px] font-semibold text-brand-800">Wajib</span>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <Input id="mcp-new-name" label="Nama Server" value={name} onChange={setName} placeholder="cth. Social Publish MCP" required error={errors.name} />
                <p className="mt-1 text-[12px] text-text-muted">Nama menjadi kunci server untuk tool call dan harus unik dalam workspace.</p>
              </div>
              <div>
                <label htmlFor="mcp-new-transport" className="mb-0.5 block text-[13px] font-semibold text-text">Transport Protokol</label>
                <select
                  id="mcp-new-transport"
                  value={transport}
                  onChange={(e) => setTransport(e.target.value)}
                  className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                >
                  <option value="streamable_http">Streamable HTTP (JSON-RPC)</option>
                </select>
                <p className="mt-1 text-[12px] text-text-muted">Transport legacy SSE dan STDIO tidak dijalankan gateway, jadi tidak ditawarkan.</p>
              </div>
              <Input id="mcp-new-timeout" label="Timeout Deadline (detik)" type="number" value={timeoutSec} onChange={setTimeoutSec} error={errors.timeout} />
              <div className="sm:col-span-2">
                <Input id="mcp-new-endpoint" label="Endpoint URL" value={endpoint} onChange={setEndpoint} placeholder="https://mcp.example.com/v1" required error={errors.endpoint} />
                <p className="mt-1 text-[12px] text-text-muted">Gunakan URL HTTPS publik. Target privat pada argumen tool diblokir Policy Gateway saat eksekusi.</p>
              </div>
            </div>
          </Card>

          <Card>
            <div className="mb-3 flex items-center justify-between gap-2">
              <h2 className="text-[16px] font-bold text-text">2. Secret Vault &amp; Autentikasi</h2>
              <span className="inline-flex items-center gap-1 rounded-full bg-brand-100 px-2.5 py-1 text-[11px] font-semibold text-brand-800">
                <Lock className="h-3 w-3" /> Terenkripsi
              </span>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="sm:col-span-2">
                <Input
                  id="mcp-new-secret"
                  label="Secret / API Key (opsional)"
                  type="password"
                  autoComplete="new-password"
                  value={secret}
                  onChange={setSecret}
                  placeholder="Kosongkan bila server tidak butuh auth"
                />
                <p className="mt-1 text-[12px] text-text-muted">
                  Disimpan terenkripsi di vault dan hanya dikirim ke server ini sebagai header auth. Nilai tidak pernah ditampilkan kembali.
                </p>
              </div>
              <div>
                <label htmlFor="mcp-new-auth-mode" className="mb-0.5 block text-[13px] font-semibold text-text">Mode Auth</label>
                <select
                  id="mcp-new-auth-mode"
                  value={authMode}
                  onChange={(e) => setAuthMode(e.target.value)}
                  className="h-11 w-full cursor-pointer rounded-md border border-border bg-surface px-3 text-sm text-text focus:outline-none focus:ring-2 focus:ring-brand-700/20"
                >
                  <option value="bearer">Bearer Token</option>
                  <option value="custom_header">Header Kustom</option>
                  <option value="none">Tanpa Header (secret tetap disimpan)</option>
                </select>
              </div>
              {authMode === "custom_header" && (
                <Input id="mcp-new-auth-header" label="Nama Header" value={authHeader} onChange={setAuthHeader} placeholder="X-Api-Key" />
              )}
            </div>
          </Card>

          <Card>
            <div className="mb-4 flex items-center justify-between gap-2">
              <h2 className="text-[16px] font-bold text-text">3. Egress Policy &amp; Risk Floor</h2>
              <span className="inline-flex items-center gap-1 rounded-full bg-brand-100 px-2.5 py-1 text-[11px] font-semibold text-brand-800">
                <ShieldCheck className="h-3 w-3" /> Policy Gateway
              </span>
            </div>

            <p className="text-[13px] font-semibold text-text">Allowed Hosts</p>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              {allowedHosts.map((host) => (
                <span key={host} className="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface-low py-1 pl-3 pr-1.5 font-mono text-[12px] text-text">
                  {host}
                  <button
                    type="button"
                    aria-label={`Hapus host ${host}`}
                    onClick={() => setAllowedHosts((prev) => prev.filter((h) => h !== host))}
                    className="relative flex h-5 w-5 cursor-pointer items-center justify-center rounded-full text-text-muted after:absolute after:-inset-3 after:content-[''] hover:bg-surface-muted hover:text-danger focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </span>
              ))}
            </div>
            <div className="mt-2 flex gap-2">
              <input
                aria-label="Host baru"
                value={hostDraft}
                onChange={(e) => setHostDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    addHost();
                  }
                }}
                placeholder="Tambah host (mis. sheets.googleapis.com)"
                className="h-11 min-w-0 flex-1 rounded-md border border-border bg-surface px-3 font-mono text-[13px] text-text placeholder:text-text-muted/70 focus:outline-none focus:ring-2 focus:ring-brand-700/20 md:h-10"
              />
              <button
                type="button"
                onClick={addHost}
                aria-label="Tambah host"
                className="flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border border-border bg-surface text-text-muted transition-colors hover:border-brand-700/50 hover:text-brand-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-700/40 md:h-10 md:w-10"
              >
                <Plus className="h-4 w-4" />
              </button>
            </div>
            {hostError && <p className="mt-1.5 text-[12px] text-danger" role="alert">{hostError}</p>}
            <p className="mt-1.5 text-[12px] text-text-muted">Host disimpan sebagai kebijakan workspace. Penegakan target privat mengikuti Policy Gateway.</p>

            <div className="mt-4">
              <Checkbox id="mcp-new-allow-private" checked={allowPrivate} onChange={setAllowPrivate}>
                Izinkan target privat (localhost / IP privat)
              </Checkbox>
              <p className="mt-1 pl-[26px] text-[12px] text-text-muted">
                Nonaktif demi keamanan. Mengaktifkan ini membuat gateway mengizinkan target privat pada argumen tool untuk server ini.
              </p>
            </div>

            <dl className="mt-5 grid gap-3 border-t border-border pt-4 text-[13px] sm:grid-cols-2">
              <div>
                <dt className="font-semibold text-text">Default Tool State</dt>
                <dd className="mt-1 text-text-muted">Disabled (enabled=false) saat tool didaftarkan manual.</dd>
              </div>
              <div>
                <dt className="font-semibold text-text">Approval Floor Default</dt>
                <dd className="mt-1 text-text-muted">Diatur per binding versi agent. Gateway memaksa approval untuk tool High dan Critical pada mode Auto.</dd>
              </div>
            </dl>
          </Card>
        </div>

        <aside className="flex flex-col gap-4">
          <Card>
            <h2 className="text-[15px] font-bold text-text">Status Setelah Disimpan</h2>
            <dl className="mt-3 space-y-2 text-[13px]">
              <div className="flex items-center justify-between gap-2">
                <dt className="text-text-muted">Status server</dt>
                <dd className="font-semibold text-text">Draft (Belum Probe)</dd>
              </div>
              <div className="flex items-center justify-between gap-2">
                <dt className="text-text-muted">Tool baru</dt>
                <dd className="font-semibold text-text">Disabled</dd>
              </div>
            </dl>
            <p className="mt-3 text-[12px] leading-relaxed text-text-muted">
              Setelah disimpan, jalankan Probe dari halaman detail untuk memverifikasi koneksi. Status draft berubah menjadi Terhubung atau Error mengikuti hasil probe asli.
            </p>
          </Card>

          <Card>
            <h2 className="text-[15px] font-bold text-text">Simpan Konfigurasi</h2>
            <p className="mt-1 text-[13px] text-text-muted">
              Setelah disimpan, daftarkan tool secara manual dari halaman detail. Tool selalu masuk dalam keadaan disabled.
            </p>
            {formError && (
              <p className="mt-3 text-sm text-danger" role="alert">{formError}</p>
            )}
            <div className="mt-4 flex flex-col gap-2">
              <Button type="submit" loading={busy}>Simpan Server</Button>
              <Button variant="secondary" onClick={() => navigate("/mcp")}>Batal</Button>
            </div>
          </Card>
        </aside>
      </form>
    </div>
  );
}
