import { expect, test } from "vitest";
import { byDays, dayOf } from "./bydays";

test("a time is of the day that the installation's clocks say", () => {
  expect(dayOf("2026-12-26T15:30:00Z", "Asia/Seoul")).toBe("2026-12-27");
  expect(dayOf("2026-12-26T15:30:00Z", "America/New_York")).toBe("2026-12-26");
  expect(dayOf("2026-12-26T23:30:00Z", "No/Where")).toBe("2026-12-26");
});

test("rows are put together by their days, in their order", () => {
  const at = ["2026-12-27T03:00:00Z", "2026-12-26T16:00:00Z", "2026-12-26T14:00:00Z", "2026-12-25T01:00:00Z"];
  expect(byDays(at, (x) => x, "Asia/Seoul").map((d) => [d.day, d.items.length])).toEqual([
    ["2026-12-27", 2],
    ["2026-12-26", 1],
    ["2026-12-25", 1],
  ]);
  expect(byDays([], (x: string) => x, "UTC")).toEqual([]);
});

test("a day keeps its key as rows come over it", () => {
  const keys = (...at: string[]) => byDays(at, (x) => x, "UTC").map((d) => d.key);
  expect(keys("2026-12-27T03:00:00Z", "2026-12-26T03:00:00Z")).toEqual(["2026-12-27", "2026-12-26"]);
  expect(keys("2026-12-27T05:00:00Z", "2026-12-27T03:00:00Z", "2026-12-26T03:00:00Z")).toEqual(["2026-12-27", "2026-12-26"]);
  // One day twice, as in a list by another order: each has a key of its own.
  expect(keys("2026-12-27T05:00:00Z", "2026-12-26T03:00:00Z", "2026-12-27T03:00:00Z")).toEqual(["2026-12-27 1", "2026-12-26", "2026-12-27"]);
});
