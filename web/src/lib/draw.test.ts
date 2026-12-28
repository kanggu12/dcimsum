import { describe, expect, it } from "vitest";
import { alignBoxes, besideGaps, copyNames, follow, gapsIn, gapsOf, gapTo, guidesOf, handleAt, keptIn, holdIn, inWall, layRows, lengthText, nameRun, nextRow, posOfBox, readingOrder, resizeBox, rowLabel, scaleBar, scaleText, snapBox, spread, wallBox, wallSpot } from "./draw";
import { footprint, type Box } from "./floor";

const room: Box = { x: 0, y: 0, w: 12000, d: 9000 };
const size = { w: 600, d: 1200 };
const opts = { size, rotation: 0 as const, gap: 0, aisle: 1200 };
const at = (x: number, y: number, w = 600, d = 1200): Box => ({ x, y, w, d });

describe("names", () => {
  it("counts up and keeps the width of the number", () => {
    expect([0, 1, 9].map((n) => follow("A01", n))).toEqual(["A01", "A02", "A10"]);
    expect([0, 1].map((n) => follow("Spare", n))).toEqual(["Spare", "Spare-2"]);
    // A long asset number is counted exactly, and a long name stays within what is taken.
    expect([0, 1].map((n) => follow("12345678901234567", n))).toEqual(["12345678901234567", "12345678901234568"]);
    expect(follow("x".repeat(100), 1)).toBe("x".repeat(98) + "-2");
    expect(rowLabel("Seoul-datacenter-building-two-third-floor-east-wing-hall-01")).toBe("");
  });

  it("steps over names someone has, whatever their case", () => {
    expect(nameRun("A01", 3, new Set(["a02", "a03"]))).toEqual(["A01", "A04", "A05"]);
  });

  it("reads the row from the name", () => {
    expect(["A01", "R1-07", "row 3 12", "Spare"].map(rowLabel)).toEqual(["A", "R1", "row 3", ""]);
  });

  it("starts the next row", () => {
    expect(nextRow("A12", new Set(["a01", "a12"]))).toBe("B01");
    expect(nextRow("R1-12", new Set())).toBe("R2-01");
    expect(nextRow("Z9", new Set())).toBe("AA1");
    expect(nextRow("rack-a3", new Set())).toBe("rack-b1");
    // B is begun already, so the next row nobody has begun is C.
    expect(nextRow("A12", new Set(["b07"]))).toBe("C01");
    expect(nextRow("Spare", new Set())).toBe("");
    // Rows past Z count on; a word before the number is no row.
    expect(nextRow("Z9", new Set(["aa1"]))).toBe("AB1");
    expect(nextRow("BB3", new Set(["cc1"]))).toBe("DD1");
    for (const word of ["Rack-01", "Alpha-3", "SR-12"]) expect(nextRow(word, new Set())).toBe("");
    expect(copyNames(["Rack-01", "Rack-02"], new Set(["rack-01", "rack-02"]))).toEqual(["Rack-03", "Rack-04"]);
  });

  it("names the copy of a row as the next row, and of one rack as the next rack", () => {
    const taken = new Set(["a01", "a02", "a03"]);
    expect(copyNames(["A02", "A03"], taken)).toEqual(["B02", "B03"]);
    expect(copyNames(["A01"], taken)).toEqual(["A04"]);
    expect(copyNames(["A01", "B01"], new Set(["a01", "b01"]))).toEqual(["A02", "B02"]);
  });

  it("keeps the names of racks put down where nobody has them", () => {
    expect(copyNames(["A01", "A02", "A03"], new Set())).toEqual(["A01", "A02", "A03"]);
    expect(copyNames(["A01", "A02"], new Set(["b01", "a03"]))).toEqual(["A01", "A02"]);
    // One of them taken: the row goes on as a row.
    expect(copyNames(["A01", "A02"], new Set(["a02"]))).toEqual(["B01", "B02"]);
  });
});

describe("rows of racks", () => {
  it("puts one rack where it was clicked", () => {
    const p = layRows({ x: 1500, y: 1800 }, { x: 1510, y: 1790 }, opts, room);
    expect(p).toEqual([{ box: at(1200, 1200), rotation: 0, row: 0, n: 0 }]);
  });

  it("draws as many side by side as the drag is long", () => {
    const p = layRows({ x: 1500, y: 1800 }, { x: 1500 + 9 * 600, y: 1900 }, opts, room);
    expect(p.length).toBe(10);
    expect(p.map((r) => r.box.x)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9].map((i) => 1200 + i * 600));
    expect(new Set(p.map((r) => r.box.y))).toEqual(new Set([1200]));
  });

  it("numbers from where the drag began, also to the left", () => {
    const p = layRows({ x: 3300, y: 1800 }, { x: 2100, y: 1800 }, opts, room);
    expect(p.map((r) => r.box.x)).toEqual([3000, 2400, 1800]);
  });

  it("turns the row when the drag goes down the plan", () => {
    const p = layRows({ x: 1800, y: 1500 }, { x: 1800, y: 3300 }, opts, room);
    expect(p.length).toBe(4);
    expect(p[0]!.rotation).toBe(90);
    expect(p.map((r) => [r.box.w, r.box.d])).toEqual(Array(4).fill([1200, 600]));
    // Each stands against the one before.
    expect(p.map((r) => r.box.y)).toEqual([1200, 1800, 2400, 3000]);
  });

  it("faces every second row to the one before, with an aisle between", () => {
    const p = layRows({ x: 1500, y: 1800 }, { x: 2700, y: 1800 + 2400 * 2 }, opts, room);
    expect(p.length).toBe(9);
    expect([0, 1, 2].map((r) => p.find((x) => x.row === r)!.rotation)).toEqual([0, 180, 0]);
    expect([0, 1, 2].map((r) => p.find((x) => x.row === r)!.box.y)).toEqual([1200, 3600, 6000]);
  });

  it("faces them all one way when they are not to face each other", () => {
    const p = layRows({ x: 1500, y: 1800 }, { x: 2700, y: 6600 }, { ...opts, pair: false }, room);
    expect(new Set(p.map((r) => r.row)).size).toBe(3);
    expect(p.every((r) => r.rotation === 0)).toBe(true);
  });
  it("does not start a second row on a hand that wavers", () => {
    expect(new Set(layRows({ x: 1500, y: 1800 }, { x: 5100, y: 2600 }, opts, room).map((r) => r.row))).toEqual(new Set([0]));
  });

  it("ends at the wall", () => {
    const p = layRows({ x: 10500, y: 1800 }, { x: 14000, y: 1800 }, opts, room);
    expect(p.map((r) => r.box.x)).toEqual([10200, 10800, 11400]);
  });

  it("leaves the space asked for between two", () => {
    expect(layRows({ x: 1500, y: 1800 }, { x: 2900, y: 1800 }, { ...opts, gap: 100 }, room).map((r) => r.box.x)).toEqual([1200, 1900, 2600]);
  });
});

describe("snapping", () => {
  it("sits flush against what is near, else on the grid", () => {
    // 40 mm off the side of a rack that is itself off the grid.
    const s = snapBox(at(1890, 1210), [at(1250, 1200)], room, 300, 60);
    expect([s.dx, s.dy]).toEqual([-40, -10]);
    const g = snapBox(at(5110, 4190), [at(1250, 1200)], room, 300, 60);
    expect([g.dx, g.dy]).toEqual([-10, 10]);
  });

  it("shows a line where two things apart are in line, not where they touch", () => {
    const g = guidesOf(at(1200, 4800), [at(1200, 1200), at(1800, 4800)]);
    expect(g).toContainEqual({ axis: "x", at: 1200, from: 1200, to: 6000 });
    expect(g.filter((l) => l.axis === "y")).toEqual([]);
  });
});

it("snaps to the grid from where it begins", () => {
  // The floor of a plan that is seen turned: its first column of tiles is a part of one.
  const seen = { ...room, gx: 150, gy: 0 };
  expect(snapBox(at(1000, 1000), [], seen, 300, 50)).toMatchObject({ dx: 50, dy: -100 });
});

describe("the room's walls", () => {
  it("hold what is carried past them, and leave the rest where it is", () => {
    expect(holdIn(at(3000, 3000), room)).toEqual({ x: 0, y: 0 });
    expect(keptIn(at(-900, 8500), room)).toEqual(at(0, 7800));
    expect(keptIn(at(11900, -50), room)).toEqual(at(11400, 0));
  });

  it("put what is longer than the room at its corner", () => {
    expect(keptIn(at(2000, 500, 15000, 200), room)).toEqual(at(0, 500, 15000, 200));
  });
});

describe("distances", () => {
  it("measures to the next thing on each side, or to the wall", () => {
    const gaps = gapsOf(at(1200, 1200), [at(1200, 3600), at(3000, 1800), at(9000, 8000)], room);
    expect(Object.fromEntries(gaps.map((g) => [g.side, g.mm]))).toEqual({ left: 1200, right: 1200, top: 1200, bottom: 1200 });
    // The line to the rack on the right stands in what the two share.
    expect(gaps.find((g) => g.side === "right")!.from).toEqual({ x: 1800, y: 2100 });
    // What is beside the wall and what is beside another thing are told apart.
    expect(gaps.filter((g) => g.wall).map((g) => g.side)).toEqual(["left", "top"]);
  });

  it("says how far a thing goes for one of them to be another", () => {
    const gaps = gapsOf(at(1200, 1200), [at(1200, 3600), at(3000, 1800)], room);
    const to = (side: string, mm: number) => gapTo(gaps.find((g) => g.side === side)!, mm);
    expect([to("left", 900), to("right", 900), to("top", 1500), to("bottom", 1500)]).toEqual([{ x: -300, y: 0 }, { x: 300, y: 0 }, { x: 0, y: 300 }, { x: 0, y: -300 }]);
  });

  it("gives nothing where two things touch", () => {
    expect(gapsOf(at(1200, 1200), [at(1800, 1200)], room).map((g) => g.side)).toEqual(["left", "top", "bottom"]);
  });

  it("is told to the millimetre, as it is typed", () => {
    expect([450, 1000, -1250, 12345.4].map(lengthText)).toEqual(["450 mm", "1,000 mm", "1,250 mm", "12,345 mm"]);
  });

  it("has a bar of the scale in round lengths", () => {
    expect([500, 1000, 20000].map(scaleText)).toEqual(["500 mm", "1 m", "20 m"]);
    // A bar of a round length, never longer than it may be and never shorter than two fifths of it.
    expect([0.6, 0.1, 0.04, 0.011].map((s) => scaleBar(s).mm)).toEqual([100, 1000, 2000, 10000]);
    for (let s = 0.001; s < 2; s *= 1.07) expect(scaleBar(s).px > 44 - 1e-6 && scaleBar(s).px <= 110 + 1e-6).toBe(true);
  });
});

describe("walls and sizes", () => {
  it("draws a wall straight, along the longer way, inside the room", () => {
    expect(wallBox({ x: 600, y: 3000 }, { x: 4200, y: 3300 }, 200, room)).toEqual({ x: 600, y: 2900, w: 3600, d: 200 });
    expect(wallBox({ x: 0, y: 600 }, { x: 100, y: 4200 }, 200, room)).toEqual({ x: 0, y: 600, w: 200, d: 3600 });
  });

  it("moves the sides a handle holds and keeps the rest", () => {
    const b = at(1200, 1200, 1800, 900);
    expect(handleAt(b, "se")).toEqual({ x: 3000, y: 2100 });
    expect(resizeBox(b, "se", { x: 3600, y: 2400 }, 100)).toEqual(at(1200, 1200, 2400, 1200));
    expect(resizeBox(b, "w", { x: 600, y: 0 }, 100)).toEqual(at(600, 1200, 2400, 900));
    // Pulled past the far side it stops, instead of turning inside out.
    expect(resizeBox(b, "n", { x: 0, y: 9000 }, 100)).toEqual(at(1200, 2000, 1800, 100));
  });

  it("finds the stored place of a turned thing from the floor it covers", () => {
    const p = posOfBox({ x: 1200, y: 600, w: 1200, d: 600 }, size, 90);
    expect(footprint(p, size)).toEqual({ x: 1200, y: 600, w: 1200, d: 600 });
  });
});

describe("lining up", () => {
  const row = [at(0, 0), at(900, 100), at(3000, 50)];
  it("puts things on one line", () => {
    expect(alignBoxes(row, "top").map((d) => d.y)).toEqual([0, -100, -50]);
    expect(alignBoxes(row, "right").map((d) => d.x)).toEqual([3000, 2100, 0]);
  });

  it("spreads them evenly, or closes them up", () => {
    expect(spread(row).map((d, i) => row[i]!.x + d.x)).toEqual([0, 1500, 3000]);
    expect(spread(row, 0).map((d, i) => row[i]!.x + d.x)).toEqual([0, 600, 1200]);
  });

  it("numbers row by row", () => {
    const two = [at(600, 4000), at(0, 0), at(1200, 4010), at(600, 20), at(0, 4000), at(1200, 0)];
    expect(readingOrder(two, true)).toEqual([1, 3, 5, 4, 0, 2]);
  });

  it("numbers a row that runs down the plan from its top", () => {
    const down = [at(0, 1200, 1200, 600), at(10, 0, 1200, 600), at(0, 600, 1200, 600)];
    expect(readingOrder(down)).toEqual([1, 2, 0]);
  });
});

describe("a door", () => {
  const door = { w: 1200, d: 1200 };
  it("turns into the wall it is held at, as far along it as it is held", () => {
    expect(inWall(at(5000, 7700, 1200, 1200), door, 90, room)).toEqual({ box: at(5000, 7800, 1200, 1200), rotation: 0 });
    expect(inWall(at(200, 3000, 1200, 1200), door, 0, room)).toEqual({ box: at(0, 3000, 1200, 1200), rotation: 90 });
    expect(inWall(at(5000, 100, 1200, 1200), door, 0, room)).toEqual({ box: at(5000, 0, 1200, 1200), rotation: 180 });
    expect(inWall(at(11000, 3000, 1200, 1200), door, 0, room)).toEqual({ box: at(10800, 3000, 1200, 1200), rotation: 270 });
  });
  it("stays as it is turned out on the floor, and in a corner keeps the wall it is in", () => {
    expect(inWall(at(5000, 4000, 1200, 1200), door, 0, room)).toBeNull();
    expect(inWall(at(0, 0, 1200, 1200), door, 90, room)!.rotation).toBe(90);
    expect(inWall(at(0, 0, 1200, 1200), door, 180, room)!.rotation).toBe(180);
  });
  it("goes into a wall drawn inside the room, on the side it is held at", () => {
    const wall = at(2000, 4000, 6000, 150);
    const held = (x: number, y: number) => at(x - 600, y - 600, 1200, 1200);
    expect(inWall(held(5000, 3800), door, 90, room, [wall])).toEqual({ box: at(4400, 2800, 1200, 1200), rotation: 0 });
    expect(inWall(held(5000, 4400), door, 90, room, [wall])).toEqual({ box: at(4400, 4150, 1200, 1200), rotation: 180 });
    // Pressed on the wall itself it keeps the side it has.
    expect(inWall(held(5000, 4020), door, 180, room, [wall])!.rotation).toBe(180);
    expect(inWall(held(5000, 4020), door, 90, room, [wall])!.rotation).toBe(0);
    // It stays within the wall, and a wall it is longer than, or held past the end of, is left alone.
    expect(inWall(held(2100, 4050), door, 0, room, [wall])!.box.x).toBe(2000);
    expect(inWall(held(5000, 4050), door, 0, room, [at(4800, 4000, 600, 150)])).toBeNull();
    expect(inWall(held(9000, 4050), door, 0, room, [wall])).toBeNull();
    // An upright wall, and one with no floor on its left for the door.
    expect(inWall(held(4100, 5000), door, 0, room, [at(4000, 2000, 150, 5000)])).toEqual({ box: at(4150, 4400, 1200, 1200), rotation: 90 });
    expect(inWall(held(850, 5000), door, 270, room, [at(900, 2000, 150, 5000)])!.rotation).toBe(90);
  });
  it("opens the wall it is in", () => {
    const wall = at(2000, 4000, 6000, 150);
    const gaps = gapsIn(wall, [{ box: at(4400, 2800, 1200, 1200), rotation: 0 }, { box: at(7400, 4150, 1200, 1200), rotation: 180 }, { box: at(3000, 1000, 1200, 1200), rotation: 0 }, { box: at(2500, 2800, 1200, 1200), rotation: 90 }]);
    expect(gaps).toEqual([at(4400, 4000, 1200, 150), at(7400, 4000, 600, 150)]);
    expect(besideGaps(wall, gaps)).toEqual([at(2000, 4000, 2400, 150), at(5600, 4000, 1800, 150)]);
    expect(besideGaps(wall, [])).toEqual([wall]);
  });
  it("is put in the nearest free place of a wall", () => {
    const near = { x: 6000, y: 8000 };
    expect(wallSpot(door, near, room, [], 600)).toEqual(at(5400, 7800, 1200, 1200));
    // The place is taken, so it goes beside what is there.
    const beside = wallSpot(door, near, room, [at(5400, 7800, 1200, 1200)], 600)!;
    expect(beside).toMatchObject({ y: 7800 });
    expect(Math.abs(beside.x - 5400)).toBe(1200);
    expect(wallSpot(door, near, room, [room], 600)).toBeNull();
  });
});
