import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// Stitch workflow screens (07 list, 07b execution, 07c builder) against
// the isolated stack: real trigger config, webhook fire, fan-out canvas,
// inspector tabs, and honest metric cards.
const suffix = Date.now().toString(36);
const agentSlug = `stitch-agent-${suffix}`;
const workflowName = `Workflow Stitch ${suffix}`;

async function apiCall(page: Page, method: string, path: string, body?: unknown) {
  return page.evaluate(
    async ({ method, path, body }) => {
      const token = sessionStorage.getItem("mcl:access-token");
      const ws = sessionStorage.getItem("mcl:workspace-id");
      const res = await fetch(`/api/v1${path}`, {
        method,
        headers: {
          "Content-Type": "application/json",
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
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

test.describe("Stitch workflow screens", () => {
  test("list, embedded builder, visual builder, webhook, execution detail", async ({ page }) => {
    test.setTimeout(180_000);
    await login(page);

    // Seed a runnable mock agent + fan-out workflow through the API.
    const acc = await apiCall(page, "POST", "/accounts/connect", {
      provider_key: "mock",
      credential: `stitch-e2e-${suffix}`,
    });
    expect(acc.status, JSON.stringify(acc.json)).toBe(201);
    const agent = await apiCall(page, "POST", "/agents", {
      slug: agentSlug,
      display_name: `Agent Stitch ${suffix}`,
    });
    expect(agent.status, JSON.stringify(agent.json)).toBe(201);
    const agentId = (agent.json as { id: string }).id;
    const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
      persona_name: "Persona Stitch",
      system_instruction: "Kamu agent uji Stitch.",
      provider_key: "mock",
    });
    expect(ver.status, JSON.stringify(ver.json)).toBe(201);
    const bind = await apiCall(page, "PUT", `/agents/${agentId}/accounts`, {
      bindings: [{ account_id: (acc.json as { id: string }).id, role: "primary" }],
    });
    expect(bind.status, JSON.stringify(bind.json)).toBe(200);
    const publishAgent = await apiCall(page, "POST", `/agents/${agentId}/publish`, {
      version_id: (ver.json as { id: string }).id,
    });
    expect(publishAgent.status, JSON.stringify(publishAgent.json)).toBe(200);

    const step = (step_key: string, name: string, depends_on: string[]) => ({
      step_key, name, kind: "agent", agent_id: agentId,
      prompt_template: `${name}: {{input}} {{previous_result}}`,
      depends_on, timeout_seconds: 60, max_retry: 1, on_error: "stop",
      output_artifact: `${step_key}.json`,
    });
    const wf = await apiCall(page, "POST", "/workflows", {
      slug: `stitch-${suffix}`,
      name: workflowName,
      description: "Fan-out uji Stitch",
      steps: [
        step("awal", "Awal", []),
        step("riset", "Riset", ["awal"]),
        step("ide", "Ide", ["awal"]),
        step("gabung", "Gabung", ["riset", "ide"]),
      ],
    });
    expect(wf.status, JSON.stringify(wf.json)).toBe(201);
    const workflowId = (wf.json as { id: string }).id;
    const publish = await apiCall(page, "POST", `/workflows/${workflowId}/publish`, {});
    expect(publish.status, JSON.stringify(publish.json)).toBe(200);

    // --- 07 list: template card, table columns, embedded builder ---
    await page.goto("/workflows");
    await expect(page.getByRole("heading", { name: "Workflow & Automasi" })).toBeVisible();
    await expect(page.getByText(/Workflow Aktif/)).toBeVisible();
    await expect(page.getByText("AI Multi-Agent Content Creation Pipeline")).toBeVisible();
    // Filter first: accumulated test workflows paginate the new row away.
    await page.getByPlaceholder(/Cari workflow/).fill(workflowName);
    const row = page.locator("tr", { hasText: workflowName });
    await expect(row).toBeVisible({ timeout: 10000 });
    await expect(row.getByText("Manual")).toBeVisible();
    await expect(row.getByText("Aktif")).toBeVisible();
    await row.click();
    await expect(page.getByText(`Builder: ${workflowName}`)).toBeVisible();
    await expect(page.getByText("Node Library", { exact: true })).toBeVisible();
    await expect(page.getByText("Execution Logs")).toBeVisible();
    await page.getByRole("button", { name: "Validate" }).click();
    await expect(page.getByText("Validated")).toBeVisible({ timeout: 10000 });

    // --- 07c visual builder: canvas, inspector tabs, zoom ---
    await row.getByRole("link", { name: "Builder" }).click();
    await expect(page.getByRole("heading", { name: workflowName })).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Node Library")).toBeVisible();
    await expect(page.getByText("Triggers", { exact: true })).toBeVisible();
    await expect(page.getByText("Agents & MCP", { exact: true })).toBeVisible();
    await expect(page.getByText("Logic & Gate", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: /02\. Riset/ })).toBeVisible();
    await expect(page.getByRole("button", { name: /03\. Ide/ })).toBeVisible();
    await expect(page.getByText("Node Inspector", { exact: true })).toBeVisible();
    await page.getByRole("tab", { name: "Data Map" }).click();
    await expect(page.getByText("Variabel template")).toBeVisible();
    await page.getByRole("tab", { name: "Error" }).click();
    await expect(page.getByText("On-Error Behavior")).toBeVisible();
    await page.getByRole("tab", { name: "Params" }).click();
    await expect(page.getByText("Assigned Account")).toBeVisible();
    await page.getByRole("button", { name: "Perbesar canvas" }).click();
    await expect(page.getByRole("button", { name: "Execute Workflow" })).toBeVisible();

    // --- Webhook trigger via inspector, secret shown once, then fire it ---
    await page.getByRole("button", { name: "Webhook", exact: true }).click();
    await expect(page.getByText("Jenis Trigger")).toBeVisible();
    await page.selectOption(`#trigger-type-${workflowId}`, "webhook");
    await page.getByRole("button", { name: "Simpan Trigger" }).click();
    await expect(page.getByText(/Secret baru/)).toBeVisible({ timeout: 10000 });
    const secret = (await page.locator("code").first().innerText()).trim();
    expect(secret.startsWith("whsec_")).toBeTruthy();

    const fired = await page.request.post(`/api/v1/hooks/workflows/${workflowId}`, {
      headers: { "X-Webhook-Secret": secret },
      data: { prompt: "dari e2e webhook" },
    });
    expect(fired.status()).toBe(202);
    const firedJson = (await fired.json()) as { run_id: string };

    // Wrong secret must not run anything.
    const rejected = await page.request.post(`/api/v1/hooks/workflows/${workflowId}`, {
      headers: { "X-Webhook-Secret": "whsec_salah" },
      data: { prompt: "tidak boleh jalan" },
    });
    expect(rejected.status()).toBe(404);

    // --- 07b execution detail: honest metrics, timeline, output ---
    await page.goto(`/workflows/${workflowId}/runs/${firedJson.run_id}`);
    await expect(page.getByRole("heading", { name: /Execution #/ })).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Execution ID")).toBeVisible();
    await expect(page.getByText("Total Duration")).toBeVisible();
    await expect(page.getByText("Total Tokens")).toBeVisible();
    // Mock provider reports no tokens: the card must show the honest dash.
    await expect(page.getByText("Provider tidak melaporkan token")).toBeVisible();
    await expect(page.getByText(/0 calls · 0 errors/)).toBeVisible();
    await expect(page.getByText("Node Execution Timeline")).toBeVisible();
    await expect(page.getByText("Webhook payload validated")).toBeVisible();
    await expect(page.getByText(/Success/)).toBeVisible({ timeout: 60000 });
    await expect(page.getByRole("button", { name: "Retry Execution" })).toBeEnabled();

    // --- Schedule trigger shows Cron label + Terjadwal in the list ---
    const sched = await apiCall(page, "PUT", `/workflows/${workflowId}/trigger`, {
      type: "schedule", schedule_kind: "daily", schedule_time: "07:00",
      schedule_timezone: "Asia/Jakarta",
    });
    expect(sched.status, JSON.stringify(sched.json)).toBe(200);
    await page.goto("/workflows");
    await page.getByPlaceholder(/Cari workflow/).fill(workflowName);
    const schedRow = page.locator("tr", { hasText: workflowName });
    await expect(schedRow.getByText("Cron · Harian 07:00")).toBeVisible({ timeout: 10000 });
    await expect(schedRow.getByText("Terjadwal")).toBeVisible();
    // Success rate from the real webhook run.
    await expect(schedRow.getByText("100,0%")).toBeVisible();
  });
});
