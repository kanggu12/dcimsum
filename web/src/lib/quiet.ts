// Times of a quiet time as people write them, "18:00" or "2026-12-24 18:00", in the installation's
// time zone: the pages show every time in it, so it is the one they are typed in. The browser may
// be in another.
import type { S } from "../api/client";
import { timeWriter } from "./writers";

// wallOf is what a clock in a zone shows at a moment, as "2026-12-24 18:00".
export function wallOf(at: Date, zone: string): string {
  const parts = timeWriter("en-CA", { timeZone: zone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(at);
  const p = (type: string) => parts.find((x) => x.type === type)?.value ?? "";
  return `${p("year")}-${p("month")}-${p("day")} ${p("hour")}:${p("minute")}`;
}

// The wall clock read as if it were UTC, to count with.
const asUTC = (wall: string) => Date.parse(wall.replace(" ", "T") + ":00Z");

// momentOf is when a clock in a zone shows a date and time. The offset is looked up at the guess
// and again at what it gave, which settles it on either side of a change to summer time. A time
// the clock skips that day is the one an hour later.
function momentOf(wall: string, zone: string): Date | null {
  const want = asUTC(wall);
  if (Number.isNaN(want) || wallOf(new Date(want), "UTC") !== wall) return null;
  const offset = (at: number) => asUTC(wallOf(new Date(at), zone)) - at;
  const first = want - offset(want);
  const at = want - offset(first);
  // West of Greenwich a time that is skipped came out as the one before the clock went on, and the first hour of a day
  // without a midnight as the last of the day before it.
  const early = want - asUTC(wallOf(new Date(at), zone));
  return new Date(early > 0 ? at + early : at);
}

// readTime reads what was typed. A time of day alone is the next one after the given moment.
// Null is something that is not a time.
export function readTime(text: string, zone: string, after: Date): Date | null {
  const s = text.trim();
  const day = /^(\d{1,2}):(\d{2})$/.exec(s);
  if (day) {
    const hm = `${day[1]!.padStart(2, "0")}:${day[2]}`;
    const today = momentOf(`${wallOf(after, zone).slice(0, 10)} ${hm}`, zone);
    if (!today || today > after) return today;
    // The day after, by the calendar: a day is not always 24 hours long.
    const next = new Date(asUTC(`${wallOf(after, zone).slice(0, 10)} 12:00`) + 86_400_000).toISOString().slice(0, 10);
    return momentOf(`${next} ${hm}`, zone);
  }
  const full = /^(\d{4})-(\d{1,2})-(\d{1,2})[ T]+(\d{1,2}):(\d{2})$/.exec(s);
  if (!full) return null;
  const [, y, m, d, h, min] = full as unknown as string[];
  const two = (x: string) => x.padStart(2, "0");
  return momentOf(`${y}-${two(m!)}-${two(d!)} ${two(h!)}:${min}`, zone);
}

// shortTime is a moment as it is said in a line: the time alone today, with the date on another
// day.
export function shortTime(iso: string, zone: string, now = new Date()): string {
  const wall = wallOf(new Date(iso), zone);
  return wall.slice(0, 10) === wallOf(now, zone).slice(0, 10) ? wall.slice(11) : wall;
}

// spanOf is the two ends of a time in a line: the date of the second only where it is another.
export function spanOf(from: string, to: string, zone: string, now = new Date()): { from: string; to: string } {
  const [a, b] = [from, to].map((x) => wallOf(new Date(x), zone)) as [string, string];
  return { from: shortTime(from, zone, now), to: a.slice(0, 10) === b.slice(0, 10) ? b.slice(11) : b };
}

export type Quiet = Pick<S["QuietTime"], "scope" | "room_id" | "rack_id" | "device_id" | "room_ids" | "rack_ids" | "device_ids" | "starts_at" | "ends_at">;
// What is looked at: a device with the rack and room it is in, a rack with its room.
export type Place = { device?: number; rack?: number | null; room?: number | null };

// covers is whether a quiet time is for a thing, by itself or with all that is around it.
export function covers(q: Quiet, p: Place): boolean {
  if (q.scope === "all") return true;
  if (q.scope === "many") return !!((p.device && q.device_ids?.includes(p.device)) || (p.rack && q.rack_ids?.includes(p.rack)) || (p.room && q.room_ids?.includes(p.room)));
  if (q.device_id) return q.device_id === p.device;
  if (q.rack_id) return q.rack_id === p.rack;
  return !!q.room_id && q.room_id === p.room;
}

const runs = (q: Quiet, now: number) => Date.parse(q.starts_at ?? "") <= now && now < Date.parse(q.ends_at);

// quietNow is the quiet time that keeps a thing quiet now, the one that lasts longest.
export function quietNow<Q extends Quiet>(list: Q[], p: Place, now = Date.now()): Q | undefined {
  return list.filter((q) => runs(q, now) && covers(q, p)).sort((a, b) => Date.parse(b.ends_at) - Date.parse(a.ends_at))[0];
}

// nextTurn is how long until a quiet time of the list starts or ends, when the pages have to look
// again; false when none will. A timer takes no more than 24 days, and one that fired a little
// early would find nothing changed.
export function nextTurn(list: Quiet[], now = Date.now()): number | false {
  const next = list.flatMap((q) => [Date.parse(q.starts_at ?? ""), Date.parse(q.ends_at)]).filter((t) => t > now);
  return next.length ? Math.min(Math.min(...next) - now + 500, 86_400_000) : false;
}

// dayOf is the day of the week a moment is on in a zone, 1 for Monday to 7 for Sunday.
export const dayOf = (at: Date, zone: string): number => new Date(asUTC(`${wallOf(at, zone).slice(0, 10)} 12:00`)).getUTCDay() || 7;

// firstOf is the first of one that comes every week on some days: the one that begins at a moment, or on the next
// day of them at that time of day.
export function firstOf(from: Date, till: Date, days: number[], zone: string): [Date, Date] {
  const long = till.getTime() - from.getTime();
  const [day, time] = wallOf(from, zone).split(" ") as [string, string];
  for (let n = 0; n < 7; n++) {
    // By the calendar, as a day on which the clocks change is not 24 hours long.
    const next = new Date(Date.parse(`${day}T12:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10);
    const at = n === 0 ? from : readTime(`${next} ${time}`, zone, from);
    if (at && days.includes(dayOf(at, zone))) return [at, new Date(at.getTime() + long)];
  }
  return [from, till];
}
