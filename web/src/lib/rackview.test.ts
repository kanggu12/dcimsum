import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { condition, copyName, finds, said, sumUp } from "./rackview";

// A device with only what these functions read.
const dev = (more: Partial<S["Device"]>, observed: Partial<S["Device"]["observed"]> = {}) =>
  ({ name: "cn01", status: "active", health: "ok", issues: [], kind: "server", drift_count: 0, tags: [], recorded_model: "", ...more, observed }) as unknown as S["Device"];
const t = (key: string, vars?: Record<string, string | number>) => (vars ? `${key} ${JSON.stringify(vars)}` : key);

describe("the sums of a rack", () => {
  it("adds what is known and leaves the rest unknown", () => {
    const none = sumUp([dev({}), dev({})]);
    expect([none.watts, none.inlet, none.read]).toEqual([null, null, 0]);
    const s = sumUp([
      dev({ drift_count: 2, weight_kg: 28.6 }, { power_watts: 300, inlet_c: 24 }),
      dev({ status: "failed", weight_kg: 10.2 }, { power_watts: 500, inlet_c: 31 }),
      dev({ health: "warning", weight_kg: null }),
    ]);
    expect(s).toEqual({ watts: 800, read: 2, inlet: 31, drift: 1, critical: 1, warning: 1, most: 500, kg: 38.8, unweighed: 1, heaviest: 28.6 });
  });

  it("does not add up what a BMC said before it stopped answering", () => {
    expect(sumUp([dev({}, { power_watts: null, inlet_c: 24, power_stale: true })]).watts).toBeNull();
  });
});

describe("the light of a device", () => {
  it("is out on one turned off from here, unless something is wrong with it", () => {
    const off = { power_state: "off", turned_off_at: "2026-12-19T00:00:00Z" };
    expect(condition(dev({}, off))).toEqual({ light: "led-offline", word: "power.turned_off" });
    expect(condition(dev({ health: "warning" }, off)).trouble).toBe("warning");
    expect(condition(dev({ status: "failed" }, off)).light).toBe("led-failed");
    expect(condition(dev({}, { power_state: "off" })).light).toBe("hp-ok");
  });
});

describe("what a view says", () => {
  const d = dev({ drift_count: 3, recorded_model: "R760", role_name: "compute" }, { power_watts: 1250, inlet_c: 33 });
  const sum = sumUp([d, dev({}, { power_watts: 2500 })]);
  it("puts a value and its tone on the plate", () => {
    expect(said("model", d, sum, t)).toEqual({ text: "R760" });
    expect(said("power", d, sum, t)).toEqual({ text: "1.3 kW", measure: true, share: 0.5, colour: "var(--watt)" });
    expect(said("temp", d, sum, t)).toMatchObject({ text: "33 °C", measure: true, tone: "warn", share: 0.6, colour: "var(--warn-dot)" });
    expect(said("temp", d, sum, t, { warm: 25, hot: 33 }).tone).toBe("bad");
    expect(said("temp", d, sum, t, { warm: 34, hot: 40 }).tone).toBeUndefined();
    expect(said("role", d, sum, t)).toEqual({ text: "compute" });
    expect(said("drift", d, sum, t).tone).toBe("warn");
    expect(said("power", dev({}, { power_state: "off" }), sum, t).text).toBe("power.off");
    expect(said("temp", dev({}), sum, t).text).toBe("");
  });
  it("names the worst issue nobody has seen, and how many more there are", () => {
    const issues = [
      { code: "psu", level: "warning", acked: false },
      { code: "drive", level: "critical", acked: false },
      { code: "gpu_temp", level: "critical", acked: true },
    ] as unknown as S["Device"]["issues"];
    expect(said("issues", dev({ issues }), sum, t)).toEqual({ text: 'rack.view.issue_more {"what":"drive","n":1}', tone: "bad" });
    expect(said("issues", dev({}), sum, t).text).toBe("");
  });
  it("says how busy a machine is by its GPUs when it has them", () => {
    expect(said("load", dev({}, { cpu_busy: 40 }), sum, t)).toEqual({ text: "CPU 40%", measure: true, share: 0.4, colour: "var(--load)" });
    expect(said("load", dev({}, { cpu_busy: 10, gpu_busy: 97 }), sum, t).text).toBe("GPU 97%");
  });
  it("gives each device the light of its health, and of its status when it is not in service", () => {
    expect(condition(dev({}))).toEqual({ light: "hp-ok", word: "health.ok" });
    expect(condition(dev({ status: "failed" }))).toEqual({ light: "led-failed", word: "status.failed", trouble: "critical" });
    expect(condition(dev({ status: "planned", health: "unknown" })).light).toBe("led-planned");
    expect(condition(dev({ status: "staged", health: "warning" })).trouble).toBe("warning");
  });
});

describe("finding in a rack", () => {
  it("wants every word, in any of a device's fields", () => {
    const d = dev({ name: "cn012", recorded_model: "PowerEdge R760", tags: ["gpu"] });
    expect(finds(d, "poweredge gpu")).toBe(true);
    expect(finds(d, "cn012 switch")).toBe(false);
    expect(finds(d, " ")).toBe(true);
  });
});

describe("the name of a copy", () => {
  it("follows the rack's name and its case", () => {
    expect(copyName("pdu-a01-a", "A01", "A02")).toBe("pdu-a02-a");
    expect(copyName("LEAF-A01", "A01", "A02")).toBe("LEAF-A02");
    expect(copyName("cn001", "A01", "A02")).toBe("cn001-a02");
    expect(copyName("CN001", "A01", "A02")).toBe("CN001-A02");
  });
});
