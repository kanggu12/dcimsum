// What is typed or read by a machine, told apart from the words around it: a command, a flag, the name
// of a file.
import { Check, Copy } from "lucide-react";
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { ownSign } from "../i18n/sign";
import { copyText } from "../lib/copy";
import { coloured, inWords, type Token } from "../lib/shell";

// Coloured is what is typed in the colours of its parts (lib/shell.ts, .tok in app.css).
export function Coloured({ of }: { of: Token[] }) {
  return of.map((k, i) => (k.kind ? <span key={i} className={`tok tok-${k.kind}`}>{k.text}</span> : <Fragment key={i}>{k.text}</Fragment>));
}

// withDays keeps a day in words on one line, with the time that follows it: a browser breaks 2026-12-26 09:00 after
// each of its dashes.
export function withDays(text: string): ReactNode {
  const parts = text.split(/(\d{4}-\d\d-\d\d(?: \d\d:\d\d)?)/);
  if (parts.length === 1) return text;
  return parts.map((p, i) =>
    i % 2 ? (
      <span key={i} className="whitespace-nowrap">
        {p}
      </span>
    ) : (
      p
    ),
  );
}

// withCode sets what stands between two backticks in words as code: "Set `--public-url`."
export function withCode(text: ReactNode): ReactNode {
  if (typeof text !== "string") return text;
  if (!text.includes("`")) return withDays(text);
  // One in a name that was filled in is a sign of the name.
  const parts = text.replaceAll(ownSign, "\0").split("`").map((p) => p.replaceAll("\0", "`"));
  // So is one without its other.
  if (parts.length % 2 === 0) return withDays(parts.join("`"));
  return parts.map((p, i) =>
    i % 2 ? (
      // An option stays on one line: a browser breaks --public-url after its dashes.
      <code key={i} className={/^-\S{1,30}$/.test(p) ? "code whitespace-nowrap" : "code"}>
        <Coloured of={inWords(p)} />
      </code>
    ) : (
      <Fragment key={i}>{withDays(p)}</Fragment>
    ),
  );
}

// CodeBlock is a command, or some lines of them, with a button that copies them. lines keeps each on a
// line of its own, and the box scrolls to its side; else a long one goes on below, at any letter where there are
// several, as a line with an indent would start with an empty one. off is one that is not to be run as it stands, as
// something that goes into it is still wrong: it is there to be seen and not copied.
// plain is one whose words are not coloured, as nobody said what they are; lang is what somebody said they are.
export function CodeBlock({ text, lines, off, plain, lang, className = "" }: { text: string; lines?: boolean; off?: boolean; plain?: boolean; lang?: string; className?: string }) {
  const { t } = useT();
  const [done, setDone] = useState(false);
  const timer = useRef(0);
  const box = useRef<HTMLPreElement>(null);
  // Only a box with more to its side is a stop of the Tab key, to be scrolled with the arrows.
  const [more, setMore] = useState(false);
  useLayoutEffect(() => {
    const pre = box.current;
    if (!lines || !pre) return;
    const look = () => setMore(pre.scrollWidth > pre.clientWidth);
    look();
    const seen = new ResizeObserver(look);
    seen.observe(pre);
    return () => seen.disconnect();
  }, [lines, text]);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = async () => {
    if (!(await copyText(text))) return;
    setDone(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setDone(false), 1600);
  };
  return (
    <div className={`code-block ${className}`}>
      <pre
        ref={box}
        aria-disabled={off || undefined}
        data-lang={lang}
        className={`${off ? "opacity-40 select-none" : ""} ${lines ? "overflow-x-auto whitespace-pre" : `whitespace-pre-wrap ${text.includes("\n") ? "break-all" : "wrap-anywhere"}`}`}
        {...(more && { tabIndex: 0, role: "group", "aria-label": t("code.block") })}
      >
        {plain ? text : <Coloured of={coloured(text)} />}
      </pre>
      <button type="button" disabled={off} className="disabled:opacity-40" onClick={() => void copy()} aria-label={t("action.copy_what", { what: text.includes("\n") ? t("code.block") : text })} title={t(done ? "action.copied" : "action.copy")}>
        {done ? <Check size={14} className="text-ok" /> : <Copy size={14} />}
      </button>
      <span className="sr-only" aria-live="polite">
        {done ? t("action.copied") : ""}
      </span>
    </div>
  );
}
