import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// Audit F2 regression: editing a workflow from the list modal must not
// destroy non-agent nodes. The modal used to drop config/position/
// backoff/escalation and require an agent for every step, so a workflow
// with MCP/condition/approval/adapter nodes could not be edited there.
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

test.describe("Workflow edit modal preserves nodes", () => {
  test("edit name/description keeps MCP/condition/approval/adapter config", async ({ page }) => {
    test.setTimeout(120_000);
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(msg.text());
    });
    page.on("pageerror", (err) => consoleErrors.push(err.message));

    await login(page);

    // Seed a published mock agent + MCP catalog tool via API.
    const acc = await apiCall(page, "POST", "/accounts/connect", {
      provider_key: "mock",
      credential: `editmodal-e2e-${suffix}`,
    });
    expect(acc.status, JSON.stringify(acc.json)).toBe(201);
    const agent = await apiCall(page, "POST", "/agents", {
      slug: `editmodal-agent-${suffix}`,
      display_name: `Agent Edit Modal ${suffix}`,
    });
    expect(agent.status, JSON.stringify(agent.json)).toBe(201);
    const agentId = (agent.json as { id: string }).id;
    const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
      persona_name: "Persona Edit Modal",
      system_instruction: "Kamu agent uji modal edit.",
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

    const serverName = `editmodal-srv-${suffix}`;
    const srv = await apiCall(page, "POST", "/mcp/servers", {
      name: serverName,
      transport: "streamable_http",
      endpoint: "https://example.invalid/mcp",
      timeout_ms: 5000,
    });
    expect(srv.status, JSON.stringify(srv.json)).toBe(201);
    const tool = await apiCall(page, "POST", `/mcp/servers/${(srv.json as { id: string }).id}/tools`, {
      tool_name: "echo_text",
      description: "Echo teks uji",
      risk_level: "low",
      input_schema: { type: "object", properties: { text: { type: "string" } } },
    });
    expect(tool.status, JSON.stringify(tool.json)).toBe(201);
    const enable = await apiCall(page, "PATCH", `/mcp/tools/${(tool.json as { id: string }).id}`, {
      enabled: true,
    });
    expect(enable.status, JSON.stringify(enable.json)).toBe(200);

    // Bind the tool to the agent's policy (new published version).
    const ver2 = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
      persona_name: "Persona Edit Modal",
      system_instruction: "Kamu agent uji modal edit.",
      provider_key: "mock",
    });
    expect(ver2.status, JSON.stringify(ver2.json)).toBe(201);
    const ver2Id = (ver2.json as { id: string }).id;
    const bindTool = await apiCall(page, "PUT", `/agents/${agentId}/tools`, {
      version_id: ver2Id,
      tools: [{ tool_id: (tool.json as { id: string }).id, approval_mode: "never", enabled: true }],
    });
    expect(bindTool.status, JSON.stringify(bindTool.json)).toBe(200);
    const publish2 = await apiCall(page, "POST", `/agents/${agentId}/publish`, { version_id: ver2Id });
    expect(publish2.status, JSON.stringify(publish2.json)).toBe(200);

    const wfName = `Workflow Edit Modal ${suffix}`;
    const wf = await apiCall(page, "POST", "/workflows", {
      slug: `editmodal-${suffix}`,
      name: wfName,
      description: "Sebelum edit modal",
      steps: [
        {
          step_key: "naskah", name: "Naskah", kind: "agent", agent_id: agentId,
          prompt_template: "Tulis {{input}}", depends_on: [],
          pos_x: 10, pos_y: 20, max_retry: 1, retry_backoff_seconds: 5,
          on_error: "escalate", escalate_to: "penolong", output_artifact: "naskah.md",
        },
        {
          step_key: "penolong", name: "Penolong", kind: "agent", agent_id: agentId,
          prompt_template: "Tangani eskalasi", depends_on: [], pos_x: 10, pos_y: 220,
        },
        {
          step_key: "echo", name: "Echo MCP", kind: "mcp", agent_id: agentId, prompt_template: "",
          depends_on: ["naskah"], pos_x: 320, pos_y: 20, retry_backoff_seconds: 7,
          config: {
            server_name: serverName, tool_name: "echo_text",
            arguments: { text: "{{step.naskah.result}}" },
          },
        },
        {
          step_key: "kondisi", name: "QA Lulus?", kind: "condition", prompt_template: "",
          depends_on: ["echo"], pos_x: 620, pos_y: 20,
          config: {
            source_step: "echo", operator: "contains", value: "ok",
            loop_target: "echo", max_iterations: 2,
          },
        },
        {
          step_key: "lolos", name: "Lolos", kind: "agent", agent_id: agentId,
          prompt_template: "Terbitkan", depends_on: ["kondisi"], pos_x: 920, pos_y: 20,
          config: { branch_of: "kondisi", branch: "true" },
        },
        {
          step_key: "manual", name: "Manual", kind: "agent", agent_id: agentId,
          prompt_template: "Perbaiki manual", depends_on: ["kondisi"], pos_x: 920, pos_y: 220,
          config: { branch_of: "kondisi", branch: "false" },
        },
        {
          step_key: "gate", name: "Gate", kind: "approval",
          prompt_template: "Setujui terbit?", depends_on: ["lolos", "manual"],
          pos_x: 1220, pos_y: 120,
        },
        {
          step_key: "kirim", name: "Kirim Threads", kind: "adapter", agent_id: agentId, prompt_template: "",
          depends_on: ["gate"], pos_x: 1520, pos_y: 120,
          config: {
            platform: "threads", server_name: serverName, tool_name: "echo_text",
            payload_mapping: { text: "{{step.naskah.result}}" },
          },
        },
      ],
    });
    expect(wf.status, JSON.stringify(wf.json)).toBe(201);
    const workflowId = (wf.json as { id: string }).id;

    // Open the list, filter to this workflow, open the Edit modal.
    await page.goto("/workflows");
    await page.getByPlaceholder("Cari workflow atau trigger…").fill(wfName);
    const row = page.locator("tr", { hasText: wfName });
    await expect(row).toBeVisible();
    await row.getByRole("button", { name: "Edit", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Edit Workflow" })).toBeVisible();

    // Only the 4 agent steps get an agent select; MCP/condition/
    // approval/adapter nodes show their preserved config instead.
    await expect(page.locator('select[id^="wf-step-agent-"]')).toHaveCount(4);
    await expect(page.getByText("Konfigurasi node ini dipertahankan apa adanya").first()).toBeVisible();
    await expect(page.getByText(`Server ${serverName} · tool echo_text`).first()).toBeVisible();

    // Edit only workflow name/description and one agent step name.
    await page.fill("#wf-name", `${wfName} (diedit)`);
    await page.fill("#wf-description", "Sesudah edit modal");
    await page.fill("#wf-step-name-0", "Naskah Diedit");
    await page.getByRole("button", { name: "Simpan Perubahan" }).click();
    await expect(page.getByText("Workflow diperbarui.")).toBeVisible();

    // Everything else must survive byte-for-byte through the API.
    const after = await apiCall(page, "GET", `/workflows/${workflowId}`);
    expect(after.status, JSON.stringify(after.json)).toBe(200);
    const saved = after.json as {
      name: string;
      description?: string;
      steps: Array<Record<string, unknown>>;
    };
    expect(saved.name).toBe(`${wfName} (diedit)`);
    expect(saved.description).toBe("Sesudah edit modal");
    expect(saved.steps).toHaveLength(8);
    const byKey = new Map(saved.steps.map((s) => [s.step_key as string, s]));

    const naskah = byKey.get("naskah")!;
    expect(naskah.name).toBe("Naskah Diedit");
    expect(naskah.escalate_to).toBe("penolong");
    expect(naskah.retry_backoff_seconds).toBe(5);
    expect(naskah.pos_x).toBe(10);
    expect(naskah.pos_y).toBe(20);
    expect(naskah.output_artifact).toBe("naskah.md");

    const echo = byKey.get("echo")!;
    expect(echo.kind).toBe("mcp");
    expect(echo.retry_backoff_seconds).toBe(7);
    expect(echo.pos_x).toBe(320);
    expect(echo.config).toMatchObject({
      server_name: serverName,
      tool_name: "echo_text",
      arguments: { text: "{{step.naskah.result}}" },
    });

    const kondisi = byKey.get("kondisi")!;
    expect(kondisi.config).toMatchObject({
      source_step: "echo", operator: "contains", value: "ok",
      loop_target: "echo", max_iterations: 2,
    });
    expect(byKey.get("lolos")!.config).toMatchObject({ branch_of: "kondisi", branch: "true" });
    expect(byKey.get("manual")!.config).toMatchObject({ branch_of: "kondisi", branch: "false" });
    expect(byKey.get("gate")!.kind).toBe("approval");
    expect(byKey.get("gate")!.prompt_template).toBe("Setujui terbit?");

    const kirim = byKey.get("kirim")!;
    expect(kirim.kind).toBe("adapter");
    expect(kirim.config).toMatchObject({
      platform: "threads",
      server_name: serverName,
      tool_name: "echo_text",
      payload_mapping: { text: "{{step.naskah.result}}" },
    });

    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });
});
