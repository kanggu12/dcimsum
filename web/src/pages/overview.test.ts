import { expect, test } from "vitest";
import { ranked } from "./Overview";

test("the lists of racks are as long as what is beside them is high, and no longer", () => {
  for (const deep of [1, 2])
    for (const w of [2400, 2560, 3200]) {
      let last = 0;
      for (let room = 200; room <= 1200; room += 13) {
        const n = ranked(w, room, deep);
        const all = n.reduce((a, b) => a + b, 0);
        expect(all).toBeGreaterThanOrEqual(last);
        last = all;
        expect(Math.min(...n)).toBeGreaterThanOrEqual(3);
      }
      expect(last).toBeGreaterThan(20);
    }
  expect(ranked(2300, 5000, 2)).toEqual([4, 3, 3]);
});
