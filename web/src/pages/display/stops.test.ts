import { describe, expect, it } from "vitest";
import { after, fresh, ROOMS, step, stopsOf } from "./stops";

const stops = stopsOf({ rooms: [3, 5], monitor: true, power: true });

describe("what the screen on the wall shows", () => {
  it("goes round all of it, room by room", () => {
    expect(stops.map((s) => s.room ?? s.scene)).toEqual(["all", 3, 5, "monitor", "power"]);
    expect(after(stops, 0, 30)).toEqual({ next: 1, in: 30 });
    expect(after(stops, 4, 30)).toEqual({ next: 0, in: 30 });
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
    expect(fresh(null, [{ id: 1 }])).toEqual([]);
    expect(fresh(new Set([1]), [{ id: 1 }, { id: 2 }])).toEqual([2]);
  });
});
