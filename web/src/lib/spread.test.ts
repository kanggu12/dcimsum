import { describe, expect, it } from "vitest";
import { spreadOf, versions } from "./spread";

describe("spreadOf", () => {
  it("counts machines into the steps of a measure, those outside into the outermost", () => {
    const s = spreadOf([0, 4, 5, 99, 100, 130, -3, null, undefined], 0, 100, 20);
    expect(s.counts[0]).toBe(3);
    expect(s.counts[1]).toBe(1);
    expect(s.counts[19]).toBe(3);
    expect(s.n).toBe(7);
    expect(s.median).toBe(5);
    expect(s.most).toBe(130);
  });
  it("has nothing in the middle of nothing", () => {
    expect(spreadOf([null], 0, 100, 10)).toMatchObject({ n: 0, median: null, most: null });
  });
});

describe("versions", () => {
  it("puts the newest first, numbers compared as numbers, and leaves out what has none", () => {
    const got = versions(["1.9.2", "1.20.0", "", "1.20.0", "2.0b", "2.0a"], (x) => x);
    expect(got.map((v) => `${v.version} ${v.items.length}`)).toEqual(["2.0b 1", "2.0a 1", "1.20.0 2", "1.9.2 1"]);
  });
});
