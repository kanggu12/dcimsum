// Big draws what is in it by times as large as on a page, in the room that it is given: a screen on a wall is read from the
// other end of the room.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

export function useSize<T extends HTMLElement>(): [React.RefObject<T | null>, { w: number; h: number }] {
  const box = useRef<T>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const read = () => setSize((was) => (was.w === el.clientWidth && was.h === el.clientHeight ? was : { w: el.clientWidth, h: el.clientHeight }));
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [box, size];
}

// The least of its size that something is drawn at, where there is more of it than goes into its room.
const LEAST = 0.6;

// onOver is told how many times as high as its room it still is at the least of its size: more than one can only be shown in part.
export function Big({ by: asked, className = "", onOver, children }: { by: number; className?: string; onOver?: (times: number) => void; children: (size: { w: number; h: number }) => ReactNode }) {
  const [box, { w, h }] = useSize<HTMLDivElement>();
  const held = useRef<HTMLDivElement>(null);
  // What is higher than its room is drawn smaller, step by step, until all of it is in sight. Another room begins anew.
  const [less, setLess] = useState({ of: "", by: 1 });
  const of = `${asked} ${w} ${h}`;
  const by = asked * (less.of === of ? less.by : 1);
  const size = { w: Math.floor(w / by), h: Math.floor(h / by) };
  useLayoutEffect(() => {
    const el = held.current;
    if (!el || !h) return;
    const read = () => {
      const now = by / asked;
      if (el.scrollHeight <= el.clientHeight + 2) return;
      if (now <= LEAST) return onOver?.(el.scrollHeight / el.clientHeight);
      setLess({ of, by: Math.max(LEAST, now * Math.min(0.98, Math.sqrt(el.clientHeight / el.scrollHeight))) });
    };
    read();
    const ro = new ResizeObserver(read);
    for (const c of el.children) ro.observe(c);
    return () => ro.disconnect();
  });
  return (
    <div ref={box} className={`relative min-h-0 min-w-0 overflow-hidden ${className}`}>
      {w > 0 && (
        <div ref={held} className="absolute top-0 left-0 origin-top-left" style={{ width: size.w, height: size.h, transform: `scale(${by})` }}>
          {children(size)}
        </div>
      )}
    </div>
  );
}
