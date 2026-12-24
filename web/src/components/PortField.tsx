// PortField is the port of a cable's end: typed, or picked from the ports its device is known to
// have. A collection has read them and LLDP has seen what is at them, and a name typed blind that
// was taken was told of only once the cable had been filled in and sent.
import { useQuery } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { portType } from "../lib/models";
import { farSeen } from "../lib/ports";
import { DropPane } from "./DropPane";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

type Port = S["DevicePort"];

// farOf is what is at the other end of a port by its cable, for the device it belongs to.
const farOf = (p: Port, device: number) => {
  const c = p.cable;
  if (!c) return undefined;
  const here = (e?: S["CableEnd"]) => e?.device_id === device && e.port.toLowerCase() === p.port.toLowerCase();
  const far = here(c.a) ? c.b : c.a;
  return far ? `${far.device_name} ${far.port}` : "";
};

// More than these are found by typing.
const MOST = 400;

export function PortField({ id, device, cable, value, onChange, onPick, placeholder, invalid }: {
  id: string;
  // device is whose port it is; without one there is nothing to pick from.
  device: number;
  // cable is the one being changed: the ports it is in are not taken by another.
  cable?: number;
  value: string;
  onChange: (port: string) => void;
  // onPick is called with a port taken from the list, for what is known of its other end.
  onPick?: (p: Port) => void;
  placeholder?: string;
  invalid?: boolean;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  // Nothing is lit until the arrows are used, so that Enter after typing sends the form.
  const [active, setActive] = useState(-1);
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const ports = useQuery({
    queryKey: ["device", device, "ports", { free: true }],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: device }, query: { free: true } } })),
    enabled: device > 0,
  });
  // The free ports first: a cable goes into one of those, and on a switch in use they stood at the
  // end of a long list.
  const taken = (p: Port) => !!p.cable && p.cable.id !== cable;
  const all = ((device > 0 && ports.data?.items) || []).toSorted((a, b) => Number(taken(a)) - Number(taken(b)));
  const typed = value.trim().toLowerCase();
  // A whole name in the field is the one picked, not a search: the others are there to change to.
  const found = all.some((p) => p.port.toLowerCase() === typed) || !typed ? all : all.filter((p) => p.port.toLowerCase().includes(typed));
  const shown = found.slice(0, MOST);
  const up = open && shown.length > 0;
  const pos = useListPlace(up, () => setOpen(false), field, list);
  useEffect(() => setActive(-1), [value, open]);
  const pick = (p: Port) => {
    onChange(p.port);
    onPick?.(p);
    setOpen(false);
  };
  const pointed = usePointed(setActive);
  const onKey = (e: React.KeyboardEvent) => {
    if (composing(e)) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      if (!shown.length) return;
      if (!open) setOpen(true);
      else setActive((a) => (e.key === "ArrowDown" ? Math.min(shown.length - 1, a + 1) : Math.max(0, a - 1)));
    } else if (e.key === "Enter" && up && active >= 0) pick(shown[active]!);
    else if (e.key === "Escape" && up) setOpen(false);
    else {
      if (e.key === "Tab") setOpen(false);
      return;
    }
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <>
      <input
        id={id}
        ref={field}
        className="field mono"
        role="combobox"
        aria-expanded={up}
        aria-autocomplete="list"
        autoComplete="off"
        spellCheck={false}
        placeholder={placeholder}
        value={value}
        aria-invalid={invalid || undefined}
        onChange={(e) => {
          onChange(e.target.value);
          setOpen(true);
        }}
        onClick={() => setOpen(true)}
        onKeyDown={onKey}
      />
      {up && (
        // From the field's right side: a longer list grows over the form, not out of it.
        <DropPane ref={list} at={pos} by={field} role="listbox" lit={active} min={200} side="right">
          {shown.map((p, i) => {
            const far = taken(p) ? farOf(p, device) : undefined;
            const seen = far === undefined ? farSeen(p) : undefined;
            return (
              <div
                key={p.port}
                role="option"
                aria-selected={p.port.toLowerCase() === typed}
                data-active={i === active || undefined}
                className="drop-row"
                onMouseMove={pointed(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(p)}
              >
                <span className={`mono flex-1 ${far !== undefined ? "text-ink-3" : ""}`}>{p.port}</span>
                {/* Taken, and by what; or else what is seen at it, or what plugs in by its model. */}
                <span className="drop-hint max-w-[240px]">
                  {far !== undefined ? (far ? t("cables.port.taken", { far }) : t("cables.port.taken.open")) : seen ? t("cables.port.seen", { far: [seen.device_name || seen.system_name || seen.chassis_id, seen.port].filter(Boolean).join(" ") }) : portType(p.type)}
                </span>
                <Check size={14} className="drop-check" />
              </div>
            );
          })}
          {found.length > MOST && <div className="drop-none">{t("cables.port.more", { n: found.length - MOST })}</div>}
        </DropPane>
      )}
    </>
  );
}
