import { expect, test } from "vitest";
import { spanOf, windowOf } from "./spans";

const HOUR = 3_600_000;
const now = 1_000 * 24 * HOUR;
const ago = (h: number) => now - h * HOUR;

test("one old fault does not press the new ones together", () => {
  expect(windowOf([ago(2), ago(3), ago(5), ago(24 * 200)], now)).toBe(6 * HOUR);
  expect(windowOf([ago(24 * 900)], now)).toBe(365 * 24 * HOUR);
  expect(windowOf([], now)).toBe(24 * HOUR);
});

test("a span is drawn from when it began to when it ended", () => {
  expect(spanOf(ago(3), now, now, 6 * HOUR)).toEqual({ left: 0.5, width: 0.5, cut: false });
  expect(spanOf(ago(4.5), ago(3), now, 6 * HOUR)).toEqual({ left: 0.25, width: 0.25, cut: false });
  // Begun before the axis: from its left edge.
  expect(spanOf(ago(48), ago(3), now, 6 * HOUR)).toEqual({ left: 0, width: 0.5, cut: true });
});
