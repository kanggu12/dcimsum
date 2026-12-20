import { describe, expect, it } from "vitest";
import { heatOfMachine } from "./intake";

const line = (label: string, ...avg: (number | null)[]) => ({ label, avg });
const names = (l: { label: string }[]) => l.map((x) => x.label);

describe("heatOfMachine", () => {
  it("draws the intake once, and the inlets of the parts inside", () => {
    const { air, inside } = heatOfMachine([line("", 24, 25)], [line("PS 1 Inlet", 31, 32), line("Inlet Temp", 24, 25), line("PS 2 Inlet", 33, 33), line("Exhaust Temp", 40, 41)]);
    expect(names(air)).toEqual([""]);
    expect(names(inside)).toEqual(["PS 1 Inlet", "PS 2 Inlet", "Exhaust Temp"]);
  });
  it("leaves nothing out when no sensor reads as the intake does", () => {
    expect(names(heatOfMachine([line("", 24)], [line("PS 1 Inlet", 35), line("CPU 1", 60)]).inside)).toEqual(["PS 1 Inlet", "CPU 1"]);
  });
  it("goes by the names where no intake is told", () => {
    const { air, inside } = heatOfMachine(undefined, [line("Inlet Temp", 24), line("CPU 1", 60)]);
    expect([names(air), names(inside)]).toEqual([["Inlet Temp"], ["CPU 1"]]);
  });
});
