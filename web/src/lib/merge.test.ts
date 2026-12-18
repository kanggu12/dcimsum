import { describe, expect, it } from "vitest";
import { mergeMine } from "./merge";

describe("keeping my changes over a newer version", () => {
  const start = { name: "db-01", notes: "", serial: "", tags: ["a"], port: 22 as number | null };
  it("keeps what I changed and what they changed", () => {
    const mine = { ...start, notes: "mine" };
    const theirs = { ...start, serial: "THEIRS" };
    expect(mergeMine(start, mine, theirs)).toEqual({ ...start, notes: "mine", serial: "THEIRS" });
  });
  it("puts mine over theirs where we both changed a field", () => {
    expect(mergeMine(start, { ...start, notes: "mine" }, { ...start, notes: "theirs" }).notes).toBe("mine");
  });
  it("compares lists whole", () => {
    expect(mergeMine(start, { ...start, tags: ["a", "b"] }, { ...start, tags: ["c"] }).tags).toEqual(["a", "b"]);
    expect(mergeMine(start, { ...start, tags: ["a"] }, { ...start, tags: ["c"] }).tags).toEqual(["c"]);
  });
  it("keeps a field set back to how it started as theirs", () => {
    // Typed and typed away again: not a change of mine.
    expect(mergeMine(start, { ...start }, { ...start, notes: "theirs" }).notes).toBe("theirs");
  });
  it("reads null and undefined alike", () => {
    const s = { a: null as string | null | undefined };
    expect(mergeMine(s, { a: undefined }, { a: "theirs" }).a).toBe("theirs");
  });
  it("keeps a field of the form the newer version does not name", () => {
    const s = { a: 1, b: 2 } as { a: number; b?: number };
    expect(mergeMine(s, { a: 1, b: 2 }, { a: 5 })).toEqual({ a: 5, b: 2 });
  });
  it("keeps fields of the newer version the form does not have", () => {
    const s = { a: 1 } as Record<string, number>;
    expect(mergeMine(s, { a: 3 }, { a: 1, x: 9 })).toEqual({ a: 3, x: 9 });
  });
});
