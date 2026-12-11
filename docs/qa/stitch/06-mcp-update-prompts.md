# Prompt update design MCP Tools di Stitch

Dibuat 2026-12-10 dari analisa kebutuhan MCP. Eksekusi via MCP pada sesi ini: tool edit_screens dan generate_screen_from_text ditolak Stitch dengan 'Precondition check failed' untuk proyek ini pada semua varian argumen, jadi perubahan diterapkan lewat update_screen MCP dengan HTML yang disunting mengikuti prompt di bawah. Prompt tetap disimpan di sini agar dapat ditempel langsung di chat Stitch bila ingin hasil generatif, termasuk varian mobile yang belum terbuat.

Status implementasi (2026-12-11): prompt di dokumen ini sudah diterapkan ke aplikasi React (`apps/web/src/pages/Mcp.tsx`, `McpDetail.tsx`, `McpServerForm.tsx`) dan terverifikasi E2E termasuk tampilan mobile 390px. Screen Stitch 06m (mobile) tidak dibuat lewat MCP karena generate ditolak; dokumen ini tetap menjadi catatan prompt bila ingin dibuat di Stitch nanti.

## Screen 06 MCP Tools Management (edit_screens)

Update this existing MCP Tools Management screen. Keep the exact same layout, sidebar, hero band, statistics row, server cards grid, Gateway Rules section, invocation logs table, and Tambah MCP Server modal. Keep all UI text in Indonesian. Apply only these changes:
1. Replace the category filter tabs (Semua, Social & Content, Research & Data, Engineering) with status filter tabs: Semua Server, Probe OK, Belum Probe, Disabled.
2. Upgrade the probe status on each server card to four explicit states with badge, reason, and last probe time: 'Probe OK Â· Terakhir 09.41', 'Belum Probe', 'Degraded Â· Latensi tinggi', and 'Error Â· TLS handshake gagal'. Show the Error example on the Media Artifact MCP card instead of Belum Probe, and show Degraded on the GitHub MCP card.
3. Add an overflow menu button (three dots) on every server card opening actions: Detail & Tools, Edit Server, Rotasi Secret, Nonaktifkan Server, Arsipkan Server. Keep the existing primary CTA button on each card.
4. In the MCP Invocation Logs table header add a status filter select (Semua Status, succeeded, waiting_approval, denied). Below the table add a pagination bar matching the app pattern: button Sebelumnya, page numbers 1 2 3, button Berikutnya, and a per-page select labeled per halaman.
5. Add a fourth Gateway Rules card titled 'Limits & Explosion Guard' with text: Maks 10 tool calls per run Â· Output maks 64 KiB Â· Konkurensi workspace terbatas. Mark it read-only with a lock icon.
Do not change anything else.

## Screen 06b MCP Tool Detail (edit_screens)

Update this existing MCP server detail screen. Keep the exact same layout, sidebar, header, catalog, schema panel, approval mode panel, scope panel, test tool panel, and connection section. Keep all UI text in Indonesian. Apply only these changes:
1. Fix the statistics block: show 'Discovered 6' and 'Enabled 4' as two separate clear numbers. Remove the duplicate threads_post row in the catalog so each server::tool appears exactly once.
2. Add a new section 'Terikat ke Agent (Versi)' listing agent versions bound to the selected tool: '08. Publisher Â· v3 (Aktif)' with approval chip 'Always Approve', and '01. Orchestrator Â· v2 (Draft)' with approval chip 'Auto'. Add a helper line 'Binding tidak berubah setelah publish. Kelola binding di Detail Agent.' with that phrase as a link.
3. Add a 'Limits Eksekusi' panel next to Scope & Agents showing: Maks panggilan per run: 10, Maks output: 64 KiB, Timeout deadline: 30 detik. Add note 'Khusus versi draft dapat diubah sebelum publish.'
4. In Connection & Secret Vault add action buttons 'Nonaktifkan Server', 'Arsipkan Server', and 'Rotasi Secret'. Add a probe info line 'Terakhir di-probe 09.41 Â· OK Â· 148 ms' and keep the existing Simpan & Test Probe button.
5. In Test Tool (Live) add a badge 'Mode Uji Sandbox' and a warning banner for Critical/Write tools: 'Panggilan uji tetap melewati approval gate dan tercatat di invocation logs.' Add a confirmation checkbox labeled 'Saya paham panggilan uji ini tercatat sebagai invocation.' Keep the JSON payload, Run Test button, and succeeded result.
6. Next to Input Schema add an 'Output Schema' JSON code block, and add one example validation error line: 'text melebihi maxLength 500 -> denied (schema)'.
7. Under the Discover tools/list button add a history line: 'Discovery terakhir 09.38 Â· +1 tool baru Â· 0 dihapus'.
8. Below the catalog table add a pagination bar: button Sebelumnya, page numbers 1 2, button Berikutnya.
Keep the approval floor locked states and scope agent + room exactly as they are. Do not change anything else.

## Varian mobile 06m MCP Tools (generate_screen_from_text, deviceType MOBILE)

Create a mobile version (390px wide, single column) of the MCP Tools Management page for the Muse Creative Lab app, reusing the project design system (Poppins font, green primary #078443, light surface background, rounded cards). All UI text in Indonesian. Title the screen '06m. MCP Tools (Mobile)'. Content from top to bottom: compact app header with logo Muse Lab and avatar; page title 'Manajemen MCP' with subtitle 'Hubungkan MCP server via Streamable HTTP di belakang Policy Gateway.'; a primary button 'Tambah MCP Server' full width; a 2x2 stats grid: Total MCP Servers 6, Probe Connected 5, Enabled Tools 24/34, Invocations (24j) 1.284; horizontally scrollable status filter chips: Semua Server, Probe OK, Belum Probe, Disabled; stacked server cards for Social Publish MCP (status badge 'Probe OK Â· Terakhir 09.41', '6 Tools Â· Critical Write', overflow three-dot menu), Web Search MCP (Probe OK, 4 Tools Â· Read Only), GitHub MCP (badge 'Degraded Â· Latensi tinggi', 8 Tools Â· Write Policy), Media Artifact MCP (badge 'Error Â· TLS handshake gagal', 4 Tools Â· 0 Enabled, button 'Probe & Enable'); then a compact MCP Invocation Logs section with status filter select and 3 log rows (web_search :: search_trends succeeded 184 ms; social_publish :: threads_post waiting_approval; social_publish :: ig_carousel denied (schema)), followed by a pagination bar with Sebelumnya, 1, 2, Berikutnya. Keep generous spacing, touch targets at least 44px, no horizontal overflow. Bottom navigation or padding so content is not cut off.
