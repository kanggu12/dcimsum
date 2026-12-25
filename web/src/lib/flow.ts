// When a window is made wider or narrower, panes go to another place all at once: four in a row become two and two, and
// everything under them goes down. flow has that seen. A pane that is only pushed down or up in its own column glides
// there; one that goes to another column, or further than half of the window, comes in where it is now, as does what has
// no glass of its own, such as a figure in a ruled row: flying across the page they lay over one another, as cards that
// are shuffled. One that follows the edge of the window while it is dragged is drawn where it is at every frame, with
// nothing in between.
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
// near is the last bit of a way: from where one comes in.
const near = (v: number) => Math.max(-12, Math.min(12, v));
// What the page draws anew for its new width can come a moment after it.
const AFTER = 250;
// Where a frame takes longer than that, it is with the next look all the same.
const SLOW = 2000;
// A list of hundreds is not made of panes.
const MOST = 80;

// Pane is one before (from, tall) and after (to, high) the page was laid out anew: where its top is and how high it is.
// kept is whether it stands in the column it stood in.
export type Pane = { left: number; right: number; from: number; tall: number; to: number; high: number; kept: boolean };
// Way is how a pane gets to its place: gliding from so far off, coming in there, or not moved at all. grows is by how
// much one that got higher is let out as it goes, so that what is under it is never under its foot.
export type Way = { how: "glide" | "in" | "still"; by: number; grows: number };

// waysOf gives each pane its way, so that no two lie over each other at any moment of it: a pane that would glide through
// another comes in instead. All of them take the same time in the same manner, so two that are apart at the first moment
// and at the last are so in between.
export function waysOf(panes: readonly Pane[], window_: number): Way[] {
  const how = panes.map((p): Way["how"] => (!p.kept || Math.abs(p.to - p.from) > window_ / 2 ? (p.kept && p.to === p.from ? "still" : "in") : Math.abs(p.to - p.from) < FAR ? "still" : "glide"));
  // Where each begins, and how high it is seen to be then. One that comes in is all there from the first moment.
  const top = (i: number) => (how[i] === "glide" ? panes[i]!.from : panes[i]!.to);
  const high = (i: number) => (how[i] === "in" ? panes[i]!.high : Math.min(panes[i]!.tall, panes[i]!.high));
  const beside = (a: Pane, b: Pane) => a.right <= b.left + 1 || b.right <= a.left + 1;
  for (let again = true; again; ) {
    again = false;
    panes.forEach((p, i) => {
      if (how[i] !== "glide") return;
      const met = panes.some((q, k) => {
        if (k === i || beside(p, q)) return false;
        return p.to > q.to ? top(i) < top(k) + high(k) - 1 : top(k) < top(i) + high(i) - 1;
      });
      if (met) [how[i], again] = ["in", true];
    });
  }
  return panes.map((p, i) => ({ how: how[i]!, by: how[i] === "glide" ? p.from - p.to : 0, grows: how[i] === "in" ? 0 : Math.max(0, p.high - p.tall) }));
}

type Seen = { spots: Map<unknown, Spot & { high: number }>; cells: Map<unknown, string> };

// useFlow watches a page. What has data-flow holds panes and figures, its children; a pane that is drawn anew in another
// column is the same one by the data-flow-key of what it is in.
export function useFlow(root: RefObject<HTMLElement | null>) {
  useEffect(() => {
    const box = root.current;
    if (!box) return;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)");
    const running = new Map<HTMLElement, Animation>();
    let seen: Seen = { spots: new Map(), cells: new Map() };
    // Of the window with its scroll bar: one that comes with the rows of a page moves nothing to another place.
    let width = window.innerWidth;
    let changed = -SLOW;
    let looks = 0;
    // How much wider or narrower it got the last time: the second of two columns goes to the side with the window, and the
    // second of four, which becomes the second of two, by far more than that.
    let step = 0;

    // away is how far from its place a pane is drawn while it moves.
    const away = (el: Element): Spot => {
      if (!(el instanceof HTMLElement) || running.get(el)?.playState !== "running") return { x: 0, y: 0 };
      const m = new DOMMatrixReadOnly(getComputedStyle(el).transform);
      return { x: m.m41, y: m.m42 };
    };
    // cut is how much of its foot is not let out yet.
    const cut = (el: HTMLElement) => (running.get(el)?.playState === "running" ? Math.max(0, Number(/inset\(\S+ \S+ (-?[\d.]+)px/.exec(getComputedStyle(el).clipPath)?.[1] ?? 0)) : 0);
    // read is every pane and figure of the page with its place, and in which cell it is of all that it is in.
    const read = () => {
      const page = box.querySelector(".page-in");
      const from = box.getBoundingClientRect();
      const rects = new Map<Element, { x: number; y: number; w: number; h: number }>();
      const rect = (el: Element) => {
        let r = rects.get(el);
        if (!r) {
          const [b, gone] = [el.getBoundingClientRect(), away(el)];
          rects.set(el, (r = { x: b.left - from.left - gone.x, y: b.top - from.top - gone.y, w: b.width, h: b.height }));
        }
        return r;
      };
      const lines = new Map<Element, Map<Element, string>>();
      const cell = (el: Element) => {
        const holder = el.parentElement!;
        let of = lines.get(holder);
        if (!of) {
          const all = [...holder.children].filter((c) => rect(c).w > 0);
          const cells = all.length > MOST ? all.map(() => "") : cellsOf(all.map(rect));
          lines.set(holder, (of = new Map(all.map((c, i) => [c, cells[i]!]))));
        }
        return of.get(el) ?? "";
      };
      const way = (el: Element) => {
        const out: string[] = [];
        for (let e: Element | null = el; e && e !== page && e !== box; e = e.parentElement) out.push(cell(e));
        return out;
      };
      // Only on a page that has something to go anywhere.
      const flows = [...box.querySelectorAll("[data-flow]")];
      const panes = flows.length ? [...box.querySelectorAll<HTMLElement>(".panel")].filter((el) => !el.parentElement!.closest(".panel") && rect(el).w > 0) : [];
      const figures = flows.flatMap((f) => (f.childElementCount > MOST ? [] : ([...f.children] as HTMLElement[]).filter((el) => rect(el).w > 0 && !el.classList.contains("panel") && !el.querySelector(".panel"))));
      const nth = new Map<string, number>();
      const key = (el: HTMLElement): unknown => {
        const named = el.closest<HTMLElement>("[data-flow-key]")?.dataset.flowKey;
        if (!named) return el;
        const n = nth.get(named) ?? 0;
        nth.set(named, n + 1);
        return `${named}/${n}`;
      };
      const item = (el: HTMLElement) => ({ el, key: key(el), at: rect(el), cells: way(el) });
      return { panes: panes.length > MOST ? [] : panes.map(item), figures: figures.map(item) };
    };
    const look = () => {
      const now = performance.now();
      const wide = window.innerWidth;
      looks = wide === width ? looks + 1 : 0;
      if (wide !== width) [changed, step] = [now, Math.abs(wide - width)];
      width = wide;
      const { panes, figures } = read();
      const was = seen;
      const all = [...panes, ...figures];
      seen = { spots: new Map(all.map((i) => [i.key, { x: i.at.x, y: i.at.y, high: i.at.h }])), cells: new Map(all.map((i) => [i.key, i.cells.join()])) };
      if (now - changed >= (looks < 2 ? SLOW : AFTER) || still.matches) return;
      const leapt = (i: (typeof all)[number]) => (was.cells.get(i.key) ?? i.cells.join()) !== i.cells.join();
      // What a page draws anew comes a frame after its new width: a pane that is on its way by then goes on from where it
      // is seen to the place that it has now.
      const elsewhere = panes.some((i) => running.get(i.el)?.playState === "running" && Math.abs(i.at.y - (was.spots.get(i.key)?.y ?? i.at.y)) >= FAR);
      if (!elsewhere && !all.some(leapt)) return;
      const high = window.innerHeight;
      const top = box.getBoundingClientRect().top;
      const inSight = (y: number, h: number) => y + top < high && y + top + h > 0;
      const columns = (cells: string) => cells.replaceAll(/\/\d+/g, "");
      const known = panes.filter((i) => was.spots.has(i.key));
      const ways = waysOf(
        known.map((i) => {
          const old = was.spots.get(i.key)!;
          return { left: i.at.x, right: i.at.x + i.at.w, from: old.y + away(i.el).y, tall: old.high - cut(i.el), to: i.at.y, high: i.at.h, kept: columns(was.cells.get(i.key)!) === columns(i.cells.join()) && Math.abs(i.at.x - old.x) <= step + 24 };
        }),
        high,
      );
      const moves: { el: HTMLElement; frames: Keyframe[] | PropertyIndexedKeyframes }[] = [];
      known.forEach((i, n) => {
        const [{ how, by, grows }, old] = [ways[n]!, was.spots.get(i.key)!];
        // Out of sight before and after, there is nothing to see of it.
        if (!inSight(i.at.y, i.at.h) && !(how === "glide" && inSight(old.y, old.high))) return;
        const frames: PropertyIndexedKeyframes = {};
        if (how === "glide") frames.transform = [`translateY(${by}px)`, "none"];
        if (how === "in") Object.assign(frames, { opacity: [0, 1], transform: [`translate(${near(old.x - i.at.x)}px, ${near(old.y - i.at.y)}px)`, "none"] });
        // Let out from its old height as what is under it goes down. Past its other edges, for its shadow.
        if (grows > FAR && ways.some((w, k) => w.how === "glide" && known[k]!.at.y > i.at.y)) frames.clipPath = [`inset(-40px -40px ${grows}px -40px)`, "inset(-40px -40px 0px -40px)"];
        if (Object.keys(frames).length) moves.push({ el: i.el, frames });
      });
      for (const i of figures) {
        const old = was.spots.get(i.key);
        if (old && leapt(i) && was.cells.get(i.key)!.split(",")[0] !== i.cells[0] && inSight(i.at.y, i.at.h)) moves.push({ el: i.el, frames: { opacity: [0, 1], transform: [`translate(${near(old.x - i.at.x)}px, ${near(old.y - i.at.y)}px)`, "none"] } });
      }
      for (const { el, frames } of moves) {
        const a = el.animate(frames, { duration: 240, easing: "cubic-bezier(0.22, 1, 0.36, 1)" });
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
