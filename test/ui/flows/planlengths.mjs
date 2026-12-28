// The lengths beside the walls of a plan: that they say how large the room is and how wide its aisles are,
// that they follow what is picked and moved, that nothing lies over them, and that they can be put out of
// sight, on the page and in the picture that is taken along.
import { sleep, waitFor } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const site = await api.post("/sites", { name: "S1" });
  const room = await api.post("/rooms", { site_id: site.id, name: "R1", width_mm: 9000, depth_mm: 7200, tile_mm: 600 });
  // Two rows with an aisle of 1200 mm between them, and a cooling unit that stands in the first.
  const racks = [];
  for (const [row, y] of [["A", 1200], ["B", 3600]])
    for (let i = 0; i < 4; i++) racks.push(await api.post("/racks", { room_id: room.id, name: `${row}0${i + 1}`, row_label: row, x_mm: 1800 + i * 600, y_mm: y, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" }));
  await api.post("/room-objects", { room_id: room.id, kind: "cooling", label: "In-row", x_mm: 1500, y_mm: 1200, w_mm: 300, d_mm: 1200 });
  const { page } = await t.open("admin", `/plan/${room.id}`);
  const numbers = (side, kind) => page.locator(`[data-dims] [data-side=${side}] [data-dim=${kind}] text`).allTextContents();
  const said = async (side, kind) => (await numbers(side, kind)).join(" ");

  await t.step("the room and its rows", async () => {
    await page.locator("[data-dims]").waitFor();
    const got = [await said("foot", "rows"), await said("foot", "whole"), await said("right", "rows"), await said("right", "whole")];
    await t.check("lengths: from wall to wall over the rows and the aisles", got.join(" | ") === "1,500 2,700 4,800 | 9,000 | 1,200 1,200 1,200 1,200 2,400 | 7,200", got.join(" | "));
    // They are drawn as long as they say: against the paper, whose size on the screen is the room's.
    const off = await page.evaluate(() => {
      const box = (el) => el.getBoundingClientRect();
      const paper = box(document.querySelector("[data-paper]"));
      const whole = box(document.querySelector("[data-side=foot] [data-dim=whole] path"));
      const deep = box(document.querySelector("[data-side=right] [data-dim=whole] path"));
      return [whole.left - paper.left, whole.right - paper.right, deep.top - paper.top, deep.bottom - paper.bottom].map((v) => Math.round(Math.abs(v)));
    });
    // Firefox counts the widths of the lines in.
    await t.check("lengths: the lines end at the walls", off.every((v) => v <= 3), off.join());
    // The part that is pointed at is shown on the floor: the aisle between the two rows, from wall to wall.
    await page.locator("[data-side=right] [data-part]").nth(2).hover();
    const shown = await page.evaluate(() => {
      const [paper, band] = ["[data-paper]", "[data-band] rect"].map((s) => document.querySelector(s)?.getBoundingClientRect());
      return band && [band.top - paper.top, band.height, band.width].map((v) => Math.round((v / paper.width) * 9000));
    });
    await t.check("lengths: one that is pointed at shows where it is", !!shown && Math.abs(shown[0] - 2400) < 40 && Math.abs(shown[1] - 1200) < 40 && Math.abs(shown[2] - 9000) < 40, JSON.stringify(shown));
    await page.mouse.move(700, 90);
    await t.check("lengths: and no longer than that", await waitFor(async () => (await page.locator("[data-band]").count()) === 0));
  });

  // apart is which of the numbers and the names of the tiles lie on one another, or under something that floats.
  const apart = () =>
    page.evaluate(() => {
      const all = [...document.querySelectorAll("[data-dims] text, [data-dims] ~ * text, svg[role=img] .mono > text")].filter((e) => e.textContent.trim());
      const names = [...new Set(all)].map((e) => ({ s: e.textContent, r: e.getBoundingClientRect(), dim: !!e.closest("[data-dims]") }));
      const over = [...document.querySelectorAll(".glass")].map((e) => ({ s: "pane", r: e.getBoundingClientRect() })).filter((g) => g.r.width);
      const meet = (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1;
      const out = [];
      names.forEach((a, i) => {
        if (!a.dim) return;
        names.forEach((b, j) => (b.dim ? j > i : true) && i !== j && meet(a.r, b.r) && out.push(`${a.s} on ${b.s}`));
        over.forEach((g) => meet(a.r, g.r) && out.push(`${a.s} under a pane`));
        if (a.r.left < 0 || a.r.right > innerWidth || a.r.bottom > innerHeight) out.push(`${a.s} out of the window`);
      });
      return out;
    });

  await t.step("clear of everything else", async () => {
    for (const [width, height] of [[1440, 900], [1280, 720], [1024, 768], [1920, 1080]]) {
      await page.setViewportSize({ width, height });
      await sleep(500);
      await page.keyboard.press("f");
      // The plan glides to its place, drawn as one picture on the way.
      let bad = [];
      await waitFor(async () => (bad = await apart()).length === 0);
      await t.check(`lengths: nothing lies over them at ${width} x ${height}`, bad.length === 0 && (await numbers("foot", "whole")).length === 1, bad.join(", "));
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    await sleep(500);
    await page.keyboard.press("f");
    await sleep(400);
  });

  await t.step("of what is picked", async () => {
    await page.locator(`[data-key="rack:${racks[5].id}"]`).click();
    const at = async () => `${await said("foot", "picked")} | ${await said("right", "picked")}`;
    const ok = await waitFor(async () => (await at()) === "2,400 600 6,000 | 3,600 1,200 2,400");
    await t.check("lengths: a rack that is picked has its place on them", ok, await at());
    await t.check("lengths: and those of the rows give way to it", (await numbers("foot", "rows")).length === 0 && (await said("foot", "whole")) === "9,000");
    await page.keyboard.press("Escape");
    await t.check("lengths: let go, the rows are back", await waitFor(async () => (await said("foot", "rows")) === "1,500 2,700 4,800"), await said("foot", "rows"));
  });

  await t.step("turned with the plan", async () => {
    await page.keyboard.press("Shift+R");
    const ok = await waitFor(async () => (await said("foot", "whole")) === "7,200" && (await said("right", "rows")) === "1,500 2,700 4,800");
    await t.check("lengths: a plan turned a quarter has them turned with it", ok && (await said("foot", "rows")) === "2,400 1,200 1,200 1,200 1,200", `${await said("foot", "rows")} | ${await said("right", "rows")}`);
    for (let i = 0; i < 3; i++) await page.keyboard.press("Shift+R");
    await waitFor(async () => (await said("foot", "whole")) === "9,000");
  });

  await t.step("while a rack is moved", async () => {
    await page.keyboard.press("e");
    await sleep(700);
    const b = await page.locator(`[data-key="rack:${racks[7].id}"]`).boundingBox();
    const paper = await page.locator("[data-paper]").boundingBox();
    const tile = (paper.width / 9000) * 600;
    const [x, y] = [b.x + b.width / 2, b.y + b.height * 0.7];
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + tile, y, { steps: 6 });
    await page.mouse.move(x + 2 * tile, y, { steps: 6 });
    const held = await said("foot", "picked");
    await page.mouse.up();
    await t.check("lengths: they follow it under the hand", held === "4,800 600 3,600", held);
    // The floor to what stands beside it is told by the thing itself, and that to a wall by the lines alone.
    const gaps = () => page.locator("[data-marks] [data-gap]").evaluateAll((all) => all.map((g) => `${g.dataset.gap} ${g.textContent}`).join());
    await t.check("lengths: the floor beside it, and to no wall a second time", await waitFor(async () => (await gaps()) === "left 1,200 mm"), await gaps());
  });

  await t.step("a distance that is typed", async () => {
    const field = page.getByRole("textbox", { name: "Distance (mm)" });
    const note = page.locator("[data-gap=left] .pl-note");
    const at = await note.boundingBox();
    await note.click();
    await field.waitFor();
    const box = await field.boundingBox();
    const middle = (b) => b.x + b.width / 2;
    await t.check("lengths: a press on it asks for another, where it is written", (await field.inputValue()) === "1200" && Math.abs(middle(box) - middle(at)) < 2, `${await field.inputValue()} at ${middle(box)}, ${middle(at)}`);
    await page.keyboard.type("900");
    await page.keyboard.press("Enter");
    await t.check("lengths: the rack goes there", await waitFor(async () => (await said("foot", "picked")) === "4,500 600 3,900"), await said("foot", "picked"));
    await t.check("lengths: and the field is gone", (await field.count()) === 0);
    await note.click();
    await page.keyboard.type("50");
    await page.keyboard.press("Escape");
    await t.check("lengths: Escape leaves it as it was, and still picked", (await field.count()) === 0 && (await said("foot", "picked")) === "4,500 600 3,900", await said("foot", "picked"));
    await page.keyboard.press("Control+z");
    await t.check("lengths: it is undone as any other move", await waitFor(async () => (await said("foot", "picked")) === "4,800 600 3,600"), await said("foot", "picked"));
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Escape");
  });

  await t.step("put out of sight", async () => {
    await page.goto(`${t.base}/plan/${room.id}`);
    await page.locator("[data-dims]").waitFor();
    // Where it comes to rest: a slow browser is still on its way there.
    let paper = null;
    await waitFor(async () => {
      const was = JSON.stringify(paper);
      await sleep(250);
      return JSON.stringify((paper = await page.locator("[data-paper]").boundingBox())) === was;
    });
    const svg = async (hide) => String(await page.evaluate(async (u) => (await fetch(u)).text(), `${t.base}/api/v1/rooms/${room.id}/plan.svg${hide}`));
    const whole = await svg("");
    await t.check("lengths: the picture taken along has them", />9,000</.test(whole) && />2,700</.test(whole) && />Dimensions \(mm\)</.test(whole));
    await page.getByRole("button", { name: "Show", exact: true }).click();
    await page.getByLabel("Dimensions (mm)").click();
    await page.keyboard.press("Escape");
    await t.check("lengths: switched off they are gone", await waitFor(async () => (await page.locator("[data-dims]").count()) === 0));
    const still = await page.locator("[data-paper]").boundingBox();
    await t.check("lengths: and the plan stays where it was", Math.abs(still.x - paper.x) < 1 && Math.abs(still.width - paper.width) < 1, JSON.stringify([paper, still]));
    await page.getByRole("button", { name: "Export", exact: true }).click();
    const [asked] = await Promise.all([page.waitForRequest((r) => r.url().includes("plan.svg")), page.getByRole("button", { name: "Image (SVG)" }).click()]);
    await t.check("lengths: nor are they in the picture then", asked.url().includes("hide=dims") && !/>9,000</.test(await svg("?hide=dims")), asked.url());
    await page.reload();
    await page.locator("[data-paper]").waitFor();
    await sleep(500);
    await t.check("lengths: they stay so on the next visit", (await page.locator("[data-dims]").count()) === 0 && (await page.getByRole("button", { name: "1 hidden" }).count()) === 1);
  });

  // The plain drawing of a room in 3D can be read back (Chromium and Firefox, which have no graphics card here).
  await t.step("in 3D", async () => {
    await page.getByRole("button", { name: "3D", exact: true }).click();
    const canvas = page.locator("canvas[data-plain]");
    await canvas.waitFor();
    await sleep(1500);
    const read = () =>
      canvas.evaluate((c) => {
        const d = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
        let n = 0;
        for (let i = 3; i < d.length; i += 4) if (d[i] > 40) n++;
        return n;
      });
    const without = await read();
    await page.getByRole("button", { name: "1 hidden" }).click();
    await page.getByLabel("Dimensions (mm)").click();
    await page.keyboard.press("Escape");
    await sleep(500);
    const more = (await read()) - without;
    await t.check("lengths: they lie outside the walls of the room in 3D", more > 1500, `${more} more points drawn`);
  });

  // On a phone there is room for one line at each side.
  await t.step("on a phone", async () => {
    const { page: small } = await t.open("admin", `/plan/${room.id}`, { ctx: { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: t.browser !== "firefox" } });
    await small.locator("[data-dims]").waitFor();
    await sleep(500);
    const got = await small.evaluate(() => [...document.querySelectorAll("[data-dims] text")].map((e) => [e.textContent, e.getBoundingClientRect().right <= innerWidth]));
    await t.check("lengths: on a phone the room's own two, inside the window", got.length === 2 && got.every(([, inside]) => inside) && got.map(([s]) => s).join() === "9,000,7,200", JSON.stringify(got));
    await t.check("lengths: no page errors", page.errors.length + small.errors.length === 0, [...page.errors, ...small.errors].join("; "));
  });
}
