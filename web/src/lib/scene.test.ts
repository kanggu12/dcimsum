import { describe, expect, it } from "vitest";
import { backToFront, inside, lens, type Block, type ViewOf } from "./scene";

const view: ViewOf = { W: 10000, D: 8000, k: 0.1, yaw: 0, pitch: 0, cx: 500, cy: 400, ox: 500, oy: 400, eye: 2000 };

// A small generator with a seed, so that a failure comes back the same.
function random(seed: number) {
  let s = seed;
  return () => {
    s = (s * 1103515245 + 12345) % 2147483648;
    return s / 2147483648;
  };
}

describe("lens", () => {
  it("looks straight down at the plan as it is drawn", () => {
    const l = lens(view);
    expect(l.line([0, 0, 0], [10000, 8000, 0])).toEqual([0, 0, 1000, 800]);
    expect(l.at.x).toBeCloseTo(5000);
    expect(l.at.y).toBeCloseTo(4000);
    expect(l.at.z).toBeCloseTo(20000);
  });

  it("turns the floor clockwise, and tips its far edge away", () => {
    // A quarter turn: what was at the top of the plan is at the right.
    const [x, y] = lens({ ...view, yaw: 90 }).line([5000, 0, 0], [5000, 4000, 0])!;
    expect(x).toBeCloseTo(900);
    expect(y).toBeCloseTo(400);
    // Tipped: the near edge (the bottom of the plan) is drawn wider than the far one.
    const l = lens({ ...view, pitch: 50 });
    const far = l.line([0, 0, 0], [10000, 0, 0])!;
    const close = l.line([0, 8000, 0], [10000, 8000, 0])!;
    expect(close[2]! - close[0]!).toBeGreaterThan(far[2]! - far[0]!);
    // And what stands up goes up the frame.
    const up = l.line([5000, 4000, 0], [5000, 4000, 2000])!;
    expect(up[3]).toBeLessThan(up[1]!);
  });

  it("finds the eye: a line from it to any point is drawn as that point", () => {
    const l = lens({ ...view, yaw: -33, pitch: 57, cx: 560, cy: 470 });
    const p = [2300, 6100, 900] as const;
    const mid = [0, 1, 2].map((i) => p[i]! + ([l.at.x, l.at.y, l.at.z][i]! - p[i]!) * 0.4) as [number, number, number];
    const [x0, y0, x1, y1] = l.line(p, mid)!;
    expect(x1).toBeCloseTo(x0!, 6);
    expect(y1).toBeCloseTo(y0!, 6);
  });

  it("finds what point of the room is under a point of the frame", () => {
    const l = lens({ ...view, yaw: -33, pitch: 57, cx: 560, cy: 470 });
    for (const p of [[2300, 6100, 0], [8000, 1200, 2000]] as const) {
      const at = l.spot(p)!;
      const back = l.under(at.x, at.y, p[2])!;
      p.forEach((v, i) => expect(back[i]).toBeCloseTo(v, 4));
    }
    // Moved by so many pixels, a point is drawn as many times by farther on.
    const at = l.spot([2300, 6100, 900])!;
    const moved = lens({ ...view, yaw: -33, pitch: 57, cx: 570, cy: 465 }).spot([2300, 6100, 900])!;
    expect(moved.x - at.x).toBeCloseTo(10 * at.by);
    expect(moved.y - at.y).toBeCloseTo(-5 * at.by);
    // Over the horizon there is no floor.
    expect(lens({ ...view, pitch: 72 }).under(500, -5000, 0)).toBeNull();
  });

  it("cuts off what is behind the eye", () => {
    // Zoomed far in and looking low, the floor's near half is behind the eye.
    const l = lens({ ...view, k: 2, pitch: 72 });
    const floor = l.poly([
      [0, 0, 0],
      [10000, 0, 0],
      [10000, 8000, 0],
      [0, 8000, 0],
    ])!;
    expect(floor.every(Number.isFinite)).toBe(true);
    expect(l.line([5000, 7900, 0], [5000, 8000, 0])).toBeNull();
  });
});

describe("backToFront", () => {
  // hides is whether the line from the eye to a point of b passes over a's footprint first.
  const hides = (a: Block, b: Block, eye: { x: number; y: number }, u: number, v: number) => {
    const px = b.x0 + (b.x1 - b.x0) * u;
    const py = b.y0 + (b.y1 - b.y0) * v;
    let t0 = 0;
    let t1 = 1;
    for (const [from, to, lo, hi] of [
      [eye.x, px, a.x0, a.x1],
      [eye.y, py, a.y0, a.y1],
    ] as const) {
      const d = to - from;
      if (Math.abs(d) < 1e-9) {
        if (from <= lo || from >= hi) return false;
        continue;
      }
      const s = (lo - from) / d;
      const e = (hi - from) / d;
      t0 = Math.max(t0, Math.min(s, e));
      t1 = Math.min(t1, Math.max(s, e));
    }
    return t1 - t0 > 1e-6;
  };

  it("draws each box after every box it hides, for rooms set out at random", () => {
    const r = random(7);
    for (let round = 0; round < 60; round++) {
      // Boxes of very different shapes (racks, walls) that do not overlap.
      const boxes: Block[] = [];
      for (let tries = 0; tries < 200 && boxes.length < 25; tries++) {
        const long = r() < 0.3;
        const w = long ? 4000 * r() + 500 : 600;
        const d = long ? 100 : 1200;
        const turn = r() < 0.5;
        const x0 = r() * 12000;
        const y0 = r() * 12000;
        const b = { x0, y0, x1: x0 + (turn ? d : w), y1: y0 + (turn ? w : d), h: 2000 };
        if (boxes.every((o) => b.x0 >= o.x1 || o.x0 >= b.x1 || b.y0 >= o.y1 || o.y0 >= b.y1)) boxes.push(b);
      }
      const eye = { x: r() * 40000 - 14000, y: r() * 40000 - 14000 };
      const order = backToFront(boxes, eye);
      expect([...order].sort((a, b) => a - b)).toEqual(boxes.map((_, i) => i));
      const place = new Map(order.map((i, n) => [i, n]));
      for (let a = 0; a < boxes.length; a++) {
        for (let b = 0; b < boxes.length; b++) {
          if (a === b) continue;
          for (const [u, v] of [[0.5, 0.5], [0.05, 0.05], [0.95, 0.95], [0.05, 0.95], [0.95, 0.05]] as const) {
            if (hides(boxes[a]!, boxes[b]!, eye, u, v)) expect(place.get(a)!).toBeGreaterThan(place.get(b)!);
          }
        }
      }
    }
  });

  it("takes a long row of racks, each behind the next", () => {
    const row = Array.from({ length: 4000 }, (_, i) => ({ x0: 0, y0: i * 1000, x1: 600, y1: i * 1000 + 900, h: 2000 }));
    const order = backToFront(row, { x: 300, y: 9e6 });
    expect(order[0]).toBe(0);
    expect(order[3999]).toBe(3999);
  });
});

describe("inside", () => {
  it("tells a point in a polygon from one beside it", () => {
    const q = [0, 0, 10, 2, 9, 12, -1, 9];
    expect(inside(q, 5, 5)).toBe(true);
    expect(inside(q, 11, 5)).toBe(false);
    expect(inside(q, 5, -1)).toBe(false);
  });
});
