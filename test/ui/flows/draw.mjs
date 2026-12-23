// Drawing the plan, as someone does with an empty room: rows of racks in one drag, a wall, an
// area and the rest; then what is drawn is sized, copied, lined up, named, taken back and saved.
// The server is read beside the page, so that what is checked is what was stored.
import { device, flick, place, sleep, waitFor } from "./lib.mjs";

const W = 18000;
const D = 12000;

export default async function (t) {
  const { api } = t;
  const { site, rack: far } = await place(api);
  const room = await api.post("/rooms", { site_id: site.id, name: "Empty hall", width_mm: W, depth_mm: D, tile_mm: 600 });
  const { page } = await t.open("admin", `/plan/${room.id}`);
  const racks = async () => (await api.get(`/racks?room_id=${room.id}&limit=1000`)).items;
  const objects = async () => (await api.get(`/room-objects?room_id=${room.id}&limit=1000`)).items;
  const tools = page.getByRole("group", { name: "Drawing tools" });
  const panel = page.locator("aside");
  const drawnRacks = page.locator('svg [data-key^="rack:"]');
  const picked = async () => page.locator("svg .pl-sel").evaluateAll((list) => list.map((e) => e.getAttribute("data-key")));
  const note = (o) => JSON.stringify(o);

  // at is where a point of the floor is on the screen now; drag goes from one to another by hand.
  const at = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    const s = p.width / W;
    return [p.x + x * s, p.y + y * s];
  };
  const drag = async (from, to, held = []) => {
    await page.mouse.move(...(await at(...from)));
    await page.mouse.down();
    for (const k of held) await page.keyboard.down(k);
    await page.mouse.move(...(await at((from[0] + to[0]) / 2, (from[1] + to[1]) / 2)), { steps: 4 });
    await page.mouse.move(...(await at(...to)), { steps: 4 });
    await page.mouse.up();
    for (const k of held) await page.keyboard.up(k);
    await sleep(120);
  };
  const press = async (x, y) => {
    await page.mouse.click(...(await at(x, y)));
    await sleep(120);
  };
  const save = async () => {
    await page.keyboard.press("Control+s");
    await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
  };

  await t.step("an empty room", async () => {
    await page.getByRole("button", { name: "Draw the plan" }).click();
    await tools.waitFor();
    await sleep(600);
    const on = await tools.locator('[aria-pressed="true"]').textContent();
    await t.check("draw: an empty room begins with the tool for racks", /Racks/.test(on ?? ""), on ?? "");
  });

  await t.step("two rows in one drag", async () => {
    await drag([1800, 1800], [1800 + 600 * 7, 1800 + 2700]);
    const n = await drawnRacks.count();
    await t.check("draw: one drag lays two rows, and nothing is stored yet", n === 16 && (await racks()).length === 0, `${n} drawn`);
    await save();
    const r = await racks();
    const of = (name) => r.find((x) => x.name === name);
    const a = of("A01");
    const b = of("B01");
    await t.check("draw: the rows are named and numbered", r.length === 16 && !!of("A08") && !!of("B08"), r.map((x) => x.name).join(" "));
    await t.check(
      "draw: the second row faces the first over the aisle",
      a && b && (a.rotation ?? 0) === 0 && b.rotation === 180 && b.y_mm - (a.y_mm + a.depth_mm) === 1200 && a.x_mm === b.x_mm,
      note([a, b].map((x) => x && [x.name, x.x_mm, x.y_mm, x.rotation])),
    );
    await t.check("draw: racks of a row touch and stand on the grid", of("A02").x_mm - a.x_mm === 600 && a.x_mm % 300 === 0 && a.y_mm % 300 === 0, `${a.x_mm},${a.y_mm}`);
    await t.check("draw: a saved row stays picked under its new numbers", (await picked()).length === 16 && (await picked()).every((k) => !k.includes("-")), (await picked()).join(" "));
  });

  await t.step("the next row goes on from the last name", async () => {
    const next = await panel.getByLabel("Start name").inputValue();
    await t.check("draw: the next row is offered the next letter", next === "C01", next);
  });

  await t.step("wall, area, cooling and door", async () => {
    await page.keyboard.press("2");
    await drag([0, 9000], [7200, 9100]);
    await page.keyboard.press("3");
    await drag([1850, 3050], [6550, 4150]);
    await page.keyboard.press("6");
    await press(15000, 3000);
    await press(15000, 6000);
    await page.keyboard.press("4");
    await press(9000, 11500);
    await page.keyboard.press("Escape");
    await save();
    const o = await objects();
    const one = (k) => o.filter((x) => x.kind === k);
    const wall = one("wall")[0];
    const zone = one("zone")[0];
    await t.check("draw: a wall is as long as the drag and level", wall && wall.w_mm === 7200 && wall.d_mm < 400, note(wall && [wall.x_mm, wall.y_mm, wall.w_mm, wall.d_mm]));
    await t.check("draw: an area drawn in the aisle fills it edge to edge", zone && zone.x_mm === 1800 && zone.y_mm === 3000 && zone.w_mm === 4800 && zone.d_mm === 1200, note(zone && [zone.x_mm, zone.y_mm, zone.w_mm, zone.d_mm]));
    await t.check("draw: a click puts down one of the size chosen, numbered", one("cooling").length === 2 && new Set(one("cooling").map((x) => x.label)).size === 2, one("cooling").map((x) => x.label).join(", "));
    const door = one("door")[0];
    await t.check("draw: a door put down by a wall stands in it, as deep as it is wide", door && door.w_mm === door.d_mm && door.y_mm + door.d_mm === D && (door.rotation ?? 0) === 0, note(door && [door.x_mm, door.y_mm, door.w_mm, door.d_mm]));
  });

  await t.step("let go in the same breath", async () => {
    // An area by a slow hand, and the same by a quick one; then a unit carried by both.
    const zones = async () => (await objects()).filter((x) => x.kind === "zone").map((x) => [x.x_mm, x.y_mm, x.w_mm, x.d_mm]);
    const units = async () => (await objects()).filter((x) => x.kind === "cooling").map((x) => [x.x_mm, x.y_mm]);
    const [from, to] = [[9100, 1250], [13300, 3650]];
    const drawn = [];
    for (const hand of [drag, async (a, b) => flick(page, await at(...a), await at(...b))]) {
      const had = (await zones()).length;
      await page.keyboard.press("3");
      await hand(from, to);
      await page.keyboard.press("Escape");
      await save();
      drawn.push((await zones()).slice(had));
      await page.keyboard.press("Control+z");
      await save();
    }
    await t.check("draw: an area ends where the button is let go, also of a quick hand", drawn[0].length === 1 && JSON.stringify(drawn[0]) === JSON.stringify(drawn[1]), JSON.stringify(drawn));
    const carried = [];
    for (const hand of [drag, async (a, b) => flick(page, await at(...a), await at(...b))]) {
      const was = JSON.stringify(await units());
      await hand([15000, 6000], [12600, 9000]);
      await save();
      carried.push(JSON.stringify(await units()));
      if (carried.at(-1) === was) carried.push("nothing moved");
      await page.keyboard.press("Control+z");
      await save();
    }
    await t.check("draw: and so does a thing that is carried", carried.length === 2 && carried[0] === carried[1], carried.join(" "));
  });

  await t.step("a door by the keyboard", async () => {
    await page.keyboard.press("4");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await save();
    const doors = (await objects()).filter((x) => x.kind === "door");
    const inWall = (o) => [o.y_mm + o.d_mm === D, o.x_mm === 0, o.y_mm === 0, o.x_mm + o.w_mm === W][(o.rotation ?? 0) / 90];
    const [a, b] = doors;
    const apart = b && (a.x_mm + a.w_mm <= b.x_mm || b.x_mm + b.w_mm <= a.x_mm || a.y_mm + a.d_mm <= b.y_mm || b.y_mm + b.d_mm <= a.y_mm);
    await t.check("draw: Enter puts a door in a wall, beside the one that is there", doors.length === 2 && doors.every(inWall) && apart, JSON.stringify(doors.map((o) => [o.x_mm, o.y_mm, o.w_mm, o.d_mm, o.rotation])));
    await page.keyboard.press("Control+z");
    await save();
  });

  await t.step("a door in a wall inside the room", async () => {
    await page.keyboard.press("4");
    await press(4500, 9050);
    await page.keyboard.press("Escape");
    const wall = (await objects()).find((x) => x.kind === "wall");
    await save();
    const door = (await objects()).find((x) => x.kind === "door" && x.y_mm + x.d_mm !== D);
    // One side of the door's square is in the wall, and the door lies along it.
    const there = door && [door.y_mm, door.y_mm + door.d_mm].some((y) => y >= wall.y_mm - 1 && y <= wall.y_mm + wall.d_mm + 1);
    await t.check("draw: a press on a wall inside the room puts a door in it", there && Math.abs(door.x_mm + door.w_mm / 2 - 4500) <= 300, note(door && [door.x_mm, door.y_mm, door.w_mm, door.rotation, wall.y_mm, wall.d_mm]));
    await page.keyboard.press("Control+z");
    await save();
  });

  await t.step("sizes by hand and by number", async () => {
    await press(3000, 9050);
    const end = await page.locator('[data-handle="e"]').boundingBox();
    await page.mouse.move(end.x + end.width / 2, end.y + end.height / 2);
    await page.mouse.down();
    await page.mouse.move(...(await at(10800, 9400)), { steps: 8 });
    await page.mouse.up();
    await sleep(150);
    const length = await panel.getByLabel("Length").inputValue();
    await t.check("draw: a wall is pulled longer by its end", length === "10800", length);
    // Saved from the field, before it was left.
    await panel.getByLabel("Thickness").fill("300");
    await save();
    const wall = (await objects()).find((x) => x.kind === "wall");
    await t.check("draw: a size typed in the panel is stored, and its corner stays", wall.w_mm === 10800 && wall.d_mm === 300 && wall.x_mm === 0, note([wall.x_mm, wall.y_mm, wall.w_mm, wall.d_mm]));
  });

  await t.step("a row picked, copied and numbered", async () => {
    await page.keyboard.press("Escape");
    await page.mouse.dblclick(...(await at(2100, 2400)));
    await sleep(150);
    await t.check("draw: a double click on a rack picks its row", (await picked()).length === 8, (await picked()).join(" "));
    await page.keyboard.press("Control+d");
    await sleep(150);
    await save();
    const r = await racks();
    const c = r.filter((x) => x.name.startsWith("C"));
    const apart = r.every((p) => r.every((q) => p === q || p.x_mm + 600 <= q.x_mm || q.x_mm + 600 <= p.x_mm || p.y_mm + 1200 <= q.y_mm || q.y_mm + 1200 <= p.y_mm));
    await t.check("draw: a copied row is the next row, over no other rack", c.length === 8 && apart, c.map((x) => `${x.name} ${x.x_mm},${x.y_mm}`).join("; "));
    const field = panel.getByLabel("Start name");
    await field.fill("X11");
    await field.press("Enter");
    await save();
    const names = (await racks()).map((x) => x.name);
    await t.check("draw: numbering names the row from the first name on", names.includes("X11") && names.includes("X18") && !names.includes("C01"), names.filter((n) => /^[CX]/.test(n)).join(" "));
  });

  await t.step("copied into another room", async () => {
    await page.keyboard.press("Control+c");
    const before = (await api.get(`/racks?room_id=${far.room_id}&limit=100`)).items.length;
    await page.evaluate((to) => {
      history.pushState({}, "", to);
      dispatchEvent(new PopStateEvent("popstate", { state: {} }));
    }, `/plan/${far.room_id}?edit=1`);
    await page.locator(`svg [data-key="rack:${far.id}"]`).first().waitFor();
    await sleep(700);
    await page.keyboard.press("Control+v");
    await sleep(150);
    await save();
    const there = (await api.get(`/racks?room_id=${far.room_id}&limit=100`)).items;
    await t.check("draw: what is copied in one room is put down in another", there.length === before + 8, `${before} -> ${there.length}: ${there.map((x) => x.name).join(" ")}`);
    await page.goto(`${t.base}/plan/${room.id}?edit=1`);
    await drawnRacks.first().waitFor();
    await sleep(600);
  });

  await t.step("delete, undo and what holds devices", async () => {
    const full = (await racks()).find((x) => x.name === "A01");
    await api.post("/devices", device("web-01", { rack_id: full.id, position_u: 1 }));
    await waitFor(async () => (await api.get(`/racks/${full.id}`)).devices === 1);
    await sleep(900);
    const before = await drawnRacks.count();
    await page.mouse.dblclick(...(await at(2100, 2400)));
    await sleep(150);
    await page.keyboard.press("Delete");
    await sleep(200);
    const left = await drawnRacks.count();
    await t.check("draw: a row deleted leaves the rack with a device in it, and says so", before - left === 7 && (await page.getByText(/A01 still has 1 device/).count()) > 0, `${before} -> ${left}`);
    await page.keyboard.press("Control+z");
    await sleep(150);
    await t.check("draw: undo brings them back", (await drawnRacks.count()) === before, `${await drawnRacks.count()}`);
    await page.keyboard.press("Control+Shift+z");
    await sleep(150);
    await save();
    const names = (await racks()).map((x) => x.name);
    await t.check("draw: the deletion is stored with the save", names.includes("A01") && !names.includes("A02"), names.filter((n) => n.startsWith("A")).join(" "));
  });

  await t.step("a name that is taken", async () => {
    await page.keyboard.press("Escape");
    await press(2100, 4800);
    const field = panel.getByLabel("Name", { exact: true });
    await field.fill("A01");
    await field.press("Enter");
    await sleep(150);
    const said = await panel.getByRole("alert").textContent();
    const off = await panel.getByRole("button", { name: "Save" }).isDisabled();
    await t.check("draw: two racks of one name are told apart before the save", /same name/.test(said ?? "") && off, said ?? "");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+z");
  });

  await t.step("without the mouse", async () => {
    await page.keyboard.press("Escape");
    const before = (await racks()).length;
    await page.keyboard.press("1");
    await sleep(100);
    const n = panel.getByLabel("Racks per row");
    await n.fill("3");
    await n.press("Enter");
    const aisle = Number(await panel.getByLabel("Aisle width").inputValue());
    const had = await racks();
    await panel.getByRole("button", { name: "Place 3 racks" }).click();
    await page.keyboard.press("Escape");
    await save();
    const r = await racks();
    const apart = r.every((p) => r.every((q) => p === q || p.x_mm + 600 <= q.x_mm || q.x_mm + 600 <= p.x_mm || p.y_mm + 1200 <= q.y_mm || q.y_mm + 1200 <= p.y_mm));
    await t.check("draw: a row is put down on free floor without a drag", r.length === before + 3 && apart, `${before} -> ${r.length}`);
    // Not in the aisle between two rows, which was free floor as well.
    const made = r.filter((p) => !had.some((q) => q.id === p.id));
    const clear = made.every((p) => had.every((q) => p.x_mm + 600 <= q.x_mm || q.x_mm + 600 <= p.x_mm || p.y_mm + 1200 + aisle <= q.y_mm || q.y_mm + 1200 + aisle <= p.y_mm));
    await t.check("draw: and leaves the aisles in front of the racks there free", aisle > 0 && clear, JSON.stringify(made.map((p) => [p.name, p.x_mm, p.y_mm])));
  });

  await t.step("Escape puts back what is held", async () => {
    await page.keyboard.press("Escape");
    const b = (await racks()).find((x) => x.name === "B05");
    await page.mouse.move(...(await at(b.x_mm + 300, b.y_mm + 600)));
    await page.mouse.down();
    await page.mouse.move(...(await at(b.x_mm + 4300, b.y_mm + 3600)), { steps: 6 });
    await page.keyboard.press("Escape");
    await page.mouse.move(...(await at(b.x_mm + 4600, b.y_mm + 3600)), { steps: 3 });
    await page.mouse.up();
    await sleep(120);
    await t.check("draw: Escape while moving a rack leaves it where it was", (await page.getByText(/unsaved change/i).count()) === 0);
  });

  await t.step("left behind and gone on with", async () => {
    await page.keyboard.press("5");
    await press(12300, 9900);
    await page.keyboard.press("Escape");
    await page.getByText("1 unsaved change").first().waitFor();
    // The session ends while the plan is being drawn, and the person signs in again.
    page.once("dialog", (d) => d.accept());
    await page.goto(t.base + "/devices");
    await page.goto(`${t.base}/plan/${room.id}`);
    const ask = page.getByRole("alertdialog");
    await ask.getByText(/1 unsaved change of yours/).waitFor();
    await ask.getByRole("button", { name: "Restore" }).click();
    await page.getByText("1 unsaved change").first().waitFor();
    await page.keyboard.press("Control+s");
    const stored = await waitFor(async () => (await objects()).some((x) => x.kind === "column"));
    await t.check("draw: a drawing left unsaved is offered when the room is opened again, and saved", stored);
    await page.goto(`${t.base}/plan/${room.id}?edit=1`);
    await drawnRacks.first().waitFor();
    await sleep(700);
    await t.check("draw: once saved it is not offered again", (await ask.count()) === 0);
  });

  await t.step("3D of what is drawn", async () => {
    await page.keyboard.press("1");
    await drag([9600, 7000], [11300, 7100]);
    // The row just drawn, by its letter: a picked rack or its row is named in 3D as well.
    const letter = (await page.locator('svg [data-key^="rack:-"]').last().getAttribute("aria-label")).replace(/\d+$/, "");
    await page.keyboard.press("v");
    const tags = page.locator("[data-drawing] [data-key]");
    const in3d = await waitFor(async () => (await tools.count()) === 0 && (await tags.allTextContents()).some((x) => x.startsWith(letter)));
    await page.keyboard.press("v");
    await tools.waitFor();
    await t.check("draw: 3D shows what is drawn before it is saved, and 2D comes back to it", in3d && (await page.getByText(/unsaved change/i).count()) > 0);
  });

  await t.step("leaving with something not saved", async () => {
    await page.keyboard.press("Escape");
    const before = (await objects()).length;
    await page.keyboard.press("6");
    await press(15000, 9000);
    await page.keyboard.press("Escape");
    await page.getByRole("link", { name: "Racks", exact: true }).first().click();
    const ask = page.getByRole("alertdialog");
    await ask.getByRole("button", { name: "Save and leave" }).click();
    const gone = await waitFor(() => new URL(page.url()).pathname === "/racks");
    await t.check("draw: leaving can save what was drawn on the way out", gone && (await objects()).length === before + 1, `${page.url()}, ${before} and then ${(await objects()).length}`);
    await page.goBack();
    await tools.waitFor();
  });

  await t.step("the log tells it", async () => {
    await page.keyboard.press("Escape");
    await save();
    await page.goto(`${t.base}/audit`);
    await page.getByText("Edited the plan").first().click();
    const sheet = page.getByRole("dialog");
    await sheet.getByText("Changes").waitFor();
    const text = await sheet.textContent();
    await t.check("draw: the log names each thing drawn", /added/.test(text ?? "") && (await sheet.locator("h3").count()) >= 2, (text ?? "").slice(0, 160));
  });
  await t.check("draw: no error on the page", page.errors.length === 0, page.errors.join(" | "));
}
