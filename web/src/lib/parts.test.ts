import { expect, test } from "vitest";
import { inSight, partAt, type Sight } from "./parts";

test("the part that is being read", () => {
  expect(partAt([200, 900, 1500], 120, false)).toBe(0);
  expect(partAt([-700, 100, 700], 120, false)).toBe(1);
  expect(partAt([-1700, -900, 120], 120, false)).toBe(2);
  // The last one is short: the page ends before its heading gets to the line.
  expect(partAt([-900, -100, 500], 120, true)).toBe(2);
  expect(partAt([], 120, true)).toBe(0);
});

test("as many parts as the window has room for", () => {
  const none: Sight = { all: false, last: -1 };
  // All of them, also where that is a little over the window; then none is put aside.
  expect(inSight([300, 300, 200], 220, 1, 1000, none)).toEqual({ all: true, last: 2 });
  expect(inSight([500, 400, 400], 220, 0, 1000, none)).toEqual({ all: false, last: 0 });
  // From the one that is looked at on, and none before it.
  expect(inSight([700, 200, 300, 400], 220, 1, 1000, none)).toEqual({ all: false, last: 2 });
  expect(inSight([700, 200, 300, 400], 220, 3, 1000, none)).toEqual({ all: false, last: 3 });
  // One that leaves a third of the window empty has the next under it, unless that is as good as a page of its own.
  expect(inSight([400, 900, 300], 180, 0, 1000, none)).toEqual({ all: false, last: 1 });
  expect(inSight([400, 1200, 300], 180, 0, 1000, none)).toEqual({ all: false, last: 0 });
  // One that is higher than the window is there alone.
  expect(inSight([2000, 50], 220, 0, 1000, none)).toEqual({ all: false, last: 0 });
  // What is there stays while it is a little too high, and does not come for as much.
  expect(inSight([480, 320, 900], 220, 0, 1000, { all: false, last: 1 })).toEqual({ all: false, last: 1 });
  expect(inSight([480, 320, 900], 220, 0, 1000, none)).toEqual({ all: false, last: 0 });
  // Nor does one go in which somebody has pressed something, however high it becomes.
  expect(inSight([480, 900, 900], 220, 0, 1000, { all: false, last: 1 }, true)).toEqual({ all: false, last: 1 });
  expect(inSight([480, 900], 220, 0, 1000, { all: true, last: 1 }, true)).toEqual({ all: true, last: 1 });
});
