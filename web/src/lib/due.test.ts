import { expect, test } from "vitest";
import { daysTo, dueText } from "./due";

const t = (key: string, vars?: Record<string, string | number>) => `${key} ${vars?.n ?? ""}`.trim();

test("the days to a day are counted over months, leap days and the change of clocks", () => {
  expect(daysTo("2026-12-30", "2027-01-05")).toBe(6);
  expect(daysTo("2028-02-28", "2028-03-01")).toBe(2);
  expect(daysTo("2027-03-27", "2027-03-29")).toBe(2);
  expect(daysTo("2027-01-05", "2026-12-30")).toBe(-6);
});

test("what is due says how long there is left, or for how long it is late", () => {
  expect(dueText(t, "2027-01-05", "2027-01-05")).toBe("due.today");
  expect(dueText(t, "2027-01-05", "2027-01-06")).toBe("due.left 1");
  expect(dueText(t, "2027-01-05", "2027-01-01")).toBe("due.late 4");
});
