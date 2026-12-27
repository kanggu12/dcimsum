// The parts of a page that is longer than the window, read off the page itself: each heading under what is given, with the worst
// that is said in its pane, so that a fault five screens down is seen from the top.
export type PagePart = { el: HTMLElement; name: string; mark: "" | "warn" | "bad" };

// nameOf is what a heading says without what stands beside its words: a count, a tag. data-part names it otherwise, and one
// that is empty is no part.
export function nameOf(h: HTMLElement): string {
  if (h.dataset.part !== undefined) return h.dataset.part;
  const c = h.cloneNode(true) as HTMLElement;
  for (const x of c.querySelectorAll(".tag, .text-ink-3, svg, button")) x.remove();
  return (c.textContent ?? "").replace(/\s+/g, " ").trim();
}

// markOf is the worst that a pane says of now. What only happened once, in a log, is not how it is.
export function markOf(h: HTMLElement): PagePart["mark"] {
  const pane = h.closest("section, .panel");
  if (!pane) return "";
  const has = (what: string) => [...pane.querySelectorAll(what)].some((x) => !x.closest("[data-log], [data-key]"));
  return has(".dot-bad, .hp-critical") ? "bad" : has(".dot-warn, .hp-warning") ? "warn" : "";
}

export function partsIn(box: HTMLElement): PagePart[] {
  return [...box.querySelectorAll<HTMLElement>("h2")]
    .filter((h) => h.getClientRects().length > 0 && !h.closest("[role=dialog], .sr-only"))
    .map((h) => ({ el: h, name: nameOf(h), mark: markOf(h) }))
    .filter((p) => p.name !== "");
}

export const samePart = (a: PagePart, b: PagePart) => a.el === b.el && a.name === b.name && a.mark === b.mark;

// partAt is the part that is being read: the last whose heading has come up to the line, and the last of all at the foot of the
// page, whose heading may never get there.
export function partAt(tops: readonly number[], line: number, atFoot: boolean): number {
  if (atFoot && tops.length) return tops.length - 1;
  let at = 0;
  tops.forEach((y, i) => y <= line && (at = i));
  return at;
}
