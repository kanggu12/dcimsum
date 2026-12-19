// A button that opens a short list of actions under it: what a page can also do, for the actions
// that do not need a button of their own in its head.
import { Ellipsis, type LucideIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

export type Action = { label: string; icon: LucideIcon; run: () => void };

export function MoreMenu({ label, actions }: { label: string; actions: Action[] }) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list, actions.length * 32 + 20);
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };
  useEscape(close, open);
  // The keyboard starts on the first action.
  useEffect(() => {
    if (open) list.current?.querySelector("button")?.focus({ preventScroll: true });
  }, [open]);
  // The arrows go round the actions; Tab leaves the list, which closes.
  const keys = (e: React.KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll("button") ?? [])];
    const at = all.indexOf(document.activeElement as HTMLButtonElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: all.length - 1 }[e.key];
    if (e.key === "Tab") return close();
    if (to === undefined) return;
    e.preventDefault();
    all[(to + all.length) % all.length]?.focus();
  };
  return (
    <>
      <button ref={button} type="button" className="btn" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Ellipsis size={15} /> {label}
      </button>
      {open &&
        createPortal(
          <>
            {/* The page steps back under the list, as it does under a menu of the bar: the list
                lies over its fields and panels. */}
            <div className="fixed inset-0 z-[44] bg-[var(--scrim-soft)] [animation:fade-in_200ms]" />
            <div
              ref={list}
              role="menu"
              aria-label={label}
              className="panel fixed z-[45] rounded-[var(--r-md)] py-1 [animation:menu-in_220ms_var(--spring)]"
              style={{
                // From the button's right edge where the list would run out of the window.
                ...(pos.left + 240 > window.innerWidth - 8 ? { right: Math.max(8, window.innerWidth - pos.left - pos.width) } : { left: pos.left }),
                top: pos.up ? undefined : pos.top,
                bottom: pos.up ? window.innerHeight - pos.top : undefined,
                minWidth: Math.max(200, pos.width),
                boxShadow: "var(--shadow)",
              }}
              onKeyDown={keys}
            >
              {actions.map((a) => (
                <button
                  key={a.label}
                  type="button"
                  role="menuitem"
                  className="flex h-8 w-full items-center gap-2.5 px-3 text-left whitespace-nowrap outline-none hover:bg-[var(--hover)] focus-visible:bg-[var(--hover)]"
                  onClick={() => {
                    close();
                    a.run();
                  }}
                >
                  <a.icon size={14} className="flex-none text-ink-3" />
                  {a.label}
                </button>
              ))}
            </div>
          </>,
          document.body,
        )}
    </>
  );
}
