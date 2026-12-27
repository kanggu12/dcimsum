// The clusters: their page, a node's sheet, the form of each kind, and where the state of the nodes
// shows elsewhere. They are photographed on a server of their own that reads clusters, started with
// the example, whose Kubernetes and Slurm exist in its memory only. A Prometheus at an address that
// leads nowhere is there too, for how one looks that does not answer.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8747";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/clusters", "--listen", "127.0.0.1:8747", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/clusters/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const gone = await (await send("POST", "/clusters", { name: "monitoring", kind: "prometheus", enabled: true, issues: true, url: "http://203.0.113.90:9090" })).json();
  await send("POST", `/clusters/${gone.id}/read`);
  const nodes = (await (await send("GET", "/cluster-nodes?limit=1000")).json()).items;
  at.down = nodes.find((n) => n.state === "down" && n.device_id);
  at.room = (await (await send("GET", `/devices/${at.down.device_id}`)).json()).room_id;
}

export async function run({ page: other, width, theme, locale, ko, shot }) {
  const wide = width >= 1024;
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const go = async (path, ready = "main tbody tr[tabindex]") => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");

  await go("/clusters");
  await take("clusters");
  await page.locator("main tbody tr[tabindex]").first().click();
  await sheet.waitFor();
  await take("clusters-node");
  await page.keyboard.press("Escape");
  await go("/clusters?state=unmatched");
  await page.getByRole("button", { name: L("Choose device", "장비 지정") }).first().click();
  await sheet.waitFor();
  // It opens with the list of devices open, which the first Escape closes.
  await page.getByRole("listbox").or(page.getByRole("option")).first().waitFor();
  await page.keyboard.press("Escape");
  await take("clusters-pick");
  await page.keyboard.press("Escape");
  await go("/clusters");
  await page.getByRole("button", { name: L("Add cluster", "클러스터 추가") }).click();
  await sheet.waitFor();
  await take("clusters-new");
  await sheet.getByLabel(L("Kind", "종류")).click();
  await page.getByRole("option", { name: "Prometheus" }).click();
  await take("clusters-new-prometheus");
  await go("/clusters");
  await page.getByRole("button", { name: L("Edit slurm-cn", "slurm-cn 편집") }).click();
  await sheet.waitFor();
  await take("clusters-slurm");
  await go("/devices?sort=-cluster", "main tbody tr");
  await take("clusters-devices");
  await go(`/devices/${at.down.device_id}`, "#nodes");
  await take("clusters-device");
  if (wide) {
    // The plan opens with what it was painted by last, which this browser keeps.
    await page.evaluate(() => localStorage.setItem("dcimsum.paint", "cluster"));
    await go(`/plan/${at.room}`, "main canvas, main svg");
    await page.waitForTimeout(800);
    await take("clusters-plan");
  }
  await go("/?view=detail", 'main a[href="/devices?status=active"]');
  await page.mouse.move(0, 0);
  await take("clusters-overview", true);
  // With none yet.
  await page.route("**/api/v1/clusters", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await go("/clusters", "main .panel");
  await take("clusters-empty");
  await ctx.close();
}
