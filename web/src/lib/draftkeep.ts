// A drawing not saved yet, kept in this browser: a session that ended, a tab closed by mistake or
// a browser that crashed takes an hour of drawing with it otherwise. Kept for each person and
// room, as two people may share a browser; gone once it is saved or discarded.
import { blank, countOf, type Draft } from "./draft";
import { forget, keep, recall } from "./keep";

export type Kept = { at: string; draft: Draft };

const keyOf = (user: number, room: number) => `plan.draft.${user}.${room}`;

// readKept is the drawing left behind, or null: also for what is not one, as a drawing kept by
// another version may not be.
export function readKept(user: number, room: number): Kept | null {
  try {
    const k = JSON.parse(recall(keyOf(user, room)) ?? "null") as Partial<Kept> | null;
    const d = k?.draft;
    if (!k?.at || !d || typeof d.edits !== "object" || typeof d.added !== "object" || typeof d.gone !== "object" || !countOf(d)) return null;
    return { at: k.at, draft: { ...blank, edits: d.edits, added: d.added, gone: d.gone } };
  } catch {
    return null;
  }
}

export function keepDraft(user: number, room: number, draft: Draft, at: Date): void {
  if (countOf(draft)) keep(keyOf(user, room), JSON.stringify({ at: at.toISOString(), draft } satisfies Kept));
  else forget(keyOf(user, room));
}

// lowest is the lowest number a thing drawn in it goes by, so that what is drawn next goes on
// from there.
export const lowest = (d: Draft): number => Math.min(0, ...Object.keys(d.added).map((k) => Number(k.split(":")[1]) || 0));
