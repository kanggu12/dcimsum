// What the makers' lists bring to the pages: the breakers of a PDU, the sensors of a room on their device and on
// the plan, and the definitions of devices that no list fits, looked for and tried on a device. The server is one of
// its own that collects, started with the example, whose machines are in its memory only.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8783";
const at = {};
let cookie = null;
let signed = null;
let hall = 0;

const send = async (method, path, body, headers = signed) => {
  const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};

const own = "1.3.6.1.4.1.32473.2.1";
export const definition = {
  name: "Example PDU, 24 outlets",
  description: "",
  object_id: own,
  entries: [
    { fact: "pdu.power_watts", oid: `${own}.2.1.0`, scale: 0.1 },
    { fact: "outlet.name", oid: `${own}.3.1.1` },
    { fact: "outlet.state", oid: `${own}.3.1.2`, states: { 1: "on", 2: "off" } },
    { fact: "outlet.power_watts", oid: `${own}.3.1.4`, scale: 0.1 },
    { fact: "breaker.current_amps", oid: `${own}.4.1.3`, scale: 0.1 },
    { fact: "breaker.rated_amps", oid: `${own}.4.1.4`, scale: 0.1 },
    { fact: "room.temperature", oid: `${own}.5.1.3.1`, scale: 0.1, name: "Rack" },
    { fact: "room.humidity", oid: `${own}.5.1.9.1`, name: "Rack" },
  ],
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/makers", "--listen", "127.0.0.1:8783", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/makers/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  for (const d of (await (await send("GET", "/devices?limit=500")).json()).items) at[d.name] = d.id;
  hall = (await (await send("GET", "/rooms")).json()).items.find((r) => r.name === "Hall A").id;
  // A PDU whose breakers are held to a lower limit, for a fault of one.
  await send("PUT", `/limits/devices/${at["pdu-a02-a"]}`, { limits: { bank_warning_percent: 30, bank_critical_percent: 95 } });
  const { job_id } = await (await send("POST", "/collect", { device_ids: [at["pdu-a02-a"], at["pdu-a01-a"], at["env-1"]] })).json();
  for (let i = 0; i < 300; i++) {
    if ((await (await send("GET", `/jobs/${job_id}`)).json()).finished_at) break;
    await new Promise((r) => setTimeout(r, 100));
  }
}

export async function run({ page: other, theme, locale, shot }) {
  const ko = locale === "ko";
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  const headers = { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" };
  await page.request.put(base + "/api/v1/auth/prefs", { headers: { ...headers, "If-Match": `"${me.user.version}"` }, data: { display_name: me.user.display_name, locale, theme } });
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    if (ready) await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.locator("aside[role=dialog]");
  const button = (name, inside = page) => inside.getByRole("button", { name, exact: true });

  const pdu = `/devices/${at["pdu-a02-a"]}`;
  await go(pdu, "main table");
  await take("makers-pdu");
  await go(`${pdu}/hardware`, "main table");
  await take("makers-pdu-hardware", true);
  await go(`${pdu}/trends#bank`, "main figure, main svg");
  await take("makers-pdu-trends");
  const env = `/devices/${at["env-1"]}`;
  await go(env, "main li a");
  await take("makers-room", true);
  await go(`${env}/hardware`, "main table");
  await take("makers-room-hardware");
  await go(`${env}/trends`, "main svg");
  await take("makers-room-trends", true);

  // One that answers and whose maker is not known: its facts have only who it is.
  await page.route(`**/api/v1/devices/${at["env-1"]}/facts`, async (r) => {
    const said = await (await r.fetch()).json();
    await r.fulfill({ json: { ...said, facts: said.facts.filter((f) => !f.key.startsWith("env.")) } });
  });
  await go(env, "main p a.btn");
  await take("makers-unlisted");
  await page.unroute(`**/api/v1/devices/${at["env-1"]}/facts`);

  await page.goto(`${base}/plan/${hall}`);
  await page.locator("svg [data-probe]").first().waitFor({ timeout: 10000 }).catch(() => {});
  await take("makers-plan");
  const spot = page.locator("svg [data-key^='room_object']").filter({ has: page.locator("circle") });
  const list = (await (await page.request.get(`${base}/api/v1/room-objects?room_id=${hall}`)).json()).items;
  await page.locator(`svg [data-key="room_object:${list.find((o) => o.label === "Cold aisle").id}"]`).first().click();
  if (await spot.count()) await page.locator("aside").last().waitFor();
  await take("makers-plan-sensor");

  // The definitions: none, then one, its form with what came back, and a look around in the device.
  for (const d of (await (await page.request.get(base + "/api/v1/snmp/definitions")).json()).items) await page.request.delete(`${base}/api/v1/snmp/definitions/${d.id}`, { headers: { ...headers, "If-Match": `"${d.version}"` } });
  await go("/access/snmp", "main button.btn-primary");
  await take("makers-defs-none");
  await page.request.post(base + "/api/v1/snmp/definitions", { headers, data: definition });
  await go("/access/snmp", "main tbody tr td");
  await take("makers-defs");
  await page.locator("main tbody tr").first().click();
  await sheet.waitFor();
  await sheet.getByRole("button", { name: L("Try on", "테스트할 장비") }).click();
  await page.getByRole("option", { name: /pdu-a01-a/ }).click();
  await button(L("Try", "테스트"), sheet).click();
  await sheet.getByText(L("The device has nothing at this OID", "이 OID에 값이 없습니다")).waitFor();
  await take("makers-defs-form");
  await sheet.getByRole("button", { name: L("Edit Outlet: on or off", "아울렛: 켜짐, 꺼짐 편집") }).click();
  await take("makers-defs-entry");
  await button(L("Browse", "값 찾아보기"), sheet).click();
  await page.getByText(L("What pdu-a01-a answers", "pdu-a01-a의 SNMP 값")).waitFor();
  await sheet.last().getByText(`${own}.2.1.0`).waitFor();
  await take("makers-defs-browse");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await go("/settings/health", "[role=dialog]");
  await take("makers-settings");
  await ctx.close();
}
