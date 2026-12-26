// A list of the page, in its pane: as long as its rows, so that the window is all that scrolls. Its head goes along under
// the bar while its rows pass under that, and what turns its pages (ListFoot) stands at the foot of the window until the
// list ends (.list-rows and .list-foot in app.css). The pane is clipped (overflow-clip) and not hidden: what is hidden
// scrolls in itself for the browser, and holds the head.
import { type ReactNode, useLayoutEffect, useRef } from "react";
import { useLocation, useNavigationType } from "react-router";
import { BAR } from "../lib/bar";
import { seenAt } from "../lib/liststand";

// What an address says beside which rows a list has: its columns, and what of it is open in a sheet or marked.
const BESIDE = ["cols", "ack", "add", "at", "cable", "edit", "fail", "fill", "ids", "model", "month", "new", "op", "part", "photo", "provider", "reservation", "try", "view"];

// given is what the rows are by, where the address says something else as well, or nothing of them.
export function ListBox({ children, of: given, className = "" }: { children: ReactNode; of?: string; className?: string }) {
  const box = useRef<HTMLDivElement>(null);
  const stand = useRef<ReturnType<typeof seenAt> | null>(null);
  useLayoutEffect(() => {
    const at = (stand.current = seenAt(box.current!));
    return at.end;
  }, []);
  // The table may be another one: the blocks that waited have one of their own.
  useLayoutEffect(() => stand.current?.look());

  // Another filter, order or page of the list begins at its head, where that is out of sight. Going back is where the
  // window was (lib/softly.ts).
  const { search } = useLocation();
  const back = useNavigationType() === "POP";
  const rows = new URLSearchParams(search);
  for (const name of BESIDE) rows.delete(name);
  const of = given ?? rows.toString();
  const was = useRef(of);
  useLayoutEffect(() => {
    if (was.current === of) return;
    was.current = of;
    const top = box.current!.getBoundingClientRect().top;
    if (!back && top < BAR) window.scrollTo(0, Math.round(window.scrollY + top - BAR));
  }, [of, back]);
  return (
    <div ref={box} className={`list-rows ${className}`}>
      {/* The glass of the head. */}
      <div className="list-glass" aria-hidden="true" />
      {children}
    </div>
  );
}

// ListFoot is what turns the pages of a list, or brings more of it, right under its ListBox in the same pane.
export function ListFoot({ children, middle }: { children: ReactNode; middle?: boolean }) {
  return <div className={`list-foot -mt-px flex border-t border-line px-4 py-2 sm:px-5 ${middle ? "justify-center" : "justify-end"}`}>{children}</div>;
}
