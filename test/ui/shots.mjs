// Screenshots of the web app, for scripts/shots.sh. It walks the first run in the browser the
// way a person would, fills in a made-up data centre through the API, and photographs the pages
// at several widths, in both themes and both languages. The names and addresses are invented
// (192.0.2.0/24 and 198.51.100.0/24 are the documentation ranges).
import { mkdirSync, readFileSync, readdirSync } from "node:fs";
import { chromium } from "playwright";

const base = "http://127.0.0.1:8740";
const filter = process.env.FILTER || "";
const password = "correct horse battery";
mkdirSync("/w/shots", { recursive: true });

async function waitUp() {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(base + "/api/v1/info")).ok) return;
    } catch {}
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("the server did not start");
}

const browser = await chromium.launch();
let shots = 0;
async function shot(page, name, full = false) {
  if (filter && !name.includes(filter)) return;
  // Let the motion that shows a change settle first.
  await page.waitForTimeout(650);
  await page.screenshot({ path: `/w/shots/${name}.png`, fullPage: full });
  shots++;
}

await waitUp();

// The first run, in English and light, at a laptop's width.
const setupCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: "light", timezoneId: "Asia/Seoul" });
const p = await setupCtx.newPage();
// Opened from the link the server prints: the code is filled in and gone from the address bar.
const code = readFileSync("/w/data/setup-code", "utf8").trim();
await p.goto(base + "/setup?code=" + code);
await p.getByLabel("Setup code").waitFor();
if ((await p.getByLabel("Setup code").inputValue()) !== code) throw new Error("the setup link did not fill in the code");
if (p.url().includes(code)) throw new Error("the setup code stayed in the address bar: " + p.url());
await shot(p, "setup-1-admin");
await p.getByLabel("Your name").fill("Avery Admin");
await p.getByLabel("Password", { exact: true }).fill(password);
await p.getByLabel("Password again").fill(password);
await p.getByRole("button", { name: "Create the admin" }).click();
await p.getByLabel("Name of this installation").waitFor();
await p.getByLabel("Name of this installation").fill("North campus");
await shot(p, "setup-2-install");
await p.getByRole("button", { name: "Next" }).click();
await p.getByRole("button", { name: "Open dcimsum" }).waitFor();
await shot(p, "setup-3-start");
await p.getByRole("button", { name: "Open dcimsum" }).click();
await p.getByRole("heading", { name: "Overview" }).waitFor();
await shot(p, "overview-empty");

// Data, through the API with the session the browser has.
const me = await (await p.request.get(base + "/api/v1/auth/me")).json();
const H = { "X-CSRF-Token": me.csrf, "Content-Type": "application/json" };
async function post(path, body) {
  const r = await p.request.post(base + "/api/v1" + path, { headers: H, data: body });
  if (!r.ok()) throw new Error(`${path}: ${r.status()} ${await r.text()}`);
  return r.json();
}
const site = await post("/sites", { name: "North campus" });
const hall = await post("/rooms", { site_id: site.id, name: "Hall A", width_mm: 12000, depth_mm: 9000, tile_mm: 600 });
await post("/rooms", { site_id: site.id, name: "Hall B", width_mm: 9000, depth_mm: 7200, tile_mm: 600 });
const roles = {};
for (const name of ["Compute", "GPU", "Storage", "Network", "Management"]) roles[name] = (await post("/roles", { name })).id;
const racks = [];
for (let i = 0; i < 8; i++) {
  racks.push(
    await post("/racks", {
      room_id: hall.id,
      name: `A${String(i + 1).padStart(2, "0")}`,
      row_label: "A",
      x_mm: 1200 + i * 600,
      y_mm: 1800,
      width_mm: 600,
      depth_mm: 1200,
      height_u: 42,
      status: i === 7 ? "planned" : "active",
    }),
  );
}
const statuses = ["active", "active", "active", "active", "active", "active", "staged", "planned", "offline", "decommissioning", "failed"];
let n = 0;
for (const [ri, rack] of racks.entries()) {
  if (rack.status === "planned") continue;
  // A switch at the top, then servers from the bottom.
  n++;
  await post("/devices", {
    name: `sw-a${ri + 1}-tor`,
    kind: "switch",
    status: "active",
    role_id: roles.Network,
    rack_id: rack.id,
    position_u: 42,
    height_u: 1,
    face: "front",
    full_depth: false,
    bay: "full",
    host_ip: `192.0.2.${200 + ri}`,
    ssh_port: 22,
    bmc_protocol: "none",
    bmc_tls: "pin",
    collect_enabled: true,
    recorded_manufacturer: "Arista",
    recorded_model: "7050SX3-48YC8",
    tags: ["tor"],
  });
  for (let u = 1; u < 38; u += ri % 2 ? 2 : 4) {
    n++;
    const gpu = ri % 2 === 0;
    await post("/devices", {
      name: gpu ? `gpu${String(n).padStart(3, "0")}` : `cn${String(n).padStart(3, "0")}`,
      kind: "server",
      status: statuses[n % statuses.length],
      role_id: gpu ? roles.GPU : roles.Compute,
      rack_id: rack.id,
      position_u: u,
      height_u: gpu ? 4 : 2,
      face: "front",
      full_depth: true,
      bay: "full",
      host_ip: `198.51.100.${n}`,
      ssh_port: 22,
      bmc_address: `192.0.2.${n}`,
      bmc_protocol: "auto",
      bmc_tls: "pin",
      collect_enabled: n % 9 !== 0,
      recorded_manufacturer: gpu ? "Supermicro" : "Dell",
      recorded_model: gpu ? "SYS-421GE-TNRT" : "PowerEdge R760",
      recorded_serial: `SN${100000 + n * 37}`,
      tags: gpu ? ["gpu", "h100"] : ["cpu"],
    });
  }
}
for (let i = 0; i < 3; i++) {
  await post("/devices", {
    name: `spare-${i + 1}`,
    kind: "server",
    status: "planned",
    height_u: 1,
    face: "front",
    full_depth: true,
    bay: "full",
    ssh_port: 22,
    bmc_protocol: "auto",
    bmc_tls: "pin",
    collect_enabled: false,
  });
}
await setupCtx.storageState({ path: "/w/state.json" });
await setupCtx.close();

// The pages, at each width, theme and language. Each area of the app has its file in pages/,
// which may add data of its own first (seed) and then photographs its pages (run).
const areas = [];
for (const f of readdirSync("/w/pages").filter((f) => f.endsWith(".mjs")).sort()) {
  if (process.env.AREAS && !process.env.AREAS.split(",").some((a) => f.startsWith(a))) continue;
  areas.push({ name: f.replace(/\.mjs$/, ""), ...(await import(`/w/pages/${f}`)) });
}
const ids = { site: site.id, hall: hall.id, racks: racks.map((r) => r.id), roles };
const seedCtx = await browser.newContext({ storageState: "/w/state.json" });
const seedPage = await seedCtx.newPage();
const seedMe = await (await seedPage.request.get(base + "/api/v1/auth/me")).json();
const api = async (method, path, body, headers = {}) => {
  const r = await seedPage.request.fetch(base + "/api/v1" + path, {
    method,
    headers: { "X-CSRF-Token": seedMe.csrf, "Content-Type": "application/json", ...headers },
    data: body,
  });
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`);
  return r.status() === 204 ? null : r.json();
};
for (const a of areas) if (a.seed) await a.seed({ api, ids });
await seedCtx.close();

const widths = (process.env.WIDTHS || "360,1280,1440").split(",").map(Number);
for (const theme of ["light", "dark"]) {
  for (const locale of ["en", "ko"]) {
    for (const width of widths) {
      const ctx = await browser.newContext({
        viewport: { width, height: width < 600 ? 780 : 900 },
        locale: locale === "ko" ? "ko-KR" : "en-US",
        colorScheme: theme,
        timezoneId: "Asia/Seoul",
        storageState: "/w/state.json",
      });
      const page = await ctx.newPage();
      // The account's own choice would win over the browser's; set it to this round's.
      const st = await (await page.request.get(base + "/api/v1/auth/me")).json();
      await page.request.put(base + "/api/v1/auth/prefs", {
        headers: { "X-CSRF-Token": st.csrf, "Content-Type": "application/json", "If-Match": `"${st.user.version}"` },
        data: { display_name: st.user.display_name, locale, theme },
      });
      const tag = `${width}-${theme}-${locale}`;
      for (const a of areas) {
        await a.run({ page, base, ids, width, theme, locale, ko: locale === "ko", shot: (name, full) => shot(page, `${name}-${tag}`, full) });
      }
      await ctx.close();
    }
  }
}

// Sign-in, as someone who is not signed in sees it.
for (const theme of ["light", "dark"]) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: "en-US", colorScheme: theme });
  const page = await ctx.newPage();
  await page.goto(base + "/");
  await page.getByRole("button", { name: "Sign in" }).waitFor();
  await page.getByLabel("User name").fill("admin");
  await page.getByLabel("Password").fill("wrong password here");
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByRole("alert").waitFor();
  await shot(page, `login-${theme}`);
  await ctx.close();
}

await browser.close();
console.log(`shots: ${shots} taken`);
