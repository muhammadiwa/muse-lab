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

export async function login(page: Page): Promise<void> {
  await ensureUser(page);
  await page.goto("/login");
  await page.fill("#login-email", TEST_EMAIL);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 10000 });
}