import { createHmac } from "node:crypto";
import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// Completed workflow nodes against the isolated stack: drag-and-drop
// canvas builder (library drop, node move persisted, port connect,
// edge delete), condition/branch + MCP node execution through the fake
// MCP server, and the GitHub HMAC trigger. No "Segera" labels anywhere.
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
    credential: `nodes-e2e-${suffix}`,
  });
  expect(acc.status, JSON.stringify(acc.json)).toBe(201);
  const agent = await apiCall(page, "POST", "/agents", {
    slug: `nodes-agent-${suffix}`,
    display_name: `Agent Nodes ${suffix}`,
  });
  expect(agent.status, JSON.stringify(agent.json)).toBe(201);
  const agentId = (agent.json as { id: string }).id;
  const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
    persona_name: "Persona Nodes",
    system_instruction: "Kamu agent uji node workflow.",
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

test.describe("Workflow nodes completion", () => {
  test("drag-drop builder, branch + MCP run, GitHub trigger", async ({ page }) => {
    test.setTimeout(240_000);
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(msg.text());
    });
    page.on("pageerror", (err) => consoleErrors.push(err.message));

    await login(page);
    const agentId = await seedAgent(page);

    // Register the fake MCP server + echo_text tool (enabled, low risk).
    const serverName = `nodes-fake-${suffix}`;
    const srv = await apiCall(page, "POST", "/mcp/servers", {
      name: serverName,
      transport: "streamable_http",
      endpoint: "http://127.0.0.1:8791/mcp",
      timeout_ms: 10000,
      egress_policy: { allow_local: true },
    });
    expect(srv.status, JSON.stringify(srv.json)).toBe(201);
    const serverId = (srv.json as { id: string }).id;
    const tool = await apiCall(page, "POST", `/mcp/servers/${serverId}/tools`, {
      tool_name: "echo_text",
      description: "Echo teks uji",
      risk_level: "low",
      input_schema: {
        type: "object",
        properties: { text: { type: "string" } },
        required: ["text"],
      },
    });
    expect(tool.status, JSON.stringify(tool.json)).toBe(201);
    const enable = await apiCall(page, "PATCH", `/mcp/tools/${(tool.json as { id: string }).id}`, {
      enabled: true,
    });
    expect(enable.status, JSON.stringify(enable.json)).toBe(200);

    // Bind the tool to the agent's policy (new published version): MCP
    // nodes execute under the owning agent's tool binding.
    const toolId = (tool.json as { id: string }).id;
    const ver2 = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
      persona_name: "Persona Nodes",
      system_instruction: "Kamu agent uji node workflow.",
      provider_key: "mock",
    });
    expect(ver2.status, JSON.stringify(ver2.json)).toBe(201);
    const ver2Id = (ver2.json as { id: string }).id;
    const bindTool = await apiCall(page, "PUT", `/agents/${agentId}/tools`, {
      version_id: ver2Id,
      tools: [{ tool_id: toolId, approval_mode: "never", enabled: true }],
    });
    expect(bindTool.status, JSON.stringify(bindTool.json)).toBe(200);
    const publish2 = await apiCall(page, "POST", `/agents/${agentId}/publish`, { version_id: ver2Id });
    expect(publish2.status, JSON.stringify(publish2.json)).toBe(200);

    // Workflow: agent -> condition -> true/false branches, plus MCP node.
    const wf = await apiCall(page, "POST", "/workflows", {
      slug: `nodes-${suffix}`,
      name: `Workflow Nodes ${suffix}`,
      steps: [
        {
          step_key: "cek", name: "Cek QA", kind: "agent", agent_id: agentId,
          prompt_template: "Hasil QA: LULUS", depends_on: [],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
        {
          step_key: "kondisi", name: "QA Lulus?", kind: "condition",
          prompt_template: "", depends_on: ["cek"],
          config: { source_step: "cek", operator: "contains", value: "lulus" },
        },
        {
          step_key: "terbit", name: "Terbit", kind: "agent", agent_id: agentId,
          prompt_template: "Terbitkan", depends_on: ["kondisi"],
          config: { branch_of: "kondisi", branch: "true" },
        },
        {
          step_key: "perbaiki", name: "Perbaiki", kind: "agent", agent_id: agentId,
          prompt_template: "Perbaiki", depends_on: ["kondisi"],
          config: { branch_of: "kondisi", branch: "false" },
        },
        {
          step_key: "echo", name: "Echo MCP", kind: "mcp", agent_id: agentId,
          prompt_template: "", depends_on: ["terbit"],
          config: {
            server_name: serverName, tool_name: "echo_text",
            arguments: { text: "{{step.cek.result}}" },
          },
        },
      ],
    });
    expect(wf.status, JSON.stringify(wf.json)).toBe(201);
    const workflowId = (wf.json as { id: string }).id;
    const publish = await apiCall(page, "POST", `/workflows/${workflowId}/publish`, {});
    expect(publish.status, JSON.stringify(publish.json)).toBe(200);

    // --- Visual builder: no Segera, drag-drop, move, connect, delete edge
    await page.setViewportSize({ width: 1600, height: 1100 });
    await page.goto(`/workflows/${workflowId}/builder`);
    await expect(page.getByText("Node Library")).toBeVisible({ timeout: 15000 });
    await expect(page.getByText("Segera", { exact: true })).toHaveCount(0);
    await expect(page.getByTestId("canvas-node-cek")).toBeVisible();

    // HTML5 drag from library (Platform Adapter) onto the canvas.
    await page.evaluate(() => {
      const item = document.querySelector('[data-node-kind="adapter"]') as HTMLElement;
      const canvas = document.querySelector('[data-testid="workflow-canvas"]') as HTMLElement;
      const dt = new DataTransfer();
      item.dispatchEvent(new DragEvent("dragstart", { bubbles: true, dataTransfer: dt }));
      const rect = canvas.getBoundingClientRect();
      const opts = {
        bubbles: true, cancelable: true, dataTransfer: dt,
        clientX: rect.left + 190, clientY: rect.top + 440,
      };
      canvas.dispatchEvent(new DragEvent("dragover", opts));
      canvas.dispatchEvent(new DragEvent("drop", opts));
    });
    await expect(page.getByTestId("canvas-node-platform-adapter")).toBeVisible({ timeout: 10000 });

    // Configure the adapter node in the inspector (server + tool selects).
    await page.getByTestId("canvas-node-platform-adapter").click();
    await page.selectOption("#builder-policy-agent", agentId);
    await page.selectOption("#builder-mcp-server", serverName);
    await expect(page.locator("#builder-mcp-tool option[value='echo_text']")).toHaveCount(1, { timeout: 10000 });
    await page.selectOption("#builder-mcp-tool", "echo_text");

    // Drag the cek node to a new position; it must persist via API.
    const cekNode = page.getByTestId("canvas-node-cek");
    const box = await cekNode.boundingBox();
    expect(box).toBeTruthy();
    await page.mouse.move(box!.x + 60, box!.y + 30);
    await page.mouse.down();
    await page.mouse.move(box!.x + 160, box!.y + 110, { steps: 12 });
    await page.mouse.up();
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflows/${workflowId}`);
      const steps = (res.json as { steps: { step_key: string; pos_x: number }[] }).steps;
      return steps.find((s) => s.step_key === "cek")?.pos_x ?? 0;
    }, { timeout: 10000 }).toBeGreaterThan(0);

    // Connect kondisi -> platform-adapter by dragging the output port.
    // n8n canvas: fit first so every node is inside the viewport, then
    // drag from the port center to the target node center.
    await page.getByTestId("fit-view").click();
    const port = page.getByTestId("node-port-kondisi");
    const portBox = await port.boundingBox();
    const adapterBox = await page.getByTestId("canvas-node-platform-adapter").boundingBox();
    expect(portBox && adapterBox).toBeTruthy();
    await page.mouse.move(portBox!.x + portBox!.width / 2, portBox!.y + portBox!.height / 2);
    await page.mouse.down();
    await page.mouse.move(
      adapterBox!.x + adapterBox!.width / 2,
      adapterBox!.y + adapterBox!.height / 2,
      { steps: 14 },
    );
    await page.mouse.up();
    await expect(page.getByText(/kini bergantung pada kondisi/)).toBeVisible({ timeout: 10000 });

    // Delete that edge again: click the connector, then the × button.
    await page.evaluate(() => {
      document.querySelector('[data-edge-from="kondisi"][data-edge-to="platform-adapter"]')
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    await page.getByTestId("delete-edge").click();
    await expect(page.getByTestId("delete-edge")).toHaveCount(0);

    // Save everything (adapter node included) and run: branch true,
    // false skipped, MCP echo + adapter execute against the fake server.
    await page.getByTestId("canvas-node-platform-adapter").click();
    await page.getByRole("button", { name: "Simpan Konfigurasi Node" }).click();
    await expect(page.getByText("Konfigurasi node disimpan.")).toBeVisible({ timeout: 15000 });

    // Draft-vs-live: builder edits are draft until re-published; the
    // manual run below must execute the updated live definition.
    await page.getByRole("button", { name: "Publish Ulang" }).click();
    await expect(page.getByText("Workflow dipublish dan aktif.")).toBeVisible({ timeout: 15000 });

    const runRes = await apiCall(page, "POST", `/workflows/${workflowId}/runs`, {
      input: { prompt: "jalankan" },
    });
    expect(runRes.status, JSON.stringify(runRes.json)).toBe(201);
    const runId = (runRes.json as { id: string }).id;
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflow-runs/${runId}`);
      return (res.json as { status: string }).status;
    }, { timeout: 60000 }).toBe("succeeded");
    const finalRun = await apiCall(page, "GET", `/workflow-runs/${runId}`);
    const steps = (finalRun.json as {
      steps: { step_key: string; status: string; branch_result?: boolean; result_summary?: string }[];
    }).steps;
    const byKey = Object.fromEntries(steps.map((s) => [s.step_key, s]));
    expect(byKey.kondisi.branch_result).toBe(true);
    expect(byKey.terbit.status).toBe("succeeded");
    expect(byKey.perbaiki.status).toBe("skipped");
    expect(byKey.echo.status).toBe("succeeded");
    expect(byKey.echo.result_summary).toContain("LULUS");
    expect(byKey["platform-adapter"].status).toBe("succeeded");

    // Execution detail shows the branch outcome.
    await page.goto(`/workflows/${workflowId}/runs/${runId}`);
    await expect(page.getByText(/cabang benar/)).toBeVisible({ timeout: 15000 });

    // --- GitHub trigger through the UI + signed delivery
    await page.goto(`/workflows/${workflowId}/builder`);
    await page.getByTestId("canvas-node-__trigger").click();
    await page.selectOption(`#trigger-type-${workflowId}`, "github");
    await expect(page.getByText("Payload URL GitHub Webhook")).toBeVisible();
    await page.getByRole("button", { name: "Simpan Trigger" }).click();
    await expect(page.getByText(/Secret GitHub baru/)).toBeVisible({ timeout: 15000 });
    const secret = (await page.locator("code").filter({ hasText: "ghsec_" }).first().textContent())?.trim() ?? "";
    expect(secret.startsWith("ghsec_")).toBeTruthy();

    const body = JSON.stringify({
      action: "opened",
      issue: { title: "Bug dari e2e", body: "Detail bug" },
    });
    const signature = "sha256=" + createHmac("sha256", secret).update(body).digest("hex");
    const delivery = await page.request.post(`/api/v1/hooks/github/${workflowId}`, {
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": "issues",
        "X-Hub-Signature-256": signature,
      },
      data: body,
    });
    expect(delivery.status()).toBe(202);
    const deliveryJson = (await delivery.json()) as { matched: boolean; run_id: string };
    expect(deliveryJson.matched).toBe(true);

    // Filtered event + bad signature are handled honestly.
    const closedBody = JSON.stringify({ action: "closed", issue: { title: "x" } });
    const closedSig = "sha256=" + createHmac("sha256", secret).update(closedBody).digest("hex");
    const filtered = await page.request.post(`/api/v1/hooks/github/${workflowId}`, {
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": "issues",
        "X-Hub-Signature-256": closedSig,
      },
      data: closedBody,
    });
    expect(filtered.status()).toBe(200);
    expect(((await filtered.json()) as { matched: boolean }).matched).toBe(false);
    const bad = await page.request.post(`/api/v1/hooks/github/${workflowId}`, {
      headers: {
        "Content-Type": "application/json",
        "X-GitHub-Event": "issues",
        "X-Hub-Signature-256": "sha256=deadbeef",
      },
      data: body,
    });
    expect(bad.status()).toBe(404);

    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflow-runs/${deliveryJson.run_id}`);
      return (res.json as { status: string }).status;
    }, { timeout: 60000 }).toBe("succeeded");

    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });
});
