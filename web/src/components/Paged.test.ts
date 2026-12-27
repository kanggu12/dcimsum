import { describe, expect, it } from "vitest";
import { ofPage, pieceOf } from "./Paged";

describe("a page of a list that is asked for in pieces", () => {
  it("is of one piece, or of the end of one and the start of the next", () => {
    expect(pieceOf(0, 16, 50, 111)).toEqual({ from: 0, piece: 50, two: false });
    expect(pieceOf(48, 16, 50, 111)).toEqual({ from: 0, piece: 50, two: true });
    expect(pieceOf(64, 16, 50, 111)).toEqual({ from: 50, piece: 50, two: false });
    // The last page ends with the list.
    expect(pieceOf(48, 16, 50, 50)).toEqual({ from: 0, piece: 50, two: false });
    // A page longer than a piece is a piece.
    expect(pieceOf(100, 100, 50, 640)).toEqual({ from: 100, piece: 100, two: false });
  });
  it("has all that is of a thing", () => {
    const items = ["a1", "a2", "b1", "c1", "c2", "c3", "d1"];
    const by = (s: string) => s[0];
    expect(ofPage(items, 0, 2, by)).toEqual(["a1", "a2", "b1"]);
    expect(ofPage(items, 2, 2, by)).toEqual(["c1", "c2", "c3", "d1"]);
    expect(ofPage(items, 2, 2)).toEqual(["b1", "c1"]);
  });
});
