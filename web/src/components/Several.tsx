// Some out of a list, and some days of the week: what a condition of an alert channel and a maintenance window are made of.
import { X } from "lucide-react";
import { useT } from "../i18n";
import { Combo, type Option } from "./Fields";

// Several are some out of a list: a combo whose rows are ticked one after the other, and what was picked under it.
export function Several<V extends string | number>({ label, options, value, onChange, placeholder }: { label: string; options: Option<V>[]; value: V[]; onChange: (v: V[]) => void; placeholder?: string }) {
  const { t } = useT();
  const nameOf = (v: V) => {
    const o = options.find((x) => x.value === v);
    return o?.text ?? (typeof o?.label === "string" ? o.label : undefined) ?? (typeof v === "string" ? v : t("views.gone"));
  };
  return (
    <div className="flex flex-col gap-2">
      {options.length > 0 && <Combo<V | null> label={label} value={null} picked={value} placeholder={placeholder ?? t("alerts.where.choose")} onChange={(v) => v !== null && onChange(value.includes(v) ? value.filter((x) => x !== v) : [...value, v])} options={options} />}
      <Picked list={value.map((v) => ({ value: v, label: nameOf(v) }))} onRemove={(v) => onChange(value.filter((x) => x !== v))} />
    </div>
  );
}

// Picked are those that were, each with its way out.
export function Picked<V extends string | number>({ list, onRemove, out = (name) => `- ${name}` }: { list: { value: V; label: string }[]; onRemove: (v: V) => void; out?: (name: string) => string }) {
  if (!list.length) return null;
  return (
    <div className="flex flex-wrap gap-1.5">
      {list.map((x) => (
        <span key={x.value} className="tag max-w-full gap-1">
          <span className="truncate">{x.label}</span>
          <button type="button" className="tap text-ink-3 hover:text-ink" onClick={() => onRemove(x.value)} aria-label={out(x.label)}>
            <X size={12} />
          </button>
        </span>
      ))}
    </div>
  );
}

// Days are the days of the week as a row of buttons, seven of one width.
export function Days({ value, onChange, label }: { value: number[]; onChange: (v: number[]) => void; label: string }) {
  const { t } = useT();
  return (
    <div className="grid max-w-[320px] grid-cols-7 gap-2.5" role="group" aria-label={label}>
      {[1, 2, 3, 4, 5, 6, 7].map((d) => {
        const on = value.includes(d);
        return (
          <button key={d} type="button" className="btn btn-pick btn-sm btn-icon !w-full justify-center" aria-pressed={on} aria-label={t(`alerts.day.long.${d}`)} onClick={() => onChange(on ? value.filter((x) => x !== d) : [...value, d].sort())}>
            {t(`alerts.day.${d}`)}
          </button>
        );
      })}
    </div>
  );
}
