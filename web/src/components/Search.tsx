// Device search, opened with "/" from any page: type a name, an address, a serial or a MAC,
// and Enter opens the device.
import { useQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { api, call } from "../api/client";
import { useT } from "../i18n";
import { StatusDot } from "./Bits";
import { useDebounced } from "./Fields";
import { useEscape } from "./Layer";

export function SearchPalette({ onClose, onPick }: { onClose: () => void; onPick: (id: number) => void }) {
  const { t } = useT();
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const dq = useDebounced(q.trim(), 150);
  const res = useQuery({
    queryKey: ["devices", "search", dq],
    queryFn: () => call(api.GET("/devices", { params: { query: { q: dq, limit: 12 } } })),
    enabled: dq.length > 0,
    placeholderData: (prev) => prev,
  });
  const items = dq ? (res.data?.items ?? []) : [];
  useEffect(() => setActive(0), [dq]);
  // The list is of what is typed now only once the typing has settled and its answer is in; until
  // then it still shows what the text before found. Enter pressed before that waits for it, and
  // then opens the first device the whole text finds: "web-0" then "2" and Enter opened web-01.
  const settled = q.trim() === dq && (!dq || (res.data !== undefined && !res.isPlaceholderData));
  const [waiting, setWaiting] = useState(false);
  useEffect(() => {
    if (!waiting || !settled) return;
    setWaiting(false);
    if (items[0]) onPick(items[0].id);
  }, [waiting, settled, items, onPick]);
  // Escape closes the search only: it is the top layer, over any sheet it was opened on. A key
  // listener of its own closed the sheet under it too.
  useEscape(onClose);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") setActive((a) => Math.min(items.length - 1, a + 1));
    else if (e.key === "ArrowUp") setActive((a) => Math.max(0, a - 1));
    else if (e.key === "Enter" && !settled) setWaiting(true);
    else if (e.key === "Enter" && items[active]) onPick(items[active].id);
    // The field is the one stop of the search, so Tab stays on it: it went on to the page under
    // the shade, where the next keys typed went.
    else if (e.key !== "Tab") return;
    e.preventDefault();
  };
  return createPortal(
    <div className="fixed inset-0 z-[60] bg-[var(--scrim)] px-4 pt-[12vh] [animation:fade-in_120ms]" onMouseDown={onClose}>
      <div className="panel mx-auto w-full max-w-[600px] overflow-hidden rounded-[var(--r-xl)] [animation:pop-in_380ms_var(--spring)]" style={{ boxShadow: "var(--shadow)" }} onMouseDown={(e) => e.stopPropagation()}>
        <div className="flex items-center gap-2.5 px-4">
          <Search size={16} className="text-ink-3" />
          <input
            autoFocus
            className="h-12 flex-1 bg-transparent text-[15px] outline-none placeholder:text-ink-3"
            placeholder={t("nav.search.hint")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKey}
            aria-label={t("nav.search")}
          />
          <kbd>Esc</kbd>
        </div>
        {items.length > 0 && (
          // The rows run from the rule to the foot: a row lit 4 px under the rule drew two
          // lines close together.
          <ul className="max-h-[50vh] overflow-y-auto border-t border-line" role="listbox">
            {items.map((d, i) => (
              <li
                key={d.id}
                role="option"
                aria-selected={i === active}
                className={`flex h-10 cursor-pointer items-center gap-3 px-4 ${i === active ? "bg-[var(--hover)]" : ""}`}
                onMouseEnter={() => setActive(i)}
                onClick={() => onPick(d.id)}
              >
                <StatusDot status={d.status} />
                <span className="min-w-0 flex-1 truncate font-medium">{d.name}</span>
                <span className="mono truncate text-ink-3">{d.host_ip}</span>
                {/* The rack as the device list writes it: its name, the unit dimmer after it. */}
                <span className="mono w-[140px] truncate text-right text-ink-2">
                  {d.rack_name}
                  {d.rack_name && d.position_u ? <span className="text-ink-3"> U{d.position_u}</span> : null}
                </span>
              </li>
            ))}
          </ul>
        )}
        {dq && res.data && items.length === 0 && <div className="border-t border-line px-4 py-6 text-center text-ink-3">{t("devices.none_match")}</div>}
      </div>
    </div>,
    document.body,
  );
}
