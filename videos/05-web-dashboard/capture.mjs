// Drives gorun's web UI with Playwright and screenshots it, for record.sh.
//   node capture.mjs <base url> <out dir> <record dir>
// gorun web starts with no Gorunfile, so it keeps them in its database: the capture creates
// "base" and "web" there and imports record/base.toml and record/Gorunfile into them.
import { chromium } from "playwright-core";
const [base, out, rec] = process.argv.slice(2);
const b = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] });
const ctx = await b.newContext({ colorScheme: "dark", viewport: { width: 1100, height: 680 }, deviceScaleFactor: 2, timezoneId: "UTC" });
const p = await ctx.newPage();
p.on("dialog", (d) => d.accept()); // Import and Delete ask first
const shot = async (name) => p.screenshot({ path: `${out}/${name}.png` });
const go = async (path, wait = 1200) => { await p.goto(base + path); await p.waitForTimeout(wait); };
const click = async (sel) => { await p.locator(sel).first().click().catch(() => {}); await p.waitForTimeout(500); };
// under scrolls so that el sits just below the page's fixed header
const under = async (el) => { await el.evaluate((e) => scrollBy(0, e.getBoundingClientRect().top - 130)); await p.waitForTimeout(400); };
const top = async () => { await p.evaluate(() => scrollTo(0, 0)); };

// create opens a new stored Gorunfile and imports file into it
async function create(name, file) {
  await go("/gorunfiles");
  await p.fill("form[action='/gorunfiles/new'] input[name=name]", name);
  await p.click("button:has-text('Create and open')"); await p.waitForURL(/\/config/, { waitUntil: "domcontentloaded" });
  await go("/config/settings", 600); // Import is on Set up → Settings
  await p.setInputFiles("form[action='/config/import'] input[type=file]", `${rec}/${file}`);
  await p.click("form[action='/config/import'] button:has-text('Import')"); await p.click("[data-ask-ok]"); await p.waitForURL(/flash=Imported/, { waitUntil: "domcontentloaded" });
  await p.waitForTimeout(800);
}

await go("/gorunfiles"); await shot("gorunfiles-first");
await create("base", "base.toml");
await create("web", "Gorunfile");
await top(); await shot("config-imported");
// Servers: the add form, with its tasks picked from the list (nothing is added)
await go("/config");
await click("summary:has-text('Add a server')");
const addServer = p.locator("form[action='/config/add']:has(input[name=kind][value=host])").first();
await addServer.locator("input[name=name]").fill("web-5");
await addServer.locator("input[name=hostname]").fill("10.0.0.15");
await addServer.locator("input[name=ssh_user]").fill("deploy");
for (const t of ["update", "@webapp"]) await addServer.locator(`[data-picker-option='${t}']`).click();
await addServer.locator("[data-task-picker]").scrollIntoViewIfNeeded(); await p.waitForTimeout(300);
await shot("server-form");
await go("/gorunfiles");
await p.click("form[action='/gorunfiles/delete']:has(input[value=default]) button", { timeout: 5000 }).catch(() => {}); await p.waitForTimeout(1000);
await go("/gorunfiles"); await shot("gorunfiles");
await go("/config/settings");
await p.locator("text=Switch or create").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 160)); await p.waitForTimeout(300);
await shot("config-gorunfile");

// running needs a signed-in user: admin, whose password record.sh sets, adds alice, an admin,
// who adds a second who isn't one
await p.request.post(base + "/login", { form: { name: "admin", password: "demo-password-admin", next: "/" } });
await go("/users"); await shot("users-first");
const addUser = async (name, admin) => {
  await p.fill("form[action='/users/add'] input[name=name]", name);
  await p.fill("form[action='/users/add'] input[name=password]", "demo-password-" + name);
  if (admin) await p.check("form[action='/users/add'] input[name=admin]");
  await Promise.all([p.waitForNavigation(), p.click("form[action='/users/add'] button")]);
};
await addUser("alice", true);
await p.request.post(base + "/login", { form: { name: "alice", password: "demo-password-alice", next: "/" } }); await go("/users");
await addUser("bob");
await p.waitForTimeout(400); await shot("users");

// two runs that pass first, so Live's stats and Recent runs have something to show
async function run(servers, pick, wait) {
  await go("/run");
  for (const s of servers) await p.check(`input[name=server][value=${s}]`);
  await p.check("input[name=what][value=tasks]");
  await p.check(pick);
  await p.click("button:has-text('Run now')");
  await p.waitForTimeout(wait);
}
await run(["db-1", "web-4"], "input[name=task][value=disk]", 4000);
await run(["db-1"], "input[name=task][value=update]", 9000);
await p.click("button:has-text('Clear finished')").catch(() => {}); await p.waitForTimeout(800);
await go("/"); await shot("live-empty");
await go("/run");
for (const s of ["web-1", "web-2", "web-3", "web-4"]) await p.check(`input[name=server][value=${s}]`);
await p.check("input[name=what][value=bundle]"); await p.check("input[name=bundle][value=webapp]");
await shot("run-picker");
await p.click("button:has-text('Run now')");
await p.waitForTimeout(3000);
await shot("live-run"); // a run started here opens by itself
await click("details.group\\/srv:has-text('web-1') > summary"); await under(p.locator("details.group\\/run").first()); await shot("live-srv");
await go("/map", 2500); await shot("map-run"); // while it is still going
await p.waitForTimeout(12000);
await go("/", 1200); // the run is still open, as it was left
await shot("live-done");
await shot("live-attention");
await under(p.locator("details.group\\/srv:has-text('web-3')").first()); await shot("live-fail"); // a server that fails opens by itself
// Stats: the charts, then the server and task tables
await go("/stats?range=1h", 2500); await shot("stats");
await under(p.getByRole("heading", { name: "Servers", exact: true }).first()); await shot("stats-tables");
await go("/history", 1500); await shot("history"); await shot("timeline");
await p.click("#timeline button:has-text('Time spent')"); await p.waitForTimeout(600);
await under(p.locator("#timeline")); await shot("time-spent");
await p.click("#timeline button:has-text('Time spent')"); await top();
await go("/map", 1200); await p.click("[data-server='web-3']"); await p.waitForTimeout(700); await shot("map-card");
await go("/history", 1500);
// tick the two older runs: Delete selected (nothing is deleted here)
const ticks = p.locator("input[name=run]:not(:disabled)");
const nTicks = await ticks.count();
for (let i = Math.max(nTicks - 2, 0); i < nTicks; i++) await ticks.nth(i).check();
await under(p.locator("main table").first()); await shot("history-pick");
await go("/history", 1500);
await p.click("main table a[href^='/history/']"); await p.waitForTimeout(1500); await shot("run-page");
await p.getByText("exit 7").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 220)); await p.waitForTimeout(400); await shot("run-fail");
// run it again on the failed server only, then let that run finish
await p.click("button:has-text('Run again on')"); await p.waitForTimeout(2500);
await click("details.group\\/srv:has-text('web-3') > summary"); await top(); await shot("run-again");
await p.waitForTimeout(12000);
await go("/tasks"); await shot("tasks"); await click("summary:has-text('nginx')"); await shot("tasks-open");
await go("/tasks?edit=site", 1500); await shot("tasks-edit");
// depends on: pick from the dropdown, and each pick becomes a chip
await p.locator("form[action='/tasks/edit'] [data-chip-select]").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 120));
await p.selectOption("form[action='/tasks/edit'] select[data-chip-add]", "update"); await p.waitForTimeout(500);
await shot("tasks-depends");
await go("/tasks?edit=agent", 1500);
await p.locator("summary:has-text('Per distribution')").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 300)); await p.waitForTimeout(400);
await shot("tasks-distro");
// Raw: typing at the start of a line lists the table's keys
await go("/tasks?edit=site", 1500);
await p.click("form[action='/tasks/edit'] [data-raw-switch] button[data-mode=raw]"); await p.waitForTimeout(500);
const raw = p.locator("form[action='/tasks/edit'] textarea[name=raw] + .gorun-editor .cm-content");
await raw.click(); await p.keyboard.press("Control+End"); await p.keyboard.press("Enter");
await p.keyboard.type("re", { delay: 120 }); await p.waitForTimeout(800);
await raw.scrollIntoViewIfNeeded(); await shot("tasks-raw-keys");
await p.keyboard.press("Escape");
await p.click("form[action='/tasks/edit'] [data-raw-switch] button[data-mode=form]"); // the next pages open in the form
await go("/gorunfiles/versions?name=web", 1500); await shot("versions");
await go("/help", 1500); await shot("help");
await go("/bundles"); await shot("bundles");
await go("/schedules"); await shot("schedules");
await go("/assistant"); await shot("assistant");
// signed out, every page is view only: what would change something is disabled
const anon = await b.newContext({ colorScheme: "dark", viewport: { width: 1100, height: 680 }, deviceScaleFactor: 2, timezoneId: "UTC" });
const ap = await anon.newPage();
await ap.goto(base + "/run"); await ap.waitForTimeout(1200);
await ap.locator("button:has-text('Run now')").first().hover().catch(() => {}); await ap.waitForTimeout(700);
await ap.screenshot({ path: `${out}/view-only.png` });
await anon.close();

// on a phone, signed in: Live, the Menu open, History, and a tap on a Stats chart
const phone = await b.newContext({ colorScheme: "dark", viewport: { width: 390, height: 780 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true, timezoneId: "UTC", storageState: await ctx.storageState() });
const m = await phone.newPage();
const mshot = (name) => m.screenshot({ path: `${out}/${name}.png` });
await m.goto(base + "/"); await m.waitForTimeout(1500); await mshot("phone-live");
await m.locator("[data-menu-button]:visible").first().tap(); await m.waitForTimeout(600); await mshot("phone-menu");
await m.goto(base + "/history"); await m.waitForTimeout(1500); await mshot("phone-history");
await m.goto(base + "/stats?range=1h"); await m.waitForTimeout(2500);
// the first time chart: the first svg taller than the tiles' sparklines
const i = await m.locator("svg").evaluateAll((all) => all.findIndex((s) => s.getBoundingClientRect().height > 120));
const chart = m.locator("svg").nth(Math.max(0, i));
await chart.scrollIntoViewIfNeeded(); await m.evaluate(() => scrollBy(0, 200)); await m.waitForTimeout(300);
// tap on its tallest bar
const bar = await chart.evaluate((svg) => {
  const hit = svg.querySelector("[data-hit]").getBoundingClientRect();
  const r = [...svg.querySelectorAll("rect:not([data-hit]):not([data-sel])")].map((e) => e.getBoundingClientRect())
    .filter((b) => b.height > 4 && b.width < 40 && b.x > hit.x).sort((a, b) => b.height - a.height)[0];
  return r && { x: r.x + r.width / 2, y: r.y + r.height / 2 };
});
const box = await chart.boundingBox().catch(() => null);
const at = bar || (box && { x: box.x + box.width * 0.93, y: box.y + box.height * 0.5 });
if (at) {
  await m.touchscreen.tap(at.x, at.y); await m.waitForTimeout(500);
}
await mshot("phone-stats");
await phone.close();

await b.close();
