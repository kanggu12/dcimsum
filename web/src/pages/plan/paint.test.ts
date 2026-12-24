import { expect, test } from "vitest";
import type { S } from "../../api/client";
import cases from "./paint.cases.json";
import { degrees, densest, deviceTint, legend, levels, look, paints, rackHealth, rackState, rackStats, rackTrouble, scaleOf, slatsOf, teamKinds } from "./paint";

const rack = (id: number, status: string) => ({ id, status, height_u: 42, used_u: 0 }) as S["Rack"];
const device = (rack_id: number, status: string) => ({ rack_id, status, drift_count: 0, height_u: 1, nodes: [], observed: {} }) as unknown as S["Device"];

test("a rack shows the worst of itself and its devices", () => {
  expect(rackState("failed", "active")).toBe("failed");
  expect(rackState("active", "failed")).toBe("failed");
  expect(rackState("offline", "failed")).toBe("failed");
  expect(rackState("failed", null)).toBe("failed");
  // A plan says how the rack came to be, and the devices that are in it what it is now.
  expect(rackState("planned", "active")).toBe("active");
  expect(rackState("staged", "active")).toBe("active");
  expect(look("status", rack(1, "failed"), rackStats([device(1, "active")]).get(1), []).key).toBe("failed");
});

test("a rack is as well as the worst of its devices in service", () => {
  const of = (...d: [string, string][]) => rackStats(d.map(([status, health]) => ({ ...device(1, status), health }) as S["Device"])).get(1);
  expect(rackHealth("active", of(["active", "ok"], ["active", "critical"], ["active", "warning"]))).toBe("critical");
  expect(rackHealth("active", of(["active", "ok"], ["staged", "warning"]))).toBe("warning");
  expect(rackHealth("active", of(["active", "ok"], ["active", "unknown"]))).toBe("ok");
  expect(rackHealth("active", of(["active", "unknown"], ["planned", "unknown"]))).toBe("unknown");
  // Nobody expects to hear from what is not in service.
  expect(rackHealth("active", of(["offline", "unknown"]))).toBe("idle");
  expect(rackHealth("planned", of(["planned", "unknown"]))).toBe("planned");
  expect(rackHealth("active", of(["failed", "unknown"]))).toBe("critical");
  expect(rackHealth("failed", undefined)).toBe("critical");
  expect(rackHealth("active", undefined)).toBe("empty");
  // A list of racks says the same of them without their devices.
  const told = (status: string, worst_status: string, worst_health: string) => rackTrouble({ ...rack(1, status), worst_status, worst_health } as S["Rack"]);
  expect([told("active", "failed", ""), told("failed", "", ""), told("active", "active", "warning"), told("active", "offline", "")]).toEqual(["critical", "critical", "warning", null]);
  // What is open on the rack itself, its check at the rack overdue, is a trouble of it as well.
  expect(rackTrouble({ ...rack(1, "active"), worst_status: "active", worst_health: "ok", own_health: "warning" } as S["Rack"])).toBe("warning");
});

test("power stands as high as its share of the budget, or of the most a rack draws", () => {
  const read = (rack_id: number, power_watts: number, inlet_c: number) => ({ rack_id, status: "active", drift_count: 0, height_u: 1, nodes: [], observed: { power_state: "on", power_watts, inlet_c } }) as unknown as S["Device"];
  const stats = rackStats([read(1, 4000, 20), read(2, 9500, 25), read(3, 12000, 40)]);
  const of = (budgets: (number | null)[]) => budgets.map((power_budget_w, i) => ({ ...rack(i + 1, "active"), power_budget_w }) as S["Rack"]);
  // What the PDUs of a rack measure is its power, with what its devices do not say.
  expect(rackStats([read(1, 4000, 20), read(2, 9500, 25)], [{ ...rack(1, "active"), pdu_power_w: 4300 }, { ...rack(2, "active"), pdu_power_w: null }] as S["Rack"][]).get(1)!.watts).toBe(4300);
  const gauges = (racks: S["Rack"][]) => racks.map((r) => look("power", r, stats.get(r.id), [], scaleOf("power", racks, stats)));
  // Every rack has a budget: each against its own, golden past nine tenths of it.
  const own = gauges(of([10000, 10000, 10000]));
  expect(own.map((l) => l.gauge)).toEqual([0.4, 0.95, 1]);
  expect(levels(own[1]!).over).toBeCloseTo(0.05);
  expect(own[2]!.key).toBe("over");
  // One without: all against the most one draws, and the most is no trouble.
  const most = gauges(of([10000, null, 20000]));
  expect(most.map((l) => +l.gauge!.toFixed(2))).toEqual([0.33, 0.79, 1]);
  expect(levels(most[2]!)).toEqual({ base: 1, over: 0 });
  // Temperatures stand on one scale in every room, full where one is critical.
  expect(of([null, null, null]).map((r) => look("temp", r, stats.get(r.id), []).gauge)).toEqual([0.2, 0.4, 1]);
  expect(scaleOf("power", of([null]), new Map())).toBe(null);
});

test("weight stands as high as its share of the limit, and says when a part of it is not known", () => {
  const of = (rack_id: number, weight_kg: number | null) => ({ ...device(rack_id, "active"), height_u: 2, weight_kg }) as unknown as S["Device"];
  const devices = [of(1, 600), of(2, 300), of(2, null), of(3, 1200), of(3, 0.5)];
  const stats = rackStats(devices);
  const racks = (limits: (number | null)[]) => limits.map((max_weight_kg, i) => ({ ...rack(i + 1, "active"), max_weight_kg }) as S["Rack"]);
  const looks = (list: S["Rack"][]) => list.map((r) => look("weight", r, stats.get(r.id), [], scaleOf("weight", list, stats)));
  expect(looks(racks([1200, 1200, 1200])).map((l) => [l.key, l.gauge, l.note])).toEqual([
    ["weighed", 0.5, "600 kg"],
    ["some", 0.25, "300 kg"],
    ["over", 1, "1201 kg"],
  ]);
  // One without a limit: all against the heaviest rack of the room, which is no trouble by that.
  const most = looks(racks([null, 1200, 2000]));
  expect(most.map((l) => [l.key, +l.gauge!.toFixed(2), l.plain])).toEqual([
    ["weighed", 0.5, true],
    ["some", 0.25, true],
    ["weighed", 1, true],
  ]);
  // A device's shade is by what it weighs for each unit it takes.
  expect(densest("weight", devices)).toBe(600);
  expect(deviceTint("weight", devices[0]!, [], 600)).toContain("--steel-hi) 50%");
  expect(deviceTint("weight", devices[2]!, [], 600)).toBe("var(--off-dot)");
});

test("an empty rack is counted in the legend as it is drawn", () => {
  const racks = [rack(1, "active"), rack(2, "failed"), rack(3, "planned"), rack(4, "active")];
  const stats = rackStats([device(4, "active"), device(4, "failed")]);
  expect(racks.map((r) => look("status", r, stats.get(r.id), []).key)).toEqual(["empty", "failed", "planned", "failed"]);
  expect(look("status", racks[0]!, undefined, []).ring).toBeUndefined();
  expect(look("status", racks[1]!, undefined, []).ring).toBe(true);
  const rows = legend("status", racks, stats, [], (k) => k);
  expect(rows.map((r) => [r.key, r.count])).toEqual([
    ["failed", 2],
    ["planned", 1],
    ["empty", 1],
  ]);
});

// The plan as a picture is drawn by the server (internal/plandraw), which tests itself with the
// same racks: what they are painted by is the same in both.
test.each(paints)("painted by %s, the racks look as the picture of the plan has them", (paint) => {
  const racks = cases.racks as unknown as S["Rack"][];
  const roles = cases.roles as unknown as S["DeviceRole"][];
  const stats = rackStats(cases.devices as unknown as S["Device"][]);
  const scale = scaleOf(paint, racks, stats);
  const want = cases.want[paint];
  const looks = Object.fromEntries(
    racks.map((r) => {
      const l = look(paint, r, stats.get(r.id), roles, scale, cases.heat);
      return [r.id, { ring: !!l.ring, dashed: !!l.dashed, ...(l.half && { half: true }), ...(l.dashes && { dashes: true }), key: l.key, note: l.note ?? "", tone: (l.note && l.noteTone) || "", gauge: Math.round((l.gauge ?? 0) * 1000) / 1000, plain: !!l.plain }];
    }),
  );
  expect(looks).toEqual(want.looks);
  expect(legend(paint, racks, stats, roles, (k) => k, cases.heat).map(({ key, count, devices }) => ({ key, count, ...(devices && { devices }) }))).toEqual(want.legend);
});

// And each device in its rack has the same colour in both.
test.each(["health", "status", "drift", "cluster"] as const)("painted by %s, a device has the colour it has in the picture", (paint) => {
  // The two greys of the cabinet that are no light's are named for what they say.
  const named = (css: string) => ({ "var(--ink-2)": "aside", "var(--line-2)": "bare" })[css] ?? css.replace(/^var\(--(\w+?)(-dot)?\)$/, "$1");
  const tints = (cases.devices as unknown as S["Device"][]).map((d) => named(deviceTint(paint, d, [], 1)));
  expect(tints).toEqual(cases.tints[paint]);
});

test("a temperature is not rounded over a limit it is under", () => {
  // The same are in internal/plandraw.
  const heat = { warm: 28, hot: 35 };
  expect([27.4, 27.5, 27.96, 28, 34.7, 35].map((v) => degrees(v, heat))).toEqual(["27", "27.5", "27.9", "28", "34.7", "35"]);
});

test("what devices of others take in a rack is drawn, and says nothing of them", () => {
  const taken = [{ position_u: 3, height_u: 4, face: "front", full_depth: false, bays: 1, bay: 1 }] as S["Rack"]["taken"];
  const mine = { ...device(1, "active"), id: 5, name: "web1", position_u: 1, height_u: 2, face: "front", full_depth: true, bays: 1, bay: 1 } as unknown as S["Device"];
  const { front, rear } = slatsOf("health", 42, [mine], [], 1, undefined, taken);
  expect(front.map((s) => [Math.round(s.lo * 42), Math.round(s.hi * 42), s.name])).toEqual([
    [2, 6, ""],
    [0, 2, "web1"],
  ]);
  expect(rear.filter((s) => !s.name).length).toBe(rear.length - 1);
});

// The picture of the plan has the same cases (plandraw_test.go).
test("a team keeps its colour while others are added", () => {
  const of = (...ids: number[]) => teamKinds(ids.map((id) => ({ id, name: `t${id}` }))).map((k) => k.color);
  const [a, b, c, d, e] = of(1, 2, 3, 4, 5);
  expect(new Set([a, b, c, d, e]).size).toBe(5);
  expect(of(2, 1, 3)).toEqual([b, a, c]);
  expect(of(5, 2, 4, 1, 3)).toEqual([e, b, d, a, c]);
  expect(of(1, 6, 11)).toEqual([a, b, c]);
  expect(of(1, 2, 3, 4, 5, 6, 7)).toEqual([a, b, c, d, e, a, b]);
  // Two with one colour are told apart by the short name on their racks.
  const own = { ...rack(1, "active"), team: { id: 6, name: "Six", mark: "SIX" } } as unknown as S["Rack"];
  const many = teamKinds([1, 2, 3, 4, 5, 6].map((id) => ({ id, name: `t${id}` })));
  expect(look("team", own, undefined, many).note).toBe("SIX");
  expect(look("team", own, undefined, many.slice(1)).note).toBeUndefined();
});
