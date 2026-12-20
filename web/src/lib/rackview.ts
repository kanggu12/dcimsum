// What a rack's drawing says of each device and what its head says of them together: the light of
// a plate, the value each view puts on the plates, and the sums over the rack.
import type { S } from "../api/client";
import { faultName } from "./health";
import { toneOf, usualHeat, type Heat } from "./heat";
import { heatOf } from "./hues";
import { kilos } from "./weight";

type Device = S["Device"];

// Condition is how a device is doing: the light on its plate and in the list beside, the words for
// the light, and what it counts as in the rack's head.
export type Condition = { light: string; word: string; trouble?: "critical" | "warning" };

// condition is the one place that decides it. Everything on a rack's page that shows how a device
// is doing asks here: the light of a plate (Elevation), the rows of the list, the rack's head.
// What is wrong with it leads. Then comes a status that says it is not in service, where nothing
// being known of its health is no news; a device in service shows its health.
export function condition(d: Device): Condition {
  // Recorded as failed, and nothing read of it says why: the record itself is what is wrong.
  if (d.status === "failed" && !d.issues.some((i) => !i.acked && i.level === "critical")) return { light: "led-failed", word: "status.failed", trouble: "critical" };
  if (d.health === "critical" || d.health === "warning") return { light: `hp-${d.health}`, word: `health.${d.health}`, trouble: d.health };
  // Someone turned it off from here: in service by its record, and off on purpose.
  if (d.observed.turned_off_at && d.status === "active") return { light: "led-offline", word: "power.turned_off" };
  if (d.status !== "active") return { light: `led-${d.status}`, word: `status.${d.status}` };
  return { light: `hp-${d.health}`, word: `health.${d.health}` };
}

// RackSum is what the devices of a rack say together.
export type RackSum = {
  // What their BMCs say they draw, and how many of them say so; null when none does.
  watts: number | null;
  read: number;
  // The warmest air taken in.
  inlet: number | null;
  drift: number;
  critical: number;
  warning: number;
  // The most one device draws, which the bars of the power view are measured by.
  most: number;
  // What those whose weight is recorded weigh, how many others there are, and the heaviest.
  kg: number | null;
  unweighed: number;
  heaviest: number;
};

export function sumUp(devices: Device[]): RackSum {
  const s: RackSum = { watts: null, read: 0, inlet: null, drift: 0, critical: 0, warning: 0, most: 0, kg: null, unweighed: 0, heaviest: 0 };
  for (const d of devices) {
    // What a BMC said before it stopped answering is not what is now.
    const { power_watts: w, inlet_c: c } = d.observed.power_stale ? { power_watts: null, inlet_c: null } : d.observed;
    if (w != null) {
      s.watts = (s.watts ?? 0) + w;
      s.read++;
      s.most = Math.max(s.most, w);
    }
    if (c != null) s.inlet = Math.max(s.inlet ?? -Infinity, c);
    if (d.weight_kg == null) s.unweighed++;
    else {
      s.kg = kilos((s.kg ?? 0) + d.weight_kg);
      s.heaviest = Math.max(s.heaviest, d.weight_kg);
    }
    if (d.drift_count > 0) s.drift++;
    const trouble = condition(d).trouble;
    if (trouble) s[trouble]++;
  }
  return s;
}

// The foot of the scale of air: no room is run colder.
const COLD = 15;

// The views of a rack: what its plates say beside their names.
export const views = ["model", "issues", "load", "power", "temp", "weight", "role", "drift"] as const;
export type View = (typeof views)[number];

// watts writes a power: a device's in watts, a kilowatt and more in kilowatts.
export const wattsOf = (w: number): string => (w >= 1000 ? `${(w / 1000).toFixed(1)} kW` : `${Math.round(w)} W`);

// Said is what a view puts on one plate: the words, their tone, whether they are a measure (which
// stand in a column at the right, where words follow the name), and for a measure the share of its
// scale and the colour of its nature, drawn as a row of slats where the plate's front would be: of
// power and of weight the share of the rack's largest, of air how far it is up to the limit of the settings.
// Nothing known is an empty text.
export type Said = { text: string; tone?: "warn" | "bad"; measure?: boolean; share?: number; colour?: string };

export function said(view: View, d: Device, sum: RackSum, t: (key: string, vars?: Record<string, string | number>) => string, heat: Heat = usualHeat): Said {
  const o = d.observed;
  switch (view) {
    case "model":
      return { text: o.model || d.recorded_model || "" };
    case "issues": {
      // Those someone has said they know of are left out, as in the light.
      const open = d.issues.filter((i) => !i.acked);
      const worst = open.find((i) => i.level === "critical") ?? open[0];
      if (!worst) return { text: "" };
      return { text: open.length > 1 ? t("rack.view.issue_more", { what: faultName(t, worst.code), n: open.length - 1 }) : faultName(t, worst.code), tone: worst.level === "critical" ? "bad" : "warn" };
    }
    case "load": {
      if (o.reading_stale) return { text: "", measure: true };
      // A machine with GPUs is as busy as they are; its processors mostly feed them.
      const gpu = o.gpu_busy != null;
      const busy = gpu ? o.gpu_busy : o.cpu_busy;
      return busy != null ? { text: `${gpu ? "GPU" : "CPU"} ${Math.round(busy)}%`, measure: true, share: busy / 100, colour: "var(--load)" } : { text: "", measure: true };
    }
    case "power":
      if (o.power_stale) return { text: "", measure: true };
      if (o.power_watts != null) return { text: wattsOf(o.power_watts), measure: true, share: sum.most > 0 ? o.power_watts / sum.most : 0, colour: "var(--watt)" };
      return { text: o.power_state === "off" ? t("power.off") : "", measure: true };
    case "temp":
      if (o.inlet_c == null || o.power_stale) return { text: "", measure: true };
      return { text: `${Math.round(o.inlet_c)} °C`, measure: true, tone: toneOf(o.inlet_c, heat), share: Math.min(1, Math.max(0.02, (o.inlet_c - COLD) / (heat.hot + 5 - COLD))), colour: heatOf(o.inlet_c, { low: COLD, ...heat }).css };
    case "weight":
      if (d.weight_kg == null) return { text: "", measure: true };
      return { text: `${Math.round(d.weight_kg * 10) / 10} kg`, measure: true, share: sum.heaviest > 0 ? d.weight_kg / sum.heaviest : 0, colour: "var(--steel)" };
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
  const all = [d.name, d.host_ip, d.bmc_address, d.snmp_address, o.model, d.recorded_model, o.serial, d.recorded_serial, o.hostname, d.recorded_hostname, d.asset_tag, d.role_name, d.kind, ...(d.tags ?? [])]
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
