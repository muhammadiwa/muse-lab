import { chromium } from "@playwright/test";

const [,, path, out] = process.argv;
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1100 } });
await page.goto("http://localhost:5173/login");
await page.fill("#login-email", "test@example.com");
await page.fill("#login-password", "password123");
await page.getByRole("button", { name: /^Masuk$/ }).click();
await page.waitForURL(/\/$/, { timeout: 10000 });
await page.goto(`http://localhost:5173${path}`);
await page.waitForTimeout(1200);
await page.screenshot({ path: out, fullPage: true });
await browser.close();
console.log("saved", out);