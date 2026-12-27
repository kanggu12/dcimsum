// The two monitorings, on a server of their own started with the example: all machines by their operating systems and by
// their BMCs, and the two tabs of a device, of one that is well, of one with a bad module and of one with a dead supply.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8782";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/monitor", "--listen", "127.0.0.1:8782", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/monitor/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const get = async (path) => (await send("GET", path)).json();
  // The graphs of the last day are written after the devices.
  for (let i = 0; ; i++) {
    const g = await get("/graph?hours=24");
    if (g.watts.filter((w) => w !== null).length > 20) break;
    if (i > 240) throw new Error("the example has no readings");
    await new Promise((r) => setTimeout(r, 500));
  }
  const all = (await get("/devices?limit=5000")).items;
  for (const [key, name] of Object.entries({ gpu: "gpu03", module: "cn036", supply: "cn017", disk: "cn009", hot: "cn050" })) at[key] = all.find((d) => d.name === name).id;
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
  const go = async (path) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator("main [data-drawing]").locator("visible=true").first().waitFor();
    await page.waitForFunction(() => !document.querySelector("main .skeleton"), null, { timeout: 30000 });
    await page.mouse.move(0, 0);
    await page.waitForTimeout(600);
  };
  await go("/monitor/os");
  await take("monitor-os");
  await page.getByRole("radio", { name: ko ? /^대기 비율/ : /^Waiting/ }).click();
  await page.locator("main section button[title]").first().hover();
  await take("monitor-os-wait", false);
  await go("/monitor/bmc");
  await take("monitor-bmc");
  await go(`/devices/${at.gpu}/bmc`);
  await take("monitor-device-gpu");
  await go(`/devices/${at.module}/bmc#dimm/DIMM%20B1`);
  await take("monitor-device-module");
  await go(`/devices/${at.supply}/bmc`);
  await take("monitor-device-supply");
  await go(`/devices/${at.disk}/software`);
  await take("monitor-device-os");
  await ctx.close();
}
