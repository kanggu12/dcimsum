import { describe, expect, it } from "vitest";
import { slat, slatFrom } from "./slat";

describe("the fill of a track", () => {
  it("is nothing for nothing and all for all", () => {
    expect([slat(0, true), slat(-3, true), slat(NaN, true), slat(100, true), slat(140, true)]).toEqual(["0%", "0%", "0%", "100%", "100%"]);
  });
  it("ends between two slats, with one at least and one left", () => {
    expect(slat(97.6, true)).toBe("clamp(var(--slat), round(97.6%, var(--slat)), round(up, 100%, var(--slat)) - var(--slat))");
  });
  it("is the share itself where the browser does not round", () => {
    expect(slat(97.6, false)).toBe("97.6%");
    expect(slatFrom(20, 50, false)).toEqual({ left: "20%", width: "calc(50% - 20%)" });
  });
  it("goes on from another, and is nothing where nothing comes after it", () => {
    expect(slatFrom(50, 50, true).width).toBe("0%");
  });
});
