// How long devices are looked after, as a person keeps it: the warranty and contract of a device in
// its form, the days of its model kept once from its page, the devices whose warranty ends soon with
// the months it ends in, and the spare parts of a room taken out into a device and counted again.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

// after is the day n days after a day, both written 2027-03-31.
const after = (day, n) => {
  const d = new Date(`${day}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
};

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const today = (await api.get("/warranties")).today;
  const gpu = await api.post("/devices", device("gpu01", { rack_id: rack.id, position_u: 1, height_u: 4, recorded_manufacturer: "Example Systems", recorded_model: "EX-4400G" }));
  await api.post("/devices", device("gpu02", { rack_id: rack.id, position_u: 5, height_u: 4, recorded_manufacturer: "Example Systems", recorded_model: "EX-4400G" }));
  await user(api, "vera", "viewer");
  const soon = after(today, 20);

  await t.step("the warranty of a device in its form", async () => {
    const { page } = await t.open("admin", `/devices/${gpu.id}`);
    await page.locator("main").getByRole("button", { name: "Edit", exact: true }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Bought").fill("2025-07-14");
    // As a cell of a sheet is pasted, with a space before it: the last figure was cut off.
    await sheet.getByLabel("Warranty until").fill(` ${soon} `);
    await t.check("life: a day pasted with spaces around it is that day", (await sheet.getByLabel("Warranty until").inputValue()) === soon, await sheet.getByLabel("Warranty until").inputValue());
    await sheet.getByLabel("Support contract").fill("Example Systems next business day");
    await sheet.getByLabel("Contract number").fill("ESC-25-0714");
    await sheet.getByRole("button", { name: "Save", exact: true }).click();
    const kept = await waitFor(async () => (await api.get(`/devices/${gpu.id}`)).warranty_ends === soon);
    t.check("life: the form keeps the days and the contract", kept && (await api.get(`/devices/${gpu.id}`)).support_number === "ESC-25-0714");
    const about = page.locator("#life");
    await t.check("life: the page says how many days are left", await waitFor(() => about.getByText("20 days left").isVisible()));
    await t.check("life: and the contract with its number", await waitFor(() => about.getByText("ESC-25-0714").isVisible()));
  });

  await t.step("the days of its model, kept once", async () => {
    const { page } = await t.open("admin", `/devices/${gpu.id}`);
    const about = page.locator("#life");
    // Named for the model, as the device's own Edit is on the same page.
    const way = page.getByRole("button", { name: "Model details: EX-4400G" });
    await way.click();
    const dialog = page.getByRole("dialog");
    await t.check("life: the sheet says it is for both devices of the model", await waitFor(() => dialog.getByText("Applies to all 2 devices of this model.").isVisible()), await dialog.innerText());
    // A day that is none is said at its field, and Escape does not throw typed days away unasked.
    await dialog.getByLabel("Sold until").fill("2027-02-31");
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await t.check("life: a day that is none is said at its own field", await waitFor(async () => (await dialog.locator(".error-text").allInnerTexts()).join("|") === "Write a day as 2027-03-31.") && (await dialog.locator("[aria-invalid=true]").count()) === 1, await dialog.innerText());
    await page.keyboard.press("Escape");
    const stay = page.getByRole("button", { name: "Keep editing" });
    await t.check("life: Escape asks before typed days are thrown away", await waitFor(() => stay.isVisible()));
    await stay.click();
    await dialog.getByLabel("Sold until").fill("");
    await dialog.getByLabel("Supported until").fill(after(today, -1));
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    const models = async () => (await api.get("/device-models")).items.filter((m) => m.model === "EX-4400G" && m.end_of_support === after(today, -1));
    await t.check("life: the model keeps the day", await waitFor(async () => (await models()).length === 1));
    await t.check("life: the device says its model is no longer supported", await waitFor(() => about.getByText("no longer supported").isVisible()));
    const other = (await api.get("/devices?q=gpu02")).items[0];
    await t.check("life: the other device of the model has the issue too", await waitFor(async () => (await api.get(`/devices/${other.id}`)).issues.some((i) => i.code === "life.end_of_support")));
    // Opened again, the day reads as the page writes days, whatever the browser's language.
    await way.click();
    const again = dialog.getByLabel("Supported until");
    await t.check("life: the sheet writes the day as 2027-03-31", await waitFor(async () => (await again.inputValue()) === after(today, -1)), await again.inputValue());
    await page.keyboard.press("Escape");
  });

  await t.step("the devices whose warranty ends soon", async () => {
    // As the issue's link and a saved view open it.
    const { page } = await t.open("vera", "/devices?warranty_within=90");
    const rows = page.locator("table tbody tr");
    await t.check("life: the list holds the device whose warranty ends", await waitFor(async () => (await rows.count()) === 1 && (await rows.first().innerText()).includes(soon)), (await rows.allInnerTexts()).join("|"));
    const chart = page.getByRole("list", { name: "Warranties ending by month" });
    await t.check("life: the months the warranties end in are drawn over it", await waitFor(() => chart.isVisible()));
    await t.check("life: and one of them ends within the days", await waitFor(() => page.getByText("1 within 90 days").isVisible()));
  });

  await t.step("the same list on a phone, and the filters with a cluster", async () => {
    const { page } = await t.open("vera", "/devices?warranty_within=90", { ctx: { viewport: { width: 360, height: 780 } } });
    const row = page.locator("table tbody tr").first();
    await row.waitFor();
    // The day itself: "Warranty ends 202..." stood there.
    await t.check("life: on a phone each device says the day whole", await waitFor(() => row.getByText(soon, { exact: true }).first().isVisible()), await row.innerText());
    const years = page.getByRole("list", { name: "Warranties ending by month" }).locator("span.absolute:visible");
    await years.first().waitFor();
    const box = await page.getByRole("list", { name: "Warranties ending by month" }).evaluate((ol) => {
      const all = [...ol.querySelectorAll("span.absolute")].filter((x) => x.offsetParent).map((x) => x.getBoundingClientRect());
      const months = ol.querySelector("li").getBoundingClientRect();
      return { left: Math.min(...all.map((r) => r.left)) - months.left, apart: Math.min(99, ...all.slice(1).map((r, i) => r.left - all[i].right)) };
    });
    await t.check("life: on a phone the years stand under their months, apart", box.left >= -0.5 && box.apart >= 4, JSON.stringify(box));

    // One line at 1280 px with every filter there can be: the last stood alone on a line of its own.
    const site = (await api.get("/sites")).items[0];
    const hall = await api.post("/rooms", { site_id: site.id, name: "Second hall", width_mm: 6000, depth_mm: 6000 });
    const k8s = await api.post("/clusters", { name: "k8s", kind: "kubernetes", url: "https://192.0.2.1:6443", secret: "t", enabled: false, issues: false });
    const { page: wide } = await t.open("vera", "/devices?warranty_within=90");
    const fields = wide.locator("main [aria-haspopup=listbox]:visible");
    await waitFor(async () => (await fields.count()) >= 7);
    const at = await fields.evaluateAll((all) => all.map((x) => [Math.round(x.getBoundingClientRect().top), Math.round(x.getBoundingClientRect().width)]));
    await t.check("life: at 1280 px the filters stand on one line", at.length === 7 && new Set(at.map(([y]) => y)).size === 1 && at.every(([, w]) => w < 320), JSON.stringify(at));
    // The steps after this one have the one room.
    await api.del(`/rooms/${hall.id}`, hall.version);
    await api.del(`/clusters/${k8s.id}`, k8s.version);
  });

  await t.step("the devices of one month of the chart", async () => {
    // A warranty that ends three months later: the month of gpu01's leaves it out.
    await api.post("/devices", device("gpu03", { warranty_ends: after(today, 100) }));
    const { page } = await t.open("vera", "/devices?sort=warranty");
    const chart = page.getByRole("list", { name: "Warranties ending by month" });
    const month = soon.slice(0, 7);
    const name = (form) => new Intl.DateTimeFormat("en", { year: "numeric", month: form }).format(new Date(Number(month.slice(0, 4)), Number(month.slice(5)) - 1, 1));
    // The column says the month whole; the filter, which shares a row, in short.
    const named = name("long");
    // Two months have a device, and only those two lead anywhere.
    await t.check("life: a month with devices is a link, a month of none is not", await waitFor(async () => (await chart.getByRole("link").count()) === 2), String(await chart.getByRole("link").count()));
    const column = chart.getByRole("link", { name: new RegExp(`^Warranty ends in ${named}: 1 device`) });
    await column.click();
    await t.check("life: the column leads to the list of its month", await waitFor(() => page.url().includes(`warranty_month=${month}`)), page.url());
    const rows = page.locator("table tbody tr");
    await t.check("life: the list holds only that month's device", await waitFor(async () => (await rows.count()) === 1 && (await rows.first().innerText()).includes("gpu01")), (await rows.allInnerTexts()).join("|"));
    await t.check("life: the filter names the month", await waitFor(() => page.getByText(`Warranty ends in ${name("short")}`, { exact: true }).first().isVisible()));
  });

  await t.step("spare parts, taken out and counted", async () => {
    const { page } = await t.open("admin", "/spares");
    // On a slow line the rooms come after the form was opened: it has the only one there is then too.
    const held = [];
    const asked = new Promise((said) => {
      void page.route(/\/api\/v1\/rooms$/, (r) => (held.push(r), said()));
    });
    await page.reload();
    await asked;
    await page.getByRole("button", { name: "Add spare part" }).first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Name", { exact: true }).fill("Power supply 1600 W");
    for (const r of held) await r.continue();
    await page.unroute(/\/api\/v1\/rooms$/);
    await t.check("life: a room that comes after the form was opened is in it", await waitFor(async () => (await sheet.getByLabel("Room").innerText()).includes(room.name)), await sheet.innerText());
    await sheet.getByLabel("Kept", { exact: true }).fill("3");
    await sheet.getByLabel("Minimum").fill("2");
    await sheet.getByLabel("Where").fill("Cabinet 1");
    await sheet.getByRole("button", { name: "Create" }).click();
    const part = async () => (await api.get("/spares")).items.find((p) => p.name === "Power supply 1600 W");
    await t.check("life: the part is kept in the only room", await waitFor(async () => (await part())?.room_id === room.id));
    const row = page.locator("table tbody tr", { hasText: "Power supply 1600 W" });
    await row.getByRole("button", { name: "Take out" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByLabel("How many").fill("2");
    await dialog.getByLabel("Note").fill("PSU 2 of gpu01");
    await dialog.getByRole("button", { name: "Take out" }).click();
    await t.check("life: two were taken out", await waitFor(async () => (await part())?.quantity === 1));
    await t.check("life: the part is marked as fewer than the fewest", await waitFor(async () => (await row.locator(".dot-warn").count()) === 1));
    const log = await api.get("/audit?entity=spare");
    t.check("life: the audit log has the step", log.items.some((i) => i.action === "spare.take"), JSON.stringify(log.items.map((i) => i.action)));

    // Where it went is read back at the part and at the machine: it was in the audit log alone, behind
    // the opening of the entry.
    const id = (await part()).id;
    await api.post(`/spares/${id}/take`, { count: 1, device_id: gpu.id, note: "PSU 1 too" });
    await row.click();
    const moved = sheet.locator("section", { hasText: "Taken out and put back" });
    await moved.waitFor();
    const said = (await moved.innerText()).replace(/\n+/g, " | ");
    await t.check("life: the part says who took how many, into which device and why", said.includes("Took out 1") && said.includes(gpu.name) && said.includes("PSU 1 too") && said.includes("0 left") && said.includes("Took out 2"), said);
    await moved.getByRole("link", { name: gpu.name }).click();
    await page.waitForURL(new RegExp(`/devices/${gpu.id}`));
    await page.goto(`${t.base}/devices/${gpu.id}/history`);
    const parts = page.locator("main section", { hasText: "Spare parts" }).last();
    await parts.waitFor();
    await t.check("life: the device says which parts went into it", /Power supply 1600 W/.test(await parts.innerText()) && /PSU 1 too/.test(await parts.innerText()), (await parts.innerText()).replace(/\n+/g, " | "));
    await parts.getByRole("link", { name: "Power supply 1600 W" }).click();
    await sheet.waitFor();
    await t.check("life: a link to a part opens it, and the address does not keep it", !page.url().includes("part=") && (await sheet.getByLabel("Name", { exact: true }).inputValue()) === "Power supply 1600 W", page.url());
    await page.keyboard.press("Escape");
    await sheet.waitFor({ state: "hidden" });

    // A part is whole, and what someone else took meanwhile is said as it is now.
    await api.post(`/spares/${id}/put`, { count: 3, device_id: null, note: "" });
    await waitFor(async () => (await row.innerText()).includes("3"));
    await row.getByRole("button", { name: "Take out" }).click();
    await dialog.getByLabel("How many").fill("2.7");
    await t.check("life: 2.7 parts are not taken for 2", (await dialog.locator(".error-text").allInnerTexts()).join() === "Enter a whole number from 1 to 3." && !(await dialog.getByRole("button", { name: "Take out" }).isEnabled()), await dialog.innerText());
    // The live update of the other's step is held back, as on a phone in a cellar.
    await dialog.getByLabel("How many").fill("2");
    const spares = /\/api\/v1\/spares\?/;
    await page.route(spares, (r) => r.abort());
    await api.post(`/spares/${id}/take`, { count: 2, device_id: null, note: "" });
    await sleep(700);
    await page.unroute(spares);
    // The list may come again at any moment, and the button is off then: it says the same without a press.
    await dialog.getByRole("button", { name: "Take out" }).click({ timeout: 1500 }).catch(() => {});
    await t.check("life: the refusal says how many there are now", await waitFor(async () => (await dialog.innerText()).includes("Only 1 kept.")), await dialog.innerText());
    await page.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });

    // The word typed into the filter goes when the menu asks for the whole list.
    await page.locator("main input.field").first().fill("power");
    await page.waitForURL(/q=power/);
    await page.getByRole("button", { name: "Manage", exact: true }).click();
    await page.getByRole("dialog", { name: "Manage" }).getByRole("button", { name: "Spare parts", exact: true }).click();
    await t.check("life: the menu's own link empties the filter with the list", await waitFor(async () => !page.url().includes("q=") && (await page.locator("main input.field").first().inputValue()) === ""), page.url());

    // The parts stand under their rooms: one renamed by someone else is renamed on the open page.
    const { version, ...now } = await api.get(`/rooms/${room.id}`);
    await api.put(`/rooms/${room.id}`, { site_id: now.site_id, name: "Hall One", width_mm: now.width_mm, depth_mm: now.depth_mm, tile_mm: now.tile_mm }, version);
    await t.check("life: a room renamed elsewhere is renamed over its parts", await waitFor(async () => (await page.locator("main table").innerText()).includes("Hall One")), (await page.locator("main table").innerText()).slice(0, 200));

    // From the front page to the parts that run low.
    await page.goto(`${page.url().split("/spares")[0]}/`);
    await page.getByRole("link", { name: /Spare parts below minimum/ }).click();
    await t.check("life: the front page leads to the parts that run low", await waitFor(() => page.url().includes("/spares?low=1")), page.url());
    // A list the filters leave empty is cleared from where it says so.
    await page.locator("main input.field").first().fill("no such part");
    const clear = page.getByRole("button", { name: "Clear filters" });
    await t.check("life: a list the filters leave empty offers to clear them", await waitFor(() => clear.isVisible()));
    await clear.click();
    await t.check("life: clearing them brings every part back", await waitFor(async () => (await page.locator("table tbody tr", { hasText: "Power supply 1600 W" }).count()) === 1 && !page.url().includes("low=") && !page.url().includes("q=")), page.url());
  });

  await t.step("a viewer reads the parts and changes none", async () => {
    const { page } = await t.open("vera", "/spares");
    await page.locator("table tbody tr", { hasText: "Power supply 1600 W" }).waitFor();
    t.check("life: a viewer has no button to add, take out or put back", (await page.getByRole("button", { name: /Add spare part|Take out|Put back/ }).count()) === 0);
  });

  // Whoever looks from far away sees the days of the installation: by the day of their own browser the warranty went on there.
  await t.step("the day a warranty is over, seen from another zone", async () => {
    const d = await api.post("/devices", device("far-01", { warranty_ends: "2026-06-09" }));
    const { page } = await t.open(null, "/", { ctx: { timezoneId: "Pacific/Pago_Pago" } });
    await page.clock.setFixedTime("2026-06-10T05:00:00Z");
    await page.context().request.post(t.base + "/api/v1/auth/login", { data: { username: "admin", password: t.password } });
    await page.goto(`${t.base}/devices/${d.id}`);
    const said = page.locator("#life dd").filter({ hasText: "2026-06-09" });
    await said.waitFor();
    await t.check("life: a warranty is over by the installation's day", /ended/.test(await said.innerText()), await said.innerText());
  });
}
