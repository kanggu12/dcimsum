import { describe, expect, it } from "vitest";
import { idOf, offsetOf, pastEnd } from "./route";

describe("ids in an address", () => {
  it("reads a whole number over 0", () => {
    expect(idOf("12")).toBe(12);
    expect(idOf("1")).toBe(1);
  });
  it("gives 0 for anything else", () => {
    for (const s of [undefined, "", "abc", "0", "007", "-3", "1.5", "1e3", "12abc", " 12", "99999999999999999"]) expect(idOf(s), String(s)).toBe(0);
  });
});

describe("the place in a list", () => {
  it("is its beginning for anything that is none", () => {
    const at = (offset?: string) => offsetOf(new URLSearchParams(offset === undefined ? {} : { offset }));
    expect(at("50")).toBe(50);
    for (const s of [undefined, "", "-5", "abc", "1.5", "Infinity", "1e40"]) expect(at(s), String(s)).toBe(0);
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
