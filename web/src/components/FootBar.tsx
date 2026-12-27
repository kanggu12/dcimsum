// The bar at the foot of the window with what can be done with the rows that are selected, or with the step in view. It lies
// over the page, clear of the window's edge and as wide as the page's own panes, and the page ends above it (lib/foot.ts).
import { useCallback, type HTMLAttributes, type RefObject } from "react";
import { atFoot } from "../lib/foot";

// still is for one that is there from the first, with the page that it belongs to; on is where the bar itself is asked for.
export function FootBar({ children, still, on, className = "z-30", ...rest }: HTMLAttributes<HTMLDivElement> & { still?: boolean; on?: RefObject<HTMLDivElement | null> }) {
  const bar = useCallback(
    (el: HTMLDivElement | null) => {
      if (on) on.current = el;
      return el ? atFoot(el) : undefined;
    },
    [on],
  );
  return (
    // What is measured has the room under the bar in it: what else stands at the foot stands over that.
    <div ref={bar} {...rest} className={`foot-bar pointer-events-none fixed inset-x-0 bottom-[var(--dock)] ${still ? "" : "[animation:fade-in_150ms_ease-out]"} ${className}`}>
      {/* As wide as the page, whether that has a scroll bar or not. */}
      <div className="w-[calc(100vw-var(--scroll,0px))] max-w-full">
        <div className="frame">
          <div className="relative">
            {/* What would be seen of the page between it and the window's edge: the tops of letters. */}
            <span className="foot-bar-under" aria-hidden="true" />
            <div className="foot-bar-box glass-strong pointer-events-auto">{children}</div>
          </div>
        </div>
      </div>
    </div>
  );
}
