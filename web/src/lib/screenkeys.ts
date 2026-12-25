// The keys a phone draws on its screen. Where they make the window smaller (Android, as index.html asks for it) there is
// nothing to do; where they lie over it (iOS), what stands at the foot of the window is under them: the button that
// saves a sheet. --keys is how much of the foot they cover.
import { useEffect } from "react";

// Less than this is a bar of the browser's that comes and goes, not a set of keys.
const LEAST = 80;

export function covered(window_: { innerHeight: number }, seen: { height: number; offsetTop: number; scale: number }): number {
  // A page that was made larger with two fingers shows a part of itself, and has no keys over it.
  if (seen.scale > 1.01) return 0;
  const under = Math.round(window_.innerHeight - seen.offsetTop - seen.height);
  return under >= LEAST ? under : 0;
}

export function useScreenKeys() {
  useEffect(() => {
    const seen = window.visualViewport;
    if (!seen) return;
    const root = document.documentElement.style;
    const tell = () => {
      const n = covered(window, seen);
      if (n) root.setProperty("--keys", `${n}px`);
      else root.removeProperty("--keys");
    };
    tell();
    seen.addEventListener("resize", tell);
    seen.addEventListener("scroll", tell);
    return () => {
      seen.removeEventListener("resize", tell);
      seen.removeEventListener("scroll", tell);
      root.removeProperty("--keys");
    };
  }, []);
}
