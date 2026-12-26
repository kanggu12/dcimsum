// Whether anything moves on these pages, in one place: as the system asks for it, or as was picked in this browser
// (the account's menu). A screen in a server room and the desk of the same person can want it otherwise, so it is not
// kept with the account. The styles go by html[data-calm], and what a script moves asks calm().
import { useSyncExternalStore } from "react";
import { forget, keep, recall } from "./keep";

export type Motion = "" | "on" | "off";

const system = () => window.matchMedia("(prefers-reduced-motion: reduce)");

export function pickedMotion(): Motion {
  const v = recall("motion");
  return v === "on" || v === "off" ? v : "";
}

// calmBy is whether nothing moves, by what was picked and what the system asks for.
export const calmBy = (picked: Motion, asks: boolean) => picked === "off" || (picked === "" && asks);

// calm is whether nothing moves now.
export const calm = () => document.documentElement.dataset.calm !== undefined;

const told = new Set<() => void>();
function apply() {
  const now = calmBy(pickedMotion(), system().matches);
  // Only where it is another: every element is styled anew for it.
  if (now !== calm()) {
    if (now) document.documentElement.dataset.calm = "";
    else delete document.documentElement.dataset.calm;
  }
  told.forEach((f) => f());
}

// watchMotion follows the system, and what is picked in another tab. public/theme.js has set the page up before it was
// drawn.
export function watchMotion() {
  apply();
  system().addEventListener("change", apply);
  window.addEventListener("storage", (e) => (e.key === null || e.key === "dcimsum.motion") && apply());
}

export function pickMotion(m: Motion) {
  if (m) keep("motion", m);
  else forget("motion");
  apply();
}

const listen = (f: () => void) => {
  told.add(f);
  return () => void told.delete(f);
};
export const usePickedMotion = () => useSyncExternalStore(listen, pickedMotion);
export const useCalm = () => useSyncExternalStore(listen, calm);
