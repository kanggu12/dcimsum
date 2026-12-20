import { describe, expect, it } from "vitest";
import { closer, fitOf, kept, mostOf, whole } from "./zoom";

const stage = { w: 1000, h: 500 };
const photo = { w: 4000, h: 3000 };

describe("a photo on its stage", () => {
  it("goes in whole, and is not enlarged for that", () => {
    expect(fitOf(stage, photo)).toBeCloseTo(1 / 6);
    expect(fitOf(stage, { w: 200, h: 100 })).toBe(1);
    // Before the stage was measured.
    expect(fitOf({ w: 0, h: 0 }, photo)).toBe(1);
  });
  it("keeps what is under the pointer there", () => {
    const at = { x: 30, y: -40 };
    const near = closer(whole, 8, at, stage, photo);
    expect(near.scale).toBe(8);
    // The point of the photo under the pointer, before and after.
    expect((at.x - near.x) / near.scale).toBeCloseTo(at.x);
    expect((at.y - near.y) / near.scale).toBeCloseTo(at.y);
    expect(closer(near, 1 / 8, at, stage, photo)).toEqual(whole);
  });
  it("stops at an end in both ways", () => {
    expect(closer(whole, 1000, { x: 0, y: 0 }, stage, photo).scale).toBe(mostOf(1 / 6));
    expect(closer(whole, 0.2, { x: 0, y: 0 }, stage, photo)).toEqual(whole);
    expect(mostOf(1)).toBe(4);
  });
  it("cannot be pulled out of the window", () => {
    // Twice its whole it is 1333 by 1000 pixels: 167 past the stage at each side, 250 at the top.
    const far = kept({ scale: 2, x: 5000, y: -5000 }, stage, photo);
    expect(far.x).toBeCloseTo((4000 / 3 - 1000) / 2);
    expect(far.y).toBeCloseTo(-250);
    // Where it is narrower than the stage it stays in the middle.
    expect(kept({ scale: 1, x: 50, y: 50 }, stage, photo)).toEqual(whole);
  });
});
