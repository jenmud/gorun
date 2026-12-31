// Drives gorun's web UI with Playwright and screenshots the library, a task's parts per
// distribution, a run of the mixed fleet, Lint, Doctor and Get started, for record.sh.
//   node capture-11.mjs <base url> <out dir>
import { chromium } from "playwright-core";
const [base, out] = process.argv.slice(2);
const b = await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] });
const ctx = await b.newContext({ colorScheme: "dark", viewport: { width: 1100, height: 680 }, deviceScaleFactor: 2, timezoneId: "UTC" });
const p = await ctx.newPage();
const shot = async (name) => p.screenshot({ path: `${out}/${name}.png` });
const go = async (path, wait = 1200) => { await p.goto(base + path); await p.waitForTimeout(wait); };
const top = async () => { await p.evaluate(() => scrollTo(0, 0)); await p.waitForTimeout(300); };

// running needs a signed-in user: admin, whose password record.sh sets, adds one
const form = { name: "dev", password: "demo-password" };
await p.request.post(base + "/login", { form: { name: "admin", password: "demo-password-admin", next: "/" } });
await p.request.post(base + "/users/add", { form: { ...form, admin: "on" } });
await p.request.post(base + "/login", { form: { ...form, next: "/" } });

await go("/catalog"); await shot("web-library");
await p.locator("text=facts").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 200)); await p.waitForTimeout(300);
await shot("web-library-facts");

await go("/tasks?edit=agent", 1500);
await p.locator("summary:has-text('Per distribution')").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 260)); await p.waitForTimeout(400);
await shot("web-parts");

await go("/run");
for (const s of ["web-1", "app-1", "cache-1"]) await p.check(`input[name=server][value=${s}]`);
await p.click("button:has-text('Run now')");
await p.waitForTimeout(6000); // the run opens by itself
for (const s of ["web-1", "app-1"]) { await p.locator(`details.group\\/srv:has-text('${s}') > summary`).first().click().catch(() => {}); await p.waitForTimeout(300); }
await p.locator("details.group\\/srv:has-text('app-1') li details:has(> summary:has-text('agent')) > summary").first().click().catch(() => {}); await p.waitForTimeout(400);
await p.locator("details.group\\/srv:has-text('app-1')").first().scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 200)); await p.waitForTimeout(300);
await shot("web-run");

await go("/lint"); await shot("web-lint");

await go("/doctor");
for (const s of ["app-1", "cache-1"]) await p.uncheck(`input[name=server][value=${s}]`).catch(() => {});
await p.click("form[action='/doctor'] button");
await p.waitForTimeout(3000);
await p.evaluate(() => scrollBy(0, 300)); await p.waitForTimeout(300);
await shot("web-doctor");

// Get started, last, since its sample run adds a hello-gorun task to the Gorunfile: add the SSH
// server record.sh started (SETUP_SSH=host:port, as SETUP_SSH_USER) with its distribution on
// Detect, check it, keep the distribution it read and run the sample
if (process.env.SETUP_SSH) {
  await go("/setup");
  const add = "form[action='/setup/server']";
  await p.fill(`${add} input[name=address]`, process.env.SETUP_SSH);
  await p.fill(`${add} input[name=name]`, "db-1");
  await p.fill(`${add} input[name=user]`, process.env.SETUP_SSH_USER);
  await p.evaluate(() => scrollBy(0, 110)); await p.waitForTimeout(300);
  await shot("web-setup-add");
  await Promise.all([p.waitForNavigation(), p.click(`${add} button`)]);
  await Promise.all([p.waitForNavigation({ timeout: 30000 }), p.click("form[action='/setup/test'] button")]); await p.waitForTimeout(500);
  await p.locator("form[action='/setup/test']").scrollIntoViewIfNeeded(); await p.evaluate(() => scrollBy(0, 120)); await p.waitForTimeout(300);
  await shot("web-setup-check");
  await Promise.all([p.waitForNavigation(), p.click("form[action='/setup/distro'] button")]);
  await Promise.all([p.waitForNavigation({ timeout: 30000 }), p.click("form[action='/setup/run'] button")]); await p.waitForTimeout(6000);
  await p.evaluate(() => scrollTo(0, document.body.scrollHeight)); await p.waitForTimeout(400);
  await shot("web-setup-run");
}

await b.close();
