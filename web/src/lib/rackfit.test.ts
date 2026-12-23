import { describe, expect, it } from "vitest";
import { blockers, fitRack, freePlace, inWay, keepIn, namesFrom, overlaps, placeAll, plateRect, roomFor, rowPlaces, shifted, standing, type Mount, type Plate } from "./rackfit";
import standingCases from "./standing.cases.json";

const dev = (id: number, position_u: number | null, height_u: number, more: Partial<Mount> = {}): Mount => ({
  id,
  position_u,
  height_u,
  face: "front",
  full_depth: true,
  ...more,
});

// drawn checks the promise of fitRack: every device with a unit is on its own face once, a
// full-depth one also on the other face, and no two drawn rectangles on a face cover each other.
function drawn(height: number, devices: Mount[]) {
  const fit = fitRack(height, devices);
  for (const d of devices) {
    if (d.position_u == null || d.height_u <= 0) {
      expect(fit.unitless).toContain(d.id);
      continue;
    }
    const own = fit[d.face].filter((p) => p.id === d.id);
    expect(own, `device ${d.id} on its face`).toHaveLength(1);
    expect(own[0]!.mounted).toBe(true);
    const back = fit[d.face === "front" ? "rear" : "front"].filter((p) => p.id === d.id);
    expect(back, `device ${d.id} on the other face`).toHaveLength((d.full_depth ?? true) ? 1 : 0);
  }
  for (const face of ["front", "rear"] as const) {
    const rects = fit[face].map((p: Plate) => ({ p, r: plateRect(p, height, 10, 200) }));
    for (let i = 0; i < rects.length; i++) {
      for (let j = i + 1; j < rects.length; j++) {
        const a = rects[i]!.r;
        const b = rects[j]!.r;
        const cover = a.x < b.x + b.w - 1e-9 && b.x < a.x + a.w - 1e-9 && a.y < b.y + b.h - 1e-9 && b.y < a.y + a.h - 1e-9;
        expect(cover, `${face}: ${rects[i]!.p.id} and ${rects[j]!.p.id} drawn on top of each other`).toBe(false);
      }
    }
  }
  return fit;
}

describe("fitRack", () => {
  it("draws a small device whose top unit is inside a bigger one", () => {
    // The earlier tool lost this one: a 1U device at U12 inside a 4U device at U10-13.
    const fit = drawn(42, [dev(1, 10, 4), dev(2, 12, 1)]);
    expect(fit.front.find((p) => p.id === 2)?.overlap).toBe(true);
    expect(fit.front.find((p) => p.id === 1)?.overlap).toBe(true);
  });

  it("puts the highest unit at the top", () => {
    const fit = fitRack(42, [dev(1, 42, 1), dev(2, 1, 2)]);
    expect(plateRect(fit.front.find((p) => p.id === 1)!, 42, 10, 100).y).toBe(0);
    expect(plateRect(fit.front.find((p) => p.id === 2)!, 42, 10, 100)).toEqual({ x: 0, y: 400, w: 100, h: 20 });
  });

  it("keeps half-width devices side by side without calling it an overlap", () => {
    const fit = drawn(42, [dev(1, 5, 1, { bays: 2, bay: 1 }), dev(2, 5, 1, { bays: 2, bay: 2 })]);
    expect(fit.front.every((p) => !p.overlap)).toBe(true);
    expect(plateRect(fit.front.find((p) => p.id === 2)!, 42, 10, 100).x).toBe(50);
  });

  it("lets half-depth devices share a unit from the two faces", () => {
    const fit = drawn(42, [dev(1, 7, 1, { full_depth: false }), dev(2, 7, 1, { full_depth: false, face: "rear" })]);
    expect(fit.front.map((p) => p.id)).toEqual([1]);
    expect(fit.rear.map((p) => p.id)).toEqual([2]);
    expect(fit.free.front.has(7)).toBe(false);
  });

  it("shows a full-depth device from behind and the clash with a device mounted there", () => {
    const fit = drawn(42, [dev(1, 20, 2), dev(2, 21, 1, { face: "rear", full_depth: false })]);
    const back = fit.rear.find((p) => p.id === 1)!;
    expect(back.mounted).toBe(false);
    expect(back.overlap).toBe(true);
  });

  it("lists devices without a unit apart and marks one reaching above the rack", () => {
    const fit = drawn(42, [dev(1, null, 0), dev(2, 5, 0), dev(3, 41, 4)]);
    expect(fit.unitless).toEqual([1, 2]);
    const p = fit.front.find((x) => x.id === 3)!;
    expect(p.above).toBe(true);
    expect(p.top).toBe(42);
  });

  it("draws every device of a crowded rack", () => {
    // A made-up worst case: many devices piled on the same units, of mixed bays and faces.
    const many: Mount[] = [];
    let id = 1;
    for (let u = 1; u <= 40; u += 3) {
      many.push(dev(id++, u, 4));
      many.push(dev(id++, u + 1, 1, { bays: 2, bay: id % 2 ? 1 : 2, full_depth: false }));
      many.push(dev(id++, u + 2, 2, { face: "rear" }));
    }
    const fit = drawn(42, many);
    expect(fit.front.length + fit.rear.length).toBeGreaterThan(many.length);
  });

  it("frees only the units nothing takes", () => {
    const fit = fitRack(10, [dev(1, 1, 2), dev(2, 9, 1, { full_depth: false, face: "rear" })]);
    expect([...fit.free.front].sort((a, b) => a - b)).toEqual([3, 4, 5, 6, 7, 8, 9, 10]);
    expect([...fit.free.rear].sort((a, b) => a - b)).toEqual([3, 4, 5, 6, 7, 8, 10]);
  });

  it("draws the nodes of a chassis beside each other, the first on the right from behind", () => {
    const nodes = [1, 2, 3, 4].map((n) => dev(n, 10, 2, { bays: 4, bay: n }));
    const fit = drawn(42, nodes);
    expect(fit.front.every((p) => !p.overlap)).toBe(true);
    expect(fit.front.find((p) => p.id === 1)).toMatchObject({ x: 0, w: 0.25 });
    expect(fit.rear.find((p) => p.id === 1)).toMatchObject({ x: 0.75, w: 0.25, mounted: false });
  });

  it("shares only the width an overlap covers, and draws over nothing beside it", () => {
    // The two that share bay 4 are halved in it; the other nodes stay as they are.
    const chassis = [1, 2, 3, 4].map((n) => dev(n, 10, 2, { bays: 4, bay: n }));
    let fit = drawn(42, [...chassis, dev(5, 11, 1, { bays: 4, bay: 4 })]);
    expect(fit.front.find((p) => p.id === 3)).toMatchObject({ overlap: false, w: 0.25 });
    expect(fit.front.find((p) => p.id === 5)).toMatchObject({ overlap: true, x: 0.875, w: 0.125 });
    // A wide device over the left half, and a half beside them both: it takes a lane, unmarked.
    fit = drawn(42, [dev(1, 2, 1), dev(2, 1, 2, { bays: 2, bay: 1 }), dev(3, 1, 1, { bays: 2, bay: 2 })]);
    expect(fit.front.find((p) => p.id === 3)!.overlap).toBe(false);
  });

  it("offers the free bays beside a device, as high as it is", () => {
    const fit = fitRack(42, [dev(1, 10, 2, { bays: 4, bay: 2 }), dev(2, 10, 1, { bays: 4, bay: 4 }), dev(3, 20, 1, { bays: 2, bay: 1 })]);
    // Beside the 2U node: bays 1 and 3; bay 4 is half taken by the 1U one, and its other unit is
    // beside no device of one unit.
    expect(fit.openings.front.map((o) => [o.bottom, o.height, o.bays, o.bay])).toEqual([
      [20, 1, 2, 2],
      [10, 2, 4, 1],
      [10, 2, 4, 3],
    ]);
    // What is seen from behind is not a chassis to fill from there.
    expect(fit.openings.rear).toEqual([]);
  });
});

describe("overlaps", () => {
  it("compares parts of the width of different splits", () => {
    const at = (bays: number, bay: number) => dev(bays * 100 + bay, 5, 1, { bays, bay });
    expect(overlaps(at(2, 1), at(4, 2))).toBe(true);
    expect(overlaps(at(2, 1), at(4, 3))).toBe(false);
    expect(overlaps(at(3, 1), at(3, 2))).toBe(false);
    expect(overlaps(at(3, 2), at(2, 2))).toBe(true);
    expect(overlaps(at(1, 1), at(24, 24))).toBe(true);
  });

  it("names what is in the way, and never the device itself", () => {
    const all = [dev(1, 5, 2), dev(2, 7, 1), dev(3, null, 1), dev(4, 5, 0)];
    expect(inWay(all, dev(9, 6, 2)).map((d) => d.id)).toEqual([1, 2]);
    expect(inWay(all, dev(1, 6, 1)).map((d) => d.id)).toEqual([]);
  });
});

describe("freePlace", () => {
  it("looks at both faces for a device that goes through the rack", () => {
    const behind = [dev(1, 1, 1, { face: "rear", full_depth: false })];
    expect(freePlace(42, behind, { height_u: 1, face: "front", full_depth: true })).toEqual({ position_u: 2, bay: 1 });
    expect(freePlace(42, behind, { height_u: 1, face: "front", full_depth: false })).toEqual({ position_u: 1, bay: 1 });
  });

  it("finds the free bay of a unit in use, and nothing in a full rack", () => {
    const half = [dev(1, 1, 1, { bays: 2, bay: 1 }), dev(2, 2, 2)];
    expect(freePlace(3, half, { height_u: 1, face: "front", bays: 2 })).toEqual({ position_u: 1, bay: 2 });
    expect(freePlace(3, half, { height_u: 1, face: "front" })).toBeNull();
    expect(freePlace(3, [], { height_u: 4, face: "front" })).toBeNull();
  });
});

describe("a row of devices", () => {
  it("counts names on from the first, as wide as they were written", () => {
    expect(namesFrom("cn008", 3)).toEqual(["cn008", "cn009", "cn010"]);
    expect(namesFrom("rack2-node9.lab", 2)).toEqual(["rack2-node9.lab", "rack2-node10.lab"]);
    expect(namesFrom("web", 2)).toEqual(["web-01", "web-02"]);
    expect(namesFrom("web", 1)).toEqual(["web"]);
  });

  it("fills the bays of one place before the next", () => {
    const row = rowPlaces({ name: "n1", count: 5, position_u: 1, step: 2, height_u: 2, face: "front", bays: 4 });
    expect(row.map((p) => [p.name, p.position_u, p.bay])).toEqual([
      ["n1", 1, 1],
      ["n2", 1, 2],
      ["n3", 1, 3],
      ["n4", 1, 4],
      ["n5", 3, 1],
    ]);
  });
});

describe("moving devices", () => {
  const all = [dev(1, 5, 2), dev(2, 7, 1), dev(3, 10, 1, { bays: 2, bay: 1 }), dev(4, null, 0)];

  it("moves several together and stops them at the rack's ends", () => {
    expect(shifted(all, { ids: [1, 2], du: 3 }).map((d) => d.position_u)).toEqual([8, 10]);
    expect(shifted(all, { ids: [3], du: 0, bay: 2 })[0]!.bay).toBe(2);
    expect(keepIn(42, all, [1, 2], -9)).toBe(-4);
    expect(keepIn(42, all, [1, 2], 99)).toBe(35);
    // One that reaches above the rack comes down, and goes no higher.
    expect(keepIn(6, [dev(1, 6, 2)], [1], 3)).toBe(0);
    expect(keepIn(6, [dev(1, 6, 2)], [1], -1)).toBe(-1);
    // Into a lower rack it comes down as far as it must; one higher than that rack to its floor.
    expect(keepIn(12, [dev(1, 30, 2)], [1], 0, true)).toBe(-19);
    expect(keepIn(2, [dev(1, 30, 4)], [1], 3, true)).toBe(-29);
  });

  it("names what stays in the way", () => {
    expect(blockers(all, shifted(all, { ids: [1], du: 1 })).map((d) => d.id)).toEqual([2]);
    expect(blockers(all, shifted(all, { ids: [1, 2], du: 1 }))).toEqual([]);
  });

  it("places devices from a unit up, as they stood or one over the other", () => {
    expect(placeAll([dev(1, 5, 2), dev(2, 9, 1)], 20, true).map((d) => d.position_u)).toEqual([20, 24]);
    const loose = [dev(1, null, 2), dev(2, null, 1, { bays: 2 }), dev(3, null, 1, { bays: 2 }), dev(4, null, 1, { bays: 2 }), dev(5, null, 0)];
    expect(placeAll(loose, 20, true).map((d) => [d.position_u, d.bay])).toEqual([
      [20, 1],
      [22, 1],
      [22, 2],
      [23, 1],
      [null, undefined],
    ]);
    // Beside what is in the first units already, from the bay pressed.
    const nodes = [1, 2, 3].map((id) => dev(id, null, 2, { bays: 4 }));
    expect(placeAll(nodes, 5, false, 3).map((d) => [d.position_u, d.bay])).toEqual([
      [5, 3],
      [5, 4],
      [7, 1],
    ]);
  });

  it("finds room for all of them or none", () => {
    expect(roomFor(12, all, [dev(8, 1, 1), dev(9, 4, 1)], true)).toBe(1);
    expect(roomFor(12, all, [dev(8, null, 3)], true)).toBe(1);
    expect(roomFor(12, all, [dev(8, null, 5)], true)).toBeNull();
  });
});

describe("what stands along the rack", () => {
  // The same are in internal/elevation, which draws a rack for paper.
  for (const c of standingCases) {
    it(`goes ${c.what}`, () => expect(standing(c.devices as Parameters<typeof standing>[0]).map((s) => `${s.id} ${s.side} ${s.part + 1}/${s.of}`)).toEqual(c.want));
  }
});
