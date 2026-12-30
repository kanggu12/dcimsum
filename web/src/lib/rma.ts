// RMA: parts and devices that go back to their maker. What the steps of each kind are called, the way to the form of a new
// one from anywhere, and the statement for the vendor as text.
import type { S } from "../api/client";
import { translate, type Locale, type Vars } from "../i18n";
import { faultLine, type Fault } from "./health";

export type Rma = S["RMA"];
export type Item = S["RMAItem"];
export type Part = S["Part"];
export type Kind = NonNullable<S["RMAInput"]["kind"]>;
export type StepName = S["RMAStep"]["step"];
type Say = (key: string, vars?: Vars) => string;

export const kinds: Kind[] = ["advance", "repair", "onsite", "credit"];
export const parts = ["device", "disk", "power_supply", "memory", "gpu", "nic", "cpu", "raid", "fan", "board", "module", "other"] as const;
export const outcomes = ["replaced", "repaired", "credited", "refused", "withdrawn"] as const;

// The steps of each kind, in their order, as the server has them (RMASteps).
export const stepsOf: Record<Kind, StepName[]> = {
  advance: ["requested", "approved", "received", "sent", "closed"],
  repair: ["requested", "approved", "sent", "received", "closed"],
  onsite: ["requested", "approved", "received", "closed"],
  credit: ["requested", "approved", "sent", "closed"],
};

// endOf is how a return of a kind ends when nobody says, as the server has it (RMAInput.Ends).
export const endOf = (kind: Kind): (typeof outcomes)[number] => (({ advance: "replaced", repair: "repaired", onsite: "replaced", credit: "credited" }) as const)[kind];

// What a step is in one kind can be another thing in the next: what comes is a new part, the old one repaired, or somebody
// with one.
const own: Partial<Record<Kind, StepName[]>> = { repair: ["received", "sent"], onsite: ["approved", "received"], credit: ["sent"] };
export const stepName = (t: Say, kind: Kind, step: StepName): string => t(own[kind]?.includes(step) ? `rma.step.${step}.${kind}` : `rma.step.${step}`);
// stageName is the state after that step.
export const stageName = (t: Say, kind: Kind, stage: Rma["stage"]): string => (stage === "draft" ? t("rma.stage.draft") : t(own[kind]?.includes(stage) ? `rma.stage.${stage}.${kind}` : `rma.stage.${stage}`));

export const dayOf = (r: S["RMAInput"], step: StepName): string => r[`${step}_on`] ?? "";

// partName is what an item is, with where in the device it is.
export const partName = (t: Say, it: { part?: Item["part"]; slot?: string }): string => [t(`rma.part.${it.part ?? "other"}`), it.slot].filter(Boolean).join(" ");
// nextName is that step as something to do.
export const nextName = (t: Say, kind: Kind, step: StepName): string => t(own[kind]?.includes(step) ? `rma.next.${step}.${kind}` : `rma.next.${step}`);
export const modelOf = (x: { manufacturer?: string; model?: string }): string => (x.model?.toLowerCase().startsWith((x.manufacturer ?? "").toLowerCase()) ? x.model : [x.manufacturer, x.model].filter(Boolean).join(" "));

// newRma is the address of the form of a new one, begun from a device, one of its parts or an issue.
export function newRma(from: { device: number; serial?: string; issue?: number }): string {
  const q = new URLSearchParams({ add: "1", device: String(from.device) });
  if (from.serial) q.set("serial", from.serial);
  if (from.issue) q.set("issue", String(from.issue));
  return `/rma?${q}`;
}

// What an issue is of, among the parts of a device.
const partsOf: Record<string, Part["kind"]> = {
  drive: "disk", array: "disk", raid_controller: "raid", psu: "power_supply", "power.single_source": "power_supply", dimm: "memory", gpu_lost: "gpu", gpu_fault: "gpu", gpu_ecc: "gpu", gpu_link: "gpu", gpu_temp: "gpu",
  link: "nic", ib_port: "nic", pci_link: "nic", "leak.detected": "device",
};
// repairable tells whether an issue is of something that a maker replaces: not a full disk or a service that stopped.
export const repairable = (code: string): boolean => code in partsOf || ["bmc.log", "kernel.hardware", "sensor", "bmc_health", "cooling.alarm", "snmp.battery_replace", "snmp.self_test"].includes(code);
// goesBy is whether a part is what an issue names: by its serial number, by its slot, or by one of the words of that, as
// nvme1n1 is of "nvme1n1 (Bay 1)".
const plain = (v = "") => v.toLowerCase().replace(/[^a-z0-9]/g, "");
const goesBy = (p: { slot?: string; serial?: string }, said: string): boolean =>
  !!plain(said) && [p.slot, p.serial].some((v) => !!v && (plain(v) === plain(said) || v.toLowerCase().split(/[^a-z0-9]+/).includes(said.trim().toLowerCase())));
// telling is whether a name says enough by itself. An issue out of a log is of no kind of part, and a number alone could be
// that of any.
const telling = (said: string) => /[a-z]/i.test(said) && /\d/.test(said);

// guess is the part that an issue is of: the one it names, or of its kind the one that is not well.
export function guess(list: Part[], code: string, subject: string): Part | undefined {
  const kind = partsOf[code];
  const of = list.filter((p) => (kind ? p.kind === kind : p.kind !== "device" && telling(subject)));
  return of.find((p) => goesBy(p, subject)) ?? (kind ? of.find((p) => p.bad) : undefined);
}

// forIssue is the return that is on its way for what an issue is of: begun from it, or of the part that it names.
export function forIssue(open: Rma[], device: number, issue: { id: number; code: string; subject: string }): Rma | undefined {
  const kind = partsOf[issue.code];
  const said = plain(issue.subject);
  const same = (i: Item) => (i.part === kind || telling(issue.subject)) && goesBy(i, issue.subject);
  return open.find((r) => r.items.some((i) => i.issue_id === issue.id)) ?? open.find((r) => r.items.some((i) => i.device_id === device && (same(i) || (kind === i.part && (!said || issue.code === "array")))));
}

// issueOf is what an issue says, to keep with what is written down from it.
export const issueOf = (i: Fault): NonNullable<Item["issue"]> => ({ code: i.code, subject: i.subject, level: i.level as "warning" | "critical", ...(i.value != null && { value: i.value }), ...(i.limit != null && { limit: i.limit }), unit: i.unit, detail: i.detail });

// faultOf is what is wrong with something, in a language: the words that the form began with are those of the issue, and are
// said in either; what somebody wrote is as they wrote it.
export function faultOf(it: Item, locale: Locale): string {
  const { fault = "", issue } = it;
  if (!issue || !fault) return fault;
  const say = (l: Locale) => faultLine((key, vars) => translate(l, key, vars), l, { subject: "", unit: "", detail: "", level: "warning", ...issue, value: issue.value ?? null } as Fault);
  return (["en", "ko"] as const).some((l) => say(l) === fault) ? say(locale) : fault;
}

export const itemOf = (device: { id: number; name?: string } | null, p?: Part): Item => ({
  device_id: device?.id ?? null,
  room_id: null,
  device_name: device?.name ?? "",
  part: p?.kind ?? (device ? "device" : "other"),
  slot: p?.slot ?? "",
  manufacturer: p?.manufacturer ?? "",
  model: p?.model ?? "",
  part_number: p?.part_number ?? "",
  serial: p?.serial ?? "",
  firmware: p?.firmware ?? "",
  fault: "",
  // One word is a state, and shows nothing that the fault does not say.
  evidence: p?.says?.includes(" ") ? p.says : "",
  issue_id: null,
  spare_id: null,
  new_serial: "",
});

// deviceLine is a device's name and model in one line.
export const deviceLine = (it: Item): string => [it.device_name, it.device_model].filter(Boolean).join(", ");

// The addresses that a kind has something to send to: nothing comes for a credit, and who comes takes the old part along.
export const shipTo = (r: S["RMAInput"]): string => (r.kind === "credit" ? "" : (r.ship_to ?? ""));
export const returnTo = (r: S["RMAInput"]): string => (r.kind === "onsite" ? "" : (r.return_to ?? ""));

// statementText is the statement for the vendor as lines, for a mail or a form of theirs. It says what the paper says
// (rma/Statement.tsx), of the day it was asked for or, before that, of today.
export function statementText(t: Say, r: S["RMAInput"], today: string, locale: Locale): string {
  const out: string[] = [];
  const say = (key: string, text?: string | null) => {
    if (text) out.push(`${t(key)}: ${text.includes("\n") ? `\n${text}` : text}`);
  };
  say("rma.doc.vendor", r.vendor);
  say("rma.field.number", r.rma_number);
  say("rma.field.case", r.case_number);
  say("rma.field.kind", t(`rma.kind.${r.kind ?? "advance"}`));
  say("rma.doc.on", r.requested_on || today);
  say("rma.field.contract", r.contract);
  say("rma.field.contact", r.contact);
  say("rma.field.vendor_contact", r.vendor_contact);
  say("rma.field.ship_to", shipTo(r));
  say("rma.field.return_to", returnTo(r));
  r.items.forEach((it, i) => {
    out.push("", `[${i + 1}]`);
    say("rma.doc.device", deviceLine(it));
    say("rma.doc.device_serial", it.device_serial);
    say("device.asset_tag", it.asset_tag);
    say("disposal.field.place", it.place);
    say("devices.col.warranty", it.warranty_ends);
    if (it.part !== "device") {
      say("rma.doc.part", partName(t, it));
      say("device.model", modelOf(it));
      say("spares.col.number", it.part_number);
      say("device.serial", it.serial);
    }
    say("rma.field.firmware", it.firmware);
    say("rma.field.fault", faultOf(it, locale));
    say("rma.field.evidence", it.evidence);
  });
  if (r.note) out.push("", r.note);
  return out.join("\n");
}
