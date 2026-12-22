import { describe, expect, it } from "vitest";
import { wholeTicks } from "../components/Counts";
import { faultsAt } from "./timeline";

const HOUR = 3_600_000;
const start = Date.parse("2026-12-22T00:00:00Z");
const at = (h: number) => new Date(start + h * HOUR).toISOString();

describe("the timeline of a device", () => {
  it("has the worst issue open in each step", () => {
    const issue = (level: string, opened: number, closed?: number) => ({ level, opened_at: at(opened), ...(closed === undefined ? {} : { closed_at: at(closed) }) }) as never;
    const g = { from: at(0), step: HOUR, count: 6, issues: [issue("warning", -5, 2.5), issue("critical", 1, 1.2), issue("warning", 4)] };
    expect(faultsAt(g)).toEqual(["warning", "critical", "warning", "none", "warning", "warning"]);
  });
});

describe("the scale of a count", () => {
  it("is of whole things", () => {
    expect(wholeTicks(0)).toEqual([0, 1]);
    expect(wholeTicks(1)).toEqual([0, 1]);
    expect(wholeTicks(3)).toEqual([0, 1, 2, 3]);
    expect(wholeTicks(7)).toEqual([0, 5, 10]);
    expect(wholeTicks(400)).toEqual([0, 200, 400]);
  });
});
