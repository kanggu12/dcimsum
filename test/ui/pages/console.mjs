// The consoles: the button and its menu, a serial port in the dock with the row of keys, two beside each
// other, one that has ended, and the list of those that are open. On a server of their own that
// collects, started with the example, whose machines answer a few commands.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8766";
const at = {};
let cookie = null;
let signed = {};

const send = async (method, path, body, headers = signed) => {
  const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/console", "--listen", "127.0.0.1:8766", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/console/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }, {});
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  for (const d of (await (await send("GET", "/devices?limit=500")).json()).items) at[d.name] = d.id;
  // One whose serial output is kept from the start, so that there is some by the time its picture is taken.
  const kept = await (await send("GET", `/devices/${at.cn010}`)).json();
  await send("POST", "/devices/bulk", { items: [{ id: kept.id, version: kept.version }], set: { serial_log: true } });
  // One behind a jump host, of a maker whose way to the serial port is not known.
  const c = await (await send("POST", "/credentials", { name: "jump", kind: "ssh_password", username: "jump", secret: "made up" })).json();
  const p = await (await send("POST", "/access-paths", { name: "OOB jump", hops: [{ host: "192.0.2.1", port: 22, credential_id: c.id }] })).json();
  const d = await (await send("POST", "/devices", { name: "bmc-behind", kind: "server", host_ip: "192.0.2.77", bmc_address: "192.0.2.78", bmc_protocol: "redfish", bmc_access_path_id: p.id, recorded_manufacturer: "Supermicro" })).json();
  at.behind = d.id;
}

export async function run({ page: other, theme, locale, shot }) {
  const ko = locale === "ko";
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full) => shot(name, full, page);
  const says = (t) => page.waitForFunction((t) => [...document.querySelectorAll(".dock-pane:not(.hidden) .xterm-rows")].some((e) => e.innerText.replaceAll("\u00a0", " ").includes(t)), t);
  const menu = page.getByRole("button", { name: ko ? "콘솔" : "Console", exact: true });
  const dock = page.getByRole("region", { name: ko ? "콘솔" : "Consoles" });
  const phone = page.viewportSize().width < 640;
  const named = { serial: ko ? /시리얼 포트/ : /Serial port/, keys: ko ? "특수 키" : "Special keys" };

  await page.goto(`${base}/devices/${at.behind}`);
  await menu.click();
  await take("console-menu");
  await page.keyboard.press("Escape");

  await page.goto(`${base}/devices/${at.cn001}`);
  await menu.click();
  await page.getByRole("menuitem", { name: named.serial }).click();
  await says("login:");
  // On a window as narrow as a phone the row is there, and one of its keys opens the rest.
  const keys = dock.getByRole("button", { name: phone ? (ko ? "F키 더 보기" : "Function keys") : named.keys, exact: true });
  await keys.click();
  await take("console-serial");
  await keys.click();

  // Another beside it, or over it where the window is too narrow for two.
  await dock.getByRole("button", { name: ko ? "최소화" : "Minimize" }).click();
  await page.goto(`${base}/devices/${at.cn002}`);
  await menu.click();
  await page.getByRole("menuitem", { name: "SSH" }).click();
  await says("admin@cn002");
  await page.keyboard.type("df -h\n");
  const two = dock.getByRole("button", { name: ko ? "나란히 보기" : "Side by side" });
  if (await two.count()) await two.click();
  await take("console-two");
  // One of the two has something to say, with the keys under both and the search open in the other.
  if (await two.count()) {
    const serial = (await (await send("GET", "/consoles")).json()).items.find((c) => c.kind === "serial" && !c.recorded);
    await send("DELETE", `/consoles/${serial.id}`);
    await dock.getByRole("button", { name: ko ? "다시 열기" : "Open again" }).first().waitFor();
    await keys.click();
    await take("console-two-said");
    await page.keyboard.press("Control+Shift+F");
    await take("console-two-find");
    await page.keyboard.press("Escape");
    await keys.click();
    await dock.getByRole("button", { name: ko ? "다시 열기" : "Open again" }).first().click();
    await says("login:");
  }

  await dock.getByRole("button", { name: ko ? "최소화" : "Minimize" }).click();
  // What a machine printed while nobody looked, on its BMC tab.
  await page.goto(`${base}/devices/${at.cn010}/bmc`);
  await page.getByRole("log", { name: ko ? "시리얼 출력" : "Serial output" }).getByText("cn010").first().waitFor();
  await take("console-kept", true);
  await page.goto(`${base}/consoles`);
  await page.locator("main tbody tr").first().waitFor();
  await take("console-list");

  // One that has ended says why over what it printed.
  await dock.getByRole("tab").last().click();
  for (const c of (await (await send("GET", "/consoles")).json()).items) await send("DELETE", `/consoles/${c.id}`);
  await dock.getByRole("button", { name: ko ? "다시 열기" : "Open again" }).first().waitFor();
  await take("console-ended");
  await ctx.close();
}
