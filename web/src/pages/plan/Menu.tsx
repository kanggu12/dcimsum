// The menu of the right mouse button, and of the keyboard's menu key: what can be done to the
// thing under the pointer, at the pointer. Every line of it is a button or a key elsewhere too,
// and shows that key.
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useEscape, useFocusLayer } from "../../components/Layer";
import { BAR } from "../../lib/bar";

// A line of the menu; null is the rule between two groups of them.
export type MenuItem = { label: string; keys?: string; icon?: ReactNode; danger?: boolean; off?: boolean; onPick: () => void } | null;

export function PlanMenu({ at, title, items, onClose }: { at: { x: number; y: number }; title: string; items: MenuItem[]; onClose: () => void }) {
  const card = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const onTab = useFocusLayer(card);
  useEscape(onClose);
  // At the pointer, and over it or to its left where the window ends.
  useLayoutEffect(() => {
    const { width, height } = card.current!.getBoundingClientRect();
    setPlace({
      left: at.x + width > window.innerWidth - 8 ? Math.max(8, at.x - width) : at.x,
      top: at.y + height > window.innerHeight - 8 ? Math.max(BAR + 8, at.y - height) : at.y,
    });
  }, [at]);
  const rows = () => [...card.current!.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
  // Once it stands where it is to be seen, as what is hidden takes no keyboard.
  useEffect(() => {
    if (place) rows()[0]?.focus({ preventScroll: true });
  }, [place]);
  // The browser's own menu would lie over this one: on some systems the menu key asks for it
  // when it is let go of.
  useEffect(() => {
    const stop = (e: Event) => e.preventDefault();
    window.addEventListener("contextmenu", stop, true);
    return () => window.removeEventListener("contextmenu", stop, true);
  }, []);
  const onKeyDown = (e: React.KeyboardEvent) => {
    const list = rows();
    const n = list.indexOf(document.activeElement as HTMLButtonElement);
    const to = { ArrowDown: n + 1, ArrowUp: n - 1, Home: 0, End: list.length - 1 }[e.key];
    if (to === undefined) return onTab(e);
    e.preventDefault();
    list[(to + list.length) % list.length]?.focus();
  };
  // No rule first, last or twice in a row, whatever lines were left out.
  const lines = items.filter((i, n) => i || (items.slice(0, n).some(Boolean) && items.slice(n + 1).some(Boolean) && items[n - 1]));
  return createPortal(
    <>
      <div className="fixed inset-0 z-[70]" onPointerDown={onClose} />
      <div
        ref={card}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        data-plan-menu=""
        onKeyDown={onKeyDown}
        className="panel fixed z-[71] min-w-[216px] rounded-[var(--r-md)] py-1.5 outline-none"
        style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? undefined : "hidden", boxShadow: "var(--shadow)" }}
      >
        <div className="max-w-[260px] truncate px-3 pt-1 pb-1.5 text-xs text-ink-2">{title}</div>
        {lines.map((i, n) =>
          i ? (
            <button
              key={i.label}
              type="button"
              disabled={i.off}
              onClick={() => {
                onClose();
                i.onPick();
              }}
              className={`flex h-8 w-full items-center gap-2.5 px-3 text-left outline-none disabled:text-ink-3 enabled:hover:bg-[var(--hover)] enabled:focus-visible:bg-[var(--hover)] pointer-coarse:h-11 ${i.danger ? "enabled:text-bad" : ""}`}
            >
              <span className="flex w-4 flex-none justify-center">{i.icon}</span>
              <span className="min-w-0 flex-1 truncate">{i.label}</span>
              {i.keys && <span className="mono flex-none text-xs text-ink-2 pointer-coarse:hidden">{i.keys}</span>}
            </button>
          ) : (
            <div key={`rule${n}`} className="my-1.5 border-t border-line" />
          ),
        )}
      </div>
    </>,
    document.body,
  );
}
