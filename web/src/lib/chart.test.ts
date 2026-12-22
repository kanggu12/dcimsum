import { describe, expect, it } from "vitest";
import { between, cells, extent, lastOf, piled, scale, smooth, summary, tickText, timeTicks, zoneOffset } from "./chart";

describe("scale", () => {
  it("is round numbers around the readings, in four steps at most", () => {
    expect(scale([0, 87], { from0: true })).toEqual({ min: 0, max: 100, ticks: [0, 25, 50, 75, 100] });
    expect(scale([21.4, 23.1]).ticks).toEqual([21, 21.5, 22, 22.5, 23, 23.5]);
    for (const r of [[21.4, 23.1], [0, 1], [3, 5960], [-4, 12], [0.001, 0.004]] as [number, number][]) {
      const s = scale(r);
      expect(s.min).toBeLessThanOrEqual(r[0]);
      expect(s.max).toBeGreaterThanOrEqual(r[1]);
      expect(s.ticks.length).toBeLessThanOrEqual(6);
    }
  });
  it("counts bytes in powers of two", () => {
    const s = scale([0, 3 * 1024 ** 3], { from0: true, binary: true });
    for (const t of s.ticks) expect((t / 1024 ** 3) % 1).toBe(0);
  });
  it("has room around one value that never changes, and a floor under zeros", () => {
    const s = scale([40, 40]);
    expect(s.min).toBeLessThan(40);
    expect(s.max).toBeGreaterThan(40);
    expect(scale([0, 0], { from0: true })).toMatchObject({ min: 0, max: 1 });
  });
});

describe("numbers of a line", () => {
  it("knows the last reading, the extent and the summary without the gaps", () => {
    expect(lastOf([1, 2, null])).toBe(2);
    expect(lastOf([null])).toBeNull();
    expect(extent([[1, null], [null, 9]])).toEqual([1, 9]);
    expect(extent([[null]])).toBeNull();
    // The lowest and highest are those of the readings under each step, not of the averages.
    expect(summary([2, null, 4], [1, null, 3], [3, null, 8])).toEqual({ min: 1, avg: 3, max: 8 });
  });
});

describe("time axis", () => {
  const H = 3_600_000;
  it("marks the hours of the installation's clock", () => {
    // 2026-12-18 05:30 UTC is 14:30 in Seoul; six hour marks fall on 18, 00, 06 and 12 there.
    const from = Date.UTC(2026, 11, 18, 5, 30);
    const at = timeTicks(from, from + 24 * H, 5, zoneOffset("Asia/Seoul"));
    expect(at.map((v) => new Date(v).toISOString().slice(11, 16))).toEqual(["09:00", "15:00", "21:00", "03:00"]);
    expect(tickText(at[0]!, 24 * H, "ko", "Asia/Seoul")).toBe("18:00");
    // Midnight is the day.
    expect(tickText(at[1]!, 24 * H, "ko", "Asia/Seoul")).toContain("19");
  });
  it("gives a day that is a step longer than a day its times too", () => {
    const from = Date.UTC(2026, 0, 5, 1);
    expect(timeTicks(from, from + 24 * H + H / 12, 2, () => 0)).toHaveLength(2);
  });
  it("has each day once on an axis of days, however wide it is", () => {
    const from = Date.UTC(2026, 11, 16, 5);
    const said = timeTicks(from, from + 7 * 24 * H, 20, () => 0).map((v) => tickText(v, 7 * 24 * H, "ko", "UTC"));
    expect(said).toHaveLength(7);
    expect(new Set(said).size).toBe(7);
  });
  it("keeps to the clock over its change", () => {
    // Berlin goes from +2 to +1 on 2026-10-25 at 01:00 UTC.
    const from = Date.UTC(2026, 9, 24, 12);
    const at = timeTicks(from, from + 36 * H, 8, zoneOffset("Europe/Berlin"));
    const hours = at.map((v) => new Intl.DateTimeFormat("en-GB", { timeZone: "Europe/Berlin", hour: "2-digit", minute: "2-digit" }).format(v));
    for (const h of hours) expect(Number(h.slice(0, 2)) % 6).toBe(0);
  });
  it("falls back to UTC for a zone the browser does not know", () => {
    expect(zoneOffset("Nowhere/None")(0)).toBe(0);
  });
});

describe("curves, piles and cells", () => {
  const x = (i: number) => i * 10;
  const y = (v: number) => v;
  it("a curve is open where readings are missing and shows one alone", () => {
    const d = smooth([1, 2, null, 5, null, 3, 4], x, y);
    expect(d.match(/M/g)).toHaveLength(4);
    expect(d).toContain("M29 5".replace("29 5", "29.0 5.0") + "h2");
  });
  it("a surface stands on a number or on another line", () => {
    expect(between(0, [null, null], x, y)).toBe("");
    expect(between(0, [1, 2, 3], x, y)).toMatch(/^M0,1.*Z$/);
    expect(between([1, null, 1], [2, 2, 2], x, y).match(/Z/g)).toHaveLength(2);
  });
  it("lines add up, and a step with no reading at all stays a gap", () => {
    const [a, b] = piled([[1, 2, null], [3, null, null]]);
    expect(a).toEqual({ low: [0, 0, null], high: [1, 2, null] });
    expect(b).toEqual({ low: [1, 2, null], high: [4, 2, null] });
  });
  it("boxes of one colour that touch are one box, unless there is a gap between boxes", () => {
    expect(Object.fromEntries(cells(["a", "a", null, "b"], 0, 5, 0, 8, 0))).toEqual({ a: "M0 0h10v8h-10Z", b: "M15 0h5v8h-5Z" });
    expect(cells(["a", "a"], 0, 5, 0, 8, 1).get("a")!.match(/M/g)).toHaveLength(2);
  });
});
