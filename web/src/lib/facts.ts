// What collection saw, written for people. The fact catalog (GET /facts) says each fact's type,
// unit and group; the pages are drawn from it, so a fact the collector starts to report shows up
// without a change here. Only a few facts are named in the pages, where a page needs one value in
// a fixed place (the power state at the top of the BMC tab).
import { useQuery } from "@tanstack/react-query";
import { api, call, type S } from "../api/client";
import { translate, type Locale, type Vars } from "../i18n";
import { bytes } from "./format";
import { numberWriter } from "./writers";

export type CatalogFact = S["CatalogFact"];
export type CatalogColumn = S["CatalogColumn"];
export type Translate = (key: string, vars?: Vars) => string;
export type Row = Record<string, unknown>;

// useCatalog is the fact catalog. It changes only with the server's version, so it is read once.
export function useCatalog() {
  return useQuery({
    queryKey: ["fact-catalog"],
    queryFn: () => call(api.GET("/facts")),
    staleTime: Infinity,
    select: (d) => d.items,
  });
}

// The groups each tab of a device shows, in the order they are read: what the machine is, then
// what a PDU or a UPS gives, what a cooling unit does and what the sensors of the room say, then its parts from the processor out.
// What runs on it, network and BMC have tabs of their own.
export const hardwareGroups = ["system", "power", "cooling", "room", "cpu", "memory", "storage", "gpu", "infiniband"] as const;

// Words that are written in capitals or a set way, for keys that have no words of their own.
const spelled: Record<string, string> = {
  bmc: "BMC",
  cpu: "CPU",
  gpu: "GPU",
  os: "OS",
  ib: "InfiniBand",
  id: "ID",
  ip: "IP",
  mac: "MAC",
  mtu: "MTU",
  mhz: "MHz",
  mbps: "Mbps",
  gbps: "Gbps",
  mts: "MT/s",
  uuid: "UUID",
  sku: "SKU",
  bios: "BIOS",
  vbios: "VBIOS",
  numa: "NUMA",
  pci: "PCI",
  psus: "PSUs",
  nics: "NICs",
  sel: "SEL",
  lldp: "LLDP",
  fqdn: "FQDN",
  ntp: "NTP",
  ipmi: "IPMI",
  lsm: "LSM",
  wwn: "WWN",
  hctl: "HCTL",
  lid: "LID",
  sm: "SM",
  guid: "GUID",
  ca: "CA",
  rss: "RSS",
  pid: "PID",
  selinux: "SELinux",
  apparmor: "AppArmor",
  redfish: "Redfish",
  snmp: "SNMP",
  pdu: "PDU",
  vlan: "VLAN",
  vlans: "VLANs",
  macs: "MACs",
  poe: "PoE",
};

// humanize turns a key into words: "cpu.max_mhz" is "CPU max MHz". It is the fallback for a fact
// or column the word files do not name yet, so that a new fact is readable at once.
export function humanize(key: string): string {
  const words = key.split(/[._]/).filter(Boolean);
  return words
    .map((w, i) => spelled[w] ?? (i === 0 ? w.charAt(0).toUpperCase() + w.slice(1) : w))
    .join(" ");
}

// lookup is the translation of key, or the fallback when the word files have none.
export function lookup(t: Translate, key: string, fallback: string) {
  const v = t(key);
  return v === key ? fallback : v;
}

export const factLabel = (t: Translate, key: string) => lookup(t, `fact.${key}`, humanize(key));
export const columnLabel = (t: Translate, col: string) => lookup(t, `factcol.${col}`, humanize(col));
export const groupLabel = (t: Translate, group: string) => lookup(t, `factgroup.${group}`, humanize(group));

// numberText writes a number with the locale's grouping and at most two decimals.
export function numberText(locale: Locale, n: number, digits = 2): string {
  return numberWriter(locale === "ko" ? "ko-KR" : "en-US", { maximumFractionDigits: digits }).format(n);
}

// kwText writes watts in kilowatts, the same on every page: with one digit, and under one kilowatt
// with two.
export const kwText = (locale: Locale, watts: number): string => numberText(locale, watts / 1000, Math.abs(watts) < 1000 ? 2 : 1);

// kwTenths writes watts in kilowatts always with one digit after the point, for loads that stand
// in a column: "3" beside "2.9" and "15.9" did not end in one line.
export const kwTenths = (locale: Locale, watts: number): string =>
  numberWriter(locale === "ko" ? "ko-KR" : "en-US", { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(watts / 1000);

// duration writes seconds as the two largest units: "12 d 4 h", "3 min 20 s". Below a second it
// is milliseconds, for a clock's offset.
export function duration(locale: Locale, seconds: number): string {
  const u = { d: translate(locale, "dur.d"), h: translate(locale, "dur.h"), m: translate(locale, "dur.m"), s: translate(locale, "dur.s") };
  const sign = seconds < 0 ? "-" : "";
  const s = Math.abs(seconds);
  // Nothing at all is no fraction of a second: a UPS on the mains was "0 ms" on its battery.
  if (s === 0) return `0${locale === "ko" ? "" : " "}${u.s}`;
  if (s < 1) return `${sign}${numberText(locale, s * 1000, s * 1000 < 10 ? 2 : 0)} ms`;
  const parts: [number, string][] = [
    [Math.floor(s / 86400), u.d],
    [Math.floor((s % 86400) / 3600), u.h],
    [Math.floor((s % 3600) / 60), u.m],
    [Math.floor(s % 60), u.s],
  ];
  const first = parts.findIndex(([n]) => n > 0);
  const shown = parts.slice(first, first + 2).filter(([n]) => n > 0);
  // Korean writes the unit on the number, with no space.
  const gap = locale === "ko" ? "" : " ";
  return sign + shown.map(([n, w]) => `${n}${gap}${w}`).join(" ");
}

// withUnit writes a number in its unit, in the size a person reads it in.
export function withUnit(locale: Locale, n: number, unit: string | undefined): string {
  switch (unit) {
    case "bytes":
      return bytes(n);
    case "bytes_per_sec":
      return `${bytes(n)}/s`;
    case "hours":
      return duration(locale, n * 3600);
    case "mhz":
      return n >= 1000 ? `${numberText(locale, n / 1000)} GHz` : `${numberText(locale, n)} MHz`;
    case "mbps":
      return n >= 1000 ? `${numberText(locale, n / 1000)} Gb/s` : `${numberText(locale, n)} Mb/s`;
    case "seconds":
      return duration(locale, n);
    case "celsius":
      return `${numberText(locale, n, 1)} °C`;
    case "watts":
      return `${numberText(locale, n, 1)} W`;
    case "kg":
      return `${numberText(locale, n, 1)} kg`;
    case "rpm":
      return `${numberText(locale, n, 0)} RPM`;
    case "volts":
      return `${numberText(locale, n)} V`;
    case "amps":
      return `${numberText(locale, n)} A`;
    case "percent":
      return `${numberText(locale, n, 1)}%`;
    case "hertz":
      return `${numberText(locale, n)} Hz`;
    case "cfm":
      return `${numberText(locale, n, 0)} CFM`;
    case "dbm":
      return `${numberText(locale, n)} dBm`;
    default:
      return numberText(locale, n);
  }
}

// An RFC 3339 time, as the BMC's event log and other tables give them.
const isoTime = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/;
export const isTime = (v: unknown): v is string => typeof v === "string" && isoTime.test(v);

// boolWords are the words of a yes or no fact that says a state with words of its own, by its key:
// [the word for yes, for no]. A cooling unit's leak is said as the plan says it.
const boolWords: Record<string, [string, string]> = { "cooling.leak": ["unit.leak", "unit.dry"] };

// So many seconds behind, five years of them, is no clock that runs badly.
const YEARS = 5 * 365 * 86400;

// valueText writes a fact's value. Tables are drawn by the page, not written here. key is the
// fact's, for the yes or no facts with words of their own.
export function valueText(v: unknown, type: string, unit: string | undefined, locale: Locale, t: Translate, key?: string): string {
  if (v === null || v === undefined || v === "") return "";
  if (type === "bool" || typeof v === "boolean") {
    const words = key ? boolWords[key] : undefined;
    return t(words ? words[v ? 0 : 1] : v ? "yes" : "no");
  }
  // A BMC whose clock nobody set begins at 1970 with every start.
  if (key === "bmc.clock_offset_seconds" && typeof v === "number" && v < -YEARS) return t("factval.clock_unset");
  if (typeof v === "number") return withUnit(locale, v, unit);
  if (Array.isArray(v)) return v.map((x) => (typeof x === "object" && x !== null ? JSON.stringify(x) : String(x))).join(", ");
  if (typeof v === "object") return JSON.stringify(v);
  return word(String(v), t, key);
}

// What the BMC says of the same thing the operating system does, by the operating system's key;
// for the memory, the modules installed before what the system was left of them.
const twins: Record<string, string[]> = {
  "bmc.system.manufacturer": ["system.manufacturer"],
  "bmc.system.model": ["system.product"],
  "bmc.system.serial": ["system.serial"],
  "bmc.system.uuid": ["system.uuid"],
  "bmc.system.sku": ["system.sku"],
  "bmc.chassis.serial": ["chassis.serial"],
  "bmc.board.serial": ["baseboard.serial"],
  "bmc.bios.version": ["bios.version"],
  "bmc.cpu_model": ["cpu.model"],
  "bmc.cpu_count": ["cpu.sockets"],
  "bmc.cpu_cores": ["cpu.cores"],
  "bmc.memory_total_bytes": ["memory.installed_bytes", "memory.total_bytes"],
};

// pairUp joins the two sides' facts of one thing: the BMC's key by the system's. One line then
// says it, and both values only where they differ; a list of each thing twice hid the few that
// do not agree among the many that do.
export function pairUp(has: (key: string) => boolean, named: (key: string) => boolean): Map<string, string> {
  const out = new Map<string, string>();
  for (const [bmc, keys] of Object.entries(twins)) {
    if (!has(bmc)) continue;
    const own = keys.find(has) ?? keys.find(named);
    if (own) out.set(own, bmc);
  }
  return out;
}

// sameText is whether two values read as one: "Dell Inc." and "DELL INC." do.
export const sameText = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

// word puts the words collection uses in values (ok, warning, up, fan, ssd) into the page's
// language; any other text is shown as collection read it.
function word(v: string, t: Translate, key?: string): string {
  // A graphics driver says "Enabled" where everything else that is read is in small letters.
  const said = v === "Enabled" || v === "Disabled" ? v.toLowerCase() : v;
  if (!/^[a-z_]+$/.test(said)) return v;
  // A word that means something else in one fact: a UPS that is "normal" gives the mains.
  const own = key ? t(`factval.${key}.${said}`) : "";
  if (own && own !== `factval.${key}.${said}`) return own;
  const k = `factval.${said}`;
  const w = t(k);
  return w === k ? v : w;
}

// isData tells whether a value is an identifier to set in the monospaced face: addresses,
// serials, versions, MACs. Names with spaces ("PowerEdge R760") stay in the text face, and so do
// amounts and times, as they are in every list.
export function isData(v: unknown): boolean {
  if (typeof v !== "string" || v.length > 80 || isTime(v)) return false;
  return /^[\w.:/@+-]+$/.test(v) && /\d/.test(v);
}

// rowsOf is a table fact's rows; anything else is no rows.
export function rowsOf(v: unknown): Row[] {
  return Array.isArray(v) ? v.filter((r): r is Row => typeof r === "object" && r !== null && !Array.isArray(r)) : [];
}

// The words collection uses for health and state, so that a page can colour them. Words it
// does not know stay plain: a colour that guesses is worse than none.
const tones: Record<string, "ok" | "warn" | "bad" | "off"> = {
  ok: "ok",
  up: "ok",
  active: "ok",
  running: "ok",
  online: "ok",
  enabled: "ok",
  warning: "warn",
  degraded: "warn",
  rebuilding: "warn",
  copying: "warn",
  inactive: "bad",
  critical: "bad",
  failed: "bad",
  error: "bad",
  offline: "bad",
  missing: "bad",
  absent: "off",
  down: "off",
  disabled: "off",
  unknown: "off",
};
// Columns whose words are states, and facts that are a state on their own.
const stateColumns = new Set(["status", "health", "severity", "state", "link", "battery"]);

export function toneOf(column: string, v: unknown): "ok" | "warn" | "bad" | "off" | "" {
  if (typeof v !== "string") return "";
  const last = column.split(".").pop() ?? column;
  if (!stateColumns.has(last)) return "";
  return tones[v.toLowerCase()] ?? "";
}

// tableColumns are the columns a table is drawn with. A column called unit gives the unit of
// the numbers of its row that have none of their own (sensors of all kinds in one table); it is
// then shown with those numbers, not as a column of its own.
export function tableColumns(f: CatalogFact): { columns: CatalogColumn[]; rowUnit: boolean } {
  const all = f.columns ?? [];
  const rowUnit = all.some((c) => c.key === "unit");
  return { columns: rowUnit ? all.filter((c) => c.key !== "unit") : all, rowUnit };
}

// Numbers that name a thing: "port 6,818" is no port.
const namesInNumbers = new Set(["pid", "port", "index", "lid", "sm_lid", "id", "metric", "uid", "vlan", "class", "code"]);

// cellText writes one cell of a table fact.
export function cellText(row: Row, col: CatalogColumn, rowUnit: boolean, locale: Locale, t: Translate): string {
  const v = row[col.key];
  if (typeof v === "number" && namesInNumbers.has(col.key)) return String(v);
  const unit = col.unit || (rowUnit && typeof v === "number" ? unitWord(row.unit) : undefined);
  // With the column, as smoke is a kind of sensor and what one has found.
  return valueText(v, col.type, unit, locale, t, col.key);
}

// unitWord maps the unit a row names (as a BMC writes it) to the catalog's units.
function unitWord(u: unknown): string | undefined {
  if (typeof u !== "string") return undefined;
  const k = u.toLowerCase().replace(/[^a-z%]/g, "");
  const map: Record<string, string> = {
    celsius: "celsius",
    c: "celsius",
    degreesc: "celsius",
    rpm: "rpm",
    v: "volts",
    volts: "volts",
    a: "amps",
    amps: "amps",
    w: "watts",
    watts: "watts",
    "%": "percent",
    percent: "percent",
    hertz: "hertz",
    cfm: "cfm",
    dbm: "dbm",
  };
  return map[k];
}

// tableChange counts what changed between two versions of a table fact, row by row on its
// identity column: "2 added, 1 removed, 3 changed".
export function tableChange(f: CatalogFact | undefined, before: unknown, after: unknown): { added: string[]; removed: string[]; changed: string[] } {
  const id = f?.identity || "";
  const key = (r: Row, i: number) => (id && r[id] !== undefined ? String(r[id]) : String(i));
  const a = new Map(rowsOf(before).map((r, i) => [key(r, i), r]));
  const b = new Map(rowsOf(after).map((r, i) => [key(r, i), r]));
  const added = [...b.keys()].filter((k) => !a.has(k));
  const removed = [...a.keys()].filter((k) => !b.has(k));
  // A row whose only change is in a reading that moves on every run (a sensor's value, a
  // supply's draw) has not changed, as the server keeps it out of the history for the same reason.
  const moving = new Set((f?.columns ?? []).filter((c) => c.volatile).map((c) => c.key));
  const steady = (r: Row | undefined) => JSON.stringify(Object.entries(r ?? {}).filter(([k]) => !moving.has(k)));
  const changed = [...b.keys()].filter((k) => a.has(k) && steady(a.get(k)) !== steady(b.get(k)));
  return { added, removed, changed };
}
