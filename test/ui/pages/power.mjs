// Turning devices on and off: the menu, what is asked before, an order under way, the BMC tab, a
// job of orders and the settings. They are photographed on a server of their own that collects,
// started with the example, whose machines exist in its memory only: no order leaves it.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8745";
const at = {};
let cookie = null;
let signed = null;

const send = async (method, path, body, headers = signed) => {
  const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};
// order gives an order and waits until its job is over.
const order = async (names, action, more = {}) => {
  const { job_id } = await (await send("POST", "/power", { device_ids: names.map((n) => at[n]), action, ...more })).json();
  for (let i = 0; i < 600; i++) {
    const j = await (await send("GET", `/jobs/${job_id}`)).json();
    if (j.finished_at) break;
    await new Promise((r) => setTimeout(r, 200));
  }
  return job_id;
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/power", "--listen", "127.0.0.1:8745", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/power/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  for (const d of (await (await send("GET", "/devices?limit=500")).json()).items) at[d.name] = d.id;
  // A device with something of each kind behind it, and a job whose devices ended in several ways.
  await order(["cn003"], "boot", { boot_device: "network" });
  await order(["cn003"], "identify_on");
  await order(["cn004"], "shutdown");
  at.job = await order(["cn001", "cn002", "cn005", "cn023", "cn007"], "force_restart");
}

export async function run({ page: other, width, theme, locale, shot }) {
  const ko = locale === "ko";
  const ctx = await other.context().browser().newContext({
    viewport: other.viewportSize(),
    locale: ko ? "ko-KR" : "en-US",
    colorScheme: theme,
    timezoneId: "Asia/Seoul",
  });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    if (ready) await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const menu = page.getByRole("button", { name: ko ? "전원" : "Power", exact: true });
  // ask opens the window of the menu's nth action. Taking a picture of a tall page moves it, which
  // closes an open menu, so it is opened again when it is not there.
  const ask = async (n) => {
    const item = page.getByRole("menuitem").nth(n);
    if (!(await item.isVisible())) await menu.click();
    await item.click();
  };

  await go(`/devices/${at.cn004}`, "main table");
  await take("power-turned-off");
  await menu.click();
  await take("power-menu");
  await ask(3);
  await take("power-force");
  await page.keyboard.press("Escape");

  await go(`/devices/${at.cn003}/bmc`, "main section table");
  await page.getByRole("button", { name: ko ? "변경" : "Change" }).waitFor();
  await take("power-bmc", true);
  await page.getByRole("button", { name: ko ? "변경" : "Change" }).click();
  await take("power-boot");
  await page.keyboard.press("Escape");

  await go("/devices?q=cn0", "main tbody tr");
  for (let i = 0; i < 5; i++) await page.locator("main tbody input[type=checkbox]").nth(i).click();
  await take("power-picked");
  await menu.click();
  await take("power-picked-menu");
  await ask(0);
  await take("power-several");
  await page.keyboard.press("Escape");

  await go(`/jobs/${at.job}`, "main tbody tr");
  await take("power-job", true);
  await go("/settings/power", "[role=dialog]");
  await take("power-settings");
  // The devices picked in a rack.
  const rack = (await (await page.request.get(base + "/api/v1/devices?q=cn003")).json()).items[0].rack_id;
  await go(`/racks/${rack}`, "main input[type=checkbox]");
  await page.locator("main input[type=checkbox]").first().click();
  await take("power-rack");
  await ctx.close();
}
