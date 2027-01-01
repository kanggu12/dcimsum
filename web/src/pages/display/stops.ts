// What the screen on the wall shows, one after the other: how things are now with the room in the middle, every rack, the
// operating systems, and the power.
export const scenes = ["all", "racks", "monitor", "power"] as const;
export type Scene = (typeof scenes)[number];

// How long each is shown before the next, in seconds; 0 stays with the one that was picked.
export const turns = [0, 15, 30, 60] as const;
export type Turn = (typeof turns)[number];

export function stopsOf(has: { racks: boolean; monitor: boolean; power: boolean }): Scene[] {
  return scenes.filter((s) => s === "all" || has[s]);
}

// where is the place of a view among them: one that is not there has the first in its place. Which one it is goes by its name,
// as one that comes would push the others on.
export const where = (stops: readonly Scene[], s: Scene): number => Math.max(0, stops.indexOf(s));

// after is which comes after the one at i, and in how many seconds; none where the screen stays.
export const after = (stops: readonly Scene[], i: number, every: Turn): { next: number; in: number } | null => (every && stops.length > 1 ? { next: (i + 1) % stops.length, in: every } : null);

// step is the view before or after the one at i, for the keys.
export const step = (stops: readonly Scene[], i: number, by: 1 | -1): number => (i + by + stops.length) % stops.length;

// Look is what a look at the critical issues has seen: which there were in all
// this time, whether that was all of them, and when the newest came.
type Critical = { id: number; opened_at: string };
export type Look = { ids: ReadonlySet<number>; all: boolean; newest: string };

// eased are those that are a warning by now: critical once more, they are news again.
export function lookOf(was: Look | null, now: readonly Critical[], all: boolean, eased: readonly { id: number }[] = []): Look {
  const less = new Set(eased.map((i) => i.id));
  return { ids: new Set([...[...(was?.ids ?? [])].filter((id) => !less.has(id)), ...now.map((i) => i.id)]), all, newest: now.reduce((a, i) => (i.opened_at > a ? i.opened_at : a), was?.newest ?? "") };
}

// fresh is which of them have come since the last look: none at the first, or all there is would be news. Where there were more
// than were asked for, one that moves up as another is acknowledged has been there all along.
export function fresh(was: Look | null, now: readonly Critical[]): number[] {
  return was ? now.filter((i) => !was.ids.has(i.id) && (was.all || i.opened_at > was.newest)).map((i) => i.id) : [];
}
