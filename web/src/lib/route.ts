// What a page reads from its address: the place in a list.

// pastEnd is the offset of the last page when offset is past the end of total things (an old
// link, the last rows deleted while the page was open), or null when it is in range. A list
// past its end showed "nothing here yet" with no pager to go back by.
export function pastEnd(offset: number, limit: number, total: number): number | null {
  if (offset <= 0 || offset < total) return null;
  return total <= 0 ? 0 : Math.floor((total - 1) / limit) * limit;
}

