// How high one unit of a rack is drawn on the rack's page: as high as lets the whole rack stand in
// the window, so that its foot, where the heavy machines are, is seen without scrolling. On a
// narrow window, where the faces stand over each other and are pressed with a finger, a fixed one.
import { useSyncExternalStore } from "react";

// What stands over the drawing on the page and under it, in pixels: the header bar, the page's
// head, the row of views, the names of the faces.
const REST = 246;
const [LEAST, MOST, FINGER] = [16, 26, 22];

export const unitFor = (window: { w: number; h: number }, units: number): number =>
  window.w < 1024 ? FINGER : Math.max(LEAST, Math.min(MOST, Math.floor((window.h - REST) / Math.max(1, units))));

// What stands over the drawing in a sheet that gives devices a place, and under it: the header bar,
// the sheet's title, the ways of adding, the rack's name, and the foot with the buttons.
const SHEET = 304;

// sheetUnitFor is how high a unit is there: the lowest units are where new devices go first, and
// under the fold of a small laptop's window they were not seen. On a phone, where the rack comes
// after the fields and is scrolled to, as high as the window of a desk would have it. Never so low that
// the names of the devices are cut: a tall rack in a low window is scrolled for a little.
export const sheetUnitFor = (window: { w: number; h: number }, units: number): number => {
  const room = window.w < 640 ? 588 : Math.min(588, window.h - SHEET);
  return Math.max(12, Math.min(18, Math.floor(room / Math.max(1, units))));
};

export const useUnit = (units: number): number => useWindow(unitFor, units);
export const useSheetUnit = (units: number): number => useWindow(sheetUnitFor, units);

function useWindow(of: (window: { w: number; h: number }, units: number) => number, units: number): number {
  // Drawn anew only where it comes to another height, and not for every pixel a window is made wider by.
  return useSyncExternalStore(resized, () => of({ w: window.innerWidth, h: window.innerHeight }, units));
}
const resized = (told: () => void) => {
  window.addEventListener("resize", told);
  return () => window.removeEventListener("resize", told);
};
