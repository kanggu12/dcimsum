// Slips of the hand while drawing the plan: a number typed and not entered, a key pressed in the
// middle of a drag, a third finger, a touch taken back, drawing on while the save is under way.
// None of them may change what it was not meant for, or lose what was drawn.
import { place, sleep, waitFor } from "./lib.mjs";

const W = 18000;

export default async function (t) {
  const { api } = t;
  const { site } = await place(api);
  let n = 0;

  // hall is a fresh room with these racks, open for editing.
  const hall = async (names, size = [W, 12000]) => {
    const room = await api.post("/rooms", { site_id: site.id, name: `Slips ${++n}`, width_mm: size[0], depth_mm: size[1], tile_mm: 600 });
    const made = [];
    for (const [i, name] of names.entries()) made.push(await api.post("/racks", { room_id: room.id, name, x_mm: 3000 + i * 1800, y_mm: 1800, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" }));
    const { page, ctx } = await t.open("admin", `/plan/${room.id}?edit=1`);
    await page.locator("[data-paper]").waitFor();
    await sleep(700);
    const at = async (x, y) => {
      const p = await page.locator("[data-paper]").boundingBox();
      const s = p.width / size[0];
      return [p.x + x * s, p.y + y * s];
    };
    return {
      room,
      made,
      page,
      ctx,
      at,
      panel: page.locator("aside"),
      press: async (x, y) => {
        await page.mouse.click(...(await at(x, y)));
        await sleep(120);
      },
      // hold presses on a point and moves, with the button still down.
      hold: async (from, to) => {
        await page.mouse.move(...(await at(...from)));
        await page.mouse.down();
        await page.mouse.move(...(await at(...to)), { steps: 6 });
      },
      racks: async () => (await api.get(`/racks?room_id=${room.id}&limit=1000`)).items,
      objects: async () => (await api.get(`/room-objects?room_id=${room.id}&limit=1000`)).items,
      unsaved: async () => (await page.getByText(/unsaved change/i).allTextContents()).join(" "),
      // where is a rack's place on the screen, to tell whether the drawing shows it moved.
      where: async (key) => {
        const b = await page.locator(`svg [data-key="${key}"]`).first().boundingBox();
        return b && [Math.round(b.x), Math.round(b.y)].join();
      },
      save: async () => {
        await page.keyboard.press("Control+s");
        await waitFor(async () => (await page.getByText(/unsaved change/i).count()) === 0);
      },
    };
  };
  // rack places for racks made by hall: the middle of the i-th.
  const mid = (i) => [3300 + i * 1800, 2400];
  const note = (x) => JSON.stringify(x);

  await t.step("typed for one rack", async () => {
    const h = await hall(["A01", "A02"]);
    await h.press(...mid(0));
    await h.panel.getByLabel("Width").fill("800");
    await h.press(...mid(1));
    await h.panel.getByLabel("Name").fill("ZZ9");
    await h.press(...mid(0));
    await h.save();
    const r = (await h.racks()).map((x) => [x.name, x.width_mm]);
    await t.check("slips: what is typed for one rack stays with it when another is pressed", note(r) === note([["A01", 800], ["ZZ9", 600]]), note(r));
  });

  await t.step("drawing while saving", async () => {
    const h = await hall(["A01"]);
    await h.page.route("**/layout", async (r) => {
      await sleep(1500);
      await r.continue();
    });
    await h.press(...mid(0));
    await h.page.keyboard.press("ArrowDown");
    await h.page.keyboard.press("Control+s");
    await sleep(200);
    // A rack is drawn, and the first one pushed on, before the answer comes.
    await h.page.keyboard.press("1");
    await h.press(9000, 6000);
    await h.page.keyboard.press("Escape");
    await h.page.keyboard.press("ArrowDown");
    const drawn = await h.page.locator('svg [data-key^="rack:"]').count();
    await waitFor(async () => (await h.unsaved()) === "", 4000);
    await h.press(3300, 2700);
    const after = await h.page.locator('svg [data-key^="rack:"]').count();
    const r = await h.racks();
    await t.check("slips: nothing is drawn while the save is under way that the answer would take away", drawn === 1 && after === 1 && r[0].y_mm === 2100, note([drawn, after, r.map((x) => x.y_mm)]));
    await h.page.keyboard.press("ArrowDown");
    await t.check("slips: and drawing goes on once it is saved", /1 unsaved change/.test(await h.unsaved()), await h.unsaved());
  });

  await t.step("keys in the middle of a drag", async () => {
    const h = await hall(["A01"]);
    const key = `rack:${h.made[0].id}`;
    // Picked from the start, as a picked rack is drawn with a frame round it.
    await h.press(...mid(0));
    for (const k of ["1", "v", "Control+a", "e", "Delete"]) {
      const was = await h.where(key);
      await h.hold(mid(0), [9000, 7200]);
      await h.page.keyboard.press(k);
      await h.page.keyboard.press("Escape");
      await h.page.mouse.up();
      await h.page.mouse.move(...(await h.at(12000, 9000)), { steps: 3 });
      await sleep(120);
      const now = await h.where(key).catch(() => "gone");
      await t.check(`slips: ${k} and then Escape in the middle of a drag leave the rack where it was`, now === was && (await h.unsaved()) === "", note([was, now, await h.unsaved()]));
    }
    // Without the Escape the drag ends as any other.
    await h.hold(mid(0), [9000, 7200]);
    await h.page.keyboard.press("1");
    await h.page.mouse.up();
    await sleep(120);
    await t.check("slips: a tool's key in the middle of a drag does not stop it", /1 unsaved change/.test(await h.unsaved()), await h.unsaved());
  });

  await t.step("words asked for once", async () => {
    const h = await hall([]);
    await api.post(`/rooms/${h.room.id}/layout`, {
      add_objects: [
        { room_id: h.room.id, kind: "cooling", label: "CRAC-1", x_mm: 3000, y_mm: 3000, w_mm: 1800, d_mm: 900, rotation: 0 },
        { room_id: h.room.id, kind: "zone", label: "Cold aisle", x_mm: 9000, y_mm: 6000, w_mm: 3000, d_mm: 2400, rotation: 0 },
      ],
    });
    await h.page.locator('svg [data-key^="room_object:"]').first().waitFor();
    await h.page.keyboard.press("Escape");
    await h.page.mouse.dblclick(...(await h.at(3900, 3450)));
    await sleep(150);
    const typing = await h.page.evaluate(() => document.activeElement?.value);
    await h.press(10500, 7200);
    await h.page.keyboard.press("Delete");
    await h.save();
    const left = (await h.objects()).map((o) => o.label);
    await t.check("slips: an area pressed after another's words were typed is deleted whole", typing === "CRAC-1" && note(left) === note(["CRAC-1"]), note([typing, left]));
  });

  await t.step("arrows in a field of choices", async () => {
    const h = await hall(["A01"]);
    await h.press(...mid(0));
    await h.page.getByRole("button", { name: "Color by" }).focus();
    await h.page.keyboard.press("ArrowDown");
    await sleep(120);
    await t.check("slips: the arrows in the legend's choice leave the picked rack alone", (await h.unsaved()) === "", await h.unsaved());
  });

  await t.step("deleted by someone else", async () => {
    const h = await hall(["A01", "A02"]);
    await h.press(...mid(0));
    await h.page.keyboard.press("ArrowRight");
    await h.page.keyboard.press("Control+z");
    await api.del(`/racks/${h.made[0].id}`, h.made[0].version);
    await waitFor(async () => (await h.page.locator(`svg [data-key="rack:${h.made[0].id}"]`).count()) === 0);
    await h.page.keyboard.press("Control+y");
    await sleep(120);
    await t.check("slips: a step forth to a change of a rack deleted since leaves nothing to save", (await h.unsaved()) === "", await h.unsaved());
  });

  await t.step("drawn anew in the old one's place", async () => {
    const h = await hall([]);
    // An empty room opens with the tool in hand, and its key puts it down again: from the hand up.
    const lay = async () => {
      await h.page.keyboard.press("Escape");
      await h.page.keyboard.press("1");
      await h.press(6000, 6000);
      await h.page.keyboard.press("Escape");
    };
    await lay();
    await h.save();
    const [old] = await h.racks();
    await h.press(old.x_mm + 300, old.y_mm + 600);
    await h.page.keyboard.press("Delete");
    await lay();
    // A change of someone else's has the page read the plan again, before the save as well.
    await api.post("/room-objects", { room_id: h.room.id, kind: "column", label: "C1", x_mm: 12000, y_mm: 600, w_mm: 600, d_mm: 600, rotation: 0 });
    await h.page.locator('svg [data-key^="room_object:"]').first().waitFor();
    const waits = await h.unsaved();
    await h.save();
    const now = await h.racks();
    await t.check("slips: a rack deleted and drawn anew in its place is saved", /2 unsaved changes/.test(waits) && now.length === 1 && now[0].id !== old.id && now[0].name === old.name, note([waits, now.map((r) => [r.id, r.name])]));
  });

  await t.step("numbers", async () => {
    const h = await hall(["A01", "A04", "A07"]);
    await h.page.keyboard.press("Control+a");
    await h.panel.getByRole("button", { name: "Number in order" }).click();
    await h.save();
    const r = (await h.racks()).map((x) => x.name).sort();
    await t.check("slips: the gaps in a row's numbers are closed", note(r) === note(["A01", "A02", "A03"]), r.join(" "));
    // A step back, then a press that changes nothing: the step forth is still there.
    await h.press(...mid(0));
    await h.page.keyboard.press("ArrowRight");
    await h.page.keyboard.press("Control+z");
    await h.panel.getByRole("button", { name: "Front at the bottom" }).click();
    await t.check("slips: what changes nothing is no step", await h.page.getByRole("button", { name: "Redo" }).isEnabled());
    // A number with digits too many goes as far as the wall, and the plan can be saved.
    await h.panel.getByLabel("From the left wall").fill("30000000");
    await h.page.keyboard.press("Enter");
    await h.save();
    await t.check("slips: a place typed far off is at the wall, and saved", (await h.racks()).some((x) => x.x_mm === W - 600));
  });

  await t.step("one on another", async () => {
    const h = await hall(["A01", "A02", "A03"]);
    const shared = { count: async () => Number(await h.page.locator("[data-shared]").getAttribute("data-shared", { timeout: 200 }).catch(() => 0)) };
    const says = h.panel.getByText("Overlaps with:");
    await t.check("slips: nothing is hatched while each stands on its own floor", (await shared.count()) === 0);
    await h.hold(mid(0), mid(1));
    const during = await shared.count();
    await h.page.mouse.up();
    await sleep(120);
    const named = (await says.locator("..").innerText()).replace(/\s+/g, " ");
    await t.check("slips: a rack put on another hatches the floor they share, and says which one", during === 1 && (await shared.count()) === 1 && named.includes("A02") && !named.includes("A03"), named);
    // The one in the way is picked by its name, and moved aside.
    await h.panel.getByRole("button", { name: "A02" }).click();
    await h.page.keyboard.press("Escape");
    const all = (await h.panel.getByText("Overlapping other items:").locator("..").innerText()).replace(/\s+/g, " ");
    await h.page.keyboard.press("Control+z");
    await sleep(120);
    await t.check("slips: with nothing picked all of them are named, until they stand apart", all.includes("A01") && all.includes("A02") && (await shared.count()) === 0 && (await h.page.getByText("Overlapping other items:").count()) === 0, all);
  });

  await t.step("touches", async () => {
    const h = await hall(["A01"]);
    const cdp = await h.ctx.newCDPSession(h.page);
    const touch = async (type, ...points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], id) => ({ x, y, id })) });
    const key = `rack:${h.made[0].id}`;
    await h.press(...mid(0));
    const was = await h.where(key);
    const from = await h.at(...mid(0));
    await touch("touchStart", from);
    for (const d of [20, 60, 100]) await touch("touchMove", [from[0] + d, from[1] + d]);
    await touch("touchCancel");
    await sleep(120);
    await t.check("slips: a touch taken back leaves the rack where it was", (await h.where(key)) === was && (await h.unsaved()) === "", await h.unsaved());
    await h.page.keyboard.press("1");
    const p = [await h.at(6000, 6000), await h.at(9000, 6000), await h.at(7500, 9000)];
    await touch("touchStart", p[0]);
    await touch("touchStart", p[0], p[1]);
    await touch("touchStart", ...p);
    await touch("touchMove", ...p.map(([x, y]) => [x + 12, y + 12]));
    await touch("touchEnd");
    await sleep(120);
    await t.check("slips: three fingers draw nothing", (await h.unsaved()) === "", await h.unsaved());
  });

  await t.step("a hall in one drag", async () => {
    const h = await hall([], [120000, 60000]);
    await h.hold([600, 600], [119400, 59400]);
    await h.page.mouse.up();
    await h.page.getByText(/unsaved changes/).waitFor();
    const drawn = parseInt((await h.unsaved()).replace(/\D/g, ""), 10);
    const began = Date.now();
    await h.page.keyboard.press("Control+s");
    const all = await waitFor(async () => (await h.unsaved()) === "", 15000);
    console.log(`     ${drawn} racks saved and shown in ${Date.now() - began} ms`);
    const stored = (await api.get(`/racks?room_id=${h.room.id}`)).total;
    await t.check("slips: a hall of thousands drawn in one drag is saved", all && drawn > 2000 && stored === drawn, `${drawn} drawn, ${stored} stored`);
  });
}
