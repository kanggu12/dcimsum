// Sky is the layer over a drawing of devices in which each is lit as it is read (lib/lights.ts). It fills what it is in,
// takes no press, and is nothing to a screen reader. The devices are found in the drawing by an attribute with their id,
// or by find, for a drawing that has no element for each.
import { useEffect, useRef } from "react";
import { place, type Cell } from "../lib/lights";

export function Sky({ by = "data-id", find, className = "" }: { by?: string; find?: (id: number) => Cell | null; className?: string }) {
  const sky = useRef<HTMLDivElement>(null);
  const now = useRef(find);
  now.current = find;
  useEffect(() => {
    const el = sky.current!;
    return place(el, (id) => {
      if (now.current) return now.current(id);
      const cell = el.parentElement?.querySelector(`[${by}="${id}"]`);
      if (!cell) return null;
      const [a, b] = [cell.getBoundingClientRect(), el.getBoundingClientRect()];
      return a.width ? { x: a.left - b.left, y: a.top - b.top, w: a.width, h: a.height } : null;
    });
  }, [by]);
  return <div ref={sky} data-drawing aria-hidden="true" className={`sky ${className}`} />;
}
