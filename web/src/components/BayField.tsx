// Where a device is across its units: as wide as the rack, or one of a number of bays side by
// side (a node of a chassis, half-width gear). How many bays there are is chosen from a list, and
// which one is pressed in a strip drawn as the units are seen from the front.
import { useT } from "../i18n";
import { Combo } from "./Fields";

// The splits offered; another one a device already has (from a file, the API) is offered too.
const splits = [1, 2, 3, 4, 5, 6, 8, 10, 12, 16, 24];
// Past this many the strip's bays are too narrow to press, and the bay is chosen from a list.
const PRESS = 12;

export function BayField({ id, bays, bay, onChange }: { id: string; bays: number; bay: number; onChange: (bays: number, bay: number) => void }) {
  const { t } = useT();
  const counts = splits.includes(bays) ? splits : [...splits, bays].sort((a, b) => a - b);
  return (
    // The split and the place in it stand in the two columns of the form's grid.
    <div className="grid grid-cols-2 items-center gap-4">
      <Combo
        id={id}
        value={bays}
        // Another split starts at its first bay; the old number would be another place in it.
        onChange={(n) => onChange(n, n === bays ? bay : 1)}
        options={counts.map((n) => ({ value: n, label: n === 1 ? t("device.bays.whole") : t("device.bays.n", { n }), text: String(n) }))}
      />
      {bays > 1 && bays <= PRESS && (
        <div className="flex h-[30px] min-w-0 rounded-xs border border-line-2 bg-[var(--field)]" role="radiogroup" aria-label={t("device.bay")}>
          {Array.from({ length: bays }, (_, i) => i + 1).map((n) => (
            <button
              key={n}
              type="button"
              role="radio"
              aria-checked={n === bay}
              aria-label={t("device.bay.n", { n, of: bays })}
              title={t("device.bay.n", { n, of: bays })}
              className={`mono min-w-0 flex-1 border-l border-line text-xs transition-colors duration-100 first:border-l-0 ${n === bay ? "bg-[var(--ink)] text-[var(--panel)]" : "text-ink-3 hover:bg-[var(--hover)] hover:text-ink"}`}
              onClick={() => onChange(bays, n)}
            >
              {n}
            </button>
          ))}
        </div>
      )}
      {bays > PRESS && (
        <Combo
          label={t("device.bay")}
          value={bay}
          onChange={(n) => onChange(bays, n)}
          options={Array.from({ length: bays }, (_, i) => ({ value: i + 1, label: t("device.bay.n", { n: i + 1, of: bays }), text: String(i + 1) }))}
        />
      )}
    </div>
  );
}
