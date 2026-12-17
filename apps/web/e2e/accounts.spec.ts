import { test, expect } from "@playwright/test";
import { login, routeConnectToMockProvider, TEST_EMAIL, TEST_PASSWORD } from "./helpers";

test.describe("Multi Account — FE/BE sync", () => {
  test("connect â†’ reconnect â†’ rotate â†’ unlink lifecycle", async ({ page }) => {
    page.on("dialog", (d) => d.accept());
    await routeConnectToMockProvider(page);
    await login(page);
    await page.goto("/accounts");

    // Cookie-only form: no label field, name/email come from the provider.
    await page.getByRole("button", { name: /Tambah Akun$/ }).click();
    await page.fill("#acc-cred", `initial-credential-${Date.now()}`);
    await page.getByRole("button", { name: /^Hubungkan$/ }).click();

    // Accounts list is newest-first, so the first row is the one just
    // connected (its label is provider-derived, not chosen in the form).
    const row = page.locator("tbody tr").first();
    await expect(row).toBeVisible();
    await expect(row.getByText("connected", { exact: false })).toBeVisible();

    // Reconnect via row action opens the Sambungkan Ulang modal; submitting
    // it empty revalidates the stored credential.
    await row.getByRole("button", { name: "Reconnect" }).click();
    await page.getByRole("button", { name: /^Sambungkan Ulang$/ }).click();
    await expect(page.locator("#rec-cred")).toBeHidden();
    await expect(row.getByText("connected", { exact: false })).toBeVisible();

    // Detail session tab, then rotate the credential through the same
    // reconnect modal (a new cookie replaces the stored one).
    await row.click();
    await page.getByRole("button", { name: "Sesi & Kredensial" }).click();
    await expect(page.getByText(/Metode:/)).toBeVisible();
    await row.getByRole("button", { name: "Reconnect" }).click();
    await page.fill("#rec-cred", `rotated-credential-${Date.now()}`);
    await page.getByRole("button", { name: /^Sambungkan Ulang$/ }).click();
    await expect(page.locator("#rec-cred")).toBeHidden();
    await expect(page.getByText("rotated-credential", { exact: false })).toHaveCount(0); // never shown in UI
    await expect(row.getByText("connected", { exact: false })).toBeVisible();

    // unlink revokes credential + sets disconnected (record kept as tombstone)
    await page.getByRole("button", { name: /^Putuskan$/ }).click();
    await expect(row.getByText("disconnected", { exact: false })).toBeVisible();
  });

  test("usage & bindings endpoints respond", async ({ request }) => {
    await request.post("/api/v1/auth/register", {
      data: { email: TEST_EMAIL, display_name: "Test User", password: TEST_PASSWORD },
    });
    const loginRes = await request.post("/api/v1/auth/login", { data: { email: TEST_EMAIL, password: TEST_PASSWORD } });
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
