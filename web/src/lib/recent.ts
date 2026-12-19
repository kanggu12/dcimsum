// The devices, racks and rooms this browser looked at last, for the search to offer before
// anything is typed: what one goes back to most is what one has just seen.
import { useEffect } from "react";
import { forget, keep, recall } from "./keep";

export type Seen = { kind: "device" | "rack" | "room"; id: number; name: string; where?: string };

const KEY = "recent";
const MOST = 8;

export function recent(): Seen[] {
  try {
    const list: unknown = JSON.parse(recall(KEY) ?? "[]");
    return Array.isArray(list) ? list.filter((s): s is Seen => !!s && typeof s === "object" && typeof s.id === "number" && typeof s.name === "string" && ["device", "rack", "room"].includes(s.kind)) : [];
  } catch {
    return [];
  }
}

// withSeen puts one at the head of the list, once, under the name it has now.
export const withSeen = (list: Seen[], s: Seen): Seen[] => [s, ...list.filter((x) => x.kind !== s.kind || x.id !== s.id)].slice(0, MOST);

// useSeen remembers what a page shows, once it is known what that is.
export function useSeen(s: Seen | null) {
  const { kind, id, name, where } = s ?? {};
  useEffect(() => {
    if (kind && id && name) keep(KEY, JSON.stringify(withSeen(recent(), { kind, id, name, where })));
  }, [kind, id, name, where]);
}

// useGone takes out one that turned out to be deleted: the search led to a page that says so.
export function useGone(kind: Seen["kind"], id: number, gone: boolean) {
  useEffect(() => {
    if (gone) keep(KEY, JSON.stringify(recent().filter((s) => s.kind !== kind || s.id !== id)));
  }, [kind, id, gone]);
}

// forgetSeen is for signing out: the next person at this browser sees nothing of it.
export const forgetSeen = () => forget(KEY);
