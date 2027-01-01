import { describe, expect, it } from "vitest";
import { frameOf } from "./frame";
import { between, closeTo, inWay, round, step as onward } from "./orbit";
import { after, fresh, lookOf, step, stopsOf, where } from "./stops";

const stops = stopsOf({ racks: true, monitor: true, power: true });

describe("what the screen on the wall shows", () => {
  it("goes round all of it", () => {
    expect(stops).toEqual(["all", "racks", "monitor", "power"]);
    expect(after(stops, 0, 30)).toEqual({ next: 1, in: 30 });
    expect(after(stops, 3, 30)).toEqual({ next: 0, in: 30 });
    expect(after(stops, 1, 0)).toBeNull();
    expect(after(stopsOf({ racks: false, monitor: false, power: false }), 0, 30)).toBeNull();
  });
  it("stays with a view whatever comes before it", () => {
    expect(where(stops, "monitor")).toBe(2);
    expect(where(stopsOf({ racks: false, monitor: true, power: true }), "monitor")).toBe(1);
    expect(where(stopsOf({ racks: true, monitor: false, power: false }), "power")).toBe(0);
  });
  it("is stepped through by the keys", () => {
    expect(step(stops, 0, 1)).toBe(1);
    expect(step(stops, 0, -1)).toBe(3);
  });
  it("tells what is new, and not what there was", () => {
    const at = (id: number, day: number) => ({ id, opened_at: `2026-12-${day}T00:00:00Z` });
    expect(fresh(null, [at(1, 10)])).toEqual([]);
    // One that was a warning before came no later than the others, and is news.
    expect(fresh(lookOf(null, [at(1, 10)], true), [at(1, 10), at(2, 9), at(3, 11)])).toEqual([2, 3]);
    // Of more than were asked for, one that has only moved up is none.
    const many = lookOf(null, [at(5, 14), at(4, 13)], false);
    expect(fresh(many, [at(5, 14), at(3, 12)])).toEqual([]);
    expect(fresh(many, [at(6, 15), at(5, 14)])).toEqual([6]);
    // What was seen once is no news when it comes back, as one whose acknowledgement was taken back.
    expect(fresh(lookOf(many, [at(6, 15)], true), [at(4, 13)])).toEqual([]);
    // One that was a warning for a while is critical once more.
    const back = lookOf(lookOf(null, [at(1, 10), at(2, 11)], true), [at(2, 11)], true, [at(1, 10)]);
    expect(fresh(back, [at(1, 10), at(2, 11)])).toEqual([1]);
  });
});

describe("how much a screen shows", () => {
  it("has more on a larger one, in letters that are larger too", () => {
    const [hd, uhd] = [frameOf(1920, 1080), frameOf(3840, 2160)];
    expect([hd.by, hd.w, hd.h, hd.kind]).toEqual([1, 1920, 1080, "wide"]);
    expect(uhd.by).toBeGreaterThan(1.4);
    expect(uhd.h).toBeGreaterThan(1300);
    expect(uhd.kind).toBe("wide");
  });
  it("has the worst alone on a small one, and one under the other on one that stands upright", () => {
    expect(frameOf(1280, 720).kind).toBe("small");
    expect(frameOf(1080, 1920).kind).toBe("tall");
    expect(frameOf(390, 664).kind).toBe("tall");
  });
  it("has rooms beside each other on a very wide one", () => {
    expect([frameOf(3440, 1440), frameOf(5120, 1440)].map((f) => [f.kind, f.halls])).toEqual([["ultra", 2], ["ultra", 3]]);
  });
  it("shows less in larger letters", () => {
    expect(frameOf(1920, 1080, "large").w).toBeLessThan(1600);
    expect(frameOf(1920, 1080, "small").w).toBeGreaterThan(2200);
    // And no less than it has room for.
    expect(frameOf(390, 664, "large").w).toBeCloseTo(1000);
    expect(frameOf(1024, 600, "large").h).toBeCloseTo(750);
  });
});

describe("the way round a room", () => {
  const close = closeTo(90, { width_mm: 12000, depth_mm: 9000 });
  it("looks at the front of a rack", () => {
    expect(close.yaw).toBe(-114);
    expect(close.zoom).toBeCloseTo(2);
  });
  it("sees through what stands before the rack, and through nothing else", () => {
    const at = (x: number, y: number) => ({ x, y, w: 600, d: 1200 });
    // It faces down the plan, and the eye is at the left of it.
    expect([at(0, 2400), at(-600, 2400), at(1800, 2400), at(600, 0), at(0, -2400)].map((o) => inWay(at(0, 0), 0, o))).toEqual([false, true, false, false, false]);
    // And the same of one that is turned to face the other way.
    expect([at(600, -2400), at(-1800, -2400)].map((o) => inWay(at(0, 0), 180, o))).toEqual([true, false]);
  });
  it("begins and ends where it says, the shorter way round", () => {
    expect(between(round(170), { ...close, yaw: -170 }, 1).yaw).toBe(190);
    expect(between(round(10), close, 0)).toEqual(round(10));
    expect(between(round(10), close, 1).zoom).toBeCloseTo(close.zoom);
  });
  it("goes there and back in the same time", () => {
    expect(onward(0, 1100, true)).toBeCloseTo(0.5);
    expect(onward(0.5, 9000, false)).toBe(0);
  });
});
