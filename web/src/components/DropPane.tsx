// DropPane is the open part of everything that drops down: a field's list, a button's menu, the
// small panel of a bar. It hangs from what opened it and slides out from under it, is as wide as
// that or clearly wider, and stays in the window. Its rows are of the class "drop-row".
import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type HTMLAttributes, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import type { Place } from "./listPlace";
import { Railed } from "./Railed";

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
  // many is a list that takes several of its rows.
  many?: boolean;
  // hug keeps to the width of what is in it under a field that is wider, as a calendar has one width. With one that is
  // nearly as wide it takes the width of that, so that both edges are one line.
  hug?: boolean;
  // side is the field's side the pane keeps to when it is wider.
  side?: "left" | "right";
  // by is the field or the button it hangs from, which gets the keyboard back when a pane that held
  // it is gone.
  by: RefObject<HTMLElement | null>;
  // filter is the field over a long list. lit is the number of the row the arrows are on, -1 for
  // none; a list that has one is given its rows alone.
  filter?: ReactNode;
  lit?: number;
  // words is the text that a list is opened from while one goes on typing in it: it keeps the keyboard.
  words?: HTMLElement | null;
};

export function DropPane({ ref, at, min = 0, fixed, hug, many, side = "left", by, filter, lit, words, role, className = "", style, children, ...rest }: Props) {
  const id = useId();
  const listing = role === "listbox";
  // The keyboard is in the filter, or in the field the list is of, or else in the list itself: there
  // the row the arrows are on is named, as a screen reader tells a row by that alone.
  useLayoutEffect(() => {
    if (!listing) return;
    const pane = ref.current;
    const field = words ?? (by.current instanceof HTMLInputElement ? by.current : pane?.querySelector("input"));
    const opener = by.current;
    opener?.setAttribute("aria-controls", id);
    field?.setAttribute("aria-controls", id);
    if (!field) pane?.focus({ preventScroll: true });
    return () => {
      opener?.removeAttribute("aria-controls");
      words?.removeAttribute("aria-controls");
      if (opener !== field && pane?.contains(document.activeElement)) opener?.focus({ preventScroll: true });
    };
  }, [listing, by, ref, id, words]);
  // At every render, as the rows may be others under the same number.
  useLayoutEffect(() => {
    const row = listing ? ref.current?.querySelector("[data-active]") : null;
    const holds = words ?? (by.current instanceof HTMLInputElement ? by.current : (ref.current?.querySelector("input") ?? ref.current));
    if (!row || !holds) return;
    row.id = `${id}${lit}`;
    holds.setAttribute("aria-activedescendant", row.id);
    return () => {
      holds.removeAttribute("aria-activedescendant");
      row.removeAttribute("id");
    };
  });
  useEffect(() => {
    if (listing) ref.current?.querySelector("[data-active]")?.scrollIntoView({ block: "nearest" });
  }, [listing, lit, ref]);
  // The width its words ask for, measured once as it opens: a list that is searched keeps the
  // width it opened with.
  const natural = useRef(0);
  const [box, setBox] = useState<{ left: number; width: number } | null>(null);
  useLayoutEffect(() => {
    if (!at.width) return;
    const vw = document.documentElement.clientWidth;
    const EDGE = edge(vw);
    // What is in a sheet or a dialog keeps within it where it can.
    const within = by.current?.closest("[role=dialog], [role=alertdialog]")?.getBoundingClientRect();
    const [lo, hi] = [Math.max(EDGE, within?.left ?? 0), Math.min(vw - EDGE, within?.right ?? vw)];
    if (!natural.current) {
      // A list that is longer than it is high has its scroll bar beside the words, which does not ask for a width of its own.
      const rows = ref.current?.querySelector<HTMLElement>(".drop-rows");
      const bar = rows ? rows.offsetWidth - rows.clientWidth : 0;
      natural.current = fixed ? min : Math.max(min, Math.ceil((ref.current?.getBoundingClientRect().width ?? 0) + bar));
    }
    const want = hug && Math.abs(natural.current - at.width) < 48 ? at.width : hug && natural.current < at.width ? natural.current : natural.current <= at.width ? at.width : Math.max(natural.current, at.width + WIDER);
    // Cut by the window to nearly the field's own width it is as wide as the field: their edges almost met.
    const cut = Math.min(want, vw - 2 * EDGE);
    const width = cut > at.width && cut - at.width < WIDER ? at.width : cut;
    const right = at.left + at.width;
    // From the side asked for, from the other where it would run out of the window there, and
    // within the window in any case.
    let left = side === "left" ? at.left : right - width;
    if (left + width > hi && right - width >= lo) left = right - width;
    else if (left < lo && at.left + width <= hi) left = at.left;
    if (left + width > vw - EDGE) left = right - width;
    if (left < EDGE) left = Math.min(Math.max(EDGE, at.left), vw - EDGE - width);
    setBox((was) => (was?.left === left && was.width === width ? was : { left, width }));
  }, [at.left, at.width, min, fixed, hug, side, ref, by]);
  const place: CSSProperties = {
    left: box?.left ?? at.left,
    // Until it is measured it is as wide as its words.
    width: box?.width ?? "max-content",
    top: at.up ? undefined : at.top,
    bottom: at.up ? window.innerHeight - at.top : undefined,
    // Not before: what is known of the room is of the last time until the place is found again.
    maxHeight: box ? at.room : undefined,
  };
  // The list is the rows, and without a field over them the whole pane.
  const own = { role, id, "aria-multiselectable": many || undefined, "aria-label": rest["aria-label"] ?? (listing ? nameOf(by.current) : undefined) };
  const about = { ref, "data-up": at.up || undefined, "data-apart": at.apart || undefined, className: `drop ${className}`, style: { ...place, ...style } };
  return createPortal(
    filter ? (
      <div {...rest} {...about} aria-label={undefined}>
        {filter}
        <Railed>
          <div {...own} className="drop-rows">
            {children}
          </div>
        </Railed>
      </div>
    ) : (
      <div {...rest} {...about} {...own} tabIndex={listing ? -1 : rest.tabIndex}>
        {listing ? (
          <Railed>
            <div className="drop-rows">{children}</div>
          </Railed>
        ) : (
          children
        )}
      </div>
    ),
    document.body,
  );
}

// nameOf is what a field is called by the label it has in its form.
const nameOf = (field: HTMLElement | null): string | undefined => (field instanceof HTMLInputElement || field instanceof HTMLButtonElement ? field.labels?.[0]?.textContent?.trim() : undefined) || undefined;
