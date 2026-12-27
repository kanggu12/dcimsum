// Rows of a list that goes back in time, put together by the day they are of on the clocks of the installation.
import { wallOf } from "./quiet";

// key is the day, with a number where a list that is not in the order of these times comes to it again: it stays as rows come.
export type OfDay<T> = { key: string; day: string; items: T[] };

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
  const times = new Map<string, number>();
  for (const item of items) {
    const day = dayOf(at(item), tz);
    const last = days[days.length - 1];
    if (last?.day === day) {
      last.items.push(item);
      continue;
    }
    // Counted from the end of the list, which stays as new rows come over it.
    days.push({ key: day, day, items: [item] });
  }
  for (const d of [...days].reverse()) {
    const n = times.get(d.day) ?? 0;
    if (n) d.key = `${d.day} ${n}`;
    times.set(d.day, n + 1);
  }
  return days;
}
