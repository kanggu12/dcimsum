// The custom fields, on a server of their own started with the example, whose four fields are twenty here: the page that
// defines them with one open and one that takes values away, the form and the page of a device and of a rack with all of
// them filled in, the lists with some as columns and filters, the sheet those are picked in, and many devices at once.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8767";
const at = {};
let cookie = null;

const more = [
  ["owner", { en: "Owner" }, "choice", { choices: ["Research computing", "Machine learning", "Storage", "Facilities"], description: "The team that is called when it fails" }],
  ["vendor", { en: "Installed by" }, "text"],
  ["lease_end", { en: "Lease ends" }, "date"],
  ["rent", { en: "Rent per month" }, "number", { unit: "USD" }],
  ["leased", { en: "Leased" }, "boolean"],
  ["runbook", { en: "Runbook" }, "link"],
  ["purpose", { en: "Purpose" }, "text"],
  ["ledger", { en: "Ledger entry" }, "text"],
  ["share", { en: "Share of the cost" }, "number", { unit: "%" }],
  ["audited", { en: "Last audit" }, "date"],
  ["window", { en: "Change window" }, "choice", { choices: ["Any time", "Nights", "Weekends", "Never without asking the owner first"] }],
  ["export_control", { en: "Export control" }, "boolean"],
  ["insurance", { en: "Insurance number" }, "text"],
  ["shipping", { en: "Goods received note" }, "text"],
  ["remark", { en: "Remark of the auditor" }, "text"],
  ["retire", { en: "To be retired in" }, "number"],
];

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/fields", "--listen", "127.0.0.1:8767", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
  proc.unref();
  process.on("exit", () => proc.kill());
  for (let i = 0; ; i++) {
    const up = await fetch(base + "/api/v1/info").then((r) => r.ok, () => false);
    if (up) break;
    if (i > 100) throw new Error("the server with the example did not start");
    await new Promise((r) => setTimeout(r, 100));
  }
  let signed = {};
  const send = async (method, path, body, version) => {
    const r = await fetch(base + "/api/v1" + path, { method, headers: { "Content-Type": "application/json", ...signed, ...(version ? { "If-Match": `"${version}"` } : {}) }, body: body && JSON.stringify(body) });
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
    return r.status === 204 ? null : r;
  };
  const admin = await send("POST", "/setup/admin", { code: readFileSync("/w/fields/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" });
  const [name, value] = admin.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await admin.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  const get = async (path) => (await send("GET", path)).json();
  for (const [key, name, kind, x] of more) await send("POST", "/fields", { key, name: name.en, kind, targets: ["owner", "vendor", "audited"].includes(key) ? ["device", "rack"] : ["device"], ...x });
  const devices = (await get("/devices?limit=5000")).items;
  const gpu = devices.find((d) => d.name === "gpu01");
  const full = {
    owner: "Machine learning", vendor: "Example Systems", lease_end: "2027-06-30", rent: 1240.5, leased: true, runbook: "https://wiki.example.com/machines/gpu01", purpose: "Training of the language models of the third floor", ledger: "A-2025-00318",
    share: 62.5, audited: "2026-11-04", window: "Never without asking the owner first", export_control: true, insurance: "EXI-77-2041", shipping: "GRN-2025-0091", retire: 2030,
    remark: "The label on the rear is of the machine that stood here before.\nTo be printed again.",
  };
  await send("POST", "/devices/bulk", { items: [{ id: gpu.id, version: gpu.version }], set: { fields: full } });
  const rest = devices.filter((d) => d.kind === "server" && d.name !== "gpu01" && d.fields);
  await send("POST", "/devices/bulk", { items: rest.slice(0, 40).map((d) => ({ id: d.id, version: d.version })), set: { fields: { owner: "Research computing", rent: 310, leased: true, vendor: "Example Systems" } } });
  const rack = (await get("/racks")).items.find((r) => r.name === "A05");
  await send("POST", `/rooms/${rack.room_id}/layout`, { moves: [{ entity: "rack", id: rack.id, version: rack.version, x_mm: rack.x_mm, y_mm: rack.y_mm, rotation: rack.rotation ?? 0, fields: { owner: "Facilities", vendor: "Example Racks", audited: "2026-10-02" } }] });
  Object.assign(at, { gpu: gpu.id, rack: rack.id });
}

export async function run({ page: other, theme, locale, ko, shot }) {
  const L = (en, k) => (ko ? k : en);
  const ctx = await other.context().browser().newContext({ viewport: other.viewportSize(), locale: ko ? "ko-KR" : "en-US", colorScheme: theme, timezoneId: "Asia/Seoul" });
  await ctx.addCookies([cookie]);
  const page = await ctx.newPage();
  const me = await (await page.request.get(base + "/api/v1/auth/me")).json();
  await page.request.put(base + "/api/v1/auth/prefs", {
    headers: { "X-CSRF-Token": me.csrf, "Content-Type": "application/json", "If-Match": `"${me.user.version}"` },
    data: { display_name: me.user.display_name, locale, theme },
  });
  const take = (name, full = false) => shot(name, full, page);
  const go = async (path) => {
    await page.goto(base + path);
    await page.locator("main h1").first().waitFor();
    await page.waitForFunction(() => !document.querySelector("main .skeleton"), null, { timeout: 30000 });
    await page.mouse.move(0, 0);
    await page.waitForTimeout(300);
  };
  const sheet = page.locator("aside[role=dialog]");
  await go("/fields");
  await take("fields-list", true);
  // One that is picked from: its choices with how often each is picked, and leaving one out.
  await page.getByRole("button", { name: L("Edit Security level", "Security level 고치기") }).click();
  await sheet.getByText(/device|장비 \d/).first().waitFor();
  await page.waitForTimeout(300);
  await take("fields-edit");
  await sheet.getByRole("button", { name: L("Remove Internal", "Internal 빼기") }).click();
  await sheet.getByRole("button", { name: L("Save", "저장"), exact: true }).click();
  await page.getByRole("alertdialog").waitFor();
  await take("fields-loss");
  await go("/fields");
  await page.getByRole("button", { name: L("Add field", "항목 추가") }).first().click();
  await sheet.getByLabel(L("Name", "이름"), { exact: true }).fill(L("Business unit", "비용 부서 (KRW)"));
  await sheet.getByLabel(L("Kind", "종류"), { exact: true }).click();
  await page.getByRole("option", { name: L("Choice", "목록에서 선택"), exact: true }).click();
  await take("fields-add");
  // All twenty, in the form and on the page of one device.
  await go(`/devices/${at.gpu}`);
  await page.locator("#life").scrollIntoViewIfNeeded();
  await take("fields-device", true);
  await page.locator("main").getByRole("button", { name: L("Edit", "편집"), exact: true }).first().click();
  await sheet.getByRole("heading", { name: L("Custom fields", "사용자 정의 항목") }).scrollIntoViewIfNeeded();
  await page.waitForTimeout(300);
  await take("fields-form");
  await sheet.getByLabel("Remark of the auditor").scrollIntoViewIfNeeded();
  await take("fields-form-end");
  await go(`/racks/${at.rack}`);
  await page.getByRole("heading", { name: L("Custom fields", "사용자 정의 항목") }).scrollIntoViewIfNeeded();
  await take("fields-rack");
  // The lists: columns and filters, and the sheet they are picked in.
  await go("/devices?cols=cost_center,security,installed_on&field=cost_center~CC-1&field=security%3DInternal&sort=-field.installed_on");
  await take("fields-devices");
  await page.getByRole("button", { name: L("Columns and filters", "열과 필터"), exact: true }).first().click();
  await sheet.waitFor();
  await page.waitForTimeout(300);
  await take("fields-pick");
  await page.keyboard.press("Escape");
  await sheet.waitFor({ state: "detached" });
  const boxes = page.locator("table tbody input[type=checkbox]");
  await boxes.nth(0).check();
  await boxes.nth(1).check();
  await page.getByRole("button", { name: L("Change", "정보 변경"), exact: true }).click();
  const many = page.getByRole("alertdialog");
  await many.getByLabel(L("Custom fields", "사용자 정의 항목")).click();
  await page.getByRole("option", { name: "Owner", exact: true }).click();
  await many.getByLabel(L("Custom fields", "사용자 정의 항목")).click();
  await page.getByRole("option", { name: "Rent per month", exact: true }).click();
  await many.getByLabel("Rent per month", { exact: true }).fill("310");
  await take("fields-many");
  await go("/racks?cols=cost_center,owner,audited&field=owner!%3D");
  await take("fields-racks");
  // What a channel picks by.
  await go("/alerts");
  await page.locator("table tbody tr", { hasText: "GPU users" }).click();
  await sheet.getByRole("button", { name: L(/^Where/, /^어디/) }).first().click().catch(() => {});
  await page.waitForTimeout(300);
  await take("fields-channel");
  await ctx.close();
}
