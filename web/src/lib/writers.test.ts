import { expect, test } from "vitest";
import { agoWriter, numberWriter, timeWriter } from "./writers";

test("a writer is made once for each language and way of writing", () => {
  expect(numberWriter("en-US")).toBe(numberWriter("en-US"));
  expect(numberWriter("en-US")).not.toBe(numberWriter("ko-KR"));
  expect(numberWriter("en-US", { maximumFractionDigits: 1 }).format(1.25)).toBe("1.3");
  expect(numberWriter("en-US", { maximumFractionDigits: 0 }).format(1.25)).toBe("1");
  expect(agoWriter("en").format(-3, "minute")).toBe("3 min. ago");
  const at = new Date("2026-12-22T15:30:00Z");
  const how = { hour: "2-digit", minute: "2-digit", hourCycle: "h23" } as const;
  expect(timeWriter("en-GB", { ...how, timeZone: "UTC" }).format(at)).toBe("15:30");
  expect(timeWriter("en-GB", { ...how, timeZone: "Asia/Seoul" }).format(at)).toBe("00:30");
});

test("a time zone the browser does not know throws each time", () => {
  for (let i = 0; i < 2; i++) expect(() => timeWriter("en-GB", { timeZone: "Nowhere/Here" })).toThrow();
});
