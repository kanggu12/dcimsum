import { describe, expect, it } from "vitest";
import { heatOf, heatStops, shadeOf, STEPS } from "./hues";

describe("shades", () => {
  it("go from little to much and stay inside", () => {
    expect(shadeOf("watt", 0).key).toBe("watt0");
    expect(shadeOf("watt", 1).key).toBe(`watt${STEPS}`);
    expect(shadeOf("load", 3)).toEqual(shadeOf("load", 1));
    expect(shadeOf("load", -1)).toEqual(shadeOf("load", 0));
    expect(shadeOf("room", 0.5).css).toContain("50%");
  });
});

describe("heat", () => {
  const w = { low: 15, warm: 32, hot: 40 };
  it("takes the colours of the limits exactly at them", () => {
    expect(heatOf(31.9, w).key).toBe(`heat${STEPS}`);
    expect(heatOf(32, w).key).toBe("warm");
    expect(heatOf(39.9, w).key).toBe("warm");
    expect(heatOf(40, w).key).toBe("hot");
    expect(heatOf(5, w).key).toBe("heat0");
  });
  it("has a shade with no limit set", () => {
    expect(heatOf(45, { low: 15 }).key).toBe(`heat${STEPS}`);
    expect(heatOf(60, { low: 20, top: 95 }).key).toBe("heat4");
  });
  it("cuts a line at the limits that it crosses", () => {
    const stops = heatStops(20, 50, w);
    expect(stops.map((s) => +s.at.toFixed(2))).toEqual([0, 0.33, 0.33, 0.6, 0.6, 1]);
    expect(stops[1]!.css).toBe("var(--bad-dot)");
    expect(stops[2]!.css).toBe("var(--warn-dot)");
    // Below every limit there is nothing to cut.
    expect(heatStops(18, 25, w)).toHaveLength(2);
    // With a limit at the very top, what is under it has the colour of what is under it.
    const top = heatStops(20, 32, w);
    expect(top.map((s) => s.at)).toEqual([0, 0, 0, 1]);
    expect(top[2]!.css).toBe("var(--mild)");
    for (let i = 1; i < stops.length; i++) expect(stops[i]!.at).toBeGreaterThanOrEqual(stops[i - 1]!.at);
  });
});
