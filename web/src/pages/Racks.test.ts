import { expect, test } from "vitest";
import type { S } from "../api/client";
import { translate } from "../i18n";
import { rackCodes } from "../lib/health";
import type { CustomField } from "../lib/custom";
import { matching, short, sorted } from "./Racks";

const rack = (id: number, name: string, more: Partial<S["Rack"]> = {}) => ({ id, name, room_name: "Hall A", height_u: 42, used_u: 0, devices: 0, ...more }) as S["Rack"];

test("racks sort by when they were last checked, the never checked the oldest", () => {
  const racks = [rack(1, "A01"), rack(2, "A02"), rack(3, "A03"), rack(4, "A04")];
  const checked = new Map<number, S["RackChecked"]>([
    [1, { rack_id: 1, ended_at: "2026-12-20T10:00:00Z" } as unknown as S["RackChecked"]],
    [2, { rack_id: 2, ended_at: null } as unknown as S["RackChecked"]],
    [3, { rack_id: 3, ended_at: "2026-11-02T10:00:00Z" } as unknown as S["RackChecked"]],
  ]);
  // A04 is not in the answer: it says nothing and goes last either way.
  expect(sorted(racks, "checked", checked).map((r) => r.name)).toEqual(["A02", "A03", "A01", "A04"]);
  expect(sorted(racks, "-checked", checked).map((r) => r.name)).toEqual(["A01", "A03", "A02", "A04"]);
  // Before the checks are known, the usual order.
  expect(sorted(racks, "checked").map((r) => r.name)).toEqual(["A01", "A02", "A03", "A04"]);
});

test("what is open on a rack itself counts among its issues", () => {
  const stats = (critical: number, warning: number) => ({ critical, warning, drift: 0, failing: 0, power_read: 0 }) as S["RackStats"];
  const racks = [rack(1, "A01", { stats: stats(0, 0) }), rack(2, "A02", { stats: stats(0, 1) }), rack(3, "A03", { stats: stats(0, 1), own_health: "warning" }), rack(4, "A04", { stats: stats(1, 0) })];
  expect(sorted(racks, "-issues").map((r) => r.name)).toEqual(["A04", "A03", "A02", "A01"]);
});

test("each kind of issue of a rack itself has words of its own", () => {
  for (const c of rackCodes) {
    expect(short[c], c).toBeTruthy();
    expect(translate("en", short[c]!), c).not.toBe(short[c]);
  }
  expect(new Set(rackCodes.map((c) => short[c])).size).toBe(rackCodes.length);
});

test("racks sort by a custom field and are found by its value", () => {
  const team = { id: 1, key: "team", name: "Team", kind: "choice", targets: ["rack"], choices: ["Research", "Operations"] } as unknown as CustomField;
  const rent = { id: 2, key: "rent", name: "Rent", kind: "number", targets: ["rack"] } as unknown as CustomField;
  const racks = [rack(1, "A01", { fields: { team: "Operations", rent: 9 } }), rack(2, "A02"), rack(3, "A03", { fields: { team: "Research", rent: 100 } }), rack(4, "A04", { fields: { team: "Research", rent: 20 } })];
  const by = (sort: string) => sorted(racks, sort, undefined, [team, rent]).map((r) => r.name);
  // By the order of the choices, and one with none last either way.
  expect(by("field.team")).toEqual(["A03", "A04", "A01", "A02"]);
  expect(by("-field.team")).toEqual(["A01", "A03", "A04", "A02"]);
  expect(by("field.rent")).toEqual(["A01", "A04", "A03", "A02"]);
  expect(matching(racks, "operations").map((r) => r.name)).toEqual(["A01"]);
});
