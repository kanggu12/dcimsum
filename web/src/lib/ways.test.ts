import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { bySNMP, hasWay, isPassive, systemWay } from "./ways";

const device = (d: Partial<S["Device"]>, o: Partial<S["Glance"]> = {}) =>
  ({ host_ip: "192.0.2.9", bmc_address: null, bmc_protocol: "auto", snmp_enabled: true, snmp_address: null, ...d, observed: { last_ssh: "", last_ssh_at: null, last_snmp: "", last_snmp_at: null, ...o } }) as unknown as S["Device"];

describe("bySNMP", () => {
  it("is a switch or a PDU that was never read over SSH", () => {
    expect(bySNMP(device({ kind: "pdu" }))).toBe(true);
    expect(bySNMP(device({ kind: "pdu", snmp_enabled: false }))).toBe(false);
    expect(bySNMP(device({ kind: "server" }))).toBe(false);
    expect(bySNMP(device({ kind: "switch" }, { last_ssh: "failed", last_ssh_at: "x" }))).toBe(false);
  });
});

describe("hasWay", () => {
  it("has SNMP only where it is turned on and there is an address to ask", () => {
    expect(hasWay(device({}), "snmp")).toBe(true);
    expect(hasWay(device({ snmp_enabled: false }), "snmp")).toBe(false);
    expect(hasWay(device({ host_ip: null }), "snmp")).toBe(false);
    expect(hasWay(device({ host_ip: null, snmp_address: "192.0.2.10" }), "snmp")).toBe(true);
  });
});

describe("isPassive", () => {
  it("is a patch panel with no address, and nothing else", () => {
    expect(isPassive(device({ kind: "patch_panel", host_ip: null }))).toBe(true);
    expect(isPassive(device({ kind: "patch_panel" }))).toBe(false);
    expect(isPassive(device({ kind: "server", host_ip: null }))).toBe(false);
  });
});

describe("systemWay", () => {
  it("goes by SSH where that works, and by SNMP for a switch nobody signs in to", () => {
    expect(systemWay(device({ snmp_enabled: false }))).toBe("ssh");
    expect(systemWay(device({}))).toBe("snmp");
    expect(systemWay(device({}, { last_ssh: "ok", last_ssh_at: "x", last_snmp: "ok", last_snmp_at: "x" }))).toBe("ssh");
    expect(systemWay(device({}, { last_ssh: "failed", last_ssh_at: "x", last_snmp: "ok", last_snmp_at: "x" }))).toBe("snmp");
    // SNMP was turned on and not tried yet: SSH's failure is what there is to tell.
    expect(systemWay(device({}, { last_ssh: "failed", last_ssh_at: "x" }))).toBe("ssh");
  });
});
