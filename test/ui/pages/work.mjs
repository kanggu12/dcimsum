// Work orders: the list, one work order with its steps and what it does to the racks, its forms,
// the question when the records changed since a step was planned, and the steps on a phone. They
// are photographed on a server of their own started with the example, whose two work orders are
// there; a third is added with a step of every kind, one of whose devices was moved since.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8765";
const at = {};
let cookie = null;

// freeAt is the highest unit of a rack where h units are free, or 0.
function freeAt(devices, height, h) {
  const taken = new Set();
  for (const d of devices) if (d.position_u != null) for (let u = d.position_u; u < d.position_u + d.height_u; u++) taken.add(u);
  for (let u = height - h + 1; u >= 1; u--) if (![...Array(h).keys()].some((i) => taken.has(u + i))) return u;
  return 0;
}

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/work", "--listen", "127.0.0.1:8765", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
    return r.json();
  };
  const r = await fetch(base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: readFileSync("/w/work/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const [name, value] = r.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await r.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const orders = (await send("GET", "/work-orders?limit=50")).items;
  at.planned = orders.find((w) => w.state === "planned").id;
  at.done = orders.find((w) => w.state === "done").id;

  // A move, a cable out and one in, a server taken out, and a note: every kind of step but the
  // install, which the example's has.
  const named = async (n) => (await send("GET", `/devices?q=${n}&limit=50`)).items.find((d) => d.name === n);
  const racks = (await send("GET", "/racks?limit=500")).items;
  const cn = await named("cn002");
  const old = await named("cn003");
  const a08 = racks.find((x) => x.name === "A08");
  const planned = (await send("GET", `/work-orders/${at.planned}`)).steps.filter((s) => s.to).map((s) => s.to);
  const to = freeAt([...(await send("GET", `/devices?rack=${a08.id}&limit=5000`)).items, ...planned], a08.height_u, cn.height_u);
  const ports = (await send("GET", `/devices/${cn.id}/ports?free=true`)).items;
  const plugged = ports.find((p) => p.cable);
  const w = await send("POST", "/work-orders", {
    title: "Move cn002 next to the GPUs",
    kind: "move",
    state: "under_way",
    starts_at: new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 10) + "T01:00:00Z",
    ends_at: new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 10) + "T03:00:00Z",
    ticket_url: "https://tickets.example.net/browse/OPS-1051",
    notes: "The cable to the old leaf comes out first.",
  });
  at.mine = w.id;
  if (plugged) await send("POST", `/work-orders/${w.id}/steps`, { kind: "disconnect", face: "front", cable_id: plugged.cable.id, text: "" });
  await send("POST", `/work-orders/${w.id}/steps`, { kind: "move", face: "front", device_id: cn.id, rack_id: a08.id, position_u: to, text: "" });
  await send("POST", `/work-orders/${w.id}/steps`, { kind: "remove", face: "front", device_id: old.id, text: "Its rails stay in the rack." });
  await send("POST", `/work-orders/${w.id}/steps`, { kind: "note", face: "front", text: "Check that cn002 answers on its new port." });
  // Done the first one, so the list says how far it is.
  const first = (await send("GET", `/work-orders/${w.id}`)).steps[0];
  await fetch(base + `/api/v1/work-orders/${w.id}/steps/${first.id}/done`, { method: "POST", headers: { "Content-Type": "application/json", "If-Match": `"${first.version}"`, ...signed }, body: "{}" });
  // Someone moves cn002 by hand before its step is done.
  const now = await named("cn002");
  const own = racks.find((x) => x.id === now.rack_id);
  const there = (await send("GET", `/devices?rack=${now.rack_id}&limit=5000`)).items;
  await send("POST", "/devices/move", { items: [{ id: now.id, version: now.version, rack_id: now.rack_id, position_u: freeAt(there, own.height_u, now.height_u) }] });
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
  const go = async (path, ready) => {
    await page.goto(base + path);
    await page.locator("main h1, main a.btn-quiet").first().waitFor();
    await page.locator(ready).locator("visible=true").first().waitFor();
  };
  const take = (name, full) => shot(name, full, page);
  const sheet = page.getByRole("dialog");

  await go("/work?show=all", "main tbody tr");
  await take("work");
  await go(`/work/${at.mine}`, "main tbody tr");
  if (wide) await page.locator("main section", { hasText: L("What the plan changes", "계획이 바꾸는 것") }).locator(".absolute").first().waitFor();
  await take("work-order", true);
  await go(`/work/${at.done}`, "main tbody tr");
  await take("work-order-done");

  // The question when the records changed: asked, and left without doing the step.
  await go(`/work/${at.mine}`, "main tbody tr");
  await page.getByRole("button", { name: L("Mark step 2 done", "2단계 완료") }).click();
  await page.getByRole("alertdialog").waitFor();
  await take("work-changed");
  await page.getByRole("alertdialog").getByRole("button", { name: L("Cancel", "취소") }).click();

  await page.getByRole("button", { name: L("Add a step", "단계 추가") }).click();
  await sheet.waitFor();
  await take("work-step");
  await sheet.getByRole("radio", { name: L("Connect", "연결"), exact: true }).click();
  await take("work-step-connect");
  await sheet.getByRole("radio", { name: L("Install", "설치"), exact: true }).click();
  await page.getByRole("dialog").getByLabel(L("Name", "별명")).first().waitFor();
  await take("work-step-install");
  // Several at once, drawn in the rack they go to with what is there.
  await sheet.getByRole("radio", { name: L("Several at once", "여러 대"), exact: true }).click();
  await sheet.getByLabel(L("Rack", "랙"), { exact: true }).click();
  await page.getByRole("option", { name: /^N04/ }).first().click();
  await sheet.getByPlaceholder("cn001").fill("node-01");
  await sheet.locator(".cabinet").first().waitFor();
  await take("work-step-many", true);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Leave", "나가기"), exact: true }).click();

  // A move to another rack, with the cables of the device where it is.
  await go(`/work/${at.mine}`, "main tbody tr");
  await page.getByRole("button", { name: L("Add a step", "단계 추가") }).click();
  await sheet.getByLabel(L("Device", "장비"), { exact: true }).click();
  await page.keyboard.type("cn004");
  await page.getByRole("option", { name: /cn004/ }).first().click();
  await sheet.getByLabel(L("Rack", "랙"), { exact: true }).click();
  await page.getByRole("option", { name: /^A08/ }).first().click();
  await sheet.getByRole("switch").waitFor();
  await take("work-step-cables", true);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: L("Leave", "나가기"), exact: true }).click();

  // A move step changed: its rack drawn beside the fields, the device where it goes.
  await go(`/work/${at.mine}`, "main tbody tr");
  await page.getByRole("button", { name: L("More for step 2", "2단계 더 보기") }).click();
  await page.getByRole("menuitem", { name: L("Edit", "편집") }).click();
  await sheet.locator(".cabinet").first().waitFor();
  await take("work-step-move");
  await page.keyboard.press("Escape");

  // A put-in asks before it is done, naming the device and where it goes.
  await go(`/work/${at.planned}`, "main tbody tr");
  await page.getByRole("button", { name: L("Mark step 2 done", "2단계 완료") }).click();
  await page.getByRole("alertdialog").waitFor();
  await take("work-ask");
  await page.getByRole("alertdialog").getByRole("button", { name: L("Cancel", "취소") }).click();

  await go("/work", "main tbody tr");
  await page.getByRole("button", { name: L("New work order", "새 현장 작업") }).click();
  await sheet.waitFor();
  await sheet.getByRole("radio", { name: L("At a time", "시각 지정") }).click();
  await take("work-new");
  await page.keyboard.press("Escape");

  // The steps on a phone, one at a time.
  await go(`/work/${at.planned}/steps`, "main .panel");
  await take("work-through");

  // With none yet.
  await page.route("**/api/v1/work-orders?**", (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await go("/work", "main .panel");
  await take("work-empty");
  await ctx.close();
}
