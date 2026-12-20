import { expect, it } from "vitest";
import { sizeFor } from "./shrink";

it("makes a photo smaller in its own shape, and never larger", () => {
  expect(sizeFor(4032, 3024)).toEqual({ w: 2560, h: 1920 });
  expect(sizeFor(3024, 4032)).toEqual({ w: 1920, h: 2560 });
  expect(sizeFor(800, 600)).toEqual({ w: 800, h: 600 });
  // A strip of a panorama keeps a line of points.
  expect(sizeFor(100000, 10)).toEqual({ w: 2560, h: 1 });
});
