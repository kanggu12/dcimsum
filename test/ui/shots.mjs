// Screenshots of the web app, for scripts/shots.sh. It walks the first run in the browser the
// way a person would, fills in a made-up data centre through the API, and photographs the pages
// at several widths, in both themes and both languages. The names and addresses are invented
// (192.0.2.0/24 and 198.51.100.0/24 are the documentation ranges).
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import * as playwright from "playwright";
import { measure } from "./measure.mjs";

const base = "http://127.0.0.1:8740";
const filter = process.env.FILTER || "";
const password = "correct horse battery";
mkdirSync("/w/shots", { recursive: true });

async function waitUp() {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(base + "/api/v1/info")).ok) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("the server did not start");
}

// Findings of the layout checks (measure.mjs) that are meant, each with its reason. An entry
// leaves out the findings of its check whose text matches what (and whose picture matches shot,
// when given).
const ALLOW = [
  // The bar at the foot of the window has the words of what is picked in the middle of a line of buttons, and in some the buttons
  // stand in the middle of the page.
  { check: "pad", what: /foot-bar-box/ },
  // The panel of a plan is as high as the plan, with its buttons at its foot.
  { check: "pad", shot: /plan|plant/, what: /aside\.glass-side/ },
  // A list goes on to the foot of its pane, whose edge is the line under the last row.
  { check: "pad", shot: /overview/, what: /section\.panel.*bottom (4|7|10|12|14|16)(, left \d+, right \d+)? \(bottom set by/ },
  { check: "pad", shot: /^teams-one/, what: /section\.panel.*padding top 2[01], bottom 2[456]/ },
  { check: "pad", shot: /^fitted-dashboard/, what: /section\.panel\.@container\.flex.*bottom 1[46] \(bottom set by span\.dot/ },
  { check: "near", shot: /overview/, what: /grid-cols-subgrid.*\(foot\).*section\.panel.*\(foot\)/ },
  // A pane that is a table has the table's own room at its sides, as below.
  { check: "pad", what: /left (6|(10|20), right 10) \((left|right) set by th\)/ },
  // On a phone what stands by a name is under it, over the room of the next column, whose words begin at the top.
  { check: "spill", shot: /-360-/, what: /span\.name-by > span\.tag/ },
  // The two buttons that move a row have grounds wider than their signs, which stand in their column. The pane's edge is further.
  { check: "spill", shot: /^fields-list-360-/, what: /btn-quiet\.btn-icon.*out of td/ },
  // The button under a table of volumes has a ground only while the pointer is on it.
  { check: "near", shot: /^status-volumes-360/, what: /btn-quiet/ },
  // Two sums in a line over the sensors, and room under them on a phone, where they fold.
  { check: "pad", shot: /^fitted-device-bmc-360/, what: /top set by dt/ },
  // The steps of a work order are a line of stops in their column, which begin a little under the line of the row.
  { check: "near", shot: /^alerts-work/, what: /step-stop/ },
  // On a phone what differs is two rows with no line between them, and in one tint when they are picked: the box is in the first.
  { check: "near", shot: /^drift-selected-360/, what: /input\.check \(foot\) \/ tbody.* > tr \(foot\)/ },
  // The page goes on under the shade of a sheet, to its foot.
  { check: "covered", shot: /^fields-form/, what: /is under div\.fixed\.inset-x-0\.top-12\.bottom-0/ },
  // The head of a table goes along with the rows under it: how far it is from the next line is of the moment.
  { check: "near", what: /thead > tr \(rule\) \/ tbody > tr \(rule\)/ },
  // A table that is wider than its pane is pushed sideways in it, and fades out at the edge.
  { check: "clip", what: /cut at the side by main#main\.frame\.overflow-x-clip/ },
  // The shortcuts that have no room in the line under a plan stand in the lines under it, out of sight.
  { check: "clip", shot: /^plan-/, what: /span\.flex\.h-9\.items-center\.gap-1.*cut at the side/ },
  // What a drawing says of the machine under the pointer lies over the drawing.
  { check: "covered", what: /is under div\.tip/ },
  // Labels are picked from a list of any length beside the sheet that is printed.
  { check: "row", shot: /^patch-labels/, what: /panes on one row/ },
  // The sheet stays in sight beside that list, with nothing going along under it: it is a pane like the others.
  { check: "glass", shot: /^patch-labels/, what: /section\.panel\.min-w-0\.p-5/ },
  // The guide's last line is a strip of its own under a rule, with as much room over its button as under it.
  { check: "pad", shot: /^fitted-dashboard/, what: /section\.panel\.mb-4\.overflow-clip.*bottom 12 \(bottom set by a\.btn/ },
  // The head of a table is 10 px wider on each side than its words, which stand on the panel's 20. Over
  // the column of buttons it has no word, and is taken for the thing that is nearest to the edge.
  { check: "pad", shot: /^patch-pairs/, what: /right 10 \(right set by th\)/ },
  // The tile of the servers has no button: its heading stands on the line of the headings beside it,
  // which are in the middle of theirs.
  { check: "pad", shot: /^settings-servers/, what: /section\.panel.*padding top 27/ },
  // The button of the photos is in the middle of the pane's head, as in every head, and the head has a
  // line under it: the photos stand as far from that line as from the foot.
  { check: "pad", shot: /^(photos|rack|device|teams|outlets|custom|fields)-/, what: /section\.panel.*padding top 13, bottom 20.*\(top set by button/ },
  // The dock of the consoles stands over the foot of the window, and the page scrolls on above it: what
  // is cut by its edge is read by scrolling, as at the foot of any window.
  { check: "layer", shot: /^console-/, what: /section\.dock/ },
  { check: "covered", shot: /^console-/, what: /section\.dock|dock-tab|\[role=tab\] > span\.truncate/ },
  // On a phone the button to change a cable stands under the port that is seen, a line lower than the
  // sign beside it, which stands on the line of the port on record. Neither has an edge.
  { check: "level", shot: /-360-/, what: /btn-quiet\.btn-icon.*(Edit cable|케이블 편집)/ },
  // The tabs of the consoles go on to the side when there are more than fit, as a browser's do.
  { check: "scroll-x", shot: /^console-/, what: /dock-tabs/ },
  // A text begins with words and may end with a box, whose edge is as far from the pane's as the words are. The sign of a
  // callout is drawn by its style, and is not seen here.
  { check: "pad", shot: /^alerts-work-/, what: /section\.panel.*padding top 2[01], bottom 1[56].*\(bottom set by div\.code-block\)/ },
  { check: "pad", shot: /^alerts-work-/, what: /div\.callout/ },
  // Words of a flag that fold are as wide as the longest line of them.
  { check: "pad", shot: /-360-/, what: /a\.flag/ },
  // The page of a text goes on under what is written, as paper does.
  { check: "pad", what: /> div\.write padding top/ },
  // The sign of what is minor is a ring, with nothing in it.
  { check: "start", shot: /^rca-form/, what: /"(Minor|경미)" begins 16\.0 px in/ },
  // What is typed in a line of a label is drawn over its field, with the fields of data marked: the letters of the field
  // itself are clear.
  { check: "read", shot: /^patch-labels-(design|fields)/, what: /div\.label-words > input.* has 1\.00:1/ },
  // The picture of a card fills its top, and its button stands at the bottom; there are as many cards as there are
  // templates.
  { check: "pad", shot: /^patch-labels-\d/, what: /> div\.label-card padding/ },
  { check: "pad", shot: /^patch-labels-\d/, what: /section\.panel\.mb-4.*\((bottom set by div\.label-card|top set by button\.btn)\)/ },
  { check: "hole", shot: /^patch-labels-\d/, what: /label-cards/ },
  { check: "column", shot: /^patch-labels-\d/, what: /label-cards/ },
  // What stays in sight is measured as a bar with the page going by under it. This one has a pane to itself, and nothing
  // goes by.
  { check: "read", shot: /^patch-labels-\d/, what: /label#_r_\S+\.label "(Label size|Print to|라벨 크기|출력)"/ },
  // A table in a pane of a report ends with its last row.
  { check: "pad", shot: /^rca-report-2560/, what: /\(bottom set by td\)/ },
  // On a phone what is longer than its field is read by moving in it, as in any form: the names of a device stand two
  // beside each other there, and an address has the whole width.
  { check: "clip", shot: /^(fields-form(-end)?|models-picked|signin-(saml|kinds).*|alerts-servicenow|stores-edit|rca-form)-360-/, what: /input#\S*\.field/ },
  // The tab that is on is open to its console: the line between the two is not drawn under it.
  { check: "near", shot: /^console-two/, what: /dock-tab.*foot.*section\.dock/ },
  // The day of what a serial port printed stays at the top of its lines while they go by under it, and the
  // lines are cut there as at the edge of any window.
  { check: "pad", shot: /^console-kept/, what: /\[role=log\].*\((top set by span\.sticky|bottom set by div\.whitespace-pre-wrap)/ },
  { check: "near", shot: /^console-kept/, what: /span\.sticky.*span\.sticky/ },
  { check: "spill", shot: /^console-kept/, what: /span\.sticky/ },
  // The sign of a critical device is a diamond, whose points reach a pixel past the circles in line with it.
  { check: "pad", shot: /^(overview|fitted-dashboard)/, what: /left 15, right 16 \(left set by span\.dot\.hp-critical/ },
  // The head of a log has its choices in it, which are in the middle of the pane's head, as in every head.
  { check: "pad", shot: /^(monitor|(fitted-)?device|status|console|power|ops)-/, what: /section\.panel\.flex\.min-w-0\.scroll-mt-16.*\(top set by button\.field/ },
  // So has that of the halls where they do not go beside each other, on the line of the name of the pane beside it.
  { check: "pad", shot: /overview-1024/, what: /section\.panel\.min-w-0 padding top 12.*\(top set by button\.field/ },
  // Where the bar has no room for a notice it hangs from the bar's foot for some seconds, over the page and the head of
  // what is open on it, as the bar's menus do.
  { check: "layer", what: /div\[role=status\] > div\.toast/ },
  { check: "covered", shot: /^(toast|drift-taken|device-collect-off)/, what: /is under div(\[role=status\] > div)?\.toast/ },
  // The first line of what a BMC is told to do has a button in it, in the middle of the line of its section's name.
  { check: "pad", shot: /^(monitor-device|(fitted-)?device-bmc|status-bmc|console-kept|power-bmc|ops-)/, what: /div\.arrive > div\.panel.*\(top set by button\.btn\.btn-sm/ },
  // A quiet button has a ground only while the pointer is on it, wider than its words, which stand on the panel's line.
  { check: "near", shot: /^status-hardware-360/, what: /btn-quiet.*left/ },
  // Somebody of one team can see three racks and no more, which are not drawn wider than a rack is.
  { check: "pad", shot: /^teams-mina-overview/, what: /panel\.min-w-0/ },
  // In a window of 2200 px what is on record of a device is a third column, which ends with the two beside it however
  // little it says.
  { check: "pad", shot: /-2560-/, what: /section(#life)?\.panel.*\(top set by h2/ },
  // The log and the versions stand beside each other there, each with the lines of its own rows under heads of one height.
  { check: "align", shot: /^monitor-bmc-2560-/, what: /scroll-mt-16.*a line across/ },
  // The terminal draws its scrollbar at its side, as every window does.
  { check: "near", shot: /^console-/, what: /scrollbar.*slider/ },
];

const browser = await playwright[process.env.BROWSER || "chromium"].launch();
// A long page is photographed whole here, with all of its parts: how it stands in the window, a part at a time and with as many
// rows as fit, is what pages/fitted.mjs asks for.
const plain = browser.newContext.bind(browser);
browser.newContext = async (o) => {
  // A phone is touched, whichever page opens one: its buttons and its fields are larger there than in a narrow window of a computer.
  const ctx = await plain(o?.viewport?.width < 600 ? { hasTouch: true, isMobile: true, ...o } : o);
  await ctx.addInitScript(() => {
    for (const [k, v] of [["parts", "all"], ["rows", "50"]]) if (localStorage.getItem(`dcimsum.${k}`) === null) localStorage.setItem(`dcimsum.${k}`, v);
  });
  return ctx;
};
let shots = 0;
let last = "none";
// within gives what does its work 10 minutes for it, of which it takes one or two, and says how long it took. A page that
// stands still answers no question, and the questions have no limit of their own: one held a machine of the CI for two
// hours, and nothing said which it was.
class Stuck extends Error {}
async function within(what, work) {
  const began = Date.now();
  let timer;
  try {
    return await Promise.race([work(), new Promise((_, no) => (timer = setTimeout(() => no(new Stuck(`${what} is not done after 10 minutes; the last picture was ${last}`)), 600_000)))]);
  } finally {
    clearTimeout(timer);
    console.log(`shots: ${what}, ${Math.round((Date.now() - began) / 1000)} s`);
  }
}
const stopped = [];
const measured = [];
async function shot(page, name, full = false) {
  if (filter && !name.includes(filter)) return;
  // Let the motion that shows a change settle first, and have what waits to be scrolled to stand there: a picture has all
  // of a page, and nobody scrolls in it.
  await page.waitForTimeout(650);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.waitForTimeout(50);
  await page.screenshot({ path: `/w/shots/${name}.png`, fullPage: full });
  shots++;
  last = name;
  measured.push({ shot: name, ...(await measureAll(page)) });
  await page.emulateMedia({ reducedMotion: "no-preference" });
}

// measureAll measures the window where it is, then, on a page taller than the window, a window
// further down at a time (what is below the fold is a state of its own), and scrolls back.
async function measureAll(page) {
  await page.evaluate(() => document.fonts.ready);
  const first = await page.evaluate(measure);
  const { tall, top } = await page.evaluate(() => ({ tall: document.documentElement.scrollHeight, top: window.scrollY }));
  const steps = [];
  // Until a window has reached the foot: what is left out would be the last rows of the page.
  for (let y = top + first.height - 120; y + 120 < tall && steps.length < 12; y += first.height - 120) steps.push(y);
  const out = { findings: first.findings, sizes: first.sizes, scrolls: first.scrolls, texts: first.texts, width: first.width, touched: await page.evaluate(() => matchMedia("(pointer: coarse)").matches) };
  const seen = new Set(first.findings.map((f) => f.check + "|" + f.what + "|" + f.detail));
  for (const y of steps) {
    await page.evaluate((y) => window.scrollTo({ top: y, behavior: "instant" }), y);
    // The page hears of it with the next frame, which on a busy machine can be later than any wait: then what is under
    // the header has its glass. And what the pointer is over now has faded in: a button half there is no state a person reads.
    await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(ok)))));
    await page.waitForTimeout(250);
    const m = await page.evaluate(measure);
    for (const f of m.findings) {
      const k = f.check + "|" + f.what + "|" + f.detail;
      if (!seen.has(k)) (seen.add(k), out.findings.push({ ...f, scrolled: y }));
    }
    out.scrolls.push(...m.scrolls);
  }
  if (steps.length) await page.evaluate((y) => window.scrollTo({ top: y, behavior: "instant" }), top);
  return out;
}

// The checks first find the faults planted in defects.html, and nothing in its right parts,
// in both themes: a check that cannot do that would pass the pages for nothing.
async function selftest() {
  const css = [...(await (await fetch(base + "/")).text()).matchAll(/<link[^>]+rel="stylesheet"[^>]*>/g)].map((m) => m[0]).join("\n");
  const html = readFileSync(new URL("./defects.html", import.meta.url), "utf8").replace("</head>", css + "\n</head>");
  const report = [];
  for (const theme of ["light", "dark"]) {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 2400 }, colorScheme: theme });
    const page = await ctx.newPage();
    // Served from the app's own address, so that its stylesheet and fonts load as they do there.
    await page.route(base + "/selftest", (r) => r.fulfill({ contentType: "text/html", body: html }));
    await page.goto(base + "/selftest");
    await page.evaluate((t) => (document.documentElement.dataset.theme = t), theme);
    await page.evaluate(() => document.fonts.ready);
    // The theme is set after the page loaded, so buttons and fields ease into its colours (150
    // ms): measured at once, they still had the other theme's. On a busy machine that takes longer than
    // it should, so the end of it is waited for.
    await page.waitForTimeout(400);
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));
    const planted = await page.evaluate(() => [...document.querySelectorAll("[id^=d-]")].map((e) => e.id).filter((id) => id !== "d-scrim"));
    const expect = { "d-pagex": "page-x", "d-scrollx": "scroll-x", "d-scant": "scroll-x", "d-side": "side", "d-spill": "spill", "d-clip": "clip", "d-fold": "fold", "d-clip-field": "clip", "d-covered": "covered", "d-layer": "layer", "d-glass": "glass", "d-near-a": "near", "d-near-b": "near", "d-near-in": "near", "d-double": "near", "d-label": "label", "d-label-x": "label", "d-pad": "pad", "d-row": "row", "d-hole": "hole", "d-align": "align", "d-tight": "tight", "d-sign": "sign", "d-read": "read", "d-jump": "read", "d-jump-glass": "glass", "d-word": "word", "d-level": "level", "d-level-sign": "level", "d-level-dl": "level", "d-level-figures": "level", "d-level-fields": "level", "d-gap": "gap", "d-start": "start", "d-column": "column", "d-column-buttons": "column" };
    const named = (f, id) => (f.what + " " + f.detail).includes("#" + id);
    const one = await page.evaluate(measure);
    const problems = [];
    for (const id of planted) {
      if (!expect[id]) problems.push(`${id} has no expected check`);
      else if (!one.findings.some((f) => f.check === expect[id] && named(f, id))) problems.push(`${expect[id]} missed #${id}`);
    }
    for (const f of one.findings) if (!planted.some((id) => named(f, id))) problems.push(`found in a right part: ${f.check} ${f.what}: ${f.detail}`);
    // The second pass: a dialog on a light shade. Only the shade is a fault there (with the
    // page that still scrolls sideways, and the words that are none): what is under it is not read.
    await page.evaluate(() => {
      document.getElementById("d-scrim").style.display = "flex";
      document.getElementById("ok-sheet").style.display = "block";
    });
    const two = await page.evaluate(measure);
    if (!two.findings.some((f) => f.check === "scrim")) problems.push("scrim missed #d-scrim");
    for (const f of two.findings) if (!["scrim", "page-x", "word"].includes(f.check)) problems.push(`found under the shade: ${f.check} ${f.what}: ${f.detail}`);
    report.push({ theme, findings: one.findings, shaded: two.findings, problems });
    await ctx.close();
  }
  writeFileSync("/w/shots/selftest.json", JSON.stringify(report, null, 2));
  const problems = report.flatMap((r) => r.problems.map((p) => `${r.theme}: ${p}`));
  if (problems.length) throw new Error("the layout checks failed their own test:\n  " + problems.join("\n  "));
  console.log(`selftest: ${report.map((r) => `${r.theme} ${r.findings.length} planted faults found`).join(", ")}, none in the right parts`);
}

await waitUp();
await selftest();
// SELFTEST=only stops here: for work on the checks themselves.
if (process.env.SELFTEST === "only") {
  await browser.close();
  process.exit(0);
}

// The first run, in English and light, at a laptop's width.
const setupCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: "light", timezoneId: "Asia/Seoul" });
const p = await setupCtx.newPage();
// Opened from the link the server prints: the code is filled in and gone from the address bar.
const code = readFileSync("/w/data/setup-code", "utf8").trim();
await p.goto(base + "/setup?code=" + code);
await p.getByLabel("Setup code").waitFor();
if ((await p.getByLabel("Setup code").inputValue()) !== code) throw new Error("the setup link did not fill in the code");
if (p.url().includes(code)) throw new Error("the setup code stayed in the address bar: " + p.url());
await shot(p, "setup-1-admin");
await p.getByLabel("Display name").fill("Avery Admin");
await p.getByLabel("Password", { exact: true }).fill(password);
await p.getByLabel("Confirm password").fill(password);
await p.getByRole("button", { name: "Create admin" }).click();
await p.getByLabel("Name of this installation").waitFor();
await p.getByLabel("Name of this installation").fill("North campus");
await shot(p, "setup-2-install");
await p.getByRole("button", { name: "Next" }).click();
await p.getByText("Draw a new server room", { exact: true }).waitFor();
await shot(p, "setup-3-start");
// shotSmall is the step on a phone as well, light and dark.
async function shotSmall(name) {
  await p.setViewportSize({ width: 360, height: 780 });
  await shot(p, `${name}-360`);
  await p.emulateMedia({ colorScheme: "dark" });
  await shot(p, `${name}-360-dark`);
  await p.setViewportSize({ width: 1280, height: 800 });
  await shot(p, `${name}-dark`);
  await p.emulateMedia({ colorScheme: "light" });
}
await shotSmall("setup-3-start");
// The first room is drawn as its numbers are typed, and passed over here: the scenes make rooms
// of their own below.
await p.getByRole("button", { name: "Next" }).click();
await p.getByLabel("Racks per row").waitFor();
await p.getByLabel("Server room", { exact: true }).fill("Hall A");
await shot(p, "setup-4-room");
await shotSmall("setup-4-room");
await p.getByRole("button", { name: "Skip", exact: true }).click();
// The accounts are filled in and saved, so that the save is walked too; what it made is taken away
// below, and the scenes find the access pages as empty as a skip leaves them.
await p.getByLabel("User name").first().waitFor();
await p.getByLabel("User name").first().fill("dcimsum");
await p.getByLabel("Password", { exact: true }).first().fill("Setup-Step-Pass1");
await shot(p, "setup-5-collect");
await shotSmall("setup-5-collect");
await p.getByRole("button", { name: "Save and continue" }).click();
await p.getByLabel("Targets", { exact: true }).waitFor();
await shot(p, "setup-6-find");
await shotSmall("setup-6-find");
await p.getByRole("button", { name: "Skip", exact: true }).click();
await p.getByRole("button", { name: "Open dcimsum" }).waitFor();
await shot(p, "setup-7-ready");
await shotSmall("setup-7-ready");
await p.getByRole("button", { name: "Open dcimsum" }).click();
await p.getByRole("heading", { name: "Dashboard" }).waitFor();
await shot(p, "overview-empty");

// Data, through the API with the session the browser has.
const me = await (await p.request.get(base + "/api/v1/auth/me")).json();
const H = { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" };
async function post(path, body) {
  const r = await p.request.post(base + "/api/v1" + path, { headers: H, data: body });
  if (!r.ok()) throw new Error(`${path}: ${r.status()} ${await r.text()}`);
  return r.json();
}
async function get(path) {
  const r = await p.request.get(base + "/api/v1" + path);
  if (!r.ok()) throw new Error(`${path}: ${r.status()} ${await r.text()}`);
  return r.json();
}
async function remove(path, version) {
  const r = await p.request.delete(base + "/api/v1" + path, { headers: { ...H, "If-Match": `"${version}"` } });
  if (!r.ok()) throw new Error(`delete ${path}: ${r.status()} ${await r.text()}`);
}
// The step made one SSH password credential and one rule that gives it to every device.
{
  const creds = (await get("/credentials")).items;
  const rules = (await get("/credential-rules")).items;
  const c = creds[0];
  const r = rules[0];
  if (creds.length !== 1 || c.kind !== "ssh_password" || c.username !== "dcimsum") throw new Error("the setup step's credential: " + JSON.stringify(creds));
  if (rules.length !== 1 || r.purpose !== "ssh" || r.match !== "all" || r.credential_id !== c.id) throw new Error("the setup step's rule: " + JSON.stringify(rules));
  await remove(`/credential-rules/${r.id}`, r.version);
  await remove(`/credentials/${c.id}`, c.version);
}
// The site has a name of its own, not the installation's: with the two the same, every picture
// looked as if the site's name were filled in from the installation's.
const site = await post("/sites", { name: "East building" });
const hall = await post("/rooms", { site_id: site.id, name: "Hall A", width_mm: 12000, depth_mm: 9000, tile_mm: 600 });
await post("/rooms", { site_id: site.id, name: "Hall B", width_mm: 9000, depth_mm: 7200, tile_mm: 600 });
const roles = {};
for (const name of ["Compute", "GPU", "Storage", "Network", "Management"]) roles[name] = (await post("/roles", { name })).id;
const racks = [];
for (let i = 0; i < 8; i++) {
  racks.push(
    await post("/racks", {
      room_id: hall.id,
      name: `A${String(i + 1).padStart(2, "0")}`,
      row_label: "A",
      x_mm: 1200 + i * 600,
      y_mm: 1800,
      width_mm: 600,
      depth_mm: 1200,
      height_u: 42,
      status: i === 7 ? "planned" : "active",
    }),
  );
}
const statuses = ["active", "active", "active", "active", "active", "active", "staged", "planned", "offline", "decommissioning", "failed"];
let n = 0;
for (const [ri, rack] of racks.entries()) {
  if (rack.status === "planned") continue;
  // A switch at the top, then servers from the bottom.
  n++;
  await post("/devices", {
    name: `sw-a${ri + 1}-tor`,
    kind: "switch",
    status: "active",
    role_id: roles.Network,
    rack_id: rack.id,
    position_u: 42,
    height_u: 1,
    face: "front",
    full_depth: false,
    bays: 1,
    bay: 1,
    host_ip: `192.0.2.${200 + ri}`,
    ssh_port: 22,
    bmc_protocol: "none",
    bmc_tls: "pin",
    collect_enabled: true,
    recorded_manufacturer: "Arista",
    recorded_model: "7050SX3-48YC8",
    tags: ["tor"],
  });
  for (let u = 1; u < 38; u += ri % 2 ? 2 : 4) {
    n++;
    const gpu = ri % 2 === 0;
    await post("/devices", {
      name: gpu ? `gpu${String(n).padStart(3, "0")}` : `cn${String(n).padStart(3, "0")}`,
      kind: "server",
      status: statuses[n % statuses.length],
      role_id: gpu ? roles.GPU : roles.Compute,
      rack_id: rack.id,
      position_u: u,
      height_u: gpu ? 4 : 2,
      face: "front",
      full_depth: true,
      bays: 1,
      bay: 1,
      host_ip: `198.51.100.${n}`,
      ssh_port: 22,
      bmc_address: `192.0.2.${n}`,
      bmc_protocol: "auto",
      bmc_tls: "pin",
      collect_enabled: n % 9 !== 0,
      recorded_manufacturer: gpu ? "Supermicro" : "Dell",
      recorded_model: gpu ? "SYS-421GE-TNRT" : "PowerEdge R760",
      recorded_serial: `SN${100000 + n * 37}`,
      tags: gpu ? ["gpu", "h100"] : ["cpu"],
    });
  }
}
for (let i = 0; i < 3; i++) {
  await post("/devices", {
    name: `spare-${i + 1}`,
    kind: "server",
    status: "planned",
    height_u: 1,
    face: "front",
    full_depth: true,
    bays: 1,
    bay: 1,
    ssh_port: 22,
    bmc_protocol: "auto",
    bmc_tls: "pin",
    collect_enabled: false,
  });
}
await setupCtx.storageState({ path: "/w/state.json" });
await setupCtx.close();

// The pages, at each width, theme and language. Each area of the app has its file in pages/,
// which may add data of its own first (seed) and then photographs its pages (run).
const areas = [];
for (const f of readdirSync("/w/pages").filter((f) => f.endsWith(".mjs")).sort()) {
  if (process.env.AREAS && !process.env.AREAS.split(",").some((a) => f.startsWith(a))) continue;
  areas.push({ name: f.replace(/\.mjs$/, ""), ...(await import(`/w/pages/${f}`)) });
}
const ids = { site: site.id, hall: hall.id, racks: racks.map((r) => r.id), roles };
const seedCtx = await browser.newContext({ storageState: "/w/state.json" });
const seedPage = await seedCtx.newPage();
const seedMe = await (await seedPage.request.get(base + "/api/v1/auth/me")).json();
const api = async (method, path, body, headers = {}) => {
  const r = await seedPage.request.fetch(base + "/api/v1" + path, {
    method,
    headers: { "X-CSRF-Token": seedMe.csrf, "Content-Type": "application/json", ...headers },
    data: body,
  });
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`);
  return r.status() === 204 ? null : r.json();
};
for (const a of areas) if (a.seed) await within(`the data of ${a.name}`, () => a.seed({ api, ids, base }));
await seedCtx.close();

// A phone, the narrowest tablet, a tablet on its side, a laptop, a desktop, and a 4K screen at
// 150% (each with a window of the height such a screen gives).
const heights = { 390: 844, 1093: 513, 1920: 1080, 360: 780, 744: 1000, 1024: 768, 1280: 800, 1440: 900, 2560: 1300 };
const widths = (process.env.WIDTHS || "360,744,1024,1280,1440,2560").split(",").map(Number);
// A stop part of the way (a page that did not load) still writes what was measured until then.
try {
  for (const theme of (process.env.THEMES || "light,dark").split(",")) {
    for (const locale of (process.env.LOCALES || "en,ko").split(",")) {
      for (const width of widths) {
        const ctx = await browser.newContext({
          viewport: { width, height: heights[width] ?? (width < 600 ? 780 : 900) },
          locale: locale === "ko" ? "ko-KR" : "en-US",
          colorScheme: theme,
          timezoneId: "Asia/Seoul",
          storageState: "/w/state.json",
        });
        const page = await ctx.newPage();
        // The account's own choice would win over the browser's; set it to this round's.
        const st = await (await page.request.get(base + "/api/v1/auth/me")).json();
        await page.request.put(base + "/api/v1/auth/prefs", {
          headers: { "X-CSRF-Token": st.csrf, "Content-Type": "application/json", "If-Match": `"${st.user.version}"` },
          data: { display_name: st.user.display_name, locale, theme },
        });
        const tag = `${width}-${theme}-${locale}`;
        for (const a of areas) {
          // fault adds what a page's own test of a layer found to its last picture.
          const fault = (check, what, detail) => measured.at(-1)?.findings.push({ check, what, detail, n: 1 });
          // shot takes another page as its third argument, for a picture of what someone else
          // sees (another account, in a context of its own).
          try {
            await within(`${a.name} at ${tag}`, () => a.run({ page, base, ids, width, theme, locale, ko: locale === "ko", shot: (name, full, other) => shot(other ?? page, `${name}-${tag}`, full), fault }));
          } catch (e) {
            // What the page looked like when a step of the round could not be done.
            await page.screenshot({ path: `/w/shots/stopped-${a.name}-${tag}.png` }).catch(() => {});
            // The other areas are looked at all the same: what stops them is found in the one run too.
            console.log(`shots: ${a.name} stopped at ${tag}: ${String(e.stack ?? e).split("\n").slice(0, 12).join("\n    ")}`);
            stopped.push(`${a.name} at ${tag}`);
            // The page that the others would be looked at in is the one that stands still.
            if (e instanceof Stuck) throw e;
          }
        }
        await ctx.close();
      }
    }
  }

  // Sign-in, as someone who is not signed in sees it.
  for (const theme of ["light", "dark"]) {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: theme });
    const page = await ctx.newPage();
    await page.goto(base + "/");
    await page.getByRole("button", { name: "Sign in" }).waitFor();
    await page.getByLabel("User name").fill("admin");
    await page.getByLabel("Password", { exact: true }).fill("wrong password here");
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.getByRole("alert").waitFor();
    await shot(page, `login-${theme}`);
    // What was typed, shown by the eye in the field.
    await page.getByLabel("Password", { exact: true }).fill("correct horse batery");
    await page.getByRole("button", { name: "Show the password" }).click();
    await shot(page, `login-shown-${theme}`);
    await ctx.close();
  }
} catch (e) {
  console.log("shots: stopped; measure.json holds what was measured before the stop");
  report();
  throw e;
}

await browser.close();
console.log(`shots: ${shots} taken`);
report();
if (stopped.length) {
  console.log(`shots: ${stopped.length} areas stopped: ${stopped.join(", ")}`);
  process.exitCode = 1;
}

// report writes measure.json (every finding, with the pictures it was in) and fails the run on
// any finding ALLOW does not name. Buttons of one kind are also compared across all pictures:
// one height, one side padding and one size of sign for each.
function report() {
  const allowed = (f, shot) => ALLOW.find((a) => a.check === f.check && a.what.test(f.what + " " + f.detail) && (!a.shot || a.shot.test(shot)));
  const totals = {};
  const allowedTotals = {};
  const faults = [];
  const kinds = new Map();
  for (const m of measured) {
    for (const f of m.findings) {
      const a = allowed(f, m.shot);
      if (a) {
        allowedTotals[f.check] = (allowedTotals[f.check] || 0) + 1;
        f.allowed = a.why;
        continue;
      }
      totals[f.check] = (totals[f.check] || 0) + 1;
      faults.push({ shot: m.shot, ...f });
    }
    for (const z of m.sizes) {
      // For a finger every button is larger, and those are of one size among themselves.
      if (m.touched) z.kind += ", touched";
      if (!kinds.has(z.kind)) kinds.set(z.kind, new Map());
      const k = z.sign ? `${z.sign} px` : `${z.height} px tall, padding ${z.side}`;
      const at = kinds.get(z.kind);
      if (!at.has(k)) at.set(k, []);
      if (at.get(k).length < 3) at.get(k).push(`${m.shot}: ${z.what}`);
    }
  }
  const sizes = {};
  for (const [kind, at] of kinds) {
    sizes[kind] = Object.fromEntries(at);
    if (at.size > 1) {
      const f = { check: "size", what: kind, detail: `${at.size} sizes: ${[...at.keys()].join("; ")}`, n: 1, examples: Object.fromEntries(at) };
      if (allowed(f, "")) allowedTotals.size = (allowedTotals.size || 0) + 1;
      else ((totals.size = (totals.size || 0) + 1), faults.push({ shot: "(all)", ...f }));
    }
  }
  const texts = {};
  for (const m of measured)
    for (const [k, v] of Object.entries(m.texts ?? {})) {
      const t = (texts[k] ??= { n: 0, shots: 0, at: {} });
      t.n += v.n;
      t.shots++;
      if (Object.keys(t.at).length < 12) t.at[v.at] ??= `${m.shot}: ${v.said}`;
      delete m.texts;
    }
  const scrolls = {};
  for (const m of measured) for (const x of m.scrolls) (scrolls[x.what] ??= new Set()).add(m.width);
  writeFileSync(
    "/w/shots/measure.json",
    JSON.stringify({ totals, allowed: allowedTotals, faults, sizes, texts, scrolls: Object.fromEntries(Object.entries(scrolls).map(([k, v]) => [k, [...v].sort((a, b) => a - b)])), shots: measured }, null, 1),
  );
  const line = (t) => Object.entries(t).map(([k, v]) => `${k} ${v}`).join(", ") || "none";
  console.log(`measure: ${measured.length} pictures; faults: ${line(totals)}; allowed: ${line(allowedTotals)}`);
  for (const f of faults.slice(0, 40)) console.log(`  ${f.shot}: ${f.check} ${f.what}: ${f.detail}${f.n > 1 ? ` (${f.n} times)` : ""}`);
  if (faults.length) {
    console.log(`measure: ${faults.length} faults, all in /w/shots/measure.json`);
    process.exitCode = 1;
  }
}
