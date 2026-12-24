import { describe, expect, it } from "vitest";
import { backOf, frontOf } from "./front";

// numbers are the first point of every shape of a path.
const starts = (d: string) => [...d.matchAll(/M(-?[\d.]+) (-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])] as const);
const boxes = (d: string) => [...d.matchAll(/M(-?[\d.]+) (-?[\d.]+)h(-?[\d.]+)v(-?[\d.]+)/g)].map((m) => m.slice(1).map(Number) as [number, number, number, number]);

describe("the front of a device", () => {
  const kinds = ["server", "switch", "storage", "pdu", "ups", "cooling", "sensor", "patch_panel", "other"];
  it("stays inside its plate at every height", () => {
    for (const k of kinds)
      for (const u of [1, 2, 4, 8])
        for (const w of [60, 120, 220]) {
          const h = u * 22 - 1;
          const a = frontOf(k, u, w, h);
          expect(a.cut).not.toBe("");
          for (const [x, y, bw, bh] of boxes(a.cut + a.rim)) {
            expect(x).toBeGreaterThanOrEqual(0);
            expect(y).toBeGreaterThanOrEqual(0);
            expect(bw).toBeGreaterThan(0);
            expect(bh).toBeGreaterThan(0);
            expect(x + bw).toBeLessThanOrEqual(w + 0.6);
            expect(y + bh).toBeLessThanOrEqual(h);
          }
        }
  });
  it("tells the kinds apart", () => {
    const drawn = kinds.map((k) => frontOf(k, 1, 200, 21).cut);
    expect(new Set(drawn).size).toBe(kinds.length);
    // A machine of accelerators is not drawn as a plain server of its height.
    expect(frontOf("server", 2, 200, 43, { gpu: true })).not.toEqual(frontOf("server", 2, 200, 43));
  });
  it("has the outlets the record says", () => {
    expect(starts(frontOf("pdu", 1, 200, 21, { outlets: 12 }).cut)).toHaveLength(12);
    expect(starts(frontOf("pdu", 1, 200, 21).cut)).toHaveLength(8);
  });
  it("is nothing where there is no room for it", () => {
    expect(frontOf("server", 1, 30, 21).cut).toBe("");
    expect(frontOf("server", 1, 200, 6).cut).toBe("");
  });
});

describe("the back of a device", () => {
  it("has two power supplies, inside the plate", () => {
    for (const u of [1, 2, 4]) {
      const w = 220;
      const h = u * 22 - 1;
      const a = backOf("server", u, w, h);
      const supplies = boxes(a.cut);
      expect(supplies).toHaveLength(2);
      for (const [x, y, bw, bh] of supplies) {
        expect(x + bw).toBeLessThanOrEqual(w);
        expect(y + bh).toBeLessThanOrEqual(h);
      }
      for (const [x] of starts(a.cut)) expect(x).toBeGreaterThanOrEqual(0);
    }
    expect(backOf("patch_panel", 1, 220, 21).cut).toBe("");
  });
});
