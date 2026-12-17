import { describe, expect, it } from "vitest";
import { fitRack, plateRect, type Mount, type Plate } from "./rackfit";

const dev = (id: number, position_u: number | null, height_u: number, more: Partial<Mount> = {}): Mount => ({
  id,
  position_u,
  height_u,
  face: "front",
  full_depth: true,
  bay: "full",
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
    const fit = drawn(42, [dev(1, 5, 1, { bay: "left" }), dev(2, 5, 1, { bay: "right" })]);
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
      many.push(dev(id++, u + 1, 1, { bay: id % 2 ? "left" : "right", full_depth: false }));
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
});
