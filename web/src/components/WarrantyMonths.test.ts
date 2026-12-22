import { expect, test } from "vitest";
import { monthYear, warrantyMonth } from "./WarrantyMonths";

test("a month of the address is read as 2027-03, and what is not one is left out", () => {
  expect(warrantyMonth("2027-03")).toBe("2027-03");
  expect(warrantyMonth("2027-12")).toBe("2027-12");
  // The server refuses these: an old or typed link would open as an error.
  for (const bad of ["", "2027-3", "2027-13", "2027-00", "2027-03-01", " 2027-03", "march"]) expect(warrantyMonth(bad)).toBe("");
});

test("a month is named with its year in the page's language", () => {
  expect(monthYear("2027-03", "en")).toBe("March 2027");
  expect(monthYear("2027-03", "ko")).toBe("2027년 3월");
  // The first and the last month stay in their year whatever the zone.
  expect(monthYear("2027-01", "en")).toBe("January 2027");
  expect(monthYear("2026-12", "ko")).toBe("2026년 12월");
  // Short, for the filter that shares its row.
  expect(monthYear("2027-02", "en", true)).toBe("Feb 2027");
  expect(monthYear("2027-02", "ko", true)).toBe("2027년 2월");
});
