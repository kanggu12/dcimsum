import { expect, test } from "vitest";
import { packed, unpacked } from "./ids";

test("numbers in an address", () => {
  for (const [ids, text] of [
    [[], ""],
    [[7], "7"],
    [[7, 8], "7,8"],
    [[7, 8, 9], "7-9"],
    [[12, 3, 4, 5, 6, 1, 20, 21], "12,3-6,1,20,21"],
    [[3, 2, 1], "3,2,1"],
  ] as [number[], string][]) {
    expect(packed(ids)).toBe(text);
    expect(unpacked(text, 1000)).toEqual(ids);
  }
  expect(packed(Array.from({ length: 1000 }, (_, i) => i + 1))).toBe("1-1000");
});

test("what somebody typed", () => {
  expect(unpacked("1,1,x,-3,0,2-,5-4,1e3, 9,2.5", 1000)).toEqual([1]);
  expect(unpacked("1-999999999999999,4", 5)).toEqual([1, 2, 3, 4, 5]);
});
