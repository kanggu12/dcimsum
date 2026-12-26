// The rest of what is done on a rack's page: taking several moves back and doing them again, a PDU
// that stands upright, one device after another, what a form asks before it drops what was typed,
// and deleting several; and racks added from the list of racks.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const more = (name, x, extra = {}) => api.post("/racks", { room_id: room.id, name, x_mm: x, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 12, status: "active", ...extra });
  const moves = await more("RK2", 1200);
  const adds = await more("RK3", 1800, { height_u: 24 });
  const mount = (name, r, u, extra = {}) => api.post("/devices", device(name, { rack_id: r?.id, position_u: u, ...extra }));
  const get = (d) => api.get(`/devices/${d.id}`);
  const rackOf = async (r) => (await api.get(`/devices?rack=${r.id}&limit=100&sort=name`)).items;
  const faceOf = (page) => page.locator('section[aria-label="Front"]');
  const plateOf = (page, name) => faceOf(page).locator(`[role=button]:is([title="${name}"], [data-tip="${name}"])`);
  const sheet = (page) => page.getByRole("dialog");
  const dialog = (page) => page.getByRole("alertdialog");
  const openRack = async (r, who = "admin") => {
    const { page } = await t.open(who, `/racks/${r.id}`);
    page.setDefaultTimeout(8000);
    await faceOf(page).waitFor();
    await sleep(500);
    return page;
  };
  const drag = async (page, name, up) => {
    const b = await plateOf(page, name).boundingBox();
    const uh = Number(await faceOf(page).locator("[data-uh]").getAttribute("data-uh"));
    const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x, y - up * uh, { steps: 8 });
    await page.mouse.up();
  };
  const at = (d, u) => waitFor(async () => (await get(d)).position_u === u);

  const one = await mount("one", moves, 1);
  const two = await mount("two", moves, 3);

  await t.step("several back and again", async () => {
    const page = await openRack(moves);
    const [undo, redo] = ["Undo", "Redo"].map((name) => page.locator("main").getByRole("button", { name }));
    await t.check("rackmore: with nothing moved there is nothing to undo", (await undo.isDisabled()) && (await redo.isDisabled()));
    await drag(page, "one", 5);
    await at(one, 6);
    await sleep(400);
    await drag(page, "two", 5);
    await at(two, 8);
    // Changed since by someone else in another way: no reason not to put it back.
    const now = await get(one);
    await api.post("/devices/bulk", { items: [{ id: one.id, version: now.version }], set: { tags_add: ["x"] } });
    await sleep(400);
    await page.keyboard.press("Control+z");
    await t.check("rackmore: Ctrl+Z takes the last move back", (await at(two, 3)) && (await get(one)).position_u === 6);
    await waitFor(() => undo.isEnabled());
    await page.keyboard.press("Control+z");
    await t.check("rackmore: and again the one before it", (await at(one, 1)) && (await waitFor(() => undo.isDisabled())));
    await waitFor(() => redo.isEnabled());
    await page.keyboard.press("Control+Shift+z");
    await t.check("rackmore: Ctrl+Shift+Z does it again", await at(one, 6));
    await waitFor(() => redo.isEnabled());
    await redo.click();
    await t.check("rackmore: as the button does", await at(two, 8));
    // Moved elsewhere by someone else: said, and left where they put it.
    const there = await get(two);
    await api.post("/devices/move", { items: [{ id: two.id, version: there.version, rack_id: moves.id, position_u: 11 }] });
    await sleep(500);
    await page.keyboard.press("Control+z");
    await t.check("rackmore: what someone else has moved since stays there", (await waitFor(() => page.getByText("Moved or deleted by someone else since: two").isVisible())) && (await get(two)).position_u === 11);
    await page.getByLabel("Find in this rack").fill("on");
    await page.keyboard.press("Control+z");
    await sleep(400);
    await t.check("rackmore: in a field the keys are the field's", (await get(one)).position_u === 6);
  });

  await t.step("a PDU beside the units", async () => {
    const page = await openRack(adds);
    await page.getByRole("button", { name: "Add device" }).click();
    await sheet(page).getByLabel("Name", { exact: true }).fill("pdu-a");
    await sheet(page).getByLabel("Type").click();
    await page.getByRole("option", { name: "PDU" }).click();
    await sheet(page).getByRole("radio", { name: "Vertically, on the side of the rack (0U)" }).click();
    await t.check("rackmore: a PDU that stands upright is asked for no unit", (await sheet(page).getByLabel("Position (lowest unit)").count()) === 0 && (await sheet(page).getByLabel("Height").count()) === 0);
    await sheet(page).getByRole("button", { name: "Create" }).click();
    const made = await waitFor(async () => (await rackOf(adds)).find((d) => d.name === "pdu-a"));
    await t.check("rackmore: and is saved in none", made?.position_u == null && made?.height_u === 0, JSON.stringify(made && [made.position_u, made.height_u]));
  });

  await t.step("one after another", async () => {
    const page = await openRack(adds);
    // The racks answer later than the devices do: the place for the next one was found before the
    // form was made new, and was then left out of it.
    await page.route(/\/racks$/, async (r) => (await sleep(700), r.continue()));
    await page.getByRole("button", { name: "Add device" }).click();
    const name = sheet(page).getByLabel("Name", { exact: true });
    await name.fill("srv-09");
    await sheet(page).getByLabel("Height").fill("2");
    await sheet(page).getByLabel("Serial").fill("S-1");
    await sheet(page).getByRole("button", { name: "Save and add another" }).click();
    await t.check("rackmore: the form stays for the next one, under the next name", await waitFor(async () => (await name.inputValue()) === "srv-10"), await name.inputValue());
    const unit = await waitFor(async () => (await sheet(page).getByLabel("Position (lowest unit)").inputValue()) === "3");
    await t.check("rackmore: over the last one, without its serial", unit && (await sheet(page).getByLabel("Serial").inputValue()) === "", await sheet(page).getByLabel("Position (lowest unit)").inputValue());
    await sheet(page).getByRole("button", { name: "Create" }).click();
    await waitFor(async () => (await sheet(page).count()) === 0);
    const list = (await rackOf(adds)).filter((d) => d.name.startsWith("srv")).map((d) => `${d.name} U${d.position_u} ${d.height_u}`);
    await t.check("rackmore: both are there", list.join() === "srv-09 U1 2,srv-10 U3 2", list.join());
  });

  await t.step("what a form asks", async () => {
    const page = await openRack(adds);
    await page.getByRole("button", { name: "Add device" }).click();
    await sheet(page).getByRole("radio", { name: "Several devices" }).click();
    await sheet(page).getByLabel("Start name").fill("n1");
    await page.keyboard.press("Escape");
    await t.check("rackmore: several half typed are not dropped without a question", await waitFor(() => dialog(page).getByText("Leave without saving?").isVisible()));
    await dialog(page).getByRole("button").first().click();
    await t.check("rackmore: and stay as typed", (await sheet(page).getByLabel("Start name").inputValue()) === "n1");
    await sheet(page).getByRole("radio", { name: "New device" }).click();
    await t.check("rackmore: another way of adding asks the same", await waitFor(() => dialog(page).isVisible()));
    await dialog(page).getByRole("button").first().click();
    await sheet(page).getByLabel("Height").fill("2");
    await sheet(page).getByLabel("Spacing").fill("1");
    await t.check("rackmore: those that would lie over each other are said so", (await sheet(page).getByText("the devices would overlap").isVisible()) && (await sheet(page).getByRole("button", { name: /^Add 4/ }).isDisabled()));
  });

  await t.step("deleting several", async () => {
    const { items } = await api.get(`/devices?rack=${adds.id}&limit=100&sort=name`);
    const by = Object.fromEntries(items.map((d) => [d.name, d]));
    await api.post("/cables", { a: { device_id: by["srv-09"].id, port: "eth0" }, b: { device_id: by["srv-10"].id, port: "eth0" }, label: "c-1" });
    const page = await openRack(adds);
    for (const name of ["srv-09", "srv-10"]) await page.getByRole("checkbox", { name: `Select ${name}` }).check();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    const go = dialog(page).getByRole("button", { name: "Delete", exact: true });
    await t.check("rackmore: how many they are is typed first", await go.isDisabled());
    await dialog(page).getByRole("textbox").fill("2");
    await go.click();
    await t.check("rackmore: with a cable in them they are not deleted, and it is named", (await waitFor(() => dialog(page).getByText("c-1").isVisible())) && (await rackOf(adds)).length === 3);
    await dialog(page).getByRole("switch").click();
    await dialog(page).getByRole("button", { name: "Delete", exact: true }).click();
    await t.check("rackmore: with their cables they are", await waitFor(async () => (await rackOf(adds)).map((d) => d.name).join() === "pdu-a"));
  });

  await t.step("a rack that holds devices", async () => {
    const page = await openRack(moves);
    await page.getByRole("button", { name: "Edit rack" }).click();
    await sheet(page).getByRole("button", { name: "Delete", exact: true }).click();
    await t.check("rackmore: its delete says what is in it and asks for nothing", (await waitFor(() => dialog(page).getByText("one, two").isVisible())) && (await dialog(page).getByRole("textbox").count()) === 0);
  });

  await t.step("a cable past the last outlet", async () => {
    const pdu = await mount("pdu-b", adds, null, { kind: "pdu", height_u: 0, pdu_outlets: 4 });
    await api.post("/cables", { kind: "power", a: { device_id: pdu.id, port: "9" }, b: { device_id: one.id, port: "PSU1" } });
    const { page } = await t.open("admin", `/devices/${pdu.id}`);
    await t.check("rackmore: the outlet is drawn and the number said to be wrong", (await waitFor(() => page.getByText("cables go up to outlet 9").isVisible())) && (await page.getByRole("link", { name: "Outlet 9: one" }).isVisible()));
  });

  await t.step("racks from the list", async () => {
    await user(api, "vera", "viewer");
    const { page } = await t.open("admin", "/racks");
    page.setDefaultTimeout(8000);
    await page.getByRole("button", { name: "Add racks" }).click();
    const name = dialog(page).getByLabel("First rack name");
    await t.check("rackmore: racks are added from the list, under the next name", await waitFor(async () => (await name.inputValue()) === "RK4"), await name.inputValue());
    await dialog(page).getByLabel("How many").fill("2");
    await dialog(page).getByRole("button", { name: "Add 2 racks" }).click();
    const all = await waitFor(async () => {
      const l = (await api.get("/racks")).items;
      return l.length === 5 && l;
    });
    const made = (all || []).slice(-2).map((r) => `${r.name} ${r.x_mm} ${r.height_u}`).join();
    await t.check("rackmore: beside the last one, as high as it", made === "RK4 2400 24,RK5 3000 24", made);
    await page.getByRole("button", { name: "See it on the plan" }).click();
    await t.check("rackmore: and shown on the plan", await waitFor(() => page.url().includes(`/plan/${room.id}?rack=`)), page.url());
    const seen = await t.open("vera", "/racks");
    await sleep(800);
    await t.check("rackmore: a viewer is not offered it", (await seen.page.getByRole("button", { name: "Add racks" }).count()) === 0);
  });

  await t.step("from a device's own page to a rack", async () => {
    const loose = await api.post("/devices", device("loose"));
    const { page } = await t.open("admin", `/devices/${loose.id}`);
    page.setDefaultTimeout(8000);
    await page.getByRole("button", { name: "Place in a rack" }).click();
    await sheet(page).getByLabel("To", { exact: true }).click();
    await page.getByRole("option", { name: /^RK3/ }).first().click();
    await sheet(page).getByRole("button", { name: "Move", exact: true }).click();
    const there = await waitFor(async () => (await get(loose)).rack_id === adds.id);
    await t.check("rackmore: a device in no rack is put in one from its page", there && (await get(loose)).position_u > 0, JSON.stringify([(await get(loose)).rack_id, (await get(loose)).position_u]));
    await sheet(page).waitFor({ state: "detached" });
    // On the rack's page the arrows go on to the racks beside it.
    await page.getByRole("navigation").getByRole("link", { name: "RK3", exact: true }).click();
    await page.getByRole("link", { name: /^Previous rack: RK2/ }).click();
    await t.check("rackmore: the arrows lead to the rack beside it", await waitFor(() => page.url().endsWith(`/racks/${moves.id}`)), page.url());
  });

  // The sheet that moves a device says what the rack has with it, and finds the racks that take it.
  await t.step("what a rack has with a device in it", async () => {
    const heavy = await api.post("/devices", device("draws-much", { rack_id: rack.id, position_u: 40, height_u: 1, weight_kg: 40 }));
    const was = await api.get(`/racks/${adds.id}`);
    await api.put(`/racks/${adds.id}`, { room_id: was.room_id, name: was.name, x_mm: was.x_mm, y_mm: was.y_mm, width_mm: was.width_mm, depth_mm: was.depth_mm, height_u: was.height_u, status: was.status, max_weight_kg: 500 }, was.version);
    const { page } = await t.open("admin", `/devices/${heavy.id}`);
    page.setDefaultTimeout(8000);
    await page.locator("main").getByRole("button", { name: "Move", exact: true }).click();
    await sheet(page).getByRole("button", { name: "Find a rack that takes them" }).click();
    const list = dialog(page);
    const row = list.getByRole("button", { name: new RegExp("RK3") });
    await row.waitFor();
    await t.check("rackmore: the rack that it is in is no rack to go to", (await list.getByRole("button", { name: /^RK1/ }).count()) === 0, (await list.innerText()).replace(/\n+/g, " | "));
    await row.click();
    const after = sheet(page).locator("[data-after]");
    const there = await waitFor(() => after.isVisible());
    const text = there ? (await after.innerText()).replace(/\n+/g, " ") : "";
    await t.check("rackmore: the sheet says the units and the weight of the rack with it", /\d+ \/ \d+ U/.test(text) && /40.* \/ 500 kg/.test(text), text || "nothing");
    await sheet(page).getByRole("button", { name: "Move", exact: true }).click();
    await t.check("rackmore: it goes to the rack that was found", await waitFor(async () => (await get(heavy)).rack_id === adds.id), String((await get(heavy)).rack_id));
  });

  await t.step("more outside than are listed", async () => {
    await api.post("/devices/batch", { items: Array.from({ length: 205 }, (_, i) => ({ name: `spare-${String(i + 1).padStart(3, "0")}`, kind: "server" })) });
    const page = await openRack(rack);
    await page.getByRole("button", { name: "Add device" }).click();
    await sheet(page).getByRole("radio", { name: "Device not in a rack" }).click();
    await t.check("rackmore: the list says there are more than it shows", await waitFor(() => sheet(page).getByText("Showing 200 of 205").isVisible()));
  });
}
