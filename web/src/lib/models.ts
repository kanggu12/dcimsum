// Device models: what is known of one written in words, the list in order, and the ports of a model.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { numberText, type Translate } from "./facts";
import { kgText } from "./weight";

export type ModelRow = S["DeviceModel"];
export type LibraryModel = S["LibraryModel"];

// known is whether a value of the list was given by anybody: one unit stands in it for a height that
// nobody knows.
export const known = (m: ModelRow, field: string): boolean => !!m.from[field];

// stands tells whether a height means anything: a UPS, a cooling unit or a sensor that nobody gave one stands on the floor
// or hangs on a wall, and one unit is only what every new device has.
export const stands = (m: ModelRow): boolean => known(m, "height_u") && !(["ups", "cooling", "sensor"].includes(m.kind ?? "") && m.from.height_u === "devices" && m.height_u === 1);

// nameOf is a model as people say it: its maker and its name.
export const nameOf = (m: { manufacturer?: string; model: string }): string => [m.manufacturer, m.model].filter(Boolean).join(" ");

// toFill is how many devices of a model lack what is known of it, or have it otherwise. A device can lack
// two things, so that it is counted for each.
export const toFill = (m: ModelRow): number => m.unweighed * (m.from.weight_kg ? 1 : 0) + m.other_weight + m.other_height + m.no_inlets + m.unrecorded;

// Taken is a model picked for a device: of those here or of the library, with what is known of it.
export type Taken = {
  manufacturer: string;
  model: string;
  kind?: string;
  height_u?: number;
  full_depth?: boolean;
  bays: number;
  weight_kg?: number;
  power_inlets?: number;
  pdu_outlets?: number;
  panel_ports?: number;
  // from is where the values are from, when all of them are from one place.
  from: "own" | "devices" | "library";
};

const some = <T>(v: T | null | undefined): T | undefined => v ?? undefined;

// fromHere is a model of the list as one that is picked.
export function fromHere(m: ModelRow): Taken {
  const places = new Set(["height_u", "weight_kg", "power_inlets"].map((f) => m.from[f]).filter(Boolean));
  return {
    manufacturer: m.manufacturer,
    model: m.model,
    kind: known(m, "kind") ? m.kind : undefined,
    height_u: known(m, "height_u") ? m.height_u : undefined,
    full_depth: known(m, "full_depth") ? m.full_depth : undefined,
    bays: m.bays,
    weight_kg: some(m.weight_kg),
    power_inlets: some(m.power_inlets),
    pdu_outlets: some(m.pdu_outlets),
    panel_ports: some(m.panel_ports),
    // What the library has goes last: with a value of a person among them the whole is said to be theirs.
    from: places.has("own") ? "own" : places.has("devices") ? "devices" : "library",
  };
}

// fromLibrary is a model of the library as one that is picked.
export const fromLibrary = (m: LibraryModel): Taken => ({
  manufacturer: m.manufacturer,
  model: m.model,
  kind: m.kind,
  height_u: some(m.height_u),
  full_depth: m.full_depth,
  bays: 1,
  weight_kg: some(m.weight_kg),
  power_inlets: some(m.power_inlets),
  pdu_outlets: some(m.pdu_outlets),
  panel_ports: some(m.panel_ports),
  from: "library",
});

// fromFacts is what is known of a model that was typed whole and not picked; undefined when nothing is.
export function fromFacts(f: S["ModelFacts"]): Taken | undefined {
  if (!Object.keys(f.from).length) return undefined;
  const places = new Set(Object.values(f.from));
  return {
    manufacturer: f.manufacturer,
    model: f.model,
    kind: f.kind,
    height_u: some(f.height_u),
    full_depth: some(f.full_depth),
    bays: f.bays,
    weight_kg: some(f.weight_kg),
    power_inlets: some(f.power_inlets),
    pdu_outlets: some(f.pdu_outlets),
    panel_ports: some(f.panel_ports),
    from: places.has("own") ? "own" : places.has("devices") ? "devices" : "library",
  };
}

// whatText is the values a model brought, in a few words: 2U, 25.1 kg, 2 power inlets.
export function whatText(t: Translate, locale: Locale, m: Pick<Taken, "height_u" | "full_depth" | "weight_kg" | "power_inlets" | "pdu_outlets" | "panel_ports" | "kind">): string {
  return [
    m.height_u != null && t("model.what.height", { n: m.height_u }),
    m.full_depth === false && t("model.what.half"),
    m.weight_kg != null && `${kgText(locale, m.weight_kg, 2)} kg`,
    m.kind === "pdu" && m.pdu_outlets != null && t("model.what.outlets", { n: m.pdu_outlets }),
    m.kind === "patch_panel" && m.panel_ports != null && t("model.what.pairs", { n: m.panel_ports }),
    m.kind !== "pdu" && m.kind !== "patch_panel" && m.power_inlets != null && t("model.what.inlets", { n: m.power_inlets }),
  ]
    .filter(Boolean)
    .join(", ");
}

// wattText is a number of watts as a list has it.
export const wattText = (locale: Locale, w: number | null | undefined): string => (w == null ? "" : `${numberText(locale, w, 0)} W`);

// Types of ports by NetBox's names for them, as people write them. One that is not here is shown as it is.
const types: Record<string, string> = {
  "100base-tx": "100BASE-T",
  "1000base-t": "1000BASE-T",
  "2.5gbase-t": "2.5GBASE-T",
  "5gbase-t": "5GBASE-T",
  "10gbase-t": "10GBASE-T",
  "1000base-x-sfp": "SFP 1G",
  "10gbase-x-sfpp": "SFP+ 10G",
  "25gbase-x-sfp28": "SFP28 25G",
  "50gbase-x-sfp56": "SFP56 50G",
  "40gbase-x-qsfpp": "QSFP+ 40G",
  "100gbase-x-qsfp28": "QSFP28 100G",
  "200gbase-x-qsfp56": "QSFP56 200G",
  "400gbase-x-qsfpdd": "QSFP-DD 400G",
  "400gbase-x-osfp": "OSFP 400G",
  "800gbase-x-osfp": "OSFP 800G",
  "800gbase-x-qsfpdd": "QSFP-DD 800G",
  "infiniband-hdr": "InfiniBand HDR",
  "infiniband-ndr": "InfiniBand NDR",
  "16gfc-sfpp": "FC 16G",
  "32gfc-sfp28": "FC 32G",
  "rj-45": "RJ-45",
  "rj-12": "RJ-12",
  "de-9": "DE-9",
  "usb-a": "USB-A",
  "usb-c": "USB-C",
  "usb-mini-b": "USB Mini-B",
  "usb-micro-b": "USB Micro-B",
  "8p8c": "8P8C",
  lc: "LC",
  sc: "SC",
  mpo: "MPO",
  "iec-60320-c13": "C13",
  "iec-60320-c14": "C14",
  "iec-60320-c19": "C19",
  "iec-60320-c20": "C20",
};
export const portType = (type: string | undefined): string => (type ? (types[type] ?? type) : "");
export const portTypes = Object.keys(types);

// countPorts is how many ports a line of names stands for: Ethernet1/[1-48] is 48. One whose count goes
// down stands for none.
export function countPorts(names: string): number {
  if (!names.trim()) return 0;
  let n = 1;
  for (const m of names.matchAll(/\[(\d{1,6})-(\d{1,6})\]/g)) {
    const from = Number(m[1]);
    const to = Number(m[2]);
    if (to < from) return 0;
    n *= to - from + 1;
  }
  return n;
}

export type Col = "model" | "devices" | "height" | "weight" | "max" | "watts" | "support" | "gaps";

// by is what each column sorts by; a model that does not say goes last either way.
const by: Record<Col, (m: ModelRow) => string | number | undefined> = {
  model: (m) => nameOf(m),
  devices: (m) => m.devices,
  height: (m) => (known(m, "height_u") ? m.height_u : undefined),
  weight: (m) => m.weight_kg ?? undefined,
  max: (m) => m.max_watts ?? undefined,
  watts: (m) => m.seen_watts ?? undefined,
  support: (m) => m.end_of_support ?? undefined,
  gaps: (m) => toFill(m) || undefined,
};

export function sorted(list: readonly ModelRow[], sort: string): ModelRow[] {
  const down = sort.startsWith("-");
  const key = by[(down ? sort.slice(1) : sort) as Col] ?? by.devices;
  const names = new Intl.Collator("en", { numeric: true, sensitivity: "base" });
  const usual = (a: ModelRow, b: ModelRow) => names.compare(nameOf(a), nameOf(b));
  return [...list].sort((a, b) => {
    const x = key(a);
    const y = key(b);
    if (x === undefined || y === undefined) return x === y ? usual(a, b) : x === undefined ? 1 : -1;
    const c = typeof x === "string" ? names.compare(x, y as string) : x - (y as number);
    return (down ? -c : c) || usual(a, b);
  });
}
