import { expect, test } from "vitest";
import { stepMonth, thisMonth } from "./months";

test("the month is that of the installation's zone", () => {
  const eve = new Date("2026-12-31T20:00:00Z");
  expect(thisMonth("UTC", eve)).toBe("2026-12");
  expect(thisMonth("Asia/Seoul", eve)).toBe("2027-01");
});

test("the months go on over the end of a year, and back", () => {
  expect(stepMonth("2026-12", 1)).toBe("2027-01");
  expect(stepMonth("2027-01", -1)).toBe("2026-12");
  expect(stepMonth("2026-03", -14)).toBe("2025-01");
});
