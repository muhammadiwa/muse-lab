import { test, expect } from "@playwright/test";

const EMAIL = "test@example.com";
const PASSWORD = "password123";

async function login(page: import("@playwright/test").Page) {
  await page.goto("/login");
  await page.fill("#login-email", EMAIL);
  await page.fill("#login-password", PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await expect(page).toHaveURL(/\/$/);
}

test.describe("Multi Account â€” FE/BE sync", () => {
  test("connect â†’ reconnect â†’ rotate â†’ unlink lifecycle", async ({ page }) => {
    page.on("dialog", (d) => d.accept());
    await login(page);
    await page.goto("/accounts");

    const name = `Sync ${Date.now()}`;
    await page.getByRole("button", { name: /Tambah Akun Muse/ }).click();
    await page.fill("#acc-label", name);
    await page.fill("#acc-cred", `initial-credential-${Date.now()}`);
    await page.getByRole("button", { name: /^Hubungkan$/ }).click();

    // row appears with connected status
    const row = page.locator("tr", { hasText: name }).first();
    await expect(row).toBeVisible();
    await expect(row.getByText("connected", { exact: false })).toBeVisible();

    // reconnect via row action
    await row.getByRole("button", { name: "Reconnect" }).click();
    await expect(row.getByText("connected", { exact: false })).toBeVisible();

    // open detail + rotate credential
    await row.click();
    await page.getByRole("button", { name: "Sesi OAuth" }).click();
    await page.getByRole("button", { name: /Rotasi Kredensial/ }).click();
    await page.fill("#rot-cred", `rotated-credential-${Date.now()}`);
    await page.getByRole("button", { name: /^Rotasi$/ }).click();
    await expect(page.getByText("rotated-credential", { exact: false })).toHaveCount(0); // never shown in UI

    // unlink revokes credential + sets disconnected (record kept as tombstone)
    await page.getByRole("button", { name: /Putuskan/ }).first().click();
    await expect(row.getByText("disconnected", { exact: false })).toBeVisible();
  });

  test("usage & bindings endpoints respond", async ({ request }) => {
    const loginRes = await request.post("/api/v1/auth/login", { data: { email: EMAIL, password: PASSWORD } });
    const { access_token } = await loginRes.json();
    const headers = { Authorization: `Bearer ${access_token}` };
    const ws = await (await request.get("/api/v1/workspaces", { headers })).json();
    const h = { ...headers, "X-Workspace-ID": ws.workspaces[0].id };

    const conn = await request.post("/api/v1/accounts/connect", { headers: h, data: { provider_key: "mock", label: `EP ${Date.now()}`, credential: `ep-credential-${Date.now()}` } });
    expect(conn.ok()).toBeTruthy();
    const acc = await conn.json();

    const usage = await request.get(`/api/v1/accounts/${acc.id}/usage`, { headers: h });
    expect(usage.ok()).toBeTruthy();
    const usageBody = await usage.json();
    expect(usageBody.account_id).toBe(acc.id);

    const bindings = await request.get(`/api/v1/accounts/${acc.id}/bindings`, { headers: h });
    expect(bindings.ok()).toBeTruthy();
    expect((await bindings.json()).bindings).toEqual([]);

    const rec = await request.post(`/api/v1/accounts/${acc.id}/reconnect`, { headers: h });
    expect(rec.ok()).toBeTruthy();

    const disc = await request.post(`/api/v1/accounts/${acc.id}/disconnect`, { headers: h });
    expect(disc.ok()).toBeTruthy();
  });
});
