import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { gaugeRange, onlyHere } from "./looks";
import { csvOf } from "./TrendsTab";

describe("gaugeRange", () => {
  it("puts a reading between its limits, with room past them", () => {
    const g = gaugeRange({ value: 12.06, lower_critical: 10.8, lower_warning: 11.2, upper_warning: 12.8, upper_critical: 13.2 })!;
    expect(g.past).toBe("");
    expect(g.lo).toBeLessThan(10.8);
    expect(g.hi).toBeGreaterThan(13.2);
    expect(g.marks).toHaveLength(4);
  });
  it("starts at zero with only an upper limit, and holds a reading far past it", () => {
    expect(gaugeRange({ value: 22, upper_critical: 43 })!.lo).toBe(0);
    expect(gaugeRange({ value: 90, upper_critical: 43 })).toMatchObject({ past: "critical", hi: 90 });
    expect(gaugeRange({ value: 700, lower_warning: 800, lower_critical: 500 })!.past).toBe("warning");
  });
  it("is not there without a reading or a limit", () => {
    expect(gaugeRange({ value: null, upper_critical: 43 })).toBeNull();
    expect(gaugeRange({ value: 43 })).toBeNull();
  });
});

describe("onlyHere", () => {
  it("knows the addresses that only the machine itself reaches", () => {
    for (const a of ["127.0.0.53", "::1", "[::1]", "::ffff:127.0.0.1"]) expect(onlyHere(a), a).toBe(true);
    for (const a of ["0.0.0.0", "::", "*", "198.51.100.4", "", null]) expect(onlyHere(a), String(a)).toBe(false);
  });
});

describe("csvOf", () => {
  it("is a line for each time, a gap left empty", () => {
    const g = {
      from: "2026-12-19T00:00:00Z",
      step: 60_000,
      count: 2,
      lines: [
        { metric: "cpu.busy", label: "", avg: [1.5, null] },
        { metric: "filesystem.used", label: '/a,"b"', avg: [7, 8] },
      ],
    } as unknown as S["Graph"];
    expect(csvOf(g)).toBe('time,cpu.busy,"filesystem.used /a,""b"""\r\n2026-12-19T00:00:00.000Z,1.5,7\r\n2026-12-19T00:01:00.000Z,,8\r\n');
  });
});
