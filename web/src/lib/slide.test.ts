import { expect, test } from "vitest";
import { slid, type Drawn } from "./slide";

const was: Drawn = { from: 0, step: 60, count: 100, slot: 5, min: 0, max: 100, tall: 200 };
// at is where a value stands in a graph, and moved where the move puts it.
const at = (d: Drawn, v: number) => d.tall * (1 - (v - d.min) / (d.max - d.min));

test("a graph that got two more steps comes from two steps to the right", () => {
  expect(slid(was, { ...was, from: 120 })).toEqual({ x: 10, y: 0, high: 1 });
  expect(slid(was, was)).toBeNull();
});

test("with another scale every value begins where it was", () => {
  const now = { ...was, min: 20, max: 60 };
  const m = slid(was, now)!;
  for (const v of [20, 35, 60]) expect(m.y + m.high * at(now, v)).toBeCloseTo(at(was, v));
});

test("another time, another step or another size is another picture", () => {
  expect(slid(was, { ...was, from: 60 * 100 })).toBeNull();
  expect(slid(was, { ...was, from: -60 })).toBeNull();
  expect(slid(was, { ...was, step: 300 })).toBeNull();
  expect(slid(was, { ...was, slot: 6 })).toBeNull();
});
