// A line of a label as it is typed: words, and in braces what is filled in from each thing, {serial}. What is in braces is
// coloured, one that there is none of as wrong; typing a brace, or the button at the end, offers what there is.
import { Braces } from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { S } from "../../api/client";
import { DropPane } from "../../components/DropPane";
import { composing, usePointed } from "../../components/listKeys";
import { useListPlace } from "../../components/listPlace";
import { useT } from "../../i18n";
import { braces, open as openBrace, put } from "./braces";

// useFieldName gives the name of a field as people call it: a custom one has its own.
export function useFieldName() {
  const { t } = useT();
  return (f: S["LabelField"]) => f.name || t(`labels.field.${f.field}`);
}

export function Words({ id, value, onChange, fields, label, placeholder, invalid, autoFocus }: { id?: string; value: string; onChange: (v: string) => void; fields: S["LabelField"][]; label?: string; placeholder?: string; invalid?: boolean; autoFocus?: boolean }) {
  const { t } = useT();
  const called = useFieldName();
  const input = useRef<HTMLInputElement>(null);
  const shown = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [cursor, setCursor] = useState<number | null>(null);
  const [shut, setShut] = useState(false);
  const [active, setActive] = useState(0);
  const pointed = usePointed(setActive);
  const typed = cursor === null ? null : openBrace(value, cursor);
  const offers = useMemo(() => {
    if (typed === null) return [];
    const w = typed.trim().toLowerCase();
    return fields.filter((f) => !w || f.field.toLowerCase().includes(w) || called(f).toLowerCase().includes(w));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed, fields]);
  const up = offers.length > 0 && !shut;
  const pos = useListPlace(up, () => setShut(true), input, list);
  useEffect(() => setActive(0), [typed]);
  // What was put in is stood behind once it is there.
  const to = useRef<number | null>(null);
  useLayoutEffect(() => {
    if (to.current === null || !input.current) return;
    input.current.setSelectionRange(to.current, to.current);
    setCursor(to.current);
    to.current = null;
  }, [value]);
  const known = useMemo(() => new Set(fields.map((f) => f.field)), [fields]);
  // The coloured words lie under the field's own, which are clear, and go along as it scrolls.
  const follow = () => {
    if (shown.current && input.current) shown.current.scrollLeft = input.current.scrollLeft;
  };
  useLayoutEffect(follow, [value]);
  const where = () => setCursor(input.current?.selectionStart === input.current?.selectionEnd ? (input.current?.selectionStart ?? null) : null);
  const take = (f: S["LabelField"]) => {
    const next = put(value, cursor ?? value.length, f.field);
    to.current = next.at;
    onChange(next.text);
  };
  return (
    <div className="label-words">
      <div ref={shown} className="field label-words-shown" aria-hidden="true">
        {braces(value).map((p, i) => (p.field === undefined ? <span key={i}>{p.text}</span> : <span key={i} className="label-token" data-wrong={(fields.length > 0 && !known.has(p.field)) || undefined}>{p.text}</span>))}
      </div>
      <input
        ref={input}
        id={id}
        className="field"
        value={value}
        placeholder={placeholder}
        aria-label={label}
        aria-invalid={invalid || undefined}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={up}
        autoComplete="off"
        spellCheck={false}
        autoFocus={autoFocus}
        maxLength={200}
        onScroll={follow}
        onSelect={where}
        onChange={(e) => {
          setShut(false);
          setCursor(e.target.selectionStart);
          onChange(e.target.value);
        }}
        onBlur={() => setCursor(null)}
        onKeyDown={(e) => {
          if (!up || composing(e)) return;
          if (e.key === "ArrowDown") setActive((a) => (a + 1) % offers.length);
          else if (e.key === "ArrowUp") setActive((a) => (a - 1 + offers.length) % offers.length);
          else if (e.key === "Enter" || e.key === "Tab") take(offers[active]!);
          else if (e.key === "Escape") setShut(true);
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
      />
      <button
        type="button"
        className="label-words-add"
        aria-label={t("labels.field.add")}
        title={t("labels.field.add")}
        // The field keeps the keyboard, and its cursor.
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => {
          const at = input.current?.selectionStart ?? value.length;
          const on = document.activeElement === input.current ? at : value.length;
          input.current?.focus();
          setShut(false);
          if (openBrace(value, on) !== null) return setCursor(on);
          to.current = on + 1;
          onChange(`${value.slice(0, on)}{${value.slice(on)}`);
        }}
      >
        <Braces size={14} />
      </button>
      {up && (
        <DropPane ref={list} at={pos} min={300} by={input} role="listbox" lit={active} onMouseDown={(e) => e.preventDefault()}>
          {offers.map((f, i) => (
            <div key={f.field} role="option" aria-selected={i === active} data-active={i === active || undefined} className="drop-row" onMouseMove={pointed(i)} onClick={() => take(f)}>
              <span className="min-w-0 flex-auto truncate">{called(f)}</span>
              <span className="drop-hint min-w-0 !flex-initial shrink-[1000] truncate whitespace-nowrap">{f.sample}</span>
            </div>
          ))}
        </DropPane>
      )}
    </div>
  );
}
