import { expect, test } from "vitest";
import { cellsOf, dhcpPart } from "./addressmap";

const net = { cidr: "192.0.2.0/28", size: 16, dhcp_start: "192.0.2.8", dhcp_end: "192.0.2.11" };
const use = (address: string, ...kinds: string[]) => ({ address, conflict: false, dhcp: false, uses: kinds.map((kind) => ({ kind, device_id: 1, device_name: "n", interface: "", name: "" })) }) as never;

test("each address is a cell of what has it", () => {
  const cells = cellsOf(net, [use("192.0.2.1", "gateway", "host"), use("192.0.2.2", "host", "seen"), use("192.0.2.3", "bmc"), use("192.0.2.9", "seen")])!;
  expect(cells.map((c) => c.kind)).toEqual(["edge", "gateway", "host", "bmc", "free", "free", "free", "free", "dhcp", "seen", "dhcp", "dhcp", "free", "free", "free", "edge"]);
  expect(cells[10]!.address).toBe("192.0.2.10");
});

test("a network too big for a map, or of IPv6, has none", () => {
  expect(cellsOf({ ...net, cidr: "10.0.0.0/8", size: 2 ** 24 }, [])).toBeNull();
  expect(cellsOf({ ...net, cidr: "2001:db8::/120", size: 256 }, [])).toBeNull();
});

test("the DHCP range as a part of the network", () => {
  expect(dhcpPart(net)).toEqual({ from: 0.5, to: 0.75 });
  expect(dhcpPart({ ...net, dhcp_start: "", dhcp_end: "" })).toBeNull();
});
