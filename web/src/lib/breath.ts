// What is critical and nobody has said they know of breathes: slowly brighter and dim again, until somebody does. Five on
// a page at the most, shared out among the drawings and lists that have any, in the order they stand in: more than that
// is a field of lights, and says nothing any more.
import { useEffect, useId, useMemo, useSyncExternalStore } from "react";
import { BEATS, onBeat, slow } from "./beat";

const MOST = 5;
type Claim = { want: number; rank: number };
const claims = new Map<string, Claim>();
const told = new Set<() => void>();

// shared is how many each of the claims gets: those of the lowest rank first.
export function shared(all: ReadonlyMap<string, Claim>, most = MOST): Map<string, number> {
  let left = most;
  return new Map(
    [...all]
      .sort(([, a], [, b]) => a.rank - b.rank)
      .map(([id, c]) => {
        const n = Math.min(left, c.want);
        left -= n;
        return [id, n];
      }),
  );
}

// How long a breath is, in seconds.
const BREATH = 2.8;
// Each begins from nothing: at the foot of a breath, once what it is on is there.
const breathing = new Map<HTMLElement, { on: boolean; ready?: () => boolean }>();
let off: (() => void) | undefined;
const breathe = (beat: number | null) => {
  // How far out it is, 0 to 1, for all of them alike. --breathes is what the styles go by.
  const now = beat === null ? 0 : 0.5 - 0.5 * Math.cos((2 * Math.PI * beat) / BEATS / BREATH);
  breathing.forEach((b, el) => {
    // With beats left out the foot of a breath may never be among those that are drawn.
    b.on ||= (now < 0.03 || slow()) && (b.ready?.() ?? true);
    el.style.setProperty("--breathes", b.on ? now.toFixed(2) : "0");
  });
};
// breathes is for the ref of an element that does. ready is whether what it is on is there yet.
export function breathes(el: HTMLElement | null, ready?: () => boolean) {
  if (!el) return;
  breathing.set(el, { on: false, ready });
  off ??= onBeat(breathe);
  return () => {
    breathing.delete(el);
    el.style.removeProperty("--breathes");
    if (breathing.size) return;
    off?.();
    off = undefined;
  };
}

const listen = (f: () => void) => {
  told.add(f);
  return () => void told.delete(f);
};

// useBreath is which of the ids breathe. rank is the place of the drawing or list on the page: 0 the first.
export function useBreath<T>(ids: readonly T[], rank = 0): ReadonlySet<T> {
  const me = useId();
  const want = Math.min(MOST, ids.length);
  useEffect(() => {
    claims.set(me, { want, rank });
    told.forEach((f) => f());
    return () => {
      claims.delete(me);
      told.forEach((f) => f());
    };
  }, [me, want, rank]);
  const n = useSyncExternalStore(listen, () => shared(claims).get(me) ?? 0);
  const of = ids.slice(0, n).join();
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the same ids in a new list are the same
  return useMemo(() => new Set(ids.slice(0, n)), [of]);
}
