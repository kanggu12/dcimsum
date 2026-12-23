import { expect, test } from "vitest";
import { reachOf } from "./parts";

test("the bars of a table go as far as its farthest load, on one scale", () => {
  // A quarter past the rating where nothing goes over it.
  expect(reachOf([{ load: 50, rated: 100 }, { load: 1, rated: 0 }, { load: null, rated: 100 }])).toBe(1.25);
  expect(reachOf([{ load: 162, rated: 100 }, { load: 140, rated: 100 }])).toBeCloseTo(1.62);
  expect(reachOf([{ load: 40, rated: 100, worst: 150 }])).toBe(1.5);
  // One far past it leaves the others room to be read.
  expect(reachOf([{ load: 900, rated: 100 }])).toBe(2);
});
