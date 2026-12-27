import { expect, test } from "vitest";
import { partAt } from "./parts";

test("the part that is being read", () => {
  expect(partAt([200, 900, 1500], 120, false)).toBe(0);
  expect(partAt([-700, 100, 700], 120, false)).toBe(1);
  expect(partAt([-1700, -900, 120], 120, false)).toBe(2);
  // The last one is short: the page ends before its heading gets to the line.
  expect(partAt([-900, -100, 500], 120, true)).toBe(2);
  expect(partAt([], 120, true)).toBe(0);
});
