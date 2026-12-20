// DropPane is the open part of everything that drops down: a field's list, a button's menu, the
// small panel of a bar. It hangs from what opened it and slides out from under it, is as wide as
// that or clearly wider, and stays in the window. Its rows are of the class "drop-row".
import { useLayoutEffect, useRef, useState, type CSSProperties, type HTMLAttributes, type RefObject } from "react";
import { createPortal } from "react-dom";
import type { Place } from "./listPlace";

// Sides nearer than this to the field's read as two lines that almost meet: the pane is as wide as
// its field, or wider by at least so much.
const WIDER = 12;
// How far it stays from the window's sides: on a phone as far as the page's content does.
const edge = (vw: number) => (vw < 640 ? 16 : 8);

type Props = Omit<HTMLAttributes<HTMLDivElement>, "role"> & {
  ref: RefObject<HTMLDivElement | null>;
  at: Place;
  role: "listbox" | "menu" | "dialog";
  // min is the least width; fixed keeps to it whatever the rows hold, for a list whose rows are
  // still to come.
  min?: number;
  fixed?: boolean;
  // side is the field's side the pane keeps to when it is wider.
  side?: "left" | "right";
};

export function DropPane({ ref, at, min = 0, fixed, side = "left", className = "", style, children, ...rest }: Props) {
  // The width its words ask for, measured once as it opens: a list that is searched keeps the
  // width it opened with.
  const natural = useRef(0);
  const [box, setBox] = useState<{ left: number; width: number } | null>(null);
  useLayoutEffect(() => {
    if (!at.width) return;
    const vw = document.documentElement.clientWidth;
    const EDGE = edge(vw);
    if (!natural.current) natural.current = fixed ? min : Math.max(min, Math.ceil(ref.current?.getBoundingClientRect().width ?? 0));
    const want = natural.current <= at.width ? at.width : Math.max(natural.current, at.width + WIDER);
    const width = Math.min(want, vw - 2 * EDGE);
    const right = at.left + at.width;
    // From the side asked for, from the other where it would run out of the window there, and
    // within the window in any case.
    let left = side === "left" ? at.left : right - width;
    if (left + width > vw - EDGE) left = right - width;
    if (left < EDGE) left = Math.min(Math.max(EDGE, at.left), vw - EDGE - width);
    setBox((was) => (was?.left === left && was.width === width ? was : { left, width }));
  }, [at.left, at.width, min, fixed, side, ref]);
  const place: CSSProperties = {
    left: box?.left ?? at.left,
    // Until it is measured it is as wide as its words.
    width: box?.width ?? "max-content",
    top: at.up ? undefined : at.top,
    bottom: at.up ? window.innerHeight - at.top : undefined,
    // Not before: what is known of the room is of the last time until the place is found again.
    maxHeight: box ? at.room : undefined,
  };
  return createPortal(
    <div ref={ref} data-up={at.up || undefined} data-apart={at.apart || undefined} className={`drop ${className}`} style={{ ...place, ...style }} {...rest}>
      {children}
    </div>,
    document.body,
  );
}
