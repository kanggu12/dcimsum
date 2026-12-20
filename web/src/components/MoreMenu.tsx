// A button that opens a short list of actions under it: what a page can also do, for the actions
// that do not need a button of their own in its head. bare shows the sign alone; onOpen is called
// as the list opens.
import { Ellipsis, type LucideIcon } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

// rule draws a line over an action, to set it and those under it apart; hint is a line under it.
export type Action = { label: string; hint?: string; icon: LucideIcon; run: () => void; rule?: boolean };

// With bare, the button is its icon alone and the label its name; with "phone", only there.
export function MoreMenu({ label, actions, icon: Icon = Ellipsis, disabled, title, className = "", iconClass, bare, onOpen }: { label: string; actions: Action[]; icon?: LucideIcon; disabled?: boolean; title?: string; className?: string; iconClass?: string; bare?: boolean | "phone"; onOpen?: () => void }) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list, actions.length * 32 + 20 * (1 + actions.filter((a) => a.hint).length) + 9 * actions.filter((a) => a.rule).length);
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
      <button ref={button} type="button" className={`btn ${bare === "phone" ? "btn-icon-phone" : ""} ${className}`} disabled={disabled} title={title ?? (bare ? label : undefined)} aria-label={bare ? label : undefined} aria-haspopup="menu" aria-expanded={open} onClick={() => (open || onOpen?.(), setOpen(!open))}>
        <Icon size={15} className={iconClass} /> {bare === "phone" ? <span className="hidden sm:inline">{label}</span> : !bare && label}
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
                // From the button's right edge where the list would run out of the window, but not
                // so far that it runs out of it on the left.
                ...(pos.left + 240 > window.innerWidth - 8 ? { right: Math.max(8, Math.min(window.innerWidth - pos.left - pos.width, window.innerWidth - 248)) } : { left: pos.left }),
                top: pos.up ? undefined : pos.top,
                bottom: pos.up ? window.innerHeight - pos.top : undefined,
                minWidth: Math.max(200, pos.width),
                boxShadow: "var(--shadow)",
              }}
              onKeyDown={keys}
            >
              {actions.map((a) => (
                <Fragment key={a.label}>
                  {a.rule && <div role="separator" className="my-1 border-t border-line" />}
                  <button
                    type="button"
                    role="menuitem"
                    className="flex min-h-8 w-full items-center gap-2.5 px-3 py-1 text-left whitespace-nowrap outline-none hover:bg-[var(--hover)] focus-visible:bg-[var(--hover)]"
                    onClick={() => {
                      close();
                      a.run();
                    }}
                  >
                    <a.icon size={14} className="flex-none text-ink-3" />
                    {a.hint ? (
                      <span>
                        {a.label}
                        <span className="block max-w-[260px] whitespace-normal text-ink-3">{a.hint}</span>
                      </span>
                    ) : (
                      a.label
                    )}
                  </button>
                </Fragment>
              ))}
            </div>
          </>,
          document.body,
        )}
    </>
  );
}
