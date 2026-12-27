// The graphs over time, on a server of their own started with the example: a server, one with GPUs, a
// switch, a UPS that ran on its battery last night, a cooling unit and a PDU; a stretch that was dragged
// out, and the week before behind it; a rack with the air of each of its devices, a room on the front
// page, and when issues began.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8771";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/trends", "--listen", "127.0.0.1:8771", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/trends/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const get = async (path) => (await send("GET", path)).json();
  for (let i = 0; ; i++) {
    const g = await get("/graph?hours=24");
    if (g.watts.filter((w) => w !== null).length > 20) break;
    if (i > 240) throw new Error("the example has no readings");
    await new Promise((r) => setTimeout(r, 500));
  }
  const all = (await get("/devices?limit=5000")).items;
  for (const [key, name] of Object.entries({ server: "cn050", gpu: "gpu05", cable: "cn021", leaf: "leaf-a01", ups: "ups-b", crah: "crah-2", pdu: "pdu-a01-a", filling: "st01", silent: "cn019" })) at[key] = all.find((d) => d.name === name).id;
  const racks = (await get("/racks")).items;
  at.rack = racks.find((r) => r.name === "A05").id;
  at.over = racks.find((r) => r.name === "A07").id;
  at.metered = racks.find((r) => r.name === "A01").id;
  at.hall = racks.find((r) => r.name === "A05").room_id;
}

export async function run({ page: other, theme, locale, ko, shot }) {
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full = true) => shot(name, full, page);
  const go = async (path, ready = "main svg[data-drawing]") => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator(ready).locator("visible=true").first().waitFor();
    await page.waitForFunction(() => !document.querySelector("main .skeleton"), null, { timeout: 30000 });
    await page.mouse.move(0, 0);
    await page.waitForTimeout(600);
  };
  const trends = (id, q = "") => go(`/devices/${id}/trends${q}`);
  const now = Date.now();
  await trends(at.server);
  await take("trends-server");
  await trends(at.server, "?vs=week");
  await take("trends-week");
  await trends(at.gpu);
  await take("trends-gpu");
  await trends(at.cable, "?h=168");
  await take("trends-errors");
  await trends(at.leaf);
  await take("trends-switch");
  await trends(at.ups);
  await take("trends-ups");
  await trends(at.crah);
  await take("trends-cooling");
  await trends(at.pdu);
  await take("trends-pdu");
  await trends(at.silent);
  await take("trends-silent");
  // Half a year asked for of two weeks begins with them, and a stretch of last night by its ends.
  await trends(at.filling, "?h=4320");
  await take("trends-long");
  await trends(at.server, `?from=${now - 9 * 86_400_000}&to=${now - 8 * 86_400_000}`);
  await take("trends-past");
  await go(`/devices/${at.ups}`);
  await take("trends-now-ups", false);
  await go(`/devices/${at.crah}`);
  await take("trends-now-cooling", false);
  await go(`/devices/${at.filling}`);
  await take("trends-now-disk", false);
  for (const [name, id] of [["rack", at.rack], ["over", at.over], ["metered", at.metered]]) {
    await go(`/racks/${id}#trend`, "#trend svg[data-drawing]");
    await page.locator("#trend").scrollIntoViewIfNeeded();
    await take(`trends-${name}`, false);
  }
  await go("/?view=detail", "#trend svg[data-drawing]");
  await take("trends-front");
  await go(`/?room=${at.hall}&h=168&vs=week`, "#trend svg[data-drawing]");
  await page.locator("#trend").scrollIntoViewIfNeeded();
  await take("trends-room", false);
  await go("/issues?state=closed", "main table");
  await take("trends-issues");
  // The time of the graphs, open.
  await trends(at.server);
  await page.getByRole("button", { name: ko ? "구간 선택" : "Choose a time" }).click();
  await page.getByRole("dialog").waitFor();
  await take("trends-pick", false);
  await ctx.close();
}
