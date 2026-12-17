// Layers that float over the page: the side sheet, the dialog and the toasts. They are put at
// the end of <body>, so that no sticky bar or clipped pane can trap them under a scrim.
import { X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n";
import { ProblemLine } from "./Bits";

// useEscape calls fn when Escape is pressed, for the top-most layer only.
const escapeStack: (() => void)[] = [];
function useEscape(fn: () => void, active = true) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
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

// Sheet is a pane docked to the right edge of the window, under the header bar, for a form or
// a summary next to the list it came from. It is read, so it is opaque.
export function Sheet({
  title,
  subtitle,
  onClose,
  footer,
  children,
  width = 520,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  onClose: () => void;
  footer?: ReactNode;
  children: ReactNode;
  width?: number;
}) {
  const { t } = useT();
  useEscape(onClose);
  const panel = useRef<HTMLDivElement>(null);
  // The sheet takes the focus when it opens, so that the keyboard works in it at once.
  useEffect(() => {
    panel.current?.focus();
  }, []);
  return createPortal(
    <>
      <div className="fixed inset-x-0 top-12 bottom-0 z-40 bg-[var(--scrim)] [animation:fade-in_150ms]" onClick={onClose} />
      <aside
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        className="fixed top-12 right-0 bottom-0 z-50 flex flex-col border-l border-line bg-panel outline-none [animation:sheet-in_180ms_ease-out]"
        style={{ width: `min(${width}px, 100vw)`, boxShadow: "var(--shadow)" }}
      >
        <header className="flex items-start gap-3 px-5 pt-4 pb-3">
          <div className="min-w-0 flex-1">
            <h2 className="truncate">{title}</h2>
            {subtitle && <div className="mt-0.5 text-ink-3">{subtitle}</div>}
          </div>
          <button className="btn btn-quiet btn-icon -mr-2" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
            <X size={16} />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto border-t border-line px-5 py-4">{children}</div>
        {footer && <footer className="flex items-center justify-end gap-2 border-t border-line px-5 py-3">{footer}</footer>}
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
}: {
  title: ReactNode;
  children?: ReactNode;
  actions: ReactNode;
  onClose: () => void;
  // keep makes a click beside the dialog do nothing: for one that shows something only once.
  keep?: boolean;
}) {
  useEscape(onClose);
  return createPortal(
    <div className="fixed inset-0 z-[60] grid place-items-center bg-[var(--scrim)] p-4 [animation:fade-in_120ms]" onMouseDown={keep ? undefined : onClose}>
      <div
        role="alertdialog"
        aria-modal="true"
        className="panel w-full max-w-[440px] [animation:pop-in_150ms_ease-out]"
        style={{ boxShadow: "var(--shadow)" }}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="px-5 pt-4 pb-4">
          <h2>{title}</h2>
          {children && <div className="mt-2 text-ink-2">{children}</div>}
        </div>
        <div className="flex justify-end gap-2 border-t border-line px-5 py-3">{actions}</div>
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
  danger = true,
  ownError = false,
  onConfirm,
  onClose,
}: {
  title: ReactNode;
  body?: ReactNode;
  action: string;
  name?: string;
  danger?: boolean;
  // ownError: the body says what went wrong itself, so the dialog only stays open.
  ownError?: boolean;
  onConfirm: () => Promise<unknown> | void;
  onClose: () => void;
}) {
  const { t } = useT();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  // A refusal (still in use, the last admin) is shown in the dialog, with what is in the way,
  // so the person reads why before choosing what to do next.
  const [error, setError] = useState<unknown>(null);
  const ok = !name || typed.trim() === name;
  const go = async () => {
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
      actions={
        <>
          <button className="btn" onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className={`btn btn-primary ${danger ? "btn-danger" : ""}`} disabled={!ok || busy} onClick={go} autoFocus={!name}>
            {action}
          </button>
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
          <label className="label">{t("confirm.type", { name })}</label>
          <input className="field mono" value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus onKeyDown={(e) => e.key === "Enter" && ok && go()} />
        </div>
      )}
    </Dialog>
  );
}

// Toasts: short notes that something happened, under the header on the right.
type Toast = { id: number; text: ReactNode; tone: "ok" | "bad" | "info" };
const ToastCtx = createContext<(text: ReactNode, tone?: Toast["tone"]) => void>(() => {});
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const next = useRef(1);
  const push = useCallback((text: ReactNode, tone: Toast["tone"] = "ok") => {
    const id = next.current++;
    setToasts((ts) => [...ts.slice(-3), { id, text, tone }]);
    // A failure stays longer: it is the one that needs reading.
    setTimeout(() => setToasts((ts) => ts.filter((x) => x.id !== id)), tone === "bad" ? 8000 : 3500);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      {createPortal(
        <div className="pointer-events-none fixed top-14 right-4 z-[70] flex w-[min(380px,calc(100vw-32px))] flex-col gap-2" aria-live="polite">
          {toasts.map((x) => (
            <div key={x.id} className="glass pointer-events-auto flex items-start gap-2.5 rounded-xs px-3.5 py-2.5 [animation:pop-in_160ms_ease-out]">
              <span className={`dot mt-1.5 ${x.tone === "ok" ? "dot-ok" : x.tone === "bad" ? "dot-bad" : "dot-info"}`} />
              <div className="min-w-0 flex-1">{x.text}</div>
            </div>
          ))}
        </div>,
        document.body,
      )}
    </ToastCtx.Provider>
  );
}
