import { expect, test } from "vitest";
import { cellsOf } from "./flow";

const row = (n: number, wide: number, y = 0) => Array.from({ length: n }, (_, i) => ({ x: i * wide, y }));

test("panes that only grow with the window stay in their cells", () => {
  expect(cellsOf(row(4, 300))).toEqual(cellsOf(row(4, 212.4)));
  expect(cellsOf([...row(2, 500), ...row(2, 500, 300)])).toEqual(cellsOf([...row(2, 430), ...row(2, 430, 344)]));
});

test("one that goes to the next line is in another cell", () => {
  const four = cellsOf(row(4, 300));
  const two = cellsOf([...row(2, 500), ...row(2, 500, 200)]);
  expect(four).toEqual(["0/0", "1/0", "2/0", "3/0"]);
  expect(two).toEqual(["0/0", "1/0", "0/1", "1/1"]);
});

test("corners a hair apart are on one line", () => {
  expect(cellsOf([{ x: 0, y: 0 }, { x: 0.4, y: 100 }, { x: 300, y: 1.5 }])).toEqual(["0/0", "0/1", "1/0"]);
});
