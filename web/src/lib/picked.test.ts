import { describe, expect, it } from "vitest";
import { allOf, keptIn, pageToggled, settled, toggled, type Picked } from "./picked";

type D = { id: number; version: number };
const d = (id: number, version = 1): D => ({ id, version });
const of = (...l: D[]): Picked<D> => new Map(l.map((x) => [x.id, x]));
const ids = (p: Picked<D>) => [...p.keys()].sort((a, b) => a - b);

describe("what is picked in a list of pages", () => {
  const [one, two] = [[d(1), d(2)], [d(3), d(4)]];
  it("keeps what was picked on another page", () => {
    const first = pageToggled(of(), one);
    const both = pageToggled(first, two);
    expect(ids(both)).toEqual([1, 2, 3, 4]);
    expect(allOf(both, two)).toBe(true);
    expect(ids(pageToggled(both, two))).toEqual([1, 2]);
    expect(ids(toggled(both, d(3)))).toEqual([1, 2, 4]);
    expect(allOf(of(), [])).toBe(false);
  });
  it("drops what a page no longer has when all of it was there", () => {
    const { picked, ask } = settled(of(d(1), d(2)), [d(2, 2)], true, new Set([1, 2]));
    expect([...picked.values()]).toEqual([d(2, 2)]);
    expect(ask).toBe(false);
  });
  it("keeps those of other pages, with the page's own as they are now, and asks when one can be gone", () => {
    const was = of(d(1), d(3));
    const calm = settled(was, [d(3, 5), d(4)], false, new Set([3, 4]));
    expect(calm.picked.get(3)).toEqual(d(3, 5));
    expect(ids(calm.picked)).toEqual([1, 3]);
    expect(calm.ask).toBe(false);
    expect(settled(was, [d(3), d(4)], true, new Set([3, 4])).ask).toBe(true);
    expect([...keptIn(was, [d(1, 7), d(4)]).values()]).toEqual([d(1, 7)]);
  });
  it("keeps all of a page when the next one comes into sight", () => {
    const was = of(d(1), d(2));
    expect(settled(was, two, false, new Set())).toEqual({ picked: was, ask: false });
  });
  it("is the same object while nothing changed, so that a list read again draws nothing anew", () => {
    const was = of(one[0]!, two[0]!);
    expect(settled(was, one, false, new Set([1, 2])).picked).toBe(was);
  });
});
