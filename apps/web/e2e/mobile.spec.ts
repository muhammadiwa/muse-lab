import { spawn, type ChildProcess } from "node:child_process";
import path from "node:path";
import { test, expect, type Page } from "@playwright/test";
import { TEST_PASSWORD } from "./helpers";

// Mobile rebuild (390x844): bottom nav + sheet Lainnya, 7 layar utama dengan
// data nyata hasil seed API (agent/akun mock, room+pesan, workflow approval
// gate -> approval pending + notifikasi, MCP fake server + invocation),
// tanpa overflow horizontal dan tanpa console error.
test.use({
  viewport: { width: 390, height: 844 },
  hasTouch: true,
  isMobile: true,
  actionTimeout: 15_000,
});

const FAKE_MCP_PORT = 8792;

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
      // belum siap
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  proc.kill();
  throw new Error("fake MCP server did not start");
}

async function expectNoHorizontalOverflow(page: Page, label: string) {
  const metrics = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }));
  expect(
    metrics.scrollWidth,
    `${label}: scrollWidth ${metrics.scrollWidth} > clientWidth ${metrics.clientWidth}`,
  ).toBeLessThanOrEqual(metrics.clientWidth + 1);
}

test("mobile: bottom nav, sheet Lainnya, 7 layar data nyata, badge, tanpa overflow", async ({ page }) => {
  test.setTimeout(240_000);
  const consoleErrors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => consoleErrors.push(err.message));

  const fake = await startFakeMcp();
  try {
    const ts = Date.now();
    const email = `mobile-${ts}@example.com`;
    const agentName = `Mobile Agent ${ts}`;
    const roomName = `Room Mobile ${ts}`;
    const serverName = `Mobile MCP ${ts}`;

    // --- Seed data nyata lewat API di workspace user baru ---
    const reg = await page.request.post("/api/v1/auth/register", {
      data: { email, display_name: "Mobile Tester", password: TEST_PASSWORD },
    });
    expect(reg.ok() || reg.status() === 409).toBeTruthy();
    const loginRes = await page.request.post("/api/v1/auth/login", {
      data: { email, password: TEST_PASSWORD },
    });
    expect(loginRes.ok()).toBeTruthy();
    const { access_token } = await loginRes.json();
    const auth = { Authorization: `Bearer ${access_token}` };
    const ws = await (await page.request.get("/api/v1/workspaces", { headers: auth })).json();
    const h = { ...auth, "X-Workspace-ID": ws.workspaces[0].id as string };

    const accRes = await page.request.post("/api/v1/accounts/connect", {
      headers: h,
      data: { provider_key: "mock", label: `Mobile QA ${ts}`, credential: `mobile-cred-${ts}` },
    });
    expect(accRes.ok(), `connect mock ${accRes.status()}`).toBeTruthy();
    const account = await accRes.json();

    const aRes = await page.request.post("/api/v1/agents", {
      headers: h,
      data: { slug: `mobile-${ts}`, display_name: agentName, description: "Agent uji mobile", role_key: "worker" },
    });
    expect(aRes.ok(), `create agent ${aRes.status()}`).toBeTruthy();
    const agent = await aRes.json();
    const vRes = await page.request.post(`/api/v1/agents/${agent.id}/versions`, {
      headers: h,
      data: {
        persona_name: agentName,
        system_instruction: "Kamu agent E2E mobile.",
        provider_key: "mock",
        model_key: "mock-default",
      },
    });
    expect(vRes.ok()).toBeTruthy();
    const version = await vRes.json();
    expect((await page.request.post(`/api/v1/agents/${agent.id}/publish`, {
      headers: h, data: { version_id: version.id },
    })).ok()).toBeTruthy();
    expect((await page.request.put(`/api/v1/agents/${agent.id}/accounts`, {
      headers: h,
      data: { bindings: [{ account_id: account.id, role: "primary", priority: 0 }] },
    })).ok()).toBeTruthy();

    const roomRes = await page.request.post("/api/v1/rooms", {
      headers: h,
      data: { name: roomName, member_agent_ids: [agent.id] },
    });
    expect(roomRes.ok(), `create room ${roomRes.status()}`).toBeTruthy();
    const room = await roomRes.json();
    const msgRes = await page.request.post(`/api/v1/rooms/${room.id}/messages`, {
      headers: h,
      data: { body: "Halo dari uji mobile" },
    });
    expect(msgRes.ok(), `post room message ${msgRes.status()}`).toBeTruthy();

    // Workflow dengan approval gate: run berhenti di gate -> approval
    // pending + notifikasi unread (badge nyata).
    const wfRes = await page.request.post("/api/v1/workflows", {
      headers: h,
      data: {
        slug: `mobile-gate-${ts}`,
        name: `Mobile Gate ${ts}`,
        description: "Workflow uji badge approval mobile",
        steps: [
          {
            step_key: "awal", name: "Awal", kind: "agent", agent_id: agent.id,
            prompt_template: "Kerjakan: {{input}}", depends_on: [],
            timeout_seconds: 60, max_retry: 0, on_error: "stop",
          },
          {
            step_key: "gate", name: "QA Gate", kind: "approval",
            prompt_template: "Setujui hasil awal?", depends_on: ["awal"],
            timeout_seconds: 3600, max_retry: 0, on_error: "stop",
          },
        ],
      },
    });
    expect(wfRes.ok(), `create workflow ${wfRes.status()}`).toBeTruthy();
    const wf = await wfRes.json();
    expect((await page.request.post(`/api/v1/workflows/${wf.id}/publish`, { headers: h, data: {} })).ok()).toBeTruthy();
    const runRes = await page.request.post(`/api/v1/workflows/${wf.id}/runs`, {
      headers: h,
      data: { input: { prompt: "uji mobile" } },
    });
    expect(runRes.ok(), `run workflow ${runRes.status()}`).toBeTruthy();

    // MCP fake server + tool manual + test call -> invocation log nyata.
    const srvRes = await page.request.post("/api/v1/mcp/servers", {
      headers: h,
      data: {
        name: serverName,
        transport: "streamable_http",
        endpoint: `http://127.0.0.1:${FAKE_MCP_PORT}/mcp`,
        timeout_ms: 10000,
        egress_policy: { allow_local: true },
      },
    });
    expect(srvRes.ok(), `create mcp server ${srvRes.status()}`).toBeTruthy();
    const server = await srvRes.json();
    const toolRes = await page.request.post(`/api/v1/mcp/servers/${server.id}/tools`, {
      headers: h,
      data: {
        tool_name: "echo_text", description: "Echo teks uji mobile",
        risk_level: "low", input_schema: { type: "object", properties: { text: { type: "string" } } },
      },
    });
    expect(toolRes.ok(), `create mcp tool ${toolRes.status()}`).toBeTruthy();
    const tool = await toolRes.json();
    const testCall = await page.request.post(`/api/v1/mcp/servers/${server.id}/tools/${tool.id}/test`, {
      headers: h,
      data: { input: { text: "halo mobile" } },
    });
    expect(testCall.ok(), `mcp test call ${testCall.status()}`).toBeTruthy();

    // Tunggu approval pending muncul (run mencapai gate).
    await expect
      .poll(
        async () => {
          const r = await page.request.get("/api/v1/approvals?status=pending&per_page=1", { headers: h });
          if (!r.ok()) return 0;
          const body = await r.json();
          return body.pagination?.total_items ?? 0;
        },
        { timeout: 60_000, message: "approval pending dari workflow gate" },
      )
      .toBeGreaterThan(0);

    // --- Login lewat UI di viewport mobile ---
    await page.goto("/login");
    await page.fill("#login-email", email);
    await page.fill("#login-password", TEST_PASSWORD);
    await page.getByRole("button", { name: /^Masuk$/ }).click();
    await page.waitForURL(/\/$/, { timeout: 15000 });

    const bottomNav = page.getByRole("navigation", { name: "Navigasi mobile" });
    await expect(bottomNav).toBeVisible();
    for (const label of ["Home", "Agent", "Room", "Gateway", "Lainnya"]) {
      await expect(bottomNav.getByText(label)).toBeVisible();
    }
    // Badge approval pending nyata di Lainnya + badge unread di lonceng.
    await expect(bottomNav.getByLabel(/persetujuan menunggu/)).toBeVisible({ timeout: 15000 });
    await expect(page.getByLabel(/belum dibaca/).first()).toBeVisible({ timeout: 15000 });

    // --- Dashboard: urgensi approval di atas KPI, Tinjau (bukan approve) ---
    await expect(page.getByText(/Perlu Persetujuan/)).toBeVisible({ timeout: 15000 });
    await expect(page.getByRole("button", { name: /^Setujui$/ })).toHaveCount(0);
    await expectNoHorizontalOverflow(page, "dashboard");
    await page.getByRole("button", { name: /Tinjau/ }).first().click();
    await page.waitForURL(/\/approvals\?focus=/, { timeout: 15000 });
    await expect(page.getByRole("button", { name: /^Setujui$/ })).toBeVisible({ timeout: 15000 });
    await expectNoHorizontalOverflow(page, "approvals focus");
    await page.getByRole("dialog").getByRole("button", { name: "Tutup" }).click();
    await expect(page.getByRole("dialog")).toBeHidden();

    // --- Bottom nav: Agent ---
    await bottomNav.getByRole("link", { name: /Agent/ }).click();
    await page.waitForURL(/\/agents$/, { timeout: 15000 });
    await expect(page.getByText(agentName).first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByPlaceholder("Cari agent atau role…")).toBeVisible();
    await expectNoHorizontalOverflow(page, "agents");

    // --- Bottom nav: Room = daftar dulu, ketuk -> chat penuh tanpa nav ---
    await bottomNav.getByRole("link", { name: /Room/ }).click();
    await page.waitForURL(/\/rooms$/, { timeout: 15000 });
    await expect(page.getByText(roomName)).toBeVisible({ timeout: 15000 });
    await expect(page.getByText(/Halo dari uji mobile|Anda:/).first()).toBeVisible({ timeout: 15000 });
    await expectNoHorizontalOverflow(page, "rooms list");
    await page.getByRole("button", { name: new RegExp(roomName) }).click();
    await page.waitForURL(new RegExp(`/rooms/${room.id}$`), { timeout: 15000 });
    await expect(page.locator('[aria-label="Pesan room"]').getByText("Halo dari uji mobile").first()).toBeVisible({ timeout: 15000 });
    await expect(bottomNav).toBeHidden();
    await expect(page.getByPlaceholder(/Tulis pesan|Ketik pesan|pesan/i).first()).toBeVisible();
    await expectNoHorizontalOverflow(page, "room chat");
    await page.getByRole("button", { name: /Kembali ke daftar room/ }).click();
    await page.waitForURL(/\/rooms$/, { timeout: 15000 });
    await expect(bottomNav).toBeVisible();

    // --- Bottom nav: Gateway, tanpa metrik dummy desain ---
    await bottomNav.getByRole("link", { name: /Gateway/ }).click();
    await page.waitForURL(/\/gateway$/, { timeout: 15000 });
    await expect(page.getByText(/Agent Terhubung|Agent Siap/).first()).toBeVisible({ timeout: 15000 });
    const gatewayText = await page.locator("body").innerText();
    for (const dummy of ["gw-jkt-01", "v2.4", "wss://"]) {
      expect(gatewayText, `gateway tidak menampilkan dummy ${dummy}`).not.toContain(dummy);
    }
    await expectNoHorizontalOverflow(page, "gateway");

    // --- Sheet Lainnya: semua route lain terjangkau ---
    await bottomNav.getByRole("button", { name: /Lainnya/ }).click();
    const sheet = page.getByRole("dialog", { name: "Semua Menu" });
    await expect(sheet).toBeVisible();
    for (const label of [
      "Dashboard", "Multi Account", "MCP Tools", "Workflow", "Knowledge",
      "Persetujuan", "Tasks & Runs", "Analytics", "Logs & Audit",
      "Notifikasi", "Backup & Restore", "Pengaturan", "Skills",
    ]) {
      await expect(sheet.getByText(label)).toBeVisible();
    }

    // --- Accounts dari sheet ---
    await sheet.getByRole("link", { name: /Multi Account/ }).click();
    await page.waitForURL(/\/accounts$/, { timeout: 15000 });
    await expect(page.getByText(/Akun mock|Mobile QA/).first()).toBeVisible({ timeout: 15000 });
    await expectNoHorizontalOverflow(page, "accounts");

    // --- MCP Tools dari sheet: KPI + invocation list + sheet detail ---
    await bottomNav.getByRole("button", { name: /Lainnya/ }).click();
    await page.getByRole("dialog", { name: "Semua Menu" })
      .getByRole("link", { name: /MCP Tools/ }).click();
    await page.waitForURL(/\/mcp$/, { timeout: 15000 });
    await expect(page.getByText(serverName).first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByText(/Server Terdaftar/)).toBeVisible();
    await expectNoHorizontalOverflow(page, "mcp tools");
    // Sheet detail invocation hanya terbuka setelah log diketuk.
    const invRow = page.getByRole("button", { name: /Detail invocation echo_text/ }).first();
    await expect(invRow).toBeVisible({ timeout: 15000 });
    await invRow.scrollIntoViewIfNeeded();
    await invRow.click();
    const invSheet = page.getByRole("dialog", { name: /Detail Invocation/ });
    await expect(invSheet).toBeVisible({ timeout: 15000 });
    await expect(invSheet.getByText(/echo_text/).first()).toBeVisible();
    await invSheet.getByRole("button", { name: "Tutup" }).click();
    await expect(invSheet).toBeHidden();

    // --- MCP Detail: katalog tool ---
    await page.getByRole("button", { name: /Detail & Tools/ }).first().click();
    await page.waitForURL(new RegExp(`/mcp/${server.id}$`), { timeout: 15000 });
    await expect(page.getByText(/echo_text/).first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByText(/Tools Aktif/).first()).toBeVisible();
    await expectNoHorizontalOverflow(page, "mcp detail");

    // --- Avatar membuka sheet akun ---
    await page.getByRole("button", { name: /Menu akun/ }).click();
    const accountSheet = page.getByRole("dialog", { name: "Akun" });
    await expect(accountSheet).toBeVisible();
    await expect(accountSheet.getByText(email)).toBeVisible();
    await expect(accountSheet.getByRole("button", { name: /Pengaturan/ })).toBeVisible();
    await expect(accountSheet.getByRole("button", { name: /Keluar/ })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(accountSheet).toBeHidden();

    // --- Home kembali lewat bottom nav ---
    await bottomNav.getByRole("link", { name: /Home/ }).click();
    await page.waitForURL(/\/$/, { timeout: 15000 });
    await expectNoHorizontalOverflow(page, "dashboard akhir");

    expect(consoleErrors, `console errors: ${consoleErrors.join(" | ")}`).toEqual([]);
  } finally {
    fake.kill();
  }
});
