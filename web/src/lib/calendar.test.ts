import { expect, test } from "vitest";
import { clocks, daysOfMonth, inMonth, isDay, monthsOn, weekdayOf } from "./calendar";

test("a month is drawn in six weeks from a Monday", () => {
  const days = daysOfMonth("2027-02");
  expect(days).toHaveLength(42);
  expect([days[0], days[27], days[41]]).toEqual(["2027-02-01", "2027-02-28", "2027-03-14"]);
  // December 2026 begins on a Tuesday, and August 2027 on a Sunday, which is the last of its week.
  expect(daysOfMonth("2026-12")[0]).toBe("2026-11-30");
  expect(daysOfMonth("2027-08")[0]).toBe("2027-07-26");
  expect(daysOfMonth("2027-08")[6]).toBe("2027-08-01");
});

test("a month is turned over the end of a year, and a day stays in it", () => {
  expect([monthsOn("2026-12", 1), monthsOn("2027-01", -1), monthsOn("2026-12", -12), monthsOn("2026-01", -13)]).toEqual(["2027-01", "2026-12", "2025-12", "2024-12"]);
  expect([inMonth("2027-01-31", "2027-02"), inMonth("2028-01-31", "2028-02"), inMonth("2027-03-15", "2027-02")]).toEqual(["2027-02-28", "2028-02-29", "2027-02-15"]);
});

test("only a day there is is a day", () => {
  expect(["2027-02-28", "2028-02-29"].every(isDay)).toBe(true);
  expect(["", "2027-02-29", "2027-13-01", "2027-2-1", "27-02-01", "2027-02-01 10:00"].some(isDay)).toBe(false);
  expect([weekdayOf("2026-12-24"), weekdayOf("2026-12-27")]).toEqual([4, 7]);
});

test("the times of a day are every half hour, with the one that is set", () => {
  expect(clocks()).toHaveLength(48);
  expect([clocks()[0], clocks()[47]]).toEqual(["00:00", "23:30"]);
  const own = clocks("18:10");
  expect(own.slice(36, 39)).toEqual(["18:00", "18:10", "18:30"]);
  expect(clocks("18:00")).toHaveLength(48);
  expect(clocks("25:00")).toHaveLength(48);
});
