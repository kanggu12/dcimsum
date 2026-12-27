// What the screen on the wall shows, one after the other: all of it at a glance, each room as it stands, the operating
// systems, and the power.
export const scenes = ["all", "rooms", "monitor", "power"] as const;
export type Scene = (typeof scenes)[number];
export type Stop = { scene: Scene; room?: number };

// How long each is shown before the next, in seconds; 0 stays with the one that was picked.
export const turns = [0, 15, 30, 60] as const;
export type Turn = (typeof turns)[number];
// The rooms go round by themselves also where the screen stays with them, as one alone would hide the others.
export const ROOMS = 20;

export function stopsOf(has: { rooms: number[]; monitor: boolean; power: boolean }): Stop[] {
  return [{ scene: "all" }, ...has.rooms.map((room) => ({ scene: "rooms" as const, room })), ...(has.monitor ? [{ scene: "monitor" as const }] : []), ...(has.power ? [{ scene: "power" as const }] : [])];
}

// where is the place of a view among them: a room that is gone has the first of them in its place, and a view that is not there
// the whole. Which one it is goes by its name, as a room that comes would push the others on.
export function where(stops: readonly Stop[], s: Stop): number {
  const i = stops.findIndex((x) => x.scene === s.scene && x.room === s.room);
  return i >= 0 ? i : Math.max(0, stops.findIndex((x) => x.scene === s.scene));
}

// after is which comes after the one at i, and in how many seconds; none where the screen stays.
export function after(stops: readonly Stop[], i: number, every: Turn): { next: number; in: number } | null {
  if (every) return stops.length > 1 ? { next: (i + 1) % stops.length, in: every } : null;
  const now = stops[i];
  const same = stops.flatMap((s, k) => (s.scene === now?.scene ? [k] : []));
  return same.length > 1 ? { next: same[(same.indexOf(i) + 1) % same.length]!, in: ROOMS } : null;
}

// step is the scene before or after the one at i, for the keys: all rooms are one.
export function step(stops: readonly Stop[], i: number, by: 1 | -1): number {
  const firsts = stops.flatMap((s, k) => (k === 0 || stops[k - 1]!.scene !== s.scene ? [k] : []));
  const at = firsts.findLastIndex((k) => k <= i);
  return firsts[(at + by + firsts.length) % firsts.length]!;
}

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
