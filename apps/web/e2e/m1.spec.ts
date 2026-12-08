import { test, expect } from "@playwright/test";

const EMAIL = "test@example.com";
const PASSWORD = "password123";

async function loginAndEnterWorkspace(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await page.fill("#login-email", EMAIL);
  await page.fill("#login-password", PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByText("Selamat datang di Muse Creative Lab", { exact: false })).toBeVisible();
}

test.describe("M1 â€” registry & dashboard", () => {
  test("connect account â†’ create agent (wizard) â†’ publish+bind â†’ dashboard KPI", async ({ page }) => {
    await loginAndEnterWorkspace(page);

    // --- connect mock account ---
    await page.goto("/accounts");
    await page.getByRole("button", { name: /Tambah Akun Muse/ }).click();
    await page.fill("#acc-label", `QA Account ${Date.now()}`);
    await page.fill("#acc-cred", `mock-cookie-${Date.now()}`);
    await page.getByRole("button", { name: /^Hubungkan$/ }).click();
    await expect(page.getByText("connected", { exact: false }).first()).toBeVisible();

    // --- create agent via wizard ---
    await page.goto("/agents/new");
    const agentName = `QA Manager ${Date.now()}`;
    await page.fill("#wiz-name", agentName);
    await page.fill("#wiz-role", "Coordinator");
    await page.fill("#wiz-persona", "Manager");
    await page.fill("#wiz-instruction", "Kamu adalah coordinator yang mendelegasikan tugas.");
    await page.fill("#wiz-desc", "Mengatur delegasi tugas ke agent lain.");
    if (await page.locator("#wiz-account option").count() > 1) {
      await page.selectOption("#wiz-account", { index: 1 });
    }
    await page.getByRole("button", { name: /Buat & Hubungkan Agent/ }).click();
    await expect(page).toHaveURL(/\/agents/);
    await expect(page.getByText(agentName).first()).toBeVisible();

    // --- dashboard reflects the registry ---
    await page.goto("/");
    await expect(page.getByRole("heading", { name: /Agent Aktif/ })).toBeVisible();
    await expect(page.getByText(agentName).first()).toBeVisible();
    await page.waitForTimeout(500);
    await page.screenshot({ path: "test-results/dashboard.png", fullPage: true });
  });

  test("credential never leaks via API responses", async ({ request }) => {
    const login = await request.post("/api/v1/auth/login", {
      data: { email: EMAIL, password: PASSWORD },
    });
    expect(login.ok()).toBeTruthy();
    const { access_token } = await login.json();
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
