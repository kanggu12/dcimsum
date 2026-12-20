// A button with a small panel under it, or over it where there is no room under: a few switches,
// a short list, as rows of a "drop-rows". It stands at the end of <body>, over everything, and Escape
// gives the focus back.
import { useRef, useState, type ReactNode } from "react";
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
  return (
    <>
      <button ref={by} type="button" className={`btn btn-quiet ${className}`} title={title} aria-label={title} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
        {button}
      </button>
      {open && (
        <DropPane ref={panel} at={pos} role="dialog" aria-label={name} min={190}>
          {typeof children === "function" ? children(() => setOpen(false)) : children}
        </DropPane>
      )}
    </>
  );
}
