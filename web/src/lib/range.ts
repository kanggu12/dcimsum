// The time graphs are of: the last hours, days or months, or any stretch from one moment to another,
// as one that was dragged out in a graph. It is in the address of the page (?h=168, or ?from= and ?to=
// in milliseconds), so that what is seen can be sent as a link, and Back undoes a zoom.
import { readTime, wallOf } from "./quiet";

export const presets = ["1", "6", "24", "168", "720", "2160", "4320"] as const;
export type Preset = (typeof presets)[number];

// Range is a preset, and with from and to a stretch of its own; the preset is then where it goes back
// to.
export type Range = { hours: Preset; from?: number; to?: number };

// Compared is with what a graph is held against: the same hours of the day before, or of the week.
export type Compared = "day" | "week";
export const lags: Record<Compared, number> = { day: 86_400_000, week: 7 * 86_400_000 };

const HOUR = 3_600_000;
// LEAST is the shortest stretch there is to see: readings come every few minutes.
export const LEAST = 30 * 60_000;
// The server takes ten years at most.
const MOST = 3650 * 24 * HOUR;

export const isOwn = (r: Range): r is Range & { from: number; to: number } => r.from !== undefined && r.to !== undefined;

// readRange is the range of an address. What is no range, as typed by hand, is the usual one.
export function readRange(p: URLSearchParams, usual: Preset = "24", now = Date.now()): Range {
  const h = p.get("h") as Preset;
  const hours = presets.includes(h) ? h : usual;
  const [from, to] = ["from", "to"].map((k) => (/^\d{12,14}$/.test(p.get(k) ?? "") ? Number(p.get(k)) : NaN)) as [number, number];
  if (!(to - from >= 60_000 && to - from <= MOST && from < now)) return { hours };
  return { hours, from, to: Math.min(to, now) };
}

// writeRange puts a range into an address, and leaves the usual one out.
export function writeRange(p: URLSearchParams, r: Range, usual: Preset | "" = "24"): URLSearchParams {
  const n = new URLSearchParams(p);
  for (const k of ["h", "from", "to"]) n.delete(k);
  if (r.hours !== usual) n.set("h", r.hours);
  if (isOwn(r)) {
    n.set("from", String(Math.round(r.from)));
    n.set("to", String(Math.round(r.to)));
  }
  return n;
}

// timeIn is the time in an address, to go on with in another one: "?from=…&to=…", empty where there is none.
export function timeIn(p: URLSearchParams): string {
  const n = new URLSearchParams();
  for (const k of ["h", "from", "to", "vs"]) if (p.has(k)) n.set(k, p.get(k)!);
  return n.size ? `?${n}` : "";
}

// ends are the two ends of a range.
export const ends = (r: Range, now = Date.now()): [number, number] => (isOwn(r) ? [r.from, r.to] : [now - Number(r.hours) * HOUR, now]);

export const lengthOf = (r: Range): number => (isOwn(r) ? r.to - r.from : Number(r.hours) * HOUR);

// queryOf asks the server for a range. The last so many days begin where the readings do, when they
// were read for less: a server of two weeks drew the 180 days asked for in its last inch.
export const queryOf = (r: Range): { hours?: number; from?: number; to?: number; fit?: boolean } => (isOwn(r) ? { from: r.from, to: r.to } : { hours: Number(r.hours), fit: true });

// zoomed is the range that was dragged out, no shorter than readings can fill and not past now.
export function zoomed(r: Range, from: number, to: number, now = Date.now()): Range {
  const [a, b] = from <= to ? [from, to] : [to, from];
  const more = Math.max(0, LEAST - (b - a)) / 2;
  const end = Math.min(now, b + more);
  return { hours: r.hours, from: Math.min(a - more, end - LEAST), to: end };
}

// moved is the stretch of the same length before a range, or after it. One that comes to the present is
// the last so many hours again, when it is as long as one of those.
export function moved(r: Range, way: -1 | 1, now = Date.now()): Range {
  const [from, to] = ends(r, now);
  const len = to - from;
  const end = to + way * len;
  if (end >= now - LEAST / 6) {
    const last = presets.find((p) => Math.abs(Number(p) * HOUR - len) < len / 50);
    return last ? { hours: last } : { hours: r.hours, from: now - len, to: now };
  }
  return { hours: r.hours, from: end - len, to: end };
}

// wider is twice as long around the middle of a range, and not past now.
export function wider(r: Range, now = Date.now()): Range {
  const [from, to] = ends(r, now);
  const len = Math.min(MOST, 2 * (to - from));
  const end = Math.min(now, (from + to) / 2 + len / 2);
  const last = end >= now ? presets.find((p) => Math.abs(Number(p) * HOUR - len) < len / 50) : undefined;
  return last ? { hours: last } : { hours: r.hours, from: end - len, to: end };
}

// comparable are what a range can be held against: with a stretch longer than the way back to it, the
// two would show the same hours twice.
export const comparable = (r: Range): Compared[] => (Object.keys(lags) as Compared[]).filter((k) => lengthOf(r) <= lags[k] * 1.01);

// nights are the stretches people ask for by a word, in the time zone of the server room: last night
// from six to nine in the morning, and yesterday from midnight to midnight.
export function named(zone: string, now = new Date()): { key: "night" | "yesterday"; from: number; to: number }[] {
  const today = wallOf(now, zone).slice(0, 10);
  // By the calendar: a day is not always 24 hours long.
  const before = new Date(Date.parse(`${today}T12:00:00Z`) - 86_400_000).toISOString().slice(0, 10);
  const at = (day: string, time: string) => readTime(`${day} ${time}`, zone, now)!.getTime();
  return [
    { key: "night", from: at(before, "18:00"), to: Math.min(now.getTime(), at(today, "09:00")) },
    { key: "yesterday", from: at(before, "00:00"), to: at(today, "00:00") },
  ];
}

// aroundIssue is the stretch in which to look at an issue: with some time before it, so that what led to
// it is seen, and all of it when it is over and was not long. One that began today is in the last day
// anyway, and has none.
export function aroundIssue(opened: number, closed: number | null, now = Date.now()): { from: number; to: number } | null {
  const end = closed ?? now;
  if (closed === null && now - opened < 22 * HOUR) return null;
  if (closed !== null && end - opened <= 48 * HOUR) {
    const pad = Math.max(HOUR, (end - opened) / 2);
    return { from: opened - pad, to: Math.min(now, end + pad) };
  }
  return { from: opened - 6 * HOUR, to: Math.min(now, opened + 18 * HOUR) };
}
