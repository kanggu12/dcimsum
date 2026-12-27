// The two monitorings, on the example data: all machines by their operating systems and by their BMCs, each with what is
// asked of it, and a device's own two tabs, where an issue leads to the part or to the entries of a log it is about.
import { Api, login, password, waitFor } from "./lib.mjs";

export const fresh = true;

export default async function (t) {
  const r = await fetch(t.base + "/api/v1/setup/admin", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: t.server.setupCode(), username: "admin", display_name: "", password, locale: "en" }),
  });
  if (!r.ok) throw new Error(`setup admin: ${r.status}`);
  const api = new Api(t.base, r.headers.getSetCookie()[0].split(";")[0], (await r.json()).csrf);
  await api.put("/setup/install", { name: "Test", timezone: "UTC" });
  await api.post("/setup/finish", { start: "example" });
  const named = async (name) => (await api.get(`/devices?q=${name}&limit=10`)).items.find((d) => d.name === name);
  const panel = (page, title) => page.locator("main section.panel", { has: page.getByRole("heading", { name: title }) });

  await t.step("monitoring: operating systems", async () => {
    const all = (await api.get("/monitoring/systems")).items;
    const { page } = await t.open("admin", "/");
    await page.getByRole("navigation").getByRole("link", { name: "Monitoring" }).first().click();
    await page.waitForURL(/\/monitor\/os$/);
    await page.getByText(`${all.filter((x) => x.answers).length} of ${all.length} answering`).waitFor();
    await t.check("monitoring: the menu leads to the operating systems, with how many answer", true);
    const cells = panel(page, "CPU by rack").locator("ul button");
    await t.check("monitoring: every machine that answers is a cell in its rack", (await cells.count()) === all.filter((x) => x.answers).length, `${await cells.count()} cells`);
    // Another measure picks what the racks and the ranking are about.
    await page.getByRole("radio", { name: /^Fullest disk/ }).click();
    const fullest = all.filter((x) => x.answers && x.disk != null).sort((a, b) => b.disk - a.disk)[0];
    const first = panel(page, "Ranking").locator("ol li").first();
    await panel(page, "Fullest disk by rack").waitFor();
    const top = await first.innerText();
    await t.check("monitoring: the fullest disk is first, with where it is mounted", top.includes(fullest.name) && top.includes(fullest.disk_mount), top);
    await page.getByRole("radio", { name: "Lowest" }).click();
    await t.check("monitoring: and the emptiest the other way round", await waitFor(async () => !(await first.innerText()).includes(fullest.name)));
    const cell = panel(page, "Fullest disk by rack").getByRole("button", { name: new RegExp(`^${fullest.name} `) });
    await cell.hover();
    await panel(page, "Fullest disk by rack").getByText(fullest.rack, { exact: true }).last().waitFor();
    await cell.click();
    await page.waitForURL(new RegExp(`/devices/${fullest.id}/trends`));
    await t.check("monitoring: a cell leads to the graphs of its machine", true);
    // One looks at one after the other: back on the page, what was picked is still picked.
    await page.goBack();
    await panel(page, "Fullest disk by rack").waitFor();
    await t.check("monitoring: back from it the measure and the order are as they were", (await page.getByRole("radio", { name: /^Fullest disk/ }).getAttribute("aria-checked")) === "true" && (await page.getByRole("radio", { name: "Lowest" }).getAttribute("aria-checked")) === "true", page.url());
    // One past the limit of the settings is in the colour of a warning, as in the list of devices.
    const past = await panel(page, "Fullest disk by rack").getByRole("button", { name: new RegExp(`^${fullest.name} `) }).evaluate((e) => e.style.background);
    await t.check("monitoring: a disk past its limit is not in the colour of the others", past === "var(--warn-dot)" || past === "var(--bad-dot)", `${fullest.disk}%: ${past}`);
  });

  await t.step("monitoring: BMCs", async () => {
    const all = (await api.get("/monitoring/bmcs")).items;
    const { page } = await t.open("admin", "/monitor/bmc");
    const broken = all.filter((x) => x.answers && x.psus_ok < x.psus);
    const tile = page.locator("main li", { hasText: "Power supply faults" });
    await tile.waitFor();
    const said = await tile.innerText();
    await t.check("monitoring: a supply that failed is counted and its machine named", said.includes(broken[0].name) && new RegExp(`(^|\\n)${broken.length}\\s*of`).test(said), said);
    const near = all.filter((x) => x.answers && x.power === "on" && x.margin_c != null).sort((a, b) => a.margin_c - b.margin_c)[0];
    const first = await panel(page, "Sensors nearest to their limit").locator("ol li").first().innerText();
    await t.check("monitoring: the sensor nearest to its limit is first", first.includes(near.name) && first.includes(near.sensor), first);
    // Who was left out of an update is one press away.
    const old = all.filter((x) => x.model === "EX-2200" && x.firmware === "1.17.0").map((x) => x.name);
    await panel(page, "Firmware versions").getByRole("button", { name: /^1\.17\.0/ }).first().click();
    const names = await panel(page, "Firmware versions").locator("p a").allInnerTexts();
    await t.check("monitoring: a version names the machines that run it", old.length > 0 && names.sort().join() === old.sort().join(), `${names} for ${old}`);
    // The log, of one kind only.
    await page.getByRole("link", { name: "Logs" }).click();
    await page.getByRole("radio", { name: "BMCs" }).or(page.getByRole("button", { name: "BMCs", exact: true })).first().click();
    const log = panel(page, "BMC log");
    await log.getByText("Power supply 2 failed.").waitFor();
    await log.getByRole("button", { name: "Kind" }).or(log.getByRole("combobox", { name: "Kind" })).first().click();
    await page.getByRole("option", { name: "Memory", exact: true }).click();
    await t.check("monitoring: the log can be of one kind", await waitFor(async () => (await log.getByText("Power supply 2 failed.").count()) === 0 && (await log.getByText(/Correctable memory error rate/).count()) > 0));
  });

  await t.step("monitoring: rooms and racks of one name", async () => {
    // Another site with a hall and a rack that are called as one here is.
    const rooms = (await api.get("/rooms")).items;
    const hall = rooms.find((x) => x.name === "Hall B");
    const site = await api.post("/sites", { name: "Second campus" });
    const room = await api.post("/rooms", { site_id: site.id, name: hall.name, width_mm: 9000, depth_mm: 6000, tile_mm: 600 });
    const { page } = await t.open("admin", "/monitor/os");
    const rack = await api.post("/racks", { room_id: room.id, name: "N03", row_label: "N", x_mm: 600, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    const d = await named("bastion");
    const move = async (to, unit) => api.post("/devices/move", { items: [{ id: d.id, version: (await named("bastion")).version, rack_id: to, position_u: unit, bay: 1 }] });
    await move(rack.id, 1);
    await page.reload();
    const at = panel(page, "CPU by rack");
    await at.getByRole("heading", { name: `Second campus / ${hall.name}` }).waitFor();
    const cells = at.getByRole("heading", { name: `Second campus / ${hall.name}` }).locator("xpath=..").getByRole("button");
    await t.check("monitoring: each hall has its own racks, by the name of its site", (await cells.count()) === 1 && /^bastion /.test(await cells.first().getAttribute("aria-label")) && (await at.getByRole("heading", { name: `Example campus / ${hall.name}` }).count()) === 1, String(await cells.count()));
    await move(d.rack_id, d.position_u);
  });

  await t.step("monitoring: one room", async () => {
    const rooms = (await api.get("/rooms")).items;
    const small = rooms.find((x) => x.name === "Hall B");
    const all = (await api.get(`/monitoring/systems?room=${small.id}`)).items;
    const { page } = await t.open("admin", `/monitor/os?room=${small.id}`);
    await page.getByText(`${all.filter((x) => x.answers).length} of ${all.length} answering`).waitFor();
    await page.getByRole("link", { name: "BMCs" }).click();
    await page.waitForURL(new RegExp(`/monitor/bmc\\?room=${small.id}`));
    await t.check("monitoring: a room stays picked from one tab to the other", true);
  });

  await t.step("device: an issue leads to its part", async () => {
    const issues = (await api.get("/issues?limit=500")).items;
    const dimm = issues.find((i) => i.code === "dimm");
    const { page } = await t.open("admin", `/devices/${dimm.device_id}`);
    await page.locator("main").getByRole("link", { name: new RegExp(dimm.subject) }).first().click();
    await page.waitForURL(/bmc#dimm/);
    const slot = page.getByRole("radio", { name: new RegExp(`^${dimm.subject}`) });
    await slot.waitFor();
    const words = await page.locator("main section", { has: page.getByRole("heading", { name: "Parts" }) }).innerText();
    await t.check("device: the module of the fault is picked, with what it is ordered by", (await slot.getAttribute("aria-checked")) === "true" && /Part number\s+EM5-32G/.test(words), words);
    const other = page.getByRole("radio", { name: "DIMM A2" });
    await other.click();
    await t.check("device: another module can be looked at", (await other.getAttribute("aria-checked")) === "true" && (await slot.getAttribute("aria-checked")) === "false");
    // The same sensors with every limit in numbers.
    await page.getByRole("button", { name: "Show as table" }).click();
    await page.locator("main table tbody tr", { hasText: "Inlet Temp" }).waitFor();
    await page.getByRole("button", { name: "Show as chart" }).click();
    await t.check("device: the instruments are a table when asked", await waitFor(async () => (await page.locator("main table tbody tr", { hasText: "Inlet Temp" }).count()) === 0));
  });

  await t.step("device: an issue leads to the entries of a log", async () => {
    const issues = (await api.get("/issues?limit=500")).items;
    const kernel = issues.find((i) => i.code === "kernel.hardware");
    if (!kernel) throw new Error(`no issue of a kernel's log among ${[...new Set(issues.map((i) => i.code))]}`);
    const { page } = await t.open("admin", `/devices/${kernel.device_id}/software#kernel.hardware/${kernel.subject}`);
    const log = panel(page, "Kernel log");
    await log.locator("ul li").filter({ hasText: /\d\d:\d\d/ }).first().waitFor();
    const seen = await waitFor(() => log.evaluate((el) => { const b = el.getBoundingClientRect(); return b.top >= 0 && b.top < innerHeight; }));
    const listed = await log.locator("ul li").filter({ hasText: /\d\d:\d\d/ }).count();
    const kept = (await api.get(`/device-events?device=${kernel.device_id}&source=os&q=${encodeURIComponent(kernel.subject)}&limit=100`)).items.length;
    await t.check("device: the kernel's log is in sight with the entries of that part", seen && listed === Math.min(kept, 12), `${listed} of ${kept}`);
    // Another time asked for leaves what the issue led to.
    await log.getByRole("radio", { name: "30 d" }).click();
    await t.check("device: the entries of the part stay picked in another time", await waitFor(async () => page.url().includes("time=720")) && page.url().endsWith(`#kernel.hardware/${kernel.subject}`) && (await log.getByRole("button", { name: /^Show all entries/ }).count()) === 1, page.url());
    await log.getByRole("button", { name: /^Show all entries/ }).click();
    await t.check("device: and with all of them when that is taken away", await waitFor(async () => (await log.getByRole("button", { name: /^Show all entries/ }).count()) === 0));
    // Whoever may only look is told that something happened, and not in the kernel's own words.
    await api.post("/users", { username: "vera", display_name: "", password, role: "viewer", locale: "en" });
    const viewer = await login(t.base, "vera");
    const told = (await viewer.get(`/device-events?device=${kernel.device_id}&source=os&limit=100`)).items;
    await t.check("device: a viewer gets no words of a kernel", told.length > 0 && told.every((e) => e.message === "" && e.private), JSON.stringify(told[0]));
  });
}
