// DevicePicker picks one device out of thousands: it looks like the other dropdowns, and its list
// asks the server as one types (a name, an address, a serial), rather than holding every device
// in the page.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Check, ChevronDown, Search, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { api, call } from "../api/client";
import { useT } from "../i18n";
import { StatusDot } from "./Bits";
import { useDebounced } from "./Fields";

export function DevicePicker({
  id,
  value,
  name,
  onChange,
  placeholder,
  invalid,
  clearable,
  className = "",
}: {
  id?: string;
  value: number | null;
  // name is the chosen device's name when the caller knows it; otherwise it is looked up.
  name?: string;
  onChange: (id: number | null, name: string) => void;
  placeholder?: string;
  invalid?: boolean;
  clearable?: boolean;
  className?: string;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [active, setActive] = useState(0);
  const q = useDebounced(text.trim(), 150);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: 0, top: 0, width: 0, up: false });

  const known = useQuery({
    queryKey: ["device", value],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: value! } } })),
    enabled: !!value && !name,
  });
  const shownName = name || known.data?.name || "";
  const found = useQuery({
    queryKey: ["devices", "pick", q],
    queryFn: () => call(api.GET("/devices", { params: { query: { q: q || undefined, limit: 20, sort: "name" } } })),
    enabled: open,
    placeholderData: keepPreviousData,
  });
  const items = found.data?.items ?? [];
  // As in the search: until the typing has settled and its answer is in, the list is of the text
  // before, and Enter waits for the list of the whole text to pick its first device.
  const settled = text.trim() === q && found.data !== undefined && !found.isPlaceholderData;
  const [waiting, setWaiting] = useState(false);

  useLayoutEffect(() => {
    if (!open || !button.current) return;
    const r = button.current.getBoundingClientRect();
    // The list opens upwards when there is no room under the field.
    const up = window.innerHeight - r.bottom < 300 && r.top > 300;
    setPos({ left: r.left, top: up ? r.top - 4 : r.bottom + 4, width: r.width, up });
    setText("");
    setActive(0);
  }, [open]);
  useEffect(() => setActive(0), [q]);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!list.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node)) setOpen(false);
    };
    const away = () => setOpen(false);
    window.addEventListener("mousedown", close);
    window.addEventListener("resize", away);
    return () => {
      window.removeEventListener("mousedown", close);
      window.removeEventListener("resize", away);
    };
  }, [open]);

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
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") setActive((a) => Math.min(items.length - 1, a + 1));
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
        <span className={`min-w-0 flex-1 truncate ${value ? "" : "text-ink-3"}`}>{value ? shownName : placeholder}</span>
        {/* Room for the clear button, which sits over the field. */}
        {clearable && value ? <span className="w-4 flex-none" /> : <ChevronDown size={14} className="flex-none text-ink-3" />}
      </button>
      {clearable && value ? (
        <button
          type="button"
          className="absolute top-1/2 right-1.5 grid h-5 w-5 -translate-y-1/2 place-items-center rounded-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink"
          onClick={() => onChange(null, "")}
          aria-label={t("action.clear")}
          title={t("action.clear")}
        >
          <X size={13} />
        </button>
      ) : null}
      {open &&
        createPortal(
          <div
            ref={list}
            role="listbox"
            className="panel fixed z-[80] flex max-h-[320px] flex-col rounded-[var(--r-md)] [animation:menu-in_220ms_var(--spring)]"
            style={{
              left: pos.left,
              top: pos.up ? undefined : pos.top,
              bottom: pos.up ? window.innerHeight - pos.top : undefined,
              width: Math.max(pos.width, 260),
              maxWidth: "calc(100vw - 16px)",
              boxShadow: "var(--shadow)",
            }}
          >
            <div className="relative border-b border-line p-1.5">
              <Search size={13} className="pointer-events-none absolute top-1/2 left-3.5 -translate-y-1/2 text-ink-3" />
              <input
                autoFocus
                className="field h-7 pl-7"
                value={text}
                placeholder={t("admin.device.find")}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={onKey}
                aria-label={t("admin.device.find")}
              />
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto py-1">
              {items.map((d, i) => (
                <div
                  key={d.id}
                  role="option"
                  aria-selected={d.id === value}
                  className={`mx-1 flex h-8 cursor-default items-center gap-2 rounded-[var(--r-sm)] px-2 ${i === active ? "bg-[var(--hover)]" : ""}`}
                  onMouseEnter={() => setActive(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => pick(i)}
                >
                  <Check size={14} className={d.id === value ? "flex-none text-accent" : "invisible flex-none"} />
                  <StatusDot status={d.status} />
                  <span className="min-w-0 flex-1 truncate">{d.name}</span>
                  <span className="mono truncate text-xs text-ink-3">{d.rack_name ? `${d.rack_name}${d.position_u ? ` U${d.position_u}` : ""}` : d.host_ip}</span>
                </div>
              ))}
              {found.data && items.length === 0 && <div className="px-3 py-3 text-ink-3">{t("devices.none_match")}</div>}
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
}
