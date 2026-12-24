// A definition of an SNMP device as its form holds it, and as a file has it: numbers and the words of states are
// typed as text, and what makes no sense for a value is left out of what is sent.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { numberText } from "./facts";

export type Entry = S["SNMPEntry"];
export type Input = S["SNMPDefinitionInput"];
export type SnmpFact = { fact: string; unit?: string; states?: string[]; column: boolean };

// The most entries of a definition, and the values a regular reading asks for by one.
export const MOST = 60;
export const MOST_SHORT = 200;

export type EntryForm = { key: number; fact: string; oid: string; name: string; name_oid: string; scale: string; unit: string; many: string; states: Record<string, string> };
export type Form = { name: string; description: string; object_id: string; devices: { id: number; name: string }[]; entries: EntryForm[] };

let last = 0;
// entryForm is an entry as its row holds it, each with a key of its own that no other row had.
export function entryForm(e?: Partial<Entry>): EntryForm {
  const states: Record<string, string> = {};
  for (const [value, word] of Object.entries(e?.states ?? {})) states[word] = states[word] ? `${states[word]}, ${value}` : value;
  return { key: ++last, fact: e?.fact ?? "", oid: (e?.oid ?? "").replace(/^\./, ""), name: e?.name ?? "", name_oid: e?.name_oid ?? "", scale: e?.scale ? String(e.scale) : "", unit: e?.unit ?? "", many: e?.many ?? "", states };
}

// entryOf is what is sent of a row, by what its fact is.
export function entryOf(f: EntryForm, fact: SnmpFact | undefined): Entry {
  const out: Entry = { fact: f.fact as Entry["fact"], oid: f.oid.trim() };
  if (isRoom(f.fact)) {
    if (f.name.trim()) out.name = f.name.trim();
    if (f.name_oid.trim()) out.name_oid = f.name_oid.trim();
  }
  if (fact?.states?.length) {
    const states: Record<string, string> = {};
    for (const [word, values] of Object.entries(f.states)) for (const v of values.split(/[\s,]+/).filter(Boolean)) states[v] = word;
    out.states = states;
    return out;
  }
  if (!fact?.unit) return out;
  // A decimal comma is one too.
  const scale = Number(f.scale.trim().replace(",", "."));
  if (scale > 0 && scale !== 1) out.scale = scale;
  if (f.unit) out.unit = f.unit as Entry["unit"];
  if (takesOne(f.fact, fact) && f.many) out.many = f.many as Entry["many"];
  return out;
}

export const isRoom = (fact: string) => fact.startsWith("room.");
// takesOne is whether a fact is one number of the whole device, so that a column gives it by its sum or its highest.
export const takesOne = (fact: string, f: SnmpFact | undefined) => !!f?.unit && !f.column && !isRoom(fact);

export const isOID = (v: string) => /^\.?\d+(\.\d+)+$/.test(v.trim());

// placeOf is what a value found by looking around stands for: itself, when it is one of its own, or the column of
// the table that it is a row of.
export const placeOf = (oid: string) => (oid.endsWith(".0") ? oid : oid.replace(/\.\d+$/, ""));

// unitsFor are the units that a device may have a number in, by the unit that it is kept in, that one first.
export const unitsFor: Record<string, string[]> = { "°C": ["celsius", "fahrenheit", "kelvin"], W: ["watts", "kilowatts"], A: ["amps", "milliamps"], V: ["volts", "millivolts"], "%": ["percent"], s: ["seconds", "minutes", "ticks"] };

// fileOf is a definition as a file: what another installation has as well, which the devices are not.
export const fileOf = (d: Input) => ({ name: d.name, ...(d.description && { description: d.description }), ...(d.object_id && { object_id: d.object_id }), entries: d.entries });

// readFile is a definition out of a file, or null when it is something else.
export function readFile(text: string): Pick<Input, "name" | "description" | "object_id" | "entries"> | null {
  try {
    const v = JSON.parse(text) as Record<string, unknown>;
    if (typeof v?.name !== "string" || !Array.isArray(v.entries)) return null;
    const entries = v.entries.filter((e): e is Entry => typeof e === "object" && e !== null && typeof (e as Entry).fact === "string" && typeof (e as Entry).oid === "string");
    if (entries.length !== v.entries.length) return null;
    return { name: v.name, description: typeof v.description === "string" ? v.description : "", object_id: typeof v.object_id === "string" ? v.object_id : "", entries };
  } catch {
    return null;
  }
}

// readText is a value that came back when a definition was tried. What is measured is written as the numbers of all pages
// are; the server sends it as it is, with its unit. A version or a serial number is no number.
export const readText = (locale: Locale, fact: SnmpFact | undefined, v: string): string => (fact?.unit ? v.replace(/^-?\d+(\.\d+)?/, (n) => numberText(locale, Number(n))) : v);
