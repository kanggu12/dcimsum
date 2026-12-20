import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { cableStart, farSeen, findPorts, portsNow } from "./ports";

const end = (id: number, name: string, port: string) => ({ device_id: id, device_name: name, port });
const peer = (p: Partial<S["SeenPeer"]>): S["SeenPeer"] => ({ device_id: 0, device_name: "", system_name: "", port: "", chassis_id: "", mgmt_address: "", by: "own", medium: "ethernet", stale: false, ...p });
const port = (p: Partial<S["DevicePort"]>): S["DevicePort"] => ({ port: "eth0", seen: [], state: "unrecorded", ...p });
const me = { id: 7, name: "cn01" };
const leaf = peer({ device_id: 9, device_name: "leaf-01", system_name: "leaf-01.example.net", port: "Ethernet2" });
const cable = (a: S["CableEnd"], b?: S["CableEnd"]) => ({ id: 1, version: 1, kind: "dac", status: "connected", a, b }) as unknown as S["Cable"];

describe("cableStart", () => {
  it("fills in both ends of a cable that is not on record", () => {
    expect(cableStart(me, port({ seen: [leaf] }))).toEqual({
      from: { a: end(7, "cn01", "eth0"), b: end(9, "leaf-01", "Ethernet2") },
      sees: { text: "leaf-01 Ethernet2", side: "b", end: end(9, "leaf-01", "Ethernet2") },
    });
  });
  it("leaves the far end open when the neighbor is no device on record, and says what it is", () => {
    const s = cableStart(me, port({ seen: [peer({ system_name: "core", port: "Eth1" })] }));
    expect(s.from?.b).toBeUndefined();
    expect(s.sees).toEqual({ text: "core Eth1", side: "b", end: undefined });
  });
  it("makes what InfiniBand sees a cable of that kind", () => {
    const sw = peer({ device_id: 9, device_name: "ib-01", port: "5", medium: "infiniband" });
    const s = cableStart(me, port({ port: "mlx5_0/1", seen: [sw] }));
    expect(s.from).toEqual({ a: end(7, "cn01", "mlx5_0/1"), b: end(9, "ib-01", "5"), kind: "infiniband" });
    expect(s.sees?.way).toBe("ib");
  });
  it("opens the cable that is there, with the far side on the form's side of it", () => {
    expect(cableStart(me, port({ cable: cable(end(7, "cn01", "eth0"), end(8, "x", "1")), seen: [leaf] })).sees?.side).toBe("b");
    expect(cableStart(me, port({ cable: cable(end(8, "x", "1"), end(7, "cn01", "eth0")), seen: [leaf] })).sees?.side).toBe("a");
    expect(cableStart(me, port({ cable: cable(end(7, "cn01", "eth0")), seen: [leaf] })).sees?.side).toBe("b");
    expect(cableStart(me, port({ port: "eth1", cable: cable(end(7, "cn01", "eth0"), end(7, "cn01", "ETH1")), seen: [leaf] })).sees?.side).toBe("a");
    expect(cableStart(me, port({ cable: cable(end(7, "cn01", "eth0")) })).sees).toBeUndefined();
  });
});

describe("farSeen", () => {
  it("goes by what is on record and lately seen", () => {
    const old = peer({ device_id: 3, stale: true });
    const unknown = peer({ system_name: "core" });
    expect(farSeen(port({ seen: [old, unknown, leaf] }))).toBe(leaf);
    expect(farSeen(port({ seen: [old, unknown] }))).toBe(unknown);
    expect(farSeen(port({}))).toBeUndefined();
  });
});

describe("portsNow", () => {
  const facts: Record<string, unknown> = {
    "net.interfaces": [
      { name: "Ethernet10", state: "down", speed_mbps: 100000, addresses: [] },
      { name: "Ethernet2", state: "up", speed_mbps: 25000, mac: "02:00:5e:00:53:02", addresses: [] },
      { name: "Vlan10", state: "up", speed_mbps: null, addresses: ["192.0.2.1/24"] },
    ],
    "switch.ports": [
      { port: "Ethernet2", alias: "cn02", admin_state: "up" },
      { port: "Ethernet10", alias: "", admin_state: "down" },
    ],
    "switch.port_vlans": [{ port: "Ethernet2", vlan: 100, tagged: "" }],
    "switch.macs": [{ port: "Ethernet2", macs: 3, vlans: "100" }],
    "net.traffic": [{ name: "Ethernet2", rx_bytes_per_sec: 10, tx_bytes_per_sec: 20, rx_errors: 1, tx_errors: 0, rx_dropped: 4, tx_dropped: null }],
  };
  const all = portsNow((k) => facts[k]);
  it("puts the tables of a switch together by the port, in the order people count", () => {
    expect(all.map((p) => p.port)).toEqual(["Ethernet2", "Ethernet10", "Vlan10"]);
    expect(all[0]).toMatchObject({ alias: "cn02", state: "up", speed: 25000, vlan: 100, macs: 3, rx: 10, tx: 20, faulty: 5 });
    // Switched off by someone is not the same as nothing plugged in.
    expect(all[1]).toMatchObject({ state: "off", macs: null, faulty: null });
  });
  it("finds a port by its name, description, VLAN or address", () => {
    const of = (s: string) => findPorts(all, s).map((p) => p.port);
    expect(of("cn02")).toEqual(["Ethernet2"]);
    expect(of("192.0.2.1")).toEqual(["Vlan10"]);
    expect(of("ethernet 100")).toEqual(["Ethernet2"]);
    expect(of("")).toHaveLength(3);
    expect(of("nothing")).toEqual([]);
  });
});
