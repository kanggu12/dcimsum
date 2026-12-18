import { describe, expect, it } from "vitest";
import { idOf, pastEnd } from "./route";

describe("ids in an address", () => {
  it("reads a whole number over 0", () => {
    expect(idOf("12")).toBe(12);
    expect(idOf("1")).toBe(1);
  });
  it("gives 0 for anything else", () => {
    for (const s of [undefined, "", "abc", "0", "007", "-3", "1.5", "1e3", "12abc", " 12", "99999999999999999"]) expect(idOf(s), String(s)).toBe(0);
  });
});

describe("a page past the end", () => {
  it("leaves an offset in range alone", () => {
    expect(pastEnd(0, 50, 0)).toBeNull();
    expect(pastEnd(0, 50, 3)).toBeNull();
    expect(pastEnd(50, 50, 51)).toBeNull();
  });
  it("goes to the last page", () => {
    expect(pastEnd(100, 50, 3)).toBe(0);
    expect(pastEnd(150, 50, 120)).toBe(100);
    expect(pastEnd(100, 50, 100)).toBe(50);
  });
  it("goes to the start of an empty list", () => {
    expect(pastEnd(100, 50, 0)).toBe(0);
  });
});
