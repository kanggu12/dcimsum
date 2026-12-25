// The plan's 3D view: it is a way of looking, not of editing. It shows every rack of the room
// standing, a click picks a rack as on the drawing, the choice is kept for the next visit, and
// editing goes back to the drawing.
import { place, sleep, waitFor } from "./lib.mjs";

// colouring counts the colours of a photo of the room, with the names over it hidden.
async function colouring(page, scene) {
  const names = (shown) => scene.evaluate((s, v) => s.querySelectorAll("[data-key]").forEach((e) => (e.style.visibility = v)), shown);
  await names("hidden");
  const photo = (await scene.locator("canvas").first().screenshot()).toString("base64");
  await names("");
  return page.evaluate(async (data) => {
    const img = new Image();
    img.src = `data:image/png;base64,${data}`;
    await img.decode();
    const c = document.createElement("canvas");
    [c.width, c.height] = [img.width, img.height];
    const x = c.getContext("2d");
    x.drawImage(img, 0, 0);
    const d = x.getImageData(0, 0, c.width, c.height).data;
    const seen = new Set();
    for (let i = 0; i < d.length; i += 4 * 97) seen.add(`${d[i]},${d[i + 1]},${d[i + 2]}`);
    return seen.size;
  }, photo);
}

export default async function (t) {
  const { api } = t;
  const { room, rack } = await place(api);
  const rk2 = await api.post("/racks", { room_id: room.id, name: "RK2", x_mm: 1200, y_mm: 600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const rk3 = await api.post("/racks", { room_id: room.id, name: "RK3", x_mm: 3000, y_mm: 3000, width_mm: 600, depth_mm: 1200, height_u: 24, status: "planned" });
  // A wall just in front of RK3, taller than it: it is see-through in 3D, and lets a click through.
  await api.post("/room-objects", { room_id: room.id, kind: "wall", label: "", x_mm: 2700, y_mm: 4220, w_mm: 1200, d_mm: 100, rotation: 0 });

  await t.step("2D and 3D", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    await page.locator("svg[role=img]").first().waitFor();
    const drawn = await page.locator("svg [data-key^='rack:']").count();

    await page.getByRole("button", { name: "3D", exact: true }).click();
    const scene = page.getByRole("img", { name: "3D view of R1" });
    await scene.waitFor();
    // The view is a picture on a canvas; the racks' names stand over it once it is still, each at
    // the middle of its rack's top, and say where the racks are.
    const names = scene.locator("[data-key^='rack:']");
    const middle = async (r) => {
      const b = await scene.locator(`[data-key="rack:${r.id}"]`).boundingBox();
      return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
    };
    const standing = await waitFor(async () => (await names.count()) === 3);
    await t.check("plan 3D: every rack of the drawing stands in the 3D view", drawn === 3 && standing, `drawing ${drawn}, 3D ${await names.count()}`);
    // Something is drawn under the names: the picture is not of one colour.
    // Chromium and Firefox have no graphics card here, so it is the plain drawing that is looked at. WebKit draws
    // it as with one, on a canvas that cannot be read back.
    const colours = await scene.locator("canvas[data-plain]").evaluate((c) => {
      const d = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
      const seen = new Set();
      for (let i = 0; i < d.length; i += 4 * 97) seen.add(`${d[i]},${d[i + 1]},${d[i + 2]},${d[i + 3]}`);
      return seen.size;
    });
    // There it is a photo of the room that is looked at, without the names over it.
    const byCard = t.kind === "webkit" ? await colouring(page, scene) : 0;
    await t.check("plan 3D: the room is drawn", colours > 5 || byCard > 200, `${colours} colours, ${byCard} in the photo`);
    const svgGone = (await page.locator("main svg[aria-label^='Floor plan'], svg [data-key^='rack:']").count()) === 0;
    await t.check("plan 3D: the drawing gives way to the 3D view", svgGone, `drawing still there: ${!svgGone}`);
    const pressed = await page.getByRole("button", { name: "3D", exact: true }).getAttribute("aria-pressed");
    await t.check("plan 3D: the 3D button says it is chosen", pressed === "true", `aria-pressed=${pressed}`);

    // A rack is picked by a click on its top, as on the drawing: its panel opens.
    for (const [r, name] of [[rack, "RK1"], [rk2, "RK2"], [rk3, "RK3"]]) {
      await waitFor(async () => (await names.count()) === 3);
      const p = await middle(r);
      await page.mouse.move(p.x, p.y);
      const hovered = await scene.getAttribute("data-over");
      await page.mouse.click(p.x, p.y);
      const opened = await waitFor(async () => (await page.locator("aside").getByText(name).count()) > 0);
      await t.check(`plan 3D: a click on ${name} opens its panel`, opened && hovered === name, `panel ${opened}, under the pointer "${hovered}"`);
      // The room glides beside the panel the first time.
      await sleep(700);
    }

    // Dragging turns the view and does not pick anything.
    await waitFor(async () => (await names.count()) === 3);
    const before = await middle(rk3);
    const sb = await scene.boundingBox();
    // From the empty right of the view, clear of the toolbar and the legend.
    await page.mouse.move(sb.x + sb.width * 0.8, sb.y + sb.height * 0.3);
    await page.mouse.down();
    await page.mouse.move(sb.x + sb.width * 0.8 - 160, sb.y + sb.height * 0.3 + 20, { steps: 8 });
    await page.mouse.up();
    // The names step aside while the view turns, and come back where the racks have gone.
    const away = await waitFor(async () => (await names.count()) === 0, 1000);
    await waitFor(async () => (await names.count()) === 3);
    const after = await middle(rk3);
    const far = (a, b) => Math.hypot(a.x - b.x, a.y - b.y);
    await t.check("plan 3D: dragging turns the view", far(before, after) > 20, `RK3 moved ${far(before, after).toFixed(0)} px; names hidden meanwhile ${away}`);

    // The arrow keys turn it too, for the keyboard.
    await page.keyboard.press("ArrowRight");
    await sleep(400);
    await waitFor(async () => (await names.count()) === 3);
    const keyed = await middle(rk3);
    await t.check("plan 3D: an arrow key turns the view", far(after, keyed) > 2, `RK3 moved ${far(after, keyed).toFixed(0)} px`);

    // What changes in the room leaves the names standing: only the view's own movement hides
    // them, or they would blink with every reading that comes in.
    let gone = 0;
    const watch = (async () => {
      for (let i = 0; i < 40; i++) {
        if ((await names.count()) === 0) gone++;
        await sleep(25);
      }
    })();
    await api.post("/devices", { name: "fresh", kind: "server", status: "active", rack_id: rk2.id, position_u: 3, height_u: 1 });
    await watch;
    await t.check("plan 3D: the names stay while the room's devices change", gone === 0, `hidden at ${gone} of 40 looks`);

    // The choice is kept: the next visit opens in 3D.
    await page.reload();
    await scene.waitFor();
    await t.check("plan 3D: the view is kept for the next visit", await waitFor(async () => (await names.count()) === 3), "3D after reload");

    // Editing begins on the drawing, where the tools are; 3D is still a press away.
    await page.getByRole("button", { name: "Edit plan" }).click();
    await page.locator("svg [data-key^='rack:']").first().waitFor();
    const noScene = (await scene.count()) === 0;
    const on2d = (await page.getByRole("button", { name: "2D", exact: true }).getAttribute("aria-pressed")) === "true";
    await t.check("plan 3D: editing goes back to the drawing", noScene && on2d, `3D gone ${noScene}, 2D pressed ${on2d}`);

    // Done with editing, the 3D view comes back: editing does not change the choice.
    await page.getByRole("button", { name: "Done" }).click();
    const back = await waitFor(async () => (await names.count()) === 3);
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

  // The desk is seen around the room, whichever way it is drawn, and stays when the window gets another size.
  await t.step("another window", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`, { ctx: { colorScheme: "dark", viewport: { width: 1280, height: 800 } } });
    const scene = page.getByRole("img", { name: "3D view of R1" });
    if (!(await scene.isVisible().catch(() => false))) await page.getByRole("button", { name: "3D", exact: true }).click();
    await scene.locator("[data-key^='rack:']").first().waitFor();
    await sleep(800);
    const light = async () => {
      const b = await scene.boundingBox();
      const data = (await page.screenshot({ clip: { x: b.x + b.width - 60, y: b.y + b.height / 2, width: 8, height: 8 } })).toString("base64");
      return page.evaluate(async (d) => {
        const img = new Image();
        img.src = `data:image/png;base64,${d}`;
        await img.decode();
        const c = document.createElement("canvas").getContext("2d");
        c.drawImage(img, 0, 0);
        return Math.max(...c.getImageData(3, 3, 1, 1).data.slice(0, 3));
      }, data);
    };
    const was = await light();
    await page.setViewportSize({ width: 1100, height: 760 });
    await sleep(800);
    const now = await light();
    await t.check("plan 3D: the desk is seen around the room, also in a window of another size", was < 90 && now < 90, `${was}, then ${now} of 255`);
    await page.context().close();
  });

  // Another person makes the room larger: the names go with their racks, without a touch here.
  // Not by so much that the racks come out too small for a name each.
  await t.step("the room changes size", async () => {
    const { page } = await t.open("admin", `/plan/${room.id}`);
    const scene = page.getByRole("img", { name: "3D view of R1" });
    // The choice of the view is kept by the browser; this one is new.
    if (!(await scene.isVisible().catch(() => false))) await page.getByRole("button", { name: "3D", exact: true }).click();
    const tag = scene.locator(`[data-key="rack:${rack.id}"]`);
    await tag.waitFor();
    const before = await tag.boundingBox();
    const now = await api.get(`/rooms/${room.id}`);
    await api.put(`/rooms/${room.id}`, { site_id: now.site_id, name: now.name, width_mm: now.width_mm * 1.4, depth_mm: now.depth_mm, tile_mm: now.tile_mm, description: now.description ?? "" }, now.version);
    await waitFor(async () => Math.abs((await tag.boundingBox())?.x - before.x) > 5, 5000);
    const after = await tag.boundingBox();
    // A turn and back puts every name anew: they were right if they come back where they were.
    await scene.focus();
    await page.keyboard.press("ArrowLeft");
    await sleep(700);
    await page.keyboard.press("ArrowRight");
    await sleep(900);
    const anew = await tag.boundingBox();
    await t.check("plan 3D: the names follow a room that changes size", Math.abs(after.x - before.x) > 5 && Math.abs(anew.x - after.x) < 3 && Math.abs(anew.y - after.y) < 3, `x ${Math.round(before.x)}, then ${Math.round(after.x)}, put anew ${Math.round(anew.x)}`);
  });
}
