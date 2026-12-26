import { expect, test } from "vitest";
import { shared } from "./breath";

test("five breathe at the most, and those that stand first come first", () => {
  const of = (...c: [string, number, number][]) => new Map(c.map(([id, want, rank]) => [id, { want, rank }]));
  expect([...shared(of(["list", 4, 1], ["wall", 3, 0]))]).toEqual([["wall", 3], ["list", 2]]);
  expect([...shared(of(["wall", 5, 0], ["list", 5, 1])).values()]).toEqual([5, 0]);
  expect(shared(new Map()).size).toBe(0);
});
