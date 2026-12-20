// The followed NetBoxes: their part of the page for import and export, the form with what it would take
// in, a run's results and the job. They are on a server of their own that reads them from a small NetBox
// here (test/ui/netbox.mjs), and things are changed on both sides after the first run.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { machine, netbox, netboxToken } from "../netbox.mjs";

const base = "http://127.0.0.1:8748";
const at = {};
let cookie = null;

const until = async (what, done) => {
  for (let i = 0; i < 200; i++) {
    const v = await done();
    if (v) return v;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`${what} did not happen`);
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/netbox", "--listen", "127.0.0.1:8748", "--log-level", "warn"], { cwd: "/w", stdio: "ignore", env: { ...process.env, DCIMSUM_ALLOW_THIS_HOST: "1" } });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  await until("the start of the server", () => fetch(base + "/api/v1/info").then((r) => r.ok, () => false));
  let signed = {};
  const send = async (method, path, body, match) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed, ...(match ? { "If-Match": `"${match}"` } : {}) }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r.status === 204 ? null : r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/netbox/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "empty" });

  const nb = await netbox();
  const [rack] = nb.data["dcim/racks"];
  for (let id = 3; id <= 10; id++) nb.data["dcim/racks"].push({ ...rack, id, name: `N${String(id).padStart(2, "0")}` });
  // Enough devices that a list goes past its first lines.
  for (let i = 20; i < 36; i++) nb.data["dcim/devices"].push(machine(i, `cn${i}`, 1 + (i % 2), i));
  const ran = async (id, n) => until(`run ${n}`, async () => ((await (await send("GET", `/netboxes/${id}/runs`)).json()).total >= n && !(await (await send("GET", `/netboxes/${id}`)).json()).running));
  const box = await (await send("POST", "/netboxes", { name: "Main", url: nb.url, token: netboxToken, every_hours: 24, partly: true })).json();
  await ran(box.id, 1);
  const named = async (n) => (await (await send("GET", `/devices?q=${n}&limit=10`)).json()).items.find((d) => d.name === n);
  // A person puts a serial right and deletes a device; NetBox has another serial, loses one and has two more.
  const d = await named("nb01");
  const { name: dn, kind, role_id, status, rack_id, position_u, height_u, face, full_depth, host_ip, recorded_manufacturer, recorded_model } = d;
  await send("PUT", `/devices/${d.id}`, { name: dn, kind, role_id, status, rack_id, position_u, height_u, face, full_depth, host_ip, recorded_manufacturer, recorded_model, recorded_serial: "S1029-7781" }, d.version);
  const gone = await named("cn20");
  await send("DELETE", `/devices/${gone.id}`, undefined, gone.version);
  Object.assign(nb.device("nb01"), { serial: "S1029-7718" });
  Object.assign(nb.device("nb02"), { position: 20, status: { value: "offline", label: "Offline" }, description: "Loaned to the lab" });
  nb.data["dcim/devices"] = nb.data["dcim/devices"].filter((x) => x.name !== "nb04");
  nb.data["dcim/devices"].push(machine(40, "gpu01", 2, 20), machine(41, "gpu02", 2, 24));
  at.job = (await (await send("POST", `/netboxes/${box.id}/run`)).json()).job_id;
  await ran(box.id, 2);
  // Another that does not take the token.
  const second = await (await send("POST", "/netboxes", { name: "Busan", url: nb.url, token: "nbt_old", every_hours: 0, partly: true })).json();
  await send("POST", `/netboxes/${second.id}/run`);
  await ran(second.id, 1);
  // What the next run of the first would do.
  nb.data["dcim/devices"].push(machine(42, "gpu03", 2, 28));
  at.url = nb.url;
  at.box = box.id;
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
  const take = (name, full) => shot(name, full, page);
  const sheet = page.locator("aside[role=dialog]");
  const open = async () => {
    await page.goto(base + "/import");
    await page.getByRole("button", { name: L("Preview: Main", "미리 보기: Main") }).waitFor();
  };
  await open();
  await page.getByText(L("Followed NetBoxes", "NetBox 연동"), { exact: true }).scrollIntoViewIfNeeded();
  await take("netbox", true);
  await page.goto(`${base}/import?netbox=${at.box}`);
  await sheet.locator("section").first().waitFor();
  await take("netbox-results");
  await sheet.locator("section").last().scrollIntoViewIfNeeded();
  await take("netbox-results-end");
  await open();
  await page.getByRole("button", { name: L("Preview: Main", "미리 보기: Main") }).click();
  await sheet.locator("section").first().waitFor();
  await take("netbox-preview");
  await open();
  await page.getByRole("button", { name: L("Edit Main", "Main 편집") }).click();
  await sheet.waitFor();
  await take("netbox-edit");
  await sheet.getByRole("switch").last().scrollIntoViewIfNeeded();
  await take("netbox-edit-end");
  await open();
  await page.getByRole("button", { name: L("Follow a NetBox", "NetBox 연동 추가") }).click();
  await sheet.waitFor();
  await sheet.getByLabel(L("Name", "이름"), { exact: true }).fill("Daejeon");
  await sheet.getByLabel(L("NetBox address", "NetBox 주소"), { exact: true }).fill(at.url);
  await sheet.getByLabel(L("API token", "API 토큰"), { exact: true }).fill("nbt_other");
  await sheet.getByRole("button", { name: L("Next", "다음") }).click();
  await sheet.locator("[aria-invalid=true]").waitFor();
  await take("netbox-new-refused");
  await sheet.getByLabel(L("API token", "API 토큰"), { exact: true }).fill(netboxToken);
  await sheet.getByRole("button", { name: L("Next", "다음") }).click();
  await sheet.locator("section").first().waitFor();
  await take("netbox-new-check");
  await page.goto(`${base}/jobs/${at.job}`);
  await page.getByRole("link", { name: L("Results", "결과") }).waitFor();
  await take("netbox-job");
  if (width >= 1024) {
    await page.goto(base + "/");
    await page.locator("main h1").first().waitFor();
    await page.waitForTimeout(500);
    await take("netbox-overview");
  }
  // With none yet.
  await page.route("**/api/v1/netboxes", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(base + "/import");
  await page.getByText(L("No NetBox is followed.", "연동한 NetBox가 없습니다.")).waitFor();
  await take("netbox-none", true);
  await ctx.close();
}
