// A rack narrower than 1024 px folds its long runs of free units into one row each. A device
// dragged there stays under the pointer, a folded run it is dragged onto opens so that its units
// can be seen, and the unit it is dropped on is the one it was drawn at.
import { device, place, sleep } from "./lib.mjs";

export default async function (t) {
  const { api } = t;
  const { rack } = await place(api);
  const mover = await api.post("/devices", device("mover", { rack_id: rack.id, position_u: 30 }));
  await api.post("/devices", device("bottom", { rack_id: rack.id, position_u: 1 }));

  await t.step("drag over a folded run", async () => {
    const { page } = await t.open("admin", `/racks/${rack.id}`, { ctx: { viewport: { width: 800, height: 1000 } } });
    await page.locator("main h1").first().waitFor();
    await sleep(500);
    const front = page.locator('section[aria-label="Front"]');
    const folds = front.locator(':is([title="Show the empty units"], [data-tip="Show the empty units"])');
    await t.check("rack: free runs fold at 800 px", (await folds.count()) >= 2, `${await folds.count()} folded rows`);
    const plate = front.locator('[role=button]:is([title="mover"], [data-tip="mover"])');
    const badge = front.locator(".mono.pointer-events-none");
    const pb = await plate.boundingBox();
    const x = pb.x + pb.width / 2;
    const y0 = pb.y + pb.height / 2;
    // A unit is 22 px. Two units down crosses the folded run under the plate, a step at a time
    // as a hand moves.
    await page.mouse.move(x, y0);
    await page.mouse.down();
    await page.mouse.move(x, y0 + 10, { steps: 3 });
    await page.mouse.move(x, y0 + 44, { steps: 5 });
    await sleep(200);
    const mid = await plate.boundingBox();
    const midBadge = await badge.innerText().catch(() => "");
    const moved = Math.round(mid.y - pb.y);
    await t.check("rack: a plate dragged 44 px down in a folded rack moves 44 px", Math.abs(moved - 44) <= 4, `plate moved ${moved} px, badge "${midBadge}"`);
    // On down, ten units below where it started.
    await page.mouse.move(x, y0 + 220, { steps: 8 });
    await sleep(200);
    const far = await plate.boundingBox();
    const farBadge = await badge.innerText().catch(() => "");
    const farMoved = Math.round(far.y - pb.y);
    // No folded row lies under the plate: what it covers is units, drawn as units.
    const under = await folds.evaluateAll(
      (els, r) => els.filter((e) => {
        const b = e.getBoundingClientRect();
        return b.bottom > r.y + 1 && b.top < r.y + r.height - 1;
      }).map((e) => e.textContent),
      far,
    );
    await t.check(
      "rack: a plate dragged 220 px down stays under the pointer, over no folded row",
      Math.abs(farMoved - 220) <= 12 && under.length === 0,
      `plate moved ${farMoved} px, badge "${farBadge}", folded rows under it: ${JSON.stringify(under)}`,
    );
    await page.mouse.up();
    await sleep(1200);
    const now = await api.get(`/devices/${mover.id}`);
    await t.check("rack: the device goes to the unit its plate was drawn at", `U${now.position_u}` === farBadge, `badge "${farBadge}", position_u ${now.position_u}`);
  });
}
