import { test, expect } from "@playwright/test";
import { login, routeConnectToMockProvider, TEST_EMAIL, TEST_PASSWORD } from "./helpers";

test.describe("M1 — registry & dashboard", () => {
  test("connect account → create agent (wizard) → publish+bind → dashboard KPI", async ({ page }) => {
    await routeConnectToMockProvider(page);
    await login(page);

    // --- connect mock account (cookie-only form, no label field) ---
    await page.goto("/accounts");
    await page.getByRole("button", { name: /Tambah Akun$/ }).click();
    await page.fill("#acc-cred", `mock-cookie-${Date.now()}`);
    await page.getByRole("button", { name: /^Hubungkan$/ }).click();
    await expect(page.locator("tbody tr").first().getByText("connected", { exact: false })).toBeVisible();

    // --- create agent via wizard (3 steps: identity → account+persona →
    // tools/skills/approval; persona name follows the agent name) ---
    await page.goto("/agents/new");
    const agentName = `QA Manager ${Date.now()}`;
    await page.fill("#wiz-name", agentName);
    await page.fill("#wiz-role", "Coordinator");
    await page.fill("#wiz-desc", "Mengatur delegasi tugas ke agent lain.");
    await page.getByRole("button", { name: /^Berikutnya$/ }).click();
    await expect(page.locator("#wiz-account option").nth(1)).toBeAttached();
    await page.selectOption("#wiz-account", { index: 1 });
    await page.fill("#wiz-instruction", "Kamu adalah coordinator yang mendelegasikan tugas.");
    await page.getByRole("button", { name: /^Berikutnya$/ }).click();
    await page.getByRole("button", { name: /Buat & Hubungkan Agent/ }).click();
    await expect(page).toHaveURL(/\/agents/);
    await expect(page.getByText(agentName).first()).toBeVisible();

    // --- dashboard reflects the registry ---
    await page.goto("/");
    await expect(page.getByRole("heading", { name: /Agent Aktif/ })).toBeVisible();
    await expect(page.getByText(agentName).first()).toBeVisible();
  });

  test("credential never leaks via API responses", async ({ request }) => {
    await request.post("/api/v1/auth/register", {
      data: { email: TEST_EMAIL, display_name: "Test User", password: TEST_PASSWORD },
    });
    const loginRes = await request.post("/api/v1/auth/login", {
      data: { email: TEST_EMAIL, password: TEST_PASSWORD },
    });
    expect(loginRes.ok()).toBeTruthy();
    const { access_token } = await loginRes.json();
    const headers = { Authorization: `Bearer ${access_token}` };

    const wsRes = await request.get("/api/v1/workspaces", { headers });
    const { workspaces } = await wsRes.json();
    const wsHeaders = { ...headers, "X-Workspace-ID": workspaces[0].id };

    const secret = `SUPER-SECRET-${Date.now()}`;
    const connect = await request.post("/api/v1/accounts/connect", {
      headers: wsHeaders,
      data: { provider_key: "mock", label: "Leak Check", credential: secret },
    });
    expect(connect.ok()).toBeTruthy();
    expect(await connect.text()).not.toContain(secret);

    const list = await request.get("/api/v1/accounts", { headers: wsHeaders });
    const listBody = await list.text();
    expect(listBody).not.toContain(secret);
    expect(listBody.toLowerCase()).not.toContain("encrypted_ciphertext");
  });
});