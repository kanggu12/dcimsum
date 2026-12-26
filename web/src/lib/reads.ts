// The devices as they are read: which one this moment, and how many in the last minute. The server says it of each
// (lib/live.ts), whatever page is open, so that a page that shows it has the minute before it was opened as well.
import { useSyncExternalStore } from "react";
import type { S } from "../api/client";

// The minute is kept in steps, as the server gives the one before this page was opened.
export const STEP = 2500;
export const STEPS = 24;

type State = {
  // How many were read in each step, by its number since 1970.
  counts: Map<number, number>;
  // In which step each was read last, so that one counts once.
  of: Map<number, number>;
  last: { id: number; name?: string } | null;
  // Whether the server's word gets here.
  up: boolean;
};
const state: State = { counts: new Map(), of: new Map(), last: null, up: true };
let version = 0;
const told = new Set<() => void>();
const heard = new Set<(id: number) => void>();
// A hundred can come in a second, and nobody sees more than some changes of it.
let timer: ReturnType<typeof setTimeout> | undefined;
const tell = (after = 0) => {
  const now = () => {
    clearTimeout(timer);
    timer = undefined;
    version++;
    told.forEach((f) => f());
  };
  if (!after) now();
  else timer ??= setTimeout(now, after);
};

const stepOf = (at: number) => Math.floor(at / STEP);

// add puts a read into a minute: a device that was read in it before counts where it was read last.
export function add(counts: Map<number, number>, of: Map<number, number>, id: number, step: number) {
  const was = of.get(id);
  if (was !== undefined && counts.has(was)) counts.set(was, Math.max(0, counts.get(was)! - 1));
  of.set(id, step);
  counts.set(step, (counts.get(step) ?? 0) + 1);
  // What is older than the minute goes, once in a while.
  if (counts.size > 2 * STEPS) for (const s of counts.keys()) if (s <= step - STEPS) counts.delete(s);
  if (of.size > 1000) for (const [d, s] of of) if (s <= step - STEPS) of.delete(d);
}

// before puts the server's minute, which it gave at a time, in the place of what was heard here until then: its steps do
// not begin where those here do, and a read of both was counted in two that are next to each other.
export function before(counts: Map<number, number>, given: readonly number[], at: number) {
  const end = stepOf(at);
  given.forEach((n, i) => {
    counts.set(end - (given.length - 1 - i), n);
  });
}

// minuteOf is the last steps up to one, the newest at the end.
export const minuteOf = (counts: Map<number, number>, step: number) => Array.from({ length: STEPS }, (_, i) => counts.get(step - STEPS + 1 + i) ?? 0);

// readNow is told of each device that was read.
export function readNow(id: number) {
  add(state.counts, state.of, id, stepOf(Date.now()));
  state.last = { id };
  heard.forEach((f) => f(id));
  tell(120);
}

// onRead has f told of each from now on.
export function onRead(f: (id: number) => void): () => void {
  heard.add(f);
  return () => void heard.delete(f);
}

// linked is told whether the server's word gets here.
export function linked(up: boolean) {
  if (state.up === up) return;
  state.up = up;
  tell();
}

// recall puts in what the server knows of the minute before.
let given: S["Reads"] | undefined;
export function recallReads(r: S["Reads"], at: number) {
  if (given === r) return;
  given = r;
  before(state.counts, r.counts, at);
  state.last ??= r.last[0] ?? null;
  tell();
}

const listen = (f: () => void) => {
  told.add(f);
  return () => void told.delete(f);
};
// useReads draws anew with each read, and gives the state as it is.
export function useReads(): Readonly<State> {
  useSyncExternalStore(listen, () => version);
  return state;
}
