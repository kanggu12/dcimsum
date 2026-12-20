// The picture under a room's plan: chosen, moved, made to size, seen through, taken back, put out
// of sight, left out of the export and taken off, all from the page.
import { place, png, sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { room } = await place(api);
  const { page } = await t.open("admin", `/plan/${room.id}?edit=1`);
  const panel = page.locator("aside");
  const at = async (x, y) => {
    const p = await page.locator("[data-paper]").boundingBox();
    return [p.x + (x * p.width) / 6000, p.y + (y * p.width) / 6000];
  };
  const kept = async () => (await api.get(`/rooms/${room.id}`)).picture;
  const drag = async (from, to) => {
    await page.mouse.move(...(await at(...from)));
    await page.mouse.down();
    await page.mouse.move(...(await at((from[0] + to[0]) / 2, (from[1] + to[1]) / 2)), { steps: 4 });
    await page.mouse.move(...(await at(...to)), { steps: 4 });
    await page.mouse.up();
  };
  const near = (a, b, by = 25) => Math.abs(a - b) <= by;

  await t.step("a picture put in", async () => {
    await page.locator("[data-paper]").waitFor();
    await sleep(700);
    await page.keyboard.press("i");
    await panel.getByText(/PNG, JPEG or WebP/).waitFor();
    // Twice as wide as deep.
    await panel.locator("input[type=file]").setInputFiles({ name: "floor.png", mimeType: "image/png", buffer: png(800, 400) });
    const p = await waitFor(kept);
    await t.check("picture: put in, it lies in the middle of the room, whole", p?.x_mm === 0 && p?.y_mm === 1500 && p?.width_mm === 6000 && p?.opacity === 50, JSON.stringify(p));
    const box = await page.locator("[data-picture]").boundingBox();
    const paper = await page.locator("[data-paper]").boundingBox();
    await t.check("picture: it is drawn at that place", near(box.width, paper.width, 2) && near(box.height, paper.width / 2, 2) && near(box.y - paper.y, paper.width / 4, 2), JSON.stringify([box, paper]));
  });

  await t.step("a picture moved", async () => {
    await drag([3000, 3000], [3600, 2400]);
    let p = await waitFor(async () => ((await kept()).x_mm !== 0 ? kept() : null));
    await t.check("picture: dragged, it lies there", near(p?.x_mm, 600) && near(p?.y_mm, 900), JSON.stringify(p));
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    const x = p.x_mm;
    p = await waitFor(async () => ((await kept()).x_mm === x + 20 ? kept() : null));
    await t.check("picture: an arrow moves it 10 mm", !!p, JSON.stringify(await kept()));
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Control+z");
    p = await waitFor(async () => ((await kept()).x_mm === 0 ? kept() : null));
    await t.check("picture: two steps back it lies where it was put", p?.y_mm === 1500, JSON.stringify(await kept()));
    // The drawing itself was not touched.
    await t.check("picture: moving it changes nothing of the drawing", (await page.getByText(/unsaved change/i).count()) === 0);
  });

  await t.step("a picture made to size", async () => {
    await panel.getByRole("button", { name: "Set real size" }).click();
    await drag([1500, 3000], [3000, 3000]);
    const real = panel.getByLabel("Real distance between them");
    // The field is there while the tape is still drawn, and a new one with each step of it.
    await waitFor(async () => near(Number(await real.getAttribute("placeholder")), 1500));
    await real.fill("3000");
    await real.press("Enter");
    const p = await waitFor(async () => ((await kept()).width_mm > 6000 ? kept() : null));
    // Twice the size about the point the measuring began at.
    await t.check("picture: two points and their distance give it its real size", near(p?.width_mm, 12000, 120) && near(p?.x_mm, -1500, 40) && near(p?.y_mm, 0, 40), JSON.stringify(p));
    await t.check("picture: the measuring is over after it", (await panel.getByRole("button", { name: "Set real size" }).getAttribute("aria-pressed")) === "false");
    await panel.getByRole("button", { name: "Fit to room" }).click();
    await t.check("picture: fitted to the room again", await waitFor(async () => (await kept()).width_mm === 6000));
  });

  await t.step("a picture seen through", async () => {
    const slider = panel.getByLabel("Opacity");
    await slider.focus();
    for (let i = 0; i < 10; i++) await page.keyboard.press("ArrowRight");
    const p = await waitFor(async () => ((await kept()).opacity === 60 ? kept() : null));
    await t.check("picture: the slider changes how it is seen through", !!p && p.x_mm === 0, JSON.stringify(await kept()));
    await page.keyboard.press("Escape");
    await t.check("picture: Escape on the slider puts the tool away", await waitFor(async () => (await slider.count()) === 0));
    await page.keyboard.press("i");
    await t.check("picture: ten steps of the slider are one store", p?.version <= 12, String(p?.version));
  });

  await t.step("a file that is none", async () => {
    await panel.locator("input[type=file]").setInputFiles({ name: "floor.png", mimeType: "image/png", buffer: Buffer.from("not a picture at all") });
    const said = page.getByText(/PNG, JPEG or WebP/).last();
    await said.waitFor();
    await t.check("picture: a file that is none is refused, and the one there stays", !!(await kept())?.hash);
  });

  await t.step("the picture out of sight", async () => {
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.getByLabel("Background image").click();
    await t.check("picture: out of sight by its switch", await waitFor(async () => (await page.locator("[data-picture]").count()) === 0));
    await t.check("picture: its tool is put away with it", await waitFor(async () => (await panel.getByLabel("Opacity").count()) === 0));
    await page.keyboard.press("Escape");
    await page.keyboard.press("i");
    await t.check("picture: in sight again with its tool in hand", await waitFor(async () => (await page.locator("[data-picture]").count()) === 1));
  });

  await t.step("the export with and without", async () => {
    const other = await t.open("admin", "/import");
    const link = other.page.getByRole("link", { name: "Export a file" });
    await other.page.getByLabel("Include plan background images").waitFor();
    const size = async () => JSON.stringify(await api.get((await link.getAttribute("href")).replace("/api/v1", ""))).length;
    const full = await size();
    await other.page.getByLabel("Include plan background images").click();
    const less = await size();
    await t.check("picture: the export can leave it out", less < full, `${full} -> ${less}`);
    await other.ctx.close();
  });

  await t.step("the picture taken off", async () => {
    await panel.getByRole("button", { name: "Remove" }).click();
    await t.check("picture: taken off", await waitFor(async () => !(await kept())));
    await panel.getByText(/PNG, JPEG or WebP/).waitFor();
    await t.check("picture: no page errors", page.errors.length === 0, page.errors.join("; "));
  });
}
