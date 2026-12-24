import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { translate } from "../i18n";
import { countPorts, fromFacts, fromHere, fromLibrary, portType, sorted, toFill, wattText, whatText, type ModelRow } from "./models";

const row = (model: string, more: Partial<ModelRow> = {}): ModelRow =>
  ({
    id: 0, version: 0, manufacturer: "Dell", model, kind: "server", height_u: 1, full_depth: true, bays: 1, devices: 0, weight_kg: null, max_watts: null, seen_watts: null, power_inlets: null, pdu_outlets: null,
    panel_ports: null, end_of_sale: null, end_of_support: null, from: {}, own: {} as S["ModelSpec"], unweighed: 0, other_weight: 0, other_height: 0, no_inlets: 0, unrecorded: 0, ...more,
  }) as ModelRow;
const t = (key: string, vars?: Record<string, string | number>) => translate("en", key, vars);

describe("models", () => {
  it("counts the ports a line stands for", () => {
    expect(["eth0", "Eth1/[1-48]", "[1-2]/[1-4]", "p[01-24]", "p[9-1]", "", "x [Side B]"].map(countPorts)).toEqual([1, 48, 8, 24, 0, 0, 1]);
  });
  it("puts a model that does not say last, either way", () => {
    const list = [row("R1", { devices: 3 }), row("R2", { weight_kg: 5 }), row("R10", { weight_kg: 9 })];
    const names = (sort: string) => sorted(list, sort).map((m) => m.model);
    expect(names("weight")).toEqual(["R2", "R10", "R1"]);
    expect(names("-weight")).toEqual(["R10", "R2", "R1"]);
    expect(names("model")).toEqual(["R1", "R2", "R10"]);
    // One unit that nobody said is no height.
    expect(sorted([row("a"), row("b", { height_u: 2, from: { height_u: "own" } })], "height").map((m) => m.model)).toEqual(["b", "a"]);
  });
  it("takes nothing that nobody knows", () => {
    const m = fromHere(row("R1", { height_u: 1, weight_kg: 12.5, from: { weight_kg: "devices" } }));
    expect(m).toMatchObject({ weight_kg: 12.5, from: "devices" });
    expect(m.height_u).toBeUndefined();
    expect(m.kind).toBeUndefined();
    const lib = fromLibrary({ manufacturer: "Dell", model: "R760", kind: "server", height_u: 2, full_depth: true, weight_kg: 25.1, max_watts: null, power_inlets: 2, pdu_outlets: null, panel_ports: null });
    expect(whatText(t, "en", lib)).toBe("2U, 25.1 kg, 2 power inlets");
    expect(whatText(t, "en", { kind: "pdu", height_u: 0, pdu_outlets: 24, power_inlets: 1 })).toBe("0U, 24 outlets");
    expect(fromFacts({ from: {} } as S["ModelFacts"])).toBeUndefined();
  });
  it("writes watts, and nothing for none", () => {
    expect(wattText("en", 1400)).toBe("1,400 W");
    expect(wattText("en", null)).toBe("");
  });
  it("counts what there is to fill in", () => {
    // Of a model whose weight nobody knows there is none to put into its devices.
    expect(toFill(row("a", { unweighed: 4 }))).toBe(0);
    expect(toFill(row("a", { unweighed: 4, other_height: 1, from: { weight_kg: "own" } }))).toBe(5);
  });
  it("writes the types of ports as people do", () => {
    expect([portType("10gbase-x-sfpp"), portType("nema-5-15r"), portType(undefined)]).toEqual(["SFP+ 10G", "nema-5-15r", ""]);
  });
});
