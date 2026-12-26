// Rows of a list that goes back in time, put together by the day they are of on the clocks of the installation.
import { wallOf } from "./quiet";

export type OfDay<T> = { day: string; items: T[] };

// dayOf is the day of a moment on the clocks of a zone, "2026-12-27", and of none in a zone that the browser does not know.
export function dayOf(at: string, tz: string): string {
  try {
    return wallOf(new Date(at), tz).slice(0, 10);
  } catch {
    return at.slice(0, 10);
  }
}

export function byDays<T>(items: readonly T[], at: (item: T) => string, tz: string): OfDay<T>[] {
  const days: OfDay<T>[] = [];
  for (const item of items) {
    const day = dayOf(at(item), tz);
    const last = days[days.length - 1];
    if (last?.day === day) last.items.push(item);
    else days.push({ day, items: [item] });
  }
  return days;
}
