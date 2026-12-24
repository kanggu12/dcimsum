// The ports of a model: a line for each run of names that count on, with what they are for and what plugs
// in. Read, they are a list; written, each line has its three fields.
import { Plus, X } from "lucide-react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { countPorts, portType, portTypes } from "../lib/models";
import { withCode } from "./Code";
import { Combo } from "./Fields";

export type Line = S["ModelPorts"];
const groups = ["network", "console", "inlet", "outlet", "front", "rear"] as const;

// PortList is the ports as they are, each run of names with how many it is.
export function PortList({ ports }: { ports: readonly Line[] }) {
  const { t } = useT();
  return (
    <ul className="grid gap-y-1.5">
      {ports.map((p, i) => (
        // What they are for stands once, before the first line of its group.
        <li key={`${p.group}/${p.names}`} className="grid grid-cols-[84px_minmax(0,1fr)_auto] items-baseline gap-x-3">
          <span className="text-ink-3">{p.group !== ports[i - 1]?.group ? t(`models.port.group.${p.group}`) : ""}</span>
          <span className="mono break-words">{p.names}</span>
          <span className="text-right text-ink-2">{portType(p.type)}</span>
        </li>
      ))}
    </ul>
  );
}

export function PortsEditor({ value, onChange, error }: { value: Line[]; onChange: (v: Line[]) => void; error: (i: number) => string | undefined }) {
  const { t } = useT();
  const set = (i: number, v: Partial<Line>) => onChange(value.map((x, k) => (k === i ? { ...x, ...v } : x)));
  // A type that is none of the usual ones stays among the choices of its line.
  const types = (own?: string) => [{ value: "", label: t("models.port.any") }, ...[...(own && !portTypes.includes(own) ? [own] : []), ...portTypes].map((v) => ({ value: v, label: portType(v), text: `${portType(v)} ${v}` }))];
  return (
    <div className="grid gap-y-2.5">
      {value.map((p, i) => {
        const n = countPorts(p.names);
        const bad = error(i);
        return (
          <div key={i}>
            {/* On a phone the names have a line of their own, under what the ports are. */}
            <div className="grid grid-cols-[1fr_1fr_auto] items-center gap-2.5 sm:grid-cols-[124px_minmax(0,1fr)_144px_auto]">
              <Combo label={t("device.kind")} value={p.group} onChange={(group) => set(i, { group })} options={groups.map((g) => ({ value: g, label: t(`models.port.group.${g}`) }))} />
              <input
                className="field mono max-sm:order-last max-sm:col-span-3"
                aria-label={t("models.port.names")}
                placeholder="Ethernet1/[1-48]"
                spellCheck={false}
                autoComplete="off"
                autoFocus={!p.names}
                aria-invalid={!!bad || undefined}
                value={p.names}
                onChange={(e) => set(i, { names: e.target.value })}
              />
              <Combo label={t("models.port.type")} value={p.type ?? ""} onChange={(type) => set(i, { type: type || undefined })} options={types(p.type)} />
              <button type="button" className="btn btn-quiet btn-icon" onClick={() => onChange(value.filter((_, k) => k !== i))} aria-label={t("models.port.remove")} title={t("models.port.remove")}>
                <X size={14} />
              </button>
            </div>
            {bad ? <div className="error-text">{withCode(bad)}</div> : n > 1 && <div className="hint">{t("models.port.count", { n })}</div>}
          </div>
        );
      })}
      <div>
        {/* The next line is of the group and the type of the one before it. */}
        <button type="button" className="btn" onClick={() => onChange([...value, { group: value.at(-1)?.group ?? "network", type: value.at(-1)?.type, names: "" }])}>
          <Plus size={14} /> {t("models.port.add")}
        </button>
      </div>
    </div>
  );
}
