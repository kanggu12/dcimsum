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
      // Its face reaches 6 px past its words, line and all: the legend takes it back by as much, and the ring of the
      // keyboard has its room between the face and the edge of the pane, which cut it.
      className="px-[5px]"
      button={
        <>
          <Icon size={14} /> {n ? t("plan.layers.hidden", { n }) : t("plan.layers")}
        </>
      }
    >
      <div className="drop-rows">
        {rows.map((l) => (
          <label key={l} htmlFor={`layer-${l}`} className="drop-row">
            <span className="flex-1 pr-6">{t(`plan.layers.${l}`)}</span>
            <Toggle id={`layer-${l}`} checked={!hidden.has(l)} onChange={(on) => onHide(l, !on)} />
          </label>
        ))}
      </div>
    </Drop>
  );
}
