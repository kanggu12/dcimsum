import { createContext, useCallback, useContext, useMemo, useSyncExternalStore } from "react";

// useWindow is what of says for a window so wide and so high, drawn anew only where it says something else: a number or a
// word, and not for every pixel a window is made wider by.
export function useWindow<T extends string | number | boolean>(of: (size: { w: number; h: number }) => T): T {
  return useSyncExternalStore(resized, () => of({ w: window.innerWidth, h: window.innerHeight }));
}
const resized = (told: () => void) => {
  window.addEventListener("resize", told);
  return () => window.removeEventListener("resize", told);
};

// Those that ask a media query, told of a new width at once and again once the page is laid out by it: Safari counts the
// window without its scroll bar, and at first the way it was.
const asking = new Set<() => void>();
let later: ReturnType<typeof setTimeout> | undefined;
const all = () => asking.forEach((told) => told());
const ask = () => {
  all();
  requestAnimationFrame(all);
  clearTimeout(later);
  later = setTimeout(all, 100);
};

// LOW is the window of a small laptop, or one that is not opened to its full height: what stands over a list is lower there.
// The styles have the same as low:.
export const LOW = "(min-width: 1024px) and (max-height: 760px)";

// useMatch is whether the window answers a media query now. It is asked while the page is drawn, for the first time as for
// another query than the last, so that nothing is drawn twice; and a change is drawn with the frame that has the new
// width, as what the styles change is. The query is asked anew each time, and as the window changes too: Safari does not
// always tell one that was asked before that its answer is another, on a page that is longer than its window.
export function useMatch(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query]);
  const watch = useCallback(
    (told: () => void) => {
      media.addEventListener("change", told);
      asking.add(told);
      if (asking.size === 1) window.addEventListener("resize", ask);
      return () => {
        media.removeEventListener("change", told);
        asking.delete(told);
        if (!asking.size) window.removeEventListener("resize", ask);
      };
    },
    [media],
  );
  return useSyncExternalStore(watch, () => window.matchMedia(query).matches);
}

// AsWide is set over what is laid out as in a wide window whatever the width of this one: a display draws all of it so, and
// makes it smaller.
export const AsWide = createContext(false);

// useBeside is whether two charts stand beside each other, and not one under the other. The styles have the same as lg:.
export function useBeside() {
  const wide = useMatch("(min-width: 1024px)");
  return useContext(AsWide) || wide;
}
