import { expect, test } from "vitest";
import { fitIn, isDrawn, scaleAbout } from "./picture";

test("a picture goes in whole, in the middle", () => {
  expect(fitIn({ w: 10000, d: 8000 }, 2)).toEqual({ x: 0, y: 1500, width: 10000 });
  expect(fitIn({ w: 10000, d: 8000 }, 0.5)).toEqual({ x: 3000, y: 0, width: 4000 });
});

test("a picture made to size keeps the point it was measured from", () => {
  const p = { x: 1000, y: 500, width: 4000, opacity: 50 };
  // 2 m on the picture are 3 m in the room.
  const to = scaleAbout(p, { x: 2000, y: 1500 }, 1.5);
  expect(to).toEqual({ x: 500, y: 0, width: 6000 });
  // A quarter of the way across it, before and after.
  expect([(2000 - p.x) / p.width, (2000 - to.x) / to.width]).toEqual([0.25, 0.25]);
});

test("a drawing is told from a photo", () => {
  const of = (...parts: [number, number[]][]) => parts.flatMap(([n, p]) => Array.from({ length: n }, () => p).flat());
  const black = [0, 0, 0, 255];
  // Lines on paper, and the same lines on nothing.
  expect(isDrawn(of([90, [255, 255, 255, 255]], [10, black]))).toBe(true);
  expect(isDrawn(of([90, [0, 0, 0, 0]], [10, black]))).toBe(true);
  // A photo of a floor, and lines drawn light for a dark ground.
  expect(isDrawn(of([60, [140, 130, 120, 255]], [40, [60, 60, 60, 255]]))).toBe(false);
  expect(isDrawn(of([90, [0, 0, 0, 0]], [10, [250, 250, 250, 255]]))).toBe(false);
});
