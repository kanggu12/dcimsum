// A button with a small panel under it, or over it where there is no room under: a few switches,
// a short list, as rows of a "drop-rows". It stands at the end of <body>, over everything, so the
// keyboard is taken to it as it opens, goes through it with the arrows, and goes back with Escape or
// past its end.
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { DropPane } from "./DropPane";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

// children can be a function, which is given what closes the panel.
export function Drop({ name, button, className = "", title, children }: { name: string; button: ReactNode; className?: string; title?: string; children: ReactNode | ((close: () => void) => ReactNode) }) {
  const [open, setOpen] = useState(false);
  const by = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, by, panel, ".glass");
  useEscape(() => (setOpen(false), by.current?.focus()), open);
  const stops = () => [...(panel.current?.querySelectorAll<HTMLElement>("button, a[href], input") ?? [])];
  // One that is only read has nothing to stand on but itself.
  useEffect(() => {
    if (open) (stops()[0] ?? panel.current)?.focus({ preventScroll: true });
  }, [open]);
  const keys = (e: KeyboardEvent) => {
    const all = stops();
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Tab") {
      if (all[at + (e.shiftKey ? -1 : 1)]) return;
      // Tab goes on from the button, and with Shift ends on it.
      setOpen(false);
      by.current?.focus();
      if (e.shiftKey) e.preventDefault();
      return;
    }
    const to = { ArrowDown: at + 1, ArrowUp: at - 1 }[e.key];
    if (to === undefined || !all.length) return;
    e.preventDefault();
    e.stopPropagation();
    all[(to + all.length) % all.length]?.focus();
  };
  return (
    <>
      <button ref={by} type="button" className={`btn btn-quiet ${className}`} title={title} aria-label={title} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
        {button}
      </button>
      {open && (
        <DropPane ref={panel} at={pos} by={by} role="dialog" aria-label={name} min={190} tabIndex={-1} onKeyDown={keys}>
          {typeof children === "function" ? children(() => setOpen(false)) : children}
        </DropPane>
      )}
    </>
  );
}
