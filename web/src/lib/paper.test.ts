import { expect, test } from "vitest";
import { sheetsFor } from "./paper";

test("labels fill a sheet from side to side and down", () => {
  // Three of 50 mm beside each other, and ten rows of 25 mm.
  expect(sheetsFor(Array(1).fill([50, 25]))).toBe(1);
  expect(sheetsFor(Array(30).fill([50, 25]))).toBe(1);
  expect(sheetsFor(Array(31).fill([50, 25]))).toBe(2);
  expect(sheetsFor(Array(0).fill([50, 25]))).toBe(0);
});

test("one as large as the sheet has it alone", () => {
  expect(sheetsFor(Array(3).fill([300, 300]))).toBe(3);
});

test("a row is as high as the highest label in it, and the next begins under it", () => {
  // A rack's sign of 100 x 50 mm and three of 50 x 25: two and the sign do not share a row.
  expect(sheetsFor([[100, 50], [50, 25], [50, 25], [50, 25]])).toBe(1);
  // Five signs are five rows of 50 mm with one of 100 mm in each, and the next has no room.
  expect(sheetsFor(Array(5).fill([100, 50]))).toBe(1);
  expect(sheetsFor(Array(6).fill([100, 50]))).toBe(2);
});
