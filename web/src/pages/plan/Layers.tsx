// The switch of what the plan shows: a button in the legend's bar, and over it a sheet with a
// line for each layer. The button says how many are out of sight, as a wall nobody sees is taken
// for a wall nobody drew.
import { Eye, EyeOff } from "lucide-react";
import { useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Toggle } from "../../components/Fields";
import { useEscape } from "../../components/Layer";
import { useListPlace } from "../../components/listPlace";
import { useT } from "../../i18n";
import { layers, type Layer } from "./layers";

export function LayerSwitch({ there, hidden, onHide }: { there: ReadonlySet<Layer>; hidden: ReadonlySet<Layer>; onHide: (l: Layer, hide: boolean) => void }) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, button, list, 260);
  useEscape(() => (setOpen(false), button.current?.focus()), open);
  // Only the layers the room has something on.
  const rows = layers.filter((l) => there.has(l));
  const n = rows.filter((l) => hidden.has(l)).length;
  if (!rows.length) return null;
  const Icon = n ? EyeOff : Eye;
  return (
    <>
      <button ref={button} type="button" className="btn btn-quiet" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Icon size={14} /> {n ? t("plan.layers.hidden", { n }) : t("plan.layers")}
      </button>
      {open &&
        createPortal(
          <div
            ref={list}
            role="dialog"
            aria-label={t("plan.layers")}
            className="panel fixed z-[80] flex min-w-[190px] flex-col gap-2.5 rounded-[var(--r-md)] p-3 [animation:menu-in_220ms_var(--spring)]"
            style={{ left: pos.left, top: pos.up ? undefined : pos.top, bottom: pos.up ? window.innerHeight - pos.top : undefined, boxShadow: "var(--shadow)" }}
          >
            {rows.map((l) => (
              <div key={l} className="flex items-center justify-between gap-6">
                <label htmlFor={`layer-${l}`}>{t(`plan.layers.${l}`)}</label>
                <Toggle id={`layer-${l}`} checked={!hidden.has(l)} onChange={(on) => onHide(l, !on)} />
              </div>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
}
