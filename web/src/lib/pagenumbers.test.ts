import { expect, test } from "vitest";
import { pagesOf } from "./pagenumbers";

const said = (page: number, pages: number, most: 5 | 7) => pagesOf(page, pages, most).map((p) => (typeof p === "number" ? p : "…")).join(" ");

test("all pages of a short list are named", () => {
  expect(said(1, 2, 7)).toBe("1 2");
  expect(said(4, 7, 7)).toBe("1 2 3 4 5 6 7");
  expect(said(5, 5, 5)).toBe("1 2 3 4 5");
});

test("of a long one the ends and those around the open one", () => {
  expect(said(1, 16, 7)).toBe("1 2 3 4 5 … 16");
  expect(said(4, 16, 7)).toBe("1 2 3 4 5 … 16");
  expect(said(5, 16, 7)).toBe("1 … 4 5 6 … 16");
  expect(said(12, 16, 7)).toBe("1 … 11 12 13 … 16");
  expect(said(13, 16, 7)).toBe("1 … 12 13 14 15 16");
  expect(said(3, 16, 5)).toBe("1 2 3 … 16");
  expect(said(4, 16, 5)).toBe("1 … 4 … 16");
  expect(said(14, 16, 5)).toBe("1 … 14 15 16");
});

test("they are as many on every page, the open one is among them, and none comes twice", () => {
  for (const most of [5, 7] as const)
    for (let pages = 1; pages <= 40; pages++)
      for (let page = 1; page <= pages; page++) {
        const all = pagesOf(page, pages, most);
        expect(all).toHaveLength(Math.min(pages, most));
        expect(all).toContain(page);
        expect(new Set(all).size).toBe(all.length);
        const numbers = all.filter((p) => typeof p === "number");
        expect(numbers).toEqual([...numbers].sort((a, b) => a - b));
      }
});
