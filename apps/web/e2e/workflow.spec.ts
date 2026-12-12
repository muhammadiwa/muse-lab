import { mkdirSync } from "node:fs";
import path from "node:path";
import { test, expect } from "@playwright/test";
import { login } from "./helpers";

const SHOTS_DIR = path.join(process.cwd(), "..", "..", ".gotmp", "e2e-shots");

async function shot(page: import("@playwright/test").Page, name: string): Promise<void> {
  mkdirSync(SHOTS_DIR, { recursive: true });
  await page.screenshot({ path: path.join(SHOTS_DIR, name), fullPage: true });
}

test("workflow create, builder step, validate, publish, and run queue", async ({ page }) => {
  test.setTimeout(180_000);
  const consoleErrors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => consoleErrors.push(err.message));

  await login(page);
  const name = `E2E Workflow ${Date.now()}`;

  await page.goto("/workflows");
  await expect(page.getByRole("heading", { name: "Workflow & Automation" })).toBeVisible();
  await page.getByRole("button", { name: "Tambah Workflow" }).first().click();
  await page.getByLabel("Nama Workflow").fill(name);
  await page.getByLabel("Deskripsi").fill("Dibuat oleh E2E workflow spec.");
  await page.getByRole("button", { name: "Buat Workflow" }).click();

  await page.waitForURL(/\/workflows\/[0-9a-f-]{36}$/);
  await expect(page.getByRole("heading", { name })).toBeVisible();
  await expect(page.getByText("Builder Langkah")).toBeVisible();
  await shot(page, "workflow-detail-empty.png");

  // Add a notify step between Mulai and Selesai.
  await page.getByLabel("Tipe langkah baru").selectOption("notify");
  await page.getByRole("button", { name: "Tambah Langkah" }).click();
  await expect(page.getByText("notify_1").first()).toBeVisible();
  await shot(page, "workflow-detail-step.png");

  await page.getByRole("button", { name: "Validasi" }).click();
  await expect(page.getByText("Definisi valid.")).toBeVisible({ timeout: 15000 });

  await page.getByRole("button", { name: "Publish" }).click();
  await expect(page.getByText(/Workflow berhasil dipublish/)).toBeVisible({ timeout: 15000 });
  await expect(page.getByText("Published").first()).toBeVisible();

  await page.getByRole("button", { name: /Jalankan/ }).click();
  await expect(page.getByText(/masuk antrean/)).toBeVisible({ timeout: 15000 });
  // The workflow engine claims the run and executes it to completion.
  await expect(page.getByText("Succeeded").first()).toBeVisible({ timeout: 30000 });
  await page.getByRole("button", { name: "Detail" }).first().click();
  await expect(page.getByText("notify_1").last()).toBeVisible();
  await shot(page, "workflow-run-succeeded.png");

  await page.goto("/workflows");
  await expect(page.getByRole("heading", { name: "Workflow & Automation" })).toBeVisible();
  await expect(page.getByText(name).first()).toBeVisible({ timeout: 15000 });
  await shot(page, "workflow-list.png");

  const relevant = consoleErrors.filter((e) => !/favicon|404/.test(e));
  expect(relevant, `console errors: ${relevant.join(" | ")}`).toEqual([]);
});
