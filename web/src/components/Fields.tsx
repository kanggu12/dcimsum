// Form parts. One look for every field; the browser's own select is not used anywhere.
import { Check, ChevronDown, Search, X } from "lucide-react";
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n";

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
  const [pos, setPos] = useState({ left: 0, top: 0, width: 0, up: false });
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

  // place puts the list under the button, or over it when there is no room under it; false
  // when the button is out of sight.
  const place = useCallback(() => {
    if (!button.current) return false;
    const r = button.current.getBoundingClientRect();
    if (r.bottom < 0 || r.top > window.innerHeight || r.width === 0) return false;
    const up = window.innerHeight - r.bottom < 260 && r.top > 260;
    setPos({ left: r.left, top: up ? r.top - 4 : r.bottom + 4, width: r.width, up });
    return true;
  }, []);

  // When the list opens it starts at the value, with nothing typed. Only then: options are often
  // made anew on each render of the page, and a page that rendered again while the list was open
  // (a live refetch) cleared what was typed and the line the keys were on.
  useLayoutEffect(() => {
    if (!open) return;
    place();
    setActive(Math.max(0, options.findIndex((o) => o.value === value)));
    setFilter("");
    setWidth(undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, place]);

  // Measured once the list is drawn at its own width (no less than the button's).
  useLayoutEffect(() => {
    if (!open || width !== undefined || !list.current || !pos.width) return;
    const natural = list.current.offsetWidth;
    setWidth(natural <= pos.width ? pos.width : Math.max(natural, pos.width + 12));
  }, [open, width, pos.width]);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!list.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node)) setOpen(false);
    };
    // When the page or a sheet scrolls, or the window changes size, the list follows its
    // button, and closes only once the button is out of sight. Closing on any scroll closed it
    // when a sheet settled its scroll just after the click, and when the list scrolled itself.
    const follow = (e: Event) => {
      if (list.current?.contains(e.target as Node)) return;
      if (!place()) setOpen(false);
    };
    window.addEventListener("mousedown", close);
    window.addEventListener("resize", follow);
    window.addEventListener("scroll", follow, true);
    return () => {
      window.removeEventListener("mousedown", close);
      window.removeEventListener("resize", follow);
      window.removeEventListener("scroll", follow, true);
    };
  }, [open, place]);

  useEffect(() => {
    list.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  const pick = (i: number) => {
    const o = shown[i];
    if (o) onChange(o.value);
    setOpen(false);
    button.current?.focus();
  };
  const onKey = (e: React.KeyboardEvent) => {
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
        aria-label={label}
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
                onMouseEnter={() => setActive(i)}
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
// takes the last one away.
export function TagInput({ id, value, onChange, placeholder }: { id?: string; value: string[]; onChange: (v: string[]) => void; placeholder?: string }) {
  const [text, setText] = useState("");
  const add = () => {
    const tags = text
      .split(",")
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
        <span key={tag} className="tag h-5 gap-1 border-transparent bg-[var(--hover)] leading-[18px]">
          {tag}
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
          if (e.key === "Enter" || e.key === ",") {
            e.preventDefault();
            add();
          } else if (e.key === "Backspace" && !text && value.length) onChange(value.slice(0, -1));
        }}
      />
    </div>
  );
}

// Segmented picks one of a few, all visible: the chosen one has the underline.
export function Segmented<V extends string>({ value, options, onChange }: { value: V; options: Option<V>[]; onChange: (v: V) => void }) {
  return (
    <div className="inline-flex items-center gap-3" role="radiogroup">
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
