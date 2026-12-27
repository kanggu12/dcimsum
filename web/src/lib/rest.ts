// How much of the window is left under the top of something, down to the line at the foot of the page: what is made as high
// as that is seen at once, whatever the window.
import { useLayoutEffect, useState, type RefObject } from "react";

export function useRest(at: RefObject<HTMLElement | null>, guess = 250): number {
  const [rest, setRest] = useState(() => window.innerHeight - guess);
  useLayoutEffect(() => {
    const el = at.current;
    const main = el?.closest<HTMLElement>("main");
    if (!el || !main) return;
    const measure = () => {
      const under = parseFloat(getComputedStyle(main).paddingBottom) + (document.querySelector<HTMLElement>(".shell > footer")?.offsetHeight ?? 0);
      setRest(Math.floor(window.innerHeight - topOf(el) - under));
    };
    measure();
    // What stands over it may take another line.
    const size = new ResizeObserver(measure);
    size.observe(main);
    window.addEventListener("resize", measure);
    return () => (size.disconnect(), window.removeEventListener("resize", measure));
  }, [at]);
  return rest;
}

// topOf is how far down the page something is laid out: where it is seen may be a few pixels off while the page comes in.
function topOf(el: HTMLElement): number {
  let y = 0;
  for (let e: HTMLElement | null = el; e; e = e.offsetParent as HTMLElement | null) y += e.offsetTop;
  return y;
}

// shareOf divides so high a place among rows of panes with a gap between them, by weight and none lower than its least.
export function shareOf(rest: number, gap: number, rows: { weight: number; least: number }[]): number[] {
  const all = rest - gap * (rows.length - 1);
  const need = rows.reduce((a, r) => a + r.least, 0);
  if (all <= need) return rows.map((r) => r.least);
  const weight = rows.reduce((a, r) => a + r.weight, 0);
  const out = rows.map((r) => Math.max(r.least, Math.floor((all * r.weight) / weight)));
  // What one took more than its share for its least is of the others.
  const over = out.reduce((a, b) => a + b, 0) - all;
  if (over > 0) {
    const i = out.reduce((best, h, k) => (h - rows[k]!.least > out[best]! - rows[best]!.least ? k : best), 0);
    out[i]! -= over;
  } else out[out.length - 1]! -= over;
  return out;
}
