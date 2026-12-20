// What devices weigh, and whether a rack holds that. The weight of a device is written down by a
// person or comes with its model, so a sum always says how many devices it leaves out.
import type { S } from "../api/client";
import type { Locale } from "../i18n";
import { numberText } from "./facts";

// kilos is a sum of weights rounded to the gram, as the server does: ten times 0.1 is 1 and not a
// hair less, and a rack at its limit is not over it.
export const kilos = (kg: number): number => Math.round(kg * 1000) / 1000;

// Weighed is what some devices weigh together, null when none of them has a weight, and how many
// have none.
export type Weighed = { kg: number | null; unweighed: number };

export function weigh(devices: readonly Pick<S["Device"], "weight_kg">[]): Weighed {
  const known = devices.flatMap((d) => (d.weight_kg == null ? [] : [d.weight_kg]));
  return { kg: known.length ? kilos(known.reduce((a, b) => a + b, 0)) : null, unweighed: devices.length - known.length };
}

// tooHeavy is whether that is more than a rack may hold. Without a limit nothing is.
export const tooHeavy = (kg: number | null | undefined, limit: number | null | undefined): boolean => kg != null && !!limit && kg > limit;

// kgText writes a weight: that of a rack with one digit, that of a device as it was entered.
export const kgText = (locale: Locale, kg: number, digits = 1): string => numberText(locale, kg, digits);

// weightText is the weight of a rack's devices against what it may hold, for a column and a line of
// facts. Where some have no weight it is the least it can be, and has a plus after it.
export function weightText(locale: Locale, w: Weighed, limit: number | null | undefined): string {
  const now = w.kg == null ? "" : kgText(locale, w.kg) + (w.unweighed > 0 ? "+" : "");
  return [now, limit ? kgText(locale, limit) : ""].filter(Boolean).join(" / ") + " kg";
}
