// A device's ports as the server joins them: the cable on record beside what LLDP says is there.
import type { S } from "../api/client";

// farSeen is the neighbor to go by at a port: one that is a device on record before one that is
// not, and one a collection saw lately before one left over from before a failed one.
export function farSeen(p: S["DevicePort"]): S["SeenPeer"] | undefined {
  const rank = (x: S["SeenPeer"]) => (x.stale ? 2 : 0) + (x.device_id ? 0 : 1);
  return [...p.seen].sort((a, b) => rank(a) - rank(b))[0];
}

export type CableStart = {
  // cable is the one to change; without it a new one starts with the ends in from.
  cable?: S["Cable"];
  from?: { a: S["CableEnd"]; b?: S["CableEnd"] };
  // sees is what LLDP says is at the far side: in words, the side of the form it belongs to, and
  // the end itself when it is a device on record.
  sees?: { text: string; side: "a" | "b"; end?: S["CableEnd"] };
};

// cableStart is what the cable form opens with from a port of a device: the cable that is there,
// to be put right, or a new one with both its ends filled in.
export function cableStart(device: { id: number; name: string }, p: S["DevicePort"]): CableStart {
  const far = farSeen(p);
  const end = far?.device_id ? { device_id: far.device_id, device_name: far.device_name, port: far.port } : undefined;
  const text = far ? [far.device_name || far.system_name || far.chassis_id, far.port].filter(Boolean).join(" ") : "";
  const c = p.cable;
  if (!c) return { from: { a: { device_id: device.id, device_name: device.name, port: p.port }, b: end }, sees: far && { text, side: "b", end } };
  // The far side of the form is the one this port is not at. A cable between two ports of one
  // device has the port's own side by its name.
  const here = c.b && c.b.device_id === device.id && (c.a.device_id !== device.id || c.b.port.toLowerCase() === p.port.toLowerCase()) ? "b" : "a";
  return { cable: c, sees: far && { text, side: here === "a" ? "b" : "a", end } };
}
