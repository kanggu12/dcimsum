// How the numbers of the reliability report are written, and what its addresses say.
import type { S } from "../../api/client";
import type { Locale } from "../../i18n";
import { duration } from "../../lib/facts";
import { numberWriter } from "../../lib/writers";

export type Report = S["Reliability"];
export type Numbers = S["ReliabilityNumbers"];
export type Place = S["ReliabilityPlace"];
export type Rules = S["ReliabilityRules"];
export type Scope = { site: number; room: number; team: number };

const tag = (locale: Locale) => (locale === "ko" ? "ko-KR" : "en-US");

// shareText is for how much of the time a thing was there. Three digits after the point at the most, and cut and not rounded:
// what was away for a minute was never there all the time.
export function shareText(locale: Locale, pct: number | null | undefined): string | null {
  if (pct == null) return null;
  if (pct === 100) return "100%";
  const cut = Math.floor(pct * 1000 + 1e-6) / 1000;
  return `${numberWriter(tag(locale), { minimumFractionDigits: 2, maximumFractionDigits: 3 }).format(cut)}%`;
}

// targetText has as many digits as the target was given with.
export const targetText = (locale: Locale, pct: number): string => `${numberWriter(tag(locale), { maximumFractionDigits: 3 }).format(pct)}%`;

// spanText is how long something took, in whole seconds.
export const spanText = (locale: Locale, seconds: number): string => duration(locale, Math.round(seconds));

// kept is whether the target was met, and null where no time counts.
export const kept = (n: Pick<Numbers, "availability" | "target">): boolean | null => (n.availability == null ? null : n.availability >= n.target);

// keyOf is a place in the address of the page.
export const keyOf = (p: Pick<Place, "kind" | "id">): string => `${p.kind}:${p.id}`;
export const keyOfScope = (s: Scope): string => (s.site ? `site:${s.site}` : s.room ? `room:${s.room}` : s.team ? `team:${s.team}` : "");

// shownPlaces are the places of the table. With one site, everything is that site: said twice, the two rows had the same
// numbers.
export function shownPlaces(places: Place[]): Place[] {
  return places.filter((p) => p.kind === "site").length > 1 ? places : places.filter((p) => p.kind !== "site");
}

// secondsOfWork is how many seconds of a stretch of so many days count by the rules: all of them, or the hours of work.
export function secondsThatCount(days: number, rules: Pick<Rules, "hours" | "work_days" | "work_from" | "work_to">): number {
  if (rules.hours !== "work") return days * 86400;
  const at = (s: string) => {
    const [h, m] = s.split(":").map(Number);
    return (h || 0) * 60 + (m || 0);
  };
  const [from, to] = [at(rules.work_from), at(rules.work_to)];
  const minutes = to > from ? to - from : 1440 - from + to;
  return Math.round((days / 7) * rules.work_days.split(",").filter(Boolean).length * minutes * 60);
}

// allowed is how long a device may be down in so many days by a target.
export const allowed = (target: number, days: number, rules: Pick<Rules, "hours" | "work_days" | "work_from" | "work_to">): number => (secondsThatCount(days, rules) * (100 - target)) / 100;

const names = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
// The days of work as the settings write them, and as the buttons for days count them: Monday is 1.
export const daysOf = (text: string): number[] => text.split(",").map((d) => names.indexOf(d.trim()) + 1).filter((n) => n > 0);
export const daysFor = (days: number[]): string => [...days].sort().map((d) => names[d - 1]).join(",");

// isTarget is whether what was typed is a share of the time that can be a target.
export const isTarget = (text: string): boolean => /^\d{1,2}(\.\d{1,3})?$/.test(text.trim()) && Number(text) > 0;
export const isTime = (text: string): boolean => /^([01]\d|2[0-3]):[0-5]\d$/.test(text.trim());

// lastShown is the month that the graph of twelve ends with so that it has a month in it: this one, or the same a year or
// more before.
export function lastShown(month: string, now: string): string {
  const count = (m: string) => Number(m.slice(0, 4)) * 12 + Number(m.slice(5)) - 1;
  const end = count(now) - 12 * Math.floor(Math.max(0, count(now) - count(month)) / 12);
  return `${Math.floor(end / 12)}-${String((end % 12) + 1).padStart(2, "0")}`;
}
