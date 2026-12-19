// The part of a list's panel that scrolls in itself, as high as the window has room for under what
// stands above it. The room was a number of pixels in each page, and was wrong as soon as the
// filters took two rows or a line of facts broke: the pages under the list were cut off.
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";

export function ListBox({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const [taken, setTaken] = useState(288);
  useLayoutEffect(() => {
    const el = box.current;
    const panel = el?.parentElement;
    const page = panel?.parentElement;
    if (!el || !panel || !page) return;
    const measure = () => {
      const r = el.getBoundingClientRect();
      const above = r.top + window.scrollY;
      const under = panel.getBoundingClientRect().bottom - r.bottom;
      setTaken(Math.round(above + under + 8));
    };
    measure();
    // What stands above the list has the page grow or shrink when it changes, and what stands
    // under it in the panel, like a row to turn the page, the panel.
    const seen = new ResizeObserver(measure);
    seen.observe(page);
    seen.observe(panel);
    return () => seen.disconnect();
  }, []);
  // In a window too low for a list, the page scrolls instead of the list going to nothing.
  return (
    <div ref={box} className="overflow-auto" style={{ maxHeight: `max(240px, calc(100dvh - ${taken}px))` }}>
      {children}
    </div>
  );
}
