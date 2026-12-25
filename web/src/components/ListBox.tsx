// The part of a list's panel that scrolls in itself, as high as the window has room for under what
// stands above it. The room was a number of pixels in each page, and was wrong as soon as the
// filters took two rows or a line of facts broke: the pages under the list were cut off.
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { useLocation, useNavigationType } from "react-router";
import { placesOf, returnTo } from "../lib/places";

// Where a list was, for each place in the history: going back to it goes there, as it does in a page that scrolls whole
// (lib/softly.ts).
const places = placesOf("lists");
// What stood above and under a list the last time, by its page: begun with that, the page is laid out once and not twice.
const takenOf = new Map<string, number>();

export function ListBox({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const { key, pathname, search } = useLocation();
  const [taken, setTaken] = useState(() => takenOf.get(pathname) ?? 288);
  useLayoutEffect(() => {
    const el = box.current;
    const panel = el?.parentElement;
    const page = panel?.parentElement;
    if (!el || !panel || !page) return;
    const measure = () => {
      const r = el.getBoundingClientRect();
      const above = r.top + window.scrollY;
      const under = panel.getBoundingClientRect().bottom - r.bottom;
      const all = Math.round(above + under + 8);
      takenOf.set(pathname, all);
      setTaken(all);
    };
    measure();
    // What stands above the list has the page grow or shrink when it changes, and what stands
    // under it in the panel, like a row to turn the page, the panel.
    const seen = new ResizeObserver(measure);
    seen.observe(page);
    seen.observe(panel);
    return () => seen.disconnect();
  }, [pathname]);
  const back = useNavigationType() === "POP";
  // Another filter, order or page of the list begins at its top; the same one with other columns stays where it is.
  const rows = new URLSearchParams(search);
  rows.delete("cols");
  const of = rows.toString();
  const was = useRef({ of, search });
  useLayoutEffect(() => {
    const el = box.current!;
    let returning = true;
    const keep = () => void (returning || places.set(key, el.scrollTop));
    const over = () => {
      returning = false;
      keep();
    };
    const same = was.current.of === of && was.current.search !== search;
    const top = (back ? places.get(key) : same ? el.scrollTop : 0) ?? 0;
    was.current = { of, search };
    const end = returnTo(el, top, over);
    el.addEventListener("scroll", keep, { passive: true });
    return () => {
      el.removeEventListener("scroll", keep);
      // A list that is left before it was there again keeps its place.
      const gone = returning;
      end();
      if (gone) places.set(key, top);
    };
  }, [key, back, of, search]);
  // In a window too low for a list, the page scrolls instead of the list going to nothing.
  return (
    <div ref={box} className="overflow-auto" style={{ maxHeight: `max(240px, calc(100dvh - ${taken}px))` }}>
      {children}
    </div>
  );
}
