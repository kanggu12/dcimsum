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
  // The newest, and when it was, by the clock here.
  last: { id: number; name?: string; at: number } | null;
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
  // What is older than the minute goes, once in a step: of twenty thousand it is a walk, and a hundred come in a second.
  if (!counts.has(step)) {
    for (const s of counts.keys()) if (s <= step - STEPS) counts.delete(s);
    for (const [d, s] of of) if (s <= step - STEPS) of.delete(d);
  }
  const was = of.get(id);
  if (was !== undefined && counts.has(was)) counts.set(was, Math.max(0, counts.get(was)! - 1));
  of.set(id, step);
  counts.set(step, (counts.get(step) ?? 0) + 1);
}

// before puts the server's minute, which it gave at a time, in the place of what was heard here until then: its steps do
// not begin where those here do, and a read of both was counted in two that are next to each other.
export function before(counts: Map<number, number>, given: readonly number[], at: number) {
  const end = stepOf(at);
  given.forEach((n, i) => {
    counts.set(end - (given.length - 1 - i), n);
  });
}

// newest is the one that was read last: of what was heard here, and of what the server gave at a time. When that was is
// told by its own clock, which may be another than the one here, so it is by how long before its answer. What was heard
// here goes with its minute where the server names none: a tab that nobody saw for hours has one from then.
export function newest(heard: State["last"], given: S["Reads"], at: number): State["last"] {
  const top = given.last[0];
  if (!top) return heard && at - heard.at < STEP * STEPS ? heard : null;
  const when = at - Math.max(0, Date.parse(given.at) - Date.parse(top.at));
  return heard && heard.at > when ? heard : { id: top.id, name: top.name, at: when };
}

// minuteOf is the last steps up to one, the newest at the end.
export const minuteOf = (counts: Map<number, number>, step: number) => Array.from({ length: STEPS }, (_, i) => counts.get(step - STEPS + 1 + i) ?? 0);

// readNow is told of each device that was read.
export function readNow(id: number) {
  const at = Date.now();
  add(state.counts, state.of, id, stepOf(at));
  state.last = { id, at };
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
  state.last = newest(state.last, r, at);
  tell();
}

// forgetReads takes away what was read, as another person signs in who may not see all of it.
export function forgetReads() {
  given = undefined;
  state.counts.clear();
  state.of.clear();
  state.last = null;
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
// readsNow is the state as it is, for who does not draw it.
export const readsNow = (): Readonly<State> => state;
