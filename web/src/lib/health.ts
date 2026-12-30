// What is wrong with a device, written for people. The server works out the faults
// (internal/health) and names each with a code, the part it is of, and a reading; the words for
// them are here.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { withUnit, type Translate } from "./facts";
import { aroundIssue } from "./range";
import { everywhere } from "./where";

export type Health = S["Device"]["health"];
// An issue as a device carries it, or as the list of all of them does.
export type Fault = Pick<S["DeviceIssue"], "code" | "subject" | "level" | "value" | "unit" | "detail"> & { limit?: number | null };

// The order states are shown in: what needs someone first.
export const healths = ["critical", "warning", "ok", "unknown"] as const;

// codes are the kinds of fault, in the server's order (health.Codes).
export const codes = [
  "ssh", "bmc", "snmp", "snmp.smoke", "bmc.other_machine", "leak.detected", "power.battery_low", "power_off", "power.over", "snmp.bank_over", "power.on_battery", "power.ups_load", "cluster_node", "cluster_alert", "cooling.alarm", "snmp.battery_replace", "snmp.self_test", "drive", "array", "raid_controller", "psu", "gpu_lost", "gpu_fault", "gpu_ecc", "dimm", "bmc.log", "kernel.hardware", "tool.stuck", "sensor", "bmc_health", "inlet", "gpu_temp", "power.failover_over", "filesystem.hung", "filesystem", "filesystem.filling", "memory", "link", "ib_port", "gpu_link", "pci_link", "power.single_source",
  "service", "certificate", "clock", "life.rma_return", "life.warranty_ending", "life.end_of_support", "life.firmware",
] as const;

// rackCodes are the kinds of fault of a rack, which no device has: a check at the rack overdue, or more in it than it
// may hold, or units still reserved past their day. Their issues name the rack and lead to it.
export const rackCodes = ["rack.power_over", "rack.weight_over", "check.overdue", "space.reservation_over"] as const;

// siteCodes are those of a room or of the installation as a whole, dcimsum's own among them.
export const siteCodes = ["gateway.offline", "gateway.elsewhere", "cluster.unreachable", "netbox.failed", "secret_store.error", "backup.failed", "server.disk", "server.lost", "alert.failed", "spare.low", "secret.old"] as const;

export const allCodes: string[] = [...codes, ...rackCodes, ...siteCodes];

// groups are the kinds by who looks after them, as the server has them (health.Groups).
export const groups: { name: string; codes: string[] }[] = [
  { name: "access", codes: ["ssh", "bmc", "snmp", "gateway.offline", "gateway.elsewhere", "bmc.other_machine", "power_off", "link", "ib_port"] },
  { name: "hardware", codes: ["drive", "array", "raid_controller", "psu", "gpu_lost", "gpu_fault", "gpu_ecc", "gpu_link", "pci_link", "dimm", "bmc.log", "kernel.hardware", "sensor", "bmc_health"] },
  { name: "power", codes: ["power.over", "power.failover_over", "power.single_source", "power.on_battery", "power.battery_low", "power.ups_load", "snmp.bank_over", "snmp.battery_replace", "snmp.self_test", "rack.power_over", "cooling.alarm", "leak.detected", "snmp.smoke", "inlet", "gpu_temp"] },
  { name: "capacity", codes: ["filesystem.hung", "filesystem", "filesystem.filling", "memory", "rack.weight_over", "spare.low", "space.reservation_over"] },
  { name: "software", codes: ["cluster_node", "cluster_alert", "tool.stuck", "service", "certificate", "clock"] },
  { name: "warranty", codes: ["life.warranty_ending", "life.end_of_support", "life.rma_return", "life.firmware", "check.overdue"] },
  { name: "dcimsum", codes: ["backup.failed", "server.disk", "server.lost", "alert.failed", "cluster.unreachable", "netbox.failed", "secret_store.error", "secret.old"] },
];

// Where a fault of a room or of the installation is seen.
const sitePaths: Record<string, string> = {
  "power.over": "/power", "spare.low": "/spares?low=1", "cluster.unreachable": "/clusters", "netbox.failed": "/import", "secret_store.error": "/access/stores", "gateway.offline": "/access/gateways", "gateway.elsewhere": "/access/gateways", "secret.old": "/access/credentials",
  "backup.failed": "/settings", "server.disk": "/settings", "server.lost": "/settings", "alert.failed": "/alerts",
};

// An issue out of a list, as far as it says what it is of.
type Placed = Pick<S["Issue"], "device_id" | "device_name" | "rack_id" | "rack_name" | "room_name" | "code" | "subject" | "detail">;

// ofIssue is the name of what an issue is of: a device, a rack, a room, or dcimsum itself.
export const ofIssue = (i: Pick<Placed, "device_name" | "rack_name" | "room_name">): string => i.device_name || i.rack_name || i.room_name || "dcimsum";

// The pages of these that not everybody has, and who does: for the others an issue leads no further than the list of them.
const sitePages: [string, (me: S["Me"]) => boolean][] = [
  ["/access", (me) => everywhere(me, "operator")], ["/import", (me) => everywhere(me, "operator")], ["/alerts", (me) => everywhere(me, "operator")], ["/settings", (me) => me.role === "admin"],
];
const sitePath = (code: string, me: S["Me"]): string => {
  const path = sitePaths[code] ?? "/issues";
  const page = sitePages.find(([p]) => path === p || path.startsWith(`${p}/`));
  return page && !page[1](me) ? "/issues" : path;
};

// placePath leads to that, and issueLink to where the issue itself is seen.
export const placePath = (i: Placed, me: S["Me"]): string => (i.device_id ? `/devices/${i.device_id}` : i.rack_id ? `/racks/${i.rack_id}` : sitePath(i.code, me));
export const issueLink = (i: Placed, me: S["Me"]): string => (i.device_id ? issuePath(i.device_id, i) : placePath(i, me));

// The tab of a device that shows what a fault is about. What a cluster says of it stands on the first,
// and so do the days of its warranty and of its model.
const tabs: Record<string, string> = {
  ssh: "history", bmc: "history", snmp: "history", power_off: "bmc", drive: "hardware", array: "hardware", raid_controller: "hardware", psu: "hardware", gpu_lost: "hardware", gpu_ecc: "hardware", gpu_link: "hardware", sensor: "bmc",
  "bmc.other_machine": "bmc", gpu_fault: "bmc", dimm: "bmc", "bmc.log": "bmc", "kernel.hardware": "software", "tool.stuck": "software", pci_link: "hardware",
  bmc_health: "bmc", inlet: "trends", gpu_temp: "trends", "power.single_source": "hardware", "power.failover_over": "hardware", "filesystem.hung": "hardware", filesystem: "trends", "filesystem.filling": "trends", memory: "trends", link: "network", ib_port: "hardware", service: "software", certificate: "software", clock: "hardware", cluster_node: "overview", cluster_alert: "overview",
  "leak.detected": "bmc", "power.over": "hardware", "power.ups_load": "hardware", "power.on_battery": "hardware", "power.battery_low": "hardware", "cooling.alarm": "hardware",
  "snmp.bank_over": "hardware", "snmp.smoke": "hardware", "snmp.battery_replace": "hardware", "snmp.self_test": "hardware",
  // The days of a device stand with what is on record of it, on the first tab.
  "life.warranty_ending": "overview", "life.end_of_support": "overview", "life.rma_return": "overview",
  // Its firmware is with the parts that have it.
  "life.firmware": "hardware",
};
// A switch or a PDU has no BMC: what one would say of its fans and temperatures it says over SNMP,
// and that stands with its hardware.
export const tabOf = (code: string, d?: Pick<S["Device"], "snmp_enabled" | "bmc_address">): string => {
  const tab = tabs[code] ?? "overview";
  return tab === "bmc" && d?.snmp_enabled && !d.bmc_address ? "hardware" : tab;
};

// The tables of facts whose rows faults are about, with the codes of those faults.
const rowsOfFaults: Record<string, string[]> = {
  "storage.smart": ["drive"],
  "storage.filesystems": ["filesystem.hung"],
  "bmc.drives": ["drive"],
  "storage.arrays": ["array"],
  "storage.raid_controllers": ["raid_controller"],
  "storage.raid_arrays": ["array"],
  "storage.raid_disks": ["drive"],
  "bmc.psus": ["psu"],
  "bmc.dimms": ["dimm"],
  "bmc.gpus": ["gpu_fault"],
  "pci.links": ["pci_link"],
  "bmc.sensors": ["sensor"],
  "snmp.sensors": ["sensor"],
  "pci.devices": ["gpu_lost"],
  "gpu.state": ["gpu_ecc", "gpu_link"],
  "ib.ports": ["ib_port"],
  "services.failed": ["service"],
  "tls.certificates": ["certificate"],
  "bmc.leaks": ["leak.detected"],
  "cooling.alarms": ["cooling.alarm"],
  "pdu.loads": ["snmp.bank_over"],
  "env.sensors": ["sensor", "leak.detected", "snmp.smoke"],
};
// The parts of a tab that show what faults are about: the graphs of their readings, and what the
// clusters say.
const parts: Record<string, string> = {
  memory: "memory", filesystem: "memory", "filesystem.filling": "memory", gpu_temp: "gpu", inlet: "heat", cluster_node: "nodes", cluster_alert: "nodes", "life.warranty_ending": "life", "life.end_of_support": "life", "life.rma_return": "life", "power.single_source": "feeds", "power.failover_over": "feeds", "power.over": "feeds",
};

// The graph a fault shows in, by its kind: those of the readings it is found from.
const trends: Record<string, string> = {
  memory: "memory", filesystem: "filesystem", "filesystem.filling": "filesystem", gpu_temp: "gpu", inlet: "inlet", power_off: "power", psu: "power", "power.on_battery": "battery", "power.battery_low": "battery", "leak.detected": "cooling", "cooling.alarm": "cooling", "snmp.bank_over": "bank",
};
export const trendOf = (code: string): string | undefined => trends[code];

// issuePath is where a fault is seen: the tab of its device, and on it the row of the very part. One
// seen in a graph is at the time it began, which for one of last week is not the last day.
export function issuePath(device: number, i: Pick<Fault, "code" | "subject" | "detail"> & { opened_at?: string; closed_at?: string | null }, d?: Pick<S["Device"], "snmp_enabled" | "bmc_address">): string {
  // The first tab has no name of its own in the address.
  const tab = tabOf(i.code, d);
  const span = tab === "trends" && i.opened_at ? aroundIssue(Date.parse(i.opened_at), i.closed_at ? Date.parse(i.closed_at) : null) : null;
  const path = `/devices/${device}${tab === "overview" ? "" : `/${tab}`}${span ? `?from=${Math.round(span.from)}&to=${Math.round(span.to)}` : ""}`;
  if (parts[i.code]) return `${path}#${parts[i.code]}`;
  const part = i.code === "gpu_lost" ? i.detail : i.subject;
  return part ? `${path}#${i.code}/${encodeURIComponent(part)}` : path;
}

// faultAt is the fault an address points to, and its part.
function faultAt(hash: string): { code: string; part: string } | null {
  // A code may have a dot in it, as leak.detected.
  const m = /^#([\w.]+)\/(.+)$/.exec(hash);
  if (!m) return null;
  try {
    return { code: m[1]!, part: decodeURIComponent(m[2]!) };
  } catch {
    // Typed by hand, or cut short on its way through a chat.
    return null;
  }
}

// rowAt tells the rows of a table of facts that an address points to, given what names its rows.
export function rowAt(hash: string, fact: string, identity?: string): ((row: Record<string, unknown>) => boolean) | null {
  const f = faultAt(hash);
  if (!f || !rowsOfFaults[fact]?.includes(f.code)) return null;
  if (fact === "gpu.state") return (r) => `GPU ${String(r.index)}` === f.part;
  // More than one GPU may be gone.
  const parts = f.code === "gpu_lost" ? f.part.split(", ") : [f.part];
  return identity ? (r) => parts.includes(String(r[identity])) : null;
}

// logAt is what the entries of a log are about that an address points to, a part or a kind of entry: an issue found from
// what a BMC or a kernel wrote leads to that log, with only those entries in it.
export function logAt(hash: string, source: "bmc" | "os"): string | null {
  const f = faultAt(hash);
  return f?.code === (source === "bmc" ? "bmc.log" : "kernel.hardware") ? f.part : null;
}

// portAt is the network port an address points to.
export function portAt(hash: string): string | null {
  const f = faultAt(hash);
  return f?.code === "link" ? f.part : null;
}

// faultName is what kind of fault it is, in a few words.
export function faultName(t: Translate, code: string): string {
  const k = `issue.${code}`;
  const v = t(k);
  // A kind the pages do not know yet, from a newer server: its code, readable at least.
  return v === k ? code.replaceAll("_", " ") : v;
}

// systemKinds are the faults of another system, whose detail is the class of what failed.
const systemKinds = new Set(["cluster.unreachable", "netbox.failed", "secret_store.error", "alert.failed", "gateway.offline"]);

const driveWords = new Set(["smart", "pending", "wear", "failed", "offline", "predicted"]);

// faultDetail is the rest of it: which part, and how bad. Pieces that are names or numbers of the
// machine itself come back apart from the words, as they are set in another face.
export function faultDetail(t: Translate, locale: Locale, i: Fault): { subject: string; text: string } {
  const value = i.value == null ? "" : withUnit(locale, i.value, i.unit || undefined);
  const limit = i.limit == null ? "" : withUnit(locale, i.limit, i.unit || undefined);
  const say = (key: string, vars?: Record<string, string | number>) => t(`issue.${key}`, vars);
  let text = "";
  switch (i.code) {
    case "ssh":
    case "bmc":
    case "snmp": {
      const k = `collect.error.${i.detail}`;
      const v = t(k);
      text = v === k ? i.detail : v;
      break;
    }
    case "drive":
      // What the disk or its controller says of it, or its model from a BMC that says no more.
      text = driveWords.has(i.detail) ? say(`drive.${i.detail}`, { n: i.value ?? 0, value }) : i.detail;
      break;
    case "array":
      text = i.detail === "rebuilding" ? say("array.rebuilding", { value }) : say(`array.${i.detail}`);
      break;
    case "gpu_lost":
      // With the slots of those that are gone, when they are known.
      text = [say("gpu_lost.n", { n: i.value ?? 0 }), i.detail && `PCI ${i.detail}`].filter(Boolean).join(", ");
      break;
    case "gpu_ecc":
      text = say("gpu_ecc.n", { n: i.value ?? 0 });
      break;
    case "bmc.log":
    case "kernel.hardware": {
      // How often, and what the BMC wrote the last time. The words of a kernel are not for everybody.
      const n = say("log.n", { n: i.value ?? 0 });
      const kind = t(`event.kind.${i.subject}`);
      return { subject: kind === `event.kind.${i.subject}` ? i.subject : kind, text: i.detail ? `${i.detail} (${n})` : n };
    }
    case "bmc.other_machine":
      text = say("bmc.other_machine.own", { own: i.detail });
      break;
    case "tool.stuck": {
      const v = say(`tool.stuck.${i.subject}`);
      text = v === `issue.tool.stuck.${i.subject}` ? "" : v;
      break;
    }
    case "pci_link":
    case "gpu_link":
      text = say(`${i.code}.width`, { now: `x${i.value ?? "?"}`, full: i.detail });
      break;
    case "raid_controller":
      text = say(`raid_controller.${i.detail}`);
      break;
    case "certificate":
      text = say(`certificate.${i.detail}`, { n: i.value ?? 0 });
      break;
    case "clock":
      text = i.value == null ? say("clock.unsynced") : say("clock.off", { value });
      break;
    case "ib_port":
    case "service":
      text = i.detail;
      break;
    case "check.overdue":
      // A rack never checked has no days to count; else the days since its last check.
      text = i.detail === "never" ? say("check.overdue.never") : say("check.overdue.days", { n: i.value ?? 0 });
      break;
    case "space.reservation_over":
      // The value is the days since its last day, which is the detail.
      text = say("space.reservation_over.n", { n: i.value ?? 0, day: i.detail });
      break;
    case "life.warranty_ending":
      // The value is the days left, and the detail the warranty's last day.
      text = i.value === 0 ? say("life.warranty_ending.today") : say("life.warranty_ending.soon", { n: i.value ?? 0, day: i.detail });
      break;
    case "filesystem.filling":
      // The value is the days left.
      text = i.value === 0 ? say("filesystem.filling.today") : say("filesystem.filling.n", { n: i.value ?? 0 });
      break;
    case "life.rma_return": {
      // The value is the days left, negative once the day has passed, and the detail that day.
      const left = i.value ?? 0;
      text = left === 0 ? say("life.rma_return.today") : say(left < 0 ? "life.rma_return.late" : "life.rma_return.soon", { n: Math.abs(left), day: i.detail });
      break;
    }
    case "life.end_of_support":
      text = say("life.end_of_support.ended", { day: i.detail });
      break;
    case "life.firmware": {
      // The detail is the versions that there are, and after ", wanted " the one that is, with "or later" where a newer
      // one is as good.
      const at = i.detail.lastIndexOf(", wanted ");
      if (at < 0) {
        text = i.detail;
        break;
      }
      const have = i.detail.slice(0, at);
      const want = i.detail.slice(at + ", wanted ".length);
      const later = want.endsWith(" or later");
      text = say(later ? "life.firmware.least" : "life.firmware.exact", { have, want: later ? want.slice(0, -" or later".length) : want });
      break;
    }
    case "power.single_source": {
      // The detail is the level of the part, and after it the power supplies that give nothing.
      const at = i.detail.indexOf(" ");
      text = at > 0 ? say("power.single_source.out", { n: i.value ?? 0, part: i.detail.slice(at + 1) }) : say("power.single_source.n", { n: i.value ?? 0 });
      // The part can be in a place that somebody does not see, and has no name for them.
      return { subject: i.subject || say("power.elsewhere"), text };
    }
    case "power.failover_over":
      // The part whose failure would put it over, with how far over.
      text = say(value ? "power.failover_over.if" : "power.failover_over.over", { value, part: i.detail || say("power.elsewhere") });
      break;
    case "power.over":
      // By how much is not said to who does not see all that it feeds.
      text = !value ? say("power.over.shared") : limit ? say("limit", { value, limit }) : value;
      break;
    case "power.on_battery":
      // How long its battery lasts, when it says.
      text = value && say("power.on_battery.left", { value });
      break;
    case "power.battery_low":
      // Whether it is empty, and how full it is when it says.
      text = [i.detail === "depleted" && say("power.battery_low.depleted"), value && say("power.battery_low.charge", { value })].filter(Boolean).join(", ");
      break;
    case "snmp.bank_over":
      // Of what it may carry, and the amps.
      text = [value && limit ? say("limit", { value, limit }) : value, i.detail].filter(Boolean).join(", ");
      break;
    case "spare.low":
      text = say("spare.low.n", { n: i.value ?? 0, limit });
      break;
    case "secret.old":
      text = say("secret.old.n", { n: i.value ?? 0 });
      break;
    case "server.disk":
      text = [limit ? say("limit", { value, limit }) : value, i.detail === "backup" && say("server.disk.backup")].filter(Boolean).join(", ");
      break;
    default:
      if (systemKinds.has(i.code)) {
        // By words of its own where it has some, then by those of any system.
        const v = [`issue.${i.code}.${i.detail}`, `issue.system.${i.detail}`].map((k) => (t(k) === k ? "" : t(k))).find(Boolean);
        text = v ?? i.detail;
        // A reading says its limit with it: 32.1 °C alone does not tell what was wrong with it.
      } else text = value && limit ? say("limit", { value, limit }) : value || i.detail;
  }
  return { subject: i.subject, text };
}

// faultLine is a fault in one line of text, for a title or a list read out.
export function faultLine(t: Translate, locale: Locale, i: Fault): string {
  const d = faultDetail(t, locale, i);
  return [faultName(t, i.code), [d.subject, d.text].filter(Boolean).join(" ")].filter(Boolean).join(": ");
}
