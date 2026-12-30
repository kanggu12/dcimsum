// What a place of the energy report is called, what its energy is made of, and how its numbers are written.
import type { S } from "../../api/client";
import type { Locale } from "../../i18n";
import { numberText } from "../../lib/facts";
import { numberWriter } from "../../lib/writers";
import { stepMonth } from "../teams/months";

export type Place = S["EnergyPlace"];
export type Use = Pick<S["EnergyMonth"], Exclude<keyof S["EnergyMonth"], "month">>;
export type Month = S["EnergyMonth"];

// keyOf is a place in the address of the page.
export const keyOf = (p: Place): string => (p.kind === "site" ? `site-${p.site_id}` : p.kind === "room" ? `room-${p.room_id}` : p.kind);

// shownPlaces are the places of the table. With one site and nothing outside of it, everything is that site: said twice, the
// two rows had the same numbers.
export function shownPlaces(places: Place[]): Place[] {
  const sites = places.filter((p) => p.kind === "site").length;
  return sites === 1 && !places.some((p) => p.kind === "rest") ? places.filter((p) => p.kind !== "all") : places;
}

export const nameOf = (t: (key: string) => string, p: Place): string => (p.kind === "all" ? t("energy.all") : p.kind === "rest" ? t("energy.rest") : p.kind === "site" ? (p.site_name ?? "") : (p.room_name ?? ""));

// partsOf is what the energy of a place is made of: what went to the IT equipment, what did not, and what the facility took
// of which nobody can say.
export function partsOf(u: Use): { it: number; other: number; unsplit: number } {
  const other = u.other_kwh ?? 0;
  const unsplit = u.unsplit_kwh ?? 0;
  return { it: Math.max(0, u.total_kwh - other - unsplit), other, unsplit };
}

// readShare is the share of the hours that were measured, in percent and never rounded up to all of them.
export const readShare = (u: Use): number | null => (u.hours_of > 0 ? Math.floor((100 * u.hours) / u.hours_of) : null);

// meterShare is the same of the meters that what the facility took was read by, and null where a bill says it.
export const meterShare = (u: Use): number | null => (u.facility_hours && u.hours_of > 0 ? Math.floor((100 * u.facility_hours) / u.hours_of) : null);

// kwhText is whole kilowatt-hours, and one digit more of a few.
export const kwhText = (locale: Locale, kwh: number): string => numberText(locale, kwh, kwh < 100 ? 1 : 0);

export const pueText = (locale: Locale, pue: number): string => numberWriter(tag(locale), { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(pue);

const tag = (locale: Locale) => (locale === "ko" ? "ko-KR" : "en-US");

// moneyText is a sum in the currency of the settings, or a plain number where none is said. unit is of a price for one
// kilowatt-hour, whose digits after the point all count.
export function moneyText(locale: Locale, sum: number, currency: string | undefined, unit = false): string {
  const digits = unit ? { maximumFractionDigits: 6 } : { maximumFractionDigits: 0 };
  try {
    return numberWriter(tag(locale), currency ? { style: "currency", currency, currencyDisplay: "narrowSymbol", minimumFractionDigits: 0, ...digits } : digits).format(sum);
  } catch {
    // Three letters that no browser takes for a currency.
    return `${numberWriter(tag(locale), digits).format(sum)} ${currency}`;
  }
}

// carbonText is an amount with its unit: kilograms, and tonnes from one of them on.
export const carbonText = (locale: Locale, kg: number): [string, string] => (kg >= 1000 ? [numberText(locale, kg / 1000, 1), "t"] : [numberText(locale, kg, 0), "kg"]);

// itKnown is whether anything was measured of the IT equipment. Of a site it may be a part: one hall that is read and one
// that is not have no hour in which the whole site was.
export const itKnown = (u: Use): boolean => u.hours > 0 || u.it_kwh > 0;

// anyKnown is whether there is anything to say of a month.
export const anyKnown = (u: Use): boolean => itKnown(u) || u.facility_kwh != null;

// firstMonth is the month that a page opens with: the last one that is over, which a report is made of, where anything was
// measured in it; and before that the one that is under way.
export function firstMonth(months: Month[]): string {
  const over = months[months.length - 2];
  return over && itKnown(over) ? over.month : (months[months.length - 1]?.month ?? "");
}

// windowOf is the last of the twelve months that are shown with one: years counted back from the month under way, so that a
// month picked in the graph does not move it.
export function windowOf(month: string, now: string): string {
  let to = now;
  while (month <= stepMonth(to, -12)) to = stepMonth(to, -12);
  return to;
}

// ofPlace is a site or a room as a change names it, and choices are those that somebody may change something of.
export const ofPlace = (p: Place) => (p.kind === "site" ? { site_id: p.site_id } : { room_id: p.room_id });

export const choices = (t: (key: string) => string, places: Place[]) => {
  const sites = new Set(places.map((p) => p.site_id)).size;
  return places.map((p) => ({ value: keyOf(p), label: nameOf(t, p), text: `${nameOf(t, p)} ${p.site_name ?? ""}`, hint: p.kind === "room" && sites > 1 ? p.site_name : undefined }));
};
