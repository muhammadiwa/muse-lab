// Fetch Muse agent profile (name + email) via headless browser.
// Input: raw Cookie header on stdin, or JSON {"cookie": "...", "proxy":
// {"server": "socks5://host:port", "username": "...", "password": "..."}}
// when the account has an egress proxy (M8-C). With a proxy configured
// the browser launches through it or not at all — never direct.
// Output: one JSON line on stdout:
// {"name":"...","email":"..."} — empty strings when unknown.
// Best-effort only: always exits 0 so callers can fall back gracefully.
//
// Name comes from the title attribute of the name span inside
// [data-hatch-avatar-stage] on muse.ai (the persona the account is logged
// in as, rendered next to the Connected status).
//
// Email phase: the Meta Accounts Center login chooser payload embeds full
// contact_point emails per device-trust account (displayed masked). We
// take the first candidate that passes filters (provider domains, bad
// prefixes and Meta test accounts excluded) — payload order matches the
// account this browser is logged in as (same rule as the reference app).
import { chromium } from "@playwright/test";
import { readFileSync } from "node:fs";

const stdinRaw = readFileSync(0, "utf8").trim();
let cookieHeader = stdinRaw;
let proxy = null;
if (stdinRaw.startsWith("{")) {
  try {
    const parsed = JSON.parse(stdinRaw);
    cookieHeader = String(parsed.cookie || "").trim();
    if (parsed.proxy && parsed.proxy.server) proxy = parsed.proxy;
  } catch {
    cookieHeader = "";
  }
}
const out = (obj) => console.log(JSON.stringify(obj));

const EMAIL_RE = /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/;
const BAD_PREFIX = /^(support|privacy|help|legal|press|noreply|no-reply|info|security|contact|abuse|feedback|sales|terms|hello|team|admin|postmaster|notifications)@/i;
const PROVIDER_DOMAIN = /@(?:[a-z0-9-]+\.)?(?:muse\.ai|hark\.com|cue\.im|meta\.com|facebook\.com)$/i;

function pickEmail(html) {
  const unesc = html.replace(/\\u([0-9a-fA-F]{4})/g, (_, h) => String.fromCharCode(parseInt(h, 16)));
  for (const m of unesc.matchAll(/"contact_point":"([^"]+)"/g)) {
    const email = m[1].trim().toLowerCase();
    if (!EMAIL_RE.test(email) || BAD_PREFIX.test(email) || PROVIDER_DOMAIN.test(email) || /\+pc\d+@/.test(email)) continue;
    return email;
  }
  return "";
}

let browser;
try {
  const cookies = [];
  for (const part of cookieHeader.split(";")) {
    const p = part.trim();
    const i = p.indexOf("=");
    if (i <= 0) continue;
    cookies.push({ name: p.slice(0, i).trim(), value: p.slice(i + 1).trim(), domain: "muse.ai", path: "/", secure: true });
  }
  if (!cookies.length) {
    out({ name: "", email: "" });
    process.exit(0);
  }
  const launchOpts = { headless: true };
  if (proxy) {
    // Fail-closed: a proxy was configured for this account, so the
    // browser must use it. Chromium proxy failure = empty profile,
    // never a direct retry.
    launchOpts.proxy = {
      server: String(proxy.server),
      ...(proxy.username ? { username: String(proxy.username) } : {}),
      ...(proxy.password ? { password: String(proxy.password) } : {}),
    };
  }
  browser = await chromium.launch(launchOpts);
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  for (const c of cookies) {
    try { await ctx.addCookies([c]); } catch {}
  }
  for (const domain of ["accountscenter.meta.com", ".meta.com", ".facebook.com"]) {
    for (const c of cookies) {
      try { await ctx.addCookies([{ ...c, domain }]); } catch {}
    }
  }
  const page = await ctx.newPage();
  await page.goto("https://muse.ai/", { waitUntil: "domcontentloaded", timeout: 60000 });
  await page.waitForFunction(() => {
    const stage = document.querySelector('[data-hatch-avatar-stage]');
    if (!stage) return false;
    return [...stage.querySelectorAll("*")].some((e) => (e.getAttribute && e.getAttribute("title")) || (e.children.length === 0 && e.textContent.trim().length >= 2));
  }, { timeout: 30000 }).catch(() => {});

  const name = await page.evaluate(() => {
    const stage = document.querySelector('[data-hatch-avatar-stage]');
    if (!stage) return "";
    const titled = stage.querySelector('[title]');
    if (titled) return titled.getAttribute("title") || "";
    const leaf = [...stage.querySelectorAll("*")].find((e) => e.children.length === 0 && e.textContent.trim().length >= 2);
    return leaf ? leaf.textContent.trim() : "";
  });

  let email = "";
  try {
    const mp = await ctx.newPage();
    await mp.goto("https://accountscenter.meta.com/", { waitUntil: "domcontentloaded", timeout: 60000 });
    await mp.waitForTimeout(8000);
    email = pickEmail(await mp.content());
    await mp.close().catch(() => {});
  } catch {}
  out({ name: name || "", email });
} catch {
  out({ name: "", email: "" });
} finally {
  if (browser) await browser.close().catch(() => {});
}
