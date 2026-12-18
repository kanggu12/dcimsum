// The small fields of the plan's side panel. What is typed is taken when the field is left, not
// with each key: every step of the drawing can be taken back, and a number on its way to 1200 is
// not three places the rack has been in. Enter and Escape leave the field, one taking what was
// typed and the other not, so that the next key is the drawing's again.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Field } from "../../components/Fields";
import { useT } from "../../i18n";
import type { Rotation } from "../../lib/draw";

// NumField is a number with its unit. Up and down step it; empty, or not a number, it goes back
// to what it was.
export function NumField({
  label,
  value,
  onSet,
  unit = "mm",
  min,
  max,
  step = 10,
  className,
}: {
  label: string;
  value: number;
  onSet: (v: number) => void;
  unit?: string;
  min?: number;
  max?: number;
  step?: number;
  className?: string;
}) {
  const [text, setText] = useState<string | null>(null);
  const dropped = useRef(false);
  // Let go of when something else changes the value (a drag, an undo): the field shows that.
  useEffect(() => setText(null), [value]);
  const take = (v: number) => {
    setText(null);
    if (!Number.isFinite(v)) return;
    const to = Math.min(max ?? Infinity, Math.max(min ?? -Infinity, Math.round(v)));
    if (to !== value) onSet(to);
  };
  const typed = text === null || text.trim() === "" ? NaN : Number(text);
  return (
    <Field label={label} className={className}>
      {(id) => (
        <div className="with-unit">
          <input
            id={id}
            className="field mono"
            inputMode="numeric"
            value={text ?? String(Math.round(value))}
            onChange={(e) => setText(e.target.value)}
            onFocus={(e) => e.target.select()}
            onBlur={() => {
              take(dropped.current ? NaN : typed);
              dropped.current = false;
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") e.currentTarget.blur();
              else if (e.key === "Escape") {
                dropped.current = true;
                e.currentTarget.blur();
              } else if (e.key === "ArrowUp" || e.key === "ArrowDown") {
                e.preventDefault();
                take((Number.isFinite(typed) ? typed : value) + (e.key === "ArrowUp" ? step : -step));
              }
            }}
          />
          <span className="unit">{unit}</span>
        </div>
      )}
    </Field>
  );
}

// WordField is a name or a few words, taken the same way. focus puts the caret in it when it
// changes to something other than 0.
export function WordField({
  label,
  value,
  onSet,
  placeholder,
  optional,
  mono = true,
  needed = false,
  focus = 0,
  className,
}: {
  label: string;
  value: string;
  onSet: (v: string) => void;
  placeholder?: string;
  optional?: boolean;
  mono?: boolean;
  // needed puts back what was there instead of leaving it empty.
  needed?: boolean;
  focus?: number;
  className?: string;
}) {
  const [text, setText] = useState<string | null>(null);
  const dropped = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => setText(null), [value]);
  useEffect(() => {
    if (focus) {
      input.current?.focus();
      input.current?.select();
    }
  }, [focus]);
  const take = () => {
    const v = dropped.current ? undefined : text?.trim();
    dropped.current = false;
    setText(null);
    if (v === undefined || v === value || (needed && !v)) return;
    onSet(v);
  };
  return (
    <Field label={label} optional={optional} className={className}>
      {(id) => (
        <input
          id={id}
          ref={input}
          className={`field ${mono ? "mono" : ""}`}
          value={text ?? value}
          placeholder={placeholder}
          maxLength={100}
          onChange={(e) => setText(e.target.value)}
          onBlur={take}
          onKeyDown={(e) => {
            if (e.key === "Escape") dropped.current = true;
            if (e.key === "Enter" || e.key === "Escape") e.currentTarget.blur();
          }}
        />
      )}
    </Field>
  );
}

// Facing says which side of the plan a front is on, as four arrows; the one it is on is filled.
const ways: [Rotation, typeof ArrowUp, string][] = [
  [180, ArrowUp, "up"],
  [0, ArrowDown, "down"],
  [90, ArrowLeft, "left"],
  [270, ArrowRight, "right"],
];
export function Facing({ value, onSet, label }: { value: number | null; onSet: (r: Rotation) => void; label: string }) {
  const { t } = useT();
  return (
    <div>
      <div className="mb-1.5 text-ink-2" id="facing">
        {label}
      </div>
      <div className="flex gap-2.5" role="group" aria-labelledby="facing">
        {ways.map(([r, Icon, name]) => (
          <button
            key={r}
            type="button"
            className={`btn btn-icon ${value === r ? "btn-primary" : ""}`}
            aria-pressed={value === r}
            aria-label={t(`plan.face.${name}`)}
            title={t(`plan.face.${name}`)}
            onClick={() => onSet(r)}
          >
            <Icon size={15} />
          </button>
        ))}
      </div>
    </div>
  );
}
