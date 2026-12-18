import { useCallback, useEffect, useRef, useState } from "react";
import { DatabaseBackup, Download, ShieldAlert, Upload } from "lucide-react";
import { api, type BackupHistoryItem, type BackupReport } from "../lib/api";
import { useSession } from "../lib/session";
import { Button, Card, HeroBand, Input } from "../components/ui";

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString("id-ID", {
    day: "numeric", month: "short", hour: "2-digit", minute: "2-digit",
  });
}

function reportLines(r: BackupReport): string[] {
  const h = r.history_rows ?? {};
  const historyTotal = Object.values(h).reduce((a, b) => a + b, 0);
  return [
    `Skill: ${r.skills_created} dibuat, ${r.skills_updated} diperbarui`,
    `Agent: ${r.agents_created} dibuat, ${r.agents_updated} diperbarui, ${r.agents_unchanged} tidak berubah`,
    `Akun: ${r.accounts_created} dibuat (terputus, perlu reconnect), ${r.accounts_existing} sudah ada`,
    `MCP: ${r.mcp_servers_upserted} server, ${r.mcp_tools_upserted} tool`,
    `Workflow: ${r.workflows_created} dibuat, ${r.workflows_updated} diperbarui`,
    `Secret yang tidak diekspor/dipulihkan: ${r.secrets_skipped}`,
    `Riwayat dipulihkan: ${historyTotal} baris (knowledge ${h.knowledge_sources ?? 0}, room ${h.rooms ?? 0}, pesan ${h.messages ?? 0}, run workflow ${h.workflow_runs ?? 0}, run task ${h.task_runs ?? 0}, audit ${h.audit_logs ?? 0})`,
    ...(r.history_skipped ? [`Riwayat dilewati karena referensi tidak utuh: ${r.history_skipped} baris`] : []),
    ...(r.room_files ? [`Byte file room dipulihkan: ${r.room_files} file`] : []),
  ];
}

export function Backup() {
  const { workspace } = useSession();
  const [exportPassword, setExportPassword] = useState("");
  const [exporting, setExporting] = useState(false);
  const [importPassword, setImportPassword] = useState("");
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importing, setImporting] = useState(false);
  const [report, setReport] = useState<BackupReport | null>(null);
  const [history, setHistory] = useState<BackupHistoryItem[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  const loadHistory = useCallback(async () => {
    if (!workspace) return;
    try {
      const res = await api.get<{ history: BackupHistoryItem[] }>("/backup/history?per_page=15");
      setHistory(res.history);
    } catch {
      // History is secondary; export/import errors surface separately.
    }
  }, [workspace]);

  useEffect(() => { void loadHistory(); }, [loadHistory]);

  async function doExport(e: React.FormEvent) {
    e.preventDefault();
    setExporting(true);
    setError("");
    setNotice("");
    try {
      const { blob, filename } = await api.postBlob("/backup/export", { password: exportPassword });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      a.click();
      URL.revokeObjectURL(url);
      setExportPassword("");
      setNotice(`Backup terenkripsi diunduh sebagai ${filename}. Simpan password-nya; tanpa password file tidak bisa dibuka.`);
      await loadHistory();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal membuat backup");
    } finally {
      setExporting(false);
    }
  }

  async function doImport(e: React.FormEvent) {
    e.preventDefault();
    if (!importFile) {
      setError("Pilih file backup terlebih dahulu.");
      return;
    }
    setImporting(true);
    setError("");
    setNotice("");
    setReport(null);
    try {
      const content = await importFile.text();
      const res = await api.post<{ report: BackupReport }>("/backup/import", {
        password: importPassword, content,
      });
      setReport(res.report);
      setImportPassword("");
      setNotice("Restore selesai. Data digabung (upsert) dan tidak ada data yang dihapus.");
      await loadHistory();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal memulihkan backup (password salah atau file rusak?)");
    } finally {
      setImporting(false);
    }
  }

  return (
    <div>
      <HeroBand
        title="Backup & Restore"
        description="Backup disaster-recovery workspace: definisi (skill, agent, server MCP, workflow termasuk draft-vs-live, pengaturan) plus riwayat lengkap (knowledge, room & pesan, run, approval, audit) sebagai file terenkripsi AES-256-GCM dengan kunci dari password (Argon2id). Impor menggabungkan data tanpa menghapus yang sudah ada; run yang sedang aktif saat backup diparkir terminal agar tidak mengeksekusi ulang."
      />

      {error && <Card className="mb-4 border-danger/30 bg-danger/5 text-sm text-danger">{error}</Card>}
      {notice && <Card className="mb-4 border-brand-700/30 bg-brand-50 text-sm text-text">{notice}</Card>}

      <Card className="mb-4 flex items-start gap-3 border-warning/40 bg-warning/5">
        <ShieldAlert className="mt-0.5 h-5 w-5 shrink-0 text-warning" />
        <p className="text-[13px] text-text">
          <strong>Secret tidak pernah diekspor</strong> — cookie akun Muse dan secret server MCP tetap di vault
          server ini. Setelah restore, akun berstatus terputus dan harus di-reconnect, dan secret MCP harus
          dimasukkan ulang. Ini disengaja agar file backup tidak menjadi salinan kredensial.
        </p>
      </Card>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <h2 className="mb-1 flex items-center gap-2 text-[15px] font-bold text-text">
            <Download className="h-4 w-4 text-brand-700" /> Ekspor Backup
          </h2>
          <p className="mb-3 text-[13px] text-text-muted">
            Password minimal 8 karakter dipakai menurunkan kunci enkripsi dan tidak disimpan di server.
          </p>
          <form onSubmit={doExport} className="space-y-3">
            <Input id="backup-export-password" label="Password backup" type="password" required
              value={exportPassword} onChange={setExportPassword}
              placeholder="Minimal 8 karakter" autoComplete="new-password" />
            <Button type="submit" loading={exporting} disabled={exportPassword.length < 8}>
              <DatabaseBackup className="h-4 w-4" /> Buat & Unduh Backup
            </Button>
          </form>
        </Card>

        <Card>
          <h2 className="mb-1 flex items-center gap-2 text-[15px] font-bold text-text">
            <Upload className="h-4 w-4 text-brand-700" /> Impor / Restore
          </h2>
          <p className="mb-3 text-[13px] text-text-muted">
            Merge-upsert berdasarkan slug/nama: data yang sama diperbarui, data lain tidak disentuh.
          </p>
          <form onSubmit={doImport} className="space-y-3">
            <div>
              <label htmlFor="backup-import-file" className="mb-0.5 block text-[13px] font-semibold text-text">File backup (.json)</label>
              <input id="backup-import-file" ref={fileRef} type="file" accept=".json,application/json"
                onChange={(e) => setImportFile(e.target.files?.[0] ?? null)}
                className="min-h-[48px] w-full cursor-pointer rounded-md border border-border bg-surface px-3 py-2.5 text-sm text-text file:mr-3 file:min-h-[36px] file:cursor-pointer file:rounded-md file:border-0 file:bg-brand-50 file:px-3 file:py-1.5 file:text-[13px] file:font-semibold file:text-brand-800" />
              {importFile && <p className="mt-1 break-all text-[12px] text-text-muted">{importFile.name} · {Math.round(importFile.size / 1024)} KB</p>}
            </div>
            <Input id="backup-import-password" label="Password backup" type="password" required
              value={importPassword} onChange={setImportPassword}
              placeholder="Password saat ekspor" autoComplete="current-password" />
            <Button type="submit" loading={importing} disabled={!importFile || importPassword.length < 8}>
              <Upload className="h-4 w-4" /> Pulihkan ke Workspace Ini
            </Button>
          </form>
          {report && (
            <div className="mt-4 rounded-lg border border-border bg-surface-muted/50 p-3">
              <p className="mb-1 text-[13px] font-bold text-text">Laporan Restore</p>
              <ul className="list-disc space-y-0.5 pl-5 text-[13px] text-text-muted">
                {reportLines(report).map((line) => <li key={line}>{line}</li>)}
              </ul>
              {report.warnings.length > 0 && (
                <>
                  <p className="mb-1 mt-2 text-[13px] font-bold text-warning">Peringatan</p>
                  <ul className="list-disc space-y-0.5 pl-5 text-[13px] text-text-muted">
                    {report.warnings.map((w, i) => <li key={i}>{w}</li>)}
                  </ul>
                </>
              )}
            </div>
          )}
        </Card>
      </div>

      <Card className="mt-4 p-0">
        <h2 className="px-4 pt-4 text-[13px] font-bold uppercase tracking-wide text-text-muted">Riwayat Backup & Restore</h2>
        {history.length === 0 ? (
          <p className="px-4 py-6 text-sm text-text-muted">Belum ada ekspor/impor tercatat.</p>
        ) : (
          <>
          <ul className="mt-2 divide-y divide-border md:hidden">
            {history.map((item) => (
              <li key={item.id} className="px-4 py-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-sm font-semibold capitalize text-text">{item.kind === "export" ? "Ekspor" : "Impor"} <span className="font-normal capitalize text-text-muted">· {item.status}</span></p>
                  <p className="text-[12px] text-text-muted">{fmtDate(item.created_at)}</p>
                </div>
                <p className="mt-0.5 break-words text-[12px] text-text-muted">
                  {Object.entries(item.counts)
                    .filter(([k, v]) => k !== "warnings" && typeof v === "number" && (v as number) > 0)
                    .map(([k, v]) => `${k.replace(/_/g, " ")}: ${v}`)
                    .join(" · ") || "—"}
                </p>
              </li>
            ))}
          </ul>
          <div className="hidden overflow-x-auto md:block">
          <table className="mt-2 w-full text-left text-sm">
            <thead className="border-y border-border text-[11px] uppercase text-text-muted"><tr>
              <th className="px-4 py-2.5">Waktu</th><th className="px-4 py-2.5">Jenis</th>
              <th className="px-4 py-2.5">Status</th><th className="px-4 py-2.5">Ringkasan</th>
            </tr></thead>
            <tbody>
              {history.map((item) => (
                <tr key={item.id} className="border-b border-border last:border-0">
                  <td className="whitespace-nowrap px-4 py-2.5 text-text-muted">{fmtDate(item.created_at)}</td>
                  <td className="px-4 py-2.5 font-semibold capitalize text-text">{item.kind === "export" ? "Ekspor" : "Impor"}</td>
                  <td className="px-4 py-2.5 capitalize text-text-muted">{item.status}</td>
                  <td className="px-4 py-2.5 text-[12px] text-text-muted">
                    {Object.entries(item.counts)
                      .filter(([k, v]) => k !== "warnings" && typeof v === "number" && (v as number) > 0)
                      .map(([k, v]) => `${k.replace(/_/g, " ")}: ${v}`)
                      .join(" · ") || "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          </div>
          </>
        )}
      </Card>
    </div>
  );
}
