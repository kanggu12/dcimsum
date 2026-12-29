// The steps of the first run after the server's setup is done: the first room, its power, the account to
// collect with, the devices, and what was made. They are the browser's own, as the pages do all of it too and
// each may be passed over. Which one is open is kept in the tab's session storage: held in the
// page alone, any new read of the server's state (the network back after a minute, a reload) took
// the app past them without a word.
import { useMemo, useSyncExternalStore } from "react";

// start is how to begin once more, for someone who went back from the first room to choose otherwise.
export const REST = ["start", "room", "power", "collect", "find", "ready"] as const;
export type Rest = (typeof REST)[number];
// How the installation was begun: with a room to draw, or with a file to take in.
export type Begun = "new" | "file";
export type Step = "admin" | "install" | Rest;

// The steps of each way to begin. The first three are the server's (internal/api/setup.go). What there is to do follows
// from the way: the example has its rooms and its accounts, and a file brings its rooms and its devices along.
export const steps: Record<Begun | "example", Step[]> = {
  new: ["admin", "install", "start", "room", "power", "collect", "find", "ready"],
  file: ["admin", "install", "start", "collect", "ready"],
  example: ["admin", "install", "start"],
};

// Stand is where the wizard is: the step that is open, the furthest that was, and those passed over.
export type Stand = { step: Rest; begun: Begun; far: Rest; passed: Rest[] };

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

const isRest = (s: string | undefined): s is Rest => REST.includes(s as Rest);

// standOf reads what was kept: its words, apart by spaces.
export function standOf(kept: string): Stand | null {
  const [step, begun, far, passed] = kept.split(" ");
  if (!isRest(step)) return null;
  return { step, begun: begun === "file" ? "file" : "new", far: isRest(far) ? far : step, passed: (passed ?? "").split(",").filter(isRest) };
}

function write(s: Stand | null) {
  held = s ? [s.step, s.begun, s.far, s.passed.join(",")].join(" ").trim() : "";
  try {
    if (s) sessionStorage.setItem(KEY, held);
    else sessionStorage.removeItem(KEY);
  } catch {
    // Nothing is kept in this browser.
  }
  for (const f of watchers) f();
}

const further = (a: Rest, b: Rest) => (REST.indexOf(a) > REST.indexOf(b) ? a : b);

// Another way to begin has other steps: what was reached and passed over by the first one says nothing of it.
export const begin = (begun: Begun) => write(moved({ step: "start", begun, far: "start", passed: [] }, "on"));
export const goTo = (step: Rest, begun: Begun = "new") => {
  const s = standOf(read());
  write(s ? { ...s, step, far: further(s.far, step) } : { step, begun, far: step, passed: [] });
};
export const leave = () => write(null);

// moved is one step on or back from where it stands; passing over a step marks it, and doing it takes the mark away. The room
// passed over takes its power with it: there are no racks to feed.
export function moved(s: Stand, how: "on" | "over" | "back"): Stand {
  const others = s.passed.filter((p) => p !== s.step);
  const mark: Rest[] = s.step === "room" ? ["room", "power"] : [s.step];
  const passed = how === "back" ? s.passed : how === "over" ? [...others.filter((p) => !mark.includes(p)), ...mark] : others;
  const list = steps[s.begun].filter((x) => x === s.step || x !== "power" || !passed.includes("room"));
  const to = list[Math.min(list.length - 1, list.indexOf(s.step) + (how === "back" ? -1 : 1))];
  const step = isRest(to) ? to : s.step;
  return { ...s, step, far: further(s.far, step), passed };
}
// settled is that a step was done or passed over that is not the open one any more: what was saved there ended after the
// person had gone to another. It is marked, and the one that is open stays open.
export function settled(s: Stand, step: Rest, how: "on" | "over"): Stand {
  return { ...s, passed: moved({ ...s, step }, how).passed };
}

// move takes the wizard on from a step, back from it or past it.
export const move = (how: "on" | "over" | "back", from: Rest) => {
  const s = standOf(read());
  if (!s) return;
  if (s.step === from) write(moved(s, how));
  else if (how !== "back") write(settled(s, from, how));
};

// useRest is where the wizard is after the server's part, or null once the app is open.
export function useRest(): Stand | null {
  const kept = useSyncExternalStore((f) => {
    watchers.add(f);
    return () => watchers.delete(f);
  }, read);
  return useMemo(() => standOf(kept), [kept]);
}
