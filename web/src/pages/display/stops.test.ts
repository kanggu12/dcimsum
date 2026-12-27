import { describe, expect, it } from "vitest";
import { after, fresh, lookOf, ROOMS, step, stopsOf, where } from "./stops";

const stops = stopsOf({ rooms: [3, 5], monitor: true, power: true });

describe("what the screen on the wall shows", () => {
  it("goes round all of it, room by room", () => {
    expect(stops.map((s) => s.room ?? s.scene)).toEqual(["all", 3, 5, "monitor", "power"]);
    expect(after(stops, 0, 30)).toEqual({ next: 1, in: 30 });
    expect(after(stops, 4, 30)).toEqual({ next: 0, in: 30 });
  });
  it("stays with a view whatever comes before it", () => {
    expect(where(stops, { scene: "monitor" })).toBe(3);
    expect(where(stopsOf({ rooms: [3, 4, 5], monitor: true, power: true }), { scene: "monitor" })).toBe(4);
    expect(where(stops, { scene: "rooms" })).toBe(1);
    expect(where(stops, { scene: "rooms", room: 9 })).toBe(1);
    expect(where(stopsOf({ rooms: [], monitor: false, power: false }), { scene: "power" })).toBe(0);
  });
  it("stays with one, and goes round the rooms", () => {
    expect(after(stops, 0, 0)).toBeNull();
    expect(after(stops, 3, 0)).toBeNull();
    expect(after(stops, 1, 0)).toEqual({ next: 2, in: ROOMS });
    expect(after(stops, 2, 0)).toEqual({ next: 1, in: ROOMS });
    expect(after(stopsOf({ rooms: [3], monitor: false, power: false }), 1, 0)).toBeNull();
  });
  it("is stepped through by the keys", () => {
    expect(step(stops, 0, 1)).toBe(1);
    expect(step(stops, 2, 1)).toBe(3);
    expect(step(stops, 2, -1)).toBe(0);
    expect(step(stops, 0, -1)).toBe(4);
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
