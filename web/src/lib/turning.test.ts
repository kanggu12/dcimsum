import { expect, test } from "vitest";
import { placed, wheel } from "./turning";

test("a digit keeps its place when the number gets longer", () => {
  expect(placed("99.5").map((d) => [d.place, d.sign])).toEqual([[1, "9"], [0, "9"], [-0.5, "."], [-1, "5"]]);
  expect(placed("100.2").filter((d) => Number.isInteger(d.place)).map((d) => d.place)).toEqual([2, 1, 0, -1]);
  // A comma and a minus have a place of their own, and no two signs the same one.
  const long = placed("-12,345");
  expect(new Set(long.map((d) => d.place)).size).toBe(long.length);
  expect(long.map((d) => d.sign).join("")).toBe("-12,345");
});

test("a wheel goes the short way that the number went", () => {
  expect(wheel(8, 1, true)).toEqual([8, 9, 0, 1]);
  expect(wheel(1, 8, false)).toEqual([1, 0, 9, 8]);
  expect(wheel(4, 4, true)).toEqual([4]);
});
