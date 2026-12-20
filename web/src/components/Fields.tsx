// Form parts. One look for every field; the browser's own select is not used anywhere.
import { Check, ChevronDown, Eye, EyeOff, Search, X } from "lucide-react";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type InputHTMLAttributes, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

// Field is a label, the control, and a hint or an error under it.
export function Field({
  label,
  hint,
  error,
  optional,
  children,
  className = "",
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: string;
  optional?: boolean;
  children: (id: string) => ReactNode;
  className?: string;
}) {
  const id = useId();
  const { t } = useT();
  return (
    <div className={className}>
      <label className="label" htmlFor={id}>
        {label}
        {optional && <span className="ml-1.5 font-normal text-ink-3">{t("optional")}</span>}
      </label>
      {children(id)}
      {error ? <div className="error-text">{error}</div> : hint ? <div className="hint">{hint}</div> : null}
    </div>
  );
}

// Option is one choice of a Combo.
export type Option<V> = { value: V; label: ReactNode; text?: string; hint?: ReactNode };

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
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [filter, setFilter] = useState("");
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list, 260);
  // The list's width: the button's, so that their sides run in one line. A list whose words need
  // more is wider by at least 12 px: 1 to 11 px past the button's side reads as two edges that
  // almost meet.
  const [width, setWidth] = useState<number | undefined>(undefined);
  const chosen = options.find((o) => o.value === value);
  // A long list (time zones, racks) gets a filter field at its top.
  const searchable = options.length > 12;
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
    setWidth(undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  // Measured once the list is drawn at its own width (no less than the button's).
  useLayoutEffect(() => {
    if (!open || width !== undefined || !list.current || !pos.width) return;
    const natural = list.current.offsetWidth;
    setWidth(natural <= pos.width ? pos.width : Math.max(natural, pos.width + 12));
  }, [open, width, pos.width]);

  useEffect(() => {
    list.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  const pick = (i: number) => {
    const o = shown[i];
    if (o) onChange(o.value);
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
    // Tab leaves the combo as it would leave a closed one, and the list closes. From the filter
    // of a long list, which is at the end of <body>, the keyboard first goes back to the button,
    // so that Tab goes on from there: it went on from the end of the page instead, out of a sheet
    // the combo was in, and left the list open.
    if (e.key === "Tab") {
      setOpen(false);
      if (document.activeElement !== button.current) button.current?.focus();
      return;
    }
    if (e.key === "ArrowDown") setActive((a) => Math.min(shown.length - 1, a + 1));
    else if (e.key === "ArrowUp") setActive((a) => Math.max(0, a - 1));
    else if (e.key === "Enter") pick(active);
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
        title={label}
        className={`field flex items-center gap-2 text-left ${className}`}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={onKey}
      >
        <span className={`min-w-0 flex-1 truncate ${chosen ? "" : "text-ink-3"}`}>{chosen ? chosen.label : placeholder}</span>
        <ChevronDown size={14} className="flex-none text-ink-3" />
      </button>
      {open &&
        createPortal(
          <div
            ref={list}
            role="listbox"
            className="panel fixed z-[80] flex max-h-[300px] flex-col rounded-[var(--r-md)] [animation:menu-in_220ms_var(--spring)]"
            style={{
              left: pos.left,
              top: pos.up ? undefined : pos.top,
              bottom: pos.up ? window.innerHeight - pos.top : undefined,
              minWidth: pos.width,
              width,
              boxShadow: "var(--shadow)",
            }}
          >
            {/* The filter is a row of the list, with the line under it: a field of its own 6 px
                inside the list's frame read as a second frame. */}
            {searchable && (
              <label className="flex h-9 flex-none items-center gap-2 border-b border-line px-2.5 text-ink-3 focus-within:text-ink-2">
                <Search size={14} className="flex-none" />
                <input
                  autoFocus
                  className="h-full min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-ink-3"
                  placeholder={t("combo.filter")}
                  aria-label={t("combo.filter")}
                  value={filter}
                  onChange={(e) => {
                    setFilter(e.target.value);
                    setActive(0);
                  }}
                  onKeyDown={onKey}
                />
              </label>
            )}
            <div className="min-h-0 flex-1 overflow-y-auto py-1">
            {shown.map((o, i) => (
              <div
                key={String(o.value)}
                data-i={i}
                role="option"
                aria-selected={o.value === value}
                className={`flex h-8 cursor-default items-center gap-2 px-3 ${i === active ? "bg-[var(--hover)]" : ""}`}
                onMouseMove={pointed(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(i)}
              >
                <Check size={14} className={o.value === value ? "text-accent" : "invisible"} />
                <span className="flex-1 truncate">{o.label}</span>
                {o.hint && <span className="text-xs text-ink-3">{o.hint}</span>}
              </div>
            ))}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}

// Toggle is an on/off switch.
export function Toggle({ checked, onChange, label, id }: { checked: boolean; onChange: (v: boolean) => void; label?: ReactNode; id?: string }) {
  return (
    <label className="inline-flex cursor-pointer items-center gap-2 select-none">
      <button id={id} type="button" role="switch" aria-checked={checked} onClick={() => onChange(!checked)} className="switch" />
      {label && <span>{label}</span>}
    </label>
  );
}

// TagInput edits a list of short words: Enter or a comma adds one, Backspace on an empty field
// takes the last one away. With whole, a comma is a part of what is typed, as in the names of a
// directory.
export function TagInput({ id, value, onChange, placeholder, whole }: { id?: string; value: string[]; onChange: (v: string[]) => void; placeholder?: string; whole?: boolean }) {
  const [text, setText] = useState("");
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
    <div className="field flex h-auto min-h-[30px] flex-wrap items-center gap-1.5 py-[4px] pl-2.5" onClick={(e) => (e.currentTarget.querySelector("input") as HTMLInputElement)?.focus()}>
      {value.map((tag) => (
        // 20 px tall in the field (22 elsewhere), so a field with a tag stays 30 px, as the fields
        // beside it: 4 px above and below and the frame.
        <span key={tag} className="tag h-5 max-w-full gap-1 border-transparent bg-[var(--hover)] leading-[18px]">
          <span className="truncate" title={whole ? tag : undefined}>
            {tag}
          </span>
          <button type="button" className="text-ink-3 hover:text-ink" onClick={() => onChange(value.filter((x) => x !== tag))} aria-label={`- ${tag}`}>
            <X size={12} />
          </button>
        </span>
      ))}
      <input
        id={id}
        className="min-w-[80px] flex-1 bg-transparent outline-none placeholder:text-ink-3"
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

// Segmented picks one of a few, all visible: the chosen one has the underline.
// With many choices they stand in rows of four on a phone, where one row is too narrow for them.
export function Segmented<V extends string>({ value, options, onChange, label, many }: { value: V; options: Option<V>[]; onChange: (v: V) => void; label?: string; many?: boolean }) {
  return (
    <div className={many ? "grid w-full grid-cols-4 gap-x-2 gap-y-1 sm:inline-flex sm:w-auto sm:gap-x-3" : "inline-flex flex-wrap items-center gap-x-2 sm:gap-x-3"} role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          onClick={() => onChange(o.value)}
          className={`h-7 border-b-2 px-0.5 transition-colors duration-150 ${o.value === value ? "border-[var(--accent)] text-ink" : "border-transparent text-ink-3 hover:text-ink-2"}`}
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
        className="absolute inset-y-px right-px grid w-8 place-items-center text-ink-3 transition-colors duration-150 hover:text-ink"
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setShown(!shown)}
        aria-label={say}
        title={say}
      >
        {shown ? <EyeOff size={15} /> : <Eye size={15} />}
      </button>
    </span>
  );
}

// SearchField is a list's search, the width of the other filters' row allowing.
export function SearchField({ label, text, setText, className = "flex-1" }: { label: string; text: string; setText: (v: string) => void; className?: string }) {
  return (
    <div className={`relative min-w-0 sm:w-[300px] sm:flex-none ${className}`}>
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
