// The model of a device, typed freely or taken from the models already here. One that is taken
// brings along how the others of it are mounted.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { DropPane } from "./DropPane";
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
  const words = value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const found = (models.data?.items ?? []).filter((m) => words.every((w) => `${m.manufacturer} ${m.model}`.toLowerCase().includes(w))).slice(0, SHOWN);
  // What is typed is a model of the list, whole: there is nothing to offer.
  const shown = found.length === 1 && found[0]!.model === value ? [] : found;
  useEffect(() => setActive(-1), [value]);
  const pos = useListPlace(open && shown.length > 0, setOpen, field, list);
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
      {open && shown.length > 0 && (
        // The field keeps the keyboard.
        <DropPane ref={list} at={pos} role="listbox" onMouseDown={(e) => e.preventDefault()}>
          <div className="drop-rows">
            {shown.map((m, i) => (
              <div
                key={`${m.manufacturer}/${m.model}`}
                role="option"
                aria-selected={i === active}
                data-active={i === active || undefined}
                className="drop-row"
                onMouseMove={pointed(i)}
                onClick={() => take(m)}
              >
                <span className="min-w-0 flex-1 truncate">{[m.manufacturer, m.model].filter(Boolean).join(" ")}</span>
                <span className="drop-hint">{t("model.known", { n: m.devices, u: m.height_u })}</span>
              </div>
            ))}
          </div>
        </DropPane>
      )}
    </>
  );
}
