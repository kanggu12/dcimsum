import { describe, expect, it } from "vitest";
import { pastEnd } from "./route";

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
