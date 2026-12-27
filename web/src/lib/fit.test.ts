import { describe, expect, it } from "vitest";
import { lengthOf, roomOf } from "./fit";

describe("how many rows a page has", () => {
  it("is as many as the window has room for", () => {
    // 945 px high, 330 of them for all else, rows of 38: 16 without a foot, 15 over one of 45.
    expect(roomOf(945, 330, 38, 45)).toEqual({ whole: 16, footed: 15 });
  });
  it("counts a row that fits to the pixel", () => {
    expect(roomOf(100 + 38 * 9, 100, 38, 38)).toEqual({ whole: 9, footed: 8 });
  });
  it("has a few rows in the lowest window", () => {
    expect(roomOf(300, 330, 38, 45)).toEqual({ whole: 6, footed: 6 });
  });
  it("counts tiles by their rows", () => {
    expect(roomOf(900, 200, 180, 45, 5, 2)).toEqual({ whole: 15, footed: 15 });
    expect(roomOf(300, 200, 180, 45, 5, 2)).toEqual({ whole: 10, footed: 10 });
  });
  it("has no foot where all of them fit", () => {
    const room = { whole: 16, footed: 15 };
    expect(lengthOf("fit", room, 16)).toBe(16);
    expect(lengthOf("fit", room, 17)).toBe(15);
    expect(lengthOf(50, room, 17)).toBe(50);
  });
});
