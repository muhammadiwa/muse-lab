import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// M6 end-to-end: workflow create/publish/run/inspect, analytics,
// notifications from the real run, and backup export/import round-trip.
// Runs against the isolated stack (API :8081 + muse_lab_test).
const suffix = Date.now().toString(36);
const agentSlug = `m6-agent-${suffix}`;
const workflowName = `Workflow M6 ${suffix}`;

async function apiCall(page: Page, method: string, path: string, body?: unknown) {
  return page.evaluate(
    async ({ method, path, body }) => {
      const token = sessionStorage.getItem("mcl:access-token");
      const ws = sessionStorage.getItem("mcl:workspace-id");
      const res = await fetch(`/api/v1${path}`, {
        method,
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${token}`,
          ...(ws ? { "X-Workspace-ID": ws } : {}),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await res.text();
      let json: unknown = null;
      try { json = JSON.parse(text); } catch { /* keep null */ }
      return { status: res.status, json };
    },
    { method, path, body },
  );
}

async function seedMockAgent(page: Page): Promise<string> {
  const acc = await apiCall(page, "POST", "/accounts/connect", {
    provider_key: "mock",
    credential: `m6-e2e-${suffix}`,
  });
  expect(acc.status, JSON.stringify(acc.json)).toBe(201);
  const accountId = (acc.json as { id: string }).id;

  const agent = await apiCall(page, "POST", "/agents", {
    slug: agentSlug,
    display_name: `Agent M6 ${suffix}`,
  });
  expect(agent.status, JSON.stringify(agent.json)).toBe(201);
  const agentId = (agent.json as { id: string }).id;

  const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
    persona_name: "Persona M6",
    system_instruction: "Kamu agent uji M6.",
    provider_key: "mock",
  });
  expect(ver.status, JSON.stringify(ver.json)).toBe(201);
  const versionId = (ver.json as { id: string }).id;

  const bind = await apiCall(page, "PUT", `/agents/${agentId}/accounts`, {
    bindings: [{ account_id: accountId, role: "primary" }],
  });
  expect(bind.status, JSON.stringify(bind.json)).toBe(200);

  const publish = await apiCall(page, "POST", `/agents/${agentId}/publish`, { version_id: versionId });
  expect(publish.status, JSON.stringify(publish.json)).toBe(200);
  return agentId;
}

test.describe("M6 workflows/analytics/notifications/backup", () => {
  test("workflow lifecycle, analytics, notifications, backup round-trip", async ({ page }) => {
    // Workspace test terakumulasi besar: backup DR penuh (definisi+riwayat)
    // butuh waktu lebih dari timeout default.
    test.setTimeout(240_000);
    await login(page);
    await seedMockAgent(page);

    // --- Workflows: create via UI with two sequential steps ---
    await page.goto("/workflows");
    await expect(page.getByRole("heading", { name: "Workflow & Automasi" })).toBeVisible();
    await expect(page.getByText("Template Unggulan")).toBeVisible();
    await expect(page.getByRole("columnheader", { name: "Trigger" })).toBeVisible();
    await expect(page.getByRole("columnheader", { name: "Success Rate" })).toBeVisible();
    await page.getByRole("button", { name: "Buat Workflow" }).first().click();
    await page.fill("#wf-name", workflowName);
    await page.fill("#wf-step-name-0", "Riset");
    await page.selectOption("#wf-step-agent-0", { label: `Agent M6 ${suffix}` });
    await page.fill("#wf-step-prompt-0", "Riset topik: {{input}}");
    await page.getByRole("button", { name: "Tambah Step" }).click();
    await page.fill("#wf-step-name-1", "Ringkas");
    await page.selectOption("#wf-step-agent-1", { label: `Agent M6 ${suffix}` });
    await page.fill("#wf-step-prompt-1", "Ringkas: {{previous_result}}");
    await page.getByRole("button", { name: "Buat Workflow" }).last().click();

    // Filter first: accumulated test workflows paginate the new row away.
    await page.getByPlaceholder(/Cari workflow/).fill(workflowName);
    const row = page.locator("tr", { hasText: workflowName });
    await expect(row).toBeVisible({ timeout: 10000 });
    await expect(row.getByText("Draft")).toBeVisible();

    // Publish, then run.
    await row.getByRole("button", { name: "Publish workflow" }).click();
    await expect(row.getByText("Aktif")).toBeVisible({ timeout: 10000 });
    await row.getByRole("button", { name: "Jalankan workflow" }).click();
    await page.fill("#wf-run-input", "kopi tubruk e2e");
    await page.getByRole("button", { name: "Mulai Run" }).click();

    // Execution detail (07b): metric cards + timeline, run succeeds.
    await expect(page.getByRole("heading", { name: /Execution #/ })).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Node Execution Timeline")).toBeVisible();
    await expect(page.getByText("Total Tokens")).toBeVisible();
    await expect(page.getByText("MCP Tool Calls")).toBeVisible();
    await expect(page.getByText(/Success/)).toBeVisible({ timeout: 30000 });
    await page.getByRole("link", { name: /Kembali ke Workflow/ }).click();
    await expect(page.getByRole("heading", { name: "Workflow & Automasi" })).toBeVisible({ timeout: 10000 });

    // Detail: run reaches succeeded with both steps succeeded.
    await page.getByPlaceholder(/Cari workflow/).fill(workflowName);
    await page.locator("tr", { hasText: workflowName }).getByRole("link", { name: workflowName }).click();
    await expect(page.getByRole("heading", { name: workflowName })).toBeVisible();
    await expect(page.getByText("2/2 step sukses")).toBeVisible({ timeout: 30000 });
    await expect(page.locator("text=Succeeded").first()).toBeVisible();

    // Analytics by_agent dibatasi 20 teratas dan workspace test bersama
    // terakumulasi agent spec lain (maks ±7 run per agent). Jalankan
    // workflow ini beberapa kali lagi (2 step agent per run) agar agent
    // M6 pasti masuk 20 teratas, bukan tergantung riwayat DB test.
    let wfId: string | undefined;
    for (let pg = 1; pg <= 20 && !wfId; pg++) {
      const wfList = await apiCall(page, "GET", `/workflows?per_page=100&page=${pg}`);
      const body = wfList.json as {
        workflows: { id: string; name: string }[];
        pagination?: { total_pages: number };
      };
      wfId = body.workflows.find((w) => w.name === workflowName)?.id;
      if (pg >= (body.pagination?.total_pages ?? 1)) break;
    }
    expect(wfId, "workflow M6 ditemukan via API").toBeTruthy();
    for (let i = 0; i < 4; i++) {
      const r = await apiCall(page, "POST", `/workflows/${wfId}/runs`, {
        input: { prompt: "kopi tubruk e2e" },
      });
      expect(r.status, JSON.stringify(r.json)).toBeLessThan(300);
    }
    await expect
      .poll(
        async () => {
          const sum = await apiCall(page, "GET", "/analytics/summary?days=30");
          const rows = (sum.json as { runs: { by_agent: { agent_name: string; total: number }[] } })
            .runs.by_agent;
          return rows.find((a) => a.agent_name === `Agent M6 ${suffix}`)?.total ?? 0;
        },
        { timeout: 60_000, message: "agent M6 masuk by_agent analytics" },
      )
      .toBeGreaterThanOrEqual(10);

    // --- Analytics reflects the real runs ---
    await page.goto("/analytics");
    await expect(page.getByRole("heading", { name: "Analytics" })).toBeVisible();
    await expect(page.getByText("Run per Hari")).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Run per Agent")).toBeVisible();
    await expect(page.getByText(`Agent M6 ${suffix}`).filter({ visible: true }).first()).toBeVisible();

    // --- Notifications from the real events ---
    await page.goto("/notifications");
    await expect(page.getByRole("heading", { name: "Notifikasi" })).toBeVisible();
    await expect(page.getByText("Workflow selesai").first()).toBeVisible({ timeout: 10000 });
    await expect(page.getByText(/belum aktif|VAPID/)).toBeVisible();
    const markAll = page.getByRole("button", { name: /Tandai Semua Dibaca/ });
    if (await markAll.isVisible().catch(() => false)) {
      await markAll.click();
      await expect(page.getByText(/ditandai dibaca/)).toBeVisible({ timeout: 10000 });
    }

    // --- Backup export download + import round-trip ---
    await page.goto("/backup");
    await expect(page.getByRole("heading", { name: "Backup & Restore", exact: true })).toBeVisible();
    await page.fill("#backup-export-password", "password-e2e-backup");
    const downloadPromise = page.waitForEvent("download", { timeout: 30000 });
    await page.getByRole("button", { name: "Buat & Unduh Backup" }).click();
    const download = await downloadPromise;
    const downloadPath = await download.path();
    expect(downloadPath).toBeTruthy();
    await expect(page.getByText(/Backup terenkripsi diunduh/)).toBeVisible({ timeout: 10000 });

    await page.setInputFiles("#backup-import-file", downloadPath!);
    await page.fill("#backup-import-password", "password-e2e-backup");
    await page.getByRole("button", { name: "Pulihkan ke Workspace Ini" }).click();
    await expect(page.getByText("Laporan Restore")).toBeVisible({ timeout: 120000 });
    await expect(page.getByText(/Secret yang tidak diekspor/)).toBeVisible();
  });
});
