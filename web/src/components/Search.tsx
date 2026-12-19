// The search of the header, opened with "/" from any page: type a name, an address, a serial or a
// MAC, and Enter opens the device; a rack's name shows the rack on its plan.
import { useQuery } from "@tanstack/react-query";
import { Columns3, Search, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, call, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { useT } from "../i18n";
import { StatusDot } from "./Bits";
import { useDebounced } from "./Fields";
import { useEscape } from "./Layer";

type Found = { rack: S["Rack"]; device?: undefined } | { device: S["Device"]; rack?: undefined };

const pathOf = (f: Found) => (f.rack ? `/plan/${f.rack.room_id}?rack=${f.rack.id}` : `/devices/${f.device.id}`);

// foundOf puts racks and devices in one list: a rack named as the text starts comes first, as
// "A01" means the rack and not the devices whose notes speak of it; the other racks come last.
export function foundOf(q: string, racks: S["Rack"][], devices: S["Device"][]): Found[] {
  const named = racks.filter((r) => r.name.toLowerCase().startsWith(q.toLowerCase()));
  const rest = racks.filter((r) => !named.includes(r));
  return [...named.map((rack) => ({ rack })), ...devices.map((device) => ({ device })), ...rest.map((rack) => ({ rack }))];
}

export function SearchPalette({ onClose, onPick }: { onClose: () => void; onPick: (path: string) => void }) {
  const { t } = useT();
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const manyRooms = useManyRooms();
  // Where the pointer last was: the rows that come up under a pointer at rest are not pointed at,
  // and Enter opened the one it happened to lie on instead of the first.
  const pointer = useRef("");
  const dq = useDebounced(q.trim(), 150);
  const res = useQuery({
    queryKey: ["devices", "search", dq],
    queryFn: () => call(api.GET("/devices", { params: { query: { q: dq, limit: 12 } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
  });
  const rackRes = useQuery({
    queryKey: ["racks", "search", dq],
    queryFn: () => call(api.GET("/racks", { params: { query: { q: dq, limit: 5 } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
  });
  const items = useMemo(() => (dq ? foundOf(dq, rackRes.data?.items ?? [], res.data?.items ?? []) : []), [dq, rackRes.data, res.data]);
  useEffect(() => setActive(0), [dq]);
  // The list is of what is typed now only once the typing has settled and its answer is in; until
  // then it still shows what the text before found. Enter pressed before that waits for it, and
  // then opens the first device the whole text finds: "web-0" then "2" and Enter opened web-01.
  const settled = q.trim() === dq && (!dq || [res, rackRes].every((r) => r.data !== undefined && !r.isPlaceholderData));
  const [waiting, setWaiting] = useState(false);
  useEffect(() => {
    if (!waiting || !settled) return;
    setWaiting(false);
    if (items[0]) onPick(pathOf(items[0]));
  }, [waiting, settled, items, onPick]);
  // Escape closes the search only: it is the top layer, over any sheet it was opened on. A key
  // listener of its own closed the sheet under it too.
  useEscape(onClose);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") setActive((a) => Math.min(items.length - 1, a + 1));
    else if (e.key === "ArrowUp") setActive((a) => Math.max(0, a - 1));
    else if (e.key === "Enter" && !settled) setWaiting(true);
    else if (e.key === "Enter" && items[active]) onPick(pathOf(items[active]));
    // The field is the one stop of the search, so Tab stays on it: it went on to the page under
    // the shade, where the next keys typed went.
    else if (e.key !== "Tab") return;
    e.preventDefault();
  };
  return createPortal(
    <div className="fixed inset-0 z-[60] bg-[var(--scrim)] px-4 pt-[12vh] [animation:fade-in_120ms]" onMouseDown={onClose}>
      <div className="panel mx-auto w-full max-w-[600px] overflow-hidden rounded-[var(--r-xl)] [animation:pop-in_380ms_var(--spring)]" style={{ boxShadow: "var(--shadow)" }} onMouseDown={(e) => e.stopPropagation()}>
        <div className="flex items-center gap-2.5 px-4">
          <Search size={16} className="flex-none text-ink-3" />
          <input
            autoFocus
            className="h-12 min-w-0 flex-1 bg-transparent text-[15px] outline-none placeholder:text-ink-3"
            placeholder={t("nav.search.hint")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKey}
            aria-label={t("nav.search")}
          />
          <kbd className="max-sm:hidden!">Esc</kbd>
          {/* A phone has no Escape key. */}
          <button className="btn btn-quiet btn-icon -mr-2 sm:hidden" onClick={onClose} aria-label={t("action.close")}>
            <X size={16} />
          </button>
        </div>
        {items.length > 0 && (
          // The rows run from the rule to the foot: a row lit 4 px under the rule drew two
          // lines close together.
          <ul className="max-h-[50vh] overflow-y-auto border-t border-line" role="listbox">
            {items.map((f, i) => (
              <li
                key={pathOf(f)}
                data-found={f.rack ? "rack" : "device"}
                role="option"
                aria-selected={i === active}
                // One line on a wide window; on a phone the name has a line of its own, over the
                // address and the rack: beside them it was cut to its first letter.
                className={`flex min-h-10 cursor-pointer flex-wrap items-center gap-x-3 px-4 py-2 sm:flex-nowrap sm:py-0 ${i === active ? "bg-[var(--hover)]" : ""}`}
                onMouseMove={(e) => {
                  const at = `${e.clientX},${e.clientY}`;
                  if (pointer.current && pointer.current !== at) setActive(i);
                  pointer.current = at;
                }}
                onClick={() => onPick(pathOf(f))}
              >
                {f.device ? (
                  <>
                    <StatusDot status={f.device.status} />
                    <span className="min-w-0 flex-1 truncate font-medium max-sm:basis-[calc(100%-32px)]">{f.device.name}</span>
                    <span className="mono truncate text-ink-3 max-sm:ml-5 max-sm:flex-1">{f.device.host_ip}</span>
                    {/* The rack as the device list writes it: its name, the unit dimmer after it. */}
                    <span className="mono max-w-[60%] flex-none truncate text-right text-ink-2 sm:w-[200px]">
                      {manyRooms && f.device.room_name && <span className="font-sans text-ink-3">{f.device.room_name} </span>}
                      {f.device.rack_name}
                      {f.device.rack_name && f.device.position_u ? <span className="text-ink-3"> U{f.device.position_u}</span> : null}
                    </span>
                  </>
                ) : (
                  <>
                    {/* The plan's own sign of a rack, its middle where the devices' marks have theirs. */}
                    <Columns3 size={14} className="-mx-[3px] flex-none text-ink-2" aria-label={t("plan.tool.rack")} />
                    <span className="mono min-w-0 flex-1 truncate font-medium max-sm:basis-[calc(100%-32px)]">{f.rack.name}</span>
                    <span className="truncate text-ink-3 max-sm:ml-5 max-sm:flex-1">{t("plan.racks.devices", { n: f.rack.devices })}</span>
                    <span className="max-w-[60%] flex-none truncate text-right text-ink-2 sm:w-[200px]">{f.rack.room_name}</span>
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
        {dq && settled && items.length === 0 && <div className="border-t border-line px-4 py-6 text-center text-ink-3">{t("nav.search.none")}</div>}
      </div>
    </div>,
    document.body,
  );
}
