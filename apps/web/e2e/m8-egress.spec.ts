import { test, expect, type APIRequestContext, type Page } from "@playwright/test";
import http from "node:http";
import net from "node:net";
import { TEST_PASSWORD } from "./helpers";

// M8-C (proxy/egress per akun, fail-closed) end-to-end.
//
// A real local HTTP proxy (basic auth, absolute-URI + CONNECT) and a
// real local IP-echo server run inside this spec on fixed ports; the
// API under test is pointed at the echo via EGRESS_TEST_URL
// (playwright.config.ts). The account is the mock provider, which
// honors the egress contract with a real TCP dial to the proxy.
// Everything asserted is rendered UI state plus API responses that
// must never contain the proxy password.

const PROXY_PORT = 18791;
const ECHO_PORT = 18792;
const PROXY_USER = "e2eproxyuser";
const PROXY_PASS = "e2eproxypass";

let proxyServer: http.Server;
let echoServer: http.Server;
let proxyHits = 0;
let echoHits = 0;

test.beforeAll(async () => {
  echoServer = http.createServer((req, res) => {
    echoHits++;
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ ip: req.socket.remoteAddress }));
  });
  await new Promise<void>((resolve) => echoServer.listen(ECHO_PORT, "127.0.0.1", resolve));

  proxyServer = http.createServer((req, res) => {
    // Absolute-URI forwarding for plain-http targets.
    const want = "Basic " + Buffer.from(`${PROXY_USER}:${PROXY_PASS}`).toString("base64");
    if (req.headers["proxy-authorization"] !== want) {
      res.writeHead(407, { "Proxy-Authenticate": "Basic" });
      res.end();
      return;
    }
    proxyHits++;
    const target = new URL(req.url ?? "");
    const upstream = http.request(
      { host: target.hostname, port: target.port, path: target.pathname, method: req.method },
      (up) => {
        res.writeHead(up.statusCode ?? 502, up.headers);
        up.pipe(res);
      },
    );
    upstream.on("error", () => { res.writeHead(502); res.end(); });
    req.pipe(upstream);
  });
  proxyServer.on("connect", (req, clientSocket) => {
    const want = "Basic " + Buffer.from(`${PROXY_USER}:${PROXY_PASS}`).toString("base64");
    if (req.headers["proxy-authorization"] !== want) {
      clientSocket.write("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n");
      clientSocket.end();
      return;
    }
    proxyHits++;
    const [host, port] = (req.url ?? "").split(":");
    const upstream = net.connect(Number(port), host, () => {
      clientSocket.write("HTTP/1.1 200 Connection Established\r\n\r\n");
      upstream.pipe(clientSocket);
      clientSocket.pipe(upstream);
    });
    upstream.on("error", () => clientSocket.end());
  });
  await new Promise<void>((resolve) => proxyServer.listen(PROXY_PORT, "127.0.0.1", resolve));
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => proxyServer.close(() => resolve()));
  await new Promise<void>((resolve) => echoServer.close(() => resolve()));
});

async function seedUser(request: APIRequestContext, ts: number) {
  const email = `m8-egress-${ts}@example.com`;
  const reg = await request.post("/api/v1/auth/register", {
    data: { email, display_name: "M8 Egress Tester", password: TEST_PASSWORD },
  });
  expect(reg.ok() || reg.status() === 409).toBeTruthy();
  const loginRes = await request.post("/api/v1/auth/login", {
    data: { email, password: TEST_PASSWORD },
  });
  expect(loginRes.ok()).toBeTruthy();
  const { access_token } = await loginRes.json();
  const headers = { Authorization: `Bearer ${access_token}` };
  const ws = await (await request.get("/api/v1/workspaces", { headers })).json();
  return { headers: { ...headers, "X-Workspace-ID": ws.workspaces[0].id }, email };
}

async function loginAs(page: Page, email: string): Promise<void> {
  await page.goto("/login");
  await page.fill("#login-email", email);
  await page.fill("#login-password", TEST_PASSWORD);
  await page.getByRole("button", { name: /^Masuk$/ }).click();
  await page.waitForURL(/\/$/, { timeout: 10000 });
}

function trackConsoleErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (msg) => {
    if (msg.type() === "error") errors.push(msg.text());
  });
  page.on("pageerror", (err) => errors.push(String(err)));
  return errors;
}

test.setTimeout(120_000);

test("M8-C: atur proxy per akun, uji egress IP keluar nyata, fail-closed saat proxy mati", async ({ page, request }) => {
  const ts = Date.now();
  const seed = await seedUser(request, ts);
  const connRes = await request.post("/api/v1/accounts/connect", {
    headers: seed.headers,
    data: { provider_key: "mock", credential: `egress-e2e-${ts}` },
  });
  expect(connRes.ok()).toBeTruthy();
  const account = await connRes.json();
  expect(account.egress.mode).toBe("direct");

  const consoleErrors = trackConsoleErrors(page);
  await loginAs(page, seed.email);
  await page.goto("/accounts");
  await page.locator("tbody tr").first().click();
  await expect(page.getByText(/Detail Akun/)).toBeVisible();
  await page.getByRole("button", { name: "Egress / Proxy" }).click();
  await expect(page.getByText(/Fail-closed: proxy mati\/salah/)).toBeVisible();

  // Configure the local proxy with credentials.
  await page.getByLabel("Mode egress").selectOption("proxy");
  await page.getByLabel("Skema proxy").selectOption("http");
  await page.getByLabel("Host proxy").fill("127.0.0.1");
  await page.getByLabel("Port", { exact: true }).fill(String(PROXY_PORT));
  await page.getByLabel(/Username proxy/).fill(PROXY_USER);
  await page.getByLabel(/Password proxy/).fill(PROXY_PASS);
  await page.getByRole("button", { name: "Simpan Egress" }).click();
  await expect(page.getByText(/Egress proxy tersimpan/)).toBeVisible({ timeout: 10_000 });

  // Badge in the account list + credentials never returned by the API.
  await expect(page.locator("span.truncate:visible", { hasText: `Proxy http 127.0.0.1:${PROXY_PORT}` }).first()).toBeVisible();
  const detailRes = await request.get(`/api/v1/accounts/${account.id}`, { headers: seed.headers });
  const detailText = await detailRes.text();
  expect(detailText).not.toContain(PROXY_PASS);
  expect(detailText).not.toContain(PROXY_USER);
  const detail = JSON.parse(detailText);
  expect(detail.egress.has_credentials).toBe(true);
  expect(detail.egress.fail_closed).toBe(true);

  // Uji egress: real dial through the proxy, exit IP reported.
  const proxyHitsBefore = proxyHits;
  await page.getByRole("button", { name: /Uji Egress/ }).click();
  await expect(page.getByText(/Egress OK/)).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText(/IP keluar terdeteksi/)).toContainText("127.0.0.1");
  await expect(page.getByText(/latensi \d+ ms/)).toBeVisible();
  expect(proxyHits).toBeGreaterThan(proxyHitsBefore);

  // Health check through the working proxy stays connected.
  const healthRes = await request.post(`/api/v1/accounts/${account.id}/health-check`, { headers: seed.headers });
  expect((await healthRes.json()).connection_status).toBe("connected");

  // Point at a dead proxy: probe fails closed, health degrades with a
  // proxy error (never reconnect_required), echo sees no direct hit.
  const deadRes = await request.put(`/api/v1/accounts/${account.id}/egress`, {
    headers: seed.headers,
    data: { mode: "proxy", scheme: "socks5", host: "127.0.0.1", port: 18799 },
  });
  expect(deadRes.ok()).toBeTruthy();
  const echoHitsBefore = echoHits;
  await page.reload();
  await page.locator("tbody tr").first().click();
  await page.getByRole("button", { name: "Egress / Proxy" }).click();
  await expect(page.locator("span.truncate:visible", { hasText: "Proxy socks5 127.0.0.1:18799" }).first()).toBeVisible();
  await page.getByRole("button", { name: /Uji Egress/ }).click();
  await expect(page.getByText(/Uji egress gagal \(fail-closed\)/)).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText(/proxy_unavailable/)).toBeVisible();
  expect(echoHits).toBe(echoHitsBefore);

  const deadHealth = await request.post(`/api/v1/accounts/${account.id}/health-check`, { headers: seed.headers });
  const deadHealthBody = await deadHealth.json();
  expect(deadHealthBody.connection_status).toBe("degraded");
  expect(deadHealthBody.last_health_error).toContain("proxy");

  // Mobile 390px: badge on the card, egress tab usable.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/accounts");
  await expect(page.locator("span.truncate:visible", { hasText: "Proxy socks5 127.0.0.1:18799" }).first()).toBeVisible({ timeout: 10_000 });
  await page.getByRole("button", { name: "Detail" }).first().click();
  await page.getByRole("button", { name: "Egress / Proxy" }).click();
  await expect(page.getByLabel("Mode egress")).toBeVisible();
  await expect(page.getByRole("button", { name: /Uji Egress/ })).toBeVisible();

  expect(consoleErrors).toEqual([]);
});
