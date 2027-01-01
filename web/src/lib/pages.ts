type Page<T> = (offset: number, limit: number) => Promise<{ items: T[]; total: number }>;

// fetchAll reads a list that the server pages, every page of it: the first to learn the total,
// then the rest at once. A view that needs all of a room's devices asked for one page of 5000,
// and a hall of 7680 devices was drawn with 2680 of them missing: racks empty or half full.
// What a thing is known by is its id, or what the list says where its things have none of their own (key).
export async function fetchAll<T extends { id: number }>(page: Page<T>, limit: number): Promise<{ items: T[]; total: number }>;
export async function fetchAll<T>(page: Page<T>, limit: number, key: (it: T) => string): Promise<{ items: T[]; total: number }>;
export async function fetchAll<T>(
  page: Page<T>,
  limit: number,
  key: (it: T) => string | number = (it) => (it as { id: number }).id,
): Promise<{ items: T[]; total: number }> {
  const first = await page(0, limit);
  const rest: Promise<{ items: T[]; total: number }>[] = [];
  for (let offset = limit; offset < first.total; offset += limit) rest.push(page(offset, limit));
  // A thing added or deleted between two pages moves the others by one: each is kept once.
  const seen = new Set<string | number>();
  const items: T[] = [];
  for (const p of [first, ...(await Promise.all(rest))]) {
    for (const it of p.items) {
      if (seen.has(key(it))) continue;
      seen.add(key(it));
      items.push(it);
    }
  }
  return { items, total: first.total };
}

// A list paged by "older than the last one shown" (jobs, the audit log, a device's history) asks
// for one more than a page shows: that one only says an older page is there. Asked for a page's
// worth, a last page that happened to be full still offered "Show older", which showed nothing.
// shownOf is what of a page is shown, and olderThan the id the next page starts below, if any.
export function shownOf<T>(items: T[], limit: number): T[] {
  return items.length > limit ? items.slice(0, limit) : items;
}

export function olderThan<T extends { id: number }>(items: T[], limit: number): number | undefined {
  return items.length > limit ? items[limit - 1]!.id : undefined;
}
