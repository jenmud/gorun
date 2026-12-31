// Drives gorun's web UI with Playwright and screenshots each step, for record.sh.
//   node capture.mjs <shop url> <url of steps/before> <out dir> <receiver port> <state dir>
// It takes the posts of an outbound webhook on the receiver port and saves the regular check's to outdated.json.
import { chromium } from "playwright-core";
import fs from "node:fs";
import http from "node:http";

const [base, before, out, rxPort, state] = process.argv.slice(2);
const posts = [];
const srv = http.createServer((rq, rs) => {
  let body = "";
  rq.on("data", (c) => (body += c));
  rq.on("end", () => { try { posts.push(JSON.parse(body)); } catch {} rs.end("ok"); });
});
await new Promise((r) => srv.listen(Number(rxPort), "127.0.0.1", r));

const b = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] });
const ctx = await b.newContext({ colorScheme: "dark", viewport: { width: 1100, height: 680 }, deviceScaleFactor: 2, timezoneId: "UTC" });
const p = await ctx.newPage();
p.setDefaultTimeout(8000);
const shot = async (name) => { await p.mouse.move(0, 0); await p.waitForTimeout(300); await p.screenshot({ path: `${out}/${name}.png` }); };
const go = async (path, wait = 1200) => { await p.goto(base + path); await p.waitForTimeout(wait); };
// under scrolls so that el sits just below the page's fixed header
const under = async (el) => { await el.evaluate((e) => scrollBy(0, e.getBoundingClientRect().top - 70)); await p.waitForTimeout(400); };
const card = () => p.locator("details.group\\/run").first();
// live is the Live page from its heading down, without the space under its last card
const live = async (name) => {
  await p.setViewportSize({ width: 1100, height: 900 }); // room for the button under the steps
  await p.mouse.move(0, 0); await p.waitForTimeout(300);
  const [y, end] = await p.evaluate(() => [document.querySelector("h1").getBoundingClientRect().top - 8,
    Math.max(...[...document.querySelectorAll("main .card")].map((e) => e.getBoundingClientRect().bottom)) + 28]);
  await p.screenshot({ path: `${out}/${name}.png`, clip: { x: 0, y, width: 1100, height: Math.min(end, 900) - y } });
  await p.setViewportSize({ width: 1100, height: 680 });
};
const text = (t, ms = 20000) => p.getByText(t).first().waitFor({ timeout: ms });
const save = async () => Promise.all([p.waitForNavigation(), p.click("form[action='/bundles/edit'] button:has-text('Save bundle')")]);

// admin, whose password record.sh sets, adds alice: a run needs a signed-in user
await p.request.post(base + "/login", { form: { name: "admin", password: "demo-password-admin", next: "/" } });
await go("/users");
await p.fill("form[action='/users/add'] input[name=name]", "alice");
await p.fill("form[action='/users/add'] input[name=password]", "demo-password-alice");
await p.check("form[action='/users/add'] input[name=admin]");
await Promise.all([p.waitForNavigation(), p.click("form[action='/users/add'] button")]);
await p.request.post(base + "/login", { form: { name: "alice", password: "demo-password-alice", next: "/" } });
await go("/webhooks");
await p.fill("form[action='/webhooks/add'] input[name=name]", "team-channel");
await p.fill("form[action='/webhooks/add'] input[name=url]", `http://127.0.0.1:${rxPort}/`);
await p.selectOption("form[action='/webhooks/add'] select[name=format]", "json");
await Promise.all([p.waitForNavigation(), p.click("form[action='/webhooks/add'] button")]);

// Run: all four servers, web-3's steps open, then Check only
await go("/run");
for (const s of ["web-1", "web-2", "web-3", "db-1"]) await p.check(`input[name=server][value=${s}]`);
await p.waitForTimeout(1200); await shot("run-where");
await p.locator("summary:has-text('web-3')").last().click(); await p.waitForTimeout(500);
await under(p.getByRole("heading", { name: "What will run" })); await shot("run-steps");
await p.getByText("Check only", { exact: true }).first().click(); await p.waitForTimeout(800);
await p.getByText("Check only", { exact: true }).first().scrollIntoViewIfNeeded(); await shot("run-check");
await p.click("button:has-text('Dry run')");
await text(/steps will change on/); await p.waitForTimeout(800);
await under(card()); await shot("dry");
for (const s of ["web-2", "web-3"]) await p.locator(`details.group\\/srv:has-text('${s}') > summary`).first().click();
await under(p.locator("details.group\\/srv:has-text('web-2')").first()); await shot("dry-steps");
await p.click("button:has-text('Run 5 changes')");
await text("Try again from here"); await p.waitForTimeout(1500);
await under(card()); await shot("fail");
const web3 = () => p.locator("details.group\\/srv:has-text('web-3')").first();
await under(web3()); await shot("fail-step");

// free the space, then try again from the failed step
fs.rmSync(`${state}/web-3/full`);
await p.click("button:has-text('Try again from here')"); await p.waitForTimeout(700);
await under(web3()); await shot("retry");
await p.waitForTimeout(5000); await under(web3()); await shot("retried");

// the doctor's warnings on the file without checks
await p.goto(before + "/lint"); await p.waitForTimeout(1200); await shot("lint");

// the regular check: turn it on, see it well, then lose web-2's files and have it look again
await go("/");
await p.click("button:has-text('Clear finished')"); await p.waitForTimeout(600);
await go("/bundles?edit=shop-site");
await p.check("input[name=watch]");
await under(p.getByText("Edit bundle").first()); await p.evaluate(() => scrollBy(0, -70)); await shot("watch-on");
await save();
await go("/", 3500); await live("watch-good");
fs.rmSync(`${state}/web-2/site`);
await go("/bundles?edit=web-basics", 600); await p.check("input[name=watch]"); await save(); // a new bundle to watch: checked at once
await go("/", 3500);
await p.locator("[data-watch] summary").first().click(); await p.waitForTimeout(600);
const inner = p.locator("[data-watch] details.group\\/srv > summary").first();
if (!(await inner.evaluate((e) => e.parentElement.open))) { await inner.click(); await p.waitForTimeout(500); }
await live("watch-open");
const post = posts.find((x) => x.event === "outdated");
if (!post) throw new Error("no outdated post: " + JSON.stringify(posts.map((x) => x.event)));
fs.writeFileSync(`${out}/outdated.json`, JSON.stringify(post, null, 2) + "\n");
await p.click("[data-watch] button:has-text('Run 1 change')");
await p.waitForTimeout(8000); await go("/", 2500); await live("watch-fixed");
await b.close(); srv.close();
