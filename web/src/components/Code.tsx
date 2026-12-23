// What is typed or read by a machine, told apart from the words around it: a command, a flag, the name
// of a file.
import { Check, Copy } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { copyText } from "../lib/copy";

// withCode sets what stands between two backticks in words as code: "Set `--public-url`."
export function withCode(text: ReactNode): ReactNode {
  if (typeof text !== "string" || !text.includes("`")) return text;
  const parts = text.split("`");
  // One without its other is a sign like any other.
  if (parts.length % 2 === 0) return text;
  return parts.map((p, i) =>
    i % 2 ? (
      <code key={i} className="code">
        {p}
      </code>
    ) : (
      p
    ),
  );
}

// CodeBlock is a command, or some lines of them, with a button that copies them. lines keeps each on a
// line of its own, and the box scrolls to its side; else a long one goes on below.
export function CodeBlock({ text, lines, className = "" }: { text: string; lines?: boolean; className?: string }) {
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
    <div className={`code-block ${className}`}>
      <pre className={lines ? "overflow-x-auto whitespace-pre" : "whitespace-pre-wrap [overflow-wrap:anywhere]"} tabIndex={lines ? 0 : undefined}>
        {text}
      </pre>
      <button type="button" onClick={() => void copy()} aria-label={t("action.copy_what", { what: text })} title={t(done ? "action.copied" : "action.copy")}>
        {done ? <Check size={14} className="text-ok" /> : <Copy size={14} />}
      </button>
      <span className="sr-only" aria-live="polite">
        {done ? t("action.copied") : ""}
      </span>
    </div>
  );
}
