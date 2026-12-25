import { expect, test } from "vitest";
import { doubled, rowsOf } from "./Now";

test("in two columns no cell of a device stands alone in its line", () => {
  for (let n = 0; n <= 9; n++)
    for (const wide of [false, true]) {
      const cells = [...Array.from({ length: n }, () => ({})), ...(wide ? [{ wide: true }] : [])];
      const list = rowsOf(cells).map((r) => r.cell);
      let column = 0;
      for (const [i, two] of doubled(list).entries()) {
        // One of both columns begins a line, or the one before it was left alone.
        if (two) expect(column, `${n} cells, ${i}`).toBe(0);
        else column = 1 - column;
      }
      expect(column, `${n} cells${wide ? " and a wide one" : ""}`).toBe(0);
    }
});
