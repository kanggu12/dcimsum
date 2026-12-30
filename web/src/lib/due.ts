// How far off a day is that something has to be done by.
import type { Vars } from "../i18n";

// daysTo is how many days there are from one day to another, both as 2027-03-31; below 0 once it has passed.
export const daysTo = (today: string, day: string): number => Math.round((Date.parse(`${day}T00:00:00Z`) - Date.parse(`${today}T00:00:00Z`)) / 86_400_000);

export function dueText(t: (key: string, vars?: Vars) => string, today: string, day: string): string {
  const n = daysTo(today, day);
  return n === 0 ? t("due.today") : n > 0 ? t("due.left", { n }) : t("due.late", { n: -n });
}
