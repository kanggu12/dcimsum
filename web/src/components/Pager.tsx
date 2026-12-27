// What turns the pages of a list, and what brings more of one: the same look wherever a list has either.
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp } from "lucide-react";
import { Fragment, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { useT } from "../i18n";
import { useMatch } from "../lib/match";
import { pagesOf } from "../lib/pagenumbers";

// Pager is "51-100 of 640" and the pages by their numbers, the one that is open as a block of ink as in the menu of the
// bar. At the foot of a list (ListFoot) the two stand at its sides, and the line over them says how far down the list the
// page is. children stands beside the rows it says, and always is one that is there for them with a single page as well. open is a list that
// goes on past what is known of it: there is a next page, and nobody says how many.
export function Pager({ offset, limit, total, onChange, always, open, children }: { offset: number; limit: number; total: number; onChange: (offset: number) => void; always?: boolean; open?: boolean; children?: ReactNode }) {
  const { t } = useT();
  const page = Math.floor(offset / limit) + 1;
  const known = Math.ceil(total / limit);
  // Past the last that is known there is one more, at the least.
  const pages = open ? Math.max(known, page + 1) : known;
  const wide = useMatch("(min-width: 640px)");
  const nav = useRef<HTMLElement>(null);
  // Which gap between the numbers is a field now, to type a page into.
  const [asked, setAsked] = useState("");
  // At the first and the last page the button that led there is off, and a button that is off lets go of the keyboard: the
  // other one has it then. A number that was pressed has it at its new place, and what was typed at the page it led to.
  const held = useRef<"step" | "number" | null>(null);
  const go = (to: number, how: "step" | "number") => {
    held.current = how;
    setAsked("");
    onChange((Math.max(1, Math.min(pages, to)) - 1) * limit);
  };
  const turn = (e: MouseEvent<HTMLButtonElement>, to: number, how: "step" | "number") => {
    const has = document.activeElement === e.currentTarget;
    go(to, how);
    if (!has) held.current = null;
  };
  useLayoutEffect(() => {
    const how = held.current;
    if (!how || !nav.current) return;
    held.current = null;
    const all = [...nav.current.querySelectorAll("button")];
    const [prev, next] = [all[0], all.at(-1)];
    const now = document.activeElement;
    if (now && now !== document.body && !nav.current.contains(now)) return;
    if (how === "number") nav.current.querySelector<HTMLElement>("[aria-current]")?.focus({ preventScroll: true });
    else if (next?.disabled) prev?.focus({ preventScroll: true });
    else if (prev?.disabled) next?.focus({ preventScroll: true });
  }, [page]);
  if (total <= limit && !always) return null;
  // The range in the words of the language, with its figures as the first thing seen of it.
  const range = `${offset + 1}-${Math.min(total, offset + limit)}`;
  const [before, after] = t("pager.range", { from: offset + 1, to: Math.min(total, offset + limit), total }).split(range);
  return (
    <div className="pager">
      <div className="pager-line" hidden={open} aria-hidden="true" style={{ "--of": pages, "--at": pages > 1 ? (page - 1) / (pages - 1) : 0 } as React.CSSProperties} />
      <span className="pager-range">
        {/* On a phone the head of the page alone says how many there are. */}
        {!open && <span className="max-sm:sr-only">{before}</span>}
        <b>{range}</b>
        {!open && <span className="max-sm:sr-only">{after}</span>}
      </span>
      {children}
      <nav ref={nav} hidden={pages < 2} className="pager-pages" aria-label={t("pager.label")}>
        <button type="button" className="pager-step" disabled={page <= 1} onClick={(e) => turn(e, page - 1, "step")} aria-label={t("pager.prev")} title={t("pager.prev")}>
          <ChevronLeft size={16} />
        </button>
        {(open ? [] : pagesOf(page, pages, wide ? 7 : 5)).map((p) =>
          typeof p === "number" ? (
            <button key={p} type="button" className="pager-page" aria-current={p === page ? "page" : undefined} aria-label={t("pager.nth", { page: p })} onClick={(e) => p !== page && turn(e, p, "number")}>
              {p}
            </button>
          ) : (
            <Fragment key={p}>
              {asked === p ? (
                <input
                  className="field pager-field"
                  autoFocus
                  inputMode="numeric"
                  maxLength={String(pages).length}
                  aria-label={t("pager.go")}
                  onBlur={() => setAsked("")}
                  onKeyDown={(e) => {
                    const to = Number(e.currentTarget.value);
                    if (e.key === "Enter" && to >= 1) go(Math.round(to), "number");
                    else if (e.key === "Escape") {
                      e.stopPropagation();
                      setAsked("");
                    }
                  }}
                  onInput={(e) => void (e.currentTarget.value = e.currentTarget.value.replace(/\D/g, ""))}
                />
              ) : (
                <button type="button" className="pager-page pager-gap" onClick={() => setAsked(p)} aria-label={t("pager.go")} title={t("pager.go")}>
                  …
                </button>
              )}
            </Fragment>
          ),
        )}
        <button type="button" className="pager-step" disabled={page >= pages} onClick={(e) => turn(e, page + 1, "step")} aria-label={t("pager.next")} title={t("pager.next")}>
          <ChevronRight size={16} />
        </button>
      </nav>
    </div>
  );
}

// MoreRow is the last line of a list that has more, or that is folded again: all of it can be pressed, as a row can.
export function MoreRow({ children, busy, up, className = "", onClick }: { children: ReactNode; busy?: boolean; up?: boolean; className?: string; onClick: () => void }) {
  const { t } = useT();
  const Icon = up ? ChevronUp : ChevronDown;
  return (
    <button type="button" className={`more-row ${className}`} data-busy={busy || undefined} data-up={up || undefined} disabled={busy} onClick={onClick}>
      {busy ? t("loading") : children}
      <Icon size={14} aria-hidden="true" />
    </button>
  );
}
