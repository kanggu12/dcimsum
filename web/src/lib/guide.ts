// What is left to set up, for the guide on the dashboard. Pure, with a test.

export const keys = ["racks", "accounts", "devices", "collect", "place", "cables", "power", "alerts"] as const;
export type Key = (typeof keys)[number];
export type How = "done" | "passed" | "ahead";

// There is what an installation has: how many of each.
export type There = { racks: number; accounts: number; devices: number; collected: number; unplaced: number; cables: number; sources: number; channels: number };

// The steps that the guide had before it went on to places, cables and power.
const FIRST: readonly Key[] = ["racks", "accounts", "devices", "collect", "alerts"];

export type Guided = { steps: { key: Key; how: How }[]; now: Key; done: number; first: boolean };

// guideOf is the steps with how each stands and the one that is next, or null once none is left. first is whether one of the
// first steps is still to do. An installation that had those done when it was first looked at is not asked for the others:
// begun is whether the guide was seen in it before.
export function guideOf(o: There, passed: readonly string[], begun: boolean): Guided | null {
  const done: Record<Key, boolean> = {
    racks: o.racks > 0,
    accounts: o.accounts > 0,
    devices: o.devices > 0,
    collect: o.collected > 0,
    place: o.devices > 0 && o.unplaced === 0,
    cables: o.cables > 0,
    power: o.sources > 0,
    alerts: o.channels > 0,
  };
  const steps = keys.map((key) => ({ key, how: (done[key] ? "done" : passed.includes(key) ? "passed" : "ahead") as How }));
  const next = steps.find((s) => s.how === "ahead");
  const first = FIRST.some((k) => !done[k]);
  if (!next || (!first && !begun)) return null;
  return { steps, now: next.key, done: steps.filter((s) => s.how === "done").length, first };
}
