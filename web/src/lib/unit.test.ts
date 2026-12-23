import { expect, test } from "vitest";
import { sheetUnitFor, unitFor } from "./unit";

test("a whole rack stands in the window", () => {
  expect(unitFor({ w: 1440, h: 1000 }, 42) * 42).toBeLessThanOrEqual(1000 - 240);
  // Never so low that a name does not fit, nor so high that a small rack shouts.
  expect(unitFor({ w: 1440, h: 600 }, 48)).toBe(16);
  expect(unitFor({ w: 1440, h: 1000 }, 6)).toBe(26);
  expect(unitFor({ w: 390, h: 800 }, 42)).toBe(22);
});

test("the rack beside the fields of a sheet stands in it whole", () => {
  for (const h of [900, 1080]) for (const u of [24, 42, 47]) expect(sheetUnitFor({ w: 1280, h }, u) * u).toBeLessThanOrEqual(h - 304);
  // Never so low that the names in it are cut: a low window scrolls a little for them.
  for (const h of [600, 720, 800]) for (const u of [24, 42, 47]) expect(sheetUnitFor({ w: 1280, h }, u)).toBeGreaterThanOrEqual(12);
  // No higher than it needs, and on a phone, where it is scrolled to, as ever.
  expect(sheetUnitFor({ w: 1280, h: 1440 }, 12)).toBe(18);
  expect(sheetUnitFor({ w: 360, h: 700 }, 42)).toBe(14);
});
