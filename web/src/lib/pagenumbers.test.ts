import { describe, expect, it, test } from "vitest";
import { pagesOf, standing } from "./pagenumbers";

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

describe("which page it is", () => {
  const said = (offset: number, limit: number, total: number) => {
    const s = standing(offset, limit, total);
    return `${s.page} of ${s.pages}`;
  };
  it("is as always where the pages are of one length", () => {
    expect([said(0, 50, 0), said(0, 50, 50), said(0, 50, 51), said(50, 50, 51), said(100, 50, 640)]).toEqual(["1 of 1", "1 of 1", "1 of 2", "2 of 2", "3 of 13"]);
    expect([1, 2, 13].map(standing(100, 50, 640).at)).toEqual([0, 50, 600]);
  });
  it("goes on where the page before ended, though this one is shorter", () => {
    // Five on the first page, and room for four on the second, of eleven.
    expect(said(5, 4, 11)).toBe("2 of 3");
    expect(standing(5, 4, 11).at(3)).toBe(9);
    expect(standing(5, 4, 11).at(1)).toBe(0);
    // The last one has no page after it.
    expect(said(5, 4, 9)).toBe("2 of 2");
    // And one of less than half such a page is still the second.
    expect(said(5, 20, 30)).toBe("2 of 3");
  });
});
