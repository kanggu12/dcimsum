// How tiles of unlike heights are dealt to the columns of a page. In rows, a tile of two lines was as
// tall as the one of fifteen beside it, and most of it was empty.

// even is how much further down one column may end than another and still read as level: the last
// tile of the shorter one takes it as a line or two of room.
const even = 60;

// dealt is which tiles each column holds, top to bottom, given their heights: the tiles one after the
// other, cut where that leaves the columns nearest to one height. Where no cut is even enough, any
// tile goes to any column, whatever ends most evenly; within a column they still stand in order, and
// the first tile is at the top left. gap is what stands between two tiles.
export function dealt(tall: number[], columns: number, gap = 16): number[][] {
  let best: { all: number[][]; off: number } | null = null;
  const search = (inOrder: boolean) => {
    const all: number[][] = Array.from({ length: columns }, () => []);
    const high = all.map(() => 0);
    const put = (i: number, last: number) => {
      if (i === tall.length) {
        const off = Math.max(...high) - Math.min(...high);
        if (!best || off < best.off) best = { all: all.map((c) => [...c]), off };
        return;
      }
      for (let c = inOrder ? last : 0; c < (i === 0 ? 1 : inOrder ? Math.min(columns, last + 2) : columns); c++) {
        all[c]!.push(i);
        high[c]! += tall[i]! + gap;
        put(i + 1, c);
        all[c]!.pop();
        high[c]! -= tall[i]! + gap;
      }
    };
    put(0, 0);
    return best!;
  };
  if (!tall.length) return Array.from({ length: columns }, () => []);
  const ordered = search(true);
  // Every way is a few thousand for the ten tiles there are; more than that keep their order.
  return ordered.off <= even || tall.length > 12 ? ordered.all : search(false).all;
}
