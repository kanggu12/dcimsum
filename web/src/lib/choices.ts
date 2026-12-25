// The values of a field to choose from, as its form holds them: was is the name that one has on the server, empty for a
// new one.
export type Pick = { id: number; was: string; name: string };

// mergePicks puts what a person did to the values on top of what somebody else saved meanwhile: a value that one of the
// two renamed, added or took away is so after both. As one list, the last to save took back what the other had done, and
// with a value the devices that had it. The server says what the values are now and not what they were called, so one
// that somebody else renamed is another one here.
export function mergePicks(start: Pick[], mine: Pick[], current: Pick[]): Pick[] {
  const had = new Set(start.map((p) => p.was));
  const now = new Map(mine.filter((p) => p.was).map((p) => [p.was, p]));
  const there = new Set(current.map((p) => p.was));
  const names = new Set<string>();
  const once = (p: Pick) => {
    const name = p.name.trim().toLowerCase();
    if (!name || names.has(name)) return false;
    names.add(name);
    return true;
  };
  // Theirs, with my names, and without those that I took away.
  const kept = current.flatMap((p) => (!had.has(p.was) ? [p] : now.has(p.was) ? [now.get(p.was)!] : []));
  // In my order if I changed that, with what I do not know of after the one that it stands behind.
  const order = (list: Pick[]) => list.filter((p) => p.was && had.has(p.was)).map((p) => p.was).join("\n");
  if (order(mine) !== order(start.filter((p) => now.has(p.was)))) {
    const after = new Map<string, Pick[]>();
    let last = "";
    for (const p of kept) {
      if (had.has(p.was)) last = p.was;
      else after.set(last, [...(after.get(last) ?? []), p]);
    }
    kept.splice(0, kept.length, ...(after.get("") ?? []), ...mine.filter((p) => p.was && there.has(p.was)).flatMap((p) => [p, ...(after.get(p.was) ?? [])]));
  }
  // What I added, and what I gave a new name that is not there any more: a value of its own then.
  const added = mine.filter((p) => !p.was || (!there.has(p.was) && p.name.trim() !== p.was)).map((p) => (p.was ? { ...p, was: "" } : p));
  return [...kept, ...added].filter(once);
}
