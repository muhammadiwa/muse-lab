// Fetch Muse agent profile (name + avatar + email) via headless browser.
// Input: raw Cookie header on stdin. Output: one JSON line on stdout:
// {"name":"...","avatar":"data:image/...","email":"..."} — empty when unknown.
// Best-effort only: always exits 0 so callers can fall back gracefully.
// Email phase: the Meta Accounts Center login chooser payload embeds full
// contact_point emails per account (displayed masked). We pick the
// Facebook-linked account (EntFacebookPerson) — the numeric viewer_id
// identity — when exactly one qualifies; ambiguous stays empty.
//
// The avatar is not in the chat-nav stage (empty div there); the rendered
// profile panel shows it as a square blob: <img>. We pick the square
// blob/data img whose src is reused most (nav thumb + profile), which
// excludes non-square blob media such as space previews.
import { chromium } from "@playwright/test";
import { readFileSync } from "node:fs";

const cookieHeader = readFileSync(0, "utf8").trim();
const out = (obj) => console.log(JSON.stringify(obj));

const EMAIL_RE = /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/;
const BAD_PREFIX = /^(support|privacy|help|legal|press|noreply|no-reply|info|security|contact|abuse|feedback|sales|terms|hello|team|admin|postmaster|notifications)@/i;
const PROVIDER_DOMAIN = /@(?:[a-z0-9-]+\.)?(?:muse\.ai|hark\.com|cue\.im|meta\.com|facebook\.com)$/i;

function pickEmail(html) {
  const unesc = html.replace(/\\u([0-9a-fA-F]{4})/g, (_, h) => String.fromCharCode(parseInt(h, 16)));
  const hits = [];
  for (const m of unesc.matchAll(/"contact_point":"([^"]+)"/g)) {
    const email = m[1].trim().toLowerCase();
    if (!EMAIL_RE.test(email) || BAD_PREFIX.test(email) || PROVIDER_DOMAIN.test(email) || /\+pc\d+@/.test(email)) continue;
    const prevCp = unesc.lastIndexOf('"contact_point":"', m.index - 1);
    const nextCp = unesc.indexOf('"contact_point":"', m.index + 10);
    const winStart = prevCp >= 0 ? prevCp : Math.max(0, m.index - 1500);
    const winEnd = nextCp >= 0 ? nextCp : Math.min(unesc.length, m.index + 1500);
    const fbLinked = unesc.slice(winStart, winEnd).includes("EntFacebookPerson");
    if (!hits.some((h) => h.email === email)) hits.push({ email, fbLinked });
  }
  const linked = hits.filter((h) => h.fbLinked);
  if (linked.length === 1) return linked[0].email;
  if (hits.length === 1) return hits[0].email;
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
    out({ name: "", avatar: "" });
    process.exit(0);
  }
  browser = await chromium.launch({ headless: true });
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
  await page.waitForFunction(() => {
    return [...document.querySelectorAll("img")].some((im) =>
      (im.src || "").startsWith("blob:") && im.complete && im.naturalWidth > 0 && im.naturalWidth === im.naturalHeight);
  }, { timeout: 30000 }).catch(() => {});

  const info = await page.evaluate(() => {
    const stage = document.querySelector('[data-hatch-avatar-stage]');
    let name = "";
    if (stage) {
      const titled = stage.querySelector('[title]');
      if (titled) name = titled.getAttribute("title") || "";
      if (!name) {
        const leaf = [...stage.querySelectorAll("*")].find((e) => e.children.length === 0 && e.textContent.trim().length >= 2);
        if (leaf) name = leaf.textContent.trim();
      }
    }
    const groups = new Map();
    for (const im of document.querySelectorAll("img")) {
      const src = im.src || "";
      if (!(src.startsWith("blob:") || src.startsWith("data:"))) continue;
      if (!im.complete || im.naturalWidth <= 0 || im.naturalWidth !== im.naturalHeight) continue;
      const r = im.getBoundingClientRect();
      const area = r.width * r.height;
      if (area <= 0) continue;
      const g = groups.get(src) || { src, count: 0, area: 0 };
      g.count += 1;
      g.area = Math.max(g.area, area);
      groups.set(src, g);
    }
    const best = [...groups.values()].sort((a, b) => b.count - a.count || b.area - a.area)[0];
    return { name, src: best ? best.src : "" };
  });

  let avatar = "";
  if (info.src) {
    avatar = await page.evaluate(async (src) => {
      try {
        const r = await fetch(src, { credentials: "include" });
        if (!r.ok) return "";
        const b = await r.blob();
        return await new Promise((res) => {
          const fr = new FileReader();
          fr.onload = () => res(fr.result);
          fr.onerror = () => res("");
          fr.readAsDataURL(b);
        });
      } catch {
        return "";
      }
    }, info.src);
    if (avatar && avatar.length > 480000) avatar = "";
  }
  let email = "";
  try {
    const mp = await ctx.newPage();
    await mp.goto("https://accountscenter.meta.com/", { waitUntil: "domcontentloaded", timeout: 60000 });
    await mp.waitForTimeout(8000);
    email = pickEmail(await mp.content());
    await mp.close().catch(() => {});
  } catch {}
  out({ name: info.name || "", avatar: avatar || "", email });
} catch {
  out({ name: "", avatar: "" });
} finally {
  if (browser) await browser.close().catch(() => {});
}
