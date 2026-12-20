import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import type { Box } from "../../lib/floor";
import { choicesFor, drawRacks, drawThing, firstName, thingLabel, things, type Floor } from "./tools";

const room: Box = { x: 0, y: 0, w: 12000, d: 9000 };
const floor = (solids: Box[] = [], walls: Box[] = []): Floor => ({ room, grid: 300, edges: [...solids, ...walls], walls, solids: [...solids, ...walls], reach: 80, free: false });
const choice = choicesFor([]).rack;

describe("what the next thing is called", () => {
  it("starts an empty room at A01 and a room with racks at its next row", () => {
    expect(firstName("", [], [])).toBe("A01");
    expect(firstName("", ["A01", "A02", "B01"], [])).toBe("C01");
    expect(firstName(" X7 ", ["A01"], [])).toBe("X7");
  });

  it("goes on from what was drawn last, while it stands", () => {
    expect(firstName("", ["A01", "A02"], ["A01", "A02"])).toBe("B01");
    expect(firstName("", ["A01"], ["A01"])).toBe("A02");
    // Undone: A01 is free again, and the room is empty.
    expect(firstName("", [], ["A01"])).toBe("A01");
  });

  it("numbers floor objects after those of their kind", () => {
    expect(thingLabel(null, [], "CRAC-1")).toBe("CRAC-1");
    expect(thingLabel(null, ["CRAC-1", "CRAC-10", "CRAC-9"], "CRAC-1")).toBe("CRAC-11");
    expect(thingLabel(null, ["Old unit"], "CRAC-1")).toBe("");
    expect(thingLabel(" Cold aisle ", [], "")).toBe("Cold aisle");
  });
});

describe("drawing racks", () => {
  it("stands a row on the grid and names it", () => {
    const g = drawRacks(choice, { x: 1520, y: 1790 }, { x: 3300, y: 1800 }, floor(), "A01", []);
    expect(g.racks.map((r) => [r.name, r.box.x, r.box.y])).toEqual([
      ["A01", 1200, 1200],
      ["A02", 1800, 1200],
      ["A03", 2400, 1200],
      ["A04", 3000, 1200],
    ]);
  });

  it("leaves out the rack a column is in the way of, and not its number", () => {
    const g = drawRacks(choice, { x: 1500, y: 1800 }, { x: 3300, y: 1800 }, floor([{ x: 2400, y: 1500, w: 600, d: 600 }]), "A01", []);
    expect(g.racks.map((r) => [r.name, r.box.x])).toEqual([
      ["A01", 1200],
      ["A02", 1800],
      ["A03", 3000],
    ]);
  });

  it("names each row of a block as a row of its own", () => {
    const g = drawRacks(choice, { x: 1500, y: 1800 }, { x: 2100, y: 4300 }, floor(), "A01", []);
    expect(g.racks.map((r) => r.name)).toEqual(["A01", "A02", "B01", "B02"]);
    expect(g.racks.map((r) => r.rotation)).toEqual([0, 0, 180, 180]);
  });

  it("stands the first rack against the wall it is pressed beside", () => {
    // 200 mm from the top wall, where half of the rack would be past it.
    const g = drawRacks(choice, { x: 1500, y: 200 }, { x: 2700, y: 200 }, floor(), "A01", []);
    expect(g.racks.map((r) => [r.name, r.box.x, r.box.y])).toEqual([
      ["A01", 1200, 0],
      ["A02", 1800, 0],
      ["A03", 2400, 0],
    ]);
    // And in a corner, both ways.
    const c = drawRacks(choice, { x: room.w - 100, y: room.d - 100 }, { x: room.w - 100, y: room.d - 100 }, floor(), "A01", []);
    expect(c.racks.map((r) => [r.box.x + r.box.w, r.box.y + r.box.d])).toEqual([[room.w, room.d]]);
  });

  it("draws a row that has no room in red, and makes nothing of it", () => {
    const g = drawRacks(choice, { x: 1500, y: 1800 }, { x: 2100, y: 1800 }, floor([{ x: 900, y: 1200, w: 1800, d: 1200 }]), "A01", []);
    expect(g.over).toBe(true);
    expect(g.racks.length).toBe(2);
    const ok = drawRacks(choice, { x: 6000, y: 1800 }, { x: 6600, y: 1800 }, floor([{ x: 900, y: 1200, w: 1800, d: 1200 }]), "A01", []);
    expect(ok.over).toBe(false);
  });

  it("makes racks that cover the floor they were drawn on", () => {
    const g = drawRacks(choice, { x: 1500, y: 1500 }, { x: 1500, y: 3900 }, floor(), "A01", []);
    const made = things(g, 7, choice);
    expect(made.length).toBe(5);
    // Turned a quarter, a rack 600 by 1200 covers 1200 by 600 about its own middle.
    expect(made[0]).toMatchObject({ entity: "rack", rack: { room_id: 7, name: "A01", row_label: "A", rotation: 90, width_mm: 600, depth_mm: 1200, x_mm: 1200, y_mm: 900 } });
  });
});

describe("drawing the rest", () => {
  const c = choicesFor([] as S["Rack"][]).things;
  it("stay inside the room, drawn past its wall or pressed beside it", () => {
    const inRoom = (b: Box) => b.x >= 0 && b.y >= 0 && b.x + b.w <= room.w && b.y + b.d <= room.d;
    const far = { x: room.w + 4000, y: room.d + 4000 };
    expect(inRoom(drawThing("cooling", c.cooling, { x: 100, y: 100 }, { x: 100, y: 100 }, false, floor(), "").thing!.box)).toBe(true);
    expect(inRoom(drawThing("zone", c.zone, { x: 3000, y: 3000 }, far, true, floor(), "").thing!.box)).toBe(true);
    expect(inRoom(drawThing("wall", c.wall, { x: 3000, y: 3000 }, { x: far.x, y: 3100 }, true, floor(), "").thing!.box)).toBe(true);
    expect(inRoom(drawThing("door", c.door, { x: 3000, y: 3000 }, far, true, { ...floor(), free: true }, "").thing!.box)).toBe(true);
  });

  it("draws a wall along the drag, from the edge of the one it meets", () => {
    const wall = { x: 0, y: 0, w: 200, d: 9000 };
    const g = drawThing("wall", c.wall, { x: 230, y: 3020 }, { x: 4180, y: 3100 }, true, floor([], [wall]), "");
    expect(g.thing!.box).toEqual({ x: 200, y: 2900, w: 4000, d: 200 });
  });

  it("puts a door into a drawn wall that is pressed", () => {
    const wall = { x: 2000, y: 4200, w: 6000, d: 150 };
    const press = { x: 4510, y: 4260 };
    const g = drawThing("door", c.door, press, press, false, floor([], [wall]), "").thing!;
    expect(g.rotation % 180).toBe(0);
    expect([wall.y, wall.y + wall.d]).toContain(g.rotation === 0 ? g.box.y + g.box.d : g.box.y);
  });

  it("points an arrow the way it was drawn, and runs a tray over the racks", () => {
    const pulled = (to: { x: number; y: number }) => drawThing("arrow", c.arrow, { x: 6000, y: 4500 }, to, true, floor(), "").thing!;
    expect([{ x: 9000, y: 4600 }, { x: 5900, y: 7500 }, { x: 3000, y: 4500 }, { x: 6000, y: 1500 }].map((to) => pulled(to).rotation)).toEqual([0, 90, 180, 270]);
    const down = things(drawThing("arrow", c.arrow, { x: 6000, y: 4500 }, { x: 6000, y: 7500 }, true, floor(), ""), 1, choice)[0];
    // Stored before the turn: as long as it was drawn, along x.
    expect(down).toMatchObject({ object: { w_mm: 3000, d_mm: 400, rotation: 90 } });
    const rack = { x: 2400, y: 2400, w: 600, d: 1200 };
    expect(drawThing("tray", c.tray, { x: 1200, y: 3000 }, { x: 6000, y: 3000 }, true, floor([rack]), "").over).toBe(false);
    expect(drawThing("fan", c.fan, { x: 2700, y: 3000 }, { x: 2700, y: 3000 }, false, { ...floor([rack]), free: true }, "").over).toBe(true);
  });

  it("puts a thing down with its usual size when only pressed", () => {
    const g = drawThing("cooling", { ...c.cooling, rotation: 90 }, { x: 6000, y: 3000 }, { x: 6000, y: 3000 }, false, floor(), "CRAC-1");
    expect(g.thing!.box).toMatchObject({ w: 900, d: 1800 });
    expect(things(g, 1, choice)[0]).toMatchObject({ object: { kind: "cooling", label: "CRAC-1", w_mm: 1800, d_mm: 900, rotation: 90 } });
  });

  it("gives an aisle the box of the drag, between the racks on both sides", () => {
    const rows = [
      { x: 1250, y: 1200, w: 3000, d: 1200 },
      { x: 1250, y: 3650, w: 3000, d: 1200 },
    ];
    const g = drawThing("zone", c.zone, { x: 1290, y: 2430 }, { x: 4220, y: 3610 }, true, floor(rows), "Cold aisle");
    expect(g.thing!.box).toEqual({ x: 1250, y: 2400, w: 3000, d: 1250 });
    expect(g.over).toBe(false);
  });

  it("keeps a door square and says when a cabinet is in something's place", () => {
    expect(drawThing("door", c.door, { x: 3000, y: 3000 }, { x: 4200, y: 3300 }, true, floor(), "").thing!.box).toEqual({ x: 3000, y: 3000, w: 1200, d: 1200 });
    expect(drawThing("ups", c.ups, { x: 1500, y: 1500 }, { x: 1500, y: 1500 }, false, floor([{ x: 1200, y: 1200, w: 600, d: 600 }]), "").over).toBe(true);
  });
});
