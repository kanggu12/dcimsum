import { describe, expect, it } from "vitest";
import { rowOf, type Standing } from "./row";

// rack is one of 600 by 1200 mm at a corner of the plan.
let next = 1;
const rack = (name: string, x: number, y: number, extra: Partial<Standing> = {}): Standing => ({ id: next++, name, x_mm: x, y_mm: y, width_mm: 600, depth_mm: 1200, rotation: 0, ...extra });
const names = (racks: Standing[], of: string) => rowOf(racks, racks.find((r) => r.name === of)!.id).map((r) => r.name);

describe("rowOf", () => {
  it("orders a row as it stands on the plan, not by its names", () => {
    const racks = [rack("A01", 1800, 600), rack("A02", 1200, 600), rack("A03", 600, 600), rack("B01", 600, 3600)];
    expect(names(racks, "A02")).toEqual(["A03", "A02", "A01"]);
    expect(names(racks, "B01")).toEqual(["B01"]);
  });

  it("tells the rows of a hall whose names all begin alike by the line they stand in", () => {
    const racks = [rack("R01", 600, 600), rack("R02", 1200, 600), rack("R03", 600, 3600), rack("R04", 1200, 3700)];
    expect(names(racks, "R01")).toEqual(["R01", "R02"]);
    // A hundred millimeters out of line is in line.
    expect(names(racks, "R03")).toEqual(["R03", "R04"]);
  });

  it("tells two rows in one line by their names", () => {
    const racks = [rack("A1", 600, 600), rack("A2", 1200, 600), rack("B1", 3000, 600), rack("B2", 3600, 600)];
    expect(names(racks, "B2")).toEqual(["B1", "B2"]);
  });

  it("takes names without a number by the line alone", () => {
    const racks = [rack("db-east", 1200, 600), rack("db-west", 600, 600), rack("spare", 600, 4800)];
    expect(names(racks, "db-west")).toEqual(["db-west", "db-east"]);
  });

  it("follows a row down the plan, whether its racks are turned or not", () => {
    // Turned, a rack keeps its middle: 600 by 1200 at (300, 900) covers (0, 1200) to (1200, 1800).
    const turned = [rack("C2", 300, 1500, { rotation: 90 }), rack("C1", 300, 900, { rotation: 90 }), rack("C3", 300, 2100, { rotation: 270 })];
    expect(names(turned, "C1")).toEqual(["C1", "C2", "C3"]);
    const straight = [rack("D2", 600, 2400), rack("D1", 600, 600)];
    expect(names(straight, "D1")).toEqual(["D1", "D2"]);
  });

  it("goes by the row a rack says it is in, line after line", () => {
    const row = { row_label: "Cold aisle 1" };
    const racks = [rack("n4", 1200, 3000, row), rack("n1", 600, 600, row), rack("n3", 600, 3000, { row_label: "cold aisle 1 " }), rack("n2", 1200, 600, row), rack("n5", 1800, 600)];
    expect(names(racks, "n3")).toEqual(["n1", "n2", "n3", "n4"]);
    // One that says nothing is not of a row that has a name.
    expect(names(racks, "n5")).toEqual(["n5"]);
  });

  it("is empty for a rack that is not there", () => {
    expect(rowOf([rack("A1", 0, 0)], -1)).toEqual([]);
  });
});
