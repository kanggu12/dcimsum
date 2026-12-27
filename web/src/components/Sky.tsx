// Sky is the layer over a drawing of devices in which each is lit as it is read (lib/lights.ts), and in which the edge of
// those that breathe does (lib/breath.ts). It fills what it is in, takes no press, and is nothing to a screen reader. The
// devices are found in the drawing by an attribute with their id, or by find, for a drawing that has no element for each.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { breathes, useBreath } from "../lib/breath";
import { stands } from "../lib/enter";
import { place, type Cell } from "../lib/lights";

const none: number[] = [];

export function Sky({ by = "data-id", find, urgent = none, rank, className = "" }: { by?: string; find?: (id: number) => Cell | null; urgent?: number[]; rank?: number; className?: string }) {
  const sky = useRef<HTMLDivElement>(null);
  const look = useRef<() => (id: number) => Cell | null>(() => () => null);
  look.current = () => {
    if (find) return find;
    const el = sky.current!;
    const b = el.getBoundingClientRect();
    // On a screen on a wall all of it is drawn larger than it is laid out.
    const large = b.width / el.offsetWidth || 1;
    // All of them in one go: looked for one at a time, those that are not in a hall of a thousand took a scan of it each.
    const of = new Map([...(el.parentElement?.querySelectorAll(`[${by}]`) ?? [])].map((c) => [c.getAttribute(by), c]));
    return (id) => {
      const a = of.get(String(id))?.getBoundingClientRect();
      return a?.width ? { x: (a.left - b.left) / large, y: (a.top - b.top) / large, w: a.width / large, h: a.height / large } : null;
    };
  };
  useEffect(() => place(sky.current!, () => look.current()), []);
  const breathing = useBreath(urgent, rank);
  // Where those are, once the drawing is laid out, and again as it changes.
  const [rings, setRings] = useState<{ id: number; cell: Cell }[]>([]);
  const ring = useRef(() => {});
  ring.current = () => {
    if (!breathing.size && !rings.length) return;
    const at = look.current();
    const now = [...breathing].flatMap((id) => {
      const cell = at(id);
      return cell ? [{ id, cell }] : [];
    });
    setRings((was) => (JSON.stringify(was) === JSON.stringify(now) ? was : now));
  };
  useLayoutEffect(() => ring.current());
  useEffect(() => {
    const ro = new ResizeObserver(() => ring.current());
    ro.observe(sky.current!);
    return () => ro.disconnect();
  }, []);
  return (
    <div ref={sky} data-drawing aria-hidden="true" className={`sky ${className}`}>
      {rings.map(({ id, cell: c }) => (
        <Ring key={id} id={id} cell={c} by={by} />
      ))}
    </div>
  );
}

// Ring is the edge of one of them. It comes once the rack that it is in stands there: over an empty wall it was a box.
function Ring({ id, cell: c, by }: { id: number; cell: Cell; by: string }) {
  const ring = useRef<HTMLElement>(null);
  useLayoutEffect(
    () =>
      breathes(ring.current, () => {
        const on = ring.current?.closest(".sky")?.parentElement?.querySelector(`[${by}="${id}"]`);
        return !on || stands(on);
      }),
    [by, id],
  );
  return <b ref={ring} data-breathes={id} className="breath" style={{ left: c.x, top: c.y, width: c.w, height: c.h, transform: c.turn ? `rotate(${c.turn}deg)` : undefined }} />;
}
