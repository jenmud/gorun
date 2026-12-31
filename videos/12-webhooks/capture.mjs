// Drives gorun's web UI with Playwright and screenshots each step, for record.sh.
//   node capture.mjs <base url> <out dir> <receiver port>
// It also runs a small receiver on the given port that takes gorun's posts, checks their
// signatures and lists them, and saves the answers to the token calls as JSON for build.py.
import { chromium } from "playwright-core";
import crypto from "node:crypto";
import fs from "node:fs";
import http from "node:http";

const [base, out, rxPort] = process.argv.slice(2);
const receiver = `http://127.0.0.1:${rxPort}`;

// the receiver: POST /gorun takes a post, POST /secret sets the secret to check them with
const posts = [];
let secret = "";
const srv = http.createServer((rq, rs) => {
  let body = "";
  rq.on("data", (c) => (body += c));
  rq.on("end", () => {
    if (rq.method === "POST" && rq.url === "/secret") { secret = body; return rs.end("ok"); }
    if (rq.method === "POST") {
      const sig = String(rq.headers["x-gorun-signature-256"] || "");
      const want = "sha256=" + crypto.createHmac("sha256", secret).update(body).digest("hex");
      let msg = {};
      try { msg = JSON.parse(body); } catch {}
      posts.unshift({ at: new Date().toISOString().slice(11, 19), event: rq.headers["x-gorun-event"] || msg.event, ok: !!secret && sig === want, msg, body });
      return rs.end("ok");
    }
    rs.setHeader("content-type", "text/html");
    rs.end(page());
  });
});
await new Promise((r) => srv.listen(Number(rxPort), "127.0.0.1", r));
const esc = (s) => String(s ?? "").replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]);
const page = () => `<!doctype html><meta charset="utf-8"><title>Receiver</title>
<style>body{margin:0;background:#0b0b0f;color:#e4e4e7;font:14px/1.5 ui-sans-serif,system-ui,sans-serif}
header{padding:16px 24px;border-bottom:1px solid #27272a;display:flex;gap:12px;align-items:baseline}header b{font-size:17px}header code{color:#a1a1aa}
main{padding:18px 24px;display:grid;gap:12px}.p{border:1px solid #27272a;border-radius:12px;background:#18181b;padding:12px 16px}
.h{display:flex;gap:10px;align-items:center;font-size:12px;color:#a1a1aa}.e{border-radius:6px;padding:1px 8px;font-weight:600;text-transform:uppercase;font-size:11px;background:#3f3f46;color:#fff}
.started{background:#1e3a8a}.failed{background:#7f1d1d}.changed{background:#854d0e}.finished{background:#14532d}.ok{color:#34d399}.bad{color:#f87171}
.t{margin:6px 0 0;color:#f4f4f5}.f{margin-top:6px;font:12px ui-monospace,monospace;color:#a1a1aa}</style>
<header><b>Example receiver</b><code>POST /gorun</code></header><main>${posts.map((p) => {
  const r = p.msg.run || {};
  return `<div class="p"><div class="h"><span class="e ${esc(p.event)}">${esc(p.event)}</span><span>${p.at}</span>` +
    (p.ok ? '<span class="ok">✓ signature verified</span>' : '<span class="bad">✗ signature</span>') + `</div><p class="t">${esc(p.msg.text)}</p>` +
    (r.id ? `<div class="f">X-Gorun-Event: ${esc(p.event)} · run.servers ${(r.servers || []).length} · changed ${r.changed ?? 0} · failed ${r.failed ?? 0}</div>` : "") + "</div>";
}).join("")}</main>`;

const b = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] });
const ctx = await b.newContext({ colorScheme: "dark", viewport: { width: 1100, height: 680 }, deviceScaleFactor: 2, timezoneId: "UTC" });
const p = await ctx.newPage();
p.on("dialog", (d) => d.accept());
const shot = async (name) => p.screenshot({ path: `${out}/${name}.png` });
const go = async (path, wait = 1200) => { await p.goto(base + path); await p.waitForTimeout(wait); };
const top = async () => { await p.evaluate(() => scrollTo(0, 0)); };
const save = (name, v) => fs.writeFileSync(`${out}/${name}`, typeof v === "string" ? v : JSON.stringify(v, null, 2) + "\n");

// admin, whose password record.sh sets, adds alice: making a token needs a signed-in user
await p.request.post(base + "/login", { form: { name: "admin", password: "demo-password-admin", next: "/" } });
await go("/users");
await p.fill("form[action='/users/add'] input[name=name]", "alice");
await p.fill("form[action='/users/add'] input[name=password]", "demo-password-alice");
await p.check("form[action='/users/add'] input[name=admin]");
await Promise.all([p.waitForNavigation(), p.click("form[action='/users/add'] button")]);
await p.request.post(base + "/login", { form: { name: "alice", password: "demo-password-alice", next: "/" } });

await go("/webhooks"); await shot("page-empty");

// a token tied to the deploy bundle, on the three prod web servers
const tf = "form[action='/webhooks/tokens/add']";
await p.fill(`${tf} input[name=name]`, "github-deploy");
await p.fill(`${tf} input[name=servers]`, "web-1,web-2,web-3");
await p.selectOption(`${tf} select[name=target_kind]`, "bundle");
await p.fill(`${tf} input[name=target]`, "deploy");
await p.locator(tf).scrollIntoViewIfNeeded(); await shot("token-form");
await Promise.all([p.waitForNavigation(), p.click(`${tf} button`)]);
await p.waitForTimeout(500); await top(); await shot("token-made");
const token = (await p.locator("[data-new-token]").textContent()).trim();
save("token.txt", token);

// call it: the token's own target, a server it may not use, and a check-only run picked in a body
const call = async (name, url, init = {}) => {
  const rs = await fetch(url, { method: "POST", ...init });
  save(name, { status: rs.status, body: await rs.json().catch(() => ({})) });
};
const hook = base + "/hooks/" + token;
await call("call-default.json", hook);
await p.waitForTimeout(9000);
await call("call-refused.json", hook + "?server=staging-1");
await call("call-body.json", hook, { headers: { "Content-Type": "application/json" }, body: JSON.stringify({ servers: ["web-1"], check: true }) });
await p.waitForTimeout(4000);

await go("/webhooks");
await p.getByText("Recent calls").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 220)); await p.waitForTimeout(300);
await shot("calls");
await p.locator("main table a[href*='/history/']").last().click(); await p.waitForTimeout(1500);
await shot("hook-run");
await go("/history", 1500); await shot("history");

// an outbound webhook to the receiver, on every event, with a secret made for it
const hf = "form[action='/webhooks/add']";
await go("/webhooks");
await p.fill(`${hf} input[name=name]`, "deploys-channel");
await p.fill(`${hf} input[name=url]`, receiver + "/gorun");
await p.selectOption(`${hf} select[name=format]`, "json");
for (const e of ["started", "finished", "changed"]) await p.check(`${hf} input[name=event][value=${e}]`);
await p.locator(hf).scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 120)); await p.waitForTimeout(300);
await shot("hook-form");
await Promise.all([p.waitForNavigation(), p.click(`${hf} button`)]);
await p.waitForTimeout(500); await top(); await shot("hook-made");
await fetch(receiver + "/secret", { method: "POST", body: (await p.locator("[data-new-secret]").textContent()).trim() });
await Promise.all([p.waitForNavigation(), p.click("button:has-text('Send a test')")]);
await p.waitForTimeout(800);
await p.getByText("Get told about runs").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, -60)); await p.waitForTimeout(300);
await shot("hook-tested");

// a deploy through the token: its posts arrive as it starts and as it ends
await fetch(hook, { method: "POST" });
await p.waitForTimeout(14000);
await p.setViewportSize({ width: 1100, height: 400 });
await p.goto(receiver); await p.waitForTimeout(600); await shot("receiver");
await p.setViewportSize({ width: 1100, height: 680 });
const done = posts.find((x) => x.event !== "started" && x.event !== "test" && x.msg.run);
if (done) save("payload.json", done.msg);
await go("/webhooks");
await p.getByText("Get told about runs").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, -60)); await p.waitForTimeout(300);
await shot("hook-list");

await b.close();
srv.close();
