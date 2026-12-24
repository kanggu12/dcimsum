// Finding a place for new devices and reserving it: from the racks to a reservation in as few steps as
// it takes, the devices when they come, somebody else's device on the units, a reservation past its day,
// several together, a work order with its steps, devices that are in no rack yet, and what a viewer sees.
import { device, login, user, waitFor } from "./lib.mjs";

const day = (n) => new Date(Date.now() + n * 86400000).toISOString().slice(0, 10);

export default async function (t) {
  const { api } = t;
  const site = await api.post("/sites", { name: "S1" });
  const room = await api.post("/rooms", { site_id: site.id, name: "R1", width_mm: 9000, depth_mm: 6000, tile_mm: 600 });
  const rack = (name, i, more) => api.post("/racks", { room_id: room.id, name, row_label: "A", x_mm: 600 + 600 * i, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", ...more });
  // One with room and power, one with room alone, one that is nearly full.
  const roomy = await rack("A01", 0, { power_budget_w: 12000, max_weight_kg: 1000 });
  const weak = await rack("A02", 1, { power_budget_w: 3000 });
  const full = await rack("A03", 2, { power_budget_w: 12000 });
  await api.post("/devices/batch", { items: Array.from({ length: 18 }, (_, i) => device(`old${i + 1}`, { rack_id: full.id, position_u: 1 + 2 * i, height_u: 2 })) });
  await api.post("/devices", device("sw1", { kind: "switch", rack_id: roomy.id, position_u: 42 }));
  const olive = await user(api, "olive", "operator");
  await user(api, "bea", "operator");
  await user(api, "vera", "viewer");
  const reserved = async () => (await api.get("/rack-reservations")).items;
  const wide = { ctx: { viewport: { width: 1440, height: 1000 } } };
  const phone = { ctx: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } };
  const answered = (page) => page.locator("[data-answer]").waitFor();

  await t.step("find a place for eight servers and reserve it", async () => {
    const { page, ctx } = await t.open("olive", "/racks", wide);
    let presses = 0;
    const press = async (l) => (await l.click(), presses++);
    await press(page.getByRole("link", { name: "Find a place" }));
    await page.waitForURL(/\/racks\/find/);
    await page.getByLabel("How many").fill("8");
    await page.getByLabel("Height each").fill("2");
    await page.getByLabel("Power each").fill("800");
    const cells = page.locator("[data-found]");
    await t.check("find: the one rack with room and power is found", await waitFor(async () => (await page.getByRole("heading", { name: "1 rack takes them" }).count()) === 1 && (await cells.count()) === 1 && (await cells.first().getAttribute("data-found")) === "A01"), await page.locator("[data-answer]").innerText().catch(() => ""));
    const no = await page.getByRole("region", { name: "Racks that do not take them" }).innerText();
    await t.check("find: the others say why, in numbers", /A02[\s\S]*needs 6\.4 kW, 3 kW of its budget left/.test(no) && /A03[\s\S]*needs 16 U, 6 U free/.test(no), no);
    const url = new URL(page.url());
    await t.check("find: what is asked is in the address", url.search === "?count=8&u=2&w=800", url.search);
    await page.reload();
    await answered(page);
    await t.check("find: and is there after a reload", (await page.getByLabel("How many").inputValue()) === "8" && (await cells.count()) === 1);
    // The units in the accent, from the foot up.
    await t.check("find: its units are said", /U1-U16/.test(await cells.first().innerText()), await cells.first().innerText());
    await press(cells.first().getByRole("button", { name: "Reserve", exact: true }));
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Reserved for").fill("Order 1182");
    await press(sheet.getByRole("button", { name: "2 weeks" }));
    await sheet.getByLabel(/Name of the first device/).fill("web01");
    await press(sheet.getByRole("button", { name: "Reserve", exact: true }));
    await page.waitForURL(`${t.base}/racks/${roomy.id}`);
    const [r] = await reserved();
    await t.check("reserve: stored with what comes", r?.name === "Order 1182" && r.position_u === 1 && r.height_u === 16 && r.devices === 8 && r.device_u === 2 && r.device_name === "web01" && r.power_w === 6400 && r.kept_by === "olive" && r.until >= day(13) && r.until <= day(15), JSON.stringify(r));
    await t.check("reserve: four presses from the list of racks", presses === 4, String(presses));
    await t.check("rack: the units are drawn as reserved", await waitFor(async () => (await page.locator("[data-kept]").count()) > 0));
    const head = await page.locator("main").innerText();
    await t.check("rack: its head says how many units are", head.includes("16 U reserved"), head.slice(0, 300));
    await t.check("rack: what is to come counts toward its power", await waitFor(async () => (await page.locator("aside").innerText()).includes("6.4 kW reserved")) && (await page.locator("aside [data-coming]").count()) === 1, await page.locator("aside").innerText());
    await t.check("no errors on the pages", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  await t.step("somebody else's device on the units", async () => {
    const { page, ctx } = await t.open("bea", `/devices?add=1`, wide);
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Name", { exact: true }).fill("mine1");
    await sheet.getByLabel("Rack", { exact: true }).click();
    await page.getByRole("option", { name: /A01/ }).click();
    await t.check("form: the first free unit is over the reserved ones", await waitFor(async () => (await sheet.getByLabel("Position (lowest unit)").inputValue()) === "17"), await sheet.getByLabel("Position (lowest unit)").inputValue());
    await sheet.getByLabel("Position (lowest unit)").fill("3");
    await t.check("form: what is reserved there is said", await waitFor(async () => (await sheet.innerText()).includes("Reserved for Order 1182")), await sheet.innerText());
    await ctx.close();
    const bea = await login(t.base, "bea");
    const put = await bea.req("POST", "/devices", device("mine1", { rack_id: roomy.id, position_u: 3 }));
    await t.check("api: refused with whose the units are", put.status === 409 && put.data.code === "reserved" && put.data.blockers?.[0]?.name === "Order 1182" && put.data.blockers[0].by === "olive", JSON.stringify(put));
    const d = await bea.post("/devices", device("mine1", { rack_id: roomy.id, position_u: 30 }));
    // Moved onto them from the rack's page: the refusal says whose, and the way to do it all the same.
    const { page: rackPage, ctx: other } = await t.open("bea", `/racks/${roomy.id}`, wide);
    await rackPage.locator("[data-kept]").first().waitFor();
    const from = await rackPage.locator('section[aria-label="Front"] [role=button][title^="mine1"]').first().boundingBox();
    const to = await rackPage.locator('section[aria-label="Front"] [data-kept]').first().boundingBox();
    if (!from || !to) throw new Error(`nothing to drag: ${JSON.stringify({ from, to })}`);
    const unit = to.height / 16;
    await rackPage.mouse.move(from.x + 40, from.y + from.height / 2);
    await rackPage.mouse.down();
    await rackPage.mouse.move(from.x + 40, from.y + 40, { steps: 4 });
    await rackPage.mouse.move(to.x + 40, to.y + to.height - unit * 2.5, { steps: 8 });
    await rackPage.mouse.up();
    await t.check("rack: a move onto them is refused with whose they are", await waitFor(async () => /reserved for Order 1182 by olive/.test(await rackPage.locator("body").innerText())), (await rackPage.locator("body").innerText()).slice(-400));
    await rackPage.getByRole("button", { name: "Use the reserved units" }).click();
    await t.check("rack: and done with a clear choice", await waitFor(async () => (await api.get(`/devices/${d.id}`)).position_u <= 16), JSON.stringify(await api.get(`/devices/${d.id}`)));
    const [r] = await reserved();
    await t.check("rack: the reservation stays, with one unit less", r.height_u === 16 && r.open_u === 15, JSON.stringify(r));
    await other.close();
    const now = await api.get(`/devices/${d.id}`);
    await api.del(`/devices/${d.id}`, now.version);
  });

  await t.step("the devices come", async () => {
    const { page, ctx } = await t.open("olive", "/racks/reserved", wide);
    const row = page.locator("tbody tr", { hasText: "Order 1182" });
    await row.waitFor();
    await t.check("list: where, what and until when", /A01 U1-U16/.test(await row.innerText()) && /1[345] days left/.test(await row.innerText()), await row.innerText());
    await row.getByRole("button", { name: /Mount the devices/ }).click();
    const sheet = page.getByRole("dialog");
    await t.check("fill: the names and the units are filled in", await waitFor(async () => (await sheet.getByLabel("Start name").inputValue()) === "web01"), await sheet.innerText());
    await sheet.getByRole("button", { name: /Add 8/ }).click();
    await t.check("fill: the reservation is over with the last of them", await waitFor(async () => (await reserved()).length === 0));
    const here = (await api.get(`/devices?rack=${roomy.id}&limit=100`)).items.filter((d) => d.name.startsWith("web"));
    await t.check("fill: eight devices from the foot up", here.length === 8 && here.every((d) => d.height_u === 2 && d.position_u === 2 * Number(d.name.slice(3)) - 1), JSON.stringify(here.map((d) => [d.name, d.position_u])));
    await t.check("list: nothing is left in it", await waitFor(async () => (await page.getByText("Nothing is reserved").count()) === 1));
    await ctx.close();
  });

  await t.step("one past its day, and several together", async () => {
    const make = (name, position_u, until) => olive.post("/rack-reservations", { rack_id: roomy.id, name, position_u, height_u: 2, face: "front", until });
    await make("Late one", 20, day(3));
    await make("Other one", 24, day(5));
    const { page, ctx } = await t.open("olive", "/racks/reserved", wide);
    await page.locator("tbody tr", { hasText: "Late one" }).waitFor();
    await page.getByRole("checkbox", { name: "Select all" }).click();
    await page.getByRole("button", { name: "Extend" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("button", { name: "1 month" }).click();
    await dialog.getByRole("button", { name: "Extend" }).click();
    await t.check("extend: both have the new day", await waitFor(async () => (await reserved()).every((r) => r.until >= day(33))), JSON.stringify((await reserved()).map((r) => r.until)));
    await dialog.waitFor({ state: "detached" });
    // The file of what is in the list.
    await page.getByRole("button", { name: "Export" }).click();
    const [file] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Save as CSV" }).click()]);
    await t.check("export: a file of the reservations", /^reservations-.*\.csv$/.test(file.suggestedFilename()), file.suggestedFilename());
    await page.getByRole("textbox", { name: /Search name/ }).fill("other");
    await t.check("list: narrowed by its words", await waitFor(async () => (await page.locator("tbody tr").count()) === 1));
    await page.locator("tbody tr", { hasText: "Other one" }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Lowest unit").fill("30");
    await sheet.getByRole("button", { name: "Save" }).click();
    await t.check("change: moved to other units", await waitFor(async () => (await reserved()).some((r) => r.name === "Other one" && r.position_u === 30)));
    await sheet.waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Clear filters" }).first().click();
    await page.getByRole("checkbox", { name: "Select all" }).click();
    await page.getByRole("button", { name: "Release" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Release" }).click();
    await t.check("release: both are gone", await waitFor(async () => (await reserved()).length === 0));
    await t.check("no errors on the pages", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });

  await t.step("plan the work with the units held", async () => {
    const { page, ctx } = await t.open("olive", "/racks/find?count=2&u=1&w=100", wide);
    await answered(page);
    const first = page.locator("[data-found]").first();
    const where = await first.getAttribute("data-found");
    await first.getByRole("button", { name: "Plan work" }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel(/Name of the first device/).fill("app1");
    await sheet.getByRole("button", { name: "Plan 2 steps" }).click();
    await page.waitForURL(/\/work\/\d+$/);
    const order = await api.get(`/work-orders/${/(\d+)$/.exec(page.url())[1]}`);
    await t.check("work: an order with a step for each device", order.title === "Install app1 - app2" && order.steps.length === 2 && order.steps.every((s) => s.kind === "install" && s.to?.rack_name === where), JSON.stringify(order.steps.map((s) => [s.kind, s.device?.name, s.to])));
    const [r] = await reserved();
    await t.check("work: the units are reserved until then", r?.devices === 2 && r.rack_name === where && r.device_name === "app1", JSON.stringify(r));
    // The next search leaves them out, once.
    const again = (await api.get("/space?count=1&height_u=1&rack=" + order.steps[0].to.rack_id)).racks[0];
    await t.check("work: held units count once", again.units.held === 2, JSON.stringify(again.units));
    for (const s of order.steps) {
      const v = (await olive.get(`/work-orders/${order.id}`)).steps.find((x) => x.id === s.id);
      await olive.ok("POST", `/work-orders/${order.id}/steps/${s.id}/done`, {}, { "If-Match": `"${v.version}"` });
    }
    await t.check("work: done, the reservation is over", (await reserved()).length === 0, JSON.stringify(await reserved()));
    await ctx.close();
  });

  await t.step("devices that are in no rack", async () => {
    const loose = [];
    for (const n of [1, 2, 3]) loose.push(await api.post("/devices", device(`loose${n}`, { height_u: 2 })));
    const { page, ctx } = await t.open("olive", "/devices?q=loose", wide);
    await page.locator("tbody tr").nth(2).waitFor();
    await page.locator("thead input[type=checkbox]").click();
    await page.getByRole("link", { name: "Find a place" }).click();
    await answered(page);
    await t.check("devices: found by what they are", (await page.locator("form").getByRole("link", { name: "loose2" }).count()) === 1 && (await page.locator("[data-found]").count()) >= 1);
    await page.locator("[data-found]").first().getByRole("button", { name: "Mount them" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Mount 3 devices" }).click();
    await t.check("devices: mounted, together in one rack", await waitFor(async () => { const now = await Promise.all(loose.map((d) => api.get(`/devices/${d.id}`))); return now.every((d) => d.rack_id && d.rack_id === now[0].rack_id); }));
    // Or carried there later: a step that moves each of them.
    const later = await api.post("/devices", device("later1", { height_u: 1 }));
    await page.goto(`${t.base}/racks/find?device=${later.id}`);
    await answered(page);
    await page.locator("[data-found]").first().getByRole("button", { name: "Plan work" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Plan 1 step" }).click();
    await page.waitForURL(/\/work\/\d+$/);
    const order = await api.get(`/work-orders/${/(\d+)$/.exec(page.url())[1]}`);
    await t.check("devices: or planned as a move of each", order.steps.length === 1 && order.steps[0].kind === "move" && order.steps[0].device_id === later.id && order.title === "Install later1", JSON.stringify([order.title, order.steps.map((s) => [s.kind, s.device_id, s.to])]));
    for (const r of await reserved()) await api.del(`/rack-reservations/${r.id}`, r.version);
    // The units of the step are taken for the next search, and drawn as something that comes.
    const at = order.steps[0].to;
    const again = (await api.get(`/space?count=1&height_u=1&rack=${at.rack_id}`)).racks[0];
    await t.check("work: units that a step will fill are said, with whose they are", again.planned.length === 1 && again.planned[0].name === "later1" && again.places[0].position_u !== at.position_u, JSON.stringify(again.planned));
    await ctx.close();
  });

  await t.step("from the form of a device, and from the rack", async () => {
    const { page, ctx } = await t.open("olive", "/devices?add=1", wide);
    const sheet = page.getByRole("dialog");
    await sheet.getByRole("button", { name: "Find a place" }).click();
    const pick = page.getByRole("alertdialog");
    const line = pick.getByRole("listitem").first().getByRole("button");
    await line.waitFor();
    const said = await line.innerText();
    await line.click();
    await t.check("form: the rack that was chosen, and its unit", await waitFor(async () => (await sheet.innerText()).includes(/A0\d/.exec(said)[0])), said);
    await ctx.close();
    // Units swept in the rack's own drawing are typed in the sheet, or found.
    const { page: p, ctx: c } = await t.open("olive", `/racks/${weak.id}`, wide);
    await p.getByRole("button", { name: "Add device", exact: true }).first().click();
    await p.getByRole("dialog").getByRole("radio", { name: "Reserve" }).click();
    await p.getByRole("dialog").getByLabel("Reserved for").fill("Test bench");
    await p.getByRole("dialog").getByLabel("Units", { exact: true }).fill("5");
    await p.getByRole("dialog").getByRole("button", { name: "Reserve", exact: true }).click();
    await t.check("rack: units are reserved from there too", await waitFor(async () => (await reserved()).some((r) => r.name === "Test bench" && r.rack_id === weak.id && r.height_u === 5)), JSON.stringify(await reserved()));
    await t.check("no errors on the pages", p.errors.length === 0, p.errors.join(" | "));
    await c.close();
  });

  await t.step("what is wrong with a rack itself, in the list", async () => {
    const heavy = await rack("A09", 6, { max_weight_kg: 10 });
    await api.post("/devices", device("anvil", { rack_id: heavy.id, position_u: 1, weight_kg: 50 }));
    await waitFor(async () => (await api.get(`/racks/${heavy.id}`)).own_issues.length === 1);
    const { page, ctx } = await t.open("vera", "/racks", wide);
    const row = page.locator("tbody tr", { hasText: "A09" });
    await row.waitFor();
    await t.check("racks: one over its weight limit says so", /Too heavy/.test(await row.innerText()) && !/Check due/.test(await row.innerText()), await row.innerText());
    const weakRow = await page.locator("tbody tr", { hasText: "A02" }).innerText();
    await t.check("racks: the units that are reserved are counted in the head", (await page.getByText("5 U reserved").count()) >= 1, weakRow);
    await ctx.close();
  });

  await t.step("a viewer on a phone", async () => {
    const { page, ctx } = await t.open("vera", "/racks/find?count=4&u=2", phone);
    await answered(page);
    await t.check("viewer: the racks are there, and nothing to do with them", (await page.locator("[data-found]").count()) > 0 && (await page.locator("[data-found]").getByRole("button").count()) === 0);
    await t.check("phone: nothing runs past its edge", await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), String(await page.evaluate(() => document.documentElement.scrollWidth)));
    await page.goto(`${t.base}/racks/reserved`);
    await page.locator("tbody tr", { hasText: "Test bench" }).first().click();
    const sheet = page.getByRole("dialog");
    await t.check("viewer: a reservation is read, not changed", await waitFor(async () => (await sheet.innerText()).includes("A02 U")) && (await sheet.getByRole("textbox").count()) === 0, await sheet.innerText());
    await t.check("no errors on the pages", page.errors.length === 0, page.errors.join(" | "));
    await ctx.close();
  });
}
