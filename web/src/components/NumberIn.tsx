// NumberIn is a number field with its unit written inside it, at the right.
export function NumberIn({
  id,
  value,
  onChange,
  unit,
  min,
  max,
  step,
  invalid,
  placeholder,
  label,
}: {
  id?: string;
  value: number | null;
  onChange: (v: number | null) => void;
  unit?: string;
  min?: number;
  max?: number;
  step?: number | "any";
  invalid?: boolean;
  placeholder?: string;
  // label names one that has no label of its own beside it.
  label?: string;
}) {
  // A unit of more than two letters keeps the figures off it: a letter of Korean is as wide as two others.
  const wide = [...(unit ?? "")].reduce((n, c) => n + (c > "\u02ff" ? 13 : 8), 0);
  return (
    <div className="with-unit">
      <input
        id={id}
        className="field mono"
        type="number"
        inputMode="decimal"
        min={min}
        max={max}
        step={step}
        placeholder={placeholder}
        aria-label={label}
        style={unit ? (wide > 16 ? { paddingRight: wide + 18 } : undefined) : { paddingRight: 10 }}
        value={value ?? ""}
        aria-invalid={invalid || undefined}
        onChange={(e) => onChange(e.target.value === "" ? null : Number(e.target.value))}
      />
      {unit && <span className="unit">{unit}</span>}
    </div>
  );
}
