// The plan's drawing: a rack picked and moved by keyboard, the racks added one after another, and
// the three ways out of editing with moves not saved.
import { device, place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const second = await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  await api.post("/devices", device("web-01", { rack_id: rack.id, position_u: 1 }));
  const { page } = await t.open("admin", `/plan/${room.id}`);
  const drawn = (id) => page.locator(`svg [data-key="rack:${id}"]`);
  const question = page.getByRole("alertdialog");
  const place1 = async () => (({ x_mm, y_mm }) => `${x_mm},${y_mm}`)(await api.get(`/racks/${rack.id}`));
  const boxOf = async (id) => drawn(id).first().boundingBox();

  await t.step("arrow keys pick a rack", async () => {
    await drawn(rack.id).first().waitFor();
    await sleep(500);
    await page.keyboard.press("ArrowRight");
    const first = await waitFor(() => page.url().includes("rack="));
    const one = new URL(page.url()).searchParams.get("rack");
    await page.keyboard.press("ArrowRight");
    const moved = await waitFor(() => new URL(page.url()).searchParams.get("rack") !== one);
    await t.check("plan: arrow keys pick a rack and go to the next", first && moved, page.url().replace(t.base, ""));
    const now = new URL(page.url()).searchParams.get("rack");
    await page.keyboard.press("Enter");
    const opened = await waitFor(() => page.url().endsWith(`/racks/${now}`));
    await t.check("plan: Enter opens the picked rack", opened, page.url().replace(t.base, ""));
  });

  await t.step("first drag", async () => {
    await page.goto(t.base + `/plan/${room.id}`);
    await drawn(rack.id).first().waitFor();
    await sleep(600);
    await page.keyboard.press("e");
    await page.getByRole("button", { name: "Add rack" }).waitFor();
    // The plan may glide to make room for the panel: it has come to rest before the drag.
    await sleep(700);
    const b = await boxOf(rack.id);
    const at = { x: b.x + b.width / 2, y: b.y + b.height / 2 };
    await page.mouse.move(at.x, at.y);
    await page.mouse.down();
    const held = await boxOf(rack.id);
    await page.mouse.move(at.x, at.y + 60, { steps: 4 });
    await page.mouse.move(at.x, at.y + 120, { steps: 4 });
    const other = await boxOf(second.id);
    await page.mouse.up();
    await sleep(600);
    const still = await boxOf(second.id);
    const put = await boxOf(rack.id);
    await t.check("plan: the first drag moves the rack under the pointer", Math.abs(held.x - b.x) <= 1 && put.y - b.y > 80 && put.y - b.y < 160, `moved ${(put.y - b.y).toFixed(0)} px of 120`);
    await t.check("plan: the drawing stays where it is when a rack is let go", Math.abs(still.x - other.x) <= 1 && Math.abs(still.y - other.y) <= 1, `${JSON.stringify(other)} -> ${JSON.stringify(still)}`);
  });

  await t.step("ways out", async () => {
    const before = await place1();
    await page.keyboard.press("e");
    await question.getByText(/Save 1 move/).waitFor();
    await question.getByRole("button", { name: "Keep editing" }).click();
    await t.check("plan: keep editing leaves the move to be saved", await page.getByText("1 move not saved").first().isVisible());
    await page.keyboard.press("e");
    await question.getByRole("button", { name: "Discard" }).click();
    const ended = await waitFor(async () => (await page.getByRole("button", { name: "Add rack" }).count()) === 0);
    await t.check("plan: discard ends editing and stores nothing", ended && (await place1()) === before, `${before} -> ${await place1()}`);
    await page.keyboard.press("e");
    await page.getByRole("button", { name: "Add rack" }).waitFor();
    await drawn(rack.id).first().click();
    await page.keyboard.press("ArrowDown");
    await sleep(200);
    await page.keyboard.press("e");
    await question.getByRole("button", { name: "Save" }).click();
    const stored = await waitFor(async () => (await place1()) !== before);
    const out = await waitFor(async () => (await page.getByRole("button", { name: "Add rack" }).count()) === 0);
    await t.check("plan: save stores the move and ends editing", stored && out, `${before} -> ${await place1()}, ended ${out}`);
  });

  // Racks are put in a row one after another: each beside the last, and none on top of another.
  await t.step("racks in a row", async () => {
    if ((await page.getByRole("button", { name: "Add rack" }).count()) === 0) await page.keyboard.press("e");
    const sheet = page.locator("aside[role=dialog]");
    for (const name of ["RK3", "RK4"]) {
      await page.getByRole("button", { name: "Add rack" }).click();
      await sheet.getByLabel("Name", { exact: true }).fill(name);
      await sheet.getByRole("button", { name: /^(Add|Create|Save)/ }).last().click();
      await sheet.waitFor({ state: "hidden" });
      await waitFor(() => page.url().includes("rack="));
    }
    const racks = (await api.get(`/racks?room_id=${room.id}&limit=100`)).items;
    const places = racks.map((r) => `${r.x_mm},${r.y_mm}`);
    const last = racks.find((r) => r.name === "RK4");
    await t.check("plan: racks added one after another stand apart", racks.length === 4 && new Set(places).size === 4, racks.map((r) => `${r.name} ${r.x_mm},${r.y_mm}`).join("; "));
    await t.check("plan: the rack just added is the one picked", await waitFor(() => page.url().includes(`rack=${last?.id}`)), page.url().replace(t.base, ""));
  });
  await t.check("plan: no error on the page", page.errors.length === 0, page.errors.join(" | "));
}
