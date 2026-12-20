// PortField is the port of a cable's end: typed, or picked from the ports its device is known to
// have. A collection has read them and LLDP has seen what is at them, and a name typed blind that
// was taken was told of only once the cable had been filled in and sent.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { farSeen } from "../lib/ports";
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
  const shown = all.some((p) => p.port.toLowerCase() === typed) || !typed ? all : all.filter((p) => p.port.toLowerCase().includes(typed));
  const up = open && shown.length > 0;
  const pos = useListPlace(up, () => setOpen(false), field, list, 260);
  useEffect(() => setActive(-1), [value, open]);
  useEffect(() => {
    list.current?.querySelector(`[data-i="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active]);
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
      {up &&
        createPortal(
          <div
            ref={list}
            role="listbox"
            className="panel fixed z-[80] max-h-[260px] overflow-y-auto rounded-[var(--r-md)] py-1 [animation:menu-in_220ms_var(--spring)]"
            style={{
              // Along the field's right side: a longer list grows over the form, not out of it.
              right: document.documentElement.clientWidth - pos.left - pos.width,
              top: pos.up ? undefined : pos.top,
              bottom: pos.up ? window.innerHeight - pos.top : undefined,
              minWidth: Math.max(pos.width, 200),
              maxWidth: pos.left + pos.width - 8,
              boxShadow: "var(--shadow)",
            }}
          >
            {shown.slice(0, 400).map((p, i) => {
              const far = taken(p) ? farOf(p, device) : undefined;
              const seen = far === undefined ? farSeen(p) : undefined;
              return (
                <div
                  key={p.port}
                  data-i={i}
                  role="option"
                  aria-selected={p.port.toLowerCase() === typed}
                  className={`flex h-8 cursor-default items-center gap-4 px-3 ${i === active ? "bg-[var(--hover)]" : ""}`}
                  onMouseMove={pointed(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => pick(p)}
                >
                  <span className={`mono flex-1 whitespace-nowrap ${far !== undefined ? "text-ink-3" : ""}`}>{p.port}</span>
                  {/* Taken, and by what; or else what is seen at it. */}
                  <span className="max-w-[240px] truncate text-xs text-ink-3">
                    {far !== undefined ? (far ? t("cables.port.taken", { far }) : t("cables.port.taken.open")) : seen ? t("cables.port.seen", { far: [seen.device_name || seen.system_name || seen.chassis_id, seen.port].filter(Boolean).join(" ") }) : ""}
                  </span>
                </div>
              );
            })}
          </div>,
          document.body,
        )}
    </>
  );
}
