// The steps of the first run after the server's setup is done: the first room, the account to
// collect with, and what was made. They are the browser's own, as the pages do all of it too and
// each may be passed over. Which one is open is kept in the tab's session storage: held in the
// page alone, any new read of the server's state (the network back after a minute, a reload) took
// the app past them without a word.
import { useSyncExternalStore } from "react";

// start is how to begin once more, for someone who went back from the first room to choose otherwise.
export const REST = ["start", "room", "collect", "ready"] as const;
export type Rest = (typeof REST)[number];
// How the installation was begun: with a room to draw, or with a file to take in.
export type Begun = "new" | "file";

const KEY = "dcimsum.setup";
const watchers = new Set<() => void>();
// Held here too, for a browser that keeps nothing: there the steps last until a reload.
let held = "";

const read = () => {
  try {
    return sessionStorage.getItem(KEY) ?? held;
  } catch {
    return held;
  }
};

export function setRest(step: Rest | null, begun: Begun = "new") {
  held = step ? `${step} ${begun}` : "";
  try {
    if (step) sessionStorage.setItem(KEY, held);
    else sessionStorage.removeItem(KEY);
  } catch {
    // Nothing is kept in this browser.
  }
  for (const f of watchers) f();
}

// useRest is the step that is open, or null once the app is.
export function useRest(): { step: Rest; begun: Begun } | null {
  const kept = useSyncExternalStore((f) => {
    watchers.add(f);
    return () => watchers.delete(f);
  }, read);
  const [step, begun] = kept.split(" ");
  return REST.includes(step as Rest) ? { step: step as Rest, begun: begun === "file" ? "file" : "new" } : null;
}
