import { describe, expect, it } from "vitest";
import { asAsked, moved } from "./times";

const recorded = Date.parse("2026-12-24T22:00:00.000Z");

describe("the times of a recorded answer", () => {
  it("are as long ago as they were when it was recorded", () => {
    const now = recorded + 40 * 86_400_000 + 5 * 3_600_000;
    expect(moved('{"seen_at":"2026-12-24T21:58:00.120Z","entry":"2026-12-24T02:36:00+0000 NVRM: Xid 79"}', recorded, now, 0)).toBe('{"seen_at":"2027-02-03T02:58:00.120Z","entry":"2027-02-02T07:36:00+0000 NVRM: Xid 79"}');
  });
  it("and its days are as many days from the visitor's today", () => {
    const ends = '{"warranty_ends":"2027-01-01"}';
    expect(moved(ends, recorded, recorded + 3_600_000, 0)).toBe(ends);
    // Five hours later it is the next day, and in Seoul it is already.
    expect(moved(ends, recorded, recorded + 5 * 3_600_000, 0)).toBe('{"warranty_ends":"2027-01-02"}');
    expect(moved(ends, recorded, recorded, 540)).toBe('{"warranty_ends":"2027-01-02"}');
  });
  it("and nothing else in it changes", () => {
    const text = '{"name":"2026-12-24 spare","no":"2026-13-41","version":"1.26.12","n":1797478560000}';
    expect(moved(text, recorded, recorded + 86_400_000, 0)).toBe(text);
  });
});

describe("a question with a time in it", () => {
  it("is the same question a minute later", () => {
    const week = (now: number) => asAsked(`/device-events?source=os&from=${now - 7 * 86_400_000}&limit=9`, now);
    expect(week(recorded)).toBe("/device-events?source=os&from=-168h&limit=9");
    expect(week(recorded + 61_000)).toBe(week(recorded));
  });
  it("and one without is left as it is", () => {
    expect(asAsked("/devices?rack=12&limit=5000", recorded)).toBe("/devices?rack=12&limit=5000");
  });
});
