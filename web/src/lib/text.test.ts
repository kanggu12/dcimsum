import { expect, test } from "vitest";
import { inOrder, textWidth } from "./text";

test("a Korean letter counts for more than a Latin one", () => {
  expect(textWidth("CRAC-1", 6.5)).toBeCloseTo(39);
  // Five Hangul letters and two Latin ones.
  expect(textWidth("항온항습기-1", 6)).toBeCloseTo(5 * 10.5 + 12);
  expect(textWidth("", 6)).toBe(0);
});

test("names are put in the order they are counted", () => {
  expect(["A10", "B1", "A2", "A1"].sort(inOrder)).toEqual(["A1", "A2", "A10", "B1"]);
  expect(["198.51.100.10", "198.51.100.9"].sort(inOrder)).toEqual(["198.51.100.9", "198.51.100.10"]);
});
