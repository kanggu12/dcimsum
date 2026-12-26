import { expect, test } from "vitest";
import { moved, type Row } from "./alive";

const rows = (...ids: string[]): Row[] => ids.map((id) => ({ id, high: 40 }));

test("a row that comes has those under it begin higher, and one that goes lower", () => {
  expect(moved(rows("a", "b"), rows("n", "a", "b"))).toEqual({ came: ["n"], gone: 0, from: new Map([["a", -40], ["b", -40]]) });
  expect(moved(rows("a", "b", "c"), rows("a", "c"))).toEqual({ came: [], gone: 1, from: new Map([["c", 40]]) });
});

test("one for one leaves the others where they are", () => {
  expect(moved(rows("a", "b", "c"), rows("a", "n", "c"))).toEqual({ came: ["n"], gone: 1, from: new Map() });
  // Of a page of so many the last one goes as the first comes.
  expect(moved(rows("a", "b", "c"), rows("n", "a", "b"))?.from).toEqual(new Map([["a", -40], ["b", -40]]));
});

test("another order is another list", () => {
  expect(moved(rows("a", "b"), rows("b", "a"))).toBeNull();
  expect(moved(rows("a", "b"), rows("a", "b"))).toEqual({ came: [], gone: 0, from: new Map() });
});
