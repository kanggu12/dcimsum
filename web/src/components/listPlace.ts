// Where an open list stands: under its field, or over it when there is no room under it. The
// lists are drawn at the end of <body>, over everything, so they follow their fields by hand.
import { useCallback, useEffect, useLayoutEffect, useState, type RefObject } from "react";

// How long the list keeps to its field after it opened. A sheet glides in for 380 ms, and a list
// opened in that time stayed where the field had been, 40 px to the side.
const GLIDE = 600;

// need is the room in pixels the list wants under the field; setOpen closes it, on a press
// elsewhere and once the field is out of sight.
// bar is what the field stands in, when the list is to open clear of it: under a button in a
// floating bar, the list lay across the bar's edge.
export function useListPlace(open: boolean, setOpen: (open: false) => void, field: RefObject<HTMLElement | null>, list: RefObject<HTMLElement | null>, need: number, bar?: string) {
  const [pos, setPos] = useState({ left: 0, top: 0, width: 0, up: false });
  // False when the field is out of sight.
  const place = useCallback(() => {
    if (!field.current) return false;
    const r = field.current.getBoundingClientRect();
    if (r.bottom < 0 || r.top > window.innerHeight || r.width === 0) return false;
    const up = window.innerHeight - r.bottom < need && r.top > need;
    const edge = bar ? field.current.closest(bar)?.getBoundingClientRect() : undefined;
    // Such a list is as wide as its words, and from a button at the right of a phone it ran out of
    // the window.
    const left = edge ? Math.max(8, Math.min(r.left, document.documentElement.clientWidth - (list.current?.offsetWidth ?? 0) - 8)) : r.left;
    const now = { left, top: edge ? (up ? edge.top - 10 : edge.bottom + 10) : up ? r.top - 4 : r.bottom + 4, width: r.width, up };
    // The same place is the same value: nothing is drawn again for it.
    setPos((was) => (was.left === now.left && was.top === now.top && was.width === now.width && was.up === now.up ? was : now));
    return true;
  }, [field, list, need, bar]);

  useLayoutEffect(() => {
    if (!open) return;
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
