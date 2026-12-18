// fetchAll reads a list that the server pages, every page of it: the first to learn the total,
// then the rest at once. A view that needs all of a room's devices asked for one page of 5000,
// and a hall of 7680 devices was drawn with 2680 of them missing: racks empty or half full.
export async function fetchAll<T extends { id: number }>(
  page: (offset: number, limit: number) => Promise<{ items: T[]; total: number }>,
  limit: number,
): Promise<{ items: T[]; total: number }> {
  const first = await page(0, limit);
  const rest: Promise<{ items: T[]; total: number }>[] = [];
  for (let offset = limit; offset < first.total; offset += limit) rest.push(page(offset, limit));
  // A thing added or deleted between two pages moves the others by one: each is kept once.
  const seen = new Set<number>();
  const items: T[] = [];
  for (const p of [first, ...(await Promise.all(rest))]) {
    for (const it of p.items) {
      if (seen.has(it.id)) continue;
      seen.add(it.id);
      items.push(it);
    }
  }
  return { items, total: first.total };
}
