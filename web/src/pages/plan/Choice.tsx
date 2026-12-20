// The small fields of the plan's side panel. What is typed is taken when the field is left, not
// with each key: every step of the drawing can be taken back, and a number on its way to 1200 is
// not three places the rack has been in. Enter and Escape leave the field, one taking what was
// typed and the other not, so that the next key is the drawing's again.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Field } from "../../components/Fields";
import { composing } from "../../components/listKeys";
import { useT } from "../../i18n";
import type { Rotation } from "../../lib/draw";

// NumField is a number with its unit. Up and down step it; empty, or not a number, it goes back
// to what it was. Its value is null when the things it is of do not have the same; with none, the
// word for having no number at all, 0 shows as that word and an empty field says 0.
export function NumField({
  label,
  value,
  onSet,
  unit = "mm",
  min,
  max,
  step = 10,
  digits = 0,
  none,
  placeholder,
  className,
}: {
  label: string;
  value: number | null;
  onSet: (v: number) => void;
  unit?: string;
  min?: number;
  max?: number;
  step?: number;
  // digits is how many the value has after its point.
  digits?: number;
  none?: string;
  // placeholder stands in an empty field in place of the word for mixed ones.
  placeholder?: string;
  className?: string;
}) {
  const { t } = useT();
  const [text, setText] = useState<string | null>(null);
  const dropped = useRef(false);
  // Let go of when something else changes the value (a drag, an undo): the field shows that.
  useEffect(() => setText(null), [value]);
  const round = (v: number) => Math.round(v * 10 ** digits) / 10 ** digits;
  const take = (v: number) => {
    setText(null);
    if (!Number.isFinite(v)) return;
    const to = Math.min(max ?? Infinity, Math.max(min ?? -Infinity, round(v)));
    if (to !== value) onSet(to);
  };
  // As people write them too: "1,200" and "1200 mm" were dropped without a word.
  const plain = (text ?? "").replace(/[,\s]/g, "").replace(new RegExp(`${unit}$`, "i"), "");
  const typed = text === null ? NaN : plain === "" ? (none === undefined ? NaN : 0) : Number(plain);
  const shown = value === null || (none !== undefined && value === 0) ? "" : String(round(value));
  return (
    <Field label={label} className={className}>
      {(id) => (
        <div className="with-unit">
          <input
            id={id}
            className="field mono"
            inputMode="numeric"
            value={text ?? shown}
            placeholder={placeholder ?? (value === null ? t("plan.mixed") : none)}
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
                take((Number.isFinite(typed) ? typed : (value ?? min ?? 0)) + (e.key === "ArrowUp" ? step : -step));
              }
            }}
          />
          <span className="unit">{unit}</span>
        </div>
      )}
    </Field>
  );
}

// WordField is a name or a few words, taken the same way. focus puts the caret in it, and
// onFocused says that it is there, so that it is asked for once.
export function WordField({
  label,
  value,
  onSet,
  placeholder,
  optional,
  mono = true,
  needed = false,
  max = 100,
  focus = false,
  onFocused,
  again = false,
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
  max?: number;
  focus?: boolean;
  onFocused?: () => void;
  // again lets Enter take the same words once more, for a field that does something with them.
  again?: boolean;
  className?: string;
}) {
  const [text, setText] = useState<string | null>(null);
  const dropped = useRef(false);
  const entered = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => setText(null), [value]);
  useEffect(() => {
    if (!focus) return;
    input.current?.focus();
    input.current?.select();
    onFocused?.();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- asked for by focus alone
  }, [focus]);
  const take = () => {
    const same = again && entered.current;
    const v = dropped.current ? undefined : (text ?? (same ? value : undefined))?.trim();
    dropped.current = entered.current = false;
    setText(null);
    if (v === undefined || (v === value && !same) || (needed && !v)) return;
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
          maxLength={max}
          onChange={(e) => setText(e.target.value)}
          onBlur={take}
          onKeyDown={(e) => {
            if (composing(e)) return;
            if (e.key === "Escape") dropped.current = true;
            if (e.key === "Enter") entered.current = true;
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
            <Icon size={16} />
          </button>
        ))}
      </div>
    </div>
  );
}
