// Drives gorun web with Playwright for the Help page, for help.sh.
//   node help.mjs <base url> <out dir> <Gorunfile>
// Stills are <name>.png; clips are frames in <name>/ with an ffmpeg concat list, <name>.txt.
import { chromium } from "playwright-core";
import { mkdirSync, writeFileSync } from "node:fs";
const [base, out, gorunfile] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const viewport = { width: 1100, height: 680 };
const b = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] });
const ctx = await b.newContext({ colorScheme: "dark", viewport, deviceScaleFactor: 2, timezoneId: "UTC" });
let p = await ctx.newPage();
p.on("dialog", (d) => d.accept());
const wait = (ms) => p.waitForTimeout(ms);
const go = async (path, ms = 1000) => { await p.goto(base + path); await wait(ms); };
const shot = async (name) => p.screenshot({ path: `${out}/${name}.png` });

// the Gorunfile, kept in the database, and the users that runs need
// as admin, whose password help.sh sets: only someone signed in may add one
await p.request.post(base + "/login", { form: { name: "admin", password: "demo-password-admin", next: "/" } });
await go("/gorunfiles");
await p.fill("form[action='/gorunfiles/new'] input[name=name]", "web");
await p.click("button:has-text('Create and open')"); await p.waitForURL(/\/config/, { waitUntil: "domcontentloaded" });
await go("/config/settings", 600); // Import is on Settings
await p.setInputFiles("form[action='/config/import'] input[type=file]", gorunfile);
await p.click("form[action='/config/import'] button:has-text('Import')"); await p.click("[data-ask-ok]"); await p.waitForURL(/flash=Imported/, { waitUntil: "domcontentloaded" });
await go("/gorunfiles");
await p.click("form[action='/gorunfiles/delete']:has(input[value=default]) button", { timeout: 5000 }).catch(() => {});
await go("/gorunfiles"); await shot("gorunfiles");
// admin adds alice, an admin, who adds bob
await go("/users");
for (const name of ["alice", "bob"]) {
  await p.fill("form[action='/users/add'] input[name=name]", name);
  await p.fill("form[action='/users/add'] input[name=password]", "demo-password-" + name);
  if (name === "alice") await p.check("form[action='/users/add'] input[name=admin]");
  await Promise.all([p.waitForNavigation(), p.click("form[action='/users/add'] button")]);
  if (name === "alice") { await p.request.post(base + "/login", { form: { name, password: "demo-password-alice", next: "/" } }); await go("/users"); }
}
await wait(400); await shot("users");
// Servers with the add form filled in: its tasks picked from the list (nothing is added)
await go("/config");
await p.click("summary:has-text('Add a server')"); await wait(300);
{
  const f = p.locator("form[action='/config/add']:has(input[name=kind][value=host])").first();
  await f.locator("input[name=name]").fill("web-4");
  await f.locator("input[name=hostname]").fill("10.0.0.14");
  for (const t of ["update", "@webapp"]) { await f.locator(`[data-picker-option='${t}']`).click(); await wait(200); }
  await f.locator("[data-task-picker]").scrollIntoViewIfNeeded(); await wait(300);
}
await shot("config");
await go("/catalog"); await shot("library");
// two servers, then the Gorunfile's own warnings under them
await go("/doctor");
for (const s of ["web-2", "web-3"]) await p.uncheck(`input[name=server][value=${s}]`);
await Promise.all([p.waitForNavigation(), p.click("button:has-text('Check the ticked servers')")]);
await p.setViewportSize({ width: viewport.width, height: 1000 });
await p.evaluate(() => scrollTo(0, document.body.scrollHeight)); await wait(400); await shot("doctor");
await p.setViewportSize(viewport);
await go("/gorunfiles/init");
await p.fill("form[action='/gorunfiles/init'] input[name=name]", "shop");
await p.fill("form[action='/gorunfiles/init'] input[name=title]", "Shop servers");
await p.fill("form[action='/gorunfiles/init'] textarea[name=servers]", "web1=10.0.0.5, web2=10.0.0.6, db=10.0.0.7:2222");
await p.selectOption("form[action='/gorunfiles/init'] select[name=distro]", "any");
await p.fill("form[action='/gorunfiles/init'] input[name=user]", "deploy");
await p.check("form[action='/gorunfiles/init'] input[value=service]");
await p.check("form[action='/gorunfiles/init'] input[value=fail2ban]");
await p.evaluate(() => scrollTo(0, 0)); await wait(300);
await shot("init");
// Bundles with one being edited and its regular check ticked (nothing is saved)
await go("/bundles?edit=webapp");
await p.check("form[action='/bundles/edit'] input[name=watch]"); await wait(300);
await p.evaluate(() => scrollTo(0, 150)); await wait(300); // to show when it is checked
await shot("bundles");
await go("/schedules"); await shot("schedules");
await go("/assistant"); await shot("assistant");
await go("/tasks?edit=upstreams");
await p.click("[data-raw-switch] button[data-mode=raw]"); await wait(500);
await p.locator("[data-raw-fields]").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, -120)); await wait(300);
await shot("raw");
await p.click("[data-raw-switch] button[data-mode=form]"); // the next pages open in the form
const state = await ctx.storageState();

// clip records one scenario with Chrome's screencast: a frame each time the page changes, kept
// with how long it showed, in <name>/ with an ffmpeg concat list, <name>.txt.
async function clip(name, path, scenario) {
  const c = await b.newContext({ colorScheme: "dark", viewport, timezoneId: "UTC", storageState: state });
  p = await c.newPage();
  p.on("dialog", (d) => d.accept());
  await go(path, 1200);
  mkdirSync(`${out}/${name}`, { recursive: true });
  const cdp = await c.newCDPSession(p);
  const frames = [];
  cdp.on("Page.screencastFrame", async (f) => {
    const file = `${out}/${name}/${String(frames.length).padStart(5, "0")}.jpg`;
    writeFileSync(file, Buffer.from(f.data, "base64"));
    frames.push({ file, t: f.metadata.timestamp });
    await cdp.send("Page.screencastFrameAck", { sessionId: f.sessionId }).catch(() => {});
  });
  await cdp.send("Page.startScreencast", { format: "jpeg", quality: 90, maxWidth: viewport.width, maxHeight: viewport.height, everyNthFrame: 1 });
  await wait(300);
  await scenario();
  const end = Date.now() / 1000;
  await cdp.send("Page.stopScreencast");
  await c.close();
  let list = "";
  frames.forEach((f, i) => {
    const next = i + 1 < frames.length ? frames[i + 1].t : end;
    list += `file '${f.file}'\nduration ${Math.max(0.01, next - f.t).toFixed(3)}\n`;
  });
  if (frames.length) { list += `file '${frames[frames.length - 1].file}'\n`; }
  writeFileSync(`${out}/${name}.txt`, list);
}
const type = (text, delay = 70) => p.keyboard.type(text, { delay });
const cm = (field) => p.locator(`textarea[name=${field}] + .gorun-editor .cm-content`).first();

// Add a task, begun from Install a package: the task is written as the name is typed
await clip("add-task", "/tasks", async () => {
  await p.click("summary:has-text('Add a task')"); await wait(900);
  await Promise.all([p.waitForNavigation(), p.click("#add-task a:has-text('Install a package')")]); await wait(900);
  const f = "form[action='/tasks/starter']";
  await p.click(`${f} input[name='param.pkg']`); await type("jq", 250); await wait(1800);
  await p.locator(`${f} button:has-text('Add task')`).scrollIntoViewIfNeeded(); await wait(2500);
  await Promise.all([p.waitForNavigation(), p.click(`${f} button:has-text('Add task')`)]); await wait(800);
  await p.evaluate(() => scrollTo(0, 0)); await wait(2000);
});

await clip("editor", "/tasks?edit=upstreams", async () => {
  const c = cm("cmd"); await c.scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 120));
  await c.click(); await p.keyboard.press("End");
  await type("; echo {{ range $b := .vars.backends", 80); await wait(300);
  await type(" }}", 150); await wait(900);
  await type("server {{ $b.", 110); await wait(1600);
  await p.keyboard.press("Enter"); await wait(300);
  await type(" }} weight={{ $b.", 110); await wait(1400);
  await p.keyboard.press("ArrowDown"); await wait(500); await p.keyboard.press("Enter");
  await type(" }}; ", 110); await wait(2500);
});

await clip("vim", "/tasks?edit=disk", async () => {
  await p.selectOption("form[action='/tasks/edit'] [data-editor-bar] select", "vim"); await wait(700);
  const c = cm("cmd"); await c.click(); await wait(300);
  await p.keyboard.press("Escape"); await type("0", 200); await wait(300);
  await type("f;", 250); await wait(400);
  await type("C", 250); await wait(300); await type("; df -h /", 90); await wait(400);
  await p.keyboard.press("Escape"); await wait(500);
  await type(":w", 300); await wait(500); await p.keyboard.press("Enter"); await wait(2200);
  // leave normal keys for the clips after this one
  await p.evaluate(() => { try { const k = "gorun.editor"; const v = JSON.parse(localStorage.getItem(k) || "{}"); v.mode = "normal"; localStorage.setItem(k, JSON.stringify(v)); } catch (e) {} });
});

await clip("run", "/run", async () => {
  for (const s of ["web-1", "web-2", "web-3"]) { await p.check(`input[name=server][value=${s}]`); await wait(250); }
  await p.check("input[name=what][value=bundle]"); await p.check("input[name=bundle][value=webapp]"); await wait(500);
  await p.click("button:has-text('Run now')"); await wait(4500); // it opens by itself
  await p.locator("details.group\\/srv:has-text('web-1') > summary").first().click().catch(() => {}); await wait(7000);
  // web-3 fails, and opens by itself
  await p.locator("details.group\\/srv:has-text('web-3')").first().scrollIntoViewIfNeeded().catch(() => {}); await wait(3500);
});

// Get started, when help.sh started an SSH server for it (SETUP_SSH=host:port): add it with its
// distribution left on Detect, check it, keep the distribution it read, and run the sample task.
if (process.env.SETUP_SSH) {
  await clip("setup", "/setup", async () => {
    const f = "form[action='/setup/server']";
    await p.click(`${f} input[name=address]`); await type(process.env.SETUP_SSH, 60);
    await p.click(`${f} input[name=name]`); await type("web-4");
    await p.fill(`${f} input[name=user]`, ""); await p.click(`${f} input[name=user]`); await type(process.env.SETUP_SSH_USER || "deploy");
    await p.click(`${f} select[name=distro]`).catch(() => {}); await wait(900); await p.keyboard.press("Escape"); await wait(400);
    await Promise.all([p.waitForNavigation(), p.click(`${f} button`)]); await wait(1200);
    await Promise.all([p.waitForNavigation({ timeout: 30000 }), p.click("form[action='/setup/test'] button")]); await wait(600);
    await p.locator("form[action='/setup/distro']").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 120)); await wait(2500);
    await Promise.all([p.waitForNavigation(), p.click("form[action='/setup/distro'] button")]); await wait(800);
    await p.locator("form[action='/setup/run']").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 160)); await wait(1200);
    await Promise.all([p.waitForNavigation({ timeout: 30000 }), p.click("form[action='/setup/run'] button")]); await wait(800);
    await p.evaluate(() => scrollTo(0, document.body.scrollHeight)); await wait(3500);
  });
}

// Secrets: one saved, above the form
p = await ctx.newPage();
await go("/secrets");
await p.fill("form[action='/secrets/set'] input[name=name]", "DB_PASSWORD");
await p.fill("form[action='/secrets/set'] textarea", "correct-horse-battery");
await Promise.all([p.waitForNavigation(), p.click("form[action='/secrets/set'] button")]);
await go("/secrets", 800); await shot("secrets");

// Webhooks: a token, a call with it and a webhook that posts to a team channel
p = await ctx.newPage();
p.on("dialog", (d) => d.accept());
await go("/webhooks");
await p.fill("form[action='/webhooks/tokens/add'] input[name=name]", "github-deploy");
await p.fill("form[action='/webhooks/tokens/add'] input[name=servers]", "web-1,web-2,web-3");
await p.selectOption("form[action='/webhooks/tokens/add'] select[name=target_kind]", "bundle");
await p.fill("form[action='/webhooks/tokens/add'] input[name=target]", "webapp");
await Promise.all([p.waitForNavigation(), p.click("form[action='/webhooks/tokens/add'] button")]);
const token = (await p.locator("[data-new-token]").textContent()).trim();
await fetch(base + "/hooks/" + token, { method: "POST" });
await go("/webhooks");
await p.fill("form[action='/webhooks/add'] input[name=name]", "ops-slack");
await p.fill("form[action='/webhooks/add'] input[name=url]", "https://hooks.slack.example/services/T000/B000/XXXX");
await Promise.all([p.waitForNavigation(), p.click("form[action='/webhooks/add'] button")]);
await wait(14000); // the call's run finishes
await go("/webhooks", 1200);
await p.getByText("Recent calls").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 260)); await wait(400);
await shot("webhooks");

// on a phone: Live, the Menu open and History, side by side (help.sh puts them together)
{
  const c = await b.newContext({ colorScheme: "dark", viewport: { width: 390, height: 780 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true, timezoneId: "UTC", storageState: state });
  const m = await c.newPage();
  mkdirSync(`${out}/phone`, { recursive: true });
  await m.goto(base + "/history"); await m.waitForTimeout(1200); await m.screenshot({ path: `${out}/phone/3.png` });
  await m.goto(base + "/"); await m.waitForTimeout(1200); await m.screenshot({ path: `${out}/phone/1.png` });
  await m.locator("[data-menu-button]:visible").first().click(); await m.waitForTimeout(600); await m.screenshot({ path: `${out}/phone/2.png` });
  await c.close();
}

// Live while a second run is going, then Stats and History once it has finished
p = await ctx.newPage();
p.on("dialog", (d) => d.accept());
await go("/run");
for (const s of ["web-1", "web-2", "web-3"]) await p.check(`input[name=server][value=${s}]`);
await p.check("input[name=what][value=bundle]"); await p.check("input[name=bundle][value=webapp]");
await p.click("button:has-text('Run now')"); await wait(4500);
await p.evaluate(() => scrollTo(0, 0)); await shot("live");
await go("/map", 1500); await p.locator(".gm-server").first().click(); await wait(600); await shot("map");
await wait(14000);
await go("/stats", 2500); await shot("stats");
await go("/history", 1500);
await p.click("a:has-text('Open run')"); await wait(1500);
// the failed run: Run again at the top, then the failed task with its likely fix
await p.setViewportSize({ width: viewport.width, height: 1000 });
await p.getByText("Likely fix").first().scrollIntoViewIfNeeded(); await wait(400);
await shot("history");
await b.close();
