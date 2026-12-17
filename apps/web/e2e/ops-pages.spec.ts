import { test, expect } from "@playwright/test";
import { login } from "./helpers";

// Skills CRUD + Tasks/Approvals/Audit pages, exercised against the real
// isolated stack. Names carry a unique suffix so the spec is rerunnable
// on a reused test database.
const suffix = Date.now().toString(36);
const skillName = `Skill E2E ${suffix}`;
const skillSlug = `skill-e2e-${suffix}`;

test.describe("ops pages", () => {
  test("skills: create, activate, archive", async ({ page }) => {
    await login(page);
    await page.goto("/skills");
    await expect(page.getByRole("heading", { name: "Skills" })).toBeVisible();

    await page.getByRole("button", { name: "Buat Skill" }).first().click();
    await page.fill("#skill-name", skillName);
    // Slug auto-derives from the name; content ref is required by the API.
    await expect(page.locator("#skill-slug")).toHaveValue(skillSlug);
    await page.fill("#skill-description", "Skill dari e2e");
    await page.fill("#skill-content-ref", `skills/${skillSlug}.md`);
    await page.getByRole("button", { name: "Buat Skill" }).last().click();

    const row = page.locator("tr", { hasText: skillName });
    await expect(row).toBeVisible({ timeout: 10000 });
    await expect(row.getByText("Draft")).toBeVisible();

    // Edit: activate the skill.
    await row.getByRole("button", { name: "Edit skill" }).click();
    await page.selectOption("#skill-status", "active");
    await page.getByRole("button", { name: "Simpan Perubahan" }).click();
    await expect(row.getByText("Active")).toBeVisible({ timeout: 10000 });

    // Archive it again so reruns stay tidy. Archived skills are excluded
    // by the list endpoint, so the row disappears.
    await row.getByRole("button", { name: "Arsipkan skill" }).click();
    await page.getByRole("button", { name: "Arsipkan", exact: true }).click();
    await expect(row).toHaveCount(0, { timeout: 10000 });
  });

  test("tasks, approvals, audit pages render", async ({ page }) => {
    await login(page);

    await page.goto("/tasks");
    await expect(page.getByRole("heading", { name: "Tasks & Runs" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Buat Task" })).toBeVisible();

    await page.goto("/approvals");
    await expect(page.getByRole("heading", { name: "Persetujuan" })).toBeVisible();
    await expect(page.getByRole("button", { name: /Menunggu/ })).toBeVisible();

    // The skill flow above (or any earlier mutation) leaves audit rows;
    // at minimum the page and its filters must render.
    await page.goto("/audit");
    await expect(page.getByRole("heading", { name: "Logs & Audit" })).toBeVisible();
    await expect(page.getByLabel("Filter aksi")).toBeVisible();
    await page.selectOption('select[aria-label="Filter aksi"]', "skill.");
    await expect(
      page.locator("table").or(page.getByText("Tidak ada event audit")),
    ).toBeVisible({ timeout: 10000 });
  });
});
