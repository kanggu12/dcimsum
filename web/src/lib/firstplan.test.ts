import { expect, test } from "vitest";
import { boxOf, firstRacks, fits, MOST_EACH, MOST_ROWS, roomFor } from "./firstplan";
import { overlaps, within } from "./floor";

const all = [
  [1, 1],
  [2, 6],
  [3, 10],
  [MOST_ROWS, MOST_EACH],
] as const;

test("every rack stands inside the room offered for it, clear of the others, on the tiles", () => {
  for (const [rows, each] of all) {
    const r = { rows, each, height: 42 };
    const room = roomFor(r);
    const racks = firstRacks(r, { ...room, tile: 600 });
    expect(racks.length).toBe(rows * each);
    const floor = { x: 0, y: 0, w: room.w, d: room.d };
    expect(racks.every((k) => within(boxOf(k), floor))).toBe(true);
    expect(racks.every((k) => k.x_mm % 600 === 0 && k.y_mm % 600 === 0)).toBe(true);
    // Beside the next in its row and in front of the next row: enough to see all of them clear.
    const boxes = racks.map(boxOf);
    expect(boxes.some((b, i) => boxes.slice(i + 1, i + 1 + each + 1).some((c) => overlaps(b, c)))).toBe(false);
  }
});

test("names run along a row and begin again in the next, and no two are the same", () => {
  const racks = firstRacks({ rows: 2, each: 3, height: 47 }, { w: 20000, d: 20000, tile: 600 });
  expect(racks.map((r) => r.name)).toEqual(["A01", "A02", "A03", "B01", "B02", "B03"]);
  expect(racks.map((r) => r.row_label)).toEqual(["A", "A", "A", "B", "B", "B"]);
  expect(racks.every((r) => r.height_u === 47)).toBe(true);
  const most = firstRacks({ rows: MOST_ROWS, each: MOST_EACH, height: 42 }, { ...roomFor({ rows: MOST_ROWS, each: MOST_EACH, height: 42 }), tile: 600 });
  expect(new Set(most.map((r) => r.name.toLowerCase())).size).toBe(MOST_ROWS * MOST_EACH);
});

test("the racks count on from the name of the first", () => {
  const named = (first: string) => firstRacks({ rows: 2, each: 2, height: 42, first }, { w: 20000, d: 20000, tile: 600 }).map((r) => `${r.row_label}:${r.name}`);
  expect(named("R1-01")).toEqual(["R1:R1-01", "R1:R1-02", "R2:R2-01", "R2:R2-02"]);
  // One that says no row goes on, and no two racks are called the same.
  expect(named("Rack-01")).toEqual(["Rack:Rack-01", "Rack:Rack-02", "Rack:Rack-03", "Rack:Rack-04"]);
  expect(new Set(named("Cage")).size).toBe(4);
  // The number a room begins its rows with is kept in each.
  expect(firstRacks({ rows: 2, each: 2, height: 42, first: "R-101" }, { w: 6000, d: 8000, tile: 600 }).map((r) => r.name)).toEqual(["R-101", "R-102", "S-101", "S-102"]);
  // Emptied, they are named as they are without it.
  expect(named("  ")[0]).toBe("A:A01");
});

test("the fronts of two rows face each other over the aisle between them", () => {
  const racks = firstRacks({ rows: 2, each: 1, height: 42 }, { w: 6000, d: 8000, tile: 600 });
  // At no turn a front faces down the plan, and the second row stands below the first.
  expect(racks.map((r) => r.rotation)).toEqual([0, 180]);
  expect(racks[1]!.y_mm).toBeGreaterThan(racks[0]!.y_mm);
});

test("rows too long or too many for the room are told and not drawn", () => {
  const r = { rows: 2, each: 10, height: 42 };
  expect(fits(r, { w: 5900, d: 9000 })).toBe(false);
  expect(fits(r, { w: 6000, d: 3500 })).toBe(false);
  expect(fits(r, { w: 6000, d: 3600 })).toBe(true);
  expect(firstRacks(r, { w: 5900, d: 9000, tile: 600 })).toEqual([]);
  // Just big enough: against the walls, and still inside.
  expect(firstRacks(r, { w: 6000, d: 3600, tile: 600 }).every((k) => k.x_mm >= 0 && k.x_mm + 600 <= 6000)).toBe(true);
});

test("a room may be made without racks", () => {
  expect(firstRacks({ rows: 0, each: 0, height: 42 }, { w: 9000, d: 9000, tile: 600 })).toEqual([]);
  expect(fits({ rows: 0, each: 6, height: 42 }, { w: 1000, d: 1000 })).toBe(true);
});

test("a first rack without a number begins its row all the same", () => {
  const racks = firstRacks({ rows: 3, each: 3, height: 42, first: "A" }, { w: 9000, d: 12000, tile: 600 });
  expect(racks.map((r) => r.name)).toEqual(["A", "A-2", "A-3", "B", "B-2", "B-3", "C", "C-2", "C-3"]);
  expect(racks.map((r) => r.row_label)).toEqual(["A", "A", "A", "B", "B", "B", "C", "C", "C"]);
});
