import { useCallback, useMemo, useSyncExternalStore } from "react";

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
