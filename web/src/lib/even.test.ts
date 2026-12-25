import { expect, test } from "vitest";
import { evenly } from "./even";

// at is how many columns a class list gives at a width, and how many the first cell takes.
const at = (classes: string, width: number, what: RegExp) => {
  let n = 0;
  for (const c of classes.split(" ")) {
    const m = what.exec(c);
    if (!m) continue;
    // A window of 1024 px (lg) has a pane of 974 inside.
    const min = /@min-\[(\d+)px\]/.exec(c) ?? (/(^|:)lg:/.test(c) ? ["", "974"] : null);
    const max = /@max-\[(\d+)px\]/.exec(c) ?? (/(^|:)max-lg:/.test(c) ? ["", "974"] : null);
    if ((!min || width >= Number(min[1])) && (!max || width < Number(max[1]))) n = Number(m[1]);
  }
  return n;
};

test("the lines of a row of figures come out even at every width", () => {
  for (let cells = 1; cells <= 8; cells++)
    for (let width = 280; width <= 3200; width += 20) {
      const { grid, lead } = evenly(cells);
      const columns = at(grid, width, /grid-cols-(\d)/);
      const first = at(lead, width, /col-span-(\d)/) || 1;
      expect(columns, `${cells} cells at ${width}`).toBeGreaterThan(0);
      expect((cells - 1 + first) % columns, `${cells} cells in ${columns} columns at ${width}`).toBe(0);
      expect(first).toBeLessThanOrEqual(columns);
    }
});

test("a wider place never has fewer columns, and none is narrower than its figure", () => {
  for (let cells = 2; cells <= 8; cells++) {
    let last = 0;
    for (let width = 280; width <= 3200; width += 10) {
      const columns = at(evenly(cells).grid, width, /grid-cols-(\d)/);
      expect(columns).toBeGreaterThanOrEqual(last);
      expect(width / columns, `${cells} cells at ${width}`).toBeGreaterThanOrEqual(140);
      last = columns;
    }
  }
});
