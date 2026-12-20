// The model of a device, typed freely or taken from the models already here. One that is taken
// brings along how the others of it are mounted.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

// How many are offered at once: the most used that match.
const SHOWN = 8;

export function ModelField({
  id,
  value,
  onChange,
  onTake,
  invalid,
}: {
  id: string;
  value: string;
  onChange: (v: string) => void;
  onTake: (m: S["DeviceModel"]) => void;
  invalid?: boolean;
}) {
  const { t } = useT();
  const models = useQuery({ queryKey: ["device-models"], queryFn: () => call(api.GET("/device-models")) });
  const [open, setOpen] = useState(false);
  // -1 is no line: Enter then is the form's, and what was typed stays.
  const [active, setActive] = useState(-1);
  const pointed = usePointed(setActive);
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, field, list, 260);
  const words = value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const found = (models.data?.items ?? []).filter((m) => words.every((w) => `${m.manufacturer} ${m.model}`.toLowerCase().includes(w))).slice(0, SHOWN);
  // What is typed is a model of the list, whole: there is nothing to offer.
  const shown = found.length === 1 && found[0]!.model === value ? [] : found;
  useEffect(() => setActive(-1), [value]);
  // The list is as wide as the field, and wider where a name needs it.
  const [width, setWidth] = useState<number>();
  useLayoutEffect(() => setWidth(undefined), [open, value]);
  useLayoutEffect(() => {
    if (!open || width !== undefined || !list.current || !pos.width) return;
    const natural = list.current.offsetWidth;
    setWidth(natural <= pos.width ? pos.width : Math.max(natural, pos.width + 12));
  }, [open, width, pos.width]);
  const take = (m: S["DeviceModel"]) => {
    onTake(m);
    setOpen(false);
  };
  return (
    <>
      <input
        ref={field}
        id={id}
        className="field"
        value={value}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={open && shown.length > 0}
        aria-invalid={invalid || undefined}
        autoComplete="off"
        onChange={(e) => {
          onChange(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          if (!open || !shown.length || composing(e)) return;
          if (e.key === "ArrowDown") setActive((a) => Math.min(shown.length - 1, a + 1));
          else if (e.key === "ArrowUp") setActive((a) => Math.max(-1, a - 1));
          else if (e.key === "Enter" && active >= 0) take(shown[active]!);
          else if (e.key === "Escape") setOpen(false);
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
      />
      {open &&
        shown.length > 0 &&
        createPortal(
          <div
            ref={list}
            role="listbox"
            className="panel fixed z-[80] max-h-[280px] overflow-y-auto rounded-[var(--r-md)] py-1 [animation:menu-in_220ms_var(--spring)]"
            style={{ left: pos.left, top: pos.up ? undefined : pos.top, bottom: pos.up ? window.innerHeight - pos.top : undefined, minWidth: pos.width, width, boxShadow: "var(--shadow)" }}
            // The field keeps the keyboard.
            onMouseDown={(e) => e.preventDefault()}
          >
            {shown.map((m, i) => (
              <div
                key={`${m.manufacturer}/${m.model}`}
                role="option"
                aria-selected={i === active}
                className={`flex h-8 cursor-default items-center gap-3 px-3 whitespace-nowrap ${i === active ? "bg-[var(--hover)]" : ""}`}
                onMouseMove={pointed(i)}
                onClick={() => take(m)}
              >
                <span className="min-w-0 flex-1 truncate">{[m.manufacturer, m.model].filter(Boolean).join(" ")}</span>
                <span className="text-xs text-ink-3">{t("model.known", { n: m.devices, u: m.height_u })}</span>
              </div>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
}
