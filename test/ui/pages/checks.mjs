// Checks of racks at the racks: the drift page's part of what they found, the racks list and a
// rack page with when each rack was last checked, and a check on a phone with its sheets. They are
// photographed on a server of their own started with the example, whose three checks are there; a
// fourth is under way, with a device marked of each kind and one not on record.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8753";
const at = {};
let cookie = null;

// freeAt is the highest unit of a rack where h units are free, or 0.
function freeAt(devices, height, h) {
  const taken = new Set();
  for (const d of devices) if (d.position_u != null) for (let u = d.position_u; u < d.position_u + d.height_u; u++) taken.add(u);
  for (let u = height - h + 1; u >= 1; u--) if (![...Array(h).keys()].some((i) => taken.has(u + i))) return u;
  return 0;
}

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/checks", "--listen", "127.0.0.1:8753", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
    return r.json();
  };
  const r = await fetch(base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: readFileSync("/w/checks/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const [name, value] = r.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await r.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  // A check due after 30 days, so that the rack checked some forty days ago says so.
  const s = await fetch(base + "/api/v1/settings", { headers: signed });
  await fetch(base + "/api/v1/settings", { method: "PUT", headers: { "Content-Type": "application/json", "If-Match": s.headers.get("ETag"), ...signed }, body: JSON.stringify({ values: { "health.rack_check_days": 30 } }) });

  const racks = (await send("GET", "/racks?limit=500")).items;
  at.a08 = racks.find((x) => x.name === "A08").id;
  at.a06 = racks.find((x) => x.name === "A06").id;
  const done = (await send("GET", "/rack-checks?state=done&limit=50")).items;
  at.found = done.find((c) => c.rack_id === at.a08).id;
  at.device = done.find((c) => c.rack_id === at.a08).findings[0].device_id;
  // A rack the example did not check, under way: the top device as recorded, the next missing,
  // the third different, and a device there that is not on record.
  const rack = racks.find((x) => !["A01", "A06", "A08"].includes(x.name) && x.devices >= 5);
  const c = await send("POST", "/rack-checks", { rack_id: rack.id });
  at.open = c.id;
  const order = [...c.to_check].sort((a, b) => (b.position_u ?? -1) + b.height_u - ((a.position_u ?? -1) + a.height_u));
  const mark = (d, body) => send("PUT", `/rack-checks/${c.id}/marks/${d.id}`, { serial: "", note: "", ...body });
  await mark(order[0], { verdict: "as_recorded" });
  await mark(order[1], { verdict: "missing" });
  await mark(order[2], { verdict: "different", serial: "J8K2M41", note: "The front bezel is of another model." });
  const devices = (await send("GET", `/devices?rack=${rack.id}&limit=5000`)).items;
  await send("POST", `/rack-checks/${c.id}/found`, { position_u: freeAt(devices, rack.height_u, 1), height_u: 1, model: "Unlabeled 1U switch", serial: "", note: "Not cabled." });
  // The device in view is the fourth from the top, the next to mark.
  at.next = `d${order[3].id}`;
  // Another rack, checked partly: one device marked and the check ended with the rest not marked.
  const other = racks.find((x) => !["A01", "A06", "A08", rack.name].includes(x.name) && x.devices >= 4);
  const p = await send("POST", "/rack-checks", { rack_id: other.id });
  const top = [...p.to_check].sort((a, b) => (b.position_u ?? -1) + b.height_u - ((a.position_u ?? -1) + a.height_u))[0];
  await send("PUT", `/rack-checks/${p.id}/marks/${top.id}`, { verdict: "as_recorded", serial: "", note: "" });
  await send("POST", `/rack-checks/${p.id}/end`, { rest: "leave" });
  at.partial = p.id;
}

export async function run({ page: other, width, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1, main a.btn-quiet").first().waitFor();
    await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");

  await go("/drift/checks", "main tbody tr a");
  await take("checks-drift");
  await go("/drift/checks?show=all", "main tbody tr a");
  await take("checks-drift-all", true);
  await go("/racks", "main tbody tr a");
  await take("checks-racks");
  await go(`/racks/${at.a06}`, "main svg");
  await take("checks-rack-due");

  // The check under way, the next device in view, and its two sheets.
  await go(`/checks/${at.open}?at=${at.next}`, "main section[aria-live]");
  await take("checks-open", true);
  await page.getByRole("button", { name: L("Different", "다름"), exact: true }).click();
  await sheet.waitFor();
  await take("checks-different");
  await page.keyboard.press("Escape");
  await sheet.waitFor({ state: "detached" });
  await page.getByRole("button", { name: L("Add a device not on record", "미등록 장비 추가") }).click();
  await sheet.waitFor();
  await take("checks-found");
  await page.keyboard.press("Escape");
  await sheet.waitFor({ state: "detached" });
  await page.getByRole("button", { name: L("End the check", "점검 끝내기") }).click();
  await page.getByRole("alertdialog").waitFor();
  await take("checks-end");
  await page.getByRole("alertdialog").getByRole("button", { name: L("Cancel", "취소") }).click();

  // One that was ended, with what it found.
  await go(`/checks/${at.found}`, "main tbody tr");
  await take("checks-ended");
  // One ended early, which says it is partial.
  await go(`/checks/${at.partial}`, "main tbody tr");
  await take("checks-partial", true);
  // A device's page with what the check found of it.
  await go(`/devices/${at.device}`, "main table");
  await take("checks-device", true);

  // With none yet.
  await page.route("**/api/v1/rack-checks?**", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await go("/drift/checks?show=all", "main .panel");
  await take("checks-drift-empty");
  await ctx.close();
}
