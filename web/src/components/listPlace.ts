// Where an open list stands: under its field, or over it when there is no room under it. The
// lists are drawn at the end of <body>, over everything, so they follow their fields by hand.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { BAR } from "../lib/bar";
import { atFootFrom } from "../lib/foot";

// How long the list keeps to its field after it opened. A sheet glides in for 380 ms, and a list
// opened in that time stayed where the field had been, 40 px to the side.
const GLIDE = 600;

// What is known of where an open list stands: the field's left edge, the edge of it the list hangs
// from, the field's width, whether the list is over it, the room there is for it, and whether it
// stands clear of a bar rather than on its field.
export type Place = { left: number; top: number; width: number; up: boolean; room: number; apart: boolean };

// The list hangs from its field edge on edge, the two lines one: 4 px under it, as it was, its
// frame and the field's read as two lines that almost meet.
const ON = 1;
// How far it keeps from a bar it stands clear of, and from the window's edges.
const CLEAR = 10;
const EDGE = 8;

// sightOf is between which heights a field is in sight: where what it scrolls in is, and of one in the page itself between
// the bar and what lies over the window's foot, and in a row of a list between the list's head and foot as well. Under one
// of those it is not to be seen, and a list that hung from it there hung from nothing.
function sightOf(field: HTMLElement): { from: number; to: number } {
  let [from, to] = [0, window.innerHeight];
  const within = (r: { top?: number; bottom?: number }) => ([from, to] = [Math.max(from, r.top ?? from), Math.min(to, r.bottom ?? to)]);
  for (let e = field.parentElement; e && e !== document.body; e = e.parentElement) {
    const s = getComputedStyle(e);
    if (s.overflowY !== "visible") within(e.getBoundingClientRect());
    // What is in a sheet or in a bar has nothing of the page over it.
    if (s.position === "fixed" || e.tagName === "HEADER") return { from, to };
  }
  within({ top: BAR, bottom: atFootFrom() });
  const rows = field.closest("tbody") && field.closest(".list-rows");
  if (rows) within({ top: rows.querySelector("thead")?.getBoundingClientRect().bottom, bottom: rows.nextElementSibling?.matches(".list-foot") ? rows.nextElementSibling.getBoundingClientRect().top : undefined });
  return { from, to };
}

// setOpen closes the list, on a press elsewhere and once the field is out of sight.
// bar is what the field stands in, when the list is to open clear of it: under a button in a
// floating bar, the list lay across the bar's edge. clear is a menu of a button, which is of another width than that and
// stands clear of it: the list of a field is as wide as the field, and one shape with it.
export function useListPlace(open: boolean, setOpen: (open: false) => void, field: RefObject<HTMLElement | null>, list: RefObject<HTMLElement | null>, bar?: string, clear?: boolean): Place {
  const [pos, setPos] = useState<Place>({ left: 0, top: 0, width: 0, up: false, room: 0, apart: false });
  // The tallest the list has been since it opened: what is typed in it makes it shorter, and it
  // is not to jump to the field's other side for that.
  const tall = useRef(0);
  // False when the field is out of sight.
  const place = useCallback(() => {
    if (!field.current) return false;
    const r = field.current.getBoundingClientRect();
    const sight = sightOf(field.current);
    if (r.bottom <= sight.from || r.top >= sight.to || r.width === 0) return false;
    const edge = (bar && field.current.closest(bar)?.getBoundingClientRect()) || (clear ? r : undefined);
    const under = edge ? edge.bottom + CLEAR : r.bottom - ON;
    const over = edge ? edge.top - CLEAR : r.top + ON;
    const below = window.innerHeight - under - EDGE;
    // A dialog alone lies over the bar.
    const above = over - EDGE - (field.current.closest("[role=alertdialog]") ? 0 : BAR);
    tall.current = Math.max(tall.current, list.current?.offsetHeight ?? 0);
    // Under its field where it fits, else on the side with more room, no taller than that.
    const up = tall.current > below && above > below;
    const now = { left: r.left, top: up ? over : under, width: r.width, up, room: up ? above : below, apart: !!edge };
    // The same place is the same value: nothing is drawn again for it.
    setPos((was) => ((Object.keys(now) as (keyof Place)[]).every((k) => was[k] === now[k]) ? was : now));
    return true;
  }, [field, list, bar, clear]);

  useLayoutEffect(() => {
    if (!open) return;
    tall.current = 0;
    place();
    const from = performance.now();
    let id = requestAnimationFrame(function keep() {
      place();
      if (performance.now() - from < GLIDE) id = requestAnimationFrame(keep);
    });
    return () => cancelAnimationFrame(id);
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!list.current?.contains(e.target as Node) && !field.current?.contains(e.target as Node)) setOpen(false);
    };
    // When the page or a sheet scrolls, or the window changes size, the list follows its
    // field, and closes only once the field is out of sight. Closing on any scroll closed it
    // when a sheet settled its scroll just after the click, and when the list scrolled itself.
    const follow = (e: Event) => {
      // A change of size comes from the window itself, which is no node to look for.
      if (e.target instanceof Node && list.current?.contains(e.target)) return;
      if (!place()) setOpen(false);
    };
    window.addEventListener("mousedown", close);
    window.addEventListener("resize", follow);
    window.addEventListener("scroll", follow, true);
    return () => {
      window.removeEventListener("mousedown", close);
      window.removeEventListener("resize", follow);
      window.removeEventListener("scroll", follow, true);
    };
  }, [open, place, setOpen, field, list]);
  return pos;
}
