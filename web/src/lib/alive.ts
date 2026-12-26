// A list that goes on by itself: a row that comes makes room for itself and lights up once, where one goes the others
// close up, and a cell that says something else lights up. That is for what happened in the server room; what somebody
// asked for, as another filter or page, is there at once.
import { useLayoutEffect, useRef, type RefObject } from "react";
import { calm } from "./motion";

const GLIDE = "cubic-bezier(0.22, 1, 0.36, 1)";
// More than so many that come and go is another list, and more cells than that at once nobody sees.
const ROWS = 12;
const CELLS = 16;

export type Row = { id: string; high: number };

// moved is by how many pixels each row of a list that stayed is to begin from its place, given the rows as they were and
// as they are, from the top: higher by those that came above it, lower by those that went. Nothing for a list in another
// order, which is another list.
export function moved(was: readonly Row[], now: readonly Row[]): { came: string[]; gone: number; from: Map<string, number> } | null {
  const [had, has] = [new Set(was.map((r) => r.id)), new Set(now.map((r) => r.id))];
  const [stay, stays] = [was.filter((r) => has.has(r.id)), now.filter((r) => had.has(r.id))];
  if (stay.some((r, i) => stays[i]!.id !== r.id)) return null;
  const came = now.filter((r) => !had.has(r.id)).map((r) => r.id);
  const from = new Map<string, number>();
  let [i, off] = [0, 0];
  for (const r of now) {
    if (!had.has(r.id)) {
      off -= r.high;
      continue;
    }
    for (; was[i]!.id !== r.id; i++) if (!has.has(was[i]!.id)) off += was[i]!.high;
    i++;
    if (off) from.set(r.id, off);
  }
  return { came, gone: was.length - stay.length, from };
}

// textOf is what a cell says, but for what goes on by itself (data-goes): how long ago something was, how far work is.
function textOf(cell: Element): string {
  if (!cell.querySelector("[data-goes]")) return cell.textContent ?? "";
  const copy = cell.cloneNode(true) as Element;
  copy.querySelectorAll("[data-goes]").forEach((e) => e.remove());
  return copy.textContent ?? "";
}

const light = (el: Element, ms: number) => el.animate([{ backgroundColor: "var(--accent-soft)" }, { backgroundColor: "transparent" }], { duration: ms, easing: "ease-out" });

// useAlive watches the rows (data-row, their id) of a list. items is what they are made of, and what is all that somebody
// picked of it: the filter, the order, the page. cells says whether they are told apart by their cells.
export function useAlive(box: RefObject<HTMLElement | null>, items: unknown, what: string, cells = true) {
  const was = useRef<{ what: string; rows: Row[]; said: Map<string, string[]> } | null>(null);
  useLayoutEffect(() => {
    if (!items) return;
    // With nothing in it a list can be a word that says so, and has no rows to look at.
    const rows = [...(box.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])];
    const now = rows.map((r) => ({ id: r.dataset.row!, high: r.offsetHeight }));
    const said = new Map(cells ? rows.map((r) => [r.dataset.row!, [...r.children].map(textOf)] as const) : []);
    const old = was.current;
    was.current = { what, rows: now, said };
    // The first look at a list is of all of it.
    if (!old || old.what !== what || calm() || document.hidden) return;
    const m = moved(old.rows, now);
    if (m && m.came.length + m.gone <= ROWS) {
      for (const r of rows) {
        const from = m.from.get(r.dataset.row!);
        if (from) r.animate([{ transform: `translateY(${from}px)` }, { transform: "none" }], { duration: 320, easing: GLIDE });
        if (!m.came.includes(r.dataset.row!)) continue;
        r.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 260, delay: 120, easing: GLIDE, fill: "backwards" });
        light(r, 2000);
      }
    }
    const changed = rows.flatMap((r) => {
      const before = old.said.get(r.dataset.row!);
      const after = said.get(r.dataset.row!);
      return before && after && before.length === after.length ? [...r.children].filter((_, i) => before[i] !== after[i]) : [];
    });
    if (changed.length <= CELLS) changed.forEach((c) => light(c, 1400));
  }, [items]);
}
