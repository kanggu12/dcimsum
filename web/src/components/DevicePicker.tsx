// DevicePicker picks one device out of thousands: it looks like the other dropdowns, and its list
// asks the server as one types (a name, an address, a serial), rather than holding every device
// in the page.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Check, ChevronDown, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { StatusDot } from "./Bits";
import { DropPane } from "./DropPane";
import { DropFilter, useDebounced } from "./Fields";
import { composing, usePointed } from "./listKeys";
import { useListPlace } from "./listPlace";

// One list for every picker without any, so that it is not a new one each time it is drawn.
const none: Extra[] = [];

// Extra is a device that is not on record yet, such as one a step of a work order puts in: it is
// offered over those that are, under an id of its own that no device has (below 0).
export type Extra = { id: number; name: string; hint: string };

export function DevicePicker({
  id,
  value,
  name,
  onChange,
  placeholder,
  filter,
  invalid,
  clearable,
  openNow,
  kinds,
  extra = none,
  className = "",
}: {
  id?: string;
  value: number | null;
  // name is the chosen device's name when the caller knows it; otherwise it is looked up.
  name?: string;
  onChange: (id: number | null, name: string) => void;
  placeholder?: string;
  // filter is set where it narrows a list: with none picked, the placeholder is what is chosen.
  filter?: boolean;
  invalid?: boolean;
  clearable?: boolean;
  // openNow opens the list with the form, where picking a device is all the form was opened for.
  openNow?: boolean;
  // kinds keeps the list to devices of those kinds, where no other can be chosen (a UPS, a PDU).
  kinds?: S["Device"]["kind"][];
  extra?: Extra[];
  className?: string;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(!!openNow);
  const [text, setText] = useState("");
  const [active, setActive] = useState(0);
  const q = useDebounced(text.trim(), 150);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);

  const known = useQuery({
    queryKey: ["device", value],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: value! } } })),
    enabled: !!value && value > 0 && !name,
  });
  const shownName = name || extra.find((x) => x.id === value)?.name || known.data?.name || "";
  const found = useQuery({
    queryKey: ["devices", "pick", q, kinds],
    queryFn: () => call(api.GET("/devices", { params: { query: { q: q || undefined, limit: 20, sort: "name", kind: kinds } } })),
    enabled: open,
    placeholderData: keepPreviousData,
  });
  // Those not on record yet first, as the text typed has them.
  const ahead = extra.filter((x) => x.name.toLowerCase().includes(text.trim().toLowerCase()));
  const items: { id: number; name: string; device?: S["Device"]; hint: string }[] = [
    ...ahead,
    ...(found.data?.items ?? []).map((d) => ({ id: d.id, name: d.name, device: d, hint: (d.rack_name ? `${d.rack_name}${d.position_u ? ` U${d.position_u}` : ""}` : d.host_ip) ?? "" })),
  ];
  // As in the search: until the typing has settled and its answer is in, the list is of the text
  // before, and Enter waits for the list of the whole text to pick its first device.
  const settled = text.trim() === q && found.data !== undefined && !found.isPlaceholderData;
  const [waiting, setWaiting] = useState(false);

  const pos = useListPlace(open, setOpen, button, list);
  useLayoutEffect(() => {
    if (!open) return;
    setText("");
    setActive(0);
  }, [open]);
  useEffect(() => setActive(0), [q]);
  const pick = (i: number) => {
    const d = items[i];
    if (d) onChange(d.id, d.name);
    setOpen(false);
    button.current?.focus();
  };
  useEffect(() => {
    if (!waiting || !settled) return;
    setWaiting(false);
    pick(0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting, settled]);
  // A list closed by other means drops a wait that was left.
  useEffect(() => {
    if (!open) setWaiting(false);
  }, [open]);
  const pointed = usePointed(setActive);
  const onKey = (e: React.KeyboardEvent) => {
    if (composing(e)) return;
    // As from any list: closed, with the keyboard at the button, which Tab goes on from.
    if (e.key === "Tab") {
      setOpen(false);
      button.current?.focus();
      return;
    }
    // Before the rows are there the first of them stays the one.
    if (e.key === "ArrowDown") setActive((a) => Math.max(0, Math.min(items.length - 1, a + 1)));
    else if (e.key === "ArrowUp") setActive((a) => Math.max(0, a - 1));
    else if (e.key === "Enter" && !settled) setWaiting(true);
    else if (e.key === "Enter") pick(active);
    else if (e.key === "Escape") {
      setOpen(false);
      button.current?.focus();
    } else return;
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <div className={`relative ${className}`}>
      <button
        id={id}
        ref={button}
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-invalid={invalid || undefined}
        className="field flex items-center gap-2 text-left"
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (!open && (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            setOpen(true);
          }
        }}
      >
        {/* In a filter none picked is a choice too, all of them, and reads as the ones beside it do. */}
        <span className={`min-w-0 flex-1 truncate ${value || filter ? "" : "text-ink-3"}`}>{value ? shownName : (placeholder ?? t("admin.device.find"))}</span>
        {/* Room for the clear button, which sits over the field. */}
        {clearable && value ? <span className="w-4 flex-none" /> : <ChevronDown size={14} className="drop-sign" />}
      </button>
      {clearable && value ? (
        <button
          type="button"
          className="absolute top-1/2 right-1.5 grid h-5 w-5 -translate-y-1/2 place-items-center rounded-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink"
          onClick={() => onChange(null, "")}
          aria-label={t("action.clear")}
          title={t("action.clear")}
        >
          <X size={14} />
        </button>
      ) : null}
      {open && (
        // As wide as it will be from the start: its rows come from the server.
        <DropPane ref={list} at={pos} by={button} role="listbox" lit={active} min={280} fixed filter={<DropFilter label={t("admin.device.find")} value={text} onChange={setText} onKeyDown={onKey} />}>
          {items.map((d, i) => (
            <div
              key={d.id}
              role="option"
              aria-selected={d.id === value}
              data-active={i === active || undefined}
              className="drop-row"
              onMouseMove={pointed(i)}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => pick(i)}
            >
              <StatusDot status={d.device?.status ?? "planned"} />
              <span className="min-w-0 flex-1 truncate">{d.name}</span>
              <span className={`drop-hint ${d.device ? "mono" : ""}`}>{d.hint}</span>
              <Check size={14} className="drop-check" />
            </div>
          ))}
          {found.data && items.length === 0 && <div className="drop-none">{t("devices.none_match")}</div>}
        </DropPane>
      )}
    </div>
  );
}
