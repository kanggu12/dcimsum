// When a window is made wider or narrower, panes go to another place all at once: four in a row become two and two, and
// everything under them goes down. flow has them glide there. Only a pane that leaps does, with what it pushes: one that
// follows the edge of the window while it is dragged is drawn where it is at every frame, with nothing in between.
import { useEffect, type RefObject } from "react";

export type Spot = { x: number; y: number };

// cellsOf is the row and the column of each spot among the others, by the lines their corners stand on.
export function cellsOf(spots: readonly Spot[]): string[] {
  const lines = (values: number[]) => {
    const out: number[] = [];
    for (const v of [...values].sort((a, b) => a - b)) if (!out.length || v - out.at(-1)! > NEAR) out.push(v);
    return out;
  };
  const [xs, ys] = [lines(spots.map((s) => s.x)), lines(spots.map((s) => s.y))];
  const on = (list: number[], v: number) => list.findLastIndex((l) => l <= v);
  return spots.map((s) => `${on(xs, s.x)}/${on(ys, s.y)}`);
}
// Corners on one line are no further apart than this.
const NEAR = 6;
// Less than this is no leap to see.
const FAR = 8;
// What the page draws anew for its new width can come a moment after it.
const AFTER = 250;
// A list of hundreds is not made of panes.
const MOST = 80;

type Item = { el: HTMLElement; key: unknown; at: Spot };
type Seen = { at: Map<unknown, Spot>; cells: Map<unknown, string> };

// useFlow watches a page. What has data-flow holds panes, its children, or those in it with data-flow-key, which are the
// same pane also after they were drawn anew in another column.
export function useFlow(root: RefObject<HTMLElement | null>) {
  useEffect(() => {
    const box = root.current;
    if (!box) return;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)");
    const running = new Map<HTMLElement, Animation>();
    let seen = new Map<unknown, Seen>();
    let width = box.clientWidth;
    let changed = -AFTER;

    const read = () => {
      const page = box.querySelector(".page-in");
      // The parts of the page itself, which what leaps over them pushes.
      const column = page?.childElementCount === 1 ? page.firstElementChild! : page;
      const all: { holder: Element; items: Item[] }[] = [];
      for (const holder of new Set([column, ...box.querySelectorAll("[data-flow]")])) {
        if (!holder) continue;
        const named = holder.querySelectorAll<HTMLElement>("[data-flow-key]");
        const list = named.length ? [...named] : ([...holder.children] as HTMLElement[]);
        if (list.length > MOST) continue;
        // Against what holds it, which may be on its way itself.
        const from = holder.getBoundingClientRect();
        const items = list.flatMap((el) => {
          const r = el.getBoundingClientRect();
          if (!r.width || !(el instanceof HTMLElement)) return [];
          const gone = away(el);
          return [{ el, key: el.dataset.flowKey ?? el, at: { x: r.left - from.left - gone.x, y: r.top - from.top - gone.y } }];
        });
        all.push({ holder, items });
      }
      return all;
    };
    // away is how far from its place a pane is drawn while it glides.
    const away = (el: HTMLElement): Spot => {
      if (running.get(el)?.playState !== "running") return { x: 0, y: 0 };
      const m = new DOMMatrixReadOnly(getComputedStyle(el).transform);
      return { x: m.m41, y: m.m42 };
    };
    const look = () => {
      const now = performance.now();
      const wide = box.clientWidth;
      if (wide !== width) changed = now;
      width = wide;
      const all = read();
      const next = new Map(all.map(({ holder, items }) => {
        const cells = cellsOf(items.map((i) => i.at));
        return [holder as unknown, { at: new Map(items.map((i) => [i.key, i.at])), cells: new Map(items.map((i, n) => [i.key, cells[n]!])) }];
      }));
      const leapt = now - changed < AFTER && all.some(({ holder }) => [...next.get(holder)!.cells].some(([key, cell]) => (seen.get(holder)?.cells.get(key) ?? cell) !== cell));
      const was = seen;
      seen = next;
      if (!leapt || still.matches) return;
      const high = window.innerHeight;
      const moves = all.flatMap(({ holder, items }) =>
        items.flatMap(({ el, key, at }) => {
          const old = was.get(holder)?.at.get(key);
          if (!old) return [];
          const [gone, r] = [away(el), el.getBoundingClientRect()];
          const [x, y] = [old.x + gone.x - at.x, old.y + gone.y - at.y];
          // Out of sight before and after, there is nothing to see of it.
          const from = r.top - gone.y + y;
          if (Math.abs(x) + Math.abs(y) < FAR || (Math.min(r.top, from) > high) || Math.max(r.bottom, from + r.height) < 0) return [];
          return [{ el, x, y }];
        }),
      );
      for (const { el, x, y } of moves) {
        const a = el.animate({ transform: [`translate(${x}px, ${y}px)`, "none"] }, { duration: 240, easing: "cubic-bezier(0.22, 1, 0.36, 1)" });
        running.get(el)?.cancel();
        running.set(el, a);
        a.onfinish = a.oncancel = () => running.get(el) === a && running.delete(el);
      }
    };
    const ro = new ResizeObserver(look);
    ro.observe(box);
    return () => ro.disconnect();
  }, [root]);
}
