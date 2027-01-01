// What is seen first on a page, said in the same few ways on all of them: the number in a fact of the head, and what has to be
// looked at, which is a flag. The pane that matters now (data-lit) and the row that needs somebody (data-call) are in app.css.
import type { ReactNode } from "react";
import { Link } from "react-router";
import { pieces, useT, type Vars } from "../i18n";

// What a number is out of: said, and not what is looked for.
const WHOLE = new Set(["total", "all", "budget"]);

// Told is a sentence with its numbers standing out from the words around them.
export function Told({ of: key, with: vars }: { of: string; with?: Vars }): ReactNode {
  const { locale } = useT();
  return pieces(locale, key, vars).map((p, i) => (p.of && !WHOLE.has(p.of) ? <b key={i}>{p.text}</b> : p.text));
}

// Fact is one of the facts under a page's title.
export function Fact({ of, with: vars, title, to }: { of: string; with?: Vars; title?: string; to?: string }) {
  const body = <Told of={of} with={vars} />;
  if (to)
    return (
      <Link to={to} className="fact hover:text-ink hover:underline" title={title}>
        {body}
      </Link>
    );
  return (
    <span className="fact" title={title}>
      {body}
    </span>
  );
}

// Flag is something that has to be looked at, with the way to it where there is one: it leads somewhere (to), or it
// narrows the list under it (onClick), and is then pressed (on) or not.
export function Flag({ level, of, with: vars, to, onClick, on, title, children }: { level: "bad" | "warn"; of?: string; with?: Vars; to?: string; onClick?: () => void; on?: boolean; title?: string; children?: ReactNode }) {
  const cls = `flag flag-${level}`;
  const body = (
    <>
      <span className={`dot dot-${level}`} aria-hidden="true" />
      <span className="min-w-0">{of ? <Told of={of} with={vars} /> : children}</span>
    </>
  );
  if (to)
    return (
      <Link to={to} className={cls} title={title}>
        {body}
      </Link>
    );
  if (onClick)
    return (
      <button type="button" className={cls} aria-pressed={on} onClick={onClick} title={title}>
        {body}
      </button>
    );
  return (
    <span className={cls} title={title}>
      {body}
    </span>
  );
}

// Flags are several of them beside each other.
export function Flags({ children }: { children: ReactNode }) {
  return <span className="flags">{children}</span>;
}

// LevelFlags are how many of a list are critical and how many have a warning, each to be pressed for those alone (at is the
// level picked). They are there once both are counted, and a level that none has is left out, but for the one that is picked.
export function LevelFlags({ of, critical, warning, at, onPick }: { of: { critical: string; warning: string }; critical?: number; warning?: number; at: string; onPick: (level: string | null) => void }) {
  if (critical === undefined || warning === undefined) return null;
  return (
    <Flags>
      {(critical > 0 || at === "critical") && <Flag level="bad" of={of.critical} with={{ n: critical }} on={at === "critical"} onClick={() => onPick(at === "critical" ? null : "critical")} />}
      {(warning > 0 || at === "warning") && <Flag level="warn" of={of.warning} with={{ n: warning }} on={at === "warning"} onClick={() => onPick(at === "warning" ? null : "warning")} />}
    </Flags>
  );
}

// OfWhole is a part of a whole, "22 / 42 U": the part is what differs from row to row, and the whole stands back. Of a value
// over its limit the part alone is in the colour of that.
export function OfWhole({ text }: { text: string }) {
  const at = text.indexOf(" / ");
  if (at < 0) return text;
  return (
    <>
      {text.slice(0, at)}
      <span className="whole">{text.slice(at)}</span>
    </>
  );
}
