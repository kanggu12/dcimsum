import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { nextDevice, unfilled } from "./another";

const blank = { name: "", kind: "server", height_u: 1, weight_kg: null, power_inlets: null, bays: 1, bay: 1 } as unknown as S["DeviceInput"];

describe("the next of several devices", () => {
  it("has no address and no number of the last one", () => {
    const last = { ...blank, name: "sw-01", rack_id: 4, position_u: 12, host_ip: "10.0.0.11", bmc_address: "10.1.0.11", snmp_enabled: true, snmp_address: "10.2.0.11", recorded_serial: "S1", recorded_hostname: "sw-01", asset_tag: "A1", recorded_model: "EN-4800" };
    const next = nextDevice(last, "sw-02");
    expect(next).toMatchObject({ name: "sw-02", rack_id: 4, snmp_enabled: true, recorded_model: "EN-4800" });
    expect([next.host_ip, next.bmc_address, next.snmp_address, next.position_u]).toEqual([null, null, null, null]);
    expect([next.recorded_serial, next.recorded_hostname, next.asset_tag]).toEqual(["", "", ""]);
  });

  it("lets go of what the model brought to the last one, and keeps what was typed", () => {
    const brought = { height_u: 2, weight_kg: 25.1, power_inlets: 2 };
    // The weight was put right by hand after the model had brought another.
    const last = { ...blank, ...brought, weight_kg: 27 };
    const bare = unfilled(nextDevice(last, "cn02"), brought, blank);
    expect(bare).toMatchObject({ height_u: 1, weight_kg: 27, power_inlets: null });
    // The next one as it opens has all of it, and loses the model's own with the model.
    expect(unfilled(nextDevice(last, "cn02"), brought, bare)).toMatchObject({ height_u: 1, weight_kg: 27, power_inlets: null });
  });
});
