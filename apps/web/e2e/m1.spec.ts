import { test, expect } from "@playwright/test";

const EMAIL = "test@example.com";
const PASSWORD = "password123";

async function loginAndEnterWorkspace(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await page.fill("#login-email", EMAIL);
  await page.fill("#login-password", PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await expect(page).toHaveURL(/\/$/);
  if (await page.getByText("Pilih Workspace").isVisible().catch(() => false)) {
    await page.locator("button", { hasText: "Tim Kreatif" }).first().click();
  }
}

test.describe("M1 — registry & dashboard", () => {
  test("connect account → create agent → version → publish → bind → dashboard KPI", async ({ page }) => {
    await loginAndEnterWorkspace(page);

    // --- connect mock account ---
    await page.goto("/accounts");
    await page.getByRole("button", { name: /Hubungkan Akun/ }).click();
    await page.fill("#acc-label", `QA Account ${Date.now()}`);
    await page.fill("#acc-cred", "mock-cookie-value-1234567890");
    await page.getByRole("button", { name: /^Hubungkan$/ }).click();
    await expect(page.getByText("connected", { exact: false }).first()).toBeVisible();

    // --- create agent ---
    await page.goto(`/agents?new=1`);
    await page.fill("#agent-name", "QA Manager");
    await page.fill("#agent-slug", `qa-manager-${Date.now()}`);
    await page.fill("#agent-role", "Coordinator");
    await page.getByRole("button", { name: /^Simpan$/ }).click();
    await expect(page.getByText("QA Manager").first()).toBeVisible();

    // --- create version ---
    await page.getByRole("button", { name: /Versi/ }).first().click();
    await page.fill("#version-persona", "Manager");
    await page.fill("#version-instruction", "Kamu adalah coordinator yang mendelegasikan tugas.");
    await page.getByRole("button", { name: /Buat Versi/ }).click();

    // --- publish ---
    await page.getByRole("button", { name: /^Publish$/ }).first().click();
    await expect(page.getByText("ready", { exact: false }).first()).toBeVisible();

    // --- bind account as primary ---
    await page.getByRole("button", { name: /Akun/ }).first().click();
    await page.locator("select[aria-label^='Role binding']").first().selectOption("primary");
    await page.getByRole("button", { name: /Simpan Binding/ }).click();

    // --- dashboard KPI reflects registry ---
    await page.goto("/");
    await expect(page.getByText("Agent Aktif")).toBeVisible();
    await expect(page.getByText("QA Manager")).toBeVisible();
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
    const connectBody = await connect.text();
    expect(connectBody).not.toContain(secret);

    const list = await request.get("/api/v1/accounts", { headers: wsHeaders });
    const listBody = await list.text();
    expect(listBody).not.toContain(secret);
    expect(listBody.toLowerCase()).not.toContain("encrypted_ciphertext");
  });
});