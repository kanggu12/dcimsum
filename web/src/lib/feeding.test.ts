import { expect, test } from "vitest";
import { feedingOf } from "./feeding";
import { firstRacks, roomFor } from "./firstplan";

const plan = { rows: 2, each: 6, height: 42 };
const room = roomFor(plan);
const racks = firstRacks(plan, { ...room, tile: 600 }).map((r) => ({ ...r, width_mm: r.width_mm!, depth_mm: r.depth_mm! }));

test("each side has a panel and a drop into every rack", () => {
  const feeds = feedingOf(racks, 2, room);
  expect(feeds).toHaveLength(2);
  for (const f of feeds) {
    expect(f.ends).toHaveLength(12);
    // Every end is in a rack, and no two of them in the same place.
    for (const e of f.ends) expect(racks.some((r) => e.x > r.x_mm && e.x < r.x_mm + r.width_mm && e.y > r.y_mm && e.y < r.y_mm + r.depth_mm)).toBe(true);
  }
  expect(new Set(feeds.flatMap((f) => f.ends.map((e) => `${e.x} ${e.y}`))).size).toBe(24);
});

test("the lines run behind the racks and inside the room", () => {
  for (const f of feedingOf(racks, 2, room)) {
    // The rows stand face to face: their backs are at the outside.
    const across = [...f.d.matchAll(/M[\d.]+ ([\d.]+)H/g)].map((m) => Number(m[1])).slice(1);
    expect(across[0]).toBeLessThan(racks[0]!.y_mm);
    expect(across[1]).toBeGreaterThan(racks[6]!.y_mm + racks[6]!.depth_mm);
    for (const y of across) expect(y > 0 && y < room.d).toBe(true);
    expect(f.panel.x + f.panel.w).toBeLessThan(racks[0]!.x_mm);
  }
});

test("a row against the wall, one side, and nothing to feed", () => {
  const tight = racks.slice(0, 6).map((r) => ({ ...r, y_mm: 0, x_mm: r.x_mm - racks[0]!.x_mm }));
  const [f] = feedingOf(tight, 1, room);
  expect(f!.ends).toHaveLength(6);
  expect(f!.panel.w).toBe(0);
  expect(f!.d).not.toMatch(/-/);
  expect(feedingOf([], 2, room)).toEqual([]);
  expect(feedingOf(racks.map((r) => ({ ...r, rotation: 90 })), 2, room)).toEqual([]);
});
