// A button with a small panel under it, or over it where there is no room under: a few switches,
// a short list. It stands at the end of <body>, over everything, and Escape gives the focus back.
import { useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

// children can be a function, which is given what closes the panel.
export function Drop({ name, button, className = "", title, need = 260, children }: { name: string; button: ReactNode; className?: string; title?: string; need?: number; children: ReactNode | ((close: () => void) => ReactNode) }) {
  const [open, setOpen] = useState(false);
  const by = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, by, panel, need, ".glass");
  useEscape(() => (setOpen(false), by.current?.focus()), open);
  return (
    <>
      <button ref={by} type="button" className={`btn btn-quiet ${className}`} title={title} aria-label={title} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
        {button}
      </button>
      {open &&
        createPortal(
          <div
            ref={panel}
            role="dialog"
            aria-label={name}
            className="panel fixed z-[80] flex min-w-[190px] flex-col gap-2.5 rounded-[var(--r-md)] p-3 [animation:menu-in_220ms_var(--spring)]"
            style={{ left: pos.left, top: pos.up ? undefined : pos.top, bottom: pos.up ? window.innerHeight - pos.top : undefined, boxShadow: "var(--shadow)" }}
          >
            {typeof children === "function" ? children(() => setOpen(false)) : children}
          </div>,
          document.body,
        )}
    </>
  );
}
