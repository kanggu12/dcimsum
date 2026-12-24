// Work orders in words: a step as a line, where a device stands and goes, and what changed in the
// records since a step was planned. The pages and the step-through say them the same way.
import type { S } from "../api/client";
import type { Mount } from "./rackfit";

type T = (key: string, vars?: Record<string, string | number>) => string;
export type Step = S["WorkStep"];
export type Order = S["WorkOrder"];

// The kinds of step, in the order the form offers them.
export const stepKinds = ["move", "install", "remove", "connect", "disconnect", "note"] as const;
export const orderKinds = ["move", "install", "remove", "other"] as const;
export const orderStates = ["draft", "planned", "under_way", "done", "called_off"] as const;

// over is whether a work order is past changing: done or called off.
export const over = (w: Pick<Order, "state">) => w.state === "done" || w.state === "called_off";

// placeOf is a place as people say it at the rack, "A03 U12", or the rack alone.
export function placeOf(p: S["StepPlace"] | null | undefined): string {
  if (!p) return "";
  return p.position_u != null ? `${p.rack_name} U${p.position_u}` : p.rack_name;
}

// subjectOf is what a step is about: the device or the cable, or the words of a note.
export function subjectOf(s: Step): string {
  return s.kind === "note" ? (s.text ?? "") : s.subject || "";
}

// extraOf is what goes with a take-out after the device's name: its cables, or its record.
export function extraOf(t: T, s: Step): string {
  if (s.kind !== "remove") return "";
  if (s.delete_record) return t("work.step.delete_record");
  return s.cables > 0 ? t("work.step.cables", { n: s.cables }) : "";
}

// changeText is one change since a step was planned, in the page's own words; the server's
// sentence is English only.
export function changeText(t: T, c: S["StepChange"], s: Step, noRack: string): string {
  const names = (c.names ?? []).join(", ");
  const name = s.subject || c.names?.[0] || "";
  switch (c.code) {
    case "device_moved":
      return t("work.change.device_moved", { name, was: c.was || noRack, now: c.now || noRack });
    // Named by what is gone: of a cable's two ends the step's own words are both.
    case "device_gone":
    case "step_gone":
      return t(`work.change.${c.code}`, { name: c.was || name });
    case "units_taken":
    case "units_reserved":
    case "port_taken":
      return t(`work.change.${c.code}`, { names });
    case "cable_changed":
      return t("work.change.cable_changed", { now: c.now || names });
    case "name_taken":
      return t("work.change.name_taken", { name: s.device?.name ?? name });
    default:
      return t(`work.change.${c.code}`);
  }
}

// Planned is what the steps still to be done do to one rack: what comes in and where, and what
// goes out of it (or to another place in it). ids of what comes are below 0 for a device still to
// be put in, so that no device of the rack has the same.
export type Planned = { comes: (Mount & { name: string; step: number })[]; goes: Set<number> };

// plannedAt gathers that for a rack from the steps of a work order.
export function plannedAt(steps: Step[], rack: number): Planned {
  const out: Planned = { comes: [], goes: new Set() };
  for (const s of steps) {
    if (s.done_at) continue;
    const from = s.from?.rack_id === rack;
    if ((s.kind === "move" || s.kind === "remove") && from && s.device_id) out.goes.add(s.device_id);
    if ((s.kind === "move" || s.kind === "install") && s.to?.rack_id === rack) {
      const to = s.to;
      out.comes.push({
        // A device that moves within the rack is drawn where it goes as well as where it stands.
        id: -s.id,
        name: s.kind === "install" ? (s.device?.name ?? s.subject) : s.subject,
        step: s.seq,
        position_u: to.position_u,
        height_u: to.height_u,
        face: (to.face || "front") as Mount["face"],
        full_depth: to.full_depth,
        bays: to.bays,
        bay: to.bay,
      });
    }
  }
  return out;
}

// racksOf are the racks the steps still to be done change, by id, in the order the steps name them.
export function racksOf(steps: Step[]): { id: number; name: string }[] {
  const seen = new Map<number, string>();
  for (const s of steps) {
    if (s.done_at) continue;
    if ((s.kind === "move" || s.kind === "remove") && s.from) seen.set(s.from.rack_id, s.from.rack_name);
    if ((s.kind === "move" || s.kind === "install") && s.to) seen.set(s.to.rack_id, s.to.rack_name);
  }
  return [...seen].map(([id, name]) => ({ id, name }));
}

// labelsPath is the page of labels with what the done steps put in and connected chosen: the
// devices and cables that have none yet. "" when they made nothing.
export function labelsPath(steps: Step[]): string {
  const made = (kind: string, id: (s: Step) => number | null | undefined) => steps.filter((s) => s.kind === kind && s.done_at).map(id).filter((x): x is number => !!x);
  const devices = made("install", (s) => s.device_id);
  const cables = made("connect", (s) => s.cable_id);
  if (!devices.length && !cables.length) return "";
  return `/labels?tab=${devices.length ? "device" : "cable"}${devices.length ? `&device=${devices.join(",")}` : ""}${cables.length ? `&cable=${cables.join(",")}` : ""}`;
}

// whenOf is when a work order is done, in a line; "" for no time.
export function whenOf(w: Pick<Order, "from" | "to">, span: (from: string, to: string) => { from: string; to: string }, one: (at: string) => string): string {
  if (!w.from) return "";
  if (!w.to) return one(w.from);
  const s = span(w.from, w.to);
  return `${s.from} - ${s.to}`;
}
