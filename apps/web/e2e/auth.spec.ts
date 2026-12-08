import { test, expect, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";

const SHOT_DIR = path.resolve(process.cwd(), "../../docs/qa/auth");
fs.mkdirSync(SHOT_DIR, { recursive: true });

const CARD = "div.rounded-card";
const SLOT = "div.rounded-card > div.overflow-y-auto";

async function cardBox(page: Page) {
  return await page.locator(CARD).boundingBox();
}

async function slotMetrics(page: Page) {
  return await page.locator(SLOT).evaluate((el) => ({
    scrollHeight: el.scrollHeight,
    clientHeight: el.clientHeight,
  }));
}

test.describe("auth shell consistency", () => {
  for (const vp of [
    { width: 1440, height: 900 },
    { width: 1366, height: 768 },
  ]) {
    test(`login & register identical card @ ${vp.width}x${vp.height}`, async ({ page }) => {
      await page.setViewportSize(vp);

      await page.goto("/login");
      await page.waitForSelector(CARD);
      const loginBox = await cardBox(page);
      const loginSlot = await slotMetrics(page);
      expect(loginSlot.scrollHeight).toBeLessThanOrEqual(loginSlot.clientHeight + 1);
      await expect(page.getByRole("button", { name: /Masuk/ })).toBeInViewport();

      await page.goto("/register");
      await page.waitForSelector(CARD);
      const regBox = await cardBox(page);
      const regSlot = await slotMetrics(page);

      expect(regBox).toEqual(loginBox);
      expect(regSlot.scrollHeight).toBeLessThanOrEqual(regSlot.clientHeight + 1);
      await expect(page.getByRole("button", { name: /Daftar Sekarang/ })).toBeInViewport();
      await expect(page.getByText("Sudah punya akun?")).toBeInViewport();

      if (vp.width === 1440) {
        await page.waitForTimeout(650);
        await page.screenshot({ path: path.join(SHOT_DIR, "register-1440x900.png") });
        await page.goto("/login");
        await page.waitForSelector(CARD);
        await page.waitForTimeout(650);
        await page.screenshot({ path: path.join(SHOT_DIR, "login-1440x900.png") });
      }
    });
  }

  for (const vp of [
    { width: 390, height: 844 },
    { width: 375, height: 812 },
  ]) {
    test(`mobile fit & no horizontal overflow @ ${vp.width}x${vp.height}`, async ({ page }) => {
      await page.setViewportSize(vp);
      await page.goto("/register");
      await page.waitForSelector(CARD);
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth,
      );
      expect(overflow).toBeLessThanOrEqual(0);
      await expect(page.getByRole("button", { name: /Daftar Sekarang/ })).toBeInViewport();
      await page.waitForTimeout(650);
      await page.screenshot({ path: path.join(SHOT_DIR, `register-${vp.width}x${vp.height}.png`) });
    });
  }

  test("short viewport allows controlled internal scroll", async ({ page }) => {
    await page.setViewportSize({ width: 812, height: 375 });
    await page.goto("/register");
    await page.waitForSelector(CARD);
    const slot = page.locator(SLOT);
    await slot.evaluate((el) => el.scrollTo(0, el.scrollHeight));
    await expect(page.getByRole("button", { name: /Daftar Sekarang/ })).toBeInViewport();
  });
});

test.describe("auth functionality", () => {
  test("register then login end-to-end", async ({ page }) => {
    const email = `qa-${Date.now()}@example.com`;
    await page.goto("/register");
    await page.fill("#register-name", "QA User");
    await page.fill("#register-email", email);
    await page.fill("#register-password", "password123");
    await page.fill("#register-confirm", "password123");
    await page.check("#agree");
    await page.getByRole("button", { name: /Daftar Sekarang/ }).click();
    await expect(page).toHaveURL(/\/login/);

    await page.fill("#login-email", email);
    await page.fill("#login-password", "password123");
    await page.getByRole("button", { name: /^Masuk$/ }).click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByText("Selamat datang di Muse Creative Lab", { exact: false })).toBeVisible();
  });

  test("password toggle and confirm validation", async ({ page }) => {
    await page.goto("/register");
    await page.fill("#register-password", "password123");
    const toggle = page.getByRole("button", { name: "Tampilkan password" }).first();
    await toggle.click();
    await expect(page.locator("#register-password")).toHaveAttribute("type", "text");

    await page.fill("#register-name", "QA");
    await page.fill("#register-email", `qa-x-${Date.now()}@example.com`);
    await page.fill("#register-confirm", "different123");
    await page.check("#agree");
    await page.getByRole("button", { name: /Daftar Sekarang/ }).click();
    await expect(page.getByRole("alert")).toContainText("Konfirmasi password tidak sama");
  });

  test("forgot password and terms navigation", async ({ page }) => {
    await page.goto("/login");
    await page.getByRole("link", { name: "Lupa password?" }).click();
    await expect(page).toHaveURL(/\/forgot-password/);
    await page.goto("/register");
    await page.getByRole("link", { name: "Syarat Layanan" }).click();
    await expect(page).toHaveURL(/\/terms/);
  });
});