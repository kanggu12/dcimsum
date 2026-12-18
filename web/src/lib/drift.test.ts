import { describe, expect, it } from "vitest";
import { takeField } from "./drift";

describe("takeField", () => {
  it("takes the record's own values", () => {
    expect(takeField({ kind: "identity", field: "serial", observed: "SN2" })).toBe("serial");
    expect(takeField({ kind: "hostname", field: "hostname", observed: "web1" })).toBe("hostname");
    expect(takeField({ kind: "address", field: "host_ip", observed: "192.0.2.7" })).toBe("host_ip");
  });
  it("leaves cables, neighbors and a choice of addresses to their pages", () => {
    expect(takeField({ kind: "cable", field: "eth0", observed: "sw p1" })).toBeNull();
    expect(takeField({ kind: "neighbor", field: "eth1", observed: "sw p2" })).toBeNull();
    expect(takeField({ kind: "address", field: "host_ip", observed: "192.0.2.7, 192.0.2.8" })).toBeNull();
  });
});
