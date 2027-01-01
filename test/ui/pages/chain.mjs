// The chain of power: its page with what each part carries, a failure of a source with its racks on
// the plan, the sheet of a source, the rack's and the PDU's lines, a device's feeds, a viewer's page
// and the empty one. They are photographed on a server of their own started with the example,
// whose machines and PDUs exist in its memory and say what they draw, so that the loads are there.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8749";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/chain", "--listen", "127.0.0.1:8749", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  let signed = {};
  const send = async (method, path, body) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/chain/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  await send("POST", "/users", { username: "vera", display_name: "", password: "correct horse battery", role: "viewer", locale: "en" });
  const get = async (path) => (await send("GET", path)).json();
  // The loads come with the first readings of the example's machines and PDUs.
  for (let i = 0; ; i++) {
    const chain = await get("/power");
    if (chain.nodes.filter((n) => n.level === "pdu" && n.load_w > 0).length >= 4) break;
    if (i > 240) throw new Error("the example's PDUs said nothing of their load");
    await new Promise((r) => setTimeout(r, 500));
  }
  const chain = await get("/power");
  at.ups = chain.nodes.find((n) => n.level === "source" && n.name === "UPS-A").id;
  at.pdu = chain.nodes.find((n) => n.level === "pdu" && n.name === "pdu-a02-a").id;
  at.rack = chain.nodes.find((n) => n.level === "pdu" && n.name === "pdu-a02-a").rack_id;
  at.lone = (await get("/devices?q=cn020")).items.find((d) => d.name === "cn020").id;
  // The UPSes and cooling units of Hall A say what they read with their first reading too.
  at.hall = (await get("/rooms")).items.find((r) => r.name === "Hall A").id;
  for (let i = 0; ; i++) {
    const plant = await get(`/plant?room_id=${at.hall}`);
    if (plant.items.filter((u) => (u.ups ?? u.cooling)?.at).length >= 4) break;
    if (i > 240) throw new Error("the example's UPSes and cooling units said nothing");
    await new Promise((r) => setTimeout(r, 500));
  }
  at.crah = (await get(`/room-objects?room_id=${at.hall}`)).items.find((o) => o.label === "CRAH 2").id;
  at.report = (await get("/rcas")).items.find((r) => r.title.startsWith("Rack A04")).id;
  at.crahDevice = (await get("/devices?q=crah-2")).items.find((d) => d.name === "crah-2").id;
}

// A context of one person on that server, in the theme and language of the walk.
async function signedIn(other, theme, locale, ko, as) {
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  if (as) {
    const r = await ctx.request.post(base + "/api/v1/auth/login", { data: { username: as, password: "correct horse battery" } });
    if (!r.ok()) throw new Error(`login ${as}: ${r.status()}`);
  } else {
    await ctx.addCookies([cookie]);
  }
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  return { ctx, page };
}

export async function run({ page: other, base: own, width, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const { ctx, page } = await signedIn(other, theme, locale, ko);
  const take = (name, full) => shot(name, full, page);
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator(ready).locator("visible=true").first().waitFor();
    await page.mouse.move(0, 0);
  };
  // A row with a link is one of the tree's own: skeleton rows match a plainer selector, and the
  // picture then caught the load bars halfway through growing.
  await go("/power", "main tbody tr td a[href]");
  await take("chain", true);
  await go(`/power?fail=source:${at.ups}`, "main section svg g.cabinet");
  await take("chain-fail", true);
  await go("/power", "main tbody tr td a[href]");
  await page.getByRole("button", { name: L("Add source", "전원 추가") }).click();
  await page.getByRole("dialog").waitFor();
  await take("chain-source");
  await page.keyboard.press("Escape");
  await go(`/power?at=pdu:${at.pdu}`, "main tbody tr[aria-current]");
  await page.locator("main tbody tr[aria-current]").getByRole("button", { name: L("More", "더 보기") }).click();
  // Of the PDU: it stands in the row of its circuit.
  await page.getByRole("menuitem", { name: L(/^Change the circuit/, /회로 변경$/) }).first().click();
  await page.getByRole("alertdialog").waitFor();
  await take("chain-move");
  await page.keyboard.press("Escape");
  // The energy of the months, with its two sheets.
  await go("/power/energy", "[data-figure] .readout");
  await take("energy", true);
  await page.getByRole("button", { name: L("Bills", "고지서") }).click();
  await page.locator("[role=dialog] input").first().waitFor();
  await page.waitForTimeout(400);
  await take("energy-bills");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Meters", "계량기") }).click();
  await page.locator("[role=dialog]").getByText("main-meter").waitFor();
  await page.waitForTimeout(400);
  await take("energy-meters");
  await page.keyboard.press("Escape");
  // How dependable they were, and what they are to be.
  await go("/reliability", "[data-figure] .readout");
  await take("reliability", true);
  await page.getByRole("button", { name: L("Targets", "목표와 기준"), exact: true }).click();
  await page.locator("[role=dialog] input").first().waitFor();
  await page.waitForTimeout(400);
  await take("reliability-rules");
  await page.keyboard.press("Escape");
  // What went wrong: the reports, one of them with its form and its sheets, what they have to be done and what they come to.
  await go("/rca", "main tbody a");
  await take("rca-list", true);
  await go(`/rca/${at.report}`, ".lane-bar");
  await take("rca-report", true);
  await page.getByRole("button", { name: L("Edit", "편집"), exact: true }).click();
  await page.locator("[role=dialog] input").first().waitFor();
  await page.waitForTimeout(600);
  await take("rca-form");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L(/^Edit cause/, /^원인 수정/) }).first().click();
  await page.locator("[role=dialog] .write-page").first().waitFor();
  await page.waitForTimeout(400);
  await take("rca-cause");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Add an action", "조치 추가") }).first().click();
  await page.locator("[role=dialog] .write-page").first().waitFor();
  await page.waitForTimeout(400);
  await take("rca-action");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Report", "보고서"), exact: true }).click();
  await page.locator(".paper").waitFor();
  await page.waitForTimeout(400);
  await take("rca-paper");
  await page.keyboard.press("Escape");
  await go("/rca/actions", "main tbody .check");
  await take("rca-actions", true);
  await go("/rca/analysis", "[data-figure] .readout");
  await take("rca-analysis", true);
  await go(`/racks/${at.rack}`, 'main a[href^="/power?at="]');
  await take("chain-rack");
  await go(`/devices/${at.pdu}`, "main dd a[href^='/power?at=']");
  await take("chain-pdu");
  await go(`/devices/${at.lone}/hardware#feeds`, "#feeds tbody tr");
  await take("chain-feeds");

  // The plan of the hall with what its UPSes and cooling units say, one picked with its panel, the
  // same in 3D, the unit's own page and the overview's kinds.
  await go(`/plan/${at.hall}`, `svg [data-key="room_object:${at.crah}"]`);
  // The readings come with their own answer; on a phone the boxes are too small for them.
  await page.locator("svg [data-unit]").first().waitFor({ timeout: 5000 }).catch(() => {});
  await take("plant-plan");
  await page.locator(`svg [data-key="room_object:${at.crah}"]`).first().click();
  await page.locator("aside").getByText("Air filter clogged").waitFor();
  await take("plant-panel");
  // On a phone the panel is a sheet over the plan: it is closed before the view is changed.
  if (width < 1000) await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "3D", exact: true }).click();
  // The words on the floor come once the view stands still.
  await page.locator("[data-drawing] canvas").first().waitFor();
  await page.mouse.move(0, 0);
  await page.waitForTimeout(1500);
  await take("plant-3d");
  await page.getByRole("button", { name: "2D", exact: true }).click();
  await go(`/devices/${at.crahDevice}/hardware`, "main table");
  await take("plant-device", true);
  await go("/", "main section");
  // The overview comes in parts, each with its skeleton until it has its numbers, and fades in.
  await page.waitForFunction(() => !document.querySelector("main .skeleton"), null, { timeout: 30000 });
  await page.waitForTimeout(800);
  await take("plant-overview", true);
  await ctx.close();

  // A viewer has the page to read, with nothing to change.
  const viewer = await signedIn(other, theme, locale, ko, "vera");
  await viewer.page.goto(base + "/power");
  await viewer.page.locator("main tbody tr td a[href]").locator("visible=true").first().waitFor();
  await shot("chain-viewer", false, viewer.page);
  await viewer.ctx.close();

  // The walk's own server has no chain: its page is the empty one.
  await other.goto(own + "/power");
  await other.locator("main .panel").first().waitFor();
  await shot("chain-empty", false, other);
  // And its rooms have nothing that feeds them: the sheet that sets all of a room up, with what it would make.
  await other.goto(own + "/power?build=1");
  await other.locator("[role=dialog] tbody tr").first().waitFor();
  await other.waitForTimeout(500);
  await shot("chain-build", false, other);
}
