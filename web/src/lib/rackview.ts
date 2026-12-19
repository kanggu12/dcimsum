// What a rack's drawing says of each device and what its head says of them together: the light of
// a plate, the value each view puts on the plates, and the sums over the rack.
import type { S } from "../api/client";
import { HOT, WARM } from "../pages/plan/paint";

type Device = S["Device"];

// failing is whether the newest collection of a device failed, over SSH or the BMC. One that waits
// for an admin to confirm the connection did not fail: nothing was tried (the server's rule, in
// store.failingSQL).
export function failing(d: Device): boolean {
  const o = d.observed;
  return (o.last_ssh === "failed" && o.last_ssh_error !== "reach_unconfirmed") || (o.last_bmc === "failed" && o.last_bmc_error !== "reach_unconfirmed");
}

// Condition is how a device is doing: the light on its plate and in the list beside, the words for
// the light, and whether it counts as trouble in the rack's head.
export type Condition = { light: string; word: string; trouble: boolean };

// condition is the one place that decides it. Everything on a rack's page that shows how a device
// is doing asks here: the light of a plate (Elevation), the rows of the list, the rack's head.
export function condition(d: Device): Condition {
  return { light: `led-${d.status}`, word: `status.${d.status}`, trouble: d.status === "failed" };
}

// RackSum is what the devices of a rack say together.
export type RackSum = {
  // What their BMCs say they draw, and how many of them say so; null when none does.
  watts: number | null;
  read: number;
  // The warmest air taken in.
  inlet: number | null;
  drift: number;
  failing: number;
  trouble: number;
  // The most one device draws, which the bars of the power view are measured by.
  most: number;
};

export function sumUp(devices: Device[]): RackSum {
  const s: RackSum = { watts: null, read: 0, inlet: null, drift: 0, failing: 0, trouble: 0, most: 0 };
  for (const d of devices) {
    const { power_watts: w, inlet_c: c } = d.observed;
    if (w != null) {
      s.watts = (s.watts ?? 0) + w;
      s.read++;
      s.most = Math.max(s.most, w);
    }
    if (c != null) s.inlet = Math.max(s.inlet ?? -Infinity, c);
    if (d.drift_count > 0) s.drift++;
    if (failing(d)) s.failing++;
    if (condition(d).trouble) s.trouble++;
  }
  return s;
}

// The views of a rack: what its plates say beside their names.
export const views = ["model", "power", "temp", "role", "drift"] as const;
export type View = (typeof views)[number];

// heat is the tone of an inlet temperature, by the limits the plan paints racks with.
export const heat = (c: number): "warn" | "bad" | undefined => (c > HOT ? "bad" : c > WARM ? "warn" : undefined);

// watts writes a power: a device's in watts, a kilowatt and more in kilowatts.
export const wattsOf = (w: number): string => (w >= 1000 ? `${(w / 1000).toFixed(1)} kW` : `${Math.round(w)} W`);

// Said is what a view puts on one plate: the words, their tone, whether they are a measure (which
// stand in a column at the right, where words follow the name), and for power the share of the
// rack's largest, drawn as a bar behind them. Nothing known is an empty text.
export type Said = { text: string; tone?: "warn" | "bad"; measure?: boolean; share?: number };

export function said(view: View, d: Device, sum: RackSum, t: (key: string, vars?: Record<string, string | number>) => string): Said {
  const o = d.observed;
  switch (view) {
    case "model":
      return { text: o.model || d.recorded_model || "" };
    case "power":
      if (o.power_watts != null) return { text: wattsOf(o.power_watts), measure: true, share: sum.most > 0 ? o.power_watts / sum.most : 0 };
      return { text: o.power_state === "off" ? t("power.off") : "", measure: true };
    case "temp":
      return o.inlet_c != null ? { text: `${Math.round(o.inlet_c)} °C`, measure: true, tone: heat(o.inlet_c) } : { text: "" };
    case "role":
      return { text: d.role_name ?? "" };
    case "drift":
      return d.drift_count > 0 ? { text: t("rack.view.drift_n", { n: d.drift_count }), measure: true, tone: "warn" } : { text: "" };
  }
}

// finds is whether a device answers what was typed in the rack's search: every word of it, in its
// name, model, serial, address, role, kind or tags.
export function finds(d: Device, text: string): boolean {
  const o = d.observed;
  const all = [d.name, d.host_ip, d.bmc_address, o.model, d.recorded_model, o.serial, d.recorded_serial, o.hostname, d.recorded_hostname, d.asset_tag, d.role_name, d.kind, ...(d.tags ?? [])]
    .filter(Boolean)
    .join("\n")
    .toLowerCase();
  return text
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => all.includes(w));
}

// copyName is the name of a device's copy in a copied rack: the first rack's name in it is made the
// new one's, in the case it was written in (pdu-a01-a becomes pdu-a02-a); one that does not have
// it gets the new rack's name after its own. The command line does the same.
export function copyName(device: string, from: string, to: string): string {
  const small = device === device.toLowerCase();
  const at = from ? device.toLowerCase().indexOf(from.toLowerCase()) : -1;
  if (at < 0) return `${device}-${small ? to.toLowerCase() : to}`;
  const was = device.slice(at, at + from.length);
  const now = was === was.toLowerCase() && from !== from.toLowerCase() ? to.toLowerCase() : to;
  return device.slice(0, at) + now + device.slice(at + from.length);
}
