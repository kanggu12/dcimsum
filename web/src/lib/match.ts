import { useCallback, useMemo, useSyncExternalStore } from "react";

// useWindow is what of says for a window so wide and so high, drawn anew only where it says something else: a number or a
// word, and not for every pixel a window is made wider by.
export function useWindow<T extends string | number | boolean>(of: (size: { w: number; h: number }) => T): T {
  return useSyncExternalStore(resized, () => of({ w: window.innerWidth, h: window.innerHeight }));
}
const resized = (told: () => void) => {
  window.addEventListener("resize", told);
  return () => window.removeEventListener("resize", told);
};

// useMatch is whether the window answers a media query now. It is asked while the page is drawn, for the first time as for
// another query than the last, so that nothing is drawn twice; and a change is drawn with the frame that has the new
// width, as what the styles change is.
export function useMatch(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query]);
  const watch = useCallback(
    (told: () => void) => {
      media.addEventListener("change", told);
      return () => media.removeEventListener("change", told);
    },
    [media],
  );
  return useSyncExternalStore(watch, () => media.matches);
}
