import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// n8n-class builder UX against the isolated stack: pan/zoom-to-cursor,
// minimap, fit-view, searchable node picker (incl. "+" on a node port),
// multi-select + duplicate + delete, undo/redo, inline rename, per-node
// run status, and the execution-data inspector fed by a real run.
const suffix = Date.now().toString(36);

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

async function seedAgent(page: Page): Promise<string> {
  const acc = await apiCall(page, "POST", "/accounts/connect", {
    provider_key: "mock",
    credential: `n8n-e2e-${suffix}`,
  });
  expect(acc.status, JSON.stringify(acc.json)).toBe(201);
  const agent = await apiCall(page, "POST", "/agents", {
    slug: `n8n-agent-${suffix}`,
    display_name: `Agent n8n ${suffix}`,
  });
  expect(agent.status, JSON.stringify(agent.json)).toBe(201);
  const agentId = (agent.json as { id: string }).id;
  const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
    persona_name: "Persona n8n",
    system_instruction: "Kamu agent uji builder n8n.",
    provider_key: "mock",
  });
  expect(ver.status, JSON.stringify(ver.json)).toBe(201);
  const bind = await apiCall(page, "PUT", `/agents/${agentId}/accounts`, {
    bindings: [{ account_id: (acc.json as { id: string }).id, role: "primary" }],
  });
  expect(bind.status, JSON.stringify(bind.json)).toBe(200);
  const publish = await apiCall(page, "POST", `/agents/${agentId}/publish`, {
    version_id: (ver.json as { id: string }).id,
  });
  expect(publish.status, JSON.stringify(publish.json)).toBe(200);
  return agentId;
}

test.describe("Workflow builder n8n-class", () => {
  test("pan/zoom/picker/multi-select/undo/data panel", async ({ page }) => {
    test.setTimeout(240_000);
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(msg.text());
    });
    page.on("pageerror", (err) => consoleErrors.push(err.message));

    await login(page);
    const agentId = await seedAgent(page);

    const wf = await apiCall(page, "POST", "/workflows", {
      slug: `n8n-${suffix}`,
      name: `Workflow n8n ${suffix}`,
      steps: [
        {
          step_key: "riset", name: "Riset", kind: "agent", agent_id: agentId,
          prompt_template: "Riset topik: {{input}}", depends_on: [],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
        {
          step_key: "ringkas", name: "Ringkas", kind: "agent", agent_id: agentId,
          prompt_template: "Ringkas: {{previous_result}}", depends_on: ["riset"],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
      ],
    });
    expect(wf.status, JSON.stringify(wf.json)).toBe(201);
    const workflowId = (wf.json as { id: string }).id;
    const publish = await apiCall(page, "POST", `/workflows/${workflowId}/publish`, {});
    expect(publish.status, JSON.stringify(publish.json)).toBe(200);

    // Real run so node status + data panel have genuine data.
    const runRes = await apiCall(page, "POST", `/workflows/${workflowId}/runs`, {
      input: { prompt: "uji builder n8n" },
    });
    expect(runRes.status, JSON.stringify(runRes.json)).toBe(201);
    const runId = (runRes.json as { id: string }).id;
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflow-runs/${runId}`);
      return (res.json as { status: string }).status;
    }, { timeout: 60000 }).toBe("succeeded");

    await page.setViewportSize({ width: 1600, height: 1100 });
    await page.goto(`/workflows/${workflowId}/builder`);
    await expect(page.getByText("Node Library")).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("canvas-minimap")).toBeVisible();
    await expect(page.getByTestId("canvas-node-riset")).toBeVisible();
    // Run status badge on the node, from the real run above.
    await expect(
      page.getByTestId("canvas-node-riset").locator('[data-node-run-status="succeeded"]'),
    ).toBeVisible({ timeout: 10000 });

    const canvas = page.getByTestId("workflow-canvas");
    const canvasBox = await canvas.boundingBox();
    expect(canvasBox).toBeTruthy();

    // --- Pan: drag empty background, pan offset must change ---
    const panBefore = Number(await canvas.getAttribute("data-pan-x"));
    await page.mouse.move(canvasBox!.x + 120, canvasBox!.y + 520);
    await page.mouse.down();
    await page.mouse.move(canvasBox!.x + 220, canvasBox!.y + 560, { steps: 10 });
    await page.mouse.up();
    await expect.poll(async () => Number(await canvas.getAttribute("data-pan-x")))
      .not.toBe(panBefore);

    // --- Zoom to cursor via mouse wheel ---
    const zoomBefore = Number(await canvas.getAttribute("data-zoom"));
    await page.mouse.move(canvasBox!.x + 400, canvasBox!.y + 300);
    await page.mouse.wheel(0, -600);
    await expect.poll(async () => Number(await canvas.getAttribute("data-zoom")))
      .toBeGreaterThan(zoomBefore);

    // --- Fit view resets framing ---
    await page.getByTestId("fit-view").click();
    await expect(page.getByTestId("canvas-node-ringkas")).toBeVisible();

    // --- Data panel: click node, Data tab shows real input/output ---
    await page.getByTestId("canvas-node-ringkas").click();
    await page.locator('[data-inspector-tab="data"]').click();
    const dataPanel = page.getByTestId("node-data-panel");
    await expect(dataPanel).toBeVisible();
    await expect(dataPanel.getByText("Input", { exact: true })).toBeVisible();
    await expect(dataPanel.getByText("Output", { exact: true })).toBeVisible();
    await expect(dataPanel).toContainText("succeeded");

    // --- Node picker from "+" on ringkas port: search + add approval ---
    await page.getByTestId("node-add-ringkas").click();
    await expect(page.getByTestId("node-picker")).toBeVisible();
    await page.getByTestId("node-picker-search").fill("approval");
    await page.locator('[data-picker-kind="approval"]').click();
    await expect(page.getByTestId("canvas-node-approval-gate")).toBeVisible({ timeout: 10000 });
    await expect(page.getByText("Belum disimpan")).toBeVisible();

    // --- Undo removes it, redo restores it ---
    await page.keyboard.press("Control+z");
    await expect(page.getByTestId("canvas-node-approval-gate")).toHaveCount(0);
    await page.keyboard.press("Control+Shift+z");
    await expect(page.getByTestId("canvas-node-approval-gate")).toBeVisible();

    // --- Multi-select (shift+click) + duplicate + delete ---
    await page.getByTestId("canvas-node-riset").click();
    await page.getByTestId("canvas-node-ringkas").click({ modifiers: ["Shift"] });
    await expect(page.getByText("2 node terpilih")).toBeVisible({ timeout: 10000 });
    await page.keyboard.press("Control+d");
    await expect(page.getByTestId("canvas-node-riset-copy")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("canvas-node-ringkas-copy")).toBeVisible();
    await page.keyboard.press("Delete");
    await expect(page.getByTestId("canvas-node-riset-copy")).toHaveCount(0);
    await expect(page.getByTestId("canvas-node-ringkas-copy")).toHaveCount(0);

    // --- Inline rename persists ---
    const newName = `Workflow n8n Renamed ${suffix}`;
    await page.getByTestId("workflow-name").click();
    await page.getByTestId("workflow-name-input").fill(newName);
    await page.keyboard.press("Enter");
    await expect(page.getByText("Nama workflow disimpan.")).toBeVisible({ timeout: 15000 });
    const renamed = await apiCall(page, "GET", `/workflows/${workflowId}`);
    expect((renamed.json as { name: string }).name).toBe(newName);

    // --- Empty state: backend requires >=1 step on create, so delete
    // the only node in the builder to reach the empty canvas ---
    const empty = await apiCall(page, "POST", "/workflows", {
      slug: `n8n-empty-${suffix}`,
      name: `Workflow Kosong ${suffix}`,
      steps: [{
        step_key: "satu", name: "Satu-satunya", kind: "agent", agent_id: agentId,
        prompt_template: "Halo", depends_on: [],
        timeout_seconds: 60, max_retry: 0, on_error: "stop",
      }],
    });
    expect(empty.status, JSON.stringify(empty.json)).toBe(201);
    await page.goto(`/workflows/${(empty.json as { id: string }).id}/builder`);
    await expect(page.getByTestId("canvas-node-satu")).toBeVisible({ timeout: 15000 });
    await page.getByTestId("canvas-node-satu").click();
    await page.keyboard.press("Delete");
    await expect(page.getByTestId("canvas-empty-state")).toBeVisible({ timeout: 15000 });
    await page.getByRole("button", { name: "Tambah Node Pertama" }).click();
    await expect(page.getByTestId("node-picker")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("node-picker")).toHaveCount(0);

    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });
});
