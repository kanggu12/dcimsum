// When things began and how long they went on, on one axis that ends now. The axis is as long as
// most of them need: one fault from last year does not press the ones of this morning together, it
// runs off the left edge instead.
const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

export const windows = [HOUR, 6 * HOUR, DAY, 3 * DAY, 7 * DAY, 30 * DAY, 90 * DAY, 365 * DAY];

// windowOf is the shortest window that at least three in four began in.
export function windowOf(starts: number[], now: number): number {
  if (!starts.length) return DAY;
  const need = Math.ceil(starts.length * 0.75);
  return windows.find((w) => starts.filter((s) => now - s <= w).length >= need) ?? windows.at(-1)!;
}

// ticksOf are the places of an axis worth a line, in shares of it, its two ends among them.
export function ticksOf(window: number): number[] {
  const parts = window === 3 * DAY || window === 30 * DAY || window === 90 * DAY ? 3 : window === 7 * DAY ? 7 : window === 365 * DAY ? 4 : 2;
  return Array.from({ length: parts + 1 }, (_, i) => i / parts);
}

export type Span = { left: number; width: number; cut: boolean };

// spanOf is where a span lies on the axis, in shares of it; cut says it began before the axis.
export function spanOf(from: number, to: number, now: number, window: number): Span {
  const at = (x: number) => Math.max(0, Math.min(1, 1 - (now - x) / window));
  const left = at(from);
  return { left, width: Math.max(0, at(to) - left), cut: now - from > window };
}
