import { describe, expect, it } from "vitest";
import { aroundIssue, comparable, ends, isOwn, LEAST, moved, named, queryOf, readRange, wider, writeRange, zoomed, type Named } from "./range";

const HOUR = 3_600_000;
const now = Date.parse("2026-12-22T03:00:00Z");
const read = (s: string) => readRange(new URLSearchParams(s), "24", now);

describe("the time of the graphs", () => {
  it("is in the address, and goes back to it", () => {
    expect(read("")).toEqual({ hours: "24" });
    expect(read("h=168")).toEqual({ hours: "168" });
    const own = { hours: "168" as const, from: now - 5 * HOUR, to: now - 2 * HOUR };
    const p = writeRange(new URLSearchParams("as=table&h=24"), own);
    expect(p.get("as")).toBe("table");
    expect(read(p.toString())).toEqual(own);
    expect(writeRange(p, { hours: "24" }).toString()).toBe("as=table");
  });

  it("is the usual one where the address has none that can be", () => {
    for (const s of ["h=9", "from=abc&to=5", `from=${now}&to=${now - HOUR}`, `from=${now + HOUR}&to=${now + 2 * HOUR}`, `from=${now - HOUR}`, "from=100000000000&to=99999999999999"]) expect(isOwn(read(s))).toBe(false);
    // One that runs past the present ends there.
    expect(read(`from=${now - HOUR}&to=${now + HOUR}`).to).toBe(now);
  });

  it("asks for the last days from the first reading on, and for a stretch as it is", () => {
    expect(queryOf({ hours: "4320" })).toEqual({ hours: 4320, fit: true });
    expect(queryOf({ hours: "24", from: 1, to: 2 })).toEqual({ from: 1, to: 2 });
  });

  it("is never dragged shorter than a few readings, nor past now", () => {
    const r = zoomed({ hours: "24" }, now - 3 * HOUR, now - 3 * HOUR + 60_000, now);
    expect(r.to! - r.from!).toBe(LEAST);
    const end = zoomed({ hours: "24" }, now - 60_000, now, now);
    expect(end.to).toBe(now);
    expect(end.to! - end.from!).toBe(LEAST);
    // Dragged from right to left it is the same.
    expect(zoomed({ hours: "24" }, now - HOUR, now - 5 * HOUR, now)).toEqual({ hours: "24", from: now - 5 * HOUR, to: now - HOUR });
  });

  it("moves by its own length, and comes back to the present", () => {
    const back = moved({ hours: "24" }, -1, now);
    expect([back.from, back.to]).toEqual([now - 48 * HOUR, now - 24 * HOUR]);
    expect(moved(back, 1, now)).toEqual({ hours: "24" });
    // A stretch of three hours comes to the last three hours, which no preset is.
    expect(moved({ hours: "24", from: now - 5 * HOUR, to: now - 2 * HOUR }, 1, now)).toEqual({ hours: "24", from: now - 3 * HOUR, to: now });
  });

  it("widens around its middle", () => {
    const r = wider({ hours: "24", from: now - 30 * HOUR, to: now - 28 * HOUR }, now);
    expect([r.from, r.to]).toEqual([now - 31 * HOUR, now - 27 * HOUR]);
    const [from, to] = ends(wider({ hours: "24" }, now), now);
    expect([now - from, to]).toEqual([48 * HOUR, now]);
    expect(wider({ hours: "1", from: now - 3 * HOUR, to: now }, now)).toEqual({ hours: "6" });
  });

  it("is held against a day and a week only while it is no longer than they are ago", () => {
    expect(comparable({ hours: "24" })).toEqual(["day", "week"]);
    expect(comparable({ hours: "168" })).toEqual(["week"]);
    expect(comparable({ hours: "720" })).toEqual([]);
  });

  it("knows last night and yesterday by the clock of the server room", () => {
    // Noon in Seoul, and still the evening before in New York.
    const by = (zone: string, at = now) => Object.fromEntries(named(zone, new Date(at)).map((n) => [n.key, n])) as unknown as Record<Named, { from: number; to: number }>;
    const { night, yesterday } = by("Asia/Seoul");
    expect(new Date(night!.from).toISOString()).toBe("2026-12-21T09:00:00.000Z");
    expect(new Date(night!.to).toISOString()).toBe("2026-12-22T00:00:00.000Z");
    expect(new Date(yesterday!.from).toISOString()).toBe("2026-12-20T15:00:00.000Z");
    const { night: there } = by("America/New_York");
    expect(new Date(there!.from).toISOString()).toBe("2026-12-20T23:00:00.000Z");
    // Asked at two in the morning, the night ends now.
    const early = new Date("2026-12-21T17:00:00Z");
    expect(by("Asia/Seoul", early.getTime()).night.to).toBe(early.getTime());
  });

  it("looks at an issue from before it began", () => {
    expect(aroundIssue(now - 3 * HOUR, null, now)).toBeNull();
    expect(aroundIssue(now - 5 * 24 * HOUR, null, now)).toEqual({ from: now - 5 * 24 * HOUR - 6 * HOUR, to: now - 5 * 24 * HOUR + 18 * HOUR });
    expect(aroundIssue(now - 50 * HOUR, now - 46 * HOUR, now)).toEqual({ from: now - 52 * HOUR, to: now - 44 * HOUR });
    // One that is over and began today is looked at where it was, not in the last day.
    expect(aroundIssue(now - 3 * HOUR, now - 2 * HOUR, now)).toEqual({ from: now - 4 * HOUR, to: now - HOUR });
  });
});
