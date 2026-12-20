import { describe, expect, it } from "vitest";
import { carriedNow, ownPorts } from "./traffic";

const line = (label: string, ...avg: (number | null)[]) => ({ label, avg, last: avg.findLast((v) => v != null) ?? null });
const names = (l: { label: string }[]) => l.map((x) => x.label);

describe("what a machine carries in all", () => {
  it("counts a bond by its members, and not again by itself or its VLANs", () => {
    const lines = [line("bond0", 200), line("bond0.100", 200), line("eth0", 100), line("eth1", 100)];
    const told = [{ name: "bond0", kind: "bond" }, { name: "bond0.100", kind: "vlan" }, { name: "eth0", kind: "" }, { name: "eth1", kind: "" }];
    expect(names(ownPorts(lines, told))).toEqual(["eth0", "eth1"]);
    // Nothing says what each is: by the names they usually have.
    expect(names(ownPorts(lines, undefined))).toEqual(["eth0", "eth1"]);
  });
  it("keeps the ports of a switch that are numbered with a dot, and ports that are all made of others", () => {
    const ports = [line("1.1", 5), line("1.2", 6)];
    expect(ownPorts(ports, [{ name: "1.1", kind: "" }, { name: "1.2", kind: "" }])).toHaveLength(2);
    expect(ownPorts([line("bond0", 5)], [{ name: "bond0", kind: "bond" }])).toHaveLength(1);
  });
  it("leaves out of now a port that has stopped saying anything", () => {
    expect(carriedNow([line("eth0", 10, 20, 30), line("eth1", 500, null, null)])).toBe(30);
    expect(carriedNow([line("eth0", null)])).toBeNull();
    expect(carriedNow([])).toBeNull();
  });
});
