import { expect, test } from "vitest";
import { noteAnswer, onTheWay } from "./line";

test("the line's share is that of the answer meant, of many asked for at once", () => {
  noteAnswer(1000, 1100, "app;dur=10.0");
  noteAnswer(1000.2, 1700, "app;dur=2.5");
  noteAnswer(1000.4, 1300, "app;dur=290");
  expect(onTheWay(1000, 1100.5)).toBe(90);
  expect(onTheWay(1000, 1701)).toBeCloseTo(697.3);
  expect(onTheWay(1000, 1300.2)).toBeCloseTo(9.6);
  // Nothing was asked for then, or a server in between says nothing of its work.
  expect(onTheWay(3000, 3400)).toBe(0);
  noteAnswer(5000, 5400, null);
  expect(onTheWay(5000, 5400)).toBe(0);
});
