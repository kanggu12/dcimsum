import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { cableStart, farSeen } from "./ports";

const end = (id: number, name: string, port: string) => ({ device_id: id, device_name: name, port });
const peer = (p: Partial<S["SeenPeer"]>): S["SeenPeer"] => ({ device_id: 0, device_name: "", system_name: "", port: "", chassis_id: "", mgmt_address: "", by: "own", stale: false, ...p });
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
