import { expect, it } from "vitest";
import { standing } from "./Systems";

it("stands the racks in as many columns as keep the drawing short", () => {
  // A few racks, one of which would hang a cell or two under itself in two columns.
  expect(standing(740, 20, 20, 54, 28)).toEqual({ cols: 1, inRow: 20 });
  expect(standing(740, 20, 14, 54, 28)).toEqual({ cols: 2, inRow: 14 });
  // Fifty, with one of small machines: not one under the other for the sake of that one.
  expect(standing(740, 53, 23, 54, 28).cols).toBe(3);
  expect(standing(1100, 53, 23, 54, 28).cols).toBe(3);
  // A phone.
  expect(standing(300, 53, 23, 54, 28)).toEqual({ cols: 1, inRow: 13 });
});
