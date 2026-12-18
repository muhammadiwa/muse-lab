import { test, expect, type Page } from "@playwright/test";
import { TEST_PASSWORD } from "./helpers";

// Regresi audit responsivitas 2026-12-18 (bagian A statis + B runtime):
// semua route dikunjungi di 390 (mobile) dan 768 (tablet) dengan data
// nyata hasil seed API. Pemeriksaan memakai bounding-box elemen — bukan
// scrollWidth, yang buta karena html/body overflow-x: clip menyembunyikan
// konten terpotong (temuan utama audit B). Elemen di dalam kontainer
// scroll-x atau clip yang disengaja (canvas builder, truncate) dikecualikan
// karena tetap terjangkau / memang dirancang terpotong.
test.use({
  viewport: { width: 390, height: 844 },
  hasTouch: true,
  isMobile: true,
  actionTimeout: 15_000,
});

async function auditLayout(page: Page, label: string) {
  const issues = await page.evaluate(() => {
    const vw = document.documentElement.clientWidth;
    const out: string[] = [];
    const hasAncestor = (el: Element, pred: (cs: CSSStyleDeclaration) => boolean) => {
      let n = el.parentElement;
      while (n) {
        if (pred(getComputedStyle(n))) return true;
        n = n.parentElement;
      }
      return false;
    };
    for (const el of document.querySelectorAll("body *")) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      const cs = getComputedStyle(el);
      if (cs.visibility === "hidden" || cs.display === "none") continue;
      // Terpotong keluar viewport (clip diam-diam, tidak bisa di-scroll).
      if (
        (r.right > vw + 2 || r.left < -2) &&
        !hasAncestor(el, (c) => c.overflowX === "auto" || c.overflowX === "scroll") &&
        !hasAncestor(el, (c) => c.overflowX === "hidden" || c.overflow === "hidden")
      ) {
        out.push(
          `clip <${el.tagName.toLowerCase()}> "${(el.textContent ?? "").trim().slice(0, 40)}" ` +
            `left=${Math.round(r.left)} right=${Math.round(r.right)} vw=${vw}`,
        );
      }
      // Teks terjepit ekstrem (kata-per-baris): teks langsung panjang di
      // kotak sangat sempit dan tinggi — pola /gateway w10px & /approvals
      // w41px dari audit.
      const direct = [...el.childNodes]
        .filter((n) => n.nodeType === 3)
        .map((n) => (n.textContent ?? "").trim())
        .join(" ");
      if (
        direct.length >= 24 &&
        r.width < 70 &&
        r.height > Math.max(70, r.width * 2.2) &&
        cs.overflow !== "hidden"
      ) {
        out.push(`crush "${direct.slice(0, 40)}" w=${Math.round(r.width)} h=${Math.round(r.height)}`);
      }
    }
    return [...new Set(out)].slice(0, 12);
  });
  expect(issues, `${label}:\n${issues.join("\n")}`).toEqual([]);
}

test("responsive: semua route bersih di 390 & 768 (bounding-box, bukan scrollWidth)", async ({ page }) => {
  test.setTimeout(420_000);
  const consoleErrors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });
  page.on("pageerror", (err) => consoleErrors.push(err.message));

  const ts = Date.now();
  const email = `responsive-${ts}@example.com`;
  const agentName = `Responsive Agent ${ts}`;
  const roomName = `Room Responsive ${ts}`;
  const serverName = `Responsive MCP ${ts}`;
  const wfName = `Responsive Gate ${ts}`;
  const kbName = `SOP Responsive ${ts}`;

  // --- Seed data nyata lewat API ---
  const reg = await page.request.post("/api/v1/auth/register", {
    data: { email, display_name: "Responsive Tester", password: TEST_PASSWORD },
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
    data: { provider_key: "mock", label: `Responsive QA ${ts}`, credential: `responsive-cred-${ts}` },
  });
  expect(accRes.ok(), `connect mock ${accRes.status()}`).toBeTruthy();
  const account = await accRes.json();

  const agent = await (await page.request.post("/api/v1/agents", {
    headers: h,
    data: { slug: `responsive-${ts}`, display_name: agentName, description: "Agent uji responsivitas", role_key: "worker" },
  })).json();
  const version = await (await page.request.post(`/api/v1/agents/${agent.id}/versions`, {
    headers: h,
    data: {
      persona_name: agentName,
      system_instruction: "Kamu agent E2E responsivitas dengan instruksi yang cukup panjang untuk diuji pembungkusannya di layar sempit.",
      provider_key: "mock",
      model_key: "mock-default",
    },
  })).json();
  expect((await page.request.post(`/api/v1/agents/${agent.id}/publish`, {
    headers: h, data: { version_id: version.id },
  })).ok()).toBeTruthy();
  expect((await page.request.put(`/api/v1/agents/${agent.id}/accounts`, {
    headers: h,
    data: { bindings: [{ account_id: account.id, role: "primary", priority: 0 }] },
  })).ok()).toBeTruthy();

  const room = await (await page.request.post("/api/v1/rooms", {
    headers: h,
    data: { name: roomName, member_agent_ids: [agent.id] },
  })).json();
  expect((await page.request.post(`/api/v1/rooms/${room.id}/messages`, {
    headers: h,
    data: { body: "Halo dari uji responsivitas, pesan ini cukup panjang untuk membungkus di bubble chat mobile." },
  })).ok()).toBeTruthy();

  const wf = await (await page.request.post("/api/v1/workflows", {
    headers: h,
    data: {
      slug: `responsive-gate-${ts}`,
      name: wfName,
      description: "Workflow uji responsivitas dengan approval gate",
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
  })).json();
  expect((await page.request.post(`/api/v1/workflows/${wf.id}/publish`, { headers: h, data: {} })).ok()).toBeTruthy();
  const runRes = await page.request.post(`/api/v1/workflows/${wf.id}/runs`, {
    headers: h,
    data: { input: { prompt: "uji responsivitas" } },
  });
  expect(runRes.ok(), `run workflow ${runRes.status()}`).toBeTruthy();
  const run = await runRes.json();

  const server = await (await page.request.post("/api/v1/mcp/servers", {
    headers: h,
    data: {
      name: serverName,
      transport: "streamable_http",
      endpoint: "http://127.0.0.1:9/mcp",
      timeout_ms: 5000,
      egress_policy: { allow_local: true },
    },
  })).json();
  expect((await page.request.post(`/api/v1/mcp/servers/${server.id}/tools`, {
    headers: h,
    data: {
      tool_name: "echo_text", description: "Echo teks uji responsivitas",
      risk_level: "low", input_schema: { type: "object", properties: { text: { type: "string" } } },
    },
  })).ok()).toBeTruthy();

  const kb = await (await page.request.post("/api/v1/knowledge", {
    headers: h,
    data: {
      name: kbName,
      source_type: "sop",
      collection: "uji",
      description: "Sumber uji responsivitas",
      content:
        "Prosedur failover kuota: periksa https://contoh.internal/dokumentasi/failover-kuota-standby-yang-sangat-panjang-tanpa-spasi " +
        "lalu hubungi agent standby dan catat hasilnya di log audit workspace untuk ditinjau ulang.",
      agent_ids: [agent.id],
    },
  })).json();
  expect(kb.id, "knowledge source terbuat").toBeTruthy();

  expect((await page.request.post("/api/v1/skills", {
    headers: h,
    data: { name: `Skill Responsive ${ts}`, slug: `skill-responsive-${ts}`, content_ref: "uji" },
  })).ok()).toBeTruthy();

  expect((await page.request.post("/api/v1/tasks", {
    headers: h,
    data: { agent_id: agent.id, title: `Task Responsive ${ts}`, input: { prompt: "uji" } },
  })).ok()).toBeTruthy();

  // Approval pending dari gate (juga membuat notifikasi).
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

  // --- Route publik di 390: mata password target sentuh 44px ---
  for (const path of ["/login", "/register", "/forgot-password", "/oauth-info", "/terms", "/privacy"]) {
    await page.goto(path);
    await page.waitForTimeout(300);
    await auditLayout(page, `390 ${path}`);
  }
  await page.goto("/login");
  const eye = page.getByRole("button", { name: /Tampilkan password/ });
  const eyeBox = await eye.boundingBox();
  expect(eyeBox, "tombol mata password ada").not.toBeNull();
  expect(eyeBox!.height).toBeGreaterThanOrEqual(44);
  expect(eyeBox!.width).toBeGreaterThanOrEqual(44);
  // Font input >=16px di mobile (cegah zoom iOS).
  const inputFont = await page.evaluate(
    () => parseFloat(getComputedStyle(document.querySelector("#login-email")!).fontSize),
  );
  expect(inputFont).toBeGreaterThanOrEqual(16);

  // --- Login UI ---
  await page.fill("#login-email", email);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 15000 });

  const routes: [string, RegExp][] = [
    ["/", /Dashboard|Agent Aktif/],
    ["/agents", /Manajemen Agent|Agent/],
    ["/agents/new", /Buat Muse Agent Baru/],
    [`/agents/${agent.id}`, new RegExp(agentName)],
    ["/accounts", /Multi Account|Akun/],
    ["/gateway", /Gateway/],
    ["/rooms", new RegExp(roomName)],
    ["/rooms/new", /Buat Multi-Agent Room/],
    [`/rooms/${room.id}`, new RegExp(roomName)],
    ["/workflows", /Workflow & Automasi/],
    [`/workflows/${wf.id}`, new RegExp(wfName)],
    [`/workflows/${wf.id}/builder`, /Node Library|Canvas|Builder/],
    [`/workflows/${wf.id}/runs/${run.id}`, /Execution/],
    ["/mcp", /MCP/],
    ["/mcp/new", /Tambah|MCP/],
    [`/mcp/${server.id}`, new RegExp(serverName)],
    ["/skills", /Skills/],
    ["/tasks", /Tasks|Tugas/],
    ["/approvals", /Persetujuan/],
    ["/knowledge", /Knowledge/],
    [`/knowledge/${kb.id}`, new RegExp(kbName)],
    ["/analytics", /Analytics/],
    ["/audit", /Audit/],
    ["/notifications", /Notifikasi/],
    ["/backup", /Backup/],
    ["/settings", /Pengaturan/],
    ["/route-yang-tidak-ada-xyz", /Halaman Tidak Ditemukan/],
  ];

  for (const width of [390, 768]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 1024 });
    for (const [path, text] of routes) {
      await page.goto(path);
      await expect(page.getByText(text).filter({ visible: true }).first(), `${width} ${path} konten kunci`).toBeVisible({
        timeout: 15000,
      });
      await page.waitForTimeout(250);
      await auditLayout(page, `${width} ${path}`);
    }
  }

  // --- Assertion spesifik temuan audit ---
  // 768: sidebar ikon-saja (label teks tersembunyi, ikon+aria tetap ada),
  // judul halaman tidak terjepit.
  await page.setViewportSize({ width: 768, height: 1024 });
  await page.goto("/notifications");
  await expect(page.getByRole("heading", { name: "Notifikasi" })).toBeVisible({ timeout: 15000 });
  const h1Box = await page.getByRole("heading", { name: "Notifikasi" }).boundingBox();
  expect(h1Box!.width, "judul notifikasi 768 tidak terjepit").toBeGreaterThan(150);
  const navLink = page.getByRole("link", { name: "Dashboard", exact: true }).first();
  await expect(navLink).toBeVisible();
  const navBox = await navLink.boundingBox();
  expect(navBox!.width, "sidebar tablet ikon-saja").toBeLessThan(90);

  // 768 approvals: tidak ada Setujui/Tolak langsung (tinjau dulu), teks lebar.
  await page.goto("/approvals");
  await expect(page.getByRole("button", { name: /Tinjau Detail/ }).first()).toBeVisible({ timeout: 15000 });
  await expect(page.getByRole("button", { name: /^Setujui$/ })).toHaveCount(0);
  await auditLayout(page, "768 approvals spesifik");

  // 390 gateway: teks Policy tidak terjepit (dulu w10px).
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/gateway");
  await page.getByRole("tab", { name: /Policy/ }).or(page.getByRole("button", { name: /Policy Gateway/ })).first().click();
  const policyText = page.getByText(/Target privat\/loopback diblokir/).first();
  await expect(policyText).toBeVisible({ timeout: 15000 });
  const policyBox = await policyText.boundingBox();
  expect(policyBox!.width, "teks policy gateway 390 tidak terjepit").toBeGreaterThan(150);
  await auditLayout(page, "390 gateway policy");

  // 390 workflows: panel builder tertutup default, bisa dibuka & ditutup.
  await page.goto("/workflows");
  await expect(page.getByText(wfName).filter({ visible: true }).first()).toBeVisible({ timeout: 15000 });
  await expect(page.getByRole("heading", { name: new RegExp(`Builder: ${wfName}`) })).toBeHidden();
  await page.getByRole("button", { name: /^Panel$/ }).first().click();
  await expect(page.getByRole("heading", { name: new RegExp(`Builder: ${wfName}`) })).toBeVisible({
    timeout: 15000,
  });
  await auditLayout(page, "390 workflows panel terbuka");
  await page.getByRole("button", { name: "Tutup panel builder" }).click();
  await expect(page.getByRole("heading", { name: new RegExp(`Builder: ${wfName}`) })).toBeHidden();

  // 390 builder: canvas di atas library, minimap mati default + bisa dinyalakan.
  await page.goto(`/workflows/${wf.id}/builder`);
  const canvas = page.getByTestId("workflow-canvas");
  await expect(canvas).toBeVisible({ timeout: 15000 });
  const canvasBox = await canvas.boundingBox();
  const libraryBox = await page.getByText("Node Library").first().boundingBox();
  expect(canvasBox!.y, "canvas sebelum library di mobile").toBeLessThan(libraryBox!.y);
  await expect(page.getByTestId("canvas-minimap")).toBeHidden();
  await page.getByRole("button", { name: /^Minimap$/ }).click();
  await expect(page.getByTestId("canvas-minimap")).toBeVisible();
  await auditLayout(page, "390 builder minimap nyala");

  // 390 room: Info & Anggota jadi sheet, composer tetap terlihat.
  await page.goto(`/rooms/${room.id}`);
  await expect(page.getByText(roomName).filter({ visible: true }).first()).toBeVisible({ timeout: 15000 });
  await page.getByRole("button", { name: /Info & Anggota/ }).click();
  const infoSheet = page.getByRole("dialog", { name: "Info & Anggota" });
  await expect(infoSheet).toBeVisible({ timeout: 15000 });
  await expect(infoSheet.getByText(/Anggota Room/)).toBeVisible();
  await infoSheet.getByRole("button", { name: "Tutup panel" }).click();
  await expect(infoSheet).toBeHidden();
  await expect(page.getByPlaceholder(/Tulis pesan|Ketik pesan|pesan/i).first()).toBeVisible();

  // 390 knowledge: aksi Hapus ada di kartu mobile.
  await page.goto("/knowledge");
  await expect(page.getByRole("button", { name: new RegExp(`Hapus ${kbName}`) })).toBeVisible({
    timeout: 15000,
  });

  // 390 analytics: 90 hari diagregasi, tabel jadi list (tidak ada <table> terlihat).
  await page.goto("/analytics");
  await page.getByRole("button", { name: /90 hari/ }).click();
  await expect(page.getByText(/Diagregasi per 7 hari/)).toBeVisible({ timeout: 15000 });
  const visibleTables = await page.evaluate(
    () =>
      [...document.querySelectorAll("table")].filter(
        (t) => t.getBoundingClientRect().width > 0 && getComputedStyle(t).display !== "none",
      ).length,
  );
  expect(visibleTables, "tidak ada tabel mentah terlihat di mobile analytics").toBe(0);
  await auditLayout(page, "390 analytics 90 hari");

  // 390 agent detail: link kembali target sentuh 44px.
  await page.goto(`/agents/${agent.id}`);
  const back = page.getByRole("button", { name: /Kembali ke Manajemen Agent/ });
  await expect(back).toBeVisible({ timeout: 15000 });
  const backBox = await back.boundingBox();
  expect(backBox!.height).toBeGreaterThanOrEqual(44);

  expect(consoleErrors, `console errors: ${consoleErrors.join(" | ")}`).toEqual([]);
});
