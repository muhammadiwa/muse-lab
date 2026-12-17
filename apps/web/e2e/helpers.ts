import type { Page } from "@playwright/test";

export const TEST_EMAIL = "test@example.com";
export const TEST_PASSWORD = "password123";

// Ensures the fixed test user exists (idempotent): registers it and ignores
// the conflict when it already exists, so specs run on a fresh or reused DB.
export async function ensureUser(page: Page): Promise<void> {
  await page.request.post("/api/v1/auth/register", {
    data: { email: TEST_EMAIL, display_name: "Test User", password: TEST_PASSWORD },
  });
}

// The Tambah Akun form is cookie-only: it posts just { credential } and the
// backend defaults to the real "muse" provider, which validates against
// muse.ai. E2E must never send a fake cookie there, so rewrite the
// connect request to the deterministic mock provider; the rest of the flow
// (UI, API, DB, lifecycle) runs for real. Account name/email then come from
// the provider ("Akun mock"), not from a form field.
export async function routeConnectToMockProvider(page: Page): Promise<void> {
  await page.route("**/api/v1/accounts/connect", async (route) => {
    const body = (route.request().postDataJSON() ?? {}) as Record<string, unknown>;
    await route.continue({
      postData: JSON.stringify({ ...body, provider_key: "mock" }),
    });
  });
}

export async function login(page: Page): Promise<void> {
  await ensureUser(page);
  await page.goto("/login");
  await page.fill("#login-email", TEST_EMAIL);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 10000 });
}