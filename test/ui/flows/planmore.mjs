// What the plan can do beside drawing: its menu by mouse and keys, locks, many racks changed at
// once, what lies under something else, sheets out of sight, the card of a rack, its cables, and who
// else is there. Drawing is in draw.mjs, the room and its walls in planroom.mjs, the picture under
// the plan in planpic.mjs.
import { device, place, sleep, user, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const more = [];
  for (const [i, name] of ["RK2", "RK3"].entries()) {
    more.push(await api.post("/racks", { room_id: room.id, name, x_mm: 1200 + 600 * i, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", tags: i ? ["gpu"] : [] }));
  }
  const a = await api.post("/devices", device("sw-01", { rack_id: rack.id, position_u: 10 }));
  const b = await api.post("/devices", device("web-01", { rack_id: more[1].id, position_u: 40 }));
  await api.post("/cables", { kind: "fiber", status: "connected", a: { device_id: a.id, port: "1" }, b: { device_id: b.id, port: "1" } });
  await user(api, "vic", "viewer");
  const { page } = await t.open("admin", `/plan/${room.id}`);
  const drawn = (id, kind = "rack") => page.locator(`svg [data-key="${kind}:${id}"]`).first();
  const menu = page.locator("[data-plan-menu]");
  const panel = page.locator("aside");
  const at = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    return [p.x + (x * p.width) / 6000, p.y + (y * p.width) / 6000];
  };
  const save = async () => {
    await page.keyboard.press("Control+s");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
  };
  const items = async () => (await menu.getByRole("button").allInnerTexts()).map((s) => s.split("\n")[0]);
  const racks = async () => (await api.get(`/racks?room_id=${room.id}`)).items;

  await t.step("the card of a rack", async () => {
    await drawn(rack.id).waitFor();
    await sleep(700);
    await page.mouse.move(...(await at(900, 1200)), { steps: 3 });
    const card = page.locator("[data-hover-card]");
    await card.waitFor();
    const said = await card.innerText();
    await t.check("plan: a resting pointer tells of the rack", /RK1/.test(said) && /1 \/ 42 U/.test(said), said.replace(/\n/g, " | "));
    await page.mouse.move(...(await at(4500, 4500)), { steps: 3 });
    await t.check("plan: the card goes with the pointer", await waitFor(async () => (await card.count()) === 0));
  });

  await t.step("the menu while looking", async () => {
    await page.mouse.click(...(await at(900, 1200)), { button: "right" });
    await menu.waitFor();
    const list = await items();
    await t.check("plan: the right button opens what can be done with a rack", list[0] === "Open rack" && list.includes("Edit plan") && !list.includes("Delete"), list.join(", "));
    await page.keyboard.press("Escape");
    await t.check("plan: Escape closes the menu and keeps the pick", (await menu.count()) === 0 && (await panel.getByText("RK1").count()) > 0);
  });

  await t.step("the cables of a rack", async () => {
    const lines = page.locator("[data-cables] [data-to]");
    await t.check("plan: the rack picked has a line to the one it is cabled to", (await waitFor(async () => (await lines.count()) === 1)) && (await lines.first().getAttribute("data-to")) === `rack:${more[1].id}`);
    const links = panel.locator("[data-links]");
    await t.check("plan: and the panel names it", /RK3/.test(await links.innerText()), (await links.innerText()).replace(/\n/g, " | "));
    await links.getByRole("button", { name: /RK3/ }).click();
    await t.check("plan: which leads there", await waitFor(async () => new URL(page.url()).searchParams.get("rack") === String(more[1].id)), page.url());
  });

  await t.step("a double click", async () => {
    await page.keyboard.press("Escape");
    await drawn(more[0].id).dblclick();
    await t.check("plan: a double click opens the rack", await waitFor(() => page.url().endsWith(`/racks/${more[0].id}`)), page.url());
    await page.goBack();
    await drawn(rack.id).waitFor();
    await sleep(700);
  });

  await t.step("a lock by the keyboard's menu", async () => {
    await page.keyboard.press("Escape");
    await page.keyboard.press("e");
    await page.getByRole("group", { name: "Drawing tools" }).waitFor();
    await drawn(rack.id).click();
    await page.keyboard.press("Shift+F10");
    await menu.waitFor();
    for (let i = 0; i < 12 && !(await page.evaluate(() => document.activeElement?.textContent?.startsWith("Lock"))); i++) await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    await save();
    await t.check("plan: the menu by keys alone locks the rack", (await racks()).find((r) => r.id === rack.id).locked === true);
    await page.mouse.move(...(await at(900, 1200)));
    await page.mouse.down();
    await page.mouse.move(...(await at(900, 4000)), { steps: 6 });
    await page.mouse.up();
    await page.keyboard.press("Escape");
    await drawn(rack.id).click();
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Delete");
    const is = (await racks()).find((r) => r.id === rack.id);
    await t.check("plan: a locked rack is not dragged, pushed or deleted", is?.y_mm === 600 && (await page.getByText(/unsaved change/i).count()) === 0, JSON.stringify(is?.y_mm));
    await page.keyboard.press("l");
    await save();
    await t.check("plan: L unlocks it", (await racks()).find((r) => r.id === rack.id).locked === false);
  });

  await t.step("many racks at once", async () => {
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+a");
    const many = panel;
    await many.getByText("All 3 racks").waitFor();
    const height = many.getByLabel("Height");
    await height.fill("47");
    await height.press("Enter");
    const budget = many.getByLabel("Power budget");
    await budget.fill("8000");
    await budget.press("Enter");
    await save();
    let now = await racks();
    await t.check("plan: the height and budget of all the racks picked", now.every((r) => r.height_u === 47 && r.power_budget_w === 8000), JSON.stringify(now.map((r) => [r.height_u, r.power_budget_w])));
    await t.check("plan: what they do not share is left as it was", now.find((r) => r.name === "RK3").tags?.join() === "gpu" && !now.find((r) => r.name === "RK2").tags?.length);
    // A device at unit 40 holds its rack's height.
    await height.fill("20");
    await height.press("Enter");
    const said = await waitFor(() => page.getByText(/Height not changed/).first().textContent().catch(() => null));
    await save();
    now = await racks();
    await t.check("plan: a rack with devices higher up keeps its height, and is named", /RK3/.test(said ?? "") && now.find((r) => r.name === "RK3").height_u === 47 && now.find((r) => r.name === "RK2").height_u === 20, `${said} ${JSON.stringify(now.map((r) => r.height_u))}`);
  });

  // The tools stand all along the top of a plan that is no wider than this, and what is said of the plan stands under them.
  await t.step("a notice and the tools", async () => {
    const { page: p } = await t.open("admin", `/plan/${room.id}?edit=1`, { ctx: { viewport: { width: 1280, height: 800 } } });
    await p.locator(`svg [data-key="rack:${rack.id}"]`).first().waitFor();
    await p.keyboard.press("Control+a");
    await p.keyboard.press("Delete");
    const note = p.locator("[role=status] .toast", { hasText: "out first" });
    await note.waitFor();
    await note.evaluate((n) => Promise.all(n.getAnimations().map((a) => a.finished)));
    const seen = await note.evaluate((n) => {
      const at = n.getBoundingClientRect();
      const lost = [...document.querySelectorAll("header button, header a, main button")].filter((e) => {
        const r = e.getBoundingClientRect();
        return r.width > 0 && r.left < at.right && r.right > at.left && r.top < at.bottom && r.bottom > at.top;
      });
      return { at: [at.left, at.top, at.right, at.bottom].map(Math.round), lost: lost.map((e) => e.getAttribute("aria-label") || e.textContent.trim()) };
    });
    await t.check("plan: what is said of it lies on none of its buttons", !seen.lost.length, JSON.stringify(seen));
    await p.close();
  });

  await t.step("a tray over the racks, and what lies under it", async () => {
    await page.keyboard.press("Escape");
    await page.keyboard.press("y");
    await page.mouse.move(...(await at(600, 1800)));
    await page.mouse.down();
    await page.mouse.move(...(await at(4200, 1800)), { steps: 6 });
    await page.mouse.up();
    await page.keyboard.press("Escape");
    await save();
    const tray = (await api.get(`/room-objects?room_id=${room.id}`)).items.find((o) => o.kind === "tray");
    await t.check("plan: a tray is drawn along the drag", tray?.w_mm === 3600, JSON.stringify(tray && [tray.x_mm, tray.y_mm, tray.w_mm, tray.d_mm]));
    await t.check("plan: over racks it stands in nobody's way", (await page.locator("[data-overlaps]").count()) === 0);
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.getByLabel("Cable trays").click();
    await page.keyboard.press("Escape");
    await t.check("plan: trays out of sight", await waitFor(async () => (await drawn(tray.id, "room_object").count()) === 0));
    await page.reload();
    await drawn(rack.id).waitFor();
    await t.check("plan: they stay so after the page is loaded again, and the button says so", (await page.getByRole("button", { name: "1 hidden" }).count()) === 1);
    await page.getByRole("button", { name: "1 hidden" }).click();
    await page.getByLabel("Cable trays").click();
    await page.keyboard.press("Escape");
  });

  await t.step("the size of letters", async () => {
    await sleep(700);
    if (!(await page.getByRole("group", { name: "Drawing tools" }).count())) await page.keyboard.press("e");
    await page.keyboard.press("9");
    await page.mouse.click(...(await at(4500, 4500)));
    const words = panel.getByLabel("Name");
    await words.fill("Cold side");
    await words.press("Enter");
    const el = page.locator("svg text", { hasText: "Cold side" }).first();
    const size = () => el.evaluate((n) => parseFloat(getComputedStyle(n).fontSize));
    const before = await size();
    await panel.getByText("Huge", { exact: true }).click();
    await t.check("plan: a label in larger letters", await waitFor(async () => (await size()) > before * 1.3), `${before} -> ${await size()}`);
    await save();
    await t.check("plan: the size is stored", (await api.get(`/room-objects?room_id=${room.id}`)).items.some((o) => o.label === "Cold side" && o.text_size === "huge"));
  });

  await t.step("where the pointer is, and the scale", async () => {
    await page.keyboard.press("Escape");
    await page.mouse.move(...(await at(3030, 4230)), { steps: 2 });
    const spot = await page.locator("[data-spot]").textContent();
    await t.check("plan: the bar tells the place and the tile", /^3\.0\d, 4\.2\d m\s+F8$/.test(spot ?? ""), spot ?? "");
    const scale = async () => (await page.locator("[data-scale]").innerText()).trim();
    const was = await scale();
    for (let i = 0; i < 4; i++) await page.keyboard.press("+");
    await t.check("plan: the scale goes with the zoom", await waitFor(async () => (await scale()) !== was), `${was} -> ${await scale()}`);
    await page.keyboard.press("f");
  });

  await t.step("far steps", async () => {
    await sleep(400);
    await drawn(more[0].id).click();
    const top = panel.getByLabel("From the top wall");
    const from = Number(await top.inputValue());
    await page.keyboard.press("Shift+ArrowDown");
    const far = Number(await top.inputValue());
    await t.check("plan: Shift and an arrow go two tiles", far - from === 1200, `${from} -> ${far}`);
    await page.keyboard.press("Control+z");
  });

  await t.step("who else is there", async () => {
    const here = page.locator("[data-here]");
    await t.check("plan: alone on it, nobody is told of", (await here.count()) === 0);
    const other = await t.open("vic", `/plan/${room.id}`);
    const told = other.page.locator("[data-here]");
    await told.waitFor();
    await t.check("plan: who comes sees who edits it", /admin|Avery Admin/.test(await told.innerText()) && /editing/.test(await told.innerText()), await told.innerText());
    await here.waitFor();
    await page.locator("button:has([data-here])").click();
    const list = page.getByRole("dialog", { name: "People viewing this plan" });
    await t.check("plan: who edits sees who looks", /vic/.test(await list.innerText()) && /viewing/.test(await list.innerText()), (await list.innerText()).replace(/\n/g, " | "));
    await page.keyboard.press("Escape");
    await other.page.goto(t.base + "/devices");
    await t.check("plan: who leaves is gone at once", await waitFor(async () => (await here.count()) === 0));
    await other.ctx.close();
    await t.check("plan: no page errors", page.errors.length === 0, page.errors.join("; "));
  });
}
