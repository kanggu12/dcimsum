// The racks of a row beside each other, as a person uses them: to see the neighbors at the same
// units, to carry a device from one to the next and take that back, by the pointer, by the keys
// and by a finger that also has to scroll, and to have what is in the way and what is too heavy
// said on the way.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  // Named against the order they stand in, and one lower than the others.
  const more = (name, x, extra = {}) => api.post("/racks", { room_id: room.id, name, x_mm: x, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", ...extra });
  const low = await more("RK3", 1200, { height_u: 12, max_weight_kg: 50 });
  const last = await more("RK2", 1800);
  const far = [];
  for (let i = 0; i < 5; i++) far.push(await more(`RK${i + 4}`, 2400 + i * 600));
  const aisle = await more("RK9", 600, { y_mm: 4200 });
  const mount = (name, r, u, extra = {}) => api.post("/devices", device(name, { rack_id: r.id, position_u: u, ...extra }));
  const one = await mount("one", rack, 3, { height_u: 2, weight_kg: 30 });
  const high = await mount("high", rack, 40);
  await mount("there", low, 6, { weight_kg: 30 });
  const node = await mount("node", last, 20, { bays: 4, bay: 4 });
  await mount("needle", far[4], 5);
  const get = (d) => api.get(`/devices/${d.id}`);
  const at = async (d) => {
    const n = await get(d);
    return `${n.rack_id} U${n.position_u} ${n.bay}/${n.bays}`;
  };
  const is = (d, r, u, bay = 1, bays = 1) => waitFor(async () => (await at(d)) === `${r.id} U${u} ${bay}/${bays}`);
  await user(api, "vera", "viewer");

  const inRack = (page, r) => page.locator(`[data-rack="${r.id}"]`);
  const plate = (page, r, d) => inRack(page, r).locator(`[data-plate="${d.id}"]`);
  const openRow = async (who, r, query = "?row=front", opts) => {
    const { page } = await t.open(who, `/racks/${r.id}${query}`, opts);
    page.setDefaultTimeout(8000);
    await inRack(page, r).locator("[data-units]").waitFor();
    await sleep(400);
    return page;
  };
  // carry takes a plate by its upper left and holds it over another rack so many units higher.
  const carry = async (page, from, d, to, up, right = 40) => {
    // A tall rack's foot is under the window's.
    await plate(page, from, d).scrollIntoViewIfNeeded();
    await sleep(100);
    const b = await plate(page, from, d).boundingBox();
    const r = await inRack(page, to).boundingBox();
    const uh = Number(await inRack(page, from).locator("[data-uh]").getAttribute("data-uh"));
    const [x, y] = [b.x + 60, b.y + uh / 2];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move((x + r.x + right) / 2, y, { steps: 5 });
    await page.mouse.move(r.x + right, y - up * uh, { steps: 6 });
  };

  await t.step("the row of a rack", async () => {
    const { page } = await t.open("vera", `/racks/${rack.id}`);
    await page.getByRole("button", { name: "Whole row" }).click();
    await inRack(page, last).locator("[data-units]").waitFor();
    const names = await page.locator("[data-strip] h2").allInnerTexts();
    await t.check("row: its racks stand as on the plan, and one of another row is not among them", names.join() === "RK1,RK3,RK2,RK4,RK5,RK6,RK7,RK8" && aisle.id > 0, names.join());
    const floor = async (r) => Math.round((await inRack(page, r).locator("[data-units]").boundingBox()).y + (await inRack(page, r).locator("[data-units]").boundingBox()).height);
    const floors = [await floor(rack), await floor(low), await floor(last)];
    await t.check("row: racks of different heights stand on one floor", new Set(floors).size === 1, floors.join());
    const free = await page.locator("[data-strip]").evaluate((e) => e.scrollWidth > e.clientWidth + 100);
    await t.check("row: what does not fit scrolls in the row, not the page", free && (await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)));
    await page.getByRole("radio", { name: "Rear" }).click();
    await t.check("row: front and rear change together, and the address says which", (await waitFor(() => page.url().includes("row=rear"))) && (await waitFor(async () => (await inRack(page, rack).locator("[data-units] :is([title='one (rear)'], [data-tip='one (rear)'])").count()) === 1 && (await inRack(page, low).locator("[data-units] :is([title='there (rear)'], [data-tip='there (rear)'])").count()) === 1)), page.url());
    await page.getByRole("link", { name: /^Next rack/ }).click();
    await t.check("row: the next rack keeps the row", await waitFor(() => page.url().includes("row=rear") && !page.url().includes(`/racks/${rack.id}?`)), page.url());
    // The search is that of the page that comes, not of the one that goes. The heading's name has
    // the steps to the racks beside in it, so the page that goes has "RK2" in its heading too: what
    // was typed there went with it.
    await waitFor(async () => (await page.locator("h1").innerText()).trim() === "RK2", 8000);
    await page.getByLabel("Find in this row").fill("needle");
    const seen = () =>
      inRack(page, far[4]).evaluate((e) => {
        const [r, s] = [e.getBoundingClientRect(), e.closest("[data-strip]").getBoundingClientRect()];
        return r.left >= s.left - 1 && r.right <= s.right + 1;
      });
    await t.check("row: a search goes to the rack of what it finds", await waitFor(seen));
    await inRack(page, far[4]).getByRole("link", { name: "RK8" }).click();
    await t.check("row: a rack's name opens that rack alone", await waitFor(() => page.url().endsWith(`/racks/${far[4].id}`)), page.url());
  });

  await t.step("a viewer's drag", async () => {
    const page = await openRow("vera", rack);
    await carry(page, rack, one, last, 4);
    await page.mouse.up();
    await sleep(400);
    await t.check("row: a viewer carries nothing away", (await at(one)) === `${rack.id} U3 1/1`, await at(one));
  });

  await t.step("carried to the rack beside it", async () => {
    const page = await openRow("admin", rack);
    await carry(page, rack, one, last, 4);
    const badge = await waitFor(async () => (await inRack(page, last).locator(".mono.pointer-events-none").last().innerText().catch(() => "")) === "U7");
    await t.check("row: while it is held it stands in the other rack, its unit beside it", badge);
    await page.mouse.up();
    await t.check("row: a device is carried to a free unit of another rack", await is(one, last, 7), await at(one));
    await t.check("row: and the note says where it went", await waitFor(() => page.getByText("Moved one to RK2 U7.").isVisible()));
    await page.keyboard.press("Control+z");
    await t.check("row: and taken back", await is(one, rack, 3), await at(one));
    await waitFor(() => plate(page, rack, one).isVisible());
    await page.getByRole("button", { name: "Redo" }).click();
    await t.check("row: and done again", await is(one, last, 7), await at(one));
    await page.getByRole("button", { name: "Undo" }).first().click();
    await is(one, rack, 3);
  });

  await t.step("onto another, and too heavy", async () => {
    const page = await openRow("admin", rack);
    await carry(page, rack, one, low, 3);
    const there = inRack(page, low).locator(':is([title="there"], [data-tip="there"])');
    const plain = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bad-dot"));
    const red = await waitFor(() => there.evaluate((e) => e.className.includes("--bad-dot")));
    await t.check("row: what is in the way in the other rack is marked red", red, plain);
    await t.check("row: and the other rack's weight is as it would be, in red over its limit", await waitFor(() => inRack(page, low).getByText("60 / 50 kg").evaluate((e) => e.className.includes("text-bad")).catch(() => false)));
    await page.mouse.up();
    const alert = page.locator("main [role=alert]");
    await alert.waitFor();
    const said = await alert.innerText();
    await t.check("row: the refusal names the rack, the unit and what is there", said.includes("one does not fit in RK3 at U6: there is already there."), said);
    await alert.getByRole("button", { name: "Close" }).click();
    await t.check("row: let be, it is where it was", (await at(one)) === `${rack.id} U3 1/1` && (await alert.count()) === 0);
    await carry(page, rack, one, low, 6);
    await page.mouse.up();
    await t.check("row: over the weight limit it is moved all the same, and said", (await is(one, low, 9)) && (await waitFor(() => page.getByText("RK3 holds 60 kg, over its limit of 50 kg.").isVisible())), await at(one));
    await page.keyboard.press("Control+z");
    await is(one, rack, 3);
    // From higher up than the other rack is.
    await carry(page, rack, high, low, 0);
    await page.mouse.up();
    await t.check("row: from above a lower rack it goes to its top unit", await is(high, low, 12), await at(high));
    // Pressed as soon as the move is made, which may be before the page has heard so: it was lost
    // then, and the steps after this one found the device in the other rack.
    await page.keyboard.press("Control+z");
    await t.check("row: the keys take a move back as soon as it is made", await waitFor(async () => (await at(high)) === `${rack.id} U40 1/1`, 8000), await at(high));
  });

  await t.step("by the keys", async () => {
    const page = await openRow("admin", rack);
    await plate(page, rack, one).focus();
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    const told = page.locator("main [aria-live=polite].sr-only").first();
    await t.check("row: the arrows carry it to the racks beside, and it is said", await waitFor(async () => (await told.innerText()) === "one at U4, in RK2"), await told.innerText());
    await page.keyboard.press("Escape");
    await t.check("row: Escape lets go", await waitFor(async () => (await told.innerText()) === ""), await told.innerText());
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Enter");
    await t.check("row: Enter puts it down there", await is(one, last, 4), await at(one));
    const focus = () => page.evaluate(() => document.activeElement?.getAttribute("data-plate"));
    await t.check("row: and it has the focus where it stands now", await waitFor(async () => (await focus()) === String(one.id)), await focus());
    // The next one is held once this one is said to be there.
    await waitFor(() => page.getByText("Moved one to RK2 U4.").isVisible());
    // A quarter of the width goes through the bays first, and into the first of the next rack.
    await plate(page, last, node).focus();
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Enter");
    await t.check("row: past the last bay a node goes to the next rack's first", await is(node, far[0], 20, 1, 4), await at(node));
    await waitFor(() => page.getByText("Moved node to RK4 U20.").isVisible());
    // Twice at once: the second waits for the first to be done. It was lost while the page read
    // the racks again after the first, and the steps after this one found the device elsewhere.
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Control+z");
    const back = async () => (await at(node)) === `${last.id} U20 4/4` && (await at(one)) === `${rack.id} U3 1/1`;
    await t.check("row: two moves pressed back at once are both taken back", await waitFor(back, 8000), `${await at(node)}, ${await at(one)}`);
  });

  await t.step("several, from two racks", async () => {
    const page = await openRow("admin", rack);
    const pick = async (r, d) => {
      await plate(page, r, d).click({ modifiers: ["Control"] });
    };
    await pick(rack, one);
    await pick(rack, high);
    await carry(page, rack, one, far[0], 2);
    await page.mouse.up();
    await t.check("row: what is picked in a rack goes along, as it stands to each other", (await is(one, far[0], 5)) && (await is(high, far[0], 42)), `${await at(one)}, ${await at(high)}`);
    await page.getByRole("button", { name: "Undo" }).last().click();
    await t.check("row: and comes back together", (await is(one, rack, 3)) && (await is(high, rack, 40)), `${await at(one)}, ${await at(high)}`);
    await waitFor(() => plate(page, rack, one).isVisible());
    await pick(last, node);
    const bar = page.getByRole("button", { name: "Move", exact: true });
    if ((await page.getByText("3 selected").count()) === 0) await pick(rack, one), await pick(rack, high);
    await bar.click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("To", { exact: true }).click();
    await page.getByRole("option", { name: /RK5/ }).click();
    await sheet.getByRole("button", { name: "Move", exact: true }).click();
    await t.check("row: devices picked in two racks are sent to a third", (await waitFor(async () => (await get(node)).rack_id === far[1].id)) && (await get(one)).rack_id === far[1].id, `${await at(node)}, ${await at(one)}`);
    // The keys are the sheet's until it is gone.
    await waitFor(async () => (await sheet.count()) === 0);
    await page.keyboard.press("Control+z");
    await t.check("row: and go back each to its own", (await is(node, last, 20, 4, 4)) && (await is(one, rack, 3)), `${await at(node)}, ${await at(one)}`);
  });

  await t.step("a device added in the rack beside", async () => {
    const page = await openRow("admin", rack);
    await inRack(page, last).getByRole("button", { name: "Add a device at U30" }).click();
    const sheet = page.getByRole("dialog");
    await sheet.getByLabel("Name", { exact: true }).fill("new");
    await sheet.getByRole("button", { name: "Create" }).click();
    const made = await waitFor(async () => (await api.get(`/devices?rack=${last.id}&limit=100`)).items.find((d) => d.name === "new"));
    await t.check("row: a press on a free unit adds to that rack", made?.position_u === 30, JSON.stringify(made?.position_u));
  });

  await t.step("by a finger", async () => {
    const page = await openRow("admin", rack, "?row=front", { ctx: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } });
    const strip = page.locator("[data-strip]");
    const cdp = await page.context().newCDPSession(page);
    const finger = (type, x, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y }] });
    await plate(page, rack, one).scrollIntoViewIfNeeded();
    await sleep(200);
    const b = await plate(page, rack, one).boundingBox();
    const [x, y] = [b.x + 150, b.y + 12];
    // Straight on it scrolls the row.
    await finger("touchStart", x, y);
    for (let i = 1; i <= 6; i++) await finger("touchMove", x - i * 20, y);
    await finger("touchEnd");
    await sleep(500);
    const scrolled = await strip.evaluate((e) => e.scrollLeft);
    await t.check("row: a finger that moves at once scrolls the row", scrolled > 40 && (await at(one)) === `${rack.id} U3 1/1`, `${scrolled} ${await at(one)}`);
    await strip.evaluate((e) => (e.scrollLeft = 0));
    await sleep(200);
    // Held a moment it picks the device up; at the edge the row comes along.
    const c = await plate(page, rack, one).boundingBox();
    await finger("touchStart", c.x + 100, c.y + 12);
    await waitFor(() => plate(page, rack, one).evaluate((e) => e.className.includes("cursor-grabbing")));
    for (let i = 1; i <= 8; i++) await finger("touchMove", c.x + 100 + ((360 - c.x - 100) * i) / 8, c.y + 12 - (i * 22 * 10) / 8);
    const over = () => inRack(page, last).locator(".mono.pointer-events-none").count();
    const came = await waitFor(over, 6000);
    await finger("touchEnd");
    const went = await waitFor(async () => (await get(one)).rack_id !== rack.id);
    await t.check("row: held at the edge the row goes on under it, and it is put down in a rack that was out of sight", came > 0 && went, await at(one));
  });
}
