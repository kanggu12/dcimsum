// The first run, end to end, in a real browser against real equipment: the lab's jump host over
// SSH and its pretend BMCs over Redfish, one of them only reachable through the jump host. It
// starts dcimsum with an empty data folder and does what a person does after installing it:
// opens the setup link, makes the admin, names the installation, adds credentials, a rule, a
// path and two devices on the pages, collects, and reads what came back. Then it stays on the
// result for 15 seconds, reloads, restarts the server and collects again.
//
// The server is stopped twice on the way, before and in the middle of the setup, the way a
// person closes a terminal too early; the setup has to carry on from the new start.
//
// Run by scripts/e2e.sh, in a throwaway container on the lab's network. Every step that does not
// do what it should ends the run with the step's name; pictures of each step are left in
// /w/out for a person to look at.
import { spawn } from "node:child_process";
import { lookup } from "node:dns/promises";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { chromium } from "playwright";

const base = "http://127.0.0.1:8740";
const password = "correct horse battery";
const out = "/w/out";
mkdirSync(out, { recursive: true });

// What went wrong anywhere on the way: errors in the page, failed requests and server errors.
// Requests the walk expects to be refused (signing in before there is a session) are 4xx and
// not counted; any 5xx is.
const problems = [];
let step = "start";
const log = (...a) => console.error(`[${new Date().toISOString().slice(11, 19)}] ${step}:`, ...a);
function begin(name) {
  step = name;
  log("begin");
}
function fail(why) {
  throw new Error(`${step}: ${why}`);
}

// The server, started and stopped by the walk. Its output is kept whole in /w/out/server-<n>.log.
let server = null;
let starts = 0;
let printed = "";
async function startServer() {
  starts++;
  printed = "";
  const file = `${out}/server-${starts}.log`;
  writeFileSync(file, "");
  server = spawn("./dcimsum", ["serve", "--data", "/w/data", "--listen", "127.0.0.1:8740"], { stdio: ["ignore", "pipe", "pipe"] });
  const keep = (b) => {
    printed += b.toString();
    writeFileSync(file, printed);
  };
  server.stdout.on("data", keep);
  server.stderr.on("data", keep);
  for (let i = 0; i < 150; i++) {
    try {
      if ((await fetch(base + "/api/v1/health")).ok) return;
    } catch {}
    if (server.exitCode !== null) fail(`the server ended at its start:\n${printed}`);
    await new Promise((r) => setTimeout(r, 100));
  }
  fail("the server did not answer within 15 s");
}
async function stopServer() {
  const s = server;
  const ended = new Promise((r) => s.once("exit", (code, signal) => r({ code, signal })));
  s.kill("SIGTERM");
  const timer = setTimeout(() => s.kill("SIGKILL"), 10_000);
  const { code } = await ended;
  clearTimeout(timer);
  if (code !== 0) fail(`the server ended with ${code} on a stop:\n${printed}`);
}
// setupLink is the link the server printed at its start. It answers before what it printed is here.
async function setupLink() {
  let m = null;
  for (let i = 0; i < 100 && !(m = printed.match(/http:\/\/127\.0\.0\.1:8740\/setup\?code=(\S+)\n/)); i++) await new Promise((r) => setTimeout(r, 100));
  if (!m) fail(`no setup link in the server's output:\n${printed}`);
  return { url: m[0], code: m[1] };
}

let shots = 0;
async function shot(page, name) {
  // Let the motion that shows a change settle first.
  await page.waitForTimeout(500);
  shots++;
  await page.screenshot({ path: `${out}/${String(shots).padStart(2, "0")}-${name}.png`, fullPage: true });
}

const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: 1280, height: 860 }, locale: "en-US", colorScheme: "light", timezoneId: "Asia/Seoul" });
const page = await ctx.newPage();
// The event stream is cut when the server stops, and the page then asks whether it is the server
// or the sign-in that went: both are the walk's own doing.
const cut = /\/api\/v1\/(events|auth\/me)$/;
page.on("pageerror", (e) => problems.push(`${step}: page error: ${e.message}`));
page.on("console", (m) => {
  if (m.type() === "error" && !/status of 40[13]/.test(m.text()) && !cut.test(m.location().url)) problems.push(`${step}: console: ${m.text()}`);
});
page.on("response", (r) => {
  if (r.status() >= 500) problems.push(`${step}: ${r.status()} ${r.request().method()} ${r.url()}`);
});
// What a page still reads when the walk goes on to another address is broken off by the browser: a device that was
// collected is read again right then. Whatever else is broken off counts.
let visit = 0;
const askedOn = new WeakMap();
page.on("request", (r) => askedOn.set(r, visit));
for (const go of ["goto", "reload"]) {
  const real = page[go].bind(page);
  page[go] = (...a) => (visit++, real(...a));
}
page.on("requestfailed", (r) => {
  if (r.failure()?.errorText === "net::ERR_ABORTED" && askedOn.get(r) < visit) return;
  if (!cut.test(r.url())) problems.push(`${step}: failed ${r.method()} ${r.url()}: ${r.failure()?.errorText}`);
});
const sheet = () => page.getByRole("dialog");

// pick chooses an option of a list field found by its label.
async function pick(scope, label, option) {
  await scope.getByLabel(label, { exact: true }).click();
  // An option's name can carry a hint after its label (a credential's user name).
  await page.getByRole("option", { name: option }).first().click();
}

try {
  // ---- The setup link, from a start that was stopped before anyone opened it.
  begin("first start");
  await startServer();
  const first = await setupLink();
  await stopServer();
  await startServer();
  const second = await setupLink();
  log("codes", first.code === second.code ? "kept" : "new");

  begin("setup link");
  await page.goto(second.url);
  await page.getByLabel("Setup code").waitFor();
  if ((await page.getByLabel("Setup code").inputValue()) !== second.code) fail("the link did not fill in the code");
  if (page.url().includes(second.code)) fail(`the code stayed in the address bar: ${page.url()}`);
  await shot(page, "setup-admin");

  begin("make the admin");
  await page.getByLabel("User name").fill("admin");
  await page.getByLabel("Display name").fill("Avery Admin");
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByLabel("Confirm password").fill(password);
  await page.getByRole("button", { name: "Create admin" }).click();
  await page.getByLabel("Name of this installation").waitFor();
  await page.getByLabel("Name of this installation").fill("Lab");
  // A long list scrolls itself as the keys move down it, and stays open while it does.
  await page.getByLabel("Time zone").click();
  for (let i = 0; i < 20; i++) await page.keyboard.press("ArrowDown");
  if (!(await page.getByRole("listbox").isVisible())) fail("the time zone list closed while moving down it");
  await shot(page, "setup-time-zones");
  await page.keyboard.press("Escape");
  await shot(page, "setup-install");

  // ---- Stopped in the middle of the setup: the admin is made, the installation not named.
  begin("restart in the setup");
  await stopServer();
  await startServer();
  const settled = starts;
  await page.reload();
  await page.getByLabel("Name of this installation").waitFor({ timeout: 15_000 });
  await shot(page, "setup-after-restart");
  await page.getByLabel("Name of this installation").fill("Lab");
  await page.getByRole("button", { name: "Next" }).click();
  await page.getByText("Draw a new server room", { exact: true }).waitFor();
  await page.getByText("Draw a new server room", { exact: true }).click();
  await shot(page, "setup-start");
  // The pages below make the accounts and the devices one by one, and need no room: all of these steps are passed over.
  await page.getByRole("button", { name: "Next" }).click();
  await page.getByLabel("Racks per row").waitFor();
  await shot(page, "setup-room");
  await page.getByRole("button", { name: "Skip", exact: true }).click();
  await page.getByLabel("User name").first().waitFor();
  await shot(page, "setup-collect");
  await page.getByRole("button", { name: "Skip", exact: true }).click();
  await page.getByLabel("Targets", { exact: true }).waitFor();
  await shot(page, "setup-find");
  await page.getByRole("button", { name: "Skip", exact: true }).click();
  await shot(page, "setup-ready");
  await page.getByRole("button", { name: "Open dcimsum" }).click();
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  await shot(page, "overview-empty");

  // ---- Credentials, a rule for each way of collecting, and a path through the jump host.
  begin("credentials");
  await page.goto(base + "/access/credentials");
  for (const c of [
    { name: "lab-ssh", kind: "SSH password", user: "jump", secret: "Lab-Jump-Pass1" },
    { name: "lab-bmc", kind: "BMC password", user: "labadmin", secret: "Lab-Redfish-Pass1" },
  ]) {
    await page.getByRole("button", { name: "Add credential" }).first().click();
    const s = sheet();
    await s.getByLabel("Name", { exact: true }).fill(c.name);
    await pick(s, "Type", c.kind);
    await s.getByLabel("User name").fill(c.user);
    await s.getByLabel("Password", { exact: true }).fill(c.secret);
    await s.getByRole("button", { name: "Create", exact: true }).click();
    await page.getByText("Credential added.").waitFor();
    await s.waitFor({ state: "detached" });
  }
  await shot(page, "credentials");

  begin("rules");
  await page.goto(base + "/access/rules");
  for (const [purpose, cred] of [
    ["SSH", "lab-ssh"],
    ["BMC", "lab-bmc"],
  ]) {
    await page.getByRole("button", { name: "Add rule" }).first().click();
    const s = sheet();
    await s.getByRole("radio", { name: purpose, exact: true }).click();
    await pick(s, "Applies to", "All devices");
    await pick(s, "Credential", cred);
    await s.getByRole("button", { name: "Create", exact: true }).click();
    await page.getByText("Rule added.").waitFor();
    await s.waitFor({ state: "detached" });
  }
  await shot(page, "rules");

  begin("path");
  await page.goto(base + "/access/paths");
  await page.getByRole("button", { name: "Add path" }).first().click();
  {
    const s = sheet();
    await s.getByLabel("Name", { exact: true }).fill("Through the jump host");
    await s.getByLabel("Host", { exact: true }).fill("jump");
    await pick(s, "Credential", "lab-ssh");
    await s.getByRole("button", { name: "Create", exact: true }).click();
    await page.getByText("Path added.").waitFor();
    await s.waitFor({ state: "detached" });
  }
  await shot(page, "paths");

  // ---- Two devices: the jump host itself with the BMC beside it, and a BMC only the jump host
  // reaches.
  begin("devices");
  const jumpIP = (await lookup("jump", { family: 4 })).address;
  await page.goto(base + "/devices");
  for (const d of [
    { name: "lab-jump", host: jumpIP, bmc: "bmc-rf1" },
    { name: "lab-catfish", bmc: "bmc-rf3", through: "Through the jump host" },
  ]) {
    // Back to the list as a person goes, by the bar's link once the new device's page is up: a
    // reload of the address cut the page's own reads of the device halfway.
    if (!page.url().endsWith("/devices")) await page.getByRole("navigation").getByRole("link", { name: "Devices", exact: true }).first().click();
    await page.getByRole("button", { name: "Add device" }).first().click();
    const s = sheet();
    await s.getByLabel("Name", { exact: true }).fill(d.name);
    if (d.host) await s.getByLabel("Host address").fill(d.host);
    await s.getByLabel("BMC address").fill(d.bmc);
    if (d.through) await pick(s, "BMC access path", d.through);
    await shot(page, `add-${d.name}`);
    await s.getByRole("button", { name: "Create", exact: true }).click();
    await s.waitFor({ state: "detached" });
    // A device made opens its page.
    await page.waitForURL(/\/devices\/\d+$/);
    await page.locator("main h1").filter({ hasText: d.name }).first().waitFor();
    await page.getByRole("heading", { name: "Collection", exact: true }).waitFor();
  }
  await page.getByRole("navigation").getByRole("link", { name: "Devices", exact: true }).first().click();
  await page.getByRole("link", { name: "lab-catfish" }).waitFor();
  await shot(page, "devices");

  // ---- Collecting now, from each device's page; the page follows the run without a reload.
  const ids = {};
  {
    const r = await page.request.get(base + "/api/v1/devices?limit=10");
    for (const d of (await r.json()).items) ids[d.name] = d.id;
  }
  async function collect(name, want) {
    begin(`collect ${name}`);
    // How the last collection went stands with what is on record, which is a part of the page of its own.
    await page.goto(`${base}/devices/${ids[name]}?part=record`);
    await page.getByRole("button", { name: "Collect now" }).first().click();
    const panel = page.locator("section", { has: page.getByRole("heading", { name: "Collection", exact: true }) });
    for (const [source, outcome] of want) {
      const line = panel.locator("dt", { hasText: source }).locator("xpath=following-sibling::dd[1]");
      await line.getByText(outcome).first().waitFor({ timeout: 180_000 });
    }
    await shot(page, `collected-${name}`);
  }
  // The jump host's one account has no root, so the operating system's read is partial.
  await collect("lab-jump", [
    ["OS (SSH)", /Partial|Succeeded/],
    ["BMC", "Succeeded"],
  ]);
  begin("hardware of lab-jump");
  await page.goto(`${base}/devices/${ids["lab-jump"]}/hardware`);
  await page.getByText("Contoso", { exact: false }).first().waitFor();
  await page.getByText("437XR1138R2").first().waitFor();
  await shot(page, "hardware-lab-jump");

  await collect("lab-catfish", [["BMC", "Succeeded"]]);
  begin("hardware of lab-catfish");
  await page.goto(`${base}/devices/${ids["lab-catfish"]}/hardware`);
  await page.getByText("2M220100SL").first().waitFor();
  await shot(page, "hardware-lab-catfish");

  // The keys and certificates seen are trusted, each where it was reached from.
  begin("keys");
  await page.goto(base + "/access/keys?of=tls");
  await page.getByText("bmc-rf3").first().waitFor();
  await shot(page, "keys");

  // ---- The overview, and 15 seconds on it: nothing may go wrong after the success either.
  begin("success, then 15 seconds");
  await page.goto(base + "/");
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  await shot(page, "overview");
  await page.waitForTimeout(15_000);
  await page.reload();
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  await shot(page, "overview-15s");

  // ---- A restart: the session, the devices and the trusted keys stay, and collecting again
  // meets the same keys.
  begin("restart after the setup");
  await stopServer();
  await startServer();
  await collect("lab-catfish", [["BMC", "Succeeded"]]);
  await collect("lab-jump", [
    ["OS (SSH)", /Partial|Succeeded/],
    ["BMC", "Succeeded"],
  ]);
  begin("jobs");
  await page.goto(base + "/jobs");
  await page.locator("main table").first().waitFor();
  await shot(page, "jobs");

  begin("end");
  // The list of jobs asks again while one runs: left before the server stops, so that a request
  // to a server that this walk stopped itself is not counted as a fault of the page.
  await page.goto("about:blank");
  await stopServer();
  const errors = readFileSync(`${out}/server-${starts}.log`, "utf8")
    .split("\n")
    .filter((l) => /level=ERROR/.test(l));
  for (let n = 1; n < starts; n++)
    for (const l of readFileSync(`${out}/server-${n}.log`, "utf8").split("\n")) if (/level=ERROR/.test(l)) errors.push(l);
  for (const l of errors) problems.push(`server log: ${l}`);
  // Looked for once all that they printed is here: a server that has an admin prints no setup link.
  for (let n = settled; n <= starts; n++) if (/setup\?code=/.test(readFileSync(`${out}/server-${n}.log`, "utf8"))) problems.push(`start ${n}: a server with an admin printed a setup link`);
  if (problems.length) fail(`problems on the way:\n${problems.join("\n")}`);
  console.error(`e2e: passed, ${shots} pictures, ${starts} server starts`);
} catch (e) {
  await shot(page, "FAILED-" + step.replace(/[^a-z0-9]+/gi, "-")).catch(() => {});
  if (problems.length) console.error(problems.join("\n"));
  console.error(e.stack || e);
  if (server && server.exitCode === null) server.kill("SIGKILL");
  await browser.close();
  process.exit(1);
}
await browser.close();
