import { describe, expect, it } from "vitest";
import { shareOf } from "./rest";

describe("the height of the rows of panes", () => {
  const rows = [
    { weight: 58, least: 280 },
    { weight: 42, least: 236 },
  ];
  it("fills what there is", () => {
    for (const rest of [600, 726, 901, 1400]) expect(shareOf(rest, 16, rows).reduce((a, b) => a + b, 16)).toBe(rest);
  });
  it("is never less than each needs", () => {
    expect(shareOf(300, 16, rows)).toEqual([280, 236]);
    const [a, b] = shareOf(560, 16, rows);
    expect(a).toBeGreaterThanOrEqual(280);
    expect(b).toBeGreaterThanOrEqual(236);
  });
});
