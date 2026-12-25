// Copyable is a value that is wanted elsewhere: an address for a terminal, a serial for a support
// case. A small button beside it copies it, seen when the value is pointed at or reached with the
// keyboard, and always where nothing points. A phone has no room for it beside a whole address, and
// copies by a long press.
import { Check, Copy } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { copyText } from "../lib/copy";

// extra is another button for the same value, before this one: it is always seen, and after it the
// hidden one leaves no gap. With wraps it is words, which go under the value before that is broken: an
// address cut in the middle of a number is another one.
export function Copyable({ text, children, extra, wraps, className = "" }: { text: string; children?: ReactNode; extra?: ReactNode; wraps?: boolean; className?: string }) {
  const { t } = useT();
  const [done, setDone] = useState(false);
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = async () => {
    if (!(await copyText(text))) return;
    setDone(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setDone(false), 1600);
  };
  return (
    <span className={`group/copy inline-flex max-w-full items-center gap-1 ${wraps ? "flex-wrap gap-y-0" : ""} ${className}`}>
      <span className="min-w-0 break-words">{children ?? text}</span>
      {extra}
      <button
        type="button"
        // No taller than the line it stands in, so that no row grows by it.
        className={`-my-0.5 hidden size-5 sm:flex flex-none items-center justify-center rounded-xs transition-opacity duration-100 hover:bg-[var(--hover)] hover:text-ink focus-visible:opacity-100 pointer-coarse:opacity-70 ${done ? "text-ok opacity-100" : "text-ink-3 opacity-0 group-hover/copy:opacity-100"}`}
        onClick={(e) => {
          e.stopPropagation();
          e.preventDefault();
          void copy();
        }}
        aria-label={t("action.copy_what", { what: text })}
        title={t(done ? "action.copied" : "action.copy")}
      >
        {done ? <Check size={14} /> : <Copy size={14} />}
      </button>
      <span className="sr-only" aria-live="polite">
        {done ? t("action.copied") : ""}
      </span>
    </span>
  );
}
