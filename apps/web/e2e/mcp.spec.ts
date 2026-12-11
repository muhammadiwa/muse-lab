import { spawn, type ChildProcess } from "node:child_process";
import { mkdirSync } from "node:fs";
import path from "node:path";
import { test, expect } from "@playwright/test";
import { login } from "./helpers";

const FAKE_MCP_PORT = 8791;
const SHOTS_DIR = path.join(process.cwd(), "..", "..", ".gotmp", "e2e-shots");

async function startFakeMcp(): Promise<ChildProcess> {
  const fixture = path.join(process.cwd(), "e2e", "fixtures", "fake-mcp-server.mjs");
  const proc = spawn("node", [fixture], {
    env: { ...process.env, FAKE_MCP_PORT: String(FAKE_MCP_PORT) },
    stdio: "ignore",
  });
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`http://127.0.0.1:${FAKE_MCP_PORT}/mcp`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: {} }),
      });
      if (res.ok) return proc;
    } catch {
      // not up yet
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  proc.kill();
  throw new Error("fake MCP server did not start");
}

// The management list paginates client-side (6 per page, oldest first),
// so a freshly created server sits on the last page when many servers
// already exist in the reused test DB.
async function expectServerCardVisible(page: import("@playwright/test").Page, name: string): Promise<void> {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (await page.getByText(name).first().isVisible().catch(() => false)) return;
    // ".first()" matters: the invocation-logs pagination below the
    // server grid renders its own Berikutnya button.
    const next = page.getByRole("button", { name: "Berikutnya" }).first();
    if ((await next.isVisible().catch(() => false)) && !(await next.isDisabled().catch(() => true))) {
      await next.click().catch(() => undefined);
    }
    await page.waitForTimeout(400);
  }
  await expect(page.getByText(name).first()).toBeVisible({ timeout: 15000 });
}

async function shot(page: import("@playwright/test").Page, name: string): Promise<void> {
  mkdirSync(SHOTS_DIR, { recursive: true });
  await page.screenshot({ path: path.join(SHOTS_DIR, name), fullPage: true });
}


test("MCP management, form, detail, and tool flows", async ({ page }) => {
  test.setTimeout(240_000);
  const consoleErrors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => consoleErrors.push(err.message));

  await login(page);

  const wsId = await page.evaluate(async () => {
    for (let i = 0; i < 40; i++) {
      const v = sessionStorage.getItem("mcl:workspace-id");
      if (v) return v;
      await new Promise((r) => setTimeout(r, 250));
    }
    return null;
  });
  expect(wsId, "workspace id tersedia setelah login").toBeTruthy();

  const token = await page.evaluate(() => sessionStorage.getItem("mcl:access-token"));
  const headers = { Authorization: `Bearer ${token}`, "X-Workspace-ID": wsId as string };

  const listRes = await page.request.get("/api/v1/mcp/servers?per_page=100", { headers });
  const existing = ((await listRes.json()) as { servers?: { id: string; name: string }[] }).servers ?? [];
  const found1 = existing.find((s) => s.name === "Social Publish MCP");
  let server1 = { id: found1?.id ?? "" };
  if (!found1) {
    const create1 = await page.request.post("/api/v1/mcp/servers", {
      headers,
      data: {
        name: "Social Publish MCP",
        transport: "streamable_http",
        endpoint: "https://mcp.social-studio.example.com/v1",
        timeout_ms: 30000,
      },
    });
    expect(create1.ok(), `create server 1 status ${create1.status()}`).toBeTruthy();
    const body1 = (await create1.json()) as { server?: { id: string }; id?: string };
    server1 = { id: body1.server?.id ?? body1.id ?? "" };
  }
  expect(server1.id, "server 1 id tersedia").toBeTruthy();

  const patch = await page.request.patch(`/api/v1/mcp/servers/${server1.id}`, {
    headers,
    data: { status: "connected" },
  });
  expect(patch.ok(), `patch status status ${patch.status()}`).toBeTruthy();

  if (!existing.find((s) => s.name === "Web Search MCP")) {
    const create2 = await page.request.post("/api/v1/mcp/servers", {
      headers,
      data: {
        name: "Web Search MCP",
        transport: "sse",
        endpoint: "https://search.example.com/sse",
        timeout_ms: 20000,
      },
    });
    expect(create2.ok(), `create server 2 status ${create2.status()}`).toBeTruthy();
  }

  const listToolsRes = await page.request.get(`/api/v1/mcp/servers/${server1.id}/tools?per_page=100`, { headers });
  const existingTools = ((await listToolsRes.json()) as { tools?: { id: string; tool_name: string }[] }).tools ?? [];
  const foundTool1 = existingTools.find((t) => t.tool_name === "threads_post");
  const foundTool2 = existingTools.find((t) => t.tool_name === "get_insights");
  let tool1 = { id: foundTool1?.id ?? "" };
  if (!foundTool1) {
    const tool1Res = await page.request.post(`/api/v1/mcp/servers/${server1.id}/tools`, {
      headers,
      data: {
        tool_name: "threads_post",
      description: "Publish thread ke Threads (Idempoten)",
      risk_level: "critical",
      input_schema: {
        type: "object",
        required: ["account_id", "text", "idempotency_key"],
        properties: {
          account_id: { type: "string" },
          text: { type: "string", maxLength: 500 },
          idempotency_key: { type: "string" },
        },
      },
      output_schema: { type: "object", required: ["status", "post_id"] },
    },
  });
    expect(tool1Res.ok(), `create tool 1 status ${tool1Res.status()}`).toBeTruthy();
    const toolBody = (await tool1Res.json()) as { tool?: { id: string }; id?: string };
    tool1 = { id: toolBody.tool?.id ?? toolBody.id ?? "" };
  }
  expect(tool1.id, "tool 1 id tersedia").toBeTruthy();

  const enableRes = await page.request.patch(`/api/v1/mcp/tools/${tool1.id}`, {
    headers,
    data: { enabled: true },
  });
  expect(enableRes.ok(), `enable tool status ${enableRes.status()}`).toBeTruthy();

  if (!foundTool2) {
    const tool2Res = await page.request.post(`/api/v1/mcp/servers/${server1.id}/tools`, {
      headers,
      data: {
        tool_name: "get_insights",
        description: "Baca reach & engagement",
        risk_level: "low",
        input_schema: { type: "object", required: ["post_id"] },
      },
    });
    expect(tool2Res.ok(), `create tool 2 status ${tool2Res.status()}`).toBeTruthy();
  }

  await page.setViewportSize({ width: 1440, height: 1100 });
  await page.goto("/mcp");
  await expectServerCardVisible(page, "Social Publish MCP");
  await page.waitForTimeout(800);

  await page.goto("/mcp/new");
  await expect(page.getByRole("heading", { name: "Tambah MCP Server" })).toBeVisible({ timeout: 15000 });
  await page.waitForTimeout(500);

  await page.goto(`/mcp/${server1.id}`);
  await expect(page.getByText("threads_post").first()).toBeVisible({ timeout: 15000 });
  await page.waitForTimeout(800);

  await page.getByRole("tab", { name: "Test Tool (Live)" }).click();
  await page.waitForTimeout(400);

  await page.getByRole("tab", { name: "Connection & Secret Vault" }).click();
  await page.waitForTimeout(400);

  // Overflow menu on management card.
  await page.goto("/mcp");
  await expectServerCardVisible(page, "Social Publish MCP");
  await page.getByRole("button", { name: "Menu server Social Publish MCP" }).click();
  await expect(page.getByRole("menuitem", { name: "Edit Server" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Arsipkan Server" })).toBeVisible();
  await page.waitForTimeout(300);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menuitem", { name: "Edit Server" })).toBeHidden();

  // Create a server through the Tambah form UI.
  await page.getByRole("button", { name: /Tambah MCP Server/ }).first().click();
  await expect(page.getByRole("heading", { name: "Tambah MCP Server" })).toBeVisible({ timeout: 15000 });
  const shotName = `Shot Server MCP ${Date.now()}`;
  await page.fill("#mcp-new-name", shotName);
  await page.fill("#mcp-new-endpoint", "https://shot.example.com/mcp");
  await page.getByRole("button", { name: "Simpan Server" }).click();
  await page.waitForURL(/\/mcp\/[0-9a-f-]{36}/, { timeout: 15000 });
  await expect(page.getByText(shotName).first()).toBeVisible();

  // Create a tool through the manual tool modal, then toggle it on.
  await page.goto(`/mcp/${server1.id}`);
  await expect(page.getByText("threads_post").first()).toBeVisible({ timeout: 15000 });
  await page.getByRole("button", { name: /Tool Manual/ }).first().click();
  await expect(page.getByRole("heading", { name: "Tambah Tool Manual" })).toBeVisible({ timeout: 15000 });
  const pingName = `ping_tool_${Date.now()}`;
  await page.fill("#tool-name", pingName);
  await page.fill("#tool-desc", "Ping uji dari E2E MCP spec");
  await page.waitForTimeout(300);
  await page.getByRole("button", { name: "Simpan Tool" }).click();
  await expect(page.getByText(pingName).first()).toBeVisible({ timeout: 15000 });
  await page.getByRole("button", { name: `Aktifkan tool ${pingName}` }).click();
  await expect(page.getByRole("button", { name: `Nonaktifkan tool ${pingName}` })).toBeVisible({ timeout: 15000 });

  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto("/mcp");
  await expectServerCardVisible(page, "Social Publish MCP");
  await page.waitForTimeout(800);

  await page.goto(`/mcp/${server1.id}`);
  await page.waitForTimeout(1000);

  expect(consoleErrors, `console errors: ${consoleErrors.join(" | ")}`).toEqual([]);
});

test("MCP live probe, discovery, test call, and secret rotation against fake server", async ({ page }) => {
  test.setTimeout(240_000);
  const fake = await startFakeMcp();
  const consoleErrors: string[] = [];
  // The high-risk test intentionally receives a 403 confirmation
  // challenge first; the browser logs that failed resource load.
  let expectConfirm403 = false;
  page.on("console", (msg) => {
    if (msg.type() !== "error") return;
    if (expectConfirm403 && msg.text().includes("403 (Forbidden)")) return;
    consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => consoleErrors.push(err.message));

  try {
    await login(page);

    const wsId = await page.evaluate(async () => {
      for (let i = 0; i < 40; i++) {
        const v = sessionStorage.getItem("mcl:workspace-id");
        if (v) return v;
        await new Promise((r) => setTimeout(r, 250));
      }
      return null;
    });
    expect(wsId, "workspace id tersedia setelah login").toBeTruthy();
    const token = await page.evaluate(() => sessionStorage.getItem("mcl:access-token"));
    const headers = { Authorization: `Bearer ${token}`, "X-Workspace-ID": wsId as string };

    const serverName = `E2E Fake MCP ${Date.now()}`;
    const createRes = await page.request.post("/api/v1/mcp/servers", {
      headers,
      data: {
        name: serverName,
        transport: "streamable_http",
        endpoint: `http://127.0.0.1:${FAKE_MCP_PORT}/mcp`,
        timeout_ms: 10000,
        egress_policy: { allow_local: true },
        secret: "e2e-secret-value",
        auth_mode: "bearer",
      },
    });
    expect(createRes.ok(), `create fake server status ${createRes.status()}`).toBeTruthy();
    const created = (await createRes.json()) as { id: string; has_secret: boolean; status: string };
    expect(created.has_secret, "secret tersimpan di vault saat create").toBeTruthy();
    expect(JSON.stringify(created)).not.toContain("e2e-secret-value");
    const serverId = created.id;

    // Manual high-risk tool that also exists on the fake server, for the
    // confirmation-gated test path.
    const pingRes = await page.request.post(`/api/v1/mcp/servers/${serverId}/tools`, {
      headers,
      data: { tool_name: "ping_tool", description: "Ping manual berisiko tinggi", risk_level: "high", input_schema: { type: "object", properties: {} } },
    });
    expect(pingRes.ok(), `create ping tool status ${pingRes.status()}`).toBeTruthy();

    await page.setViewportSize({ width: 1440, height: 1100 });
    await page.goto(`/mcp/${serverId}`);
    await expect(page.getByRole("button", { name: /Probe Sekarang/ })).toBeVisible({ timeout: 15000 });

    // Probe: real initialize handshake flips status to connected.
    await page.getByRole("button", { name: /Probe Sekarang/ }).click();
    await expect(page.getByText(/Probe berhasil: e2e-fake-mcp/)).toBeVisible({ timeout: 20000 });
    await expect(page.getByText(/Terhubung/).first()).toBeVisible({ timeout: 15000 });
    await shot(page, "mcp-detail-probe.png");

    // Discovery: preview modal, apply, tools enter the catalog.
    await page.getByRole("button", { name: /Temukan Tools/ }).first().click();
    await expect(page.getByRole("heading", { name: "Temukan Tools di Server" })).toBeVisible({ timeout: 15000 });
    await expect(page.getByText("echo_text").first()).toBeVisible({ timeout: 20000 });
    await shot(page, "mcp-discovery-modal.png");
    await page.getByRole("button", { name: "Terapkan Pilihan" }).click();
    await expect(page.getByText(/Discovery diterapkan:/)).toBeVisible({ timeout: 20000 });
    await expect(page.getByText(/echo_text/).first()).toBeVisible({ timeout: 15000 });

    // Enable echo_text from the catalog toggle.
    await page.getByRole("button", { name: "Aktifkan tool echo_text" }).click();
    await expect(page.getByRole("button", { name: "Nonaktifkan tool echo_text" })).toBeVisible({ timeout: 15000 });

    // Select echo_text and run a schema-invalid test first.
    await page.getByRole("button", { name: /echo_text/ }).first().click();
    await page.getByRole("tab", { name: "Test Tool (Live)" }).click();
    await expect(page.getByRole("button", { name: /Run Test tools\/call/ })).toBeVisible({ timeout: 15000 });
    await page.getByRole("button", { name: /Run Test tools\/call/ }).click();
    await expect(page.getByText("wajib diisi").first()).toBeVisible({ timeout: 20000 });

    await page.fill("#mcp-test-payload", JSON.stringify({ text: "halo e2e" }));
    await page.getByRole("button", { name: /Run Test tools\/call/ }).click();
    await expect(page.getByText("succeeded").first()).toBeVisible({ timeout: 20000 });
    await expect(page.getByText(/halo e2e/).first()).toBeVisible({ timeout: 15000 });
    await shot(page, "mcp-test-result.png");

    // High-risk manual tool requires confirmation before execution.
    await page.getByRole("button", { name: /ping_tool/ }).first().click();
    expectConfirm403 = true;
    await page.getByRole("button", { name: /Run Test tools\/call/ }).click();
    await expect(page.getByRole("heading", { name: "Konfirmasi Test Tool Berisiko Tinggi" })).toBeVisible({ timeout: 20000 });
    expectConfirm403 = false;
    await page.getByRole("button", { name: "Ya, Jalankan Test" }).click();
    await expect(page.getByText(/pong/).first()).toBeVisible({ timeout: 20000 });

    // Bindings section honestly reports no bindings yet.
    await page.getByRole("tab", { name: "Schema & Policy" }).click();
    await expect(page.getByText(/belum diikat ke versi agent/).first()).toBeVisible({ timeout: 15000 });

    // Secret rotation from the vault tab, then probe again.
    await page.getByRole("tab", { name: "Connection & Secret Vault" }).click();
    await page.fill("#mcp-vault-secret", "rotated-e2e-secret");
    await page.getByRole("button", { name: /Simpan Secret di Vault/ }).click();
    await expect(page.getByText(/Secret server disimpan terenkripsi/)).toBeVisible({ timeout: 20000 });
    await page.getByRole("button", { name: /Probe Sekarang/ }).click();
    await expect(page.getByText(/Probe berhasil: e2e-fake-mcp/)).toBeVisible({ timeout: 20000 });
    await shot(page, "mcp-vault-rotated.png");

    // Manual invocations are recorded without an agent.
    const invRes = await page.request.get("/api/v1/mcp/invocations?per_page=100", { headers });
    expect(invRes.ok()).toBeTruthy();
    const invBody = (await invRes.json()) as { invocations?: { tool_name: string; agent_id: string | null; status: string }[] };
    const manual = (invBody.invocations ?? []).find((i) => i.tool_name === "echo_text" && i.status === "succeeded");
    expect(manual, "invocation test manual echo_text succeeded tercatat").toBeTruthy();
    expect(manual?.agent_id ?? null).toBeNull();

    // Mobile viewport sanity on the detail page.
    await page.setViewportSize({ width: 390, height: 900 });
    await page.goto(`/mcp/${serverId}`);
    await page.waitForTimeout(1000);
    await shot(page, "mcp-detail-mobile.png");

    expect(consoleErrors, `console errors: ${consoleErrors.join(" | ")}`).toEqual([]);
  } finally {
    fake.kill();
  }
});
