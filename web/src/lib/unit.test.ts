import { expect, test } from "vitest";
import { unitFor } from "./unit";

test("a whole rack stands in the window", () => {
  expect(unitFor({ w: 1440, h: 1000 }, 42) * 42).toBeLessThanOrEqual(1000 - 240);
  // Never so low that a name does not fit, nor so high that a small rack shouts.
  expect(unitFor({ w: 1440, h: 600 }, 48)).toBe(16);
  expect(unitFor({ w: 1440, h: 1000 }, 6)).toBe(26);
  expect(unitFor({ w: 390, h: 800 }, 42)).toBe(22);
});
