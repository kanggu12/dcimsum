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

// fresh is which of the critical issues have come since the last look: none at the first, or all there is would be news.
export function fresh(was: ReadonlySet<number> | null, now: readonly { id: number }[]): number[] {
  return was ? now.filter((i) => !was.has(i.id)).map((i) => i.id) : [];
}
