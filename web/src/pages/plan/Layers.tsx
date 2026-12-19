// The switch of what the plan shows: a button in the legend's bar, and over it a sheet with a
// line for each layer. The button says how many are out of sight, as a wall nobody sees is taken
// for a wall nobody drew.
import { Eye, EyeOff } from "lucide-react";
import { Drop } from "../../components/Drop";
import { Toggle } from "../../components/Fields";
import { useT } from "../../i18n";
import { layers, type Layer } from "./layers";

export function LayerSwitch({ there, hidden, onHide }: { there: ReadonlySet<Layer>; hidden: ReadonlySet<Layer>; onHide: (l: Layer, hide: boolean) => void }) {
  const { t } = useT();
  // Only the layers the room has something on.
  const rows = layers.filter((l) => there.has(l));
  const n = rows.filter((l) => hidden.has(l)).length;
  if (!rows.length) return null;
  const Icon = n ? EyeOff : Eye;
  return (
    <Drop
      name={t("plan.layers")}
      button={
        <>
          <Icon size={14} /> {n ? t("plan.layers.hidden", { n }) : t("plan.layers")}
        </>
      }
    >
      {rows.map((l) => (
        <div key={l} className="flex items-center justify-between gap-6">
          <label htmlFor={`layer-${l}`}>{t(`plan.layers.${l}`)}</label>
          <Toggle id={`layer-${l}`} checked={!hidden.has(l)} onChange={(on) => onHide(l, !on)} />
        </div>
      ))}
    </Drop>
  );
}
