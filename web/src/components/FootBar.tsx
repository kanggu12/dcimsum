// The bar across the foot of the window with what can be done with the rows that are selected, or with the step in view. It
// lies over the page, which ends above it (lib/foot.ts).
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
    <div ref={bar} {...rest} className={`glass-strong fixed inset-x-0 bottom-[var(--dock)] border-x-0 border-b-0 pb-[var(--sill)] ${still ? "" : "[animation:fade-in_150ms_ease-out]"} ${className}`}>
      {/* As wide as the page, whether that has a scroll bar or not. */}
      <div className="w-[calc(100vw-var(--scroll,0px))] max-w-full">{children}</div>
    </div>
  );
}
