// Which words of the menu stand in the bar: as many as its room has, from the first on, and the page that is open
// among them wherever it stands. The others go into a list, which takes some of the room itself.

// fitting is the places of the words that stand in the bar, in their order. widths is how wide each is, gap what is
// between two, tail what stands after the last whatever happens (its own gap with it) and list how wide the button of
// the list is. here is the page that is open, or -1.
export function fitting(widths: readonly number[], room: number, { gap, tail, list, here }: { gap: number; tail: number; list: number; here: number }): number[] {
  const all = widths.map((_, i) => i);
  const wide = (of: readonly number[]) => of.reduce((a, i) => a + widths[i]! + gap, 0) - (of.length ? gap : 0) + tail;
  // Widths are whole pixels and more: a word that ends in the part of one still fits.
  if (wide(all) <= room + 0.5) return all;
  let shown = here >= 0 ? [here] : [];
  for (const i of all) {
    if (i === here) continue;
    const next = [...shown, i].sort((a, b) => a - b);
    // The first that does not fit ends it: a shorter word after it would stand where nobody looks for it.
    if (wide(next) + gap + list > room + 0.5) break;
    shown = next;
  }
  return shown;
}
