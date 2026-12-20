import { describe, expect, it } from "vitest";
import { translate } from "../i18n";
import { comparePath, idsIn, onlyDiffering, whyNot, wordsOf, type Line } from "./compare";
import type { CatalogFact } from "./facts";

const t = (key: string, vars?: Record<string, string | number>) => translate("en", key, vars);

describe("comparing devices", () => {
  it("reads the devices of an address", () => {
    expect(idsIn("7,3,7,x,0,-1,2.5,")).toEqual([7, 3]);
    expect(idsIn(null)).toEqual([]);
    // No more than fit beside each other.
    expect(idsIn("1,2,3,4,5,6,7,8,9")).toHaveLength(8);
    expect(comparePath([7, 3])).toBe("/devices/compare?ids=7,3");
  });

  it("starts with the lines that differ where more than two are alike for each", () => {
    expect(onlyDiffering(130, 4)).toBe(true);
    expect(onlyDiffering(8, 4)).toBe(false);
    expect(onlyDiffering(9, 4)).toBe(true);
    // All alike: the page says so.
    expect(onlyDiffering(40, 0)).toBe(true);
    expect(onlyDiffering(0, 0)).toBe(false);
  });

  it("writes a part in a few words, and the others where they differ", () => {
    const dimms = {
      key: "memory.dimms",
      type: "table",
      source: "ssh",
      group: "memory",
      columns: [
        { key: "size_bytes", type: "integer", unit: "bytes" },
        { key: "type", type: "string" },
        { key: "form_factor", type: "string" },
        { key: "speed_mts", type: "integer" },
        { key: "part_number", type: "string" },
        { key: "rank", type: "integer" },
      ],
    } as unknown as CatalogFact;
    const row = { size_bytes: 68719476736, type: "DDR5", form_factor: "DIMM", speed_mts: 5600, part_number: "M321", rank: 2 };
    const line = { key: "memory.dimms", cells: [{ value: row, odd: false }, { value: { ...row, rank: 1 }, odd: true, odd_in: ["rank"] }] } as unknown as Line;
    expect(wordsOf(line, line.cells[1]!, dimms, "en", t)).toEqual([
      { key: "size_bytes", text: "64 GiB", odd: false },
      { key: "type", text: "DDR5", odd: false },
      { key: "speed_mts", text: "Speed, MT/s 5,600", odd: false },
      { key: "part_number", text: "M321", odd: false },
      { key: "rank", text: "Rank 1", odd: true },
    ]);
    expect(wordsOf({ ...line, cells: [line.cells[0]!] }, line.cells[0]!, dimms, "en", t).map((w) => w.key)).not.toContain("rank");
    expect(wordsOf(line, { value: null, odd: true, why: "none" }, dimms, "en", t)).toEqual([]);
  });

  it("says why there is no value", () => {
    expect([whyNot("none", t), whyNot("not_collected", t), whyNot("needs_root", t)]).toEqual(["None", "Not collected", "Requires root"]);
  });
});
