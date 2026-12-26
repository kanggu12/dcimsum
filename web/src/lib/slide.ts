// A graph that goes on: when its next readings come, all of it moves on to the left by as many steps, and the line is seen
// to be drawn on at its right end; where the scale is another one now, it grows or shrinks into that. Drawn anew at once
// it was only another picture.
import { useLayoutEffect, useRef, type RefObject } from "react";
import { calm } from "./motion";

// Drawn is how a graph stands: its steps, how wide each is, and from where to where so many pixels go.
export type Drawn = { from: number; step: number; count: number; slot: number; min: number; max: number; tall: number };

// slid is how a graph as it is now has to be moved to stand as it did, or nothing where it is of another time or size:
// x and y are pixels, and high is by how much it is higher.
export function slid(was: Drawn, now: Drawn): { x: number; y: number; high: number } | null {
  if (was.step !== now.step || was.count !== now.count || was.slot !== now.slot || was.tall !== now.tall || !now.slot) return null;
  const by = (now.from - was.from) / now.step;
  if (by < 0 || by > now.count / 4) return null;
  const [old, range] = [was.max - was.min, now.max - now.min];
  if (!(old > 0 && range > 0)) return null;
  const high = range / old;
  const y = now.tall * (1 - (now.min - was.min) / old - high);
  if (by * now.slot < 0.5 && Math.abs(y) < 0.5 && Math.abs(high - 1) < 0.001) return null;
  return { x: by * now.slot, y, high };
}

// useSlide moves what is drawn (all), whose first pixel is so far down (top), and what only goes along with the time.
export function useSlide(now: Drawn, top: number, all: RefObject<SVGGElement | null>, along: RefObject<SVGGElement | null>) {
  const was = useRef(now);
  useLayoutEffect(() => {
    const m = slid(was.current, now);
    was.current = now;
    if (!m || calm() || document.hidden) return;
    const how = { duration: 700, easing: "cubic-bezier(0.22, 1, 0.36, 1)" };
    all.current?.animate([{ transform: `translate(${m.x}px, ${m.y + top * (1 - m.high)}px) scale(1, ${m.high})` }, { transform: "none" }], how);
    if (m.x) along.current?.animate([{ transform: `translate(${m.x}px, 0)` }, { transform: "none" }], how);
  });
}
