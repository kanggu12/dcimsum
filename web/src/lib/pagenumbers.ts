// pagesOf is which pages of a list are named by their numbers, with a gap where some are left out: the first, the last and
// those around the one that is open. They are as many wherever that is, so that what is pressed again and again stays under
// the pointer; most is how many there is room for, five or seven.
export type Gap = "before" | "after";

// standing is which page of how many one is that begins at offset. Where the rows of one page are higher than those of the next it
// has fewer of them, and the pages are counted from the one that is open: what is before it and what is after it, in pages as
// long as it is. at is where another one begins.
export function standing(offset: number, limit: number, total: number): { page: number; pages: number; at: (page: number) => number } {
  const page = offset > 0 ? Math.max(1, Math.round(offset / limit)) + 1 : 1;
  const pages = page + Math.max(0, Math.ceil((total - offset - limit) / limit));
  return { page, pages, at: (to) => (to <= 1 ? 0 : Math.max(0, offset + (to - page) * limit)) };
}

export function pagesOf(page: number, pages: number, most: 5 | 7): (number | Gap)[] {
  const from = (a: number, b: number) => Array.from({ length: b - a + 1 }, (_, i) => a + i);
  if (pages <= most) return from(1, pages);
  // How many stand at an end before its gap, and beside the open one in the middle.
  const end = most - 2;
  const beside = (most - 5) / 2;
  if (page <= end - beside) return [...from(1, end), "after", pages];
  if (page > pages - end + beside) return [1, "before", ...from(pages - end + 1, pages)];
  return [1, "before", ...from(page - beside, page + beside), "after", pages];
}
