// The cabling of a room or of one device, drawn: switches at the left by their tiers, what they
// serve at the right in its racks, and a line for the cables between two of them. A big room starts
// with its racks closed, one line each; a press on a device, a rack or a line lights what runs to
// it and lists those cables at the foot of the window. A cable of the list followed through its
// patch panels lights the devices and cables of the whole way.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronRight, Plus, X } from "lucide-react";
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead, StatusDot } from "../../components/Bits";
import { CableForm, CableStatus, WireKind, cableKinds, wireOf, type CableKind } from "../../components/CableForm";
import { LinksButton } from "../../components/CableLinks";
import { DevicePicker } from "../../components/DevicePicker";
import { Combo } from "../../components/Fields";
import { can } from "../../components/Header";
import { useEscape } from "../../components/Layer";
import { Sk, SkText, useArrive } from "../../components/Skeleton";
import { FollowButton, TraceSheet, useTrace } from "../../components/Trace";
import { useT } from "../../i18n";
import { draw, touching, type Drawing, type MapBox } from "../../lib/cablemap";
import { CableTabs } from "./Tabs";
import { mayCable } from "../../lib/where";

export function CableMap({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const device = Number(params.get("device")) || 0;
  const kind = (params.get("kind") ?? "") as CableKind | "";
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  // One device, or the room in the address bar, or the first that has racks.
  const room = device ? 0 : Number(params.get("room")) || ((rooms.data?.items.find((r) => r.racks > 0) ?? rooms.data?.items[0])?.id ?? 0);
  const roomName = rooms.data?.items.find((r) => r.id === room)?.name ?? "";
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, String(v));
      else next.delete(k);
    }
    setParams(next, { replace: true });
    setPick("");
    setFollow(0);
  };
  const scope = { device_id: device || undefined, room_id: room || undefined, kind: kind || undefined };
  const map = useQuery({
    queryKey: ["cables", "map", scope],
    queryFn: () => call(api.GET("/cables/map", { params: { query: scope } })),
    enabled: !!(device || room),
    placeholderData: keepPreviousData,
  });
  const devices = useMemo(() => map.data?.devices ?? [], [map.data]);
  const cables = useMemo(() => map.data?.cables ?? [], [map.data]);

  // The drawing fills the panel's width, measured.
  const frame = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const el = frame.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);
  // The racks opened or closed by hand, for as long as the page is of one room or device.
  const [toggled, setToggled] = useState<{ of: string; racks: ReadonlySet<string> }>({ of: "", racks: new Set() });
  const of = `${device} ${room}`;
  const racks = toggled.of === of ? toggled.racks : none;
  const drawing = useMemo(() => draw(devices, cables, width, racks, roomName), [devices, cables, width, racks, roomName]);
  const toggle = (keys: string[]) => {
    const next = new Set(racks);
    for (const k of keys) if (!next.delete(k)) next.add(k);
    setToggled({ of, racks: next });
  };
  const closed = drawing.racks.filter((r) => !r.open);

  const [pick, setPick] = useState("");
  const [adding, setAdding] = useState(false);
  // The cable followed through the patch panels: its sheet is open while sheet is set, and its way
  // stays lit on the drawing after the sheet is closed, until something else is pressed.
  const [follow, setFollow] = useState(0);
  const [sheet, setSheet] = useState(false);
  const way = useTrace(follow ? { cable: follow } : null);
  const lit = useMemo(() => {
    if (!follow || !way.data) return undefined;
    const ends = way.data.hops.flatMap((h) => [h.from, h.to]).filter((e): e is S["CableEnd"] => !!e);
    return { devices: new Set(ends.map((e) => e.device_id)), cables: new Set(way.data.hops.map((h) => h.cable.id)) };
  }, [follow, way.data]);
  // What was picked may be gone: deleted, or inside a rack that was closed.
  const picked = drawing.boxes.some((b) => b.key === pick) || drawing.lines.some((l) => l.key === pick) ? pick : "";
  useEscape(() => (setPick(""), setFollow(0)), !!picked && !adding && !sheet);
  // A new cable begins at the device that is picked, or that the page is of.
  const at = drawing.boxes.find((b) => b.key === picked)?.device ?? devices.find((d) => d.id === device);

  const differ = cables.filter((c) => c.differs).length;
  const planned = cables.filter((c) => c.status === "planned").length;
  const kinds = cableKinds.map((k) => [k, cables.filter((c) => c.kind === k).length] as const).filter(([, n]) => n > 0);
  const loose = cables.filter((c) => !c.b && !c.elsewhere).length;
  // With the other end at a device that who is signed in does not see: there is nothing to draw the line to.
  const away = cables.filter((c) => c.elsewhere).length;
  const waiting = !map.data && (map.isLoading || rooms.isLoading);
  const arrive = useArrive(!!map.data);
  const error = map.data ? null : (map.error ?? rooms.error);
  return (
    <>
      <PageHead
        title={t("cables.title")}
        facts={
          !map.data ? (
            waiting && <SkText w={180} />
          ) : (
            <>
              <span>{t("cables.map.count", { n: cables.length, devices: devices.length })}</span>
              {away > 0 && <span>{t("teams.elsewhere.n", { n: away })}</span>}
              {loose > 0 && <span>{t("cables.map.loose", { n: loose })}</span>}
              {differ > 0 && (
                <span className="inline-flex items-center gap-2 text-warn">
                  <span className="dot dot-warn" />
                  {t("cables.differ_count", { n: differ })}
                </span>
              )}
              {planned > 0 && (
                <span className="inline-flex items-center gap-2">
                  <svg width="23" height="2" aria-hidden="true">
                    <line x1="0" y1="1" x2="23" y2="1" stroke="currentColor" strokeWidth="1.5" strokeDasharray="5 4" />
                  </svg>
                  {t("cables.map.planned", { n: planned })}
                </span>
              )}
            </>
          )
        }
        actions={
          operator && (
            <>
              <LinksButton />
              <button className="btn btn-primary" onClick={() => setAdding(true)}>
                <Plus size={14} /> {t("cables.add")}
              </button>
            </>
          )
        }
      />
      <CableTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        {/* On a phone two filters share a row. */}
        <div className="min-w-0 flex-[1_1_140px] sm:w-[200px] sm:flex-none">
          <Combo
            value={room}
            onChange={(v) => update({ room: v, device: null })}
            options={[...(device ? [{ value: 0, label: t("cables.map.any_room") }] : []), ...(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, hint: r.site_name }))]}
          />
        </div>
        <DevicePicker filter className="min-w-0 flex-[1_1_140px] sm:w-[200px] sm:flex-none" value={device || null} onChange={(id) => update({ device: id })} placeholder={t("cables.map.one_device")} clearable />
        <div className="min-w-0 flex-[1_1_140px] sm:w-[150px] sm:flex-none">
          <Combo value={kind} onChange={(v) => update({ kind: v })} options={[{ value: "" as CableKind | "", label: t("cables.any_kind") }, ...cableKinds.map((k) => ({ value: k as CableKind | "", label: <WireKind kind={k} />, text: t(`cables.kind.${k}`) }))]} />
        </div>
        {drawing.racks.length > 1 && (
          <button className="btn sm:ml-auto" onClick={() => toggle((closed.length ? closed : drawing.racks).map((r) => r.key))}>
            {closed.length ? t("cables.map.open_all") : t("cables.map.close_all")}
          </button>
        )}
      </div>
      {error ? (
        <ErrorNote error={error} retry={() => (rooms.error ? rooms.refetch() : map.refetch())} />
      ) : (
        <div className="panel px-4 pt-3 pb-4 sm:px-5 sm:pt-4 sm:pb-5">
          {/* Always there, as its width is measured before the cables have come. */}
          <div ref={frame}>
            {waiting ? (
              <Waiting />
            ) : cables.length === 0 ? (
              <Empty title={kind ? t("cables.none_match") : device ? t("cables.map.none_device") : t("cables.map.none_room")} />
            ) : (
              width > 0 && (
                <div className={`${arrive} ${map.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                  {/* What the colours are, when there is more than one to tell apart. */}
                  {(kinds.length > 1 || differ > 0) && (
                    <ul className="mb-4 flex flex-wrap gap-x-6 gap-y-1 text-ink-2">
                      {kinds.map(([k, n]) => (
                        <li key={k} className="flex items-center gap-2">
                          <WireKind kind={k} /> <span className="text-ink tabular-nums">{n}</span>
                        </li>
                      ))}
                      {/* Other than the devices say: in the colour of a warning, which a power
                          cable's is near, and so with a mark on the line as well. */}
                      {differ > 0 && (
                        <li className="flex items-center gap-2">
                          <svg width="26" height="10" aria-hidden="true">
                            <line x1="0" y1="5" x2="26" y2="5" stroke="var(--warn-dot)" strokeWidth="2" />
                            <Differs x={13} y={5} />
                          </svg>
                          {t("cables.map.differs")} <span className="text-ink tabular-nums">{differ}</span>
                        </li>
                      )}
                    </ul>
                  )}
                  <Picture drawing={drawing} own={roomName} focus={device ? `device ${device}` : ""} picked={picked} way={lit} onPick={(k) => (setPick(k === picked ? "" : k), setFollow(0))} onToggle={(k) => toggle([k])} />
                </div>
              )
            )}
          </div>
        </div>
      )}
      {adding && <CableForm from={at && { a: { device_id: at.id, device_name: at.name, port: "" } }} onClose={() => setAdding(false)} />}
      {picked && map.data && (
        <>
          {/* As much room under the drawing as the list takes, so that its foot can be scrolled clear. */}
          <div className="h-[300px]" aria-hidden="true" />
          <Cabling
            drawing={drawing}
            cables={cables}
            devices={devices}
            picked={picked}
            may={(c) => operator && !c.elsewhere}
            me={me}
            alone={device}
            followed={follow}
            onFollow={(id) => (setFollow(id), setSheet(true))}
            onOnly={(id) => update({ device: id })}
            onClose={() => (setPick(""), setFollow(0))}
          />
        </>
      )}
      {sheet && follow > 0 && <TraceSheet of={{ cable: follow }} onClose={() => setSheet(false)} />}
    </>
  );
}

const none: ReadonlySet<string> = new Set();

// Differs is the mark on a line that is not as the devices say: a cross on the drawing's ground,
// told from the other lines without its colour.
const Differs = ({ x, y }: { x: number; y: number }) => (
  <g transform={`translate(${x} ${y})`} style={{ pointerEvents: "none" }}>
    <circle r="5" style={{ fill: "var(--panel)" }} />
    <path d="M-3 -3L3 3M-3 3L3 -3" style={{ stroke: "var(--warn-dot)" }} strokeWidth="1.75" strokeLinecap="round" />
  </g>
);

// Waiting is the drawing's place before it comes: three columns of boxes.
function Waiting() {
  return (
    <div className="flex items-center justify-between" aria-hidden="true">
      {[2, 6, 6].map((n, col) => (
        <div key={col} className="flex w-[22%] flex-col gap-2.5">
          {Array.from({ length: n }, (_, i) => (
            <Sk key={i} h={col === 2 ? 40 : 32} />
          ))}
        </div>
      ))}
    </div>
  );
}

// Picture is the drawing itself: the lines in one SVG under the boxes, which are buttons. What is
// lit is drawn again over the rest and the rest is dimmed as a whole: a hall with every rack open
// has thousands of lines and boxes, too many to draw again each time the pointer moves.
function Picture({ drawing, own, focus, picked, way, onPick, onToggle }: {
  drawing: Drawing;
  own: string;
  focus: string;
  picked: string;
  // way is the devices and cables of a cable's way through patch panels, lit while nothing is
  // pointed at.
  way?: { devices: Set<number>; cables: Set<number> };
  onPick: (key: string) => void;
  onToggle: (key: string) => void;
}) {
  const { t } = useT();
  const [over, setOver] = useState("");
  const lit = over || (way ? "way" : picked);
  const { lines, reached } = useMemo(() => {
    if (!lit) return { lines: [], reached: new Set<string>() };
    if (lit === "way" && way) {
      // The boxes of the devices on the way: a device's own, or the closed rack it is in.
      const lines = drawing.lines.filter((l) => l.cables.some((c) => way.cables.has(c.id)));
      const reached = new Set(drawing.boxes.filter((b) => (b.device ? way.devices.has(b.device.id) : !!b.rack && !b.rack.open && b.rack.devices.some((d) => way.devices.has(d.id)))).map((b) => b.key));
      for (const r of drawing.racks) if (r.open && r.devices.some((d) => way.devices.has(d.id))) reached.add(r.key);
      return { lines, reached };
    }
    // The boxes whose lines are lit: the one itself, or every device under an open rack's heading.
    const rack = drawing.racks.find((r) => r.key === lit && r.open);
    const of = new Set(rack ? [lit, ...rack.devices.map((d) => `device ${d.id}`)] : [lit]);
    const lines = drawing.lines.filter((l) => l.key === lit || of.has(l.a) || of.has(l.b));
    const reached = new Set([...of, ...lines.flatMap((l) => [l.a, l.b])]);
    // The heading of an open rack with the devices under it.
    for (const r of drawing.racks) if (r.open && r.devices.some((d) => reached.has(`device ${d.id}`))) reached.add(r.key);
    return { lines, reached };
  }, [drawing, lit, way]);
  const names = useMemo(() => new Map(drawing.boxes.map((b) => [b.key, b.device?.name ?? (b.rack?.name || t("cables.map.no_rack"))])), [drawing, t]);
  // The boxes and lines keep the functions they were first given.
  const call = useRef({ onPick, onToggle });
  call.current = { onPick, onToggle };
  const pick = useCallback((key: string) => call.current.onPick(key), []);
  const toggle = useCallback((key: string) => call.current.onToggle(key), []);
  return (
    <div className="cable-map relative" data-lit={lit ? true : undefined} style={{ height: drawing.height }} onMouseLeave={() => setOver("")}>
      <svg className="absolute inset-0" width={drawing.width} height={drawing.height} aria-hidden="true">
        <Lines lines={drawing.lines} names={names} onOver={setOver} onPick={pick} />
        <g className="pointer-events-none">
          {lines.map((l) => (
            <path key={l.key} d={l.path} fill="none" className="cable-line" data-on data-differs={l.differs || undefined} style={{ "--wire": wireOf(l.kind) } as CSSProperties} strokeWidth={l.width + 0.5} strokeDasharray={l.planned ? "6 5" : undefined} />
          ))}
        </g>
      </svg>
      {drawing.boxes.map((b) => (
        <Box key={b.key} box={b} own={own} on={reached.has(b.key)} marked={b.key === picked || b.key === focus} pressed={b.key === picked} onOver={setOver} onPick={pick} onToggle={toggle} />
      ))}
    </div>
  );
}

// Lines are the lines at rest, each with a wide unseen one over it to point at.
const Lines = memo(function Lines({ lines, names, onOver, onPick }: { lines: Drawing["lines"]; names: Map<string, string>; onOver: (key: string) => void; onPick: (key: string) => void }) {
  const { t } = useT();
  return (
    <g className="cable-rest">
      {lines.map((l) => (
        <g key={l.key} className="cursor-pointer" onMouseEnter={() => onOver(l.key)} onMouseLeave={() => onOver("")} onClick={() => onPick(l.key)}>
          <title>{t("cables.map.between", { a: names.get(l.a) ?? "", b: names.get(l.b) ?? "", n: l.cables.length })}</title>
          <path d={l.path} fill="none" stroke="transparent" strokeWidth={Math.max(12, l.width + 8)} />
          <path d={l.path} fill="none" className="cable-line" data-differs={l.differs || undefined} style={{ "--wire": wireOf(l.kind) } as CSSProperties} strokeWidth={l.width} strokeDasharray={l.planned ? "6 5" : undefined} />
        </g>
      ))}
      {/* Over all the lines, so that none runs through a mark. */}
      {lines.map((l) => l.differs && <Differs key={`d${l.key}`} x={l.mid[0]} y={l.mid[1]} />)}
    </g>
  );
});

// Box is a device, or a rack: closed with how many devices it holds, open as the heading of them.
// One that is not reached by what is lit fades by the stylesheet, without being drawn again.
const Box = memo(function Box({ box: b, own, on, marked, pressed, onOver, onPick, onToggle }: {
  box: MapBox;
  own: string;
  on: boolean;
  marked: boolean;
  pressed: boolean;
  onOver: (key: string) => void;
  onPick: (key: string) => void;
  onToggle: (key: string) => void;
}) {
  const { t } = useT();
  const says = [t("cables.map.cables", { n: b.cables }), b.inside > 0 && t("cables.map.inside", { n: b.inside }), b.loose > 0 && t("cables.map.loose", { n: b.loose })].filter(Boolean).join(", ");
  const inRack = !!b.device && b.h < 30;
  return (
    <div
      className={`cable-box absolute flex items-center border ${inRack ? "rounded-none border-t-0" : "rounded-[2px]"}`}
      data-box={b.key}
      data-on={on || undefined}
      data-marked={marked || undefined}
      style={{ left: b.x, top: b.y, width: b.w, height: b.h }}
      onMouseEnter={() => onOver(b.key)}
      onMouseLeave={() => onOver("")}
    >
      <button className="flex h-full min-w-0 flex-1 items-center gap-2 px-2 text-left sm:px-2.5" onClick={() => onPick(b.key)} aria-pressed={pressed} title={b.rack?.open ? undefined : says}>
        {b.device ? (
          <>
            {/* A phone has room for a switch's name or its light. */}
            <span className={`cable-light flex flex-none ${inRack ? "" : "max-sm:hidden"}`}>
              <StatusDot status={b.device.status} />
            </span>
            <span className={`min-w-0 flex-1 truncate ${inRack ? "" : "font-medium"}`}>{b.device.name}</span>
            {!inRack && <span className={`mono max-sm:hidden ${marked ? "text-ink-2" : "text-ink-3"}`}>{b.cables + b.loose}</span>}
          </>
        ) : (
          <>
            {/* The slats of all the racks start in one line, whatever the names before them are. */}
            <span className={`mono truncate font-medium ${b.rack && !b.rack.open && b.w >= 220 && b.rack.room === own ? "min-w-14" : ""}`}>{b.rack?.name || t("cables.map.no_rack")}</span>
            {b.rack?.name && b.rack.room !== own && <span className="truncate text-ink-2 max-sm:hidden">{b.rack.room}</span>}
            {/* The devices of a closed rack, one slat each, so that a failed one is seen from outside. */}
            {b.rack && !b.rack.open && b.w >= 220 && (
              <span data-drawing aria-hidden="true" className="flex h-3 gap-[2px]">
                {b.rack.devices.slice(0, Math.floor((b.w - 150) / 5)).map((d) => (
                  <span key={d.id} className="w-[3px]" style={d.status === "planned" ? { boxShadow: "inset 0 0 0 1px var(--ink-3)" } : { background: d.status === "failed" ? "var(--bad-dot)" : d.status === "active" ? "var(--fine)" : "var(--off-dot)" }} />
                ))}
              </span>
            )}
            {/* A narrow box has room for the slats or for what the number is of, and a phone's for
                the name or that. */}
            <span className={`ml-auto flex-none ${marked ? "text-ink-2" : "text-ink-3"}`}>{b.w >= 270 ? t("cables.map.devices", { n: b.rack?.devices.length ?? 0 }) : (b.rack?.devices.length ?? 0)}</span>
          </>
        )}
      </button>
      {b.rack && (
        <button
          className="grid h-full w-7 flex-none place-items-center text-ink-3 hover:text-ink"
          onClick={() => onToggle(b.key)}
          aria-expanded={b.rack.open}
          aria-label={t(b.rack.open ? "cables.map.close" : "cables.map.open", { name: b.rack.name || t("cables.map.no_rack") })}
        >
          {b.rack.open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </button>
      )}
    </div>
  );
});

// Cabling lists the cables of what is picked across the foot of the window, where the other lists
// have the bar of what is selected.
function Cabling({ drawing, cables, devices, picked, may, me, alone, followed, onFollow, onOnly, onClose }: {
  drawing: Drawing;
  cables: S["MapCable"][];
  devices: S["MapDevice"][];
  picked: string;
  may: (c: S["MapCable"]) => boolean;
  me: S["Me"];
  alone: number;
  followed: number;
  onFollow: (id: number) => void;
  onOnly: (id: number) => void;
  onClose: () => void;
}) {
  const { t } = useT();
  const [editing, setEditing] = useState(0);
  // The form wants the whole record.
  const whole = useQuery({ queryKey: ["cables", "one", editing], queryFn: () => call(api.GET("/cables/{id}", { params: { path: { id: editing } } })), enabled: editing > 0 });
  const list = touching(drawing, cables, picked);
  // What was pressed is not left under the list that comes up for it.
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const at = document.querySelector(`[data-box="${picked}"]`)?.getBoundingClientRect();
    const top = bar.current?.getBoundingClientRect().top;
    if (at && top !== undefined && at.bottom + 12 > top) window.scrollBy({ top: at.bottom + 12 - top });
  }, [picked]);
  const names = useMemo(() => new Map(devices.map((d) => [d.id, d.name])), [devices]);
  const box = drawing.boxes.find((b) => b.key === picked);
  const line = drawing.lines.find((l) => l.key === picked);
  const title = (key: string) => {
    const b = drawing.boxes.find((x) => x.key === key);
    return b?.device?.name ?? (b?.rack?.name || t("cables.map.no_rack"));
  };
  // The picked device's own end first, whichever end it was written as.
  const left = new Set(box?.device ? [box.device.id] : (box?.rack ?? drawing.boxes.find((b) => b.key === line?.a)?.rack)?.devices.map((d) => d.id) ?? [drawing.boxes.find((b) => b.key === line?.a)?.device?.id]);
  const end = (e: S["MapEnd"] | undefined, elsewhere?: boolean): ReactNode =>
    e ? (
      <span className="flex items-center gap-x-2 max-sm:flex-wrap max-sm:py-1.5">
        <Link to={`/devices/${e.device_id}`} className="font-medium hover:underline max-sm:w-full" onClick={(x) => x.stopPropagation()}>
          {names.get(e.device_id)}
        </Link>
        <span className="mono text-ink-2">{e.port}</span>
      </span>
    ) : (
      <span className="text-ink-3">{t(elsewhere ? "teams.elsewhere.device" : "cables.open_end")}</span>
    );
  return (
    <div ref={bar} role="region" aria-label={t("cables.title")} className="glass-strong fixed inset-x-0 bottom-[var(--dock)] z-30 border-x-0 border-b-0 [animation:fade-in_150ms_ease-out]">
      <div className="mx-auto max-w-[1680px] px-4 lg:px-6">
        <div className="flex h-14 items-center gap-2">
          <span className="min-w-0 truncate font-medium">{line ? `${title(line.a)} - ${title(line.b)}` : title(picked)}</span>
          <span className="mr-2 flex-none text-ink-2">{t("cables.map.cables", { n: list.length })}</span>
          {box?.device && (
            <>
              <Link to={`/devices/${box.device.id}/network`} className="btn max-sm:hidden">
                {t("cables.map.open_device")}
              </Link>
              {box.device.id !== alone && (
                <button className="btn" onClick={() => onOnly(box.device!.id)}>
                  {t("cables.map.only")}
                </button>
              )}
            </>
          )}
          <button className="btn btn-quiet btn-icon ml-auto" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
            <X size={16} />
          </button>
        </div>
        <div className="-mx-4 max-h-[216px] overflow-auto border-t border-line lg:-mx-6">
          <table className="table">
            <tbody>
              {list.map((c) => {
                const flip = !!c.b && !left.has(c.a.device_id) && left.has(c.b.device_id);
                return (
                  <tr key={c.id} className={`${may(c) ? "cursor-default" : ""} ${c.id === followed ? "row-marked" : ""}`} onClick={may(c) ? () => setEditing(c.id) : undefined} tabIndex={may(c) ? 0 : undefined} onKeyDown={may(c) ? (e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(c.id) : undefined}>
                    <td className="!pl-4 lg:!pl-6">{end(flip ? c.b : c.a)}</td>
                    <td>{end(flip ? c.a : c.b, c.elsewhere)}</td>
                    <td className="hidden text-ink-2 md:table-cell"><WireKind kind={c.kind} /></td>
                    <td className="max-sm:py-2 max-sm:whitespace-normal">{c.differs ? <span className="text-warn">{t("cables.lldp_sees", { what: c.differs })}</span> : <CableStatus status={c.status} />}</td>
                    <td className="w-[1%] !py-0 !pr-3 text-right lg:!pr-5">
                      {/* The row's Enter is its own alone (onKeyDown): this button's opened the cable's form under its way. */}
                      <FollowButton onClick={() => onFollow(c.id)} of={`${names.get((flip ? c.b : c.a)!.device_id) ?? ""} ${(flip ? c.b : c.a)!.port}`} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
      {editing > 0 && whole.data && mayCable(me, whole.data) && <CableForm cable={whole.data} onClose={() => setEditing(0)} />}
    </div>
  );
}
