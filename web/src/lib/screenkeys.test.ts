import { expect, test } from "vitest";
import { covered } from "./screenkeys";

const at = (height: number, offsetTop = 0, scale = 1) => covered({ innerHeight: 780 }, { height, offsetTop, scale });

test("the keys of a phone cover the foot of a window that stays as high as it was", () => {
  expect(at(780)).toBe(0);
  expect(at(446)).toBe(334);
  // Scrolled up under them, as iOS does to bring a field into sight, there is less of it covered.
  expect(at(446, 200)).toBe(134);
});

test("a bar of the browser and a page made larger are no keys", () => {
  expect(at(730)).toBe(0);
  expect(at(390, 0, 2)).toBe(0);
});
