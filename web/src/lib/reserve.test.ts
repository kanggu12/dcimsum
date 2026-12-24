import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { blockers, freePlace, type Mount } from "./rackfit";
import { daysOn, fillOf, isKept, keptBlocks, keptMount, ofRack, reserveFound, restOf, spanOf, type Found, type Kept, type Wish } from "./reserve";

const kept = (more: Partial<Kept> = {}): Kept =>
  ({ id: 7, rack_id: 1, name: "Render farm", position_u: 5, height_u: 8, face: "front", full_depth: true, devices: 4, device_u: 2, device_bays: 1, device_name: "render01", kind: "server", manufacturer: "Example", model: "EX-2200", power_w: 3200, weight_kg: 100, until: null, note: "", kept_by: "Media", ...more }) as Kept;
const device = (id: number, position_u: number, height_u = 1, more: Partial<Mount> = {}): Mount => ({ id, position_u, height_u, face: "front", ...more });

describe("the units of a reservation", () => {
  it("are one block where no device is in them", () => {
    expect(keptBlocks(kept(), [device(1, 3, 2), device(2, 13)], "front")).toEqual([{ bottom: 5, top: 12 }]);
    expect(keptBlocks(kept(), [], "rear")).toEqual([{ bottom: 5, top: 12 }]);
  });
  it("are drawn over and under a device that somebody put there all the same", () => {
    expect(keptBlocks(kept(), [device(1, 7, 2)], "front")).toEqual([
      { bottom: 5, top: 6 },
      { bottom: 9, top: 12 },
    ]);
    // Seen from behind, the far end of that device is in them as well; a shallow one is not.
    expect(keptBlocks(kept(), [device(1, 7, 2)], "rear")).toHaveLength(2);
    expect(keptBlocks(kept(), [device(1, 7, 2, { full_depth: false })], "rear")).toHaveLength(1);
  });
  it("are on one face alone when only that is reserved", () => {
    const rear = kept({ full_depth: false, face: "rear" });
    expect(keptBlocks(rear, [], "front")).toEqual([]);
    expect(keptBlocks(rear, [], "rear")).toHaveLength(1);
  });
  it("are in the way of a new device, and its place is found beside them", () => {
    const all = [keptMount(kept({ position_u: 1, height_u: 4 }))];
    expect(freePlace(42, all, { height_u: 2, face: "front" })).toEqual({ position_u: 5, bay: 1 });
    const [way] = blockers(all, [device(1, 4)]);
    expect(way && isKept(way)).toBe(true);
    expect(way?.name).toBe("Render farm");
    // What is not there yet is below zero as well, and is no reservation.
    expect(isKept({ id: -1_000_001 })).toBe(false);
  });
  it("are written as people say them", () => {
    expect(spanOf(kept())).toBe("U5-U12");
    expect(spanOf(kept({ height_u: 1 }))).toBe("U5");
    expect(ofRack([kept({ id: 1, position_u: 20 }), kept({ id: 2, rack_id: 2 }), kept({ id: 3, position_u: 2 })], 1).map((r) => r.id)).toEqual([3, 1]);
  });
});

describe("the form for its devices", () => {
  it("has their names, their shape and what each weighs", () => {
    expect(fillOf(kept())).toMatchObject({ reservation: 7, name: "render01", count: 4, height: 2, weight: 25, start: 5, model: "EX-2200", deep: true });
  });
  it("is for one device as high as the units where nothing is said of them", () => {
    expect(fillOf(kept({ devices: 0, device_u: 0, weight_kg: null }))).toMatchObject({ count: 1, height: 8, weight: null });
    // Four in eight units, of which nobody said how high they are.
    expect(fillOf(kept({ device_u: 0 }))).toMatchObject({ count: 4, height: 2 });
  });
});

describe("reserving what was found", () => {
  const level = (adds: number) => ({ limit: null, now: 0, held: 0, adds, after: adds, left: null, unknown: 0 });
  const rack = (id: number, runs: [number, number, number][]): Found =>
    ({
      rack_id: id,
      devices: runs.reduce((n, [, , d]) => n + d, 0),
      runs: runs.map(([position_u, height_u, devices]) => ({ position_u, height_u, devices })),
      places: runs.flatMap(([from, , n]) => Array.from({ length: n }, (_, i) => ({ position_u: from + 2 * i, height_u: 2, bay: 1, bays: 1 }))),
      power: level(800 * runs.reduce((n, [, , d]) => n + d, 0)),
      weight: level(25 * runs.reduce((n, [, , d]) => n + d, 0)),
    }) as unknown as Found;
  const wish = { count: 5, height_u: 2, face: "front", full_depth: true, bays: 1, manufacturer: "Example", model: "EX-2200", kind: "server" } as unknown as Wish;
  const held = { name: "", kept_by: " Media ", until: "2031-01-10", note: "", first: "cn098" };

  it("is a reservation for each run, with its part of the power and the names counted on", () => {
    const all = reserveFound([rack(1, [[1, 4, 2], [9, 2, 1]]), rack(2, [[3, 4, 2]])], wish, held);
    expect(all.map((r) => [r.rack_id, r.position_u, r.height_u, r.devices, r.device_u, r.device_name, r.power_w, r.weight_kg])).toEqual([
      [1, 1, 4, 2, 2, "cn098", 1600, 50],
      [1, 9, 2, 1, 2, "cn100", 800, 25],
      [2, 3, 4, 2, 2, "cn101", 1600, 50],
    ]);
    // Without a name of its own it is called after its devices, the same in every rack.
    expect(new Set(all.map((r) => r.name))).toEqual(new Set(["cn098 - cn102"]));
    expect(all[0]).toMatchObject({ until: "2031-01-10", kept_by: "Media", model: "EX-2200" } satisfies Partial<S["RackReservationInput"]>);
  });
  it("says no height for devices of several", () => {
    const mixed = rack(1, [[1, 5, 2]]);
    mixed.places = [
      { position_u: 1, height_u: 4, bay: 1, bays: 1 },
      { position_u: 5, height_u: 1, bay: 1, bays: 1 },
    ];
    expect(reserveFound([mixed], wish, { ...held, first: "", name: "Batch", until: "" })[0]).toMatchObject({ device_u: 0, devices: 2, name: "Batch", device_name: "", until: null });
  });
});

it("leaves out the units at the ends of a reservation that something fills", () => {
  const kept = [{ id: 1, position_u: 5, height_u: 8 }, { id: 2, position_u: 20, height_u: 2 }] as Kept[];
  const rest = (comes: [number | null, number][]) => restOf(kept, comes.map(([position_u, height_u]) => ({ position_u, height_u }))).map((k) => [k.id, k.position_u, k.height_u]);
  expect(rest([[5, 2], [7, 2]])).toEqual([[1, 9, 4], [2, 20, 2]]);
  expect(rest([[5, 8], [21, 1], [null, 40]])).toEqual([[2, 20, 1]]);
  // One in the middle leaves it as long as it is.
  expect(rest([[8, 1]])).toEqual([[1, 5, 8], [2, 20, 2]]);
});

it("counts days over the end of a month and of a year", () => {
  expect(daysOn("2026-12-24", 14)).toBe("2027-01-07");
  expect(daysOn("2028-02-28", 1)).toBe("2028-02-29");
});
