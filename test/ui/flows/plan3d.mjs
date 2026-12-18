// The plan's 3D view: it is a way of looking, not of editing. It shows every rack of the room
// standing, a click picks a rack as on the drawing, the choice is kept for the next visit, and
// editing goes back to the drawing.
import { place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room } = await place(api);
  await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  await api.post("/racks", { room_id: room.id, name: "RK3", x_mm: 3000, y_mm: 3000, width_mm: 600, depth_mm: 1200, height_u: 24, status: "planned" });
  // A wall just in front of RK3, taller than it: it is see-through in 3D, and lets a click through.
  await api.post("/room-objects", { room_id: room.id, kind: "wall", label: "", x_mm: 2700, y_mm: 4220, w_mm: 1200, d_mm: 100, rotation: 0 });

  await t.step("2D and 3D", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await page.locator("svg[role=img]").first().waitFor();
    const drawn = await page.locator("svg [data-key^='rack:']").count();

    await page.getByRole("button", { name: "3D", exact: true }).click();
    const scene = page.getByRole("img", { name: "R1 in 3D" });
    await scene.waitFor();
    await sleep(600);
    const standing = await page.locator(".p3-rack").count();
    await t.check("plan 3D: every rack of the drawing stands in the 3D view", drawn === 3 && standing === 3, `drawing ${drawn}, 3D ${standing}`);
    const svgGone = (await page.locator("main svg[aria-label^='Floor plan'], svg [data-key^='rack:']").count()) === 0;
    await t.check("plan 3D: the drawing gives way to the 3D view", svgGone, `drawing still there: ${!svgGone}`);
    const pressed = await page.getByRole("button", { name: "3D", exact: true }).getAttribute("aria-pressed");
    await t.check("plan 3D: the 3D button says it is chosen", pressed === "true", `aria-pressed=${pressed}`);

    // A rack is picked by a click on its top, as on the drawing: its panel opens.
    const top = page.locator(".p3-rack[title='RK3'] .p3-top");
    const box = await top.boundingBox();
    await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
    const opened = await waitFor(async () => (await page.locator("aside").getByText("RK3").count()) > 0);
    await t.check("plan 3D: a click on a rack opens its panel", opened, `panel with RK3: ${opened}`);

    // Dragging turns the view and does not pick anything.
    const before = await page.locator(".p3-rack").first().evaluate((e) => e.parentElement.style.transform);
    const sb = await scene.boundingBox();
    // From the empty right of the view, clear of the toolbar and the legend.
    await page.mouse.move(sb.x + sb.width * 0.8, sb.y + sb.height * 0.3);
    await page.mouse.down();
    await page.mouse.move(sb.x + sb.width * 0.8 - 160, sb.y + sb.height * 0.3 + 20, { steps: 8 });
    await page.mouse.up();
    const after = await page.locator(".p3-rack").first().evaluate((e) => e.parentElement.style.transform);
    await t.check("plan 3D: dragging turns the view", before !== after, `before "${before}", after "${after}"`);

    // The arrow keys turn it too, for the keyboard.
    await page.keyboard.press("ArrowRight");
    const keyed = await page.locator(".p3-rack").first().evaluate((e) => e.parentElement.style.transform);
    await t.check("plan 3D: an arrow key turns the view", keyed !== after, `before "${after}", after "${keyed}"`);

    // A box draws only the sides that can face the view: never all four, never fewer than two.
    const sides = await page.locator(".p3-rack .p3-rise").evaluateAll((els) => els.map((e) => e.children.length - 1));
    await t.check("plan 3D: a rack draws only the sides that face the view", sides.every((n) => n >= 2 && n <= 3), `sides per rack ${sides.join(", ")}`);

    // The choice is kept: the next visit opens in 3D.
    await page.reload();
    await scene.waitFor();
    await t.check("plan 3D: the view is kept for the next visit", (await page.locator(".p3-rack").count()) === 3, "3D after reload");

    // Editing is on the drawing: Edit plan goes back to 2D and the 3D buttons step aside.
    await page.getByRole("button", { name: "Edit plan" }).click();
    await page.locator("svg [data-key^='rack:']").first().waitFor();
    const noScene = (await page.locator(".p3-rack").count()) === 0;
    const noToggle = (await page.getByRole("button", { name: "3D", exact: true }).count()) === 0;
    await t.check("plan 3D: editing goes back to the drawing", noScene && noToggle, `3D gone ${noScene}, toggle gone ${noToggle}`);

    // Done with editing, the 3D view comes back: editing does not change the choice.
    await page.getByRole("button", { name: "Done" }).click();
    const back = await waitFor(async () => (await page.locator(".p3-rack").count()) === 3);
    await t.check("plan 3D: the choice comes back when editing ends", back, `3D after editing: ${back}`);

    // The drawing still zooms with the wheel after the 3D view: its listener follows the
    // drawing that is drawn again.
    await page.keyboard.press("v");
    const svg = page.locator("svg[role=img]").first();
    await svg.waitFor();
    const zoomText = page.locator("text=/^\\d+%$/").first();
    const z0 = await zoomText.textContent();
    const sb2 = await svg.boundingBox();
    await page.mouse.move(sb2.x + sb2.width / 2, sb2.y + sb2.height / 2);
    await page.mouse.wheel(0, -400);
    const zoomed = await waitFor(async () => (await zoomText.textContent()) !== z0);
    await t.check("plan 3D: the drawing zooms with the wheel after the 3D view", zoomed, `zoom ${z0} -> ${await zoomText.textContent()}`);
  });
}
