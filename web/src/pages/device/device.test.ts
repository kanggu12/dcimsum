import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { diff } from "./HistoryTab";
import { ports } from "./NetworkTab";
import { split } from "./RawTab";

describe("split", () => {
  it("cuts the probe's output at its headers and drops the end", () => {
    const raw = ["@@dcimsum probe 0 k3@@", "version=1", "@@dcimsum hostname 0 k3@@", "node-a", "@@dcimsum dmidecode noroot k3@@", "@@dcimsum end 0 k3@@", ""].join("\n");
    expect(split(raw)).toEqual([
      { name: "probe", code: "0", text: "version=1" },
      { name: "hostname", code: "0", text: "node-a" },
      { name: "dmidecode", code: "noroot", text: "" },
    ]);
  });
  it("keeps a line that only looks like a header as output", () => {
    const raw = ["@@dcimsum probe 0 k3@@", "@@dcimsum fake 0 other@@", "@@dcimsum end 0 k3@@"].join("\n");
    expect(split(raw)).toEqual([{ name: "probe", code: "0", text: "@@dcimsum fake 0 other@@" }]);
  });
  it("is one part when there are no headers", () => {
    expect(split('{"PowerState": "On"}\n')).toEqual([{ name: "", code: "", text: '{"PowerState": "On"}' }]);
  });
});

describe("ports", () => {
  const end = (id: number, port: string, name: string) => ({ device_id: id, port, device_name: name });
  const cable = (id: number, a: S["CableEnd"], b: S["CableEnd"]) => ({ id, a, b, kind: "dac", status: "connected", label: "", length_m: null, color: "" }) as unknown as S["Cable"];
  it("puts the cable and what LLDP sees on the same port, by name without case", () => {
    const list = ports(
      7,
      [cable(1, end(7, "eth0", "n7"), end(9, "Ethernet1", "sw")), cable(2, end(9, "Ethernet2", "sw"), end(7, "eth1", "n7"))],
      [{ local_port: "ETH1", chassis_id: "", system_name: "sw", port_id: "Ethernet5", port_descr: "", mgmt_address: "", source: "ssh" }],
      [{ device_id: 7, device_name: "n7", kind: "cable", field: "eth1", recorded: "sw Ethernet2", observed: "sw Ethernet5", since: "" }],
    );
    expect(list.map((p) => [p.port, p.peer?.port, p.neighbor?.port_id, p.drift?.kind])).toEqual([
      ["eth0", "Ethernet1", undefined, undefined],
      ["eth1", "Ethernet2", "Ethernet5", "cable"],
    ]);
  });
  it("puts a cable between two ports of the device at both, and one with one end at its port", () => {
    const open = { ...cable(2, end(7, "eth3", "n7"), end(7, "eth3", "n7")), b: undefined };
    const list = ports(7, [cable(1, end(7, "eth0", "n7"), end(7, "eth1", "n7")), open], [], []);
    expect(list.map((p) => [p.port, p.cable?.id, p.peer?.port])).toEqual([
      ["eth0", 1, "eth1"],
      ["eth1", 1, "eth0"],
      ["eth3", 2, undefined],
    ]);
  });
});

describe("diff", () => {
  it("lists the fields an edit changed, ids by their names", () => {
    expect(diff({ name: "a", rack_id: 1, rack_name: "A01", tags: ["x"], updated_at: "1" }, { name: "a", rack_id: 2, rack_name: "A02", tags: ["x", "y"], updated_at: "2" })).toEqual([
      { field: "rack_id", was: "A01", now: "A02" },
      { field: "tags", was: ["x"], now: ["x", "y"] },
    ]);
  });
});
