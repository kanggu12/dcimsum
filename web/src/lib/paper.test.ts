import { expect, test } from "vitest";
import { sheetsFor } from "./paper";

test("labels fill a sheet from side to side and down", () => {
  // Three of 50 mm beside each other, and ten rows of 25 mm.
  expect(sheetsFor(1, 50, 25)).toBe(1);
  expect(sheetsFor(30, 50, 25)).toBe(1);
  expect(sheetsFor(31, 50, 25)).toBe(2);
  expect(sheetsFor(0, 50, 25)).toBe(0);
});

test("one as large as the sheet has it alone", () => {
  expect(sheetsFor(3, 300, 300)).toBe(3);
});
