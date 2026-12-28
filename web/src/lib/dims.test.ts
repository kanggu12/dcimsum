import { describe, expect, it } from "vitest";
import cases from "./dims.cases.json";
import { chainOf, lettered, millimetres, readable, withInRow } from "./dims";

// The cases are the server's too: the plan it exports has the same lengths on it.
const chain = (n: number) => chainOf(cases.chains[n]!.boxes, cases.chains[n]!.long, cases.chains[n]!.axis as "x" | "y");

describe("the rows", () => {
  cases.rows.forEach((c) =>
    it(c.name, () => {
      expect(withInRow(c.racks, c.cooling)).toHaveLength(c.racks.length + c.want);
    }),
  );
});

describe("the lengths along a side of the room", () => {
  cases.chains.forEach((c, n) =>
    it(c.name, () => {
      expect(chain(n).map((r) => [r.full, Math.round((r.to - r.from) * 10) / 10])).toEqual(c.want);
    }),
  );
  it("add up to the whole side, each beginning where the last one ends", () => {
    cases.chains.forEach((c, n) => {
      const runs = chain(n);
      if (!runs.length) return;
      expect([runs[0]!.from, runs.at(-1)!.to]).toEqual([0, c.long]);
      runs.slice(1).forEach((r, i) => expect(r.from).toBe(runs[i]!.to));
    });
  });
});

describe("the numbers of a chain", () => {
  it("are millimetres, as a drawing has them", () => {
    expect([450, 1000, 1205.4, 12000, 1234567].map(millimetres)).toEqual(["450", "1,000", "1,205", "12,000", "1,234,567"]);
  });
  cases.letters.forEach((c) =>
    it(c.name, () => {
      const l = lettered(chain(c.chain), c.s, c.letter);
      expect(l.map((x) => x.side)).toEqual(c.want);
      expect(readable(l)).toBe(c.readable);
    }),
  );
  it("never lie over one another on the far side of the line, nor past the end of the room", () => {
    for (let s = 0.004; s < 0.2; s *= 1.1)
      cases.chains.forEach((c, n) => {
        const under = lettered(chain(n), s, 6.6).filter((x) => x.side === "under");
        under.filter((u) => c.long * s > u.wide + 8).forEach((u) => expect(Math.min(u.at, c.long * s - u.at) - u.wide / 2).toBeGreaterThan(3.9));
        under.slice(1).forEach((u, i) => expect(u.at - u.wide / 2).toBeGreaterThan(under[i]!.at + under[i]!.wide / 2));
      });
  });
});
