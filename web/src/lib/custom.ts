// The custom fields of an installation: what is kept of its devices and racks beside what there is a field for. Here is
// how a value reads, and how a list says by its address which of them are columns and what it is narrowed to.
import type { S } from "../api/client";
import type { Locale } from "../i18n";

export type CustomField = S["CustomField"];
export type Values = Record<string, string | number | boolean | null>;
export type Target = "device" | "rack";
type T = (key: string, values?: Record<string, string | number>) => string;

export const fieldKinds = ["text", "number", "date", "choice", "boolean", "link"] as const;
export type FieldKind = (typeof fieldKinds)[number];

// ofTarget are the fields that devices, or racks, have.
export const ofTarget = (all: CustomField[] | undefined, target: Target): CustomField[] => (all ?? []).filter((f) => f.targets.includes(target));

// sayValue is a value as it is read: a number in the way of the language with its unit, yes and no in words.
export function sayValue(t: T, locale: Locale, f: Pick<CustomField, "kind" | "unit">, v: unknown): string {
  if (v === null || v === undefined || v === "") return "";
  if (typeof v === "boolean") return t(v ? "yes" : "no");
  // Four digits that count nothing are more often a year or a number of something than an amount: 2030, not 2,030.
  if (typeof v === "number") return `${v.toLocaleString(locale, { maximumFractionDigits: 10, useGrouping: !!f.unit || Math.abs(v) >= 10000 })}${f.unit ? ` ${f.unit}` : ""}`;
  return String(v);
}

// shortLink is an address without what every address has.
export const shortLink = (s: string): string => s.replace(/^https?:\/\/(www\.)?/i, "").replace(/\/$/, "");

// keyOf makes the key of a field out of its name, as the server does (model.FieldKey). A name with no Latin letters
// gives none, and is typed.
export function keyOf(name: string): string {
  const s = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+/, "");
  return (/^[0-9]/.test(s) ? `f_${s}` : s).slice(0, 40).replace(/_+$/, "");
}
export const isKey = (s: string): boolean => /^[a-z][a-z0-9_]{0,39}$/.test(s);

// What a list can be narrowed to by a field, by its kind. empty and filled are of every kind.
export const ways = ["is", "not", "has", "least", "most", "empty", "filled"] as const;
export type Way = (typeof ways)[number];
export type Filter = { key: string; way: Way; value: string };
const signs: Record<Way, string> = { is: "=", not: "!=", has: "~", least: ">=", most: "<=", empty: "=", filled: "!=" };

export function waysOf(kind: string): Way[] {
  if (kind === "text" || kind === "link") return ["has", "is", "not", "empty", "filled"];
  if (kind === "number" || kind === "date") return ["least", "most", "is", "empty", "filled"];
  return ["is", "not", "empty", "filled"];
}

// filterText is a filter as the API and the address have it: cost_center=4711.
export const filterText = (f: Filter): string => `${f.key}${signs[f.way]}${f.way === "empty" || f.way === "filled" ? "" : f.value.trim()}`;

// readFilter reads one back; null for what is none.
export function readFilter(s: string): Filter | null {
  const m = s.match(/^([a-z][a-z0-9_]*)(!=|>=|<=|=|~)(.*)$/s);
  if (!m) return null;
  const [, key, sign, value] = m as unknown as [string, string, string, string];
  const v = value.trim();
  if (sign === "=" || sign === "!=") return { key, way: v ? (sign === "=" ? "is" : "not") : sign === "=" ? "empty" : "filled", value: v };
  return v ? { key, way: sign === "~" ? "has" : sign === ">=" ? "least" : "most", value: v } : null;
}

// filtersIn are the filters of an address that the fields there are can have: the server refuses one of a field that was
// deleted since, and an old link or a saved view then opened as an error.
export function filtersIn(params: URLSearchParams, fields: CustomField[]): Filter[] {
  return params
    .getAll("field")
    .map(readFilter)
    .filter((f): f is Filter => {
      const of = f && fields.find((x) => x.key === f.key);
      if (!of || !waysOf(of.kind).includes(f.way)) return false;
      return f.way === "empty" || f.way === "filled" || validFor(of, f.value);
    });
}

// validFor is whether a typed value can be one of a field, so that half a number is not asked for.
export function validFor(f: Pick<CustomField, "kind" | "choices">, value: string): boolean {
  const v = value.trim();
  if (!v) return false;
  if (f.kind === "number") return Number.isFinite(Number(v));
  if (f.kind === "date") return isDay(v);
  if (f.kind === "choice") return (f.choices ?? []).some((c) => c.toLowerCase() === v.toLowerCase());
  if (f.kind === "boolean") return v === "true" || v === "false";
  return true;
}

// isDay is whether a text is a day that there is, as 2027-03-31.
export function isDay(s: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) return false;
  const d = new Date(`${s}T00:00:00Z`);
  return !Number.isNaN(d.getTime()) && d.toISOString().slice(0, 10) === s;
}

// isLink is whether a text is an address that a page opens.
export function isLink(s: string): boolean {
  if (!/^https?:\/\//i.test(s) || /\s/.test(s)) return false;
  try {
    return !!new URL(s).host;
  } catch {
    return false;
  }
}

// sayFilter is a filter in words: "Cost center: CC-1200".
export function sayFilter(t: T, locale: Locale, f: CustomField, x: Filter): string {
  if (x.way === "empty" || x.way === "filled") return t(`custom.said.${x.way}`, { name: f.name });
  const v = f.kind === "boolean" ? sayValue(t, locale, f, x.value === "true") : f.kind === "number" ? sayValue(t, locale, f, Number(x.value)) : x.value;
  return t(`custom.said.${x.way}`, { name: f.name, value: v });
}

// columnsIn are the fields that an address shows as columns, in the order they were chosen.
export function columnsIn(params: URLSearchParams, fields: CustomField[]): CustomField[] {
  return (params.get("cols") ?? "")
    .split(",")
    .map((k) => fields.find((f) => f.key === k))
    .filter((f): f is CustomField => !!f);
}

// bad says what is wrong with a value that was typed, as a key of the words, or nothing.
export function bad(f: Pick<CustomField, "kind">, v: unknown): string | undefined {
  if (v === null || v === undefined || v === "") return undefined;
  if (f.kind === "number" && (typeof v !== "number" || !Number.isFinite(v))) return "custom.error.number";
  if (f.kind === "date" && !isDay(String(v))) return "life.error.day";
  if (f.kind === "link" && !isLink(String(v).trim())) return "custom.error.link";
  return undefined;
}

// filledIn are the values that say something: one that is empty and one that is not there are alike.
export function filledIn(v: Values | undefined): Values {
  const out: Values = {};
  for (const [k, x] of Object.entries(v ?? {})) if (x !== null && x !== undefined && x !== "") out[k] = x;
  return out;
}

// matches is whether a rack that the page has whole fits a filter, as the server would say (store.FieldFilter).
export function matches(f: CustomField, x: Filter, v: unknown): boolean {
  const has = v !== null && v !== undefined && v !== "";
  if (x.way === "empty") return !has;
  if (x.way === "filled") return has;
  if (!has) return x.way === "not";
  const text = String(v).toLowerCase();
  const want = x.value.trim().toLowerCase();
  const n = f.kind === "number";
  switch (x.way) {
    case "has":
      return text.includes(want);
    case "least":
      return n ? Number(v) >= Number(want) : text >= want;
    case "most":
      return n ? Number(v) <= Number(want) : text <= want;
  }
  const same = n ? Number(v) === Number(want) : text === want;
  return x.way === "not" ? !same : same;
}

// order puts two values of a field in the order that a list has them in: a choice in that of its list. What has none
// comes last either way, which is up to who sorts.
export function order(f: CustomField, a: unknown, b: unknown): number {
  if (f.kind === "choice") return (f.choices ?? []).indexOf(String(a)) - (f.choices ?? []).indexOf(String(b));
  if (typeof a === "number" && typeof b === "number") return a - b;
  if (typeof a === "boolean" && typeof b === "boolean") return Number(a) - Number(b);
  const x = String(a).toLowerCase(), y = String(b).toLowerCase();
  return x < y ? -1 : x > y ? 1 : 0;
}
