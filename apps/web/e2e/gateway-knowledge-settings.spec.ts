import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// Gateway / Knowledge / Settings (Stitch 04/08/08b/10) against the real
// isolated stack. Unique suffix keeps the spec rerunnable on a reused DB.
// The revoke-sessions test runs last in this file: it logs the shared
// test user out everywhere, then proves a fresh login still works.
const suffix = Date.now().toString(36);
const sourceName = `SOP Failover E2E ${suffix}`;
const phrase = `zebraungu${suffix}`;

function watchConsole(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(String(err)));
  return errors;
}

test.describe("gateway knowledge settings", () => {
  test("gateway: metrics, architecture, tabs, policy panel", async ({ page }) => {
    const errors = watchConsole(page);
    await login(page);
    await page.goto("/gateway");
    await expect(page.getByRole("heading", { name: "Muse Gateway" })).toBeVisible();
    await expect(page.getByText("Agent Terhubung")).toBeVisible();
    await expect(page.getByText("Invokasi MCP (24j)")).toBeVisible();
    await expect(page.getByText("Arsitektur Orkestrasi & Routing")).toBeVisible();
    await expect(page.getByText("Agent Mesh (A2A Room)")).toBeVisible();
    await expect(page.getByText("Policy Gateway Aktif")).toBeVisible();
    await expect(page.getByText("Deny-by-default tool MCP")).toBeVisible();
    await expect(page.getByText(/Segera|ComingSoon/)).toHaveCount(0);

    await page.getByRole("tab", { name: "Agent Registry" }).click();
    await expect(page.getByRole("columnheader", { name: "Heartbeat" })).toBeVisible();
    await page.getByRole("tab", { name: "Sessions" }).click();
    await expect(page.getByRole("columnheader", { name: "Terakhir Diperbarui" })).toBeVisible();
    await page.getByRole("tab", { name: "MCP Connections" }).click();
    await expect(page.getByRole("columnheader", { name: "Latensi Rata-rata" })).toBeVisible();
    await page.getByRole("tab", { name: "Policy Gateway" }).click();
    await expect(page.getByText("Egress guard")).toBeVisible();
    expect(errors).toEqual([]);
  });

  test("knowledge: create, test query, detail, re-index, archive", async ({ page }) => {
    const errors = watchConsole(page);
    await login(page);
    await page.goto("/knowledge");
    await expect(page.getByRole("heading", { name: "Knowledge & Skill Base" })).toBeVisible();
    await expect(page.getByText("Indexed Chunks")).toBeVisible();
    await expect(page.getByText(/Pencarian teks \(full-text\)/).first()).toBeVisible();

    await page.getByRole("button", { name: "Tambah Knowledge" }).click();
    await page.fill("#kb-name", sourceName);
    await page.selectOption("#kb-type", "sop");
    await page.fill("#kb-desc", "Sumber dari e2e gateway-knowledge-settings");
    await page.fill(
      "#kb-content",
      `# Failover\n\nKetika kuota akun mencapai ambang, kode ${phrase} dipakai untuk ` +
        "mengalihkan task baru ke akun standby tanpa memutus sesi room aktif.\n\n" +
        "# Approval\n\nTool MCP destruktif wajib approval manual dari owner workspace.",
    );
    await page.getByRole("button", { name: "Simpan & Indeks" }).click();

    const row = page.locator("tr", { hasText: sourceName });
    await expect(row).toBeVisible({ timeout: 10000 });
    await expect(row.getByText("Indexed")).toBeVisible();
    await expect(row.getByText(/chunks/)).toBeVisible();

    // Inspector test query returns the chunk with a relevance score.
    await page.getByLabel("Query uji knowledge").fill(`kode ${phrase} failover kuota standby`);
    await page.getByRole("button", { name: "Test Query" }).click();
    await expect(page.getByText(/Score 0\.\d+/).first()).toBeVisible({ timeout: 10000 });
    await expect(page.getByText(new RegExp(phrase)).first()).toBeVisible();

    // Detail page: chunks, honest index label, test retrieval, re-index.
    await row.getByRole("button", { name: sourceName, exact: true }).click();
    await expect(page.getByRole("heading", { name: sourceName })).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Total Chunks")).toBeVisible();
    await expect(page.getByText("Full-text (PostgreSQL)")).toBeVisible();
    await expect(page.getByText("Query Hits (24j)")).toBeVisible();
    await page.getByLabel("Query uji retrieval sumber ini").fill(`approval manual destruktif ${phrase}`);
    await page.getByRole("button", { name: "Test Retrieval" }).click();
    await expect(page.getByText("Top Matched Chunks")).toBeVisible({ timeout: 10000 });
    await page.getByRole("button", { name: "Re-index Source" }).click();
    await expect(page.getByText("Sumber berhasil diindeks ulang.")).toBeVisible({ timeout: 10000 });

    // Archive from the list, then it only shows under Arsip.
    await page.goto("/knowledge");
    const row2 = page.locator("tr", { hasText: sourceName });
    await row2.getByRole("button", { name: `Arsipkan ${sourceName}` }).click();
    await expect(row2).toHaveCount(0, { timeout: 10000 });
    await page.getByRole("button", { name: "Arsip", exact: true }).click();
    await expect(page.locator("tr", { hasText: sourceName })).toBeVisible({ timeout: 10000 });
    expect(errors).toEqual([]);
  });

  test("settings: tabs, save timezone + policy, retention", async ({ page }) => {
    const errors = watchConsole(page);
    await login(page);
    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: "Pengaturan & Integrasi" })).toBeVisible();
    await expect(page.getByText("Informasi Workspace")).toBeVisible();
    await expect(page.getByText("Status Workspace")).toBeVisible();
    await expect(page.getByText("Aktif · Terkunci")).toBeVisible();

    // Change timezone + quota threshold and save; values must persist.
    const currentTz = await page.locator("#set-tz").inputValue();
    const nextTz = currentTz === "Asia/Makassar" ? "Asia/Jakarta" : "Asia/Makassar";
    await page.selectOption("#set-tz", nextTz);
    await page.fill("#set-quota-threshold", "75");
    await page.getByRole("button", { name: "Simpan Perubahan" }).click();
    await expect(page.getByText("Pengaturan tersimpan dan langsung berlaku.")).toBeVisible({ timeout: 10000 });
    await page.reload();
    await expect(page.locator("#set-tz")).toHaveValue(nextTz, { timeout: 10000 });
    await expect(page.locator("#set-quota-threshold")).toHaveValue("75");

    await page.getByRole("tab", { name: "Akun Muse" }).click();
    await expect(page.getByText("Akun Muse Terhubung")).toBeVisible();
    await page.getByRole("tab", { name: "Gateway" }).click();
    await expect(page.getByText("Keamanan & Kebijakan Gateway")).toBeVisible();
    await page.getByRole("tab", { name: "MCP" }).click();
    await expect(page.getByText("Kebijakan MCP")).toBeVisible();
    await page.getByRole("tab", { name: "Keamanan" }).click();
    await expect(page.getByText("Profil User")).toBeVisible();
    await expect(page.getByText(/Web Push \(VAPID\)/)).toBeVisible();
    await page.getByRole("button", { name: "Jalankan Retensi Sekarang" }).click();
    await expect(page.getByText(/Retensi dijalankan:/)).toBeVisible({ timeout: 10000 });
    expect(errors).toEqual([]);
  });

  test("settings: revoke sessions logs out, fresh login works", async ({ page }) => {
    await login(page);
    await page.goto("/settings");
    await expect(page.getByRole("heading", { name: "Pengaturan & Integrasi" })).toBeVisible();
    await page.getByRole("button", { name: "Revoke Sessions" }).first().click();
    await expect(page.getByText("Revoke semua sesi?")).toBeVisible();
    await page.getByRole("button", { name: "Ya, Revoke Semua Sesi" }).click();
    await page.waitForURL(/\/login$/, { timeout: 10000 });
    // Fresh login with the same credentials must succeed after revoke.
    await login(page);
    await page.goto("/gateway");
    await expect(page.getByRole("heading", { name: "Muse Gateway" })).toBeVisible({ timeout: 10000 });
  });
});
