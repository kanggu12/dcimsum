import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { condition, copyName, failing, finds, said, sumUp } from "./rackview";

// A device with only what these functions read.
const dev = (more: Partial<S["Device"]>, observed: Partial<S["Device"]["observed"]> = {}) =>
  ({ name: "cn01", status: "active", kind: "server", drift_count: 0, tags: [], recorded_model: "", ...more, observed }) as unknown as S["Device"];
const t = (key: string, vars?: Record<string, string | number>) => (vars ? `${key} ${JSON.stringify(vars)}` : key);

describe("the sums of a rack", () => {
  it("adds what is known and leaves the rest unknown", () => {
    const none = sumUp([dev({}), dev({})]);
    expect([none.watts, none.inlet, none.read]).toEqual([null, null, 0]);
    const s = sumUp([
      dev({ drift_count: 2 }, { power_watts: 300, inlet_c: 24 }),
      dev({ status: "failed" }, { power_watts: 500, inlet_c: 31, last_bmc: "failed", last_bmc_error: "timeout" }),
      dev({}, { last_ssh: "failed", last_ssh_error: "reach_unconfirmed" }),
    ]);
    expect(s).toEqual({ watts: 800, read: 2, inlet: 31, drift: 1, failing: 1, trouble: 1, most: 500 });
  });

  it("does not call a connection that waits for an admin a failure", () => {
    expect(failing(dev({}, { last_ssh: "failed", last_ssh_error: "reach_unconfirmed" }))).toBe(false);
    expect(failing(dev({}, { last_ssh: "failed", last_ssh_error: "auth" }))).toBe(true);
  });
});

describe("what a view says", () => {
  const d = dev({ drift_count: 3, recorded_model: "R760", role_name: "compute" }, { power_watts: 1250, inlet_c: 33 });
  const sum = sumUp([d, dev({}, { power_watts: 2500 })]);
  it("puts a value and its tone on the plate", () => {
    expect(said("model", d, sum, t)).toEqual({ text: "R760" });
    expect(said("power", d, sum, t)).toEqual({ text: "1.3 kW", measure: true, share: 0.5 });
    expect(said("temp", d, sum, t)).toEqual({ text: "33 °C", measure: true, tone: "bad" });
    expect(said("role", d, sum, t)).toEqual({ text: "compute" });
    expect(said("drift", d, sum, t).tone).toBe("warn");
    expect(said("power", dev({}, { power_state: "off" }), sum, t).text).toBe("power.off");
    expect(said("temp", dev({}), sum, t).text).toBe("");
  });
  it("gives each status its light", () => {
    expect(condition(dev({ status: "failed" }))).toEqual({ light: "led-failed", word: "status.failed", trouble: true });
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
