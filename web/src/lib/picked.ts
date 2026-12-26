// What is picked in a list that comes from the server a page at a time. Each is kept as it was read, so that what is on
// another page is known too: whether it has a rack, its version, its name in the question before it is deleted.
type Thing = { id: number };
export type Picked<T extends Thing> = ReadonlyMap<number, T>;

// toggled picks one, or takes it out again.
export function toggled<T extends Thing>(picked: Picked<T>, one: T): Picked<T> {
  const n = new Map(picked);
  if (!n.delete(one.id)) n.set(one.id, one);
  return n;
}

// allOf is whether all of a page are picked: what the box at its head shows and turns round.
export const allOf = <T extends Thing>(picked: Picked<T>, page: T[]): boolean => page.length > 0 && page.every((x) => picked.has(x.id));

// pageToggled picks a page whole, or takes it out; what is picked on the others stays.
export function pageToggled<T extends Thing>(picked: Picked<T>, page: T[]): Picked<T> {
  const n = new Map(picked);
  const all = allOf(picked, page);
  for (const x of page) if (all) n.delete(x.id);
  else n.set(x.id, x);
  return n;
}

// keptIn leaves what is in a list still, as it is there now: one that was deleted or that the filters leave out by now would
// have the change of all refused.
export function keptIn<T extends Thing>(picked: Picked<T>, list: T[]): Picked<T> {
  return new Map(list.filter((x) => picked.has(x.id)).map((x) => [x.id, x]));
}

// settled is what is picked once a page was read again. All of it on that page, the page says what is left. With some on
// other pages it stays, brought up to date with what the page has. wasHere is what the same page had when it was read before,
// and nothing when another page was in sight then. ask is set where the list is shorter than it was, so that
// one of those can be gone, and only the whole list says which.
export function settled<T extends Thing>(picked: Picked<T>, page: T[], shorter: boolean, wasHere: ReadonlySet<number>): { picked: Picked<T>; ask: boolean } {
  if (picked.size === 0) return { picked, ask: false };
  const here = new Map(page.map((x) => [x.id, x]));
  const away = [...picked.keys()].some((id) => !here.has(id) && !wasHere.has(id));
  if (!away) {
    const n = keptIn(picked, page);
    return { picked: same(n, picked) ? picked : n, ask: false };
  }
  const n = new Map([...picked].map(([id, x]) => [id, here.get(id) ?? x]));
  return { picked: same(n, picked) ? picked : n, ask: shorter };
}

const same = <T extends Thing>(a: Picked<T>, b: Picked<T>) => a.size === b.size && [...a].every(([id, x]) => b.get(id) === x);
