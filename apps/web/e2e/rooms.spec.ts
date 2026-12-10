import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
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
async function seedAgents(request: APIRequestContext, ts: number): Promise<SeededAgent[]> {
  await ensureUser({ request } as unknown as Page);
  const loginRes = await request.post("/api/v1/auth/login", {
    data: { email: TEST_EMAIL, password: TEST_PASSWORD },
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
  return agents;
}

test.describe("Agent Room — create, mention, relay, activity", () => {
  test("full flow against seeded mock agents", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now();
    const [alpha] = await seedAgents(request, ts);
    await login(page);

    // --- create room (design 05b sections) ---
    await page.goto("/rooms/new");
    await expect(page.getByRole("heading", { name: /1\. Identitas/ })).toBeVisible();
    await expect(page.getByRole("heading", { name: /2\. Peserta/ })).toBeVisible();
    await expect(page.getByRole("heading", { name: /3\. Shared Context/ })).toBeVisible();
    await page.screenshot({ path: path.join(SHOT_DIR, "create.png") });

    const roomName = `Room E2E ${ts}`;
    await page.fill("#room-name", roomName);
    await page.fill("#room-desc", "Kolaborasi E2E");
    await page.locator(`#member-${alpha.id}`).check();
    await page.getByLabel(`Role ${alpha.displayName} di room`).selectOption("owner");
    await page.fill("#room-brief", "Brief E2E: balas singkat dan jelas.");
    await page.getByRole("button", { name: /Buat & Buka Room/ }).click();

    await page.waitForURL(/\/rooms\/[0-9a-f-]+$/);
    await expect(page.getByRole("heading", { level: 1, name: roomName })).toBeVisible();
    await expect(page.getByText("Anggota (1)")).toBeVisible();
    await expect(page.getByText("Brief Awal")).toBeVisible();

    // --- mention via picker, send, wait for agent reply bubble ---
    await page.getByRole("button", { name: /Mention Agent/ }).click();
    await page.getByRole("menuitem").filter({ hasText: `@${alpha.slug}` }).click();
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

    // --- list page shows the room card with member count ---
    await page.goto("/rooms");
    const card = page.locator("button", { hasText: renamed }).first();
    await expect(card.getByText(/1 Agent/)).toBeVisible({ timeout: 10_000 });
    await page.screenshot({ path: path.join(SHOT_DIR, "list.png") });
  });

  test("relay from an agent reply reaches another member", async ({ page, request }) => {
    test.setTimeout(90_000);
    const ts = Date.now() + 7;
    const [alpha, beta] = await seedAgents(request, ts);
    await login(page);

    await page.goto("/rooms/new");
    const roomName = `Relay E2E ${ts}`;
    await page.fill("#room-name", roomName);
    await page.locator(`#member-${alpha.id}`).check();
    await page.locator(`#member-${beta.id}`).check();
    await page.getByRole("button", { name: /Buat & Buka Room/ }).click();
    await page.waitForURL(/\/rooms\/[0-9a-f-]+$/);
    await expect(page.getByText("Anggota (2)")).toBeVisible();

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
});
