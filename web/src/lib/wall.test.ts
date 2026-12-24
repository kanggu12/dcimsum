import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { LETTER, linesOf, mostOf, paintOf, sizeOf, slats, slotOf, type WallDevice, type WallRoom, WIDEST } from "./wall";

const device = (o: Partial<WallDevice> = {}): WallDevice => ({ id: 1, name: "a", rack_id: 1, u: 1, h: 1, kind: "server", status: "active", health: "ok", ...o });

describe("slats", () => {
  it("are one for each thing while there is room", () => {
    expect(slats([4, 0, 95, 1], 100)).toEqual([4, 0, 95, 1]);
  });
  it("leave no part without one and come to as many as asked for", () => {
    for (const [parts, most] of [[[1, 5000, 3], 100], [[1, 1, 1, 9997], 60], [[333, 333, 334], 100], [[1, 0, 1, 1], 2]] as [number[], number][]) {
      const s = slats(parts, most);
      parts.forEach((p, i) => expect(s[i]! > 0).toBe(p > 0));
      expect(s.reduce((a, b) => a + b, 0)).toBe(Math.max(most, parts.filter((p) => p > 0).length));
    }
  });
  it("are none where there is no width yet", () => {
    expect(slats([3, 4], 0)).toEqual([0, 0]);
  });
});

describe("the wall", () => {
  const rooms = (n: number, name = (i: number) => String(i % 10)): WallRoom[] => [{ room: { id: 1 } as S["Room"], racks: Array.from({ length: n }, (_, i) => ({ id: i, name: name(i) }) as S["Rack"]) }];
  it("stands in one row while its racks are wide enough to press", () => {
    const s = sizeOf(1350, rooms(20));
    expect(20 * s.w + 19 * s.gap).toBeCloseTo(1350);
    expect(s.w).toBeGreaterThan(50);
    expect(sizeOf(1350, rooms(2)).w).toBe(WIDEST);
    const many = sizeOf(1350, rooms(500));
    expect(many.w).toBeLessThan(20);
    expect((1350 + many.gap) / (many.w + many.gap)).toBeCloseTo(Math.round((1350 + many.gap) / (many.w + many.gap)));
    expect(sizeOf(0, rooms(3)).w).toBe(0);
  });
  it("goes on in a second line between two rows of the room, both as long as they can be", () => {
    const hall = ["A", "B", "C", "D"].flatMap((r) => Array.from({ length: 12 }, (_, i) => ({ name: `${r}${String(i + 1).padStart(2, "0")}` })));
    const ends = (most: number, racks = hall as { name: string; row_label?: string }[]) => linesOf(racks, most).map((l) => `${l[0]!.name}-${l.at(-1)!.name}`);
    expect(ends(48)).toEqual(["A01-D12"]);
    expect(ends(47)).toEqual(["A01-B12", "C01-D12"]);
    expect(ends(20)).toEqual(["A01-A12", "B01-B12", "C01-C12", "D01-D12"]);
    // A row longer than a line is cut in even parts, and one without letters is one row.
    expect(ends(8, hall.slice(0, 12))).toEqual(["A01-A06", "A07-A12"]);
    expect(linesOf(Array.from({ length: 50 }, (_, i) => ({ name: String(i) })), 47).map((l) => l.length)).toEqual([25, 25]);
    // By the row they say they are of, where they do.
    expect(ends(3, [{ name: "x1", row_label: "North" }, { name: "x2", row_label: "north " }, { name: "x3", row_label: "South" }, { name: "x4", row_label: "South" }])).toEqual(["x1-x2", "x3-x4"]);
    const s = sizeOf(1350, [{ room: { id: 1 } as S["Room"], racks: hall.map((r, id) => ({ id, ...r })) as S["Rack"][] }]);
    expect(s.row * s.w + (s.row - 1) * s.gap).toBeCloseTo(1350);
  });
  it("fills the pane with the largest of several rooms, in no more lines than they take", () => {
    const hall = (id: number, n: number): WallRoom => ({ room: { id } as S["Room"], racks: Array.from({ length: n }, (_, i) => ({ id: i, name: `A${10 + i}` }) as S["Rack"]) });
    // 48 and 8: the second goes under the first, which is as wide as the pane.
    const s = sizeOf(1390, [hall(1, 48), hall(2, 8)]);
    expect(48 * s.w + 47 * s.gap).toBeCloseTo(1390);
    expect(s.row).toBe(48);
    // Three of 20: two beside each other and one under them, as before, and wider for it.
    const three = sizeOf(1390, [hall(1, 20), hall(2, 20), hall(3, 20)]);
    expect(2 * (20 * (three.w + three.gap) - three.gap) + 36).toBeLessThanOrEqual(1391);
    expect(three.w).toBeGreaterThan(24);
    // All in one line stay there.
    const one = sizeOf(1390, [hall(1, 12), hall(2, 8)]);
    expect(20 * one.w + 18 * one.gap + 36).toBeLessThanOrEqual(1390);
  });
  it("is wide enough for the names under its racks", () => {
    // Cut to its last two letters A12 is B12; a name as long as a sentence does not stretch it.
    expect(sizeOf(1350, rooms(126, (i) => `A${100 + i}`)).w).toBeGreaterThanOrEqual(4 * LETTER);
    expect(sizeOf(1350, rooms(126, (i) => `building-2-row-a-${i}`)).w).toBeLessThan(7 * LETTER);
  });
  it("puts a device at its units, the first at the foot, and beside the others of its bay", () => {
    expect(slotOf(device({ u: 1, h: 2 }), 42, 60, 6)).toEqual({ x: 0, y: 240, w: 60, h: 10.5 });
    expect(slotOf(device({ u: 42 }), 42, 60, 6).y).toBe(0);
    const four = [1, 2, 3, 4].map((bay) => slotOf(device({ bays: 4, bay }), 42, 58, 6));
    for (let i = 1; i < 4; i++) expect(four[i]!.x).toBe(four[i - 1]!.x + four[i - 1]!.w + 1);
    expect(four[3]!.x + four[3]!.w).toBe(58);
    // One that stands over the top of its rack ends with it.
    expect(slotOf(device({ u: 41, h: 4 }), 42, 60, 6)).toMatchObject({ y: 0, h: 10.5 });
  });
  it("colours a device by what is looked at", () => {
    const w = { low: 15, warm: 32, hot: 40 };
    expect(paintOf(device(), "health", 0, w).key).toBe("ok");
    expect(paintOf(device({ health: "critical" }), "health", 0, w).key).toBe("critical");
    expect(paintOf(device({ health: "warning", status: "staged" }), "health", 0, w).key).toBe("warning");
    expect(paintOf(device({ health: "unknown" }), "health", 0, w).hollow).toBe(true);
    expect(paintOf(device({ status: "planned", health: "unknown" }), "health", 0, w).hollow).toBe(true);
    expect(paintOf(device({ inlet_c: 33 }), "inlet", 0, w).key).toBe("warm");
    expect(paintOf(device(), "busy", 0, w).hollow).toBe(true);
    expect(mostOf([device({ watts: 800, h: 2 }), device({ watts: 300 }), device()])).toBe(400);
    // For each unit: 800 W in two units is as much as 400 W in one.
    expect(paintOf(device({ watts: 800, h: 2 }), "power", 400, w)).toEqual(paintOf(device({ watts: 400 }), "power", 400, w));
  });
});
