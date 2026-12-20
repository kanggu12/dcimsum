// A device's ports: as the server joins them, the cable on record beside what is seen there, and as
// a switch says each of them is doing.
import type { S } from "../api/client";
import { rowsOf } from "./facts";
import { inOrder } from "./text";

// farSeen is the neighbor to go by at a port: one that is a device on record before one that is
// not, and one a collection saw lately before one left over from before a failed one.
export function farSeen(p: S["DevicePort"]): S["SeenPeer"] | undefined {
  const rank = (x: S["SeenPeer"]) => (x.stale ? 2 : 0) + (x.device_id ? 0 : 1);
  return [...p.seen].sort((a, b) => rank(a) - rank(b))[0];
}

export type CableStart = {
  // cable is the one to change; without it a new one starts with the ends in from.
  cable?: S["Cable"];
  from?: { a: S["CableEnd"]; b?: S["CableEnd"]; kind?: "infiniband" };
  // sees is what is seen at the far side: in words, the side of the form it belongs to, the end
  // itself when it is a device on record, and what tells of it when that is not LLDP.
  sees?: { text: string; side: "a" | "b"; end?: S["CableEnd"]; way?: "mac" | "ib" };
};

// wayOf is what tells of a neighbor when LLDP does not: the InfiniBand fabric, or a MAC address.
export const wayOf = (n: S["SeenPeer"] | undefined): { way?: "mac" | "ib" } => (n?.medium === "infiniband" ? { way: "ib" } : n?.by === "mac" ? { way: "mac" } : {});

// cableStart is what the cable form opens with from a port of a device: the cable that is there,
// to be put right, or a new one with both its ends filled in.
export function cableStart(device: { id: number; name: string }, p: S["DevicePort"]): CableStart {
  const far = farSeen(p);
  const end = far?.device_id ? { device_id: far.device_id, device_name: far.device_name, port: far.port } : undefined;
  const text = far ? [far.device_name || far.system_name || far.chassis_id, far.port].filter(Boolean).join(" ") : "";
  const way = wayOf(far);
  const kind = way.way === "ib" ? ({ kind: "infiniband" } as const) : {};
  const c = p.cable;
  if (!c) return { from: { a: { device_id: device.id, device_name: device.name, port: p.port }, b: end, ...kind }, sees: far && { text, side: "b", end, ...way } };
  // The far side of the form is the one this port is not at. A cable between two ports of one
  // device has the port's own side by its name.
  const here = c.b && c.b.device_id === device.id && (c.a.device_id !== device.id || c.b.port.toLowerCase() === p.port.toLowerCase()) ? "b" : "a";
  return { cable: c, sees: far && { text, side: here === "a" ? "b" : "a", end, ...way } };
}

// PortNow is a port of a switch as it last said it was: what its tables of ports, VLANs, learned
// addresses, traffic and power say of it, as one row.
export type PortNow = {
  port: string;
  alias: string;
  // state is up, down, or off for a port someone switched off.
  state: "up" | "down" | "off" | "";
  speed: number | null;
  // vlan is the one of what comes in without a tag, tagged the others, as the switch writes them.
  vlan: number | null;
  tagged: string;
  rx: number | null;
  tx: number | null;
  // faulty is how many packets came in or went out wrong or were dropped since the switch started.
  faulty: number | null;
  macs: number | null;
  poe: string;
  mac: string;
  mtu: number | null;
  duplex: string;
  addresses: string[];
  since: string;
};

const num = (v: unknown) => (typeof v === "number" ? v : null);
const text = (v: unknown) => (typeof v === "string" ? v : "");

// portsNow puts those tables together by the port's name. The switch gives each of them on its
// own, and one that it does not have leaves its columns empty.
export function portsNow(value: (key: string) => unknown): PortNow[] {
  const by = (key: string, id: string) => new Map(rowsOf(value(key)).map((r) => [String(r[id] ?? ""), r]));
  const named = by("switch.ports", "port");
  const vlans = by("switch.port_vlans", "port");
  const macs = by("switch.macs", "port");
  const poe = by("switch.poe", "port");
  const traffic = by("net.traffic", "name");
  return rowsOf(value("net.interfaces"))
    .map((r): PortNow => {
      const port = String(r.name ?? "");
      const n = named.get(port);
      const v = vlans.get(port);
      const go = traffic.get(port);
      const wrong = go ? [go.rx_errors, go.tx_errors, go.rx_dropped, go.tx_dropped].map(num).filter((x) => x !== null) : [];
      return {
        port,
        alias: text(n?.alias),
        state: n?.admin_state === "down" ? "off" : r.state === "up" || r.state === "down" ? r.state : "",
        speed: num(r.speed_mbps),
        vlan: num(v?.vlan),
        tagged: text(v?.tagged),
        rx: num(go?.rx_bytes_per_sec),
        tx: num(go?.tx_bytes_per_sec),
        faulty: wrong.length ? wrong.reduce((a, b) => a + b, 0) : null,
        macs: num(macs.get(port)?.macs),
        poe: text(poe.get(port)?.state),
        mac: text(r.mac),
        mtu: num(r.mtu),
        duplex: text(r.duplex),
        addresses: Array.isArray(r.addresses) ? r.addresses.map(String) : [],
        since: text(n?.last_change),
      };
    })
    .sort((a, b) => inOrder(a.port, b.port));
}

// findPorts is the ports whose name, alias, VLANs or address have every word typed.
export function findPorts(all: PortNow[], typed: string): PortNow[] {
  const words = typed.toLowerCase().split(/\s+/).filter(Boolean);
  return all.filter((p) => {
    const s = [p.port, p.alias, p.vlan ?? "", p.tagged, p.mac, ...p.addresses].join(" ").toLowerCase();
    return words.every((w) => s.includes(w));
  });
}
