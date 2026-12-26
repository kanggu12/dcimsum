import { expect, test } from "vitest";
import { add, before, minuteOf, STEP, STEPS } from "./reads";

test("a device that was read twice in the minute counts where it was read last", () => {
  const [counts, of] = [new Map<number, number>(), new Map<number, number>()];
  add(counts, of, 1, 100);
  add(counts, of, 2, 100);
  add(counts, of, 1, 103);
  const m = minuteOf(counts, 104);
  expect(m).toHaveLength(STEPS);
  expect(m.slice(-5)).toEqual([1, 0, 0, 1, 0]);
});

test("the minute before the page was opened lies under what was heard since", () => {
  const counts = new Map<number, number>();
  const at = 500 * STEP + 10;
  // One of this step was heard before the server's answer came, which has it as well.
  add(counts, new Map(), 7, 500);
  before(counts, [...Array(STEPS - 2).fill(0), 3, 1], at);
  expect(minuteOf(counts, 500).slice(-3)).toEqual([0, 3, 1]);
  // Asked again, it is the server's again: one that was heard here in the step beside the one that it has there is one.
  add(counts, new Map(), 8, 499);
  before(counts, [...Array(STEPS - 2).fill(0), 3, 1], at);
  expect(minuteOf(counts, 500).slice(-3)).toEqual([0, 3, 1]);
  // It goes on as the time does.
  expect(minuteOf(counts, 502).slice(-4)).toEqual([3, 1, 0, 0]);
});

test("what is older than the minute is not kept", () => {
  const [counts, of] = [new Map<number, number>(), new Map<number, number>()];
  for (let i = 0; i < 3000; i++) add(counts, of, i, i);
  expect(counts.size).toBeLessThanOrEqual(2 * STEPS);
  expect(of.size).toBeLessThanOrEqual(1001);
});
