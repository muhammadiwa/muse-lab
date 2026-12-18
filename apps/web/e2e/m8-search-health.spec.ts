import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import fs from "node:fs";
import { TEST_PASSWORD } from "./helpers";

// M8-A (conversation search + Markdown export) and M8-B (periodic
// health-check + cooldown/failover) end-to-end. Accounts/agents are
// seeded via the API with the mock provider; its documented credential
// markers (flaky-health-N, exec-fail-auth, session-expired) inject the
// failures deterministically. Everything asserted is rendered UI state.

interface Seed {
  headers: Record<string, string>;
  email: string;
}

async function seedUser(request: APIRequestContext, ts: number, tag: string): Promise<Seed> {
  const email = `m8-${tag}-${ts}@example.com`;
  const reg = await request.post("/api/v1/auth/register", {
    data: { email, display_name: "M8 Tester", password: TEST_PASSWORD },
  });
  expect(reg.ok() || reg.status() === 409).toBeTruthy();
  const loginRes = await request.post("/api/v1/auth/login", {
    data: { email, password: TEST_PASSWORD },
  });
  expect(loginRes.ok()).toBeTruthy();
  const { access_token } = await loginRes.json();
  const headers = { Authorization: `Bearer ${access_token}` };
  const ws = await (await request.get("/api/v1/workspaces", { headers })).json();
  return { headers: { ...headers, "X-Workspace-ID": ws.workspaces[0].id }, email };
}

async function connectAccount(request: APIRequestContext, seed: Seed, credential: string) {
  const res = await request.post("/api/v1/accounts/connect", {
    headers: seed.headers,
    data: { provider_key: "mock", credential },
  });
  expect(res.ok()).toBeTruthy();
  return res.json();
}

async function seedAgent(
  request: APIRequestContext,
  seed: Seed,
  slug: string,
  primaryId: string,
  fallbackId?: string,
) {
  const aRes = await request.post("/api/v1/agents", {
    headers: seed.headers,
    data: { slug, display_name: `Agent ${slug}`, description: "E2E M8", role_key: "worker" },
  });
  expect(aRes.ok()).toBeTruthy();
  const agent = await aRes.json();
  const vRes = await request.post(`/api/v1/agents/${agent.id}/versions`, {
    headers: seed.headers,
    data: {
      persona_name: `Persona ${slug}`,
      system_instruction: "Kamu agent E2E M8.",
      provider_key: "mock",
      model_key: "mock-default",
    },
  });
  expect(vRes.ok()).toBeTruthy();
  const version = await vRes.json();
  const pRes = await request.post(`/api/v1/agents/${agent.id}/publish`, {
    headers: seed.headers,
    data: { version_id: version.id },
  });
  expect(pRes.ok()).toBeTruthy();
  const bindings = [{ account_id: primaryId, role: "primary", priority: 0 }];
  if (fallbackId) bindings.push({ account_id: fallbackId, role: "fallback", priority: 1 });
  const bRes = await request.put(`/api/v1/agents/${agent.id}/accounts`, {
    headers: seed.headers,
    data: { bindings },
  });
  expect(bRes.ok()).toBeTruthy();
  return agent;
}

async function loginAs(page: Page, email: string): Promise<void> {
  await page.goto("/login");
  await page.fill("#login-email", email);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 10000 });
}

function trackConsoleErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(String(err)));
  return errors;
}

test("M8-A: ⌘K menemukan jawaban agent, deep-link ke pesan, ekspor Markdown", async ({ page, request }) => {
  const ts = Date.now();
  const phrase = `zebrafrasa${ts}`;
  const seed = await seedUser(request, ts, "search");
  const account = await connectAccount(request, seed, `good-${ts}`);
  const agent = await seedAgent(request, seed, `m8search-${ts}`, account.id);
  const roomRes = await request.post("/api/v1/rooms", {
    headers: seed.headers,
    data: { name: `Room M8 ${ts}`, member_agent_ids: [agent.id] },
  });
  expect(roomRes.ok()).toBeTruthy();
  const room = await roomRes.json();

  const consoleErrors = trackConsoleErrors(page);
  await loginAs(page, seed.email);
  await page.goto(`/rooms/${room.id}`);
  const composer = page.getByLabel("Isi pesan room");
  await composer.fill(`@m8search-${ts} tolong bahas ${phrase} sekarang`);
  await page.getByRole("button", { name: "Kirim", exact: true }).click();
  const chat = page.locator('[aria-label="Pesan room"]');
  await expect(chat.getByText(/Saya menerima tugas/)).toBeVisible({ timeout: 20_000 });

  // ⌘K palette: the agent reply (result_summary, not a message row) is found.
  await page.keyboard.press("Control+k");
  const paletteInput = page.getByRole("textbox", { name: "Cari percakapan" });
  await expect(paletteInput).toBeVisible();
  await paletteInput.fill(phrase);
  await expect(page.getByText("Jawaban agent")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText("Pesan room")).toBeVisible();
  const runHit = page.getByRole("option").filter({ hasText: "Saya menerima tugas" }).first();
  await expect(runHit).toBeVisible();
  await runHit.click();

  // Deep-link lands on the parent message in the room.
  await page.waitForURL(/\/rooms\/[0-9a-f-]+\?message=[0-9a-f-]+/, { timeout: 10_000 });
  await expect(chat.getByText(new RegExp(phrase)).first()).toBeVisible({ timeout: 10_000 });

  // Export Markdown from the room header contains user + agent text.
  const downloadPromise = page.waitForEvent("download");
  await page.getByRole("button", { name: "Ekspor percakapan Markdown" }).click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toMatch(/\.md$/);
  const downloadPath = await download.path();
  expect(downloadPath).toBeTruthy();
  const markdown = fs.readFileSync(downloadPath!, "utf-8");
  expect(markdown).toContain(phrase);
  expect(markdown).toContain("Saya menerima tugas");

  // Mobile 390px: search via the header button, export via info sheet.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await page.getByRole("button", { name: "Cari percakapan" }).first().click();
  await expect(page.getByRole("textbox", { name: "Cari percakapan" })).toBeVisible();
  await page.getByRole("textbox", { name: "Cari percakapan" }).fill(phrase);
  await expect(page.getByText("Jawaban agent")).toBeVisible({ timeout: 10_000 });
  await page.keyboard.press("Escape");

  await page.goto(`/rooms/${room.id}`);
  await page.getByRole("button", { name: /Info & Anggota/ }).click();
  const mobileDownloadPromise = page.waitForEvent("download");
  await page.getByRole("button", { name: /Ekspor Markdown/ }).click();
  const mobileDownload = await mobileDownloadPromise;
  expect(mobileDownload.suggestedFilename()).toMatch(/\.md$/);

  expect(consoleErrors).toEqual([]);
});

test("M8-B: health-check berkala memulihkan akun degraded, cooldown terlihat", async ({ page, request }) => {
  test.setTimeout(150_000);
  const ts = Date.now();
  const seed = await seedUser(request, ts, "health");
  // Fast cadence so the periodic sweep is observable in the test.
  const settingsRes = await request.patch("/api/v1/settings", {
    headers: seed.headers,
    data: { health_check_light_seconds: 10, health_check_full_seconds: 60 },
  });
  expect(settingsRes.ok()).toBeTruthy();

  const flaky = await connectAccount(request, seed, `flaky-health-2-${ts}`);
  expect(flaky.connection_status).toBe("degraded");
  expect(flaky.cooldown_until).toBeTruthy();
  const expired = await connectAccount(request, seed, `session-expired-${ts}`);
  expect(expired.connection_status).toBe("reconnect_required");

  const consoleErrors = trackConsoleErrors(page);
  await loginAs(page, seed.email);
  await page.goto("/accounts");
  await expect(page.getByText("degraded").filter({ visible: true }).first()).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText(/cooldown/).filter({ visible: true }).first()).toBeVisible();
  await expect(page.getByText(/reconnect required/).filter({ visible: true }).first()).toBeVisible();

  // The periodic sweep (no manual action) recovers the flaky account:
  // connect=fail#1, sweep=fail#2, sweep=success -> connected.
  await expect
    .poll(
      async () => {
        const res = await request.get(`/api/v1/accounts/${flaky.id}`, { headers: seed.headers });
        const body = await res.json();
        return body.connection_status as string;
      },
      { timeout: 90_000, intervals: [2_000] },
    )
    .toBe("connected");

  await page.reload();
  await expect(page.getByText("connected").filter({ visible: true }).first()).toBeVisible({ timeout: 10_000 });
  expect(consoleErrors).toEqual([]);
});

test("M8-B: failover tengah run terlihat di detail task", async ({ page, request }) => {
  const ts = Date.now();
  const seed = await seedUser(request, ts, "failover");
  const primary = await connectAccount(request, seed, `exec-fail-auth-${ts}`);
  const fallback = await connectAccount(request, seed, `good-${ts}`);
  const agent = await seedAgent(request, seed, `m8fo-${ts}`, primary.id, fallback.id);

  const taskRes = await request.post("/api/v1/tasks", {
    headers: seed.headers,
    data: { agent_id: agent.id, title: `Task failover ${ts}`, input: { prompt: `halo failover ${ts}` } },
  });
  expect(taskRes.ok()).toBeTruthy();
  const { task } = await taskRes.json();

  // Wait for the run to finish via failover (primary auth-fails before
  // any text, fallback executes).
  await expect
    .poll(
      async () => {
        const res = await request.get(`/api/v1/tasks/${task.id}/runs`, { headers: seed.headers });
        const body = await res.json();
        return body.runs?.[0]?.status as string;
      },
      { timeout: 30_000, intervals: [1_000] },
    )
    .toBe("succeeded");

  const consoleErrors = trackConsoleErrors(page);
  await loginAs(page, seed.email);
  // Search-style deep link opens the task detail directly.
  await page.goto(`/tasks?task=${task.id}`);
  await expect(page.getByText(/Saya menerima tugas/)).toBeVisible({ timeout: 15_000 });
  await page.getByRole("button", { name: "Lihat event" }).first().click();
  await expect(page.getByText(/Failover akun:/)).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText(/exec-fail-auth/)).toBeVisible();

  // The failed primary is marked reconnect_required in Accounts.
  await page.goto("/accounts");
  await expect(page.getByText(/reconnect required/).filter({ visible: true }).first()).toBeVisible({ timeout: 10_000 });
  expect(consoleErrors).toEqual([]);
});
