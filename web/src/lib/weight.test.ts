import { describe, expect, test } from "vitest";
import { tooHeavy, weigh } from "./weight";

describe("the weight of a rack", () => {
  test("is of the devices that have one, and says how many have none", () => {
    expect(weigh([{ weight_kg: 32.45 }, { weight_kg: null }, { weight_kg: 10 }, {}])).toEqual({ kg: 42.45, unweighed: 2 });
    expect(weigh([{ weight_kg: null }])).toEqual({ kg: null, unweighed: 1 });
    expect(weigh([])).toEqual({ kg: null, unweighed: 0 });
  });

  test("is over the limit past it, and not at it", () => {
    const ten = weigh(Array.from({ length: 10 }, () => ({ weight_kg: 0.1 })));
    expect(ten.kg).toBe(1);
    expect(tooHeavy(ten.kg, 1)).toBe(false);
    expect(tooHeavy(1.001, 1)).toBe(true);
    expect(tooHeavy(900, null)).toBe(false);
    expect(tooHeavy(null, 10)).toBe(false);
  });
});
