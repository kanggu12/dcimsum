// Switching through the outlets of PDUs: the power window of a switch that has no BMC, with the outlets
// it switches; the choice of the way for a server that has both; a PDU's outlets with their switches and
// the windows of one, with the node of the device in it; and the steps of an order through outlets. They are photographed on a server of
// their own started with the example, whose PDUs switch their outlets in its memory only: no order
// leaves it.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8763";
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
  for (let i = 0; i < 300; i++) {
    const j = await (await send("GET", `/jobs/${job_id}`)).json();
    if (j.finished_at) break;
    await new Promise((r) => setTimeout(r, 200));
  }
  return job_id;
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/outlets", "--listen", "127.0.0.1:8763", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/outlets/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  for (const d of (await (await send("GET", "/devices?limit=500")).json()).items) at[d.name] = d.id;
  // The PDUs are read once before anything is switched.
  for (let i = 0; ; i++) {
    const o = (await (await send("POST", "/power/outlets", { device_ids: [at["leaf-a01"]] })).json()).items;
    if (o.length === 2 && o.every((x) => x.state)) break;
    if (i > 150) throw new Error("the example's PDUs were not read");
    await new Promise((r) => setTimeout(r, 200));
  }
  // A machine switched off at its outlets, so that a PDU has one off, and its job has steps.
  at.job = await order(["cn004"], "force_off", { via: "outlets" });
  // A machine with one power cable left, in the outlet of a PDU, whose node a cluster lets dcimsum
  // take out of work: the window of that outlet offers to.
  const pdu = (await (await send("GET", `/devices/${at["pdu-a01-b"]}/pdu`)).json()).outlets.find((o) => o.device_name === "cn003");
  const cable = await (await send("GET", `/cables/${pdu.cable_id}`)).json();
  await send("DELETE", `/cables/${pdu.cable_id}`, undefined, { ...signed, "If-Match": `"${cable.version}"` });
  for (let i = 0; ; i++) {
    const n = (await (await send("POST", "/power/nodes", { device_ids: [at.cn001, at.cn003] })).json()).items;
    if (n.length === 2) break;
    if (i > 150) throw new Error("the example's clusters were not read");
    await new Promise((r) => setTimeout(r, 200));
  }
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
  const ask = async (item, ready) => {
    await menu.click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByText(ready, { exact: true }).first().waitFor();
    return dialog;
  };
  const outlets = ko ? "PDU 아울렛" : "PDU outlets";

  // A switch with no BMC: what its outlets do, and which they are.
  await go(`/devices/${at["leaf-a01"]}`);
  await ask(ko ? "강제 종료" : "Force power off", outlets);
  await take("outlets-dialog");
  await page.keyboard.press("Escape");

  // A server with a BMC, switched through its outlets instead.
  await go(`/devices/${at.cn001}`, "main table");
  const dialog = await ask(ko ? "강제 재시작" : "Force restart", "BMC");
  await dialog.getByRole("radio", { name: outlets }).click();
  await dialog.locator("ul li").first().waitFor();
  await take("outlets-choice");
  await page.keyboard.press("Escape");

  // A PDU's outlets, one of them off, each with its switch; and the window of one.
  await go(`/devices/${at["pdu-a01-a"]}`, "main td button");
  await take("outlets-pdu", true);
  await go(`/devices/${at["pdu-a01-a"]}/trends`, "#trend-heat h3");
  await take("outlets-trends", true);
  await go(`/devices/${at["pdu-a01-a"]}`, "main td button");
  const row = (name) => page.locator("main tr", { has: page.getByRole("link", { name, exact: true }) });
  // outlet opens the window of an item of an outlet's menu, once what it reads is in.
  const outlet = async (name, item, ready) => {
    await row(name).getByRole("button").click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.locator(ready).first().waitFor();
    return dialog;
  };
  await outlet("cn004", ko ? "켜기" : "Turn on", "button.btn-primary:not([disabled])");
  await take("outlets-switch");
  await page.keyboard.press("Escape");
  // Off, for a node kept on by its other power cable, and for one whose only cable it is.
  await outlet("cn001", ko ? "끄기" : "Turn off", "ul li >> nth=1");
  await take("outlets-kept");
  await page.keyboard.press("Escape");
  await outlet("cn003", ko ? "끄기" : "Turn off", "[role=radiogroup]");
  await take("outlets-cut");
  await page.keyboard.press("Escape");

  await go(`/jobs/${at.job}`, "main tbody tr");
  await page.locator("main ul li").first().waitFor();
  await take("outlets-job", true);
  await ctx.close();
}
