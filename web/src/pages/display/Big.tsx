// Big draws what is in it by times as large as on a page, in the room that it is given: a screen on a wall is read from the
// other end of the room.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { AsWide } from "../../lib/match";
import { useSize } from "../../lib/size";

// The least of its size that something is drawn at, where there is more of it than goes into its room.
const LEAST = 0.6;
// How often it may be made larger again in one room: what is laid out by its width could go to and fro otherwise.
const AGAIN = 4;

// onOver is told how many times as high as its room it still is at the least of its size: more than one can only be shown in part.
export function Big({ by: asked, least = LEAST, className = "", onOver, children }: { by: number; least?: number; className?: string; onOver?: (times: number) => void; children: (size: { w: number; h: number }) => ReactNode }) {
  const [box, { w, h }] = useSize<HTMLDivElement>();
  const held = useRef<HTMLDivElement>(null);
  // What is higher than its room is drawn smaller, step by step, until all of it is in sight. Another room begins anew.
  const [less, setLess] = useState({ of: "", by: 1 });
  const of = `${asked} ${w} ${h}`;
  const grown = useRef({ of: "", times: 0 });
  const by = asked * (less.of === of ? less.by : 1);
  const size = { w: Math.floor(w / by), h: Math.floor(h / by) };
  useLayoutEffect(() => {
    const el = held.current;
    if (!el || !h) return;
    const read = () => {
      const now = by / asked;
      const over = el.scrollHeight > el.clientHeight + 2;
      // What goes on below fades out there, so that no line of it is cut through.
      el.parentElement!.toggleAttribute("data-more", over && now <= least);
      if (!over) {
        // Much of its room is empty: it was made smaller for what it was like at first, before it knew its own width.
        const high = Math.max(...[...el.children].map((c) => (c as HTMLElement).offsetTop + (c as HTMLElement).offsetHeight));
        if (grown.current.of !== of) grown.current = { of, times: 0 };
        if (now >= 1 || high > 0.9 * el.clientHeight || grown.current.times >= AGAIN) return;
        grown.current.times++;
        setLess({ of, by: Math.min(1, now * Math.sqrt(el.clientHeight / high)) });
        return;
      }
      if (now <= least) return onOver?.(el.scrollHeight / el.clientHeight);
      setLess({ of, by: Math.max(least, now * Math.min(0.98, Math.sqrt(el.clientHeight / el.scrollHeight))) });
    };
    read();
    const ro = new ResizeObserver(read);
    for (const c of el.children) ro.observe(c);
    return () => ro.disconnect();
  });
  return (
    <div ref={box} className={`relative min-h-0 min-w-0 overflow-hidden data-more:[mask-image:linear-gradient(#000_calc(100%-48px),transparent)] ${className}`}>
      {w > 0 && (
        <div ref={held} className="absolute top-0 left-0 origin-top-left" style={{ width: size.w, height: size.h, transform: `scale(${by})` }}>
          <AsWide value={true}>{children(size)}</AsWide>
        </div>
      )}
    </div>
  );
}
