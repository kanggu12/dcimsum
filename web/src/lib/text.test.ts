import { expect, test } from "vitest";
import { textWidth } from "./text";

test("a Korean letter counts for more than a Latin one", () => {
  expect(textWidth("CRAC-1", 6.5)).toBeCloseTo(39);
  // Five Hangul letters and two Latin ones.
  expect(textWidth("항온항습기-1", 6)).toBeCloseTo(5 * 10.5 + 12);
  expect(textWidth("", 6)).toBe(0);
});
