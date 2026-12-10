import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import { deflateSync } from "node:zlib";
import { login, ensureUser, TEST_EMAIL, TEST_PASSWORD } from "./helpers";

const SHOT_DIR = path.resolve(process.cwd(), "../../docs/qa/rooms");
fs.mkdirSync(SHOT_DIR, { recursive: true });

interface SeededAgent {
  id: string;
  slug: string;
  displayName: string;
}

// Seeds one mock account and two published, bound mock agents via the API so
// room dispatch executes against the in-process worker during the test.
// Each call uses a fresh user/workspace so the 100-item catalog page in the
// member picker always contains the seeded agents.
async function seedAgents(
  request: APIRequestContext,
  ts: number,
): Promise<{ agents: SeededAgent[]; email: string }> {
  const email = `rooms-${ts}@example.com`;
  const reg = await request.post("/api/v1/auth/register", {
    data: { email, display_name: "Room Tester", password: TEST_PASSWORD },
  });
  expect(reg.ok() || reg.status() === 409).toBeTruthy();
  const loginRes = await request.post("/api/v1/auth/login", {
    data: { email, password: TEST_PASSWORD },
  });
  expect(loginRes.ok()).toBeTruthy();
  const { access_token } = await loginRes.json();
  const headers = { Authorization: `Bearer ${access_token}` };
  const ws = await (await request.get("/api/v1/workspaces", { headers })).json();
  const h = { ...headers, "X-Workspace-ID": ws.workspaces[0].id };

  const accRes = await request.post("/api/v1/accounts/connect", {
    headers: h,
    data: { provider_key: "mock", label: `Room QA ${ts}`, credential: `room-qa-cred-${ts}` },
  });
  expect(accRes.ok()).toBeTruthy();
  const account = await accRes.json();

  const agents: SeededAgent[] = [];
  for (const [slug, displayName] of [
    [`alpha-${ts}`, `Room Alpha ${ts}`],
    [`beta-${ts}`, `Room Beta ${ts}`],
  ] as const) {
    const aRes = await request.post("/api/v1/agents", {
      headers: h,
      data: { slug, display_name: displayName, description: "E2E room agent", role_key: "worker" },
    });
    expect(aRes.ok()).toBeTruthy();
    const agent = await aRes.json();

    const vRes = await request.post(`/api/v1/agents/${agent.id}/versions`, {
      headers: h,
      data: {
        persona_name: displayName,
        system_instruction: "Kamu agent E2E untuk pengujian room.",
        provider_key: "mock",
        model_key: "mock-default",
      },
    });
    expect(vRes.ok()).toBeTruthy();
    const version = await vRes.json();

    const pRes = await request.post(`/api/v1/agents/${agent.id}/publish`, {
      headers: h,
      data: { version_id: version.id },
    });
    expect(pRes.ok()).toBeTruthy();

    const bRes = await request.put(`/api/v1/agents/${agent.id}/accounts`, {
      headers: h,
      data: { bindings: [{ account_id: account.id, role: "primary", priority: 0 }] },
    });
    expect(bRes.ok()).toBeTruthy();

    agents.push({ id: agent.id, slug, displayName });
  }
  return { agents, email };
}

async function loginAs(page: Page, email: string): Promise<void> {
  await page.goto("/login");
  await page.fill("#login-email", email);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 10000 });
}

async function apiAuth(
  request: APIRequestContext,
  email: string = TEST_EMAIL,
): Promise<Record<string, string>> {
  if (email === TEST_EMAIL) {
    await ensureUser({ request } as unknown as Page);
  }
  const loginRes = await request.post("/api/v1/auth/login", {
    data: { email, password: TEST_PASSWORD },
  });
  expect(loginRes.ok()).toBeTruthy();
  const { access_token } = await loginRes.json();
  const headers = { Authorization: `Bearer ${access_token}` };
  const ws = await (await request.get("/api/v1/workspaces", { headers })).json();
  return { ...headers, "X-Workspace-ID": ws.workspaces[0].id };
}

async function seedRoomViaApi(
  request: APIRequestContext,
  name: string,
  memberIds: string[] = [],
  email?: string,
): Promise<string> {
  const h = await apiAuth(request, email);
  const res = await request.post("/api/v1/rooms", {
    headers: h,
    data: { name, member_agent_ids: memberIds },
  });
  expect(res.ok()).toBeTruthy();
  const room = await res.json();
  return room.id as string;
}

// Drives the create-room wizard: step 1 identity, step 2 members,
// step 3 brief + summary + submit.
async function createRoomViaWizard(
  page: Page,
  opts: { name: string; description?: string; memberIds?: string[]; brief?: string },
): Promise<void> {
  await page.goto("/rooms/new");
  await page.fill("#room-name", opts.name);
  if (opts.description) await page.fill("#room-desc", opts.description);
  await page.getByRole("button", { name: "Berikutnya" }).click();
  for (const id of opts.memberIds ?? []) {
    await page.locator(`#member-${id}`).check();
  }
  await page.getByRole("button", { name: "Berikutnya" }).click();
  if (opts.brief) await page.fill("#room-brief", opts.brief);
  await page.getByRole("button", { name: /Buat & Buka Room/ }).click();
  await page.waitForURL(/\/rooms\/[0-9a-f-]+$/);
}

test.describe("Agent Room — create, mention, relay, activity", () => {
  test("full flow against seeded mock agents", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now();
    const { agents: [alpha], email } = await seedAgents(request, ts);
    await loginAs(page, email);

    // --- create room via wizard (one step rendered at a time) ---
    await page.goto("/rooms/new");
    await expect(page.getByRole("heading", { name: /Identitas & Tujuan/ })).toBeVisible();
    await expect(page.getByRole("heading", { name: /Peserta Muse Agents/ })).toBeHidden();
    await page.screenshot({ path: path.join(SHOT_DIR, "create.png") });

    const roomName = `Room E2E ${ts}`;
    await page.fill("#room-name", roomName);
    await page.fill("#room-desc", "Kolaborasi E2E");
    await page.getByRole("button", { name: "Berikutnya" }).click();
    await expect(page.getByRole("heading", { name: /Peserta Muse Agents/ })).toBeVisible();
    await page.locator(`#member-${alpha.id}`).check();
    await page.getByLabel(`Role ${alpha.displayName} di room`).selectOption("owner");
    await page.getByRole("button", { name: "Berikutnya" }).click();
    await expect(page.getByRole("heading", { name: "Ringkasan room" })).toBeVisible();
    await page.fill("#room-brief", "Brief E2E: balas singkat dan jelas.");
    await page.getByRole("button", { name: /Buat & Buka Room/ }).click();

    await page.waitForURL(/\/rooms\/[0-9a-f-]+$/);
    await expect(page.getByRole("heading", { level: 1, name: roomName })).toBeVisible();
    await expect(page.getByText(/Anggota Room \(1\)/)).toBeVisible();
    await expect(page.getByText("Brief Awal")).toBeVisible();

    // --- mention via picker, send, wait for agent reply bubble ---
    await page.getByRole("button", { name: /Mention Agent/ }).click();
    await page.getByRole("option").filter({ hasText: `@${alpha.slug}` }).click();
    const composer = page.getByLabel("Isi pesan room");
    await expect(composer).toHaveValue(new RegExp(`@${alpha.slug}`));
    await composer.fill(`@${alpha.slug} halo dari E2E ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();

    const chat = page.locator('[aria-label="Pesan room"]');
    await expect(chat.getByText(new RegExp(`halo dari E2E ${ts}`))).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText("Ke 1 agent")).toBeVisible();
    // Agent results render as run cards under the parent message (the worker
    // stores result_summary on the run, not as a room message).
    await expect(chat.getByText(/Saya menerima tugas/)).toBeVisible({ timeout: 20_000 });
    await expect(chat.getByText(alpha.displayName).first()).toBeVisible({ timeout: 20_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "detail.png") });

    // --- settings rename round-trip ---
    await page.getByRole("button", { name: /Pengaturan Room/ }).click();
    const renamed = `${roomName} Diubah`;
    await page.getByLabel("Nama room").fill(renamed);
    await page.getByRole("button", { name: "Simpan", exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: renamed })).toBeVisible({ timeout: 10_000 });

    // --- activity tab shows run events from the mention dispatch ---
    await page.getByRole("tab", { name: "Aktivitas" }).click();
    await expect(page.locator("ol li").first()).toBeVisible({ timeout: 15_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "activity.png") });
    await page.getByRole("tab", { name: "Percakapan" }).click();

    // --- list page shows the room card with member count + last-message preview ---
    await page.goto("/rooms");
    const card = page.locator("button", { hasText: renamed }).first();
    await expect(card.getByText(/1 Agent/)).toBeVisible({ timeout: 10_000 });
    await expect(card.getByText(new RegExp(`halo dari E2E ${ts}`))).toBeVisible({ timeout: 10_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "list.png") });
  });

  test("relay from an agent reply reaches another member", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now() + 7;
    const { agents: [alpha, beta], email } = await seedAgents(request, ts);
    await loginAs(page, email);

    const roomName = `Relay E2E ${ts}`;
    await createRoomViaWizard(page, { name: roomName, memberIds: [alpha.id, beta.id] });
    await expect(page.getByText(/Anggota Room \(2\)/)).toBeVisible();

    const composer = page.getByLabel("Isi pesan room");
    await composer.fill(`@${alpha.slug} kerjakan tugas E2E ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();

    const chat = page.locator('[aria-label="Pesan room"]');
    // Wait until the agent run-result card (with its relay action) exists.
    const relayButton = chat.getByRole("button", { name: "Teruskan hasil" }).first();
    await expect(relayButton).toBeVisible({ timeout: 25_000 });
    await relayButton.click();

    await page.getByLabel("Penerima").selectOption(beta.id);
    await page.getByLabel(/Isi pesan relay/).fill(`lanjutan untuk beta ${ts}`);
    await page.getByRole("button", { name: "Kirim Relay" }).click();

    await expect(page.getByText(new RegExp(`Relay Delegasi ke ${beta.displayName} terkirim`))).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText(`lanjutan untuk beta ${ts}`)).toBeVisible({ timeout: 15_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "relay.png") });
  });

  test("chips target, reply, pin, search, orchestration modal, members modal", async ({ page, request }) => {
    test.setTimeout(120_000);
    const ts = Date.now() + 21;
    const { agents: [alpha, beta], email } = await seedAgents(request, ts);
    await loginAs(page, email);

    const roomName = `Lengkap E2E ${ts}`;
    await createRoomViaWizard(page, { name: roomName, memberIds: [alpha.id, beta.id] });
    await expect(page.getByText(/Anggota Room \(2\)/)).toBeVisible();
    const composer = page.getByLabel("Isi pesan room");
    const chat = page.locator('[aria-label="Pesan room"]');

    // --- explicit target chip (no @ in draft) ---
    await page.getByRole("button", { name: `@${beta.slug}`, exact: true }).click();
    await composer.fill(`chip halo ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();
    await expect(chat.getByText(`chip halo ${ts}`, { exact: true })).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText("Ke 1 agent")).toBeVisible();
    await expect(chat.getByText(/Saya menerima tugas/)).toBeVisible({ timeout: 20_000 });

    // --- typeahead mention with keyboard ---
    await composer.click();
    await page.keyboard.type("@alp");
    await expect(
      page.getByRole("listbox", { name: "Pilih agent yang disebut" }).getByRole("option").first(),
    ).toBeVisible({ timeout: 5_000 });
    await page.keyboard.press("Enter");
    await expect(composer).toHaveValue(new RegExp(`@${alpha.slug} `));

    // --- reply to the first user bubble ---
    await chat.getByRole("button", { name: "Balas" }).first().click();
    await composer.fill(`balasan reply ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();
    await expect(chat.getByText(`balasan reply ${ts}`, { exact: true })).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText(/Membalas:/)).toBeVisible({ timeout: 10_000 });

    // --- pin first user message to the room brief ---
    await chat.getByRole("button", { name: /Sematkan ke brief/ }).first().click();
    await expect(page.getByText("Disematkan ke brief room")).toBeVisible({ timeout: 10_000 });
    const infoPanel = page.locator("aside", { hasText: "Info Room" }).last();
    await expect(infoPanel.getByText(new RegExp(`chip halo ${ts}`))).toBeVisible({ timeout: 10_000 });

    // --- in-chat search filter ---
    await page.getByRole("button", { name: "Cari di percakapan" }).click();
    const searchInput = page.getByPlaceholder(/Cari isi pesan/);
    await searchInput.fill(`tidak-ada-${ts}`);
    await expect(page.getByText(/Tidak ada pesan termuat yang cocok/)).toBeVisible({ timeout: 10_000 });
    await page.getByRole("button", { name: "Bersihkan" }).click();
    await expect(chat.getByText(`chip halo ${ts}`, { exact: true })).toBeVisible({ timeout: 10_000 });

    // --- orchestration modal from a dispatched message ---
    await chat.getByRole("button", { name: "Orkestrasi" }).first().click();
    const dialog = page.getByRole("dialog", { name: "Orkestrasi Tugas" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await expect(dialog.getByText(beta.displayName, { exact: true })).toBeVisible({ timeout: 10_000 });
    await dialog.getByRole("button", { name: "Tutup" }).click();

    // --- members modal: remove beta ---
    await page.getByRole("button", { name: /Kelola Anggota/ }).click();
    await page.locator(`#member-${beta.id}`).uncheck();
    await page.getByRole("button", { name: "Simpan Anggota" }).click();
    await expect(page.getByText(/Anggota Room \(1\)/)).toBeVisible({ timeout: 10_000 });
  });

  test("archive flow lands back on list and detail shows archived banner", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now() + 31;
    const { email } = await seedAgents(request, ts);
    await loginAs(page, email);
    const roomId = await seedRoomViaApi(request, `Arsip E2E ${ts}`, [], email);

    await page.goto(`/rooms/${roomId}`);
    await expect(page.getByRole("heading", { level: 1, name: `Arsip E2E ${ts}` })).toBeVisible({ timeout: 10_000 });
    await page.getByRole("button", { name: /Pengaturan Room/ }).click();
    await page.getByRole("button", { name: "Arsipkan Room", exact: true }).click();
    await page.getByRole("button", { name: /Klik lagi untuk mengarsipkan/ }).click();
    await page.waitForURL(/\/rooms$/);
    await expect(page.getByRole("heading", { level: 1, name: "Agent Room" })).toBeVisible();

    await page.goto(`/rooms/${roomId}`);
    await expect(page.getByText(/Room ini diarsipkan/)).toBeVisible({ timeout: 10_000 });
    await expect(page.getByLabel("Isi pesan room")).toBeDisabled();
  });

  test("load older messages walks back beyond the newest page", async ({ page, request }) => {
    test.setTimeout(120_000);
    const ts = Date.now() + 41;
    await login(page);
    const h = await apiAuth(request);
    const roomId = await seedRoomViaApi(request, `Lama E2E ${ts}`);
    for (let i = 1; i <= 55; i++) {
      const res = await request.post(`/api/v1/rooms/${roomId}/messages`, {
        headers: h,
        data: { body: `pesan lama ${ts} nomor ${i}` },
      });
      expect(res.ok()).toBeTruthy();
    }

    await page.goto(`/rooms/${roomId}`);
    const chat = page.locator('[aria-label="Pesan room"]');
    await expect(chat.getByText(new RegExp(`nomor 55`))).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText(new RegExp(`nomor 1(?![0-9])`))).toHaveCount(0);
    await page.getByRole("button", { name: "Muat pesan lebih lama" }).click();
    await expect(chat.getByText(new RegExp(`nomor 1(?![0-9])`))).toBeVisible({ timeout: 10_000 });
    await expect(chat.getByText(new RegExp(`nomor 55`))).toBeVisible();
  });

  test("mobile detail: info toggle reveals members panel", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now() + 51;
    const { agents: [alpha], email } = await seedAgents(request, ts);
    await loginAs(page, email);
    const roomId = await seedRoomViaApi(request, `Mobile E2E ${ts}`, [alpha.id], email);

    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/rooms/${roomId}`);
    await expect(page.getByRole("heading", { level: 1, name: `Mobile E2E ${ts}` })).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("Info Room").first()).toBeHidden();
    await page.getByRole("button", { name: /Info & Anggota/ }).click();
    await expect(page.getByText("Info Room").first()).toBeVisible({ timeout: 10_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "mobile-detail.png") });

    await page.goto("/rooms/new");
    await expect(page.getByRole("heading", { name: /Identitas & Tujuan/ })).toBeVisible();
    await page.screenshot({ path: path.join(SHOT_DIR, "mobile-create.png") });
  });

  test("shared context modal, slash template, and auto channel role", async ({ page, request }) => {
    test.setTimeout(120_000);
    const ts = Date.now() + 61;
    const { agents: [alpha, beta], email } = await seedAgents(request, ts);
    await loginAs(page, email);

    await createRoomViaWizard(page, { name: `Party E2E ${ts}`, memberIds: [alpha.id, beta.id] });
    await expect(page.getByText(/Anggota Room \(2\)/)).toBeVisible();
    const composer = page.getByLabel("Isi pesan room");
    const chat = page.locator('[aria-label="Pesan room"]');

    // --- shared context + shared skill modal ---
    await page.getByRole("button", { name: /Konteks & Skill Bersama/ }).click();
    await page.fill("#ctx-brief", `Brief E2E ${ts}: selalu ringkas.`);
    await page.getByRole("button", { name: "Tambah Skill" }).click();
    await page.getByLabel("Nama skill bersama 1").fill(`Gaya E2E ${ts}`);
    await page.getByLabel("Isi skill bersama 1").fill("Tulis singkat dan jelas.");
    await page.screenshot({ path: path.join(SHOT_DIR, "party-context.png") });
    await page.getByRole("button", { name: "Simpan Konteks" }).click();
    await expect(page.getByText("Konteks bersama disimpan")).toBeVisible({ timeout: 10_000 });
    const infoPanel = page.locator("aside", { hasText: "Info Room" }).last();
    await expect(infoPanel.getByText("Skill Bersama", { exact: true })).toBeVisible({ timeout: 10_000 });
    await expect(infoPanel.getByText("1 aktif")).toBeVisible();

    // --- slash template expansion from the starter set ---
    await composer.fill("/bri");
    const slashOption = page.getByRole("option").filter({ hasText: "/brief" });
    await expect(slashOption).toBeVisible({ timeout: 5_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "party-slash.png") });
    await slashOption.click();
    await expect(composer).toHaveValue(/Buatkan brief konten/);
    await composer.focus();
    await page.keyboard.type(` tentang kopi ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();
    await expect(chat.getByText(new RegExp(`tentang kopi ${ts}`))).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText(/Saya menerima tugas/).first()).toBeVisible({ timeout: 20_000 });

    // --- auto channel: both agents share role_key "worker" ---
    await page.getByRole("button", { name: "Auto · worker" }).click();
    await composer.fill(`auto halo ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();
    await expect(chat.getByText(`auto halo ${ts}`, { exact: true })).toBeVisible({ timeout: 15_000 });
    await expect(chat.getByText(/Auto · worker/).first()).toBeVisible({ timeout: 10_000 });
    await expect(chat.getByText("Ke 1 agent")).toBeVisible({ timeout: 10_000 });
  });

  test("media attachment: upload, kirim, chip + pratinjau di bubble", async ({ page, request }) => {
    const ts = Date.now();
    const { agents, email } = await seedAgents(request, ts);
    const roomId = await seedRoomViaApi(request, `Media Room ${ts}`, [agents[0].id], email);
    await loginAs(page, email);
    await page.goto(`/rooms/${roomId}`);
    await page.waitForURL(/\/rooms\/[0-9a-f-]+$/);
    const composer = page.getByLabel("Isi pesan room");
    const chat = page.locator('[aria-label="Pesan room"]');

    // PNG 32x32 solid jingga digenerate di test (deflate + CRC32 zlib)
    // agar pratinjau benar-benar terlihat di screenshot QA.
    const png = ((): Buffer => {
      const crcTable = Array.from({ length: 256 }, (_, n) => {
        let c = n;
        for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
        return c >>> 0;
      });
      const crc32 = (buf: Buffer): number => {
        let c = 0xffffffff;
        for (const byte of buf) c = crcTable[(c ^ byte) & 0xff] ^ (c >>> 8);
        return (c ^ 0xffffffff) >>> 0;
      };
      const chunk = (type: string, data: Buffer): Buffer => {
        const len = Buffer.alloc(4);
        len.writeUInt32BE(data.length);
        const body = Buffer.concat([Buffer.from(type, "ascii"), data]);
        const crc = Buffer.alloc(4);
        crc.writeUInt32BE(crc32(body) >>> 0);
        return Buffer.concat([len, body, crc]);
      };
      const ihdr = Buffer.alloc(13);
      ihdr.writeUInt32BE(32, 0);
      ihdr.writeUInt32BE(32, 4);
      ihdr[8] = 8; // bit depth
      ihdr[9] = 2; // truecolor RGB
      const px = Buffer.from([0xf9, 0x73, 0x16]); // oranye solid
      const row = Buffer.concat([Buffer.from([0]), ...Array.from({ length: 32 }, () => px)]);
      const raw = Buffer.concat(Array.from({ length: 32 }, () => row));
      return Buffer.concat([
        Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
        chunk("IHDR", ihdr),
        chunk("IDAT", deflateSync(raw)),
        chunk("IEND", Buffer.alloc(0)),
      ]);
    })();
    await page.getByLabel("Pilih file lampiran").setInputFiles([
      { name: "brief-media.txt", mimeType: "text/plain", buffer: Buffer.from(`brief media e2e ${ts}: kopi susu`) },
      { name: "pixel.png", mimeType: "image/png", buffer: png },
    ]);
    await expect(page.getByText("brief-media.txt")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("pixel.png")).toBeVisible();
    await page.getByText("brief-media.txt").scrollIntoViewIfNeeded();
    await page.screenshot({ path: path.join(SHOT_DIR, "media-composer.png") });

    await composer.fill(`@${agents[0].slug} pakai brief terlampir ${ts}`);
    await page.getByRole("button", { name: "Kirim", exact: true }).click();
    await expect(chat.getByText(new RegExp(`brief terlampir ${ts}`))).toBeVisible({ timeout: 15_000 });
    // Chip unduh untuk teks + pratinjau gambar (blob terautentikasi) di bubble.
    await expect(chat.getByRole("button", { name: /brief-media\.txt/ })).toBeVisible({ timeout: 10_000 });
    await expect(chat.locator('img[alt="pixel.png"]')).toBeVisible({ timeout: 10_000 });
    const naturalWidth = await chat.locator('img[alt="pixel.png"]').evaluate((el) => (el as HTMLImageElement).naturalWidth);
    expect(naturalWidth).toBe(32);
    // Hasil run tampil seperti pesan biasa.
    await expect(chat.getByText(/Saya menerima tugas/).first()).toBeVisible({ timeout: 20_000 });
    await chat.locator('img[alt="pixel.png"]').scrollIntoViewIfNeeded();
    await page.screenshot({ path: path.join(SHOT_DIR, "media-bubble.png") });
  });

  test("ikon chat agent membuka room miliknya, atau membuat room baru", async ({ page, request }) => {
    const ts = Date.now();
    const { agents, email } = await seedAgents(request, ts);
    const roomId = await seedRoomViaApi(request, `Chat Route Room ${ts}`, [agents[0].id], email);
    await loginAs(page, email);

    // Workspace test hanya berisi dua agent seed (alpha dibuat pertama).
    await page.goto("/agents");
    await expect(page.getByText(agents[0].displayName, { exact: true }).first()).toBeVisible({ timeout: 10_000 });
    await page.getByTitle("Buka room agent ini").first().click();
    await page.waitForURL(new RegExp(`/rooms/${roomId}$`), { timeout: 10_000 });
    await expect(page.getByRole("heading", { name: `Chat Route Room ${ts}` })).toBeVisible({ timeout: 10_000 });

    // Agent tanpa room: dibuatkan room chat baru dan diarahkan ke sana.
    await page.goto("/agents");
    await expect(page.getByText(agents[1].displayName, { exact: true }).first()).toBeVisible({ timeout: 10_000 });
    await page.getByTitle("Buka room agent ini").nth(1).click();
    await page.waitForURL(/\/rooms\/[0-9a-f-]+$/, { timeout: 10_000 });
    expect(page.url()).not.toContain(roomId);
    await expect(page.getByText(new RegExp(`Chat Room Beta ${ts}`)).first()).toBeVisible({ timeout: 10_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "agent-chat-route.png") });
  });

  test("layout responsif: composer terlihat tanpa scroll halaman di semua viewport", async ({ page, request }) => {
    const ts = Date.now();
    const { agents, email } = await seedAgents(request, ts);
    const roomId = await seedRoomViaApi(request, `Resp Room ${ts}`, [agents[0].id, agents[1].id], email);
    await loginAs(page, email);

    for (const [w, h] of [
      [390, 844],
      [768, 1024],
      [1024, 768],
      [1920, 1080],
    ] as const) {
      await page.setViewportSize({ width: w, height: h });
      await page.goto(`/rooms/${roomId}`);
      await page.getByLabel("Isi pesan room").waitFor({ timeout: 15000 });
      await page.waitForTimeout(300);
      const geo = await page.evaluate(() => {
        const kirim = Array.from(document.querySelectorAll("button")).find((b) => b.textContent?.trim() === "Kirim");
        const scroller = document.querySelector('[aria-label="Pesan room"]') as HTMLElement | null;
        const card = scroller?.closest("section")?.firstElementChild as HTMLElement | null;
        const composer = document.querySelector('[aria-label="Isi pesan room"]')?.closest("div.max-h-\\[50dvh\\]") as HTMLElement | null;
        return {
          docScrollH: document.documentElement.scrollHeight,
          scrollW: document.documentElement.scrollWidth,
          innerW: window.innerWidth,
          innerH: window.innerHeight,
          kirimBottom: kirim ? Math.round(kirim.getBoundingClientRect().bottom) : -1,
          scrollerClientH: scroller?.clientHeight ?? 0,
          composerOverflow: composer && card ? Math.round(composer.getBoundingClientRect().bottom - card.getBoundingClientRect().bottom) : 999,
        };
      });
      expect(geo.docScrollH, `page scrolls at ${w}x${h}`).toBeLessThanOrEqual(geo.innerH);
      expect(geo.scrollW, `horizontal overflow at ${w}x${h}`).toBeLessThanOrEqual(geo.innerW);
      expect(geo.kirimBottom, `Kirim di luar viewport at ${w}x${h}`).toBeGreaterThan(0);
      expect(geo.kirimBottom, `Kirim di luar viewport at ${w}x${h}`).toBeLessThanOrEqual(geo.innerH);
      expect(geo.scrollerClientH, `area pesan terlalu kecil at ${w}x${h}`).toBeGreaterThanOrEqual(96);
      expect(geo.composerOverflow, `composer meluap dari kartu at ${w}x${h}`).toBeLessThanOrEqual(0);
      if (w === 390) {
        await page.screenshot({ path: path.join(SHOT_DIR, "mobile-layout.png") });
      }
    }
  });
});
