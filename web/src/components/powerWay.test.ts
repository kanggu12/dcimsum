import { describe, expect, it } from "vitest";
import { feedOf, orderWay, outletWay, type Via } from "./powerWay";

type Device = Parameters<typeof orderWay>[0][number];
const device = (id: number, name: string, bmc = false): Device => ({
  id,
  name,
  host_ip: "",
  bmc_address: bmc ? `192.0.2.${id}` : "",
  bmc_protocol: bmc ? "redfish" : "auto",
  snmp_enabled: false,
  snmp_address: "",
});
const cord = (d: Device, outlet: string) => ({ device_id: d.id, outlet });

// The dialog's life as the menu opens it: drawn first before its outlets are read, then once they
// are, with whatever it kept of the way from the first drawing: only the person's own choice.
function life(devices: Device[], action: Parameters<typeof orderWay>[1], outlets: { device_id: number }[], picked?: Via) {
  const kept = picked ?? null;
  return [orderWay(devices, action, undefined, kept), orderWay(devices, action, outlets, kept)] as const;
}

describe("orderWay", () => {
  // Two switches without a BMC and a patch panel, Force off: the menu leaves out the patch panel,
  // which neither a BMC nor an outlet can switch, and the two switches go through their outlets.
  const leaf1 = device(1, "leaf-1");
  const leaf2 = device(2, "leaf-2");
  const outlets = [cord(leaf1, "3"), cord(leaf2, "4")];

  it("switches devices without a BMC through their outlets once the outlets are read", () => {
    const [, later] = life([leaf1, leaf2], "force_off", outlets);
    expect(later.via).toBe("outlets");
    expect(later.chosen.map((d) => d.name)).toEqual(["leaf-1", "leaf-2"]);
    expect(later.ask).toBe(true);
  });

  it("never asks for 0 devices", () => {
    for (const r of life([leaf1, leaf2], "force_off", outlets)) if (r.ask) expect(r.chosen.length).toBeGreaterThan(0);
  });

  it("goes through the BMC first where a device has one, and offers the outlets", () => {
    const server = device(3, "cn-1", true);
    const [, later] = life([server, leaf1], "force_off", [cord(server, "1"), cord(leaf1, "3")]);
    expect(later.via).toBe("bmc");
    expect(later.choice).toBe(true);
    expect(later.chosen.map((d) => d.name)).toEqual(["cn-1"]);
    const [, picked] = life([server, leaf1], "force_off", [cord(server, "1"), cord(leaf1, "3")], "outlets");
    expect(picked.chosen.map((d) => d.name)).toEqual(["cn-1", "leaf-1"]);
  });

  it("keeps to the BMC for what outlets cannot do", () => {
    const server = device(3, "cn-1", true);
    const [, later] = life([server, leaf1], "shutdown", [cord(leaf1, "3")]);
    expect(later.via).toBe("bmc");
    expect(later.choice).toBe(false);
    expect(later.chosen.map((d) => d.name)).toEqual(["cn-1"]);
  });

  it("says it is still reading the outlets, and then that nothing can be switched", () => {
    const [first, later] = life([leaf1], "force_off", []);
    expect(first.reading).toBe(true);
    expect(later.reading).toBe(false);
    expect(later.ask).toBe(false);
    expect(orderWay([leaf1], "force_off", undefined, null, true).reading).toBe(false);
  });
});

describe("feedOf", () => {
  // cn-1 in outlet 3 of PDU 10, with a second power cable to outlet 3 of PDU 11.
  const here = { port: "3", device_id: 1, cords: 2 };
  const mine = { device_id: 1, pdu_id: 10, outlet: "3", state: "on" as const };
  const other = (state?: "on" | "off") => ({ device_id: 1, pdu_id: 11, outlet: "3", state });

  it("is kept on by another cable whose outlet is on", () => {
    expect(feedOf(10, here, [mine, other("on")])).toEqual({ keeps: "on", others: [other("on")] });
  });
  it("is alone with no other cable", () => {
    expect(feedOf(10, { ...here, cords: 1 }, [mine]).keeps).toBe("alone");
  });
  it("is off with every other outlet off", () => {
    expect(feedOf(10, here, [mine, other("off")]).keeps).toBe("off");
  });
  it("is not known where a PDU does not say, a cable goes elsewhere, or nothing was read", () => {
    expect(feedOf(10, here, [mine, other()]).keeps).toBe("unknown");
    expect(feedOf(10, here, [mine]).keeps).toBe("unknown");
    expect(feedOf(10, here, undefined).keeps).toBe("unknown");
  });
});

describe("outletWay", () => {
  it("switches the outlet where the nodes need nothing, or another cable keeps the device on", () => {
    expect(outletWay("alone", false)).toBe("outlet");
    expect(outletWay("on", true)).toBe("outlet");
  });
  it("orders the device through its outlets where this is its only cable", () => {
    expect(outletWay("alone", true)).toBe("device");
  });
  it("sends the person to the device's power dialog where its order would switch other cables too", () => {
    expect(outletWay("off", true)).toBe("dialog");
    expect(outletWay("unknown", true)).toBe("dialog");
  });
});
