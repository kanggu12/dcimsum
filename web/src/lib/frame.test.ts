import { describe, expect, it } from "vitest";
import { footprint } from "./floor";
import { frameOf, nameOfTile, spanOf, tilesOf, type Quarter } from "./frame";

const rack = { w: 600, d: 1200 };
const turns: Quarter[] = [0, 1, 2, 3];
// A deep room whose sides are no whole number of tiles.
const at = (turn: Quarter) => frameOf(18_100, 32_250, 600, turn);

describe("the plan turned", () => {
  it("comes back as it was", () => {
    for (const turn of turns) {
      const f = at(turn);
      for (const rotation of [0, 90, 180, 270]) {
        const p = { x: 1234, y: 5678, rotation };
        expect(f.store(f.see(p, rack), rack)).toEqual(p);
      }
      expect(f.storePoint(f.seePoint({ x: 7, y: 9 }))).toEqual({ x: 7, y: 9 });
    }
  });

  it("turns clockwise: what was at the top is at the right", () => {
    const f = at(1);
    expect(f.room).toMatchObject({ w: 32_250, d: 18_100 });
    // A rack in the top left corner, its front down the plan: in the top right corner, its front to the left.
    const p = f.see({ x: 0, y: 0, rotation: 0 }, rack);
    expect(p.rotation).toBe(90);
    expect(footprint(p, rack)).toEqual({ x: 32_250 - 1200, y: 0, w: 1200, d: 600 });
    // One to the right on the screen is up the stored plan.
    expect(f.away({ x: 10, y: 0 })).toEqual({ x: 0, y: -10 });
    expect(at(3).away({ x: 10, y: 0 })).toEqual({ x: 0, y: 10 });
    expect(at(2).away({ x: 10, y: 0 })).toEqual({ x: -10, y: 0 });
  });

  it("keeps every thing on the floor under it, and on the lines of its tiles", () => {
    for (const turn of turns) {
      const f = at(turn);
      // Its corner is on a corner of the tiles, as it is stored.
      const b = footprint(f.see({ x: 1200, y: 2400, rotation: 0 }, rack), rack);
      expect((b.x - f.room.gx) % 600).toBeCloseTo(0);
      expect((b.y - f.room.gy) % 600).toBeCloseTo(0);
    }
  });

  it("names the tiles as they are marked in the room", () => {
    for (const turn of turns) {
      const f = at(turn);
      // The middle of tile C5 as it is stored.
      const p = f.seePoint({ x: 2.5 * 600, y: 4.5 * 600 });
      const find = (a: typeof f.x, v: number) => {
        for (let i = 0; i < tilesOf(a, 600); i++) {
          const [lo, hi] = spanOf(a, 600, i);
          if (v > lo && v < hi) return nameOfTile(a, i);
        }
      };
      expect([find(f.x, p.x), find(f.y, p.y)].sort()).toEqual(["5", "C"]);
    }
    // The last row is a part of a tile, and is the first at the left once it is turned.
    expect(spanOf(at(1).x, 600, 53)).toEqual([0, 450]);
  });
});
