// Layers that float over the page: the side sheet, the dialog and the toasts. They are put at
// the end of <body>, so that no sticky bar or clipped pane can trap them under a scrim.
import { X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ApiError } from "../api/client";
import { useT } from "../i18n";
import { useGiveWay } from "../lib/giveway";
import { ProblemLine } from "./Bits";
import { withCode } from "./Code";
import { composing } from "./listKeys";

// useEscape calls fn when Escape is pressed, for the top-most layer only.
const escapeStack: (() => void)[] = [];
export function useEscape(fn: () => void, active = true) {
  const ref = useRef(fn);
  ref.current = fn;
  // With the layer itself, not a moment after it is drawn: an Escape that was pressed as it came was lost.
  useLayoutEffect(() => {
    if (!active) return;
    const entry = () => ref.current();
    escapeStack.push(entry);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && escapeStack[escapeStack.length - 1] === entry) {
        e.stopPropagation();
        entry();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      escapeStack.splice(escapeStack.indexOf(entry), 1);
    };
  }, [active]);
}

// openers is what had the keyboard before each open layer, by the layer's element.
const openers = new WeakMap<Element, HTMLElement | null>();

// openerBehind is what opened the layer that el is in, for a layer that takes that one's place.
function openerBehind(el: Element | null): HTMLElement | null {
  for (let e = el; e; e = e.parentElement) if (openers.has(e)) return openers.get(e) ?? null;
  return null;
}

// toPage puts the keyboard at the beginning of the page when what opened a layer went with what was done in it, as the bar
// of the devices that were picked does: the next Tab was at the top of the window, in front of the menu.
function toPage() {
  if (document.activeElement === document.body) document.getElementById("main")?.focus({ preventScroll: true });
}

// useFocusLayer keeps the keyboard in an open layer: it starts inside (on a field the layer
// focuses itself, or on the layer), Tab and Shift+Tab go round inside it, and when the layer
// closes the keyboard goes back to what had it before, often the row or button that opened it.
// Without it Tab walked out to the page under the shade, and Escape left the keyboard on <body>.
// leaving is set while the layer plays its way out: the keyboard goes back as that starts, as a
// shortcut pressed right after Escape went to a field of the sheet on its way out and was lost.
// gave is set by a layer that goes for something that came to the front: that has the keyboard, and keeps it.
export function useFocusLayer(panel: React.RefObject<HTMLElement | null>, leaving = false, gave?: React.RefObject<boolean>) {
  // What had the keyboard is read while rendering: by the time an effect runs, a field of the
  // layer with autoFocus has taken it already.
  const [opener] = useState(() => (document.activeElement instanceof HTMLElement ? document.activeElement : null));
  // A sheet that takes the place of one that waited for its data has the keyboard from there, and that
  // sheet is gone by the time this one closes: the keyboard goes back to what opened the first one.
  const [behind] = useState(() => openerBehind(opener));
  // Given back once only: what opened during the way out (the search) has the keyboard by the time
  // the layer is gone, and keeps it.
  const given = useRef(false);
  useEffect(() => {
    if (!leaving || given.current) return;
    given.current = true;
    if (gave?.current) return;
    const to = opener?.isConnected ? opener : behind;
    if (to?.isConnected) to.focus({ preventScroll: true });
    // With no opener left on the page the field in the layer still lets go of it.
    else {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
      toPage();
    }
  }, [leaving, opener, behind, gave]);
  useEffect(() => {
    // Only when nothing inside has it: taking it always moved it off the field a form had just
    // focused, so the first keys typed went nowhere.
    const box = panel.current;
    if (box) openers.set(box, opener?.isConnected ? opener : behind);
    if (box && !box.contains(document.activeElement)) box.focus({ preventScroll: true });
    return () => {
      // Back to the opener if it is still on the page, or else to what opened the layer it was in;
      // but not out of a layer that took this one's place, whose first field has it by now: a name
      // typed right after the way of adding was changed went nowhere.
      const to = opener?.isConnected ? opener : behind;
      if (given.current || document.activeElement?.closest('[aria-modal="true"]')) return;
      if (to?.isConnected) to.focus({ preventScroll: true });
      else toPage();
    };
  }, [panel, opener, behind]);
  // onKeyDown goes on the layer's element: Tab from its last stop goes to its first, Shift+Tab
  // from its first (or from the layer itself) to its last.
  return (e: React.KeyboardEvent) => {
    const box = panel.current;
    // The key's own target, or where a handler before this one put the keyboard: Tab in the list
    // of a combo (at the end of <body>) gives it back to the combo's button in the layer first,
    // and the turn round from the last stop to the first still applies from there.
    const inside = !!box && (box.contains(e.target as Node) || box.contains(document.activeElement));
    if (e.key !== "Tab" || !box || !inside) return;
    // A layer opened from this one (a dialog over a sheet) is in the sheet's React tree, so its
    // keys come here too; it keeps its own keyboard.
    e.stopPropagation();
    const stops = [...box.querySelectorAll<HTMLElement>(focusable)].filter((el) => el.offsetParent !== null || el === document.activeElement);
    if (!stops.length) {
      e.preventDefault();
      return;
    }
    const first = stops[0]!;
    const last = stops[stops.length - 1]!;
    if (e.shiftKey && (document.activeElement === first || document.activeElement === box)) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };
}

// useLeave plays a layer's way out before it goes: leave() marks it leaving, and onClose follows
// when the animation has had its time. A layer its owner takes away at once (a saved form) just
// goes.
function useLeave(onClose: () => void, ms: number): [boolean, () => void] {
  const [leaving, setLeaving] = useState(false);
  const done = useRef(onClose);
  done.current = onClose;
  const leave = useCallback(() => {
    setLeaving((was) => {
      if (!was) window.setTimeout(() => done.current(), ms);
      return true;
    });
  }, [ms]);
  return [leaving, leave];
}

// What Tab stops on: what a person can press or type in, and nothing turned off or taken out.
const focusable = 'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), textarea:not([disabled]), select:not([disabled]), [contenteditable="true"], [tabindex]:not([tabindex="-1"])';

// Sheet is a card at the right edge of the window, 12 px from it and from the header bar over it, for a form or a
// summary next to the list it came from; on a phone it comes up from the foot. It is read, so it
// is opaque. It glides in, and out again when closed.
// enterGoes lets Enter in a field of a layer do what its main button does, as in any form, and in
// a field of several lines Ctrl or Cmd with it. A field that has its own use for the key (a list
// that is open, a tag being typed) says so by preventing it; a form in the layer has its own way;
// and one that only filters a list (data-find) sends nothing: looking for a second device to put
// in a rack, Enter put in the first and closed the sheet.
function enterGoes(e: React.KeyboardEvent, panel: HTMLElement | null) {
  const el = e.target;
  if (e.key !== "Enter" || e.defaultPrevented || composing(e) || !(el instanceof HTMLElement) || !panel?.contains(el)) return;
  const line = el instanceof HTMLInputElement && !["button", "checkbox", "file", "radio"].includes(el.type) && !el.form && !("find" in el.dataset);
  if (!line && !((el instanceof HTMLTextAreaElement || el.isContentEditable) && (e.ctrlKey || e.metaKey))) return;
  e.preventDefault();
  panel.querySelector<HTMLButtonElement>("[data-foot] .btn-primary:not(:disabled)")?.click();
}

export function Sheet({
  title,
  subtitle,
  onClose,
  hold,
  problem,
  step,
  footer,
  children,
  width = 520,
  still,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  onClose: () => void;
  // still opens it where it stands, with no glide in: for a sheet that takes the place of one that
  // waited for what it shows and glided in already.
  still?: boolean;
  // hold is asked first when the sheet is closed by Escape, a click beside it or its close
  // button: true keeps it open (a form with changes asks before it goes). Asked after it had
  // glided out, the question would stand over nothing, and "Stay" would keep a sheet unseen.
  hold?: () => boolean;
  // problem is what the last save was refused for. The sheet then goes to the first field that
  // says so: below the fold, a refused form looked as if its button had done nothing.
  problem?: unknown;
  // step is which of its steps the sheet is at. Another one is read from its top, however far down
  // the one before it was left.
  step?: number;
  footer?: ReactNode;
  children: ReactNode;
  width?: number;
}) {
  const { t } = useT();
  const [leaving, glide] = useLeave(onClose, 200);
  const holdRef = useRef(hold);
  holdRef.current = hold;
  const leave = useCallback(() => {
    if (!holdRef.current?.()) glide();
  }, [glide]);
  useEscape(leave);
  const gave = useRef(false);
  useGiveWay(() => {
    if (holdRef.current?.()) return;
    gave.current = true;
    glide();
  });
  const panel = useRef<HTMLElement>(null);
  const onKeyDown = useFocusLayer(panel, leaving, gave);
  const body = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!problem) return;
    const said = body.current?.querySelector<HTMLElement>(".error-text");
    const field = said?.parentElement;
    // Said at the top of the form instead (a refusal of no one field), that is where to look.
    if (!field) return void body.current?.scrollTo({ top: 0 });
    field.scrollIntoView({ block: "center" });
    (field.querySelector<HTMLElement>("[contenteditable=true]") ?? field.querySelector<HTMLElement>("input, textarea, select, button"))?.focus({ preventScroll: true });
  }, [problem]);
  useEffect(() => void body.current?.scrollTo({ top: 0 }), [step]);
  // The title names the sheet for a screen reader, as it does for the eye.
  const titleId = useId();
  return createPortal(
    <>
      <div
        className={`fixed inset-x-0 top-12 bottom-0 z-40 veil ${leaving ? "[animation:fade-out_200ms_ease-in_forwards]" : still ? "" : "[animation:fade-in_200ms]"}`}
        onClick={leave}
      />
      <aside
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        onKeyDown={(e) => (enterGoes(e, panel.current), onKeyDown(e))}
        // Clipped and not hidden: what is hidden is still scrolled to bring a field into sight, and the head with the button
        // that closes it went out at the top of a phone.
        className={`fixed inset-x-0 top-[60px] bottom-[var(--keys)] z-50 glass-sheet flex flex-col overflow-clip rounded-t-[var(--r-xl)] pb-[max(0px,calc(env(safe-area-inset-bottom,0px)-var(--keys)))] outline-none sm:right-[max(12px,env(safe-area-inset-right,0px))] sm:bottom-[max(12px,env(safe-area-inset-bottom,0px),var(--keys))] sm:left-auto sm:pb-0 sm:w-[min(var(--w),calc(100vw-24px))] sm:rounded-[var(--r-xl)] ${
          leaving ? "[animation:sheet-down_200ms_ease-in_forwards] sm:[animation:sheet-out_200ms_ease-in_forwards]" : still ? "" : "[animation:sheet-up_380ms_var(--glide)] sm:[animation:sheet-in_380ms_var(--glide)]"
        }`}
        style={{ "--w": `${width}px` } as React.CSSProperties}
      >
        {/* The words of its last line stand as far from the rule as the title's capitals from the top: a
            second line has less under it than the button beside the title leaves under one. */}
        <header className={`flex items-start gap-3 px-5 pt-4 ${subtitle ? "pb-4" : "pb-3"}`}>
          <div className="min-w-0 flex-1">
            <h2 id={titleId} className="truncate">
              {title}
            </h2>
            {subtitle && <div className="mt-0.5 text-ink-3">{subtitle}</div>}
          </div>
          {/* 4 px up, so the 30 px button's middle meets the title's first line (22 px); 9 on a touch screen,
              where it is 40. Its sign ends where the fields under it do. */}
          <button className="btn btn-quiet btn-icon -mt-1 -mr-2 pointer-coarse:-mt-[9px] pointer-coarse:-mr-3" onClick={leave} aria-label={t("action.close")} title={t("action.close")}>
            <X size={16} />
          </button>
        </header>
        {/* What is brought into sight keeps the padding under it: a test's result came to lie on
            the foot of the sheet. Words begin 16 px down, as their line has 5 px over the capitals;
            what stands last is a field as a rule, and its edge is 20 px from the foot. */}
        <div ref={body} className="min-h-0 flex-1 scroll-pt-4 scroll-pb-5 overflow-y-auto border-t border-line px-5 pt-4 pb-5">
          {children}
        </div>
        {/* Buttons 12 px apart, as in a page's head; more than a phone has room for take a second line. */}
        {footer && <footer data-foot="" className="flex flex-wrap items-center justify-end gap-3 border-t border-line px-5 py-3">{footer}</footer>}
      </aside>
    </>,
    document.body,
  );
}

// Dialog asks one thing in the middle of the window: a confirmation, a choice.
export function Dialog({
  title,
  children,
  actions,
  onClose,
  keep,
  hold,
  cross,
  width = 440,
}: {
  title: ReactNode;
  children?: ReactNode;
  // cross gives it the sign to close it with, for one whose buttons all do something else.
  cross?: boolean;
  actions: ReactNode;
  onClose: () => void;
  // width is the most it takes, in pixels.
  width?: number;
  // hold is asked first, as the sheet's: true keeps the dialog open (its change is under way).
  // Faded out before it was asked, a dialog whose change was then refused lay over the whole
  // window unseen, and nothing could be pressed until the page was read again.
  hold?: () => boolean;
  // keep makes a click beside the dialog and Escape do nothing: for one that shows something
  // only once, which a slipped key would throw away. Its own button closes it.
  keep?: boolean;
}) {
  const { t } = useT();
  // Escape is still taken by a dialog that keeps: the sheet under it must not close instead.
  const [leaving, fade] = useLeave(onClose, 160);
  const leave = () => {
    if (!hold?.()) fade();
  };
  useEscape(keep ? () => {} : leave);
  const panel = useRef<HTMLDivElement>(null);
  const onKeyDown = useFocusLayer(panel, leaving);
  const titleId = useId();
  return createPortal(
    <div
      className={`fixed inset-0 z-[60] grid place-items-center veil p-4 pb-[max(16px,var(--keys))] ${leaving ? "[animation:fade-out_160ms_ease-in_forwards]" : "[animation:fade-in_160ms]"}`}
      onMouseDown={keep ? undefined : leave}
    >
      <div
        ref={panel}
        tabIndex={-1}
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={titleId}
        onKeyDown={(e) => (enterGoes(e, panel.current), onKeyDown(e))}
        // The thickest glass, as the sheet's: a dialog is read, and through the panes' own the
        // black cabinets under it streaked its face from grey to white.
        className={`glass-sheet flex max-h-[calc(100dvh-16px-max(16px,var(--keys)))] w-full flex-col rounded-[var(--r-xl)] outline-none ${leaving ? "[animation:pop-out_160ms_ease-in_forwards]" : "[animation:pop-in_420ms_var(--spring)]"}`}
        style={{ maxWidth: width }}
        onMouseDown={(e) => e.stopPropagation()}
      >
        {/* One padding all round, 20 px: the title's capitals, the buttons' foot and both sides.
            A dialog is short; its buttons need no band of their own under a rule. */}
        <div className="flex items-start gap-3 px-5 pt-[15px]">
          <h2 id={titleId} className="min-w-0 flex-1">
            {title}
          </h2>
          {cross && (
            <button type="button" className="btn btn-quiet btn-icon -mt-1 -mr-2 pointer-coarse:-mt-[9px] pointer-coarse:-mr-3" onClick={leave} aria-label={t("action.close")} title={t("action.close")}>
              <X size={16} />
            </button>
          )}
        </div>
        {/* What is longer than the window scrolls between the title and the buttons. The 4 px at its
            foot are the light round a field that stands last, which the box cut off, and take no room. */}
        {children && <div className="-mb-1 mt-2 min-h-0 overflow-y-auto px-5 pb-1 text-ink-2">{children}</div>}
        {/* Two buttons of many words (keep mine, take theirs) are wider than a phone: one under the
            other there, not past the dialog's edge. */}
        <div data-foot="" className="flex flex-wrap justify-end gap-3 p-5">
          {actions}
        </div>
      </div>
    </div>,
    document.body,
  );
}

// Confirm asks before something that cannot be undone. With name, the person types the
// thing's name first: deleting the wrong rack by a slipped click is the mistake this prevents.
export function Confirm({
  title,
  body,
  action,
  name,
  nameLabel,
  danger = true,
  ownError = false,
  again,
  wait = false,
  stay = false,
  onConfirm,
  onClose,
}: {
  title: ReactNode;
  body?: ReactNode;
  action: string;
  name?: string;
  // nameLabel says what to type when it is not a name (how many things there are).
  nameLabel?: ReactNode;
  danger?: boolean;
  // ownError: the body says what went wrong itself, so the dialog only stays open.
  ownError?: boolean;
  // again is what the person can change in the body after a refusal (a switch): a change of it
  // brings the action back, as the answer may be another one now.
  again?: unknown;
  // wait holds the action while the body still reads what it asks about, or says at a field why
  // the action cannot go yet.
  wait?: boolean;
  // stay has the focus on Cancel: for a question that a press of a key brought up, which the next press is not to answer.
  stay?: boolean;
  onConfirm: () => Promise<unknown> | void;
  onClose: () => void;
}) {
  const { t } = useT();
  const [typed, setTyped] = useState("");
  const nameId = useId();
  const [busy, setBusy] = useState(false);
  // A refusal (still in use, the last admin) is shown in the dialog, with what is in the way,
  // so the person reads why before choosing what to do next.
  const [error, setError] = useState<unknown>(null);
  useEffect(() => setError(null), [again]);
  // Spaces at either end are not read on either side: a name stored with one could not be typed
  // to match before, and the button never turned on.
  const ok = !name || typed.trim() === name.trim();
  // A refusal (the server said no: still in use, the last admin, yourself) leaves nothing to
  // press again, so the action goes and Cancel reads Close; a lost connection or a busy server
  // can be tried again.
  const refused = error instanceof ApiError && error.status >= 400 && error.status < 500 && error.status !== 408 && error.status !== 429;
  // While the change is under way the dialog stays: closing it then left the page to go on as
  // if nothing had been asked, and an answer came back to a page that had moved on.
  const go = async () => {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await onConfirm();
      onClose();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={title}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy} autoFocus={refused || stay}>
            {refused ? t("action.close") : t("action.cancel")}
          </button>
          {!refused && (
            <button className={`btn btn-primary ${danger ? "btn-danger" : ""}`} disabled={!ok || busy || wait} onClick={go} autoFocus={!name && !stay}>
              {action}
            </button>
          )}
        </>
      }
    >
      {body}
      {error != null && !ownError && (
        <div className="mt-3">
          <ProblemLine error={error} />
        </div>
      )}
      {name && (
        <div className="mt-3">
          <label className="label" htmlFor={nameId}>
            {nameLabel ?? t("confirm.type", { name })}
          </label>
          <input id={nameId} className="field mono" value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
        </div>
      )}
    </Dialog>
  );
}

// Toasts: short notes that something happened. They show in the header bar, where no part of
// the page lies under them: in the bar's free room on a wide window. Where that is too narrow they hang
// under the bar as its menus do, before the account button, on more lines if they are many: over the
// bar they took the menu and the search away for as long as they stood, after each thing that was saved.
// They are drawn over every shade, so an open confirmation or sheet does not hide them. Before there
// is a bar (the first run, the sign-in) they take a band of their own across the top of the window.
type Action = { label: string; run: () => void };
// warn is news that went partly wrong, or waits for someone: amber, read as long as a failure.
type Toast = { id: number; text: ReactNode; tone: "ok" | "bad" | "warn" | "info"; action?: Action };
// It gives back what takes the note away again, for one that is no longer true.
type Push = (text: ReactNode, tone?: Toast["tone"], opts?: { action?: Action }) => () => void;
const ToastCtx = createContext<Push>(() => () => {});
export const useToast = () => useContext(ToastCtx);

// ToastSlot is where in the header a toast may go: the bar, its free room, and the first and
// last of what it has (the name and the account button).
export type ToastSlot = { bar: HTMLElement; free: HTMLElement; first: HTMLElement; last: HTMLElement };
const SlotCtx = createContext<(slot: ToastSlot | null) => void>(() => {});
export const useToastSlot = () => useContext(SlotCtx);

// Where a toast sits: in the bar, hung under it, or in a band of its own where there is no bar.
// down is how much further it hangs than the foot of the bar, clear of a line that is full of buttons.
type Place = { left: number; width: number; top?: number; down?: number; band?: boolean };
// One that hangs under the bar keeps to one line up to this many pixels, and goes on under itself past them.
const ONE_LINE = 420;

// beside is where a note of this width covers nothing that can be pressed and no title, the nearest to where it wants to
// be: hung in the middle it lay on a button of a page with many. Nothing where there is no such place on that line.
function beside(note: HTMLElement, want: number, width: number, from: number, to: number, top: number, high: number): number | undefined {
  const taken: [number, number][] = [];
  const STEP = 8;
  // What is there is asked of the page, which knows what lies over what; the note, where it shows already, is not in the way.
  note.style.pointerEvents = "none";
  for (let x = from; x <= to; x += STEP)
    for (const y of [top + 4, top + high / 2, top + high - 2])
      if (document.elementFromPoint(x, y)?.closest("a, button, input, select, textarea, label, [role=button], [role=radio], [role=tab]")) {
        taken.push([x, x]);
        break;
      }
  note.style.pointerEvents = "";
  const titles = [...document.querySelectorAll("main h1, [role=dialog] header h2, [role=alertdialog] h2")].map((e) => {
    const words = document.createRange();
    words.selectNodeContents(e);
    return words.getBoundingClientRect();
  });
  const words = titles.filter((r) => r.bottom > top && r.top < top + high).map((r): [number, number] => [r.left, r.right]);
  for (const all of [[...taken, ...words], taken])
    for (let off = 0; off <= to - from; off += STEP)
      for (const left of [want - off, want + off])
        if (left >= from && left + width <= to && !all.some(([a, b]) => b > left - 2 * STEP && a < left + width + 2 * STEP)) return left;
}

// under is how much further down a note stands clear of the pane of buttons that is where it wants to be, as the line of
// tools over a plan is. Nothing for a pane that goes on down the page.
function under(note: HTMLElement, x: number, top: number, high: number): number {
  note.style.pointerEvents = "none";
  const pane = document.elementFromPoint(x, top + high / 2)?.closest(".glass, .panel");
  note.style.pointerEvents = "";
  const down = pane ? pane.getBoundingClientRect().bottom + CLEAR - top : 0;
  return down <= 120 ? Math.max(0, down) : 0;
}

// hangsFrom is how far down the window a note hangs: clear of the bar's foot, as its menus are, or of the head of a list
// that stands there.
const CLEAR = 10;
const hangsFrom = (bar: HTMLElement) => CLEAR + Math.max(bar.getBoundingClientRect().bottom, document.querySelector(".list-rows[data-stuck] thead")?.getBoundingClientRect().bottom ?? 0);

// How long a note stays: a failure is the one that needs reading, and one with a button gives
// time to press it.
const heavy = (tone: Toast["tone"] | undefined) => tone === "bad" || tone === "warn";
const stay = (t: Toast) => (t.action ? 10000 : heavy(t.tone) ? 8000 : 3500);
// How long a failure is sure to be seen when news waits behind it. Longer, and what was done right
// after it (the name put right, the plan saved) said nothing for as long as the old failure stood.
const READ = 3000;

export function ToastProvider({ children }: { children: ReactNode }) {
  // The first is shown; the rest wait their turn.
  const [queue, setQueue] = useState<Toast[]>([]);
  const [slot, setSlot] = useState<ToastSlot | null>(null);
  const [place, setPlace] = useState<Place | null>(null);
  const next = useRef(1);
  const timer = useRef<number | undefined>(undefined);
  const note = useRef<HTMLDivElement>(null);
  const push = useCallback<Push>((text, tone = "ok", opts) => {
    const t: Toast = { id: next.current++, text, tone, action: opts?.action };
    // A new note takes the place of the one showing, but a failure still showing is not pushed
    // out by news that is not one: the news waits for it.
    setQueue((q) => (heavy(q[0]?.tone) && !heavy(tone) ? [...q, t] : [t, ...q.slice(1)]));
    return () => setQueue((q) => q.filter((x) => x.id !== t.id));
  }, []);
  // shown is when the note now showing came up.
  const shown = useRef(0);
  const drop = useCallback((id: number) => setQueue((q) => q.filter((x) => x.id !== id)), []);
  const current = queue[0];
  const arm = useCallback(
    (t: Toast, ms = stay(t)) => {
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => drop(t.id), ms);
    },
    [drop],
  );
  useEffect(() => {
    shown.current = Date.now();
    if (current) arm(current);
    return () => window.clearTimeout(timer.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current?.id]);
  const waiting = queue.length > 1;
  useEffect(() => {
    if (waiting && current && heavy(current.tone)) arm(current, Math.max(0, READ - (Date.now() - shown.current)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting]);

  // Where the note goes: measured before it is painted, and again when the window or the bar
  // changes (fonts that arrive late make the menu wider).
  const fit = useCallback(() => {
    // The note's own width, its words on one line: read off the note itself, set to that
    // width for the moment (a copy of it would be found twice by its words).
    const el = note.current;
    let need = 0;
    if (el) {
      const was = el.style.width;
      el.style.width = "max-content";
      // All of it: without the part of a pixel that is over, its last word went to a second line.
      need = Math.ceil(el.getBoundingClientRect().width) + 1;
      el.style.width = was;
    }
    const bar = slot?.bar.isConnected ? slot.bar : null;
    if (!current || !slot || !bar) {
      setPlace(current ? { left: 0, width: window.innerWidth, band: true } : null);
      return;
    }
    const free = slot.free.getBoundingClientRect();
    if (free.width >= need) {
      setPlace({ left: free.right - need, width: need });
      return;
    }
    // No room between what the bar has: it hangs under the bar, and the menu and the search stay in reach. About in
    // the middle, between a page's title and its buttons; on a phone, whose buttons are under the title, before the account
    // button.
    const row = bar.firstElementChild ?? bar;
    const inner = row.getBoundingClientRect().left + (parseFloat(getComputedStyle(row).paddingLeft) || 16);
    const end = slot.last.getBoundingClientRect().left - 16;
    const width = Math.min(need, ONE_LINE, Math.max(0, end - inner));
    const want = Math.max(inner, Math.min(end - width, window.innerWidth >= 768 ? (window.innerWidth - width) / 2 : end - width));
    const top = hangsFrom(bar);
    // 44 px of one line, and 20 for each that it goes on.
    const high = 24 + 20 * Math.ceil(need / Math.max(1, width));
    let left = el ? beside(el, want, width, inner, end, top, high) : want;
    let down = 0;
    // Buttons all along that line: under them, when it is free there.
    if (el && left === undefined && (down = under(el, want + width / 2, top, high))) left = beside(el, want, width, inner, end, top + down, high);
    if (left === undefined) down = 0;
    setPlace({ left: left ?? want, width, top: top + down, down });
  }, [current, slot]);
  useLayoutEffect(fit, [fit]);
  useEffect(() => {
    window.addEventListener("resize", fit);
    const ro = new ResizeObserver(() => fit());
    if (slot) [slot.bar, slot.first, slot.last].forEach((e) => ro.observe(e));
    document.fonts?.ready.then(fit);
    return () => {
      window.removeEventListener("resize", fit);
      ro.disconnect();
    };
  }, [fit, slot]);
  // One that hangs goes with what it hangs from.
  const hung = place?.top;
  const down = place?.down ?? 0;
  useEffect(() => {
    if (hung === undefined || !slot) return;
    const follow = () => {
      const top = hangsFrom(slot.bar) + down;
      if (top !== hung) setPlace((p) => p && { ...p, top });
    };
    window.addEventListener("scroll", follow, { passive: true });
    return () => window.removeEventListener("scroll", follow);
  }, [hung, down, slot]);

  const body = (t: Toast) => (
    <>
      <span className={`dot ${t.tone === "ok" ? "dot-ok" : t.tone === "bad" ? "dot-bad" : t.tone === "warn" ? "dot-warn" : "dot-info"}`} />
      <span className="toast-text min-w-0">{withCode(t.text)}</span>
      {t.action && (
        <button
          className="btn btn-sm flex-none"
          onClick={() => {
            t.action!.run();
            drop(t.id);
          }}
        >
          {t.action.label}
        </button>
      )}
    </>
  );
  return (
    <ToastCtx.Provider value={push}>
      <SlotCtx.Provider value={setSlot}>{children}</SlotCtx.Provider>
      {createPortal(
        <div role="status" aria-live="polite">
          {/* Before its place is known it is laid out unseen, at its own width, to be measured;
              that happens before anything is painted. */}
          {current && (
            <div
              key={current.id}
              ref={note}
              className={`toast toast-row fixed top-0 z-[70] ${place?.top ? "toast-hung" : ""} ${place?.band ? "toast-band" : ""} ${place ? "" : "invisible"}`}
              style={place ? { left: place.left, width: place.width, top: place.top } : { left: 0, width: "max-content" }}
              // A note being read stays while the pointer is on it.
              onMouseEnter={() => window.clearTimeout(timer.current)}
              onMouseLeave={() => arm(current, 2000)}
              // Pressed, it goes: on a phone a long one lies over what is under the bar.
              onClick={() => drop(current.id)}
            >
              {body(current)}
            </div>
          )}
        </div>,
        document.body,
      )}
    </ToastCtx.Provider>
  );
}
