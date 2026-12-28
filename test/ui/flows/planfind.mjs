// Finding a rack while its plan is open: the search shows it there, in 2D and in 3D, with the device
// that was looked for marked in it; and a rack picked where the side panel comes up over it comes
// into sight. The name of the rack picked in 3D is to be read in either theme.
import { device, place, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { site } = await place(api);
  // A deep hall whose racks are too small for their names when all of it is in sight.
  const hall = await api.post("/rooms", { site_id: site.id, name: "Hall", width_mm: 18000, depth_mm: 32000, tile_mm: 600 });
  const other = await api.post("/rooms", { site_id: site.id, name: "Annex", width_mm: 6000, depth_mm: 6000, tile_mm: 600 });
  const racks = {};
  for (const [r, row] of [..."ABCDEFGH"].entries())
    for (let i = 0; i < 12; i++) {
      const name = `${row}${String(i + 1).padStart(2, "0")}`;
      racks[name] = await api.post("/racks", { room_id: hall.id, name, x_mm: 1200 + i * 600, y_mm: 1200 + r * 3600, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
    }
  const away = await api.post("/racks", { room_id: other.id, name: "Z01", x_mm: 1200, y_mm: 1200, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" });
  const web = await api.post("/devices", device("web-g07", { rack_id: racks.G07.id, position_u: 30 }));

  const drawn = (page, r) => page.locator(`svg [data-key="rack:${r.id}"]`).first();
  const field = (page) => page.getByRole("textbox", { name: "Search or jump to" });
  const find = async (page, text, key = "Enter") => {
    await page.keyboard.press("/");
    await field(page).waitFor();
    await page.keyboard.type(text);
    await page.locator("[data-found=rack], [data-found=device]").first().waitFor();
    await sleep(400);
    await page.keyboard.press(key);
  };
  const picked = (page) => new URL(page.url()).searchParams.get("rack");
  // within is whether a box is in what is seen of the plan, between the toolbar, the panel and the foot.
  const within = async (page, loc) => {
    const b = await loc.boundingBox();
    const [bar, side] = [await page.locator("main h1").boundingBox(), await page.locator("aside").first().boundingBox()];
    return !!b && b.x > 0 && b.x + b.width < side.x && b.y > bar.y + bar.height && b.y + b.height < 760;
  };

  await t.step("a rack found on the drawing", async () => {
    const { page } = await t.open("admin", `/plan/${hall.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(600);
    const before = await drawn(page, racks.G11).boundingBox();
    await find(page, "G11");
    await waitFor(() => picked(page) === String(racks.G11.id));
    // A browser that paints without a graphics card may take a second to set off.
    await waitFor(async () => ((await drawn(page, racks.G11).boundingBox())?.width ?? 0) > before.width * 2);
    await sleep(800);
    const after = await drawn(page, racks.G11).boundingBox();
    await t.check("find: a rack found stays on the plan, picked", new URL(page.url()).pathname === `/plan/${hall.id}` && picked(page) === String(racks.G11.id), page.url());
    await t.check("find: the plan goes near it, beside the panel", after.width > before.width * 2 && (await within(page, drawn(page, racks.G11))), `${Math.round(before.width)} px, then ${Math.round(after.width)} at ${Math.round(after.x)},${Math.round(after.y)}`);
    await find(page, "web-g07");
    await waitFor(() => picked(page) === String(racks.G07.id));
    const plate = page.locator(`aside [data-plate="${web.id}"]`);
    await t.check("find: a device is marked in its rack", (await waitFor(() => plate.isVisible())) && /outline-2/.test(await plate.getAttribute("class")), page.url());
    await find(page, "G11", "Control+Enter");
    await t.check("find: with Ctrl its own page opens", await waitFor(() => new URL(page.url()).pathname === `/racks/${racks.G11.id}`), page.url());
    await page.goBack();
    await drawn(page, racks.A01).waitFor();
    await find(page, "Z01");
    await t.check("find: a rack of another room is shown on that room's plan", await waitFor(() => new URL(page.url()).pathname === `/plan/${other.id}` && picked(page) === String(away.id)), page.url());
    await t.check("find: no error on the page", page.errors.length === 0, page.errors.join(" | "));
  });

  await t.step("a drawing not saved stays", async () => {
    const { page } = await t.open("admin", `/plan/${hall.id}?edit=1&rack=${racks.A01.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(600);
    await page.keyboard.press("ArrowDown");
    await page.getByText("1 unsaved change").first().waitFor();
    await find(page, "H12");
    const there = await waitFor(() => picked(page) === String(racks.H12.id));
    const asked = await page.getByRole("alertdialog").isVisible().catch(() => false);
    await t.check("find: while editing nothing is asked and nothing is lost", there && !asked && (await page.getByText("1 unsaved change").first().isVisible()), page.url());
  });

  for (const theme of ["dark", "light"]) {
    await t.step(`a rack found in 3D, ${theme}`, async () => {
      const { page } = await t.open("admin", `/plan/${hall.id}`, { ctx: { colorScheme: theme } });
      await drawn(page, racks.A01).waitFor();
      await page.keyboard.press("v");
      await page.getByRole("img", { name: "3D view of Hall" }).waitFor();
      await sleep(900);
      await find(page, "G11");
      const tag = page.locator(`[data-drawing] [data-key="rack:${racks.G11.id}"]`);
      await sleep(1200);
      const shown = await waitFor(() => tag.isVisible());
      await t.check(`find: the 3D view goes to it, ${theme}`, shown && (await within(page, tag)), JSON.stringify(await tag.boundingBox().catch(() => null)));
      const mates = await page.locator("[data-drawing] [data-key^='rack:']").count();
      await t.check(`find: near enough to name the racks round it, ${theme}`, mates > 6, `${mates} named`);
      if (theme === "dark") {
        // From the drawing to 3D with it picked: gone to as well, and let be once a hand has moved it.
        const size = async () => (await page.locator("text=/^\\d+%$/").first().textContent()).trim();
        await page.keyboard.press("f");
        await sleep(300);
        await page.keyboard.press("v");
        await drawn(page, racks.G11).waitFor();
        await page.keyboard.press("v");
        await sleep(1300);
        const near = await size();
        await t.check("plan 3D: opened with a rack picked it goes there", parseInt(near) > 150 && (await within(page, tag)), near);
        await page.keyboard.press("-");
        await sleep(900);
        const by = await size();
        await page.keyboard.press("v");
        await drawn(page, racks.G11).waitFor();
        await page.keyboard.press("v");
        await sleep(900);
        await t.check("plan 3D: and is as it was left the next time", (await size()) === by, `${by}, then ${await size()}`);
      }
      const read = await tag.evaluate((e) => {
        const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
        const light = (css) => {
          c.fillStyle = css;
          c.fillRect(0, 0, 1, 1);
          const [r, g, b] = [...c.getImageData(0, 0, 1, 1).data].slice(0, 3).map((v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
          return 0.2126 * r + 0.7152 * g + 0.0722 * b;
        };
        const [a, b] = [light(getComputedStyle(e).color), light(getComputedStyle(e).backgroundColor)].sort((x, y) => y - x);
        return (a + 0.05) / (b + 0.05);
      });
      await t.check(`plan 3D: the name of the rack picked is to be read, ${theme}`, read > 7, `contrast ${read.toFixed(1)}`);
    });
  }

  await t.step("a rack picked where the panel comes up", async () => {
    const { page } = await t.open("admin", `/plan/${hall.id}`);
    await drawn(page, racks.A01).waitFor();
    await sleep(500);
    const paper = await page.locator("[data-paper]").boundingBox();
    // In 2D and in 3D, near, with a rack under the right side of the window.
    await page.mouse.move(paper.x + paper.width * 0.25, paper.y + paper.height / 2);
    for (let i = 0; i < 10; i++) await page.mouse.wheel(0, -120);
    await sleep(900);
    const carry = async (by) => {
      await page.mouse.move(400, 500);
      await page.mouse.down();
      await page.mouse.move(400 + by, 500, { steps: 6 });
      await page.mouse.up();
      await sleep(500);
    };
    await carry(560);
    const right = async (sel) => {
      for (const e of await page.locator(sel).all()) {
        const b = await e.boundingBox();
        if (b && b.x > 1000 && b.x + b.width < 1240 && b.y > 240 && b.y + b.height < 740) return [e, b];
      }
    };
    const [, b] = await right("svg [data-key^='rack:']");
    await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    await sleep(900);
    await t.check("plan: a rack picked under the panel comes into sight", await within(page, drawn(page, { id: picked(page) })), JSON.stringify(await drawn(page, { id: picked(page) }).boundingBox()));
    await page.keyboard.press("Escape");
    await page.keyboard.press("v");
    await sleep(1000);
    await page.mouse.move(640, 420);
    for (let i = 0; i < 9; i++) await page.mouse.wheel(0, -120);
    await sleep(900);
    await page.keyboard.down("Shift");
    await carry(420);
    await page.keyboard.up("Shift");
    await sleep(400);
    const [, c] = await right("[data-drawing] [data-key^='rack:']");
    await page.mouse.click(c.x + c.width / 2, c.y + c.height / 2);
    await sleep(1400);
    const tag = page.locator(`[data-drawing] [data-key="rack:${picked(page)}"]`);
    await t.check("plan 3D: a rack picked under the panel comes into sight", await within(page, tag), JSON.stringify(await tag.boundingBox().catch(() => null)));
  });
}
