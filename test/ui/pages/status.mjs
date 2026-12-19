// How the devices are doing: the faults, the readings now and over time, and what was found in
// each. These pages need machines that have been read for days, so they are photographed on a
// second server beside the first, started with the example data.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8741";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/living", "--listen", "127.0.0.1:8741", "--log-level", "warn", "--no-collect"], { cwd: "/w", stdio: "ignore" });
  // It ends with the walk, and does not keep the walk from ending.
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  const send = async (method, path, body, headers = {}) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/living/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  const { csrf } = await admin.json();
  const signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" }, signed);
  await send("POST", "/setup/finish", { start: "example" }, signed);
  const { items } = await (await fetch(base + "/api/v1/devices?limit=500", { headers: signed })).json();
  for (const d of items) at[d.name] = d.id;
  // One fault seen by someone, so that the list has both.
  const list = await (await fetch(base + `/api/v1/issues?device=${at.st03}`, { headers: signed })).json();
  await send("POST", `/issues/${list.items[0].id}/ack`, { acked: true, note: "Drive swapped, the array is being rebuilt" }, signed);
}

export async function run({ page: other, width, theme, locale, shot }) {
  const wide = width >= 1024;
  const ctx = await other.context().browser().newContext({
    viewport: other.viewportSize(),
    locale: locale === "ko" ? "ko-KR" : "en-US",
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
    if (ready) await page.locator(ready).first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);

  await go("/", "main svg[role=img]");
  await take("status-overview", true);
  await go("/issues", "main tbody tr");
  await take("status-issues", true);
  await page.locator("main tbody input[type=checkbox]").nth(1).click();
  await take("status-issues-picked");
  await go("/devices?sort=-cpu", "main tbody tr");
  await take("status-devices");
  // A GPU server with one GPU too hot: all seven tiles, and every kind of graph.
  const g = `/devices/${at.gpu05}`;
  await go(g, "main svg[data-drawing]");
  await take("status-device", true);
  await go(`${g}/trends`, "main svg[role=img]");
  await take("status-trends", true);
  if (wide) {
    // The pointer over a graph: its box, and the same time marked in the others.
    await page.locator("main svg[role=img]").nth(1).hover();
    await take("status-trends-pointer");
    await page.mouse.move(1, 1);
  }
  await go(`${g}/trends?h=720&as=table`, "main table");
  await take("status-trends-table", true);
  await go(`${g}/hardware`, "main table");
  await take("status-hardware", true);
  await go(`/devices/${at.cn012}/software`, "main table");
  await take("status-software", true);
  await go(`/devices/${at.cn026}/bmc`, "main table");
  await take("status-bmc", true);
  await go(`/devices/${at.cn007}`, "main table");
  await take("status-device-off", true);
  await ctx.close();
}
