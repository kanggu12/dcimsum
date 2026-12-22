import { describe, expect, it } from "vitest";
import { typedNumber } from "./typed";

describe("a number typed in a field", () => {
  it("is nothing only when nothing is typed", () => {
    expect(typedNumber("  ", 1, 1000)).toEqual({ value: null, wrong: false });
    for (const bad of ["160.5", "-3", "0", "1001", "abc", "-", "1,2,3"]) expect(typedNumber(bad, 1, 1000), bad).toEqual({ value: null, wrong: true });
  });
  it("reads whole numbers and, where they may be, parts", () => {
    expect(typedNumber(" 160 ", 1, 1000).value).toBe(160);
    expect(typedNumber("62.5", 0.001, 100, true).value).toBe(62.5);
    expect(typedNumber("62,5", 0.001, 100, true).value).toBe(62.5);
    expect(typedNumber("1,200", 0.001, 100000, true).value).toBe(1200);
  });
});
