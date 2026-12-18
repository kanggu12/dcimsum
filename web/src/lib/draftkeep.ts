// A drawing not saved yet, kept in this browser: a session that ended, a tab closed by mistake or
// a browser that crashed takes an hour of drawing with it otherwise.
//
// Each open editor keeps a copy of its own, named by the person, the room and a word of the tab:
// with one copy for all tabs, a tab wrote over another's, and took it away when its own was saved.
// A copy whose tab is still open is not offered in another one, where both would save it. A copy
// says which room it is of by when the room was made, and which things by when they were: another
// installation at the same address, or one put back from a backup, gives the same numbers to
// other racks.
import type { S } from "../api/client";
import { blank, countOf, keyFor, type Draft } from "./draft";
import { forget, keep, recall, recalled } from "./keep";

export type Kept = { name: string; at: string; born: Readonly<Record<string, string>>; draft: Draft };

// A copy nobody came back to for this long is let go of.
const DAYS = 30;

const prefixOf = (user: number, room: number) => `plan.draft.${user}.${room}.`;

// nameCopy is the name of a new editor's copy. Not randomUUID: a browser has that only over HTTPS.
export const nameCopy = (user: number, room: number) => prefixOf(user, room) + Math.random().toString(36).slice(2);

// readKept is the copies left behind for a room, the latest first. What is not one (kept by
// another version), or is of another room of the same number, is let go of.
export function readKept(user: number, room: S["Room"], now: Date): Kept[] {
  const out: Kept[] = [];
  // All copies are looked at, as nobody opens a deleted room again to let go of its own.
  for (const name of recalled("plan.draft.")) {
    try {
      const k = JSON.parse(recall(name) ?? "null") as (Partial<Kept> & { room?: string }) | null;
      const d = k?.draft;
      const age = now.getTime() - Date.parse(k?.at ?? "");
      if (!k?.at || !d || !k.born || !(age < DAYS * 86_400_000)) throw new Error("not a copy, or an old one");
      if (!name.startsWith(prefixOf(user, room.id))) continue;
      if (k.room !== room.created_at) throw new Error("of another room");
      const draft = { ...blank, edits: { ...d.edits }, added: { ...d.added }, gone: { ...d.gone } };
      if (!countOf(draft)) throw new Error("nothing in it");
      out.push({ name, at: k.at, born: k.born, draft });
    } catch {
      forget(name);
    }
  }
  return out.sort((a, b) => b.at.localeCompare(a.at));
}

// bornOf is when each stored thing was made, by its key.
export function bornOf(racks: S["Rack"][], objects: S["RoomObject"][]): Map<string, string> {
  return new Map([...racks.map((r) => [keyFor("rack", r.id), r.created_at] as const), ...objects.map((o) => [keyFor("room_object", o.id), o.created_at] as const)]);
}

// keepCopy keeps a drawing under an editor's own name, or lets go of it once nothing in it is left
// to save.
export function keepCopy(name: string, room: S["Room"], born: ReadonlyMap<string, string>, draft: Draft, at: Date): void {
  if (!countOf(draft)) return forget(name);
  const of = Object.fromEntries([...Object.keys(draft.edits), ...Object.keys(draft.gone)].map((k) => [k, born.get(k) ?? ""]));
  keep(name, JSON.stringify({ at: at.toISOString(), room: room.created_at, born: of, draft }));
}

export const dropCopy = forget;

// hasCopy is whether a copy is still kept: gone without its editor, another tab has taken it up.
export const hasCopy = (name: string) => recall(name) !== null;

// sameThings is a kept drawing without its changes of things that are others by now.
export function sameThings(k: Kept, born: ReadonlyMap<string, string>): Draft {
  const own = <T>(r: Readonly<Record<string, T>>) => Object.fromEntries(Object.entries(r).filter(([key]) => k.born[key] !== undefined && k.born[key] === born.get(key)));
  return { edits: own(k.draft.edits), added: k.draft.added, gone: own(k.draft.gone) };
}

// lowest is the lowest number a thing drawn in it goes by, so that what is drawn next goes on
// from there.
export const lowest = (d: Draft): number => Object.keys(d.added).reduce((low, k) => Math.min(low, Number(k.split(":")[1]) || 0), 0);

// Tabs ask each other which copies are open, and an editor answers for its own.
const channel = "dcimsum.plan";
export function answerFor(name: string): () => void {
  if (typeof BroadcastChannel === "undefined") return () => {};
  const ch = new BroadcastChannel(channel);
  ch.onmessage = (e) => {
    if (e.data === "who") ch.postMessage({ open: name });
  };
  return () => ch.close();
}
export async function openElsewhere(wait = 300): Promise<Set<string>> {
  const open = new Set<string>();
  if (typeof BroadcastChannel === "undefined") return open;
  const ch = new BroadcastChannel(channel);
  ch.onmessage = (e) => {
    if (e.data?.open) open.add(String(e.data.open));
  };
  ch.postMessage("who");
  await new Promise((done) => setTimeout(done, wait));
  ch.close();
  return open;
}
