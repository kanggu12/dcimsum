import { expect, test } from "vitest";
import { cellsOf, waysOf, type Pane } from "./flow";

const row = (n: number, wide: number, y = 0) => Array.from({ length: n }, (_, i) => ({ x: i * wide, y }));

test("panes that only grow with the window stay in their cells", () => {
  expect(cellsOf(row(4, 300))).toEqual(cellsOf(row(4, 212.4)));
  expect(cellsOf([...row(2, 500), ...row(2, 500, 300)])).toEqual(cellsOf([...row(2, 430), ...row(2, 430, 344)]));
});

test("one that goes to the next line is in another cell", () => {
  const four = cellsOf(row(4, 300));
  const two = cellsOf([...row(2, 500), ...row(2, 500, 200)]);
  expect(four).toEqual(["0/0", "1/0", "2/0", "3/0"]);
  expect(two).toEqual(["0/0", "1/0", "0/1", "1/1"]);
});

test("corners a hair apart are on one line", () => {
  expect(cellsOf([{ x: 0, y: 0 }, { x: 0.4, y: 100 }, { x: 300, y: 1.5 }])).toEqual(["0/0", "0/1", "1/0"]);
});

const pane = (left: number, right: number, from: number, tall: number, to: number, high: number, kept = true): Pane => ({ left, right, from, tall, to, high, kept });

test("a pane that is pushed in its column glides, and one that goes to another comes in", () => {
  const ways = waysOf([pane(0, 900, 0, 120, 0, 240), pane(0, 900, 130, 300, 250, 300), pane(0, 900, 130, 300, 560, 300, false)], 1000);
  expect(ways.map((w) => w.how)).toEqual(["still", "glide", "in"]);
  expect(ways[1]!.by).toBe(-120);
  // The one over it is let out as it goes.
  expect(ways[0]!.grows).toBe(120);
});

test("one that goes further than half of the window comes in", () => {
  expect(waysOf([pane(0, 900, 100, 200, 580, 200)], 900).map((w) => w.how)).toEqual(["in"]);
  expect(waysOf([pane(0, 900, 100, 200, 540, 200)], 900).map((w) => w.how)).toEqual(["glide"]);
});

test("one that would go through another comes in instead", () => {
  // A pane comes in between two: the lower one stood where that one is now.
  const ways = waysOf([pane(0, 900, 0, 100, 0, 100), pane(400, 900, 0, 100, 110, 100, false), pane(0, 900, 110, 100, 220, 100)], 900);
  expect(ways.map((w) => w.how)).toEqual(["still", "in", "in"]);
});

test("no two panes lie over each other at any moment, whatever the page was and becomes", () => {
  // Made up from a seed, so that a failure comes again.
  let seed = 7;
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  for (let turn = 0; turn < 400; turn++) {
    const n = 2 + Math.floor(random() * 7);
    const heights = Array.from({ length: n }, () => [80 + random() * 400, 80 + random() * 400] as const);
    // Dealt into columns before and after, one under the other in each.
    const deal = (columns: number, which: 0 | 1) => {
      const feet = Array.from({ length: columns }, () => 0);
      return heights.map((h, i) => {
        const c = columns === 1 ? 0 : (i * 5 + turn * which) % columns;
        const y = feet[c]!;
        feet[c] = y + h[which] + 16;
        return { c, y };
      });
    };
    const [a, b] = [deal(1 + Math.floor(random() * 3), 0), deal(1 + Math.floor(random() * 3), 1)];
    const wide = 1200 / (1 + Math.max(...b.map((s) => s.c)));
    const panes = heights.map((h, i) => pane(b[i]!.c * wide, (b[i]!.c + 1) * wide - 16, a[i]!.y, h[0], b[i]!.y, h[1], a[i]!.c === b[i]!.c));
    const ways = waysOf(panes, 900);
    if (!ways.some((w) => w.how === "glide")) continue;
    for (const p of [0, 0.25, 0.5, 0.75, 1]) {
      const at = ways.map((w, i) => ({ y: panes[i]!.to + w.by * (1 - p), h: panes[i]!.high - w.grows * (1 - p) }));
      ways.forEach((w, i) => {
        if (w.how !== "glide") return;
        at.forEach((q, k) => {
          if (k === i || panes[i]!.right <= panes[k]!.left || panes[k]!.right <= panes[i]!.left) return;
          const apart = at[i]!.y >= q.y + q.h - 1.5 || q.y >= at[i]!.y + at[i]!.h - 1.5;
          expect(apart, `turn ${turn}, pane ${i} over ${k} at ${p}`).toBe(true);
        });
      });
    }
  }
});
