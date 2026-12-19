// How high one unit of a rack is drawn on the rack's page: as high as lets the whole rack stand in
// the window, so that its foot, where the heavy machines are, is seen without scrolling. On a
// narrow window, where the faces stand over each other and are pressed with a finger, a fixed one.
import { useEffect, useState } from "react";

// What stands over the drawing on the page and under it, in pixels: the header bar, the page's
// head, the row of views, the names of the faces.
const REST = 246;
const [LEAST, MOST, FINGER] = [16, 26, 22];

export const unitFor = (window: { w: number; h: number }, units: number): number =>
  window.w < 1024 ? FINGER : Math.max(LEAST, Math.min(MOST, Math.floor((window.h - REST) / Math.max(1, units))));

export function useUnit(units: number): number {
  const now = () => unitFor({ w: window.innerWidth, h: window.innerHeight }, units);
  const [, again] = useState(0);
  useEffect(() => {
    const see = () => again((n) => n + 1);
    window.addEventListener("resize", see);
    return () => window.removeEventListener("resize", see);
  }, []);
  return now();
}
