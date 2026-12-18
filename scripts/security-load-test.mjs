// Security + light load test dasar (M7 item 9) terhadap stack yang jalan.
//
//   BASE_URL=http://127.0.0.1:8080 TEST_EMAIL=... TEST_PASSWORD=... \
//     node scripts/security-load-test.mjs
//
// Ini BUKAN penetration test penuh: cek header/cookie/endpoint publik,
// authz dasar, rate limit, CORS, body besar, webhook secret salah, lalu
// beban ringan endpoint kunci dengan angka apa adanya (status, latensi
// min/mean/p95/max). Keluar non-zero bila ada cek keamanan yang gagal.
const BASE = (process.env.BASE_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
const EMAIL = process.env.TEST_EMAIL || "";
const PASSWORD = process.env.TEST_PASSWORD || "";

let failures = 0;
function check(name, ok, detail = "") {
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? " — " + detail : ""}`);
  if (!ok) failures++;
}

async function req(method, path, { token, body, headers = {}, rawBody } = {}) {
  const started = performance.now();
  const res = await fetch(BASE + path, {
    method,
    headers: {
      ...(body !== undefined || rawBody !== undefined ? { "Content-Type": "application/json" } : {}),
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...headers,
    },
    body: rawBody !== undefined ? rawBody : body !== undefined ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try { json = JSON.parse(text); } catch { /* bukan JSON */ }
  return { status: res.status, headers: res.headers, text, json, ms: performance.now() - started };
}

function stats(samples) {
  const sorted = [...samples].sort((a, b) => a - b);
  const mean = samples.reduce((a, b) => a + b, 0) / samples.length;
  const p95 = sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * 0.95))];
  return `min=${sorted[0].toFixed(1)}ms mean=${mean.toFixed(1)}ms p95=${p95.toFixed(1)}ms max=${sorted[sorted.length - 1].toFixed(1)}ms`;
}

async function load(name, total, concurrency, fn) {
  const latencies = [];
  const statuses = {};
  let next = 0;
  const started = performance.now();
  async function worker() {
    while (next < total) {
      next++;
      const r = await fn();
      latencies.push(r.ms);
      statuses[r.status] = (statuses[r.status] || 0) + 1;
    }
  }
  await Promise.all(Array.from({ length: concurrency }, worker));
  const secs = (performance.now() - started) / 1000;
  console.log(`LOAD  ${name}: ${total} req, concurrency=${concurrency}, ${secs.toFixed(2)}s, ${(total / secs).toFixed(1)} req/s, status=${JSON.stringify(statuses)}, ${stats(latencies)}`);
  return statuses;
}

// --- Header keamanan API ---
const health = await req("GET", "/healthz");
check("GET /healthz 200", health.status === 200, `status=${health.status}`);
for (const [header, want] of [
  ["x-content-type-options", "nosniff"],
  ["x-frame-options", "DENY"],
  ["referrer-policy", "no-referrer"],
]) {
  check(`header ${header}`, (health.headers.get(header) || "").includes(want), health.headers.get(header) || "(tidak ada)");
}
check("header content-security-policy API", (health.headers.get("content-security-policy") || "").includes("default-src 'none'"),
  health.headers.get("content-security-policy") || "(tidak ada)");
check("header permissions-policy", !!health.headers.get("permissions-policy"));

// --- Endpoint terproteksi tanpa token ---
for (const path of ["/api/v1/me", "/api/v1/workflows", "/api/v1/agents", "/api/v1/backup/history"]) {
  const r = await req("GET", path);
  check(`tanpa token ${path} -> 401`, r.status === 401, `status=${r.status}`);
  check(`tanpa token ${path} tidak membocorkan data`, !/password|secret|token/i.test(r.text.replace(/unauthenticated|token tidak valid/gi, "")));
}

// --- CORS origin asing tidak dapat kredensial ---
const cors = await req("GET", "/api/v1/me", { headers: { Origin: "https://evil.example.com" } });
check("CORS origin asing tanpa allow-credentials",
  cors.headers.get("access-control-allow-credentials") !== "true" &&
  cors.headers.get("access-control-allow-origin") !== "https://evil.example.com",
  `acao=${cors.headers.get("access-control-allow-origin")} acac=${cors.headers.get("access-control-allow-credentials")}`);

// --- Body terlalu besar ditolak ---
const big = await req("POST", "/api/v1/auth/login", { rawBody: JSON.stringify({ email: "a@b.c", password: "x".repeat(90 * 1024 * 1024) }) });
check("body >80MiB ditolak (tidak diproses)", [400, 413, 422].includes(big.status), `status=${big.status}`);

// --- Webhook secret salah tidak membuat run (404 menyamar) ---
const hook = await req("POST", "/api/v1/hooks/workflows/00000000-0000-0000-0000-000000000000", {
  body: { prompt: "uji" }, headers: { "X-Webhook-Secret": "salah" },
});
check("webhook workflow tak dikenal -> 404", hook.status === 404, `status=${hook.status}`);

// --- Login, cookie, logout revoke ---
let token = "";
if (EMAIL && PASSWORD) {
  await req("POST", "/api/v1/auth/register", { body: { email: EMAIL, display_name: "Load Test", password: PASSWORD } });
  const login = await req("POST", "/api/v1/auth/login", { body: { email: EMAIL, password: PASSWORD } });
  check("login 200", login.status === 200, `status=${login.status}`);
  token = login.json?.access_token || login.json?.token || "";
  const cookie = login.headers.get("set-cookie") || "";
  check("cookie refresh HttpOnly", /muse_refresh=/.test(cookie) && /HttpOnly/i.test(cookie), cookie ? "ada" : "(tidak ada)");
  check("cookie refresh SameSite=Lax", /SameSite=Lax/i.test(cookie));
  check("refresh token tidak di body", !JSON.stringify(login.json || {}).includes("refresh_token"));

  const me = await req("GET", "/api/v1/me", { token });
  check("GET /me dengan token 200", me.status === 200, `status=${me.status}`);

  // Beban ringan endpoint kunci (di bawah rate limit lokal).
  await load("GET /healthz", 300, 20, () => req("GET", "/healthz"));
  await load("GET /readyz", 150, 10, () => req("GET", "/readyz"));
  await load("GET /api/v1/me (auth)", 150, 10, () => req("GET", "/api/v1/me", { token }));
  await load("GET /api/v1/workflows (auth)", 100, 10, () => req("GET", "/api/v1/workflows", { token }));
  await load("POST /api/v1/auth/login salah", 30, 5, () =>
    req("POST", "/api/v1/auth/login", { body: { email: EMAIL, password: "salah-total-123" } }));

  const logout = await req("POST", "/api/v1/auth/logout", { token, body: {} });
  check("logout 200", logout.status === 200, `status=${logout.status}`);
  const after = await req("GET", "/api/v1/me", { token });
  check("token setelah logout ditolak 401", after.status === 401, `status=${after.status}`);
} else {
  console.log("SKIP  login/load auth (TEST_EMAIL/TEST_PASSWORD tidak diset)");
  await load("GET /healthz", 300, 20, () => req("GET", "/healthz"));
}

console.log(failures === 0 ? "\nSEMUA CEK KEAMANAN LULUS" : `\n${failures} CEK GAGAL`);
process.exit(failures === 0 ? 0 : 1);
