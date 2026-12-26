// A button that opens a short list of actions under it: what a page can also do, for the actions
// that do not need a button of their own in its head. bare shows the sign alone; onOpen is called
// as the list opens.
import { Check, Ellipsis, type LucideIcon } from "lucide-react";
import { Fragment, useEffect, useRef, useState } from "react";
import { DropPane } from "./DropPane";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

// rule draws a line over an action, to set it and those under it apart; hint is a line under it.
// danger is for what cannot be taken back: red, as the button of it is. on is for one of a few to
// choose from, true for the one that is chosen.
export type Action = { label: string; hint?: string; icon: LucideIcon; run: () => void; rule?: boolean; danger?: boolean; on?: boolean; disabled?: boolean };

// With bare, the button is its icon alone and the label its name; with "phone", only there. home puts
// the keyboard where it was before the menu, in the place of the button, when that is somewhere that
// waits for it: the console a menu belongs to.
export function MoreMenu({ label, actions, icon: Icon = Ellipsis, disabled, title, className = "", iconClass, bare, onOpen, home }: { label: string; actions: Action[]; icon?: LucideIcon; disabled?: boolean; title?: string; className?: string; iconClass?: string; bare?: boolean | "phone"; onOpen?: () => void; home?: () => void }) {
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list, undefined, true);
  const close = () => {
    setOpen(false);
    if (home) home();
    else button.current?.focus();
  };
  useEscape(close, open);
  // The keyboard starts on the first action.
  useEffect(() => {
    if (open) list.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
  }, [open]);
  // The arrows go round the actions; Tab leaves the list, which closes.
  const keys = (e: React.KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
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
        <Icon size={14} className={iconClass} /> {bare === "phone" ? <span className="hidden sm:inline">{label}</span> : !bare && label}
      </button>
      {open && (
        <DropPane ref={list} at={pos} by={button} role="menu" aria-label={label} min={180} onKeyDown={keys}>
          <div className="drop-rows">
            {actions.map((a) => (
              <Fragment key={a.label}>
                {a.rule && <div role="separator" className="drop-line" />}
                <button
                  type="button"
                  role={a.on === undefined ? "menuitem" : "menuitemradio"}
                  aria-checked={a.on}
                  disabled={a.disabled}
                  data-danger={a.danger || undefined}
                  className="drop-row"
                  onClick={() => {
                    close();
                    a.run();
                  }}
                >
                  <a.icon size={14} />
                  <span className="min-w-0 flex-1">
                    {a.label}
                    {a.hint && <span className="drop-under">{a.hint}</span>}
                  </span>
                  {a.on && <Check size={14} className="drop-check" />}
                </button>
              </Fragment>
            ))}
          </div>
        </DropPane>
      )}
    </>
  );
}
