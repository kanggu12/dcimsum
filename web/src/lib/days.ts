// Days of the week in words.
import type { Translate } from "./facts";

// daysText are days of the week: every day, the working days, or each by name.
export function daysText(t: Translate, days: number[]): string {
  const all = [...days].sort().join("");
  if (all === "1234567") return t("alerts.days.all");
  if (all === "12345") return t("alerts.days.work");
  if (all === "67") return t("alerts.days.rest");
  return [...days].sort().map((d) => t(`alerts.day.${d}`)).join(", ");
}
