import { describe, expect, it } from "vitest";
import { mergePicks, type Pick } from "./choices";

let id = 0;
// "a>b" is the value a that is called b now, "+c" one that is new.
const list = (s: string): Pick[] => s.split(" ").filter(Boolean).map((w) => (w.startsWith("+") ? { id: ++id, was: "", name: w.slice(1) } : { id: ++id, was: w.split(">")[0]!, name: w.split(">").at(-1)! }));
const told = (l: Pick[]) => l.map((p) => (!p.was ? `+${p.name}` : p.was === p.name ? p.name : `${p.was}>${p.name}`)).join(" ");

describe("the values of a field that two people changed", () => {
  for (const [what, mine, current, want] of [
    ["I renamed one, they another", "daily weekly>each-week", "every-day weekly", "every-day weekly>each-week"],
    ["they added one", "daily weekly>each-week", "daily weekly monthly", "daily weekly>each-week monthly"],
    ["I took one away, they renamed another", "daily", "daily each-week", "daily each-week"],
    ["I took one away that they left", "daily", "daily weekly monthly", "daily monthly"],
    ["they took one away that I left", "daily weekly>each-week", "weekly", "weekly>each-week"],
    ["they took away the one I renamed", "daily weekly>each-week", "daily", "daily +each-week"],
    ["both added", "daily weekly +never", "daily weekly monthly", "daily weekly monthly +never"],
    ["both added the same", "daily weekly +Monthly", "daily weekly monthly", "daily weekly monthly"],
    ["I turned them round, they put one between", "weekly daily", "daily monthly weekly", "weekly daily monthly"],
  ] as const)
    it(what, () => expect(told(mergePicks(list("daily weekly"), list(mine), list(current)))).toBe(want));
});
