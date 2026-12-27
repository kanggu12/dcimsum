// What runs on devices before they are turned off: the power window with the nodes of a device in its
// clusters and the choice to take them out of work first, the window that puts them back after a
// start, a device's nodes on its BMC tab, the question asked again, and a job's steps. They are
// photographed on a server of their own that collects and reads clusters, started with the example,
// whose machines and clusters exist in its memory only: no order leaves it.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8761";
const at = {};
let cookie = null;
let signed = null;

const send = async (method, path, body, headers = signed) => {
  const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};
// order gives an order and waits until its job is over: a drain waits for the example's jobs to end,
// which takes up to half a minute.
const order = async (names, action, more = {}) => {
  const { job_id } = await (await send("POST", "/power", { device_ids: names.map((n) => at[n]), action, ...more })).json();
  for (let i = 0; i < 900; i++) {
    const j = await (await send("GET", `/jobs/${job_id}`)).json();
    if (j.finished_at) break;
    await new Promise((r) => setTimeout(r, 200));
  }
  return job_id;
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/ops", "--listen", "127.0.0.1:8761", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/ops/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  for (const d of (await (await send("GET", "/devices?limit=500")).json()).items) at[d.name] = d.id;
  // The clusters are read once before anything is asked of their nodes.
  for (let i = 0; ; i++) {
    const n = (await (await send("POST", "/power/nodes", { device_ids: [at.cn001, at.gpu02] })).json()).items;
    if (n.length === 2) break;
    if (i > 150) throw new Error("the example's clusters were not read");
    await new Promise((r) => setTimeout(r, 200));
  }
  // A node taken out of work before its device was turned off, and a job of two that did the same.
  await order(["cn002"], "shutdown", { drain: true });
  at.job = await order(["cn005", "cn006"], "shutdown", { drain: true, drain_wait_min: 5 });
}

export async function run({ page: other, theme, locale, shot }) {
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
  // ask opens the window of an item of the menu, once what it says of the nodes is there.
  const ask = async (item, ready = "ul li") => {
    await menu.click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.locator(ready).first().waitFor();
    return dialog;
  };

  // A compute node at work, before it is shut down.
  await go(`/devices/${at.cn001}`, "main table");
  const dialog = await ask(ko ? "정상 종료" : "Shut down");
  await take("ops-dialog");
  await dialog.getByRole("radio").nth(1).click();
  await take("ops-dialog-now");
  await page.keyboard.press("Escape");

  // The one that was taken out, before it is turned on again.
  await go(`/devices/${at.cn002}`, "main table");
  await ask(ko ? "켜기" : "Power on", "[role=switch]");
  await take("ops-on");
  await page.keyboard.press("Escape");

  await go(`/devices/${at.cn002}/bmc`, "main section ul li");
  await take("ops-bmc", true);

  // An order whose node did not empty in time, as the server keeps it.
  const failed = { id: 999, device_id: at.cn003, device_name: "cn003", job_id: null, action: "shutdown", boot_device: "", boot_always: false, state: "failed", source: "redfish", power_before: "on", power_after: "on", error_class: "not_empty", error_detail: "after 60 s, slurm-cn/cn003: 2 jobs; nothing was switched", actor: "admin", created_at: Date.now() - 70000, sent_at: null, finished_at: Date.now() - 5000, via: "bmc", outlet: "", drain: true, drain_wait: 60, put_back: false };
  await page.route(/\/api\/v1\/power\/actions\?(?!.*open=).*limit=1/, (route) => route.fulfill({ json: { items: [failed], total: 1 } }));
  await go(`/devices/${at.cn003}/bmc`, "main section button.btn-sm");
  await take("ops-again");
  await page.unroute(/\/api\/v1\/power\/actions\?(?!.*open=).*limit=1/);

  await go(`/jobs/${at.job}`, "main tbody tr");
  await page.locator("main ul li").first().waitFor();
  await take("ops-job", true);
  await ctx.close();
}
