// Pictures of a text that are being sent. A form with one of them is not saved and not closed without a word until it is there:
// what is stored is the text, which has the picture only then.
import { useSyncExternalStore } from "react";

const now = new Set<object>();
const told = new Set<() => void>();
const tell = () => told.forEach((f) => f());

// sends is told of one that begins, and is given what says that it ended.
export function sends(): () => void {
  const one = {};
  now.add(one);
  tell();
  return () => {
    if (now.delete(one)) tell();
  };
}

const listen = (f: () => void) => {
  told.add(f);
  return () => void told.delete(f);
};

// useSending is whether any is on its way. One form is open at a time, so it is one of that form.
export const useSending = (): boolean => useSyncExternalStore(listen, () => now.size > 0);
