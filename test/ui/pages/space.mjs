// Finding a place for new devices, and the units that are reserved: the search with the racks that take
// them, spread over racks and with none that does, its sheets, the list of reservations, a rack with one
// in it, and the plan. They are photographed on a server of their own started with the example, which has
// three reservations and whose machines say what they draw.
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";

const base = "http://127.0.0.1:8788";
const at = {};
let cookie = null;

export async function seed() {
  const proc = spawn("./dcimsum", ["serve", "--data", "/w/space", "--listen", "127.0.0.1:8788", "--log-level", "warn"], { cwd: "/w", stdio: "ignore" });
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
    body: JSON.stringify({ code: readFileSync("/w/space/setup-code", "utf8").trim(), username: "admin", display_name: "Admin", password: "correct horse battery", locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const [name, value] = r.headers.getSetCookie()[0].split(";")[0].split("=");
  cookie = { name, value, url: base };
  signed = { Cookie: `${name}=${value}`, "X-CSRF-Token": (await r.json()).csrf };
  await send("PUT", "/setup/install", { name: "Example", timezone: "Asia/Seoul" });
  await send("POST", "/setup/finish", { start: "example" });
  // What the racks draw comes with the first readings.
  for (let i = 0; ; i++) {
    const a = await send("GET", "/space?count=8&height_u=2&power_w=800");
    if (a.racks.some((r) => r.power.now > 0 && r.feeds.length > 0)) break;
    if (i > 240) throw new Error("no rack of the example says what it draws");
    await new Promise((r) => setTimeout(r, 500));
  }
  const racks = (await send("GET", "/racks?limit=500")).items;
  at.hall = racks.find((x) => x.name === "B04").room_id;
  at.b04 = racks.find((x) => x.name === "B04").id;
  at.b02 = racks.find((x) => x.name === "B02").id;
  // Two that are in no rack yet.
  at.loose = [];
  for (const n of [1, 2]) at.loose.push((await send("POST", "/devices", { name: `edge-${n}`, kind: "server", status: "planned", height_u: 2, collect_enabled: false, recorded_manufacturer: "Example Systems", recorded_model: "EX-2200", weight_kg: 28.6 })).id);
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
  const answered = () => page.locator("[data-answer]").waitFor();
  const sheet = page.getByRole("dialog");
  const close = async () => {
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "detached" });
  };

  // Eight servers of 2U and 800 W into one rack, and what is done with the first one found.
  await page.goto(`${base}/racks/find?count=8&u=2&w=800&kg=28`);
  await answered();
  await page.locator("[data-found] svg, [data-found] .cabinet").first().waitFor();
  await take("space-find", true);
  await page.locator("[data-found]").first().getByRole("button", { name: L("Reserve", "예약"), exact: true }).click();
  await sheet.waitFor();
  await take("space-reserve");
  await close();
  await page.locator("[data-found]").first().getByRole("button", { name: L("Plan work", "작업 계획"), exact: true }).click();
  await sheet.getByLabel(L("Name of the first device", "첫 장비 별명")).fill("web01");
  await take("space-work");
  await page.keyboard.press("Escape");
  await page.getByRole("alertdialog").getByRole("button", { name: L("Leave", "나가기"), exact: true }).click();
  await sheet.waitFor({ state: "detached" });

  // By a model that is measured here, over several racks, and too many for one.
  await page.goto(`${base}/racks/find?count=24&model=EX-2200&into=racks&per=8`);
  await answered();
  await take("space-spread", true);
  await page.goto(`${base}/racks/find?count=40&u=2&w=800`);
  await answered();
  await take("space-none");
  await page.goto(`${base}/racks/find?device=${at.loose.join(",")}`);
  await answered();
  await take("space-devices");

  // What is reserved, one of them, and several selected.
  await page.goto(`${base}/racks/reserved`);
  await page.locator("tbody tr button").first().waitFor();
  await take("space-reserved");
  await page.locator("tbody tr", { hasText: "Render farm" }).first().click();
  await sheet.waitFor();
  await take("space-reservation");
  await close();
  // One whose day has passed, from the light on it.
  await page.locator("tbody tr", { hasText: "Backup storage" }).first().click();
  await page.locator("[data-late]").waitFor();
  await take("space-late");
  await close();
  if (width >= 640) {
    await page.getByRole("checkbox", { name: L("Select all", "모두 선택") }).click();
    await page.getByRole("button", { name: L("Extend", "기한 연장") }).click();
    await page.getByRole("alertdialog").waitFor();
    await take("space-extend");
    await page.keyboard.press("Escape");
  }

  // The rack with one in it, its place in the row, the racks and the plan.
  await page.goto(`${base}/racks/${at.b04}`);
  await page.locator("[data-kept]").first().waitFor();
  await take("space-rack");
  await page.goto(`${base}/racks/${at.b02}?row=front`);
  await page.locator("[data-kept]").first().waitFor();
  await take("space-row");
  await page.goto(`${base}/racks`);
  await page.locator("tbody tr a").first().waitFor();
  await take("space-racks");
  await page.goto(`${base}/plan/${at.hall}`);
  await page.locator(`[data-key="rack:${at.b04}"]`).waitFor();
  await take("space-plan");
  // The way in from the form of a new device.
  await page.goto(`${base}/devices?add=1`);
  await sheet.waitFor();
  await sheet.getByRole("button", { name: L("Find a place", "설치 위치 찾기") }).click();
  await page.getByRole("alertdialog").getByRole("listitem").first().waitFor();
  await take("space-pick");
  await ctx.close();
}
