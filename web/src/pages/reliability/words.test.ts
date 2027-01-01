import { describe, expect, it } from "vitest";
import { allowed, daysFor, daysOf, isTarget, isTime, kept, keyOfScope, lastShown, shareText, shownPlaces, targetText, type Place } from "./words";

const always = { hours: "always" as const, work_days: "mon,tue,wed,thu,fri", work_from: "09:00", work_to: "18:00" };

describe("the numbers of the reliability report", () => {
  it("never rounds a share up to all of the time", () => {
    expect(shareText("en", 99.99999)).toBe("99.999%");
    expect(shareText("en", 99.9567)).toBe("99.956%");
    expect(shareText("en", 99.9)).toBe("99.90%");
    expect(shareText("en", 100)).toBe("100%");
    expect(shareText("en", null)).toBeNull();
    expect(targetText("en", 99.95)).toBe("99.95%");
    expect(targetText("ko", 99)).toBe("99%");
  });
  it("knows what a target lets be", () => {
    expect(allowed(99.9, 30, always)).toBeCloseTo(2592);
    expect(allowed(99.99, 30, always)).toBeCloseTo(259.2);
    // Nine hours on five days of seven.
    expect(allowed(99, 7, { ...always, hours: "work" })).toBeCloseTo(1620);
    // Work that ends the next day.
    expect(allowed(99, 7, { ...always, hours: "work", work_from: "22:00", work_to: "06:00" })).toBeCloseTo(1440);
  });
  it("says whether a target was met", () => {
    expect(kept({ availability: 99.9, target: 99.9 })).toBe(true);
    expect(kept({ availability: 99.89, target: 99.9 })).toBe(false);
    expect(kept({ availability: null, target: 99.9 })).toBeNull();
  });
  it("reads and writes days", () => {
    expect(daysOf("mon,wed,sun")).toEqual([1, 3, 7]);
    expect(daysFor([7, 1, 3])).toBe("mon,wed,sun");
  });
  it("takes a target and a time for what they are", () => {
    for (const s of ["99.9", "95", "99.999", "0.5"]) expect(isTarget(s), s).toBe(true);
    for (const s of ["100", "0", "99.9999", "", "-1", "9,5", "abc"]) expect(isTarget(s), s).toBe(false);
    expect(isTime("09:00") && isTime("23:59")).toBe(true);
    expect(isTime("9:00") || isTime("24:00")).toBe(false);
  });
  it("leaves out the one site there is", () => {
    const of = (kind: Place["kind"], id: number) => ({ kind, id }) as Place;
    expect(shownPlaces([of("site", 1), of("room", 1), of("team", 2)]).map((p) => p.kind)).toEqual(["room", "team"]);
    expect(shownPlaces([of("site", 1), of("site", 2), of("room", 1)])).toHaveLength(3);
    expect(keyOfScope({ site: 0, room: 3, team: 0 })).toBe("room:3");
  });
});

it("the graph of twelve months stays where it is while one of them is picked", () => {
  expect(lastShown("2027-01", "2027-01")).toBe("2027-01");
  expect(lastShown("2026-02", "2027-01")).toBe("2027-01");
  expect(lastShown("2026-01", "2027-01")).toBe("2026-01");
  expect(lastShown("2024-12", "2027-01")).toBe("2025-01");
});
