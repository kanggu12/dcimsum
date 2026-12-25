// The bar across the foot of the window with what can be done with the rows that are selected. It
// lies over the page, so the page gets as much room at its end as the bar is high: on a phone the
// bar is three rows, and the last rows of a list could not be brought out from under it.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

export function FootBar({ children }: { children: ReactNode }) {
  const bar = useRef<HTMLDivElement>(null);
  const [high, setHigh] = useState(0);
  useLayoutEffect(() => {
    const el = bar.current;
    if (!el) return;
    const measure = () => setHigh(el.offsetHeight);
    measure();
    // A button that comes or a word that breaks makes it higher.
    const seen = new ResizeObserver(measure);
    seen.observe(el);
    return () => seen.disconnect();
  }, []);
  return (
    <>
      <div aria-hidden="true" style={{ height: high }} />
      <div ref={bar} className="glass-strong fixed inset-x-0 bottom-[var(--dock)] pb-[var(--sill)] z-30 border-x-0 border-b-0 [animation:fade-in_150ms_ease-out]">
        {children}
      </div>
    </>
  );
}
