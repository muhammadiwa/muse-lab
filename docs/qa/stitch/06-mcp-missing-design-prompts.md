# Prompt Stitch — Desain yang Masih Kurang untuk MCP Tools

Tanggal: 2026-12-10. Sumber: analisa kebutuhan MCP dan review design 06/06b.
Cara pakai: tempel Prompt 1 di chat edit screen 06 MCP Tools Management, Prompt 2 di chat edit screen 06b MCP Tool Detail, Prompt 3 sebagai prompt generate screen baru untuk varian mobile 06m. Semua prompt bersifat tambahan, hanya untuk bagian yang belum ada di design saat ini. Layout, sidebar, design system, dan teks yang sudah ada tidak digambar ulang.

Status implementasi (2026-12-11): isi Prompt 1 dan 2 sudah diterapkan ke aplikasi React dan terverifikasi E2E. Dua pengecualian sadar: (1) binding manager lengkap dengan modal "Ikat Agent Versi" TIDAK dibangun di halaman MCP — binding tetap dikelola dari Detail Agent (versi immutable), halaman MCP hanya menampilkan daftar binding nyata per tool; (2) Prompt 3 (screen Stitch 06m mobile) tidak dibuat lewat MCP karena generate ditolak Stitch, tetapi layout mobile yang setara sudah jalan di React dan terverifikasi screenshot 390px. Blok Egress Policy di Prompt 2 butir 10 sudah ada di halaman Detail (tab Connection & Secret Vault) dan `allowed_hosts` kini ditegakkan backend.

## Prompt 1 — Page MCP Tools Management (06)

```text
Update this existing MCP Tools Management screen. Keep the exact same layout, sidebar, hero, statistics, server cards, filter pills, invocation logs, Gateway Rules, and add-server modal. Keep all UI text in Indonesian. Add only these missing parts:

1. Turn the Tambah MCP Server modal into a shared Tambah/Edit modal. In Edit mode the fields are prefilled (Server Name, Endpoint URL, timeout), the secret field is masked with dots and a 'Ganti secret' link plus a 'Rotasi Secret' button. Inside the modal add probe result states in one column: idle text 'Belum diuji', testing state with spinner 'Menguji probe...', success state 'Probe OK · 148 ms' in green, error state 'Error · TLS handshake gagal' in red with a 'Coba Lagi' button. Buttons stay: Batal and 'Simpan & Test Probe'.

2. Show the overflow menu in its open state on the Social Publish MCP card only: a small dropdown listing Detail & Tools, Edit Server, Rotasi Secret, a separator line, Nonaktifkan Server in amber, and Arsipkan Server in red. Other cards keep only the three-dot button.

3. Add one confirmation modal example for archiving a server: warning icon, title 'Arsipkan Social Publish MCP?', consequence text 'Server dan tool-nya tidak dapat dipanggil lagi. Invocation logs tetap tersimpan untuk audit.', a chip with the server name, buttons Batal and 'Ya, Arsipkan' in red. This same modal pattern is reused for Nonaktifkan and Rotasi with different title, color, and text.

4. Add a loading probe state on the Web Search MCP card: its badge is replaced by a spinner with text 'Menguji probe...'.

5. On the Media Artifact MCP card, add an expanded error detail row under the description: red text 'Probe terakhir gagal: TLS handshake gagal', small text 'Terakhir sukses: belum pernah', and a 'Probe Ulang' button.

6. Make each invocation log row clickable and show a detail drawer example titled 'Detail Invocation' with fields Waktu, Server :: Tool, Agent, Status Gateway, Latensi, Trace ID, then two code blocks labeled 'Input (Redacted)' and 'Output (Redacted)' with sample JSON, and an approval section with text 'Menunggu keputusan approval' and a primary button 'Tinjau Approval'.

7. Turn the Limits & Explosion Guard card in Gateway Rules into a small settings card: title 'Limits Workspace', three number inputs labeled 'Maks tool calls per run' (value 10), 'Maks output (KiB)' (value 64), 'Maks konkurensi invocation' (value 5), helper text 'Hanya Owner yang dapat mengubah.' with a lock icon, and a disabled-looking 'Simpan Limits' button.

8. Add two empty states: when the Disabled filter is active, replace the card grid with an empty state (plug icon, title 'Tidak ada server nonaktif', text 'Semua server sedang aktif atau belum pernah diprobe.', button 'Lihat Semua Server'); and an empty logs state row with text 'Belum ada invocation dalam 24 jam terakhir.'

Do not change anything else.
```

## Prompt 2 — Page MCP Tool Detail (06b)

```text
Update this existing MCP server detail screen. Keep the exact same layout, sidebar, header, statistics, catalog, schema panel, approval mode panel, test tool panel, and connection section. Keep all UI text in Indonesian. Add only these missing parts:

1. Make the page header generic per server: breadcrumb 'MCP TOOLS > nama server', title is the server name variable (example content stays social_publish_mcp), one-line description. Add a red alert banner below the header as an example state: 'Server tidak terjangkau — probe terakhir gagal pukul 09.41 (TLS handshake gagal).' with a 'Probe Ulang' button on the right.

2. In the catalog header add a '+ Tool Manual' button next to the 'Default enabled=false' note, and add a pagination bar below the catalog list: Sebelumnya, page numbers 1 and 2, Berikutnya, plus a per-page select.

3. Add a 'Tambah Tool Manual' modal: fields Nama Tool, Deskripsi, Risk Level (select Low/Medium/High/Critical), Input Schema (JSON) textarea with a green 'JSON valid' indicator, Output Schema (JSON) textarea, helper text 'Tool baru selalu masuk dalam keadaan Disabled sampai diaktifkan manual.', buttons Batal and 'Simpan Tool'.

4. Add a discovery result modal titled 'Hasil Discovery tools/list': section 'Baru ditemukan (1)' with one row (social_publish :: get_insights, suggested risk chip 'Read', checkbox 'Aktifkan'), section 'Berubah schema (0)' with text 'Tidak ada perubahan schema.', section 'Hilang dari server (0)' with text 'Tidak ada tool yang hilang.', footer buttons Batal and 'Terapkan Discovery'. Below the existing discovery history line, add a collapsible 'Riwayat discovery' list with 3 entries (time, +new count, -removed count, changed count).

5. Expand 'Terikat ke Agent (Versi)' into a binding manager table with columns Agent, Versi, Status Versi, Approval Mode, Limits, Aksi. Rows: '08. Publisher', 'v3', chip 'Aktif', chip 'Always Approve', text '10 calls · 64 KiB', action link 'Detail'; '01. Orchestrator', 'v2', chip 'Draft', chip 'Auto', text '5 calls · 32 KiB', action 'Ubah'. Add a primary button '+ Ikat Agent Versi' above the table.

6. Add an 'Ikat Agent Versi' modal: search input 'Cari agent...', radio list of draft versions (08. Publisher · v4 Draft, 04. Scriptwriter · v2 Draft) with status chips, Approval Mode select, two number inputs 'Maks panggilan per run' and 'Maks output (KiB)', helper text 'Binding terkunci setelah versi dipublish.', buttons Batal and 'Ikat Versi'.

7. Turn 'Limits Eksekusi' into a form: label plus number input on each row (Maks panggilan per run, Maks output KiB, Timeout deadline detik), helper text 'Perubahan hanya berlaku untuk versi draft.', and a 'Simpan Limits' button.

8. Expand Scope & Agents into 'Scope Agent & Room': rows per room with room name, scope chip, and an enable toggle: 'Content Studio' chip 'Semua agent terikat', 'Riset Pasar' chip 'Research & QA saja'. Add a '+ Tambah Room' text button.

9. In Test Tool (Live), add three result states below the payload as examples stacked with clear labels: running state with spinner text 'Menjalankan tools/call...', failed state card 'Gagal · tool_error · 212 ms' with helper 'Output sebagian ditandai Untrusted.', and validation denied state with a field error list: 'text: melebihi maxLength 500' and 'account_id: wajib diisi'. Add a confirmation modal for Critical tools titled 'Uji tool Critical?' with warning text 'Panggilan uji ini nyata, tercatat di invocation logs, dan tetap melewati approval gate.', the existing confirmation checkbox, and buttons Batal and 'Mulai Uji'.

10. In Connection & Secret Vault, add an 'Egress Policy' block: label 'Allowed Hosts', chips with remove icons (mcp.social-studio.example.com, api.threads.net), an input with '+' button to add a host, and a disabled toggle labeled 'Izinkan target privat (localhost / IP privat)' in off state with helper text 'Nonaktif demi keamanan. Hanya Owner yang dapat mengubah dengan konfirmasi.'

Do not change anything else.
```

## Prompt 3 — Varian Mobile 06m MCP Tools (generate screen baru)

```text
Create a mobile version (390px wide, single column) of the MCP Tools Management page for the Muse Creative Lab app, reusing the project design system (Poppins font, green primary #078443, light surface background, rounded cards). All UI text in Indonesian. Title the screen '06m. MCP Tools (Mobile)'. Content from top to bottom:

- Compact app header: Muse Lab logo and name on the left, notification bell and avatar on the right.
- Page title 'Manajemen MCP', subtitle 'Hubungkan MCP server via Streamable HTTP di belakang Policy Gateway.'
- Full-width primary button 'Tambah MCP Server'.
- 2x2 statistics grid: Total MCP Servers 6, Probe Connected 5, Enabled Tools 24/34, Invocations (24j) 1.284.
- Horizontally scrollable status filter chips: Semua Server, Probe OK, Belum Probe, Disabled.
- Stacked server cards:
  * Social Publish MCP — badge 'Probe OK · Terakhir 09.41', meta 'Streamable HTTP · Secret Vault', footer '6 Tools · Critical Write' and an overflow three-dot menu button.
  * Web Search MCP — badge 'Probe OK · Terakhir 09.41', meta 'Streamable HTTP · 30s', footer '4 Tools · Read Only'.
  * GitHub MCP — badge 'Degraded · Latensi tinggi' in amber, footer '8 Tools · Write Policy'.
  * Media Artifact MCP — badge 'Error · TLS handshake gagal' in red, expanded error line 'Probe terakhir gagal pukul 09.41', footer '4 Tools · 0 Enabled' and button 'Probe & Enable'.
- Compact MCP Invocation Logs section: a status filter select (Semua Status, succeeded, waiting_approval, denied), then 3 rows (web_search :: search_trends — succeeded — 184 ms; social_publish :: threads_post — waiting_approval; social_publish :: ig_carousel — denied (schema)), each row tappable with a chevron. Below the rows a compact pagination bar: Sebelumnya, 1, 2, Berikutnya.
- One bottom-sheet example peeking from the bottom edge titled 'Detail Invocation' showing fields Waktu, Agent, Status, Latensi and two small redacted JSON blocks labeled Input (Redacted) and Output (Redacted).

Keep generous spacing, touch targets at least 44px, cards stacked full width, no horizontal overflow, and bottom padding so content is not cut off.
```
