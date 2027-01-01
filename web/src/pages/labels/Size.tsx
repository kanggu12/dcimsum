// The sizes of labels: those that most printers and sheets take, and any other by its width and height.
import { Field } from "../../components/Fields";
import { useT } from "../../i18n";

// In millimeters.
export const presets: [number, number][] = [
  [25, 12],
  [38, 25],
  [50, 25],
  [62, 29],
  [63.5, 38.1],
  [70, 37],
  [100, 50],
];

export const fits = (v: number) => Number.isFinite(v) && v >= 10 && v <= 300;

export function SizeFields({ w, h, onChange }: { w: number; h: number; onChange: (v: { w?: number; h?: number }) => void }) {
  const { t } = useT();
  const one = (v: number, label: string, change: (v: number) => void) => (
    <Field label={label} error={fits(v) ? undefined : t("labels.error.size")}>
      {(id) => (
        <div className="with-unit">
          <input id={id} className="field mono" type="number" min={10} max={300} step="any" value={Number.isNaN(v) ? "" : v} onChange={(e) => change(e.target.valueAsNumber)} aria-invalid={!fits(v)} />
          <span className="unit">mm</span>
        </div>
      )}
    </Field>
  );
  return (
    <>
      {one(w, t("labels.width"), (w) => onChange({ w }))}
      {one(h, t("labels.height"), (h) => onChange({ h }))}
    </>
  );
}
