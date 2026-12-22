import { describe, expect, it } from "vitest";
import { breakersFrom, nextCircuit } from "./circuits";

const c = (id: number, name: string, more = {}) => ({ id, panel_id: 1, name, breaker: "", volts: 230, amps: 32, phases: 1, ...more });

describe("the next circuit of a panel", () => {
  it("counts on from the last, and is like the one before it", () => {
    const list = [c(1, "A1-09", { breaker: "9" }), c(2, "A1-10", { breaker: "10", volts: 220, amps: 20 }), c(3, "X-1", { panel_id: 2 })];
    expect(nextCircuit(list, { id: 1, volts: 400, phases: 3 }, 230)).toEqual({ name: "A1-11", breaker: "11", volts: "220", amps: "20", phases: 1 });
  });
  it("takes the voltage of the panel for its first, between a phase and neutral", () => {
    expect(nextCircuit([], { id: 1, volts: 380, phases: 3 }, 230)).toMatchObject({ name: "", volts: "220", amps: "" });
    expect(nextCircuit([], { id: 1, volts: 208, phases: 3 }, 230).volts).toBe("208");
    // A panel that says none: what the last circuit anywhere has, or else what the site is likely to.
    expect(nextCircuit([c(3, "X-1", { panel_id: 2, volts: 220 })], { id: 1, volts: null }, 230).volts).toBe("220");
    expect(nextCircuit([], undefined, 220).volts).toBe("220");
    // Three phases picked on a panel whose circuits have one.
    expect(nextCircuit([c(1, "A1-01", { volts: 220 })], { id: 1, volts: 380, phases: 3 }, 230, 3)).toMatchObject({ volts: "380", phases: 3 });
  });
  it("counts the breakers on by their poles", () => {
    expect(breakersFrom("9", 3)).toEqual(["9", "10", "11"]);
    expect(breakersFrom("1,3,5", 3)).toEqual(["1,3,5", "7,9,11", "13,15,17"]);
    expect(breakersFrom("Q1", 2)).toEqual(["Q1", ""]);
  });
});
