// How the lights on the front of a machine blink: as those of a real one do, by the work that it has now. A disk's is lit
// for a moment again and again, often in a machine that is busy and now and then in one that is not; a port's as much as
// goes through. Each machine has a beat of its own, and in it runs of work and breaks, so that a rack is never seen to
// blink as one. What a light does at a moment follows from its place and the time alone: nothing is kept.
import type { S } from "../api/client";

// So many times a second they are looked at again, as an eye takes for lights that work by themselves.
export const BEATS = 8;

// Work is what a front is lit by: how much there is to do, 0 to 1, and for a switch its ports with a link. Null is a
// machine that is off, or says nothing: it is dark.
export type Work = { load: number; links?: string } | null;

// flowing is how much of a lot so many bytes a second are, by their size: ten kilobytes are nothing, and a gigabyte all.
export const flowing = (bytes: number | null | undefined) => (bytes ? Math.max(0, Math.min(1, (Math.log10(bytes) - 4) / 5)) : 0);

export function workOf(d: Pick<S["Device"], "kind" | "status" | "observed">, a?: S["Activity"]): Work {
  const o = d.observed;
  const system = o.last_ssh === "ok" || o.last_snmp === "ok";
  if (d.status !== "active" || o.power_state === "off" || !(system || o.last_bmc === "ok")) return null;
  if (d.kind === "switch") return a?.links ? { load: flowing(a.traffic), links: a.links } : null;
  // Of one whose system says nothing it is known that it is on.
  if (!system) return { load: 0 };
  return { load: Math.max((o.cpu_busy ?? 0) / 100, (o.gpu_busy ?? 0) / 100, 0.8 * flowing(a?.traffic)) };
}

// chance is a number from 0 to 1 that is the same for the same three, and has nothing to do with that of any others.
export function chance(a: number, b: number, c: number): number {
  let h = Math.imul(a ^ 0x9e3779b9, 0x85ebca6b) ^ Math.imul(b + 0x7f4a7c15, 0xc2b2ae35) ^ Math.imul(c + 0x165667b1, 0x27d4eb2f);
  h = Math.imul(h ^ (h >>> 15), 0x2c1b3c6d);
  h = Math.imul(h ^ (h >>> 12), 0x297a2d39);
  return ((h ^ (h >>> 15)) >>> 0) / 2 ** 32;
}

// litAt is whether the n-th light of a device is lit at a beat.
export function litAt(device: number, n: number, work: NonNullable<Work>, beat: number): boolean {
  // Work comes in runs: a wave for each device, as long as it takes some seconds.
  const run = 0.55 + 0.45 * Math.sin(beat * (0.16 + 0.12 * chance(device, 1, 0)) + 6.3 * chance(device, 2, 0));
  // Some disks have most of it.
  const own = 0.25 + 0.75 * chance(device, n, 7);
  return chance(device, n + 11, beat) < 0.012 + 0.5 * work.load * own * run;
}
