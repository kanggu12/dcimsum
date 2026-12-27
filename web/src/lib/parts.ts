// The parts of a page that is longer than the window, read off the page itself: each heading under what is given, with the worst
// that is said in its pane, so that a fault five screens down is seen from the top.
// box is what is taken out of sight while another part is looked at, on a page that shows one at a time, and key what the
// address calls it, in every language where the page gives it a name of its own.
export type PagePart = { el: HTMLElement; box: HTMLElement; key: string; name: string; mark: "" | "warn" | "bad" };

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
  return pane ? markIn(pane) : "";
}
function markIn(pane: Element): PagePart["mark"] {
  const has = (what: string) => [...pane.querySelectorAll(what)].some((x) => !x.closest("[data-log], [data-key]"));
  return has(".dot-bad, .hp-critical") ? "bad" : has(".dot-warn, .hp-warning") ? "warn" : "";
}

// ASIDE is on what is out of sight while another part is looked at (app.css).
export const ASIDE = "data-aside";

export function partsIn(box: HTMLElement): PagePart[] {
  // What goes together is put together by the page (data-view), and has its name there.
  const views = [...box.querySelectorAll<HTMLElement>("[data-view]")].filter((v) => v.childElementCount > 0 && (v.hasAttribute(ASIDE) || v.offsetHeight > 0));
  if (views.length) return views.map((v) => ({ el: v, box: v, key: v.dataset.called || v.dataset.view!, name: v.dataset.view!, mark: markIn(v) }));
  return [...box.querySelectorAll<HTMLElement>("h2")]
    .filter((h) => (h.getClientRects().length > 0 || h.closest(`[${ASIDE}]`)) && !h.closest("[role=dialog], .sr-only"))
    .map((h) => {
      const box = h.closest<HTMLElement>("section") ?? h.closest<HTMLElement>(".panel") ?? h;
      return { el: h, box, key: box.dataset.called || box.id.replace(/^(group|trend)-/, "") || nameOf(h), name: nameOf(h), mark: markOf(h) };
    })
    .filter((p) => p.name !== "");
}

export const samePart = (a: PagePart, b: PagePart) => a.el === b.el && a.key === b.key && a.name === b.name && a.mark === b.mark;

// Sight is which parts are there together, from the one that is looked at to the last that the window has room for; all is
// that it has room for every one of them.
export type Sight = { all: boolean; last: number };

// inSight is that for parts so high, with so much else on the page: a window that has room for three small ones has all three,
// and not one with nothing under it. What is there already may go a little over, or what a value more or less makes higher
// would come and go.
// hold is once somebody has done something in them: then none of them goes away for having become higher.
export function inSight(high: readonly number[], else_: number, first: number, room: number, was: Sight, hold = false): Sight {
  if (hold && was.all) return { all: true, last: high.length - 1 };
  if (else_ + high.reduce((a, b) => a + b, 0) <= room * (was.all ? 1.15 : 1.1)) return { all: true, last: high.length - 1 };
  let [last, sum] = [first, else_ + (high[first] ?? 0)];
  while (last + 1 < high.length) {
    const there = last + 1 <= was.last;
    const next = sum + high[last + 1]!;
    // A window that is a third empty has the next one as well, though it goes on under the foot: better that than nothing there.
    if (next > room * (there ? 1.04 : 1) && !(sum <= room * (there ? 0.68 : 0.64) && next <= room * (there ? 1.7 : 1.6))) break;
    [last, sum] = [last + 1, next];
  }
  if (hold) last = Math.min(high.length - 1, Math.max(last, was.last));
  return { all: false, last };
}

// setAside leaves the parts from one to another in sight, or all with none given.
export function setAside(parts: readonly PagePart[], first?: number, last = first) {
  const there = first === undefined ? null : new Set(parts.slice(first, last! + 1).map((p) => p.box));
  for (const p of parts) p.box.toggleAttribute(ASIDE, !!there && !there.has(p.box));
}

// highOf is how high each part of a page is with the room under it, all of them in sight, and all else there is on it.
export function highOf(parts: readonly PagePart[], page: HTMLElement): { high: number[]; else_: number } {
  const box = parts.map((p) => p.box.getBoundingClientRect());
  const end = page.getBoundingClientRect().bottom;
  const main = page.closest<HTMLElement>("main");
  const foot = (main ? parseFloat(getComputedStyle(main).paddingBottom) : 0) + (document.querySelector<HTMLElement>(".shell > footer")?.offsetHeight ?? 0);
  return {
    high: box.map((b, i) => Math.max(0, i + 1 < box.length ? box[i + 1]!.top - b.top : b.bottom - b.top)),
    else_: box.length ? box[0]!.top + window.scrollY + Math.max(0, end - box.at(-1)!.bottom) + foot : 0,
  };
}

// reveal brings something into sight that an address points at, also where its part is not the one that is looked at.
const REVEAL = "dcimsum:reveal";
export function reveal(el: HTMLElement | null | undefined, block: ScrollLogicalPosition = "center") {
  if (!el) return;
  el.dispatchEvent(new CustomEvent(REVEAL, { bubbles: true }));
  if (el.closest(`[${ASIDE}]`)) requestAnimationFrame(() => requestAnimationFrame(() => el.scrollIntoView({ block })));
  else el.scrollIntoView({ block });
}
export function onReveal(box: HTMLElement, told: (el: HTMLElement) => void): () => void {
  const hear = (e: Event) => told(e.target as HTMLElement);
  box.addEventListener(REVEAL, hear);
  return () => box.removeEventListener(REVEAL, hear);
}

// partAt is the part that is being read: the last whose heading has come up to the line, and the last of all at the foot of the
// page, whose heading may never get there.
export function partAt(tops: readonly number[], line: number, atFoot: boolean): number {
  if (atFoot && tops.length) return tops.length - 1;
  let at = 0;
  tops.forEach((y, i) => y <= line && (at = i));
  return at;
}
