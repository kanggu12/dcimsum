import { describe, expect, it } from "vitest";
import { dealt } from "./columns";

const spread = (all: number[][], tall: number[]) => {
  const h = all.map((c) => c.reduce((a, i) => a + tall[i]! + 16, 0));
  return Math.max(...h) - Math.min(...h);
};
const byLines = (lines: number[]) => lines.map((n) => 65 + 30 * n);

describe("dealt", () => {
  // The tiles of the settings, by their lines: general, collection, power, consoles, limits, keeping, backup, sign-in.
  const tall = byLines([2, 11, 3, 3, 15, 9, 5, 1]);

  it("keeps the order where that comes out even", () => {
    const three = dealt(tall, 3);
    expect(three).toEqual([[0, 1, 2], [3, 4], [5, 6, 7]]);
    expect(spread(three, tall)).toBeLessThanOrEqual(60);
  });

  it("leaves no hole with the servers of an installation of three", () => {
    const more = byLines([2, 11, 3, 3, 15, 9, 5, 1, 3]);
    for (const n of [2, 3]) {
      const all = dealt(more, n);
      expect(spread(all, more)).toBeLessThanOrEqual(60);
      // Each column reads down in the order of the tiles, the first tile at the top left.
      for (const c of all) expect(c).toEqual([...c].sort((a, b) => a - b));
      expect(all[0]![0]).toBe(0);
    }
  });

  it("holds every tile once, whatever the columns", () => {
    for (const n of [1, 2, 3]) expect(dealt(tall, n).flat().sort((a, b) => a - b)).toEqual(tall.map((_, i) => i));
    expect(dealt([], 3)).toEqual([[], [], []]);
    expect(dealt([100], 3)).toEqual([[0], [], []]);
  });
});
