// The arithmetic of a graph over time: round numbers for its scale, round times for its axis,
// and the line through the readings, open where there are none.
import type { Locale } from "../i18n";

// A line's readings: null is a time with none.
export type Values = readonly (number | null)[];

// extent is the lowest and highest of several lines, or null with no reading at all.
export function extent(lines: readonly Values[]): [number, number] | null {
  let lo = Infinity;
  let hi = -Infinity;
  for (const l of lines) for (const v of l) if (v !== null) (v < lo && (lo = v), v > hi && (hi = v));
  return lo <= hi ? [lo, hi] : null;
}

// scale is a range of round numbers around what is shown, and the marks on it: at most four
// steps, so that the lines behind the readings stay few. binary is for bytes, whose round
// numbers are powers of two. from0 starts at zero, as an amount does (a temperature does not).
export function scale(range: [number, number], o: { from0?: boolean; binary?: boolean; steps?: number } = {}): { min: number; max: number; ticks: number[] } {
  const want = o.steps ?? 4;
  let lo = o.from0 ? Math.min(0, range[0]) : range[0];
  let hi = range[1];
  if (hi <= lo) {
    // One value all along: it stands in the middle, or over an empty floor when it is 0.
    hi = lo === 0 ? 1 : lo + Math.abs(lo) * 0.1;
    if (!o.from0) lo -= Math.abs(lo) * 0.1;
  }
  const base = o.binary ? 1024 ** Math.floor(Math.log(Math.max(hi - lo, 1)) / Math.log(1024)) : 1;
  const raw = (hi - lo) / base / want;
  const p = 10 ** Math.floor(Math.log10(raw));
  // The smallest round step that covers the range in no more steps than wanted.
  const step = base * p * ([1, 2, 2.5, 5, 10].find((m) => m * p >= raw * 0.999) ?? 10);
  const min = Math.floor(lo / step + 1e-9) * step;
  const max = Math.ceil(hi / step - 1e-9) * step;
  const ticks: number[] = [];
  for (let i = 0; min + i * step <= max + step / 1e6; i++) ticks.push(+(min + i * step).toPrecision(12));
  return { min, max: ticks[ticks.length - 1]!, ticks };
}

// path draws one line through its readings: x and y place a point, and a reading that is missing
// leaves the line open. A reading alone between two gaps is a short dash, or it would not show.
export function path(values: Values, x: (i: number) => number, y: (v: number) => number): string {
  let d = "";
  let open = false;
  for (let i = 0; i < values.length; i++) {
    const v = values[i];
    if (v === null || v === undefined) {
      open = false;
      continue;
    }
    const px = x(i);
    const py = y(v).toFixed(1);
    if (!open && (values[i + 1] === null || i === values.length - 1)) d += `M${(px - 1).toFixed(1)} ${py}h2`;
    else d += `${open ? "L" : "M"}${px.toFixed(1)} ${py}`;
    open = true;
  }
  return d;
}

// band is the area between the lowest and the highest of each step, as closed shapes.
export function band(min: Values, max: Values, x: (i: number) => number, y: (v: number) => number): string {
  let d = "";
  for (let i = 0; i < min.length; ) {
    if (min[i] === null || max[i] === null) {
      i++;
      continue;
    }
    let j = i;
    let top = "";
    let foot = "";
    for (; j < min.length && min[j] !== null && max[j] !== null; j++) {
      top += `${j === i ? "M" : "L"}${x(j).toFixed(1)} ${y(max[j]!).toFixed(1)}`;
      foot = `L${x(j).toFixed(1)} ${y(min[j]!).toFixed(1)}${foot}`;
    }
    if (j - i > 1) d += `${top}${foot}Z`;
    i = j;
  }
  return d;
}

// The lengths between two times on the axis, in minutes.
const spans = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 4320, 7200, 10080, 20160, 43200];

// timeTicks are the round times of an axis from one time to another, in the installation's time
// zone: the hours and midnights of the server room's clock, not of UTC. offset is that zone's
// distance from UTC in minutes at the time.
export function timeTicks(from: number, to: number, most: number, offset: (at: number) => number): number[] {
  const min = 60_000;
  const step = (spans.find((s) => (to - from) / min / s <= most) ?? spans[spans.length - 1]!) * min;
  const shift = offset(from) * min;
  const out: number[] = [];
  for (let at = Math.ceil((from + shift) / step) * step - shift; at <= to; at += step) {
    // A change of the clock between the first tick and this one moves the hour it stands for.
    const moved = at - (offset(at) * min - shift);
    if (moved >= from && moved <= to) out.push(moved);
  }
  return out;
}

// zoneOffset is how many minutes a time zone is ahead of UTC at a time.
export function zoneOffset(tz: string): (at: number) => number {
  let f: Intl.DateTimeFormat;
  try {
    f = new Intl.DateTimeFormat("en-US", { timeZone: tz, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric" });
  } catch {
    return () => 0;
  }
  return (at) => {
    const p: Record<string, number> = {};
    for (const x of f.formatToParts(at)) p[x.type] = Number(x.value);
    return Math.round((Date.UTC(p.year!, p.month! - 1, p.day, p.hour, p.minute) - at) / 60_000);
  };
}

// tickText writes a time on the axis: the clock's time, and the day at midnight and on an axis of
// days.
export function tickText(at: number, span: number, locale: Locale, tz: string): string {
  const lang = locale === "ko" ? "ko-KR" : "en-GB";
  const o = { timeZone: tz };
  try {
    const clock = new Intl.DateTimeFormat("en-GB", { ...o, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(at);
    if (clock !== "00:00" && span < 4 * 86_400_000) return clock;
    // "19 Dec" in English: 12/19 and 19/12 are read both ways.
    return new Intl.DateTimeFormat(lang, { ...o, month: locale === "ko" ? "numeric" : "short", day: "numeric" }).format(at);
  } catch {
    return new Date(at).toISOString().slice(5, 16);
  }
}

// lastOf is the newest reading of a line, or null.
export function lastOf(v: Values): number | null {
  for (let i = v.length - 1; i >= 0; i--) if (v[i] !== null && v[i] !== undefined) return v[i]!;
  return null;
}

// summary is the lowest, average and highest of a line's readings.
export function summary(avg: Values, min: Values, max: Values): { min: number; avg: number; max: number } | null {
  let sum = 0;
  let n = 0;
  for (const v of avg) if (v !== null) (sum += v, n++);
  if (!n) return null;
  return { min: extent([min, avg])![0], avg: sum / n, max: extent([max, avg])![1] };
}
