// The arithmetic of a graph over time: round numbers for its scale, round times for its axis,
// and the line through the readings, open where there are none.
import { area, curveMonotoneX, line } from "d3-shape";
import type { Locale } from "../i18n";
import { timeWriter } from "./writers";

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

// smooth is the line through the readings as a soft curve that never goes over or under them (a
// curve that does shows a peak that was not there). It is open where a reading is missing, and one
// alone between two gaps is a short dash.
export function smooth(values: Values, x: (i: number) => number, y: (v: number) => number): string {
  const here = (i: number) => values[i] !== null && values[i] !== undefined;
  const d = line<number | null>()
    .defined((_, i) => here(i))
    .x((_, i) => x(i))
    .y((v) => y(v!))
    .curve(curveMonotoneX)
    .digits(1)([...values]);
  let lone = "";
  for (let i = 0; i < values.length; i++) if (here(i) && !here(i - 1) && !here(i + 1)) lone += `M${(x(i) - 1).toFixed(1)} ${y(values[i]!).toFixed(1)}h2`;
  return (d ?? "") + lone;
}

// between is the surface from one line to another under the same curve: from zero up to the
// readings, or from the lowest to the highest of each step.
export function between(low: Values | number, high: Values, x: (i: number) => number, y: (v: number) => number): string {
  const lo = (i: number) => (typeof low === "number" ? low : low[i]);
  return (
    area<number | null>()
      .defined((v, i) => v !== null && v !== undefined && lo(i) != null)
      .x((_, i) => x(i))
      .y0((_, i) => y(lo(i)!))
      .y1((v) => y(v!))
      .curve(curveMonotoneX)
      .digits(1)([...high]) ?? ""
  );
}

// piled adds lines up, one on the other: each gives its lower and its upper edge. A step in which
// one of them has no reading counts it as nothing, and one in which none has is a gap.
export function piled(lines: readonly Values[]): { low: Values; high: Values }[] {
  const n = lines[0]?.length ?? 0;
  const floor: (number | null)[] = Array.from({ length: n }, (_, i) => (lines.some((l) => l[i] != null) ? 0 : null));
  return lines.map((l) => {
    const low = [...floor];
    for (let i = 0; i < n; i++) if (floor[i] !== null) floor[i] = floor[i]! + (l[i] ?? 0);
    return { low, high: [...floor] };
  });
}

// cells are the boxes of a row of a strip that have one colour, as one shape for each colour:
// hundreds of boxes side by side are a few paths. gap is left between two boxes; with none, boxes
// of one colour that touch are one box.
export function cells(colours: readonly (string | null)[], x0: number, step: number, y: number, h: number, gap: number): Map<string, string> {
  const out = new Map<string, string>();
  for (let i = 0; i < colours.length; ) {
    const c = colours[i];
    let j = i + 1;
    if (c == null) {
      i = j;
      continue;
    }
    if (!gap) while (j < colours.length && colours[j] === c) j++;
    // On whole pixels, the end of a box where the next begins: between two that met inside one a
    // hairline of what is behind them showed.
    const a = Math.round(x0 + i * step);
    const w = Math.max(1, Math.round(x0 + j * step) - a - gap);
    out.set(c, `${out.get(c) ?? ""}M${a} ${y}h${w}v${h}h${-w}Z`);
    i = j;
  }
  return out;
}

// DAYS is how long an axis is whose marks are days and not the hours of the clock.
const DAYS = 4 * 86_400_000;

// The lengths between two times on the axis, in minutes.
const spans = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 4320, 7200, 10080, 20160, 43200];

// timeTicks are the round times of an axis from one time to another, in the installation's time
// zone: the hours and midnights of the server room's clock, not of UTC. offset is that zone's
// distance from UTC in minutes at the time.
export function timeTicks(from: number, to: number, most: number, offset: (at: number) => number): number[] {
  const min = 60_000;
  // With a little to spare: a day of steps is a little longer than a day, and for that it had one
  // time on a narrow axis instead of two.
  // An axis of days has the days on it (tickText), and with a mark at noon as well it had each of them
  // twice.
  const least = to - from < DAYS ? 0 : 1440;
  const step = (spans.find((s) => s >= least && (to - from) / min / s <= most * 1.05) ?? spans[spans.length - 1]!) * min;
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
    f = timeWriter("en-US", { timeZone: tz, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric" });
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
    const clock = timeWriter("en-GB", { ...o, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(at);
    if (clock !== "00:00" && span < DAYS) return clock;
    // "19 Dec" in English: 12/19 and 19/12 are read both ways.
    return timeWriter(lang, { ...o, month: locale === "ko" ? "numeric" : "short", day: "numeric" }).format(at);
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
