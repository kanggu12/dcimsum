// Form parts. One look for every field; the browser's own select is not used anywhere.
import { Check, ChevronDown, Eye, EyeOff, Search, X } from "lucide-react";
import { createContext, Fragment, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type InputHTMLAttributes, type ReactNode } from "react";
import { Link } from "react-router";
import { useT } from "../i18n";
import { ServerWords } from "./Bits";
import { withCode } from "./Code";
import { DropPane } from "./DropPane";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

// Field is a label, the control, and a hint or an error under it. said is the server's own
// sentence for the error, which the page has words of its own for: it opens under them on demand.
// by is the device that has the value already, which opens beside the form and not in its place.
export function Field({
  label,
  hint,
  error,
  said,
  by,
  optional,
  children,
  className = "",
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: string;
  said?: string;
  by?: { id: number; name: string };
  optional?: boolean;
  children: (id: string) => ReactNode;
  className?: string;
}) {
  const id = useId();
  const { t } = useT();
  return (
    <div className={className}>
      {/* A browser takes the press on a label to a field of its own kinds only: the editor of texts is asked for here. */}
      <label id={`${id}-label`} className="label" htmlFor={id} onClick={() => document.querySelector<HTMLElement>(`[id="${id}"][contenteditable=true]`)?.focus()}>
        {label}
        {optional && <span className="ml-1.5 font-normal text-ink-3">{t("optional")}</span>}
      </label>
      {children(id)}
      {error ? (
        <div className="error-text">
          {withCode(error)}
          {by && (
            <>
              {" "}
              <Link to={`/devices/${by.id}`} target="_blank" className="text-ink underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                {by.name}
              </Link>
            </>
          )}
        </div>
      ) : hint ? <div className="hint">{withCode(hint)}</div> : null}
      {error && said && <ServerWords text={said} />}
    </div>
  );
}

// Option is one choice of a Combo.
// icon is a sign before the label, in the list and on the button; hint stands at the line's end.
// rule draws a line over it, where a list goes on to things of another sort.
export type Option<V> = { value: V; label: ReactNode; text?: string; hint?: ReactNode; icon?: ReactNode; rule?: boolean };

// isAny: the choice that chooses nothing ("Any room", "No role"), which a list begins with. It has
// a line under it, as it is not one of the things it is a list of.
const isAny = (v: string | number | null) => v === "" || v === 0 || v === null;

// withGone adds what is chosen to the choices when it is none of them any more: a filter of a saved
// view or an old link, whose room was deleted since. The field stood empty, and nothing said why the
// list was.
export function withGone<V>(options: Option<V>[], value: V, known: boolean, label: string): Option<V>[] {
  return !known || options.some((o) => o.value === value) ? options : [...options, { value, label }];
}

// Combo is the dropdown: a button with the chosen label, and an opaque list under it that
// works with the keyboard (arrows, Enter, Escape, typing a letter).
export function Combo<V extends string | number | null>({
  id,
  value,
  options,
  onChange,
  placeholder,
  disabled,
  className = "",
  invalid,
  label,
  onFind,
  picked,
  shows,
}: {
  id?: string;
  value: V;
  options: Option<V>[];
  onChange: (v: V) => void;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
  invalid?: boolean;
  // label names a combo that has no field label of its own (one standing alone in a row).
  label?: string;
  // onFind is told what is typed into the filter, for a list that is longer than the options that are here.
  onFind?: (text: string) => void;
  // picked are those that are chosen, of a list that takes several: each row has a box, and the list stays open while
  // they are ticked. onChange is then told which was pressed.
  picked?: V[];
  // shows is what a list that takes several has on its button once something is picked, where nothing else says it.
  shows?: string;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [filter, setFilter] = useState("");
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list);
  const chosen = options.find((o) => o.value === value);
  // A long list (time zones, racks) gets a filter field at its top.
  const searchable = options.length > 12 || !!onFind;
  const shown = useMemo(() => {
    const f = filter.trim().toLowerCase();
    if (!f) return options;
    return options.filter((o) => (o.text ?? String(o.label)).toLowerCase().includes(f));
  }, [options, filter]);

  // When the list opens it starts at the value, with nothing typed. Only then: options are often
  // made anew on each render of the page, and a page that rendered again while the list was open
  // (a live refetch) cleared what was typed and the line the keys were on.
  useLayoutEffect(() => {
    if (!open) return;
    setActive(Math.max(0, options.findIndex((o) => o.value === value)));
    setFilter("");
    // What was looked for goes with the list: the field of another list may ask by the same words, and this one begins with
    // all there is when it is opened again.
    return () => onFind?.("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const pick = (i: number) => {
    const o = shown[i];
    if (o) onChange(o.value);
    if (picked) return;
    setOpen(false);
    button.current?.focus();
  };
  const pointed = usePointed(setActive);
  const onKey = (e: React.KeyboardEvent) => {
    if (composing(e)) return;
    if (!open && (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ")) {
      e.preventDefault();
      setOpen(true);
      return;
    }
    if (!open) return;
    // Tab leaves the combo as it would leave a closed one, and the list closes. The list is at the
    // end of <body>, so the keyboard first goes back to the button and Tab goes on from there: it
    // went on from the end of the page instead, out of a sheet the combo was in, and left the list
    // open.
    if (e.key === "Tab") {
      setOpen(false);
      button.current?.focus();
      return;
    }
    if (e.key === "ArrowDown") setActive((a) => Math.max(0, Math.min(shown.length - 1, a + 1)));
    else if (e.key === "ArrowUp") setActive((a) => Math.max(0, a - 1));
    else if (e.key === "Home" && !searchable) setActive(0);
    else if (e.key === "End" && !searchable) setActive(shown.length - 1);
    else if (e.key === "Enter" || (e.key === " " && !searchable)) pick(active);
    else if (e.key === "Escape") {
      setOpen(false);
      button.current?.focus();
    } else if (searchable) return;
    else if (e.key.length === 1) {
      const i = options.findIndex((o) => (o.text ?? String(o.label)).toLowerCase().startsWith(e.key.toLowerCase()));
      if (i >= 0) setActive(i);
      // The letter is the list's: passed on, it was also a shortcut of the plan under the list,
      // and "r" for Role turned the picked rack.
    } else return;
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <>
      <button
        id={id}
        ref={button}
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-invalid={invalid || undefined}
        // Named by what it is of and what is chosen: by the first alone, the choice was not told.
        aria-label={label && chosen ? `${label}: ${chosen.text ?? (typeof chosen.label === "string" ? chosen.label : "")}` : label}
        // What it is of is told where the choice is on it: "Any room" says it itself.
        title={chosen && !isAny(value) ? label : undefined}
        className={`field flex items-center gap-2 text-left ${className}`}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={onKey}
      >
        {chosen?.icon}
        <span className={`min-w-0 flex-1 truncate ${chosen || shows ? "" : "text-ink-3"}`}>{shows || (chosen ? chosen.label : placeholder)}</span>
        <ChevronDown size={14} className="drop-sign" />
      </button>
      {open && (
        <DropPane
          ref={list}
          at={pos}
          by={button}
          role="listbox"
          lit={active}
          aria-label={label}
          many={!!picked}
          onKeyDown={searchable ? undefined : onKey}
          filter={
            searchable && (
              <DropFilter
                label={t("combo.filter")}
                value={filter}
                onChange={(v) => {
                  setFilter(v);
                  onFind?.(v);
                  setActive(0);
                }}
                onKeyDown={onKey}
              />
            )
          }
        >
          {shown.map((o, i) => (
            <Fragment key={String(o.value)}>
              {i > 0 && (o.rule || (i === 1 && shown.length > 2 && isAny(shown[0]!.value))) && !filter && <div role="presentation" className="drop-line" />}
              <div
                role="option"
                aria-selected={picked ? picked.includes(o.value) : o.value === value}
                data-active={i === active || undefined}
                className="drop-row"
                onMouseMove={pointed(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(i)}
              >
                {picked && <span className="check" data-on={picked.includes(o.value) || undefined} aria-hidden="true" />}
                {o.icon}
                <span className="drop-name min-w-0 flex-1 truncate">{o.label}</span>
                {o.hint !== undefined && <span className="drop-hint">{o.hint}</span>}
                {!picked && <Check size={14} className="drop-check" />}
              </div>
            </Fragment>
          ))}
          {shown.length === 0 && <div className="drop-none">{t("combo.none")}</div>}
        </DropPane>
      )}
    </>
  );
}

// DropFilter is the field at the top of a long list. It is a row of the list with the line under
// it: a field of its own 6 px inside the list's frame read as a second frame.
export function DropFilter({ label, value, onChange, onKeyDown }: { label: string; value: string; onChange: (v: string) => void; onKeyDown: (e: React.KeyboardEvent) => void }) {
  return (
    <label className="drop-filter">
      <Search size={14} className="flex-none" />
      <input autoFocus placeholder={label} aria-label={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown} />
    </label>
  );
}

// Toggle is an on/off switch, on the first line of its words where they take two. It is laid at the top
// of its line: on the baseline the line kept room for a descent under it, and what stood below was 6 px
// further off than below a field.
export function Toggle({ checked, onChange, label, id }: { checked: boolean; onChange: (v: boolean) => void; label?: ReactNode; id?: string }) {
  return (
    <label className="inline-flex cursor-pointer items-start gap-2 align-top select-none">
      <button id={id} type="button" role="switch" aria-checked={checked} onClick={() => onChange(!checked)} className="switch" />
      {label && <span className="py-px">{label}</span>}
    </label>
  );
}

// Typing is told of fields that hold something which is not in their form yet, one more or one less.
export const Typing = createContext<(by: 1 | -1) => void>(() => {});

// useTyping is whether there are any, and what a form gives its fields to tell by.
export function useTyping(): [boolean, (by: 1 | -1) => void] {
  const [n, setN] = useState(0);
  return [n > 0, useCallback((by) => setN((x) => x + by), [])];
}

// TagInput edits a list of short words: Enter or a comma adds one, Backspace on an empty field
// takes the last one away. With whole, a comma is a part of what is typed, as in the names of a
// directory.
export function TagInput({ id, value, onChange, placeholder, whole }: { id?: string; value: string[]; onChange: (v: string[]) => void; placeholder?: string; whole?: boolean }) {
  const [text, setText] = useState("");
  // A word that is not among the tags yet is a change of the form all the same: Save takes it along.
  const typing = useContext(Typing);
  const has = text.trim() !== "";
  useEffect(() => {
    if (!has) return;
    typing(1);
    return () => typing(-1);
  }, [has, typing]);
  const add = () => {
    const tags = (whole ? [text] : text.split(","))
      .map((s) => s.trim())
      .filter(Boolean);
    if (tags.length) onChange([...value, ...tags.filter((x) => !value.includes(x))]);
    setText("");
  };
  return (
    // Tags 6 px apart, as in any list of them, and 10 px in from the field's edge. In the field
    // a tag is a shade with no frame of its own: a frame 4 px inside the field's would read as
    // a double line.
    <div className="field flex h-auto min-h-[30px] flex-wrap items-center gap-1.5 py-[4px] pl-2.5 pointer-coarse:min-h-10" onClick={(e) => (e.currentTarget.querySelector("input") as HTMLInputElement)?.focus()}>
      {value.map((tag) => (
        // 20 px tall in the field (22 elsewhere), so a field with a tag stays 30 px, as the fields
        // beside it: 4 px above and below and the frame.
        <span key={tag} className="tag h-5 max-w-full gap-1 border-transparent bg-[var(--hover)] leading-[18px]">
          <span className="truncate" title={whole ? tag : undefined}>
            {tag}
          </span>
          <button type="button" className="tap text-ink-3 hover:text-ink" onClick={() => onChange(value.filter((x) => x !== tag))} aria-label={`- ${tag}`}>
            <X size={12} />
          </button>
        </span>
      ))}
      <input
        id={id}
        className="min-w-[60px] flex-1 bg-transparent outline-none placeholder:text-ink-3"
        value={text}
        placeholder={value.length ? "" : placeholder}
        onChange={(e) => setText(e.target.value)}
        onBlur={add}
        onKeyDown={(e) => {
          if (composing(e)) return;
          if (e.key === "Enter" || (e.key === "," && !whole)) {
            e.preventDefault();
            add();
          } else if (e.key === "Backspace" && !text && value.length) onChange(value.slice(0, -1));
        }}
      />
    </div>
  );
}

// Segmented picks one of a few, all visible: the chosen one has the underline, as wide as its words, so
// that the first choice starts where its label over it does. Over the words there is
// as much as the line under them takes, or they stood a pixel over the words and signs beside them.
// With many choices they stand in rows of four on a phone, where one row is too narrow for them.
// Where one stands over another, columns has the choices of both begin on the same lines: so many pixels for each, in as
// many rows as that takes, or true for the columns of the grid that both are in, and rows of two on a phone.
export function Segmented<V extends string>({ value, options, onChange, label, many, columns }: { value: V; options: Option<V>[]; onChange: (v: V) => void; label?: string; many?: boolean; columns?: number | true }) {
  // One stop for the keyboard, on the one that is chosen, and the arrows go from one to the next: each was a stop of its own.
  const on = options.findIndex((o) => o.value === value);
  const keys = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!step) return;
    const all = [...e.currentTarget.children] as HTMLElement[];
    const at = (all.indexOf(e.target as HTMLElement) + step + all.length) % all.length;
    e.preventDefault();
    e.stopPropagation();
    all[at]?.focus();
    onChange(options[at]!.value);
    // A field that the choice brings takes the keyboard as it comes: not from who is still choosing.
    requestAnimationFrame(() => all[at]?.focus());
  };
  return (
    <div onKeyDown={keys} style={typeof columns === "number" ? { gridTemplateColumns: `repeat(auto-fill, ${columns}px)` } : undefined} className={many ? "grid w-full grid-cols-4 gap-x-2 gap-y-1 sm:inline-flex sm:w-auto sm:gap-x-4" : columns ? `grid w-full justify-items-start gap-y-1 ${columns === true ? "grid-cols-2 gap-x-4 sm:col-span-full sm:grid-cols-subgrid" : ""}` : "inline-flex flex-wrap items-center gap-x-3 align-top sm:gap-x-4"} role="radiogroup" aria-label={label}>
      {options.map((o, i) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          tabIndex={i === Math.max(0, on) ? 0 : -1}
          onClick={() => onChange(o.value)}
          className={`tap h-7 border-y-2 border-t-transparent transition-colors duration-150 ${columns ? "whitespace-nowrap" : ""} [&_.tag]:h-auto [&_.tag]:border-0 [&_.tag]:bg-transparent [&_.tag]:p-0 [&_.tag]:font-semibold ${o.value === value ? "border-b-[var(--accent)] text-ink" : "border-b-transparent text-ink-3 hover:text-ink-2"}`}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

// PasswordField is a field for a password, with an eye at its right end that shows what was typed.
export function PasswordField(props: Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "className">) {
  const { t } = useT();
  const field = useRef<HTMLInputElement>(null);
  const [shown, setShown] = useState(false);
  // Covered again as the form is sent: a password manager files what a password field holds, and
  // the words do not stay on the screen while the answer is waited for.
  useEffect(() => {
    const form = field.current?.form;
    const cover = () => setShown(false);
    form?.addEventListener("submit", cover);
    return () => form?.removeEventListener("submit", cover);
  }, []);
  const say = t(shown ? "field.hide_password" : "field.show_password");
  return (
    <span className="relative block">
      <input {...props} ref={field} className="field pr-9" type={shown ? "text" : "password"} autoCapitalize="off" spellCheck={false} />
      {/* As tall as the field inside its line. The keyboard stays in the field when it is pressed. */}
      <button
        type="button"
        className="field-sign"
        // A field that takes nothing now has nothing to show either.
        disabled={props.disabled}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setShown(!shown)}
        aria-label={say}
        title={say}
      >
        {shown ? <EyeOff size={16} /> : <Eye size={16} />}
      </button>
    </span>
  );
}

// SearchField is a list's search, the width of the other filters' row allowing.
export function SearchField({ label, text, setText, className = "flex-1" }: { label: string; text: string; setText: (v: string) => void; className?: string }) {
  return (
    <div className={`relative min-w-0 sm:w-auto sm:max-w-[300px] sm:flex-[1_1_200px] ${className}`}>
      <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
      <input className="field pl-8" placeholder={label} value={text} onChange={(e) => setText(e.target.value)} aria-label={label} spellCheck={false} />
    </div>
  );
}

// useDebounced is v, settled for ms: a search box does not query on every key.
export function useDebounced<T>(v: T, ms = 250): T {
  const [d, setD] = useState(v);
  useEffect(() => {
    const t = setTimeout(() => setD(v), ms);
    return () => clearTimeout(t);
  }, [v, ms]);
  return d;
}

// useOptions memoises a list of options built from data.
export function useOptions<V>(build: () => Option<V>[], deps: unknown[]) {
  // eslint-disable-next-line react-hooks/exhaustive-deps
  return useMemo(build, deps);
}
