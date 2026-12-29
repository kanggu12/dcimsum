import { describe, expect, it } from "vitest";
import { aimed, nearer, SOFT, atCorner, byPad, fit, footprint, freeSpot, frontEdge, leftOut, nextRack, rowSpot, snapGroup, toFloor, turnGroup, wheelZoom, zoomAt, tileName, besideOf, clearAlong, doorWord, metres, sizeOf } from "./floor";

const rack = { w: 600, d: 1200 };

describe("floor", () => {
  it("turns a rack about its middle", () => {
    expect(footprint({ x: 0, y: 0, rotation: 0 }, rack)).toEqual({ x: 0, y: 0, w: 600, d: 1200 });
    expect(footprint({ x: 0, y: 0, rotation: 90 }, rack)).toEqual({ x: -300, y: 300, w: 1200, d: 600 });
    expect(footprint({ x: 0, y: 0, rotation: 180 }, rack)).toEqual({ x: 0, y: 0, w: 600, d: 1200 });
  });

  it("zooms faster with Shift and slower with Alt", () => {
    const turn = (more: object) => wheelZoom({ deltaX: 0, deltaY: -100, ctrlKey: false, shiftKey: false, altKey: false, ...more });
    expect(turn({ shiftKey: true })).toBeCloseTo(turn({}) ** 3);
    expect(turn({ altKey: true })).toBeCloseTo(turn({}) ** 0.25);
    // With Shift the wheel may be told as turned sideways.
    expect(turn({ shiftKey: true, deltaX: -100, deltaY: 0 })).toBeCloseTo(turn({ shiftKey: true }));
    expect(turn({ deltaX: -100, deltaY: 0 })).toBe(1);
    // A notch is a step, also with Ctrl held, and never a leap.
    expect(turn({ deltaY: -120 })).toBeLessThan(1.16);
    expect(turn({ deltaY: -120, ctrlKey: true })).toBeLessThan(1.25);
    expect(turn({ deltaY: -2000 })).toBeLessThan(1.5);
    // Fingers that pinch are followed.
    expect(turn({ deltaY: -8, ctrlKey: true })).toBeCloseTo(Math.exp(0.08));
  });

  it("goes to a size by a share of what is left, at any number of frames", () => {
    const run = (ms: number) => {
      const seen = [1];
      for (let i = 0; i < 2000 && seen.at(-1) !== 2; i++) seen.push(nearer(seen.at(-1)!, 2, ms, SOFT));
      return seen;
    };
    const [slow, quick] = [run(33), run(4)];
    expect(slow.at(-1)).toBe(2);
    expect(quick.at(-1)).toBe(2);
    // Never back, never past it, and as far after as many milliseconds.
    for (const l of [slow, quick]) expect(l.every((v, i) => i === 0 || (v > l[i - 1]! && v <= 2))).toBe(true);
    expect(quick[33]!).toBeCloseTo(slow[4]!, 3);
    // More of it while it is on its way adds up, as far as the eye can follow.
    expect(aimed(1, undefined, 1.1, 0.1, 9)).toBeCloseTo(1.1);
    expect(aimed(1.05, 1.1, 1.1, 0.1, 9)).toBeCloseTo(1.21);
    expect(aimed(1, 2.1, 1.5, 0.1, 9)).toBeCloseTo(3);
    expect(aimed(1, 1, 0.5, 0.8, 9)).toBe(0.8);
  });

  it("finds the stored corner for a footprint corner", () => {
    const p = atCorner({ x: 0, y: 0, rotation: 90 }, rack, 600, 600);
    expect(footprint(p, rack)).toMatchObject({ x: 600, y: 600 });
  });

  it("puts the front where the rotation says", () => {
    const b = { x: 0, y: 0, w: 10, d: 20 };
    expect(frontEdge(b, 0)).toEqual([0, 20, 10, 20]);
    expect(frontEdge(b, 90)).toEqual([0, 0, 0, 20]);
    expect(frontEdge(b, 180)).toEqual([0, 0, 10, 0]);
    expect(frontEdge(b, 270)).toEqual([10, 0, 10, 20]);
  });

  it("turns a row as a row", () => {
    // Three racks side by side along x turn into three racks along y, still touching.
    const row = [0, 600, 1200].map((x) => ({ pos: { x, y: 0, rotation: 0 }, size: rack }));
    const out = turnGroup(row).map((p) => footprint(p, rack));
    expect(out.every((b) => b.w === 1200 && b.d === 600)).toBe(true);
    const ys = out.map((b) => b.y).sort((a, b) => a - b);
    expect(ys[1]! - ys[0]!).toBe(600);
    expect(ys[2]! - ys[1]!).toBe(600);
    expect(new Set(out.map((b) => b.x)).size).toBe(1);
    // Four turns bring every rack back.
    let ps = row;
    for (let i = 0; i < 4; i++) ps = turnGroup(ps).map((pos, j) => ({ pos, size: row[j]!.size }));
    expect(ps.map((p) => p.pos)).toEqual(row.map((p) => p.pos));
  });

  it("snaps a group by its lead", () => {
    expect(snapGroup({ pos: { x: 290, y: 610, rotation: 0 }, size: rack }, 300)).toEqual({ dx: 10, dy: -10 });
  });

  it("zooms about the pointer", () => {
    const v = { s: 0.05, tx: 10, ty: 20 };
    const before = toFloor(v, 200, 100);
    const after = toFloor(zoomAt(v, 2, 200, 100), 200, 100);
    expect(after.x).toBeCloseTo(before.x);
    expect(after.y).toBeCloseTo(before.y);
  });

  it("fits a room in the window", () => {
    const v = fit({ x: 0, y: 0, w: 12000, d: 9000 }, 1000, 800, 50);
    expect(v.s).toBeCloseTo(0.075);
    expect(v.tx).toBeCloseTo(50);
  });

  it("finds a free spot near the asked place", () => {
    const room = { x: 0, y: 0, w: 3000, d: 3000 };
    const taken = [{ x: 1200, y: 900, w: 600, d: 1200 }];
    const p = freeSpot(rack, 1500, 1500, room, taken, 300)!;
    const b = footprint(p, rack);
    expect(b.x >= 0 && b.y >= 0 && b.x + b.w <= 3000 && b.y + b.d <= 3000).toBe(true);
    expect(b.x + b.w <= 1200 || b.x >= 1800 || b.y + b.d <= 900 || b.y >= 2100).toBe(true);
    expect(freeSpot(rack, 100, 100, { x: 0, y: 0, w: 500, d: 500 }, [], 300)).toBeNull();
  });
});

describe("where the next thing goes", () => {
  const room = { x: 0, y: 0, w: 14_700, d: 10_200 };

  it("is the free place nearest to the one asked for", () => {
    // Free on the right two steps away, and at the corner of the square of one step round it.
    const at = { x: 6000, y: 4500, w: 600, d: 1200 };
    const p = freeSpot(rack, 6300, 5100, room, [at], 300)!;
    expect([p.x - at.x, p.y - at.y].map(Math.abs).sort((a, b) => a - b)).toEqual([0, 600]);
    // As near on either side, it is the one that is read next.
    expect(p.x).toBe(6600);
  });

  it("is in line with the row before, behind it where there is no room in front", () => {
    const row = { w: 12_000, d: 1200 };
    const aisled = (y: number) => ({ x: 1500, y: y - 1200, w: 12_000, d: 3600 });
    // After rows at 4500 and 6900 the next one in front would stand past the wall.
    const taken = [aisled(4500), aisled(6900)];
    expect(rowSpot(row, 1500, 9300, true, room, taken, 300)).toEqual({ x: 1500, y: 2100, rotation: 0 });
    // Not in a column of its own at the left wall, as the nearest free floor would have it.
    expect(rowSpot(row, 1500, 9300, true, room, [...taken, aisled(2100)], 300)).toBeNull();
    // A row that runs down the plan keeps its place down it.
    expect(rowSpot({ w: 1200, d: 6000 }, 3600, 600, false, room, [{ x: 1200, y: 0, w: 3600, d: 9000 }], 300)).toEqual({ x: 4800, y: 600, rotation: 0 });
  });
});

describe("a trackpad and a wheel", () => {
  const e = (deltaX: number, deltaY: number, wheelDeltaY: number, shiftKey = false) => ({ deltaX, deltaY, wheelDeltaY, shiftKey });
  it("are told apart by what only fingers do", () => {
    // The notch of a wheel, in the pixels of two systems.
    expect(byPad(e(0, 100, -120), true)).toBe(false);
    expect(byPad(e(0, 53, -120), true)).toBe(false);
    expect(byPad(e(0, 8, -120), true)).toBe(true);
    // Fingers on a Mac, and one that goes sideways anywhere.
    expect(byPad(e(0, 7, -21), false)).toBe(true);
    expect(byPad(e(3, 11, -13), false)).toBe(true);
    // Forty pixels and 120 may be either.
    expect(byPad(e(0, 40, -120), true)).toBe(true);
    expect(byPad(e(0, 40, -120), false)).toBe(false);
    // Straight down they look like a fine wheel: what it was before counts.
    expect(byPad(e(0, 11, -13), true)).toBe(true);
    expect(byPad(e(0, 11, -13), false)).toBe(false);
    // The wheel of a mouse with Shift, which some systems turn sideways.
    expect(byPad(e(100, 0, 0, true), false)).toBe(false);
  });
});

describe("a room made smaller", () => {
  it("names what its new walls would leave outside, and not what was outside before", () => {
    const at = (name: string, x: number) => ({ name, box: { x, y: 0, w: 600, d: 1200 } });
    const things = [at("A01", 0), at("A02", 5400), at("A03", 5401), at("A04", 11400), at("Old", 13000)];
    expect(leftOut(things, { w: 12000, d: 9000 }, { w: 6000, d: 9000 })).toEqual(["A04"]);
    expect(leftOut(things, { w: 12000, d: 9000 }, { w: 12000, d: 1000 })).toEqual(["A01", "A02", "A03", "A04"]);
    expect(leftOut(things, { w: 12000, d: 9000 }, { w: 14000, d: 9000 })).toEqual([]);
  });
});

describe("tileName", () => {
  // The columns of a raised floor: letters, then two letters past Z.
  it("names columns as a raised floor marks them", () => {
    expect([0, 1, 25, 26, 27, 51, 52, 701, 702].map(tileName)).toEqual(["A", "B", "Z", "AA", "AB", "AZ", "BA", "ZZ", "AAA"]);
  });
});

describe("the arrows on the plan", () => {
  // Two rows of three, 600 mm racks with an aisle between the rows.
  const racks = ["A01", "A02", "A03", "B01", "B02", "B03"].map((key, i) => ({ key, box: { x: (i % 3) * 600, y: i < 3 ? 0 : 2400, w: 600, d: 1200 } }));

  it("start at the top left", () => {
    expect(nextRack(racks, undefined, [1, 0])).toBe("A01");
    expect(nextRack([], undefined, [1, 0])).toBe(null);
  });

  it("go to the next rack of the row, and across the aisle to the one opposite", () => {
    expect(nextRack(racks, "A01", [1, 0])).toBe("A02");
    expect(nextRack(racks, "A03", [-1, 0])).toBe("A02");
    expect(nextRack(racks, "A02", [0, 1])).toBe("B02");
    expect(nextRack(racks, "B03", [0, -1])).toBe("A03");
  });

  it("stop at the edge", () => {
    expect(nextRack(racks, "A01", [-1, 0])).toBe(null);
    expect(nextRack(racks, "B02", [0, 1])).toBe(null);
  });
});

it("the name of a tray keeps off the racks under it", () => {
  const tray = { x: 0, y: 0, w: 400, d: 20 };
  const floor = { x: 0, y: 0, w: 500, d: 500 };
  expect(clearAlong(tray, 40, 14, [], floor)).toBe(0);
  // A row under its middle and left part: the name is at the right end.
  expect(clearAlong(tray, 40, 14, [{ x: 0, y: 0, w: 300, d: 60 }], floor)).toBe(172);
  expect(clearAlong(tray, 40, 14, [{ x: 100, y: 0, w: 300, d: 60 }], floor)).toBe(-172);
  // Racks all along it: just past its end, where that is still on the floor.
  const row = [{ x: 0, y: 0, w: 400, d: 60 }];
  expect(clearAlong(tray, 40, 14, row, floor)).toBe(228);
  expect(clearAlong(tray, 40, 14, row, { ...floor, w: 400 })).toBe(null);
  expect(clearAlong({ x: 0, y: 0, w: 20, d: 400 }, 40, 14, [{ x: 0, y: 0, w: 60, d: 300 }], floor)).toBe(172);
});

it("a door's name stands between its leaf and the arc, whichever way it is turned", () => {
  const [r, leaf, long, high] = [66, 3, 50, 9];
  // The hinge of each turn, from the middle, and whether the leaf stands or lies.
  const hinges: [number, number, number, boolean][] = [[0, -33, 33, true], [90, -33, -33, false], [180, 33, -33, true], [270, 33, 33, false]];
  for (const [turn, hx, hy, stands] of hinges) {
    const at = doorWord({ w: r, d: r }, turn, leaf, long, high)!;
    // How far the near and the far edges of the name are from the hinge, both ways.
    const [u, v] = [Math.abs(at.x - hx), Math.abs(at.y - hy)];
    expect(u - long / 2 - (stands ? leaf : 0)).toBeGreaterThan(2.5);
    expect(v - high / 2 - (stands ? 0 : leaf)).toBeGreaterThan(2.5);
    expect(Math.hypot(u + long / 2, v + high / 2)).toBeLessThan(r - 2.5);
    // It is on the door's own floor.
    expect(Math.max(Math.abs(at.x), Math.abs(at.y))).toBeLessThan(r / 2);
  }
  expect(doorWord({ w: 50, d: 50 }, 0, leaf, long, high)).toBeNull();
});

// The picture of the plan has the same cases (plandraw_test.go).
it("the words of a probe stand where there is no rack", () => {
  const floor = { x: 0, y: 0, w: 600, d: 400 };
  const probe = { x: 290, y: 190, w: 20, d: 20 };
  const right = { x: 320, y: 0, w: 40, d: 400 };
  const left = { x: 230, y: 0, w: 40, d: 400 };
  expect(besideOf(probe, 50, 26, [], floor)).toEqual({ x: 314, y: 187, w: 50, d: 26 });
  expect(besideOf(probe, 50, 26, [right], floor).x).toBe(236);
  // In an aisle that is narrower than they are they go under it, and with something there over it.
  expect(besideOf(probe, 40, 26, [right, left], floor)).toEqual({ x: 280, y: 212, w: 40, d: 26 });
  expect(besideOf(probe, 40, 26, [right, left, { x: 280, y: 214, w: 40, d: 20 }], floor)).toEqual({ x: 280, y: 162, w: 40, d: 26 });
  // A little longer than the aisle is wide, they cover the least of the racks under it; and to its right where that is as
  // little as anywhere.
  expect(besideOf(probe, 56, 26, [right, left], floor)).toEqual({ x: 272, y: 212, w: 56, d: 26 });
  expect(besideOf(probe, 90, 26, [right, left], floor).x).toBe(314);
  // At the wall, to the other side.
  expect(besideOf({ x: 575, y: 190, w: 20, d: 20 }, 50, 26, [], floor).x).toBe(521);
});

describe("the size of a room", () => {
  it("stays as it is stored while its field says what it said", () => {
    expect(metres(6004)).toBe(6);
    expect(sizeOf(metres(6004), 6004)).toBe(6004);
    expect(sizeOf(metres(6096), 6096)).toBe(6096);
    expect(sizeOf(6.5, 6004)).toBe(6500);
    expect(sizeOf(12)).toBe(12_000);
    expect(sizeOf(null, 6004)).toBe(0);
  });
});
