// What is critical and nobody has said they know of breathes: slowly brighter and dim again, until somebody does. Five on
// a page at the most, shared out among the drawings and lists that have any, in the order they stand in: more than that
// is a field of lights, and says nothing any more.
import { useEffect, useId, useMemo, useSyncExternalStore } from "react";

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
