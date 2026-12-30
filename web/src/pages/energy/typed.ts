// The months of a bill as they are typed: what is in the fields, what of it is a number, and what a copied piece of a
// spreadsheet puts into them.
import type { S } from "../../api/client";
import { numberWriter } from "../../lib/writers";

export type Line = { kwh: string; cost: string; note: string };
export type Lines = Record<string, Line>;
export const COLUMNS = ["kwh", "cost", "note"] as const;

// Written with their thousands parted, as numberOf reads them.
const parted = (digits = 0) => numberWriter("en-US", { minimumFractionDigits: digits, maximumFractionDigits: 6 });

// digitsOf is how many digits after the point a sum of a currency is written with: without them a round sum did not line up
// with the others of its year.
export function digitsOf(currency: string): number {
  try {
    return currency ? (numberWriter("en-US", { style: "currency", currency }).resolvedOptions().maximumFractionDigits ?? 0) : 0;
  } catch {
    // Three letters that no browser takes for a currency.
    return 0;
  }
}

// lineOf is a stored bill as it stands in the fields, and an empty one for a month without.
export const lineOf = (b: S["EnergyBill"] | undefined, digits = 0): Line => (b ? { kwh: parted().format(b.kwh), cost: b.cost == null ? "" : parted(digits).format(b.cost), note: b.note } : { kwh: "", cost: "", note: "" });

// tidy is a line once its field is left: its numbers written like those that are stored, and what is no number as it was typed.
export const tidy = (l: Line, digits = 0): Line => {
  const text = (typed: string, n: number) => {
    const v = numberOf(typed);
    return v === null || Number.isNaN(v) ? typed : parted(n).format(v);
  };
  return { ...l, kwh: text(l.kwh, 0), cost: text(l.cost, digits) };
};

// numberOf reads a number the way a bill or a spreadsheet writes it: with its thousands parted, its unit behind it or its
// currency before it. Nothing is null, and what is no number NaN. A comma parts thousands where three digits follow the last
// of them; anywhere else it is the point of another country, and a bill ten times too high would look like any other.
export function numberOf(text: string): number | null {
  const bare = text.replace(/[\s\u00a0']/g, "").replace(/^\p{Sc}|\p{Sc}$|kwh$/giu, "");
  if (bare === "") return text.trim() === "" ? null : NaN;
  if (bare.includes(",") && !/^\d{1,3}(,\d{2,3})*,\d{3}(\.\d*)?$/.test(bare)) return NaN;
  const plain = bare.replaceAll(",", "");
  return /^\d*\.?\d+$|^\d+\.$/.test(plain) ? Number(plain) : NaN;
}

// wrong is what of a line cannot be saved: letters where a number belongs, and a cost without the energy it is of.
export function wrong(l: Line): { kwh: boolean; cost: boolean } {
  const [kwh, cost] = [numberOf(l.kwh), numberOf(l.cost)];
  return { kwh: Number.isNaN(kwh) || (!kwh && !!cost), cost: Number.isNaN(cost) };
}

// pasted are the lines with what was copied put in, from the field it was pasted into on: down the months and across the
// columns, as far as there are any. It is null for a single value, which the field takes by itself.
export function pasted(text: string, months: string[], lines: (month: string) => Line, month: string, column: (typeof COLUMNS)[number]): Lines | null {
  const rows = text.replace(/\r\n?/g, "\n").replace(/\n+$/, "").split("\n");
  if (rows.length === 1 && !rows[0]!.includes("\t")) return null;
  const out: Lines = {};
  const from = months.indexOf(month);
  rows.forEach((row, i) => {
    const m = months[from + i];
    if (!m) return;
    const line = { ...lines(m) };
    row.split("\t").forEach((cell, j) => {
      const c = COLUMNS[COLUMNS.indexOf(column) + j];
      if (c) line[c] = cell.trim();
    });
    out[m] = line;
  });
  return out;
}

export const same = (a: Line, b: Line) => numberOf(a.kwh) === numberOf(b.kwh) && numberOf(a.cost) === numberOf(b.cost) && a.note.trim() === b.note.trim();
