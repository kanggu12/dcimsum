import { expect, test } from "vitest";
import { firstMonth, keyOf, meterShare, moneyText, partsOf, readShare, shownPlaces, windowOf, type Month, type Place } from "./words";

const monthOf = (u: Partial<Month>): Month => ({ month: "2027-03", it_kwh: 0, hours: 0, hours_of: 744, total_kwh: 0, ...u });
const place = (kind: Place["kind"], id?: number): Place => ({ ...monthOf({}), kind, site_id: kind === "site" ? id : undefined, room_id: kind === "room" ? id : undefined, months: [], months_known: 0 }) as Place;

test("the parts of a month add up to it", () => {
  expect(partsOf(monthOf({ total_kwh: 150, other_kwh: 40, unsplit_kwh: 10 }))).toEqual({ it: 100, other: 40, unsplit: 10 });
  expect(partsOf(monthOf({ total_kwh: 150 }))).toEqual({ it: 150, other: 0, unsplit: 0 });
  // A rounding of the server's is no energy below nothing.
  expect(partsOf(monthOf({ total_kwh: 10, unsplit_kwh: 10.001 })).it).toBe(0);
});

test("a month with an hour missing is not all of it", () => {
  expect(readShare(monthOf({ hours: 743 }))).toBe(99);
  expect(readShare(monthOf({ hours: 744 }))).toBe(100);
  expect(readShare(monthOf({ hours_of: 0 }))).toBeNull();
});

test("the site is said once where it is everything", () => {
  const one = [place("all"), place("site", 1), place("room", 2)];
  expect(shownPlaces(one).map(keyOf)).toEqual(["site-1", "room-2"]);
  expect(shownPlaces([...one, place("rest")]).map(keyOf)).toEqual(["all", "site-1", "room-2", "rest"]);
  expect(shownPlaces([...one, place("site", 3)])).toHaveLength(4);
});

test("the page opens with the last month that is over, once there is one", () => {
  const two = (hours: number) => [monthOf({ month: "2027-02", hours, facility_kwh: 9 }), monthOf({ month: "2027-03", hours: 5 })];
  expect(firstMonth(two(600))).toBe("2027-02");
  expect(firstMonth(two(0))).toBe("2027-03");
  expect(firstMonth([])).toBe("");
});

test("money is written with its currency", () => {
  expect(moneyText("en", 7685.4, "USD")).toBe("$7,685");
  expect(moneyText("ko", 1234567, "KRW")).toBe("₩1,234,567");
  expect(moneyText("en", 0.1825, "USD", true)).toBe("$0.1825");
  expect(moneyText("en", 7685.4, undefined)).toBe("7,685");
});

test("the months stand still while one of them is picked", () => {
  expect(windowOf("2027-03", "2027-03")).toBe("2027-03");
  expect(windowOf("2026-04", "2027-03")).toBe("2027-03");
  expect(windowOf("2026-03", "2027-03")).toBe("2026-03");
  expect(windowOf("2025-04", "2027-03")).toBe("2026-03");
  expect(windowOf("2025-03", "2027-03")).toBe("2025-03");
});

test("the share of the hours that meters were read in", () => {
  expect(meterShare(monthOf({ facility_hours: 336, hours_of: 709 }))).toBe(47);
  // By a bill there is no such share.
  expect(meterShare(monthOf({ facility_kwh: 5, facility_from: "bill" }))).toBeNull();
});
