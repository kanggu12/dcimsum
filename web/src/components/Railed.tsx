// Railed is a list whose rows go to its edge, with its scroll bar over them (lib/rail.ts). The list itself is its one child.
import type { ReactNode } from "react";
import { rail } from "../lib/rail";

const on = (bar: HTMLElement | null) => (bar ? rail(bar) : undefined);

export function Railed({ children }: { children: ReactNode }) {
  return (
    <div className="railed">
      {children}
      {/* No stop for the keyboard, which has the list. A press on it leaves the keyboard where it is. */}
      <div ref={on} className="rail" tabIndex={-1} aria-hidden="true" onMouseDown={(e) => e.preventDefault()}>
        <div />
      </div>
    </div>
  );
}
