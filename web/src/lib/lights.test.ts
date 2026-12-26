import { expect, test } from "vitest";
import { sampled } from "./lights";

test("of more than can be lit a part from all over is", () => {
  const all = Array.from({ length: 100 }, (_, i) => i);
  const some = sampled(all, 16);
  expect(some).toHaveLength(16);
  expect(new Set(some).size).toBe(16);
  expect(some[0]).toBeLessThan(7);
  expect(some.at(-1)).toBeGreaterThan(92);
  expect(sampled([1, 2], 16)).toEqual([1, 2]);
  expect(sampled([1, 2], 0)).toEqual([]);
});
