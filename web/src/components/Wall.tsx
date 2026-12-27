// The wall: every rack beside the others, as one would see them walking past, each device a slat
// as high as the units it takes. What is wrong, how hard each machine works, what it draws and how
// warm its air is are four ways to look at the same wall, so that a place seen in one is found in
// the next. Slats not lit are units that are free.
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { formatNumber, useT } from "../i18n";
import { numberText, withUnit } from "../lib/facts";
import { useHeat } from "../lib/heat";
import { heatOf, shadeOf, type Warmth } from "../lib/hues";
import { LARGEST, LETTER, linesOf, mostOf, paintOf, roomsOf, ROOM_GAP, sizeOf, slotOf, WIDEST, type Measure, type WallDevice, type WallRoom } from "../lib/wall";
import { useWidth } from "./Chart";
import { HealthDot } from "./Health";
import { Sky } from "./Sky";
import { ScaleKey } from "./Strip";

// useWall is the mounted devices of a room, or of all.
export function useWall(room?: number, on = true) {
  return useQuery({ ...ask.wall(room), enabled: on });
}

type Over = { d: WallDevice; rack: S["Rack"]; room: string; x: number; y: number };

// high is how high it is to be, for its units to be as high as go into that; loose is one that is drawn larger than it is laid
// out.
export function Wall({ rooms, racks, devices, by, high, loose }: { rooms: S["Room"][]; racks: S["Rack"][]; devices: WallDevice[]; by: Measure; high?: number; loose?: boolean }) {
  const { t, locale } = useT();
  const go = useNavigate();
  const [box, width] = useWidth<HTMLDivElement>();
  const [over, setOver] = useState<Over | null>(null);
  const limits = useHeat();
  const warmth: Warmth = { low: 15, warm: limits.warm, hot: limits.hot };
  const halls = useMemo(() => roomsOf(rooms, racks), [rooms, racks]);
  const byRack = useMemo(() => {
    const m = new Map<number, WallDevice[]>();
    for (const d of devices) m.set(d.rack_id, [...(m.get(d.rack_id) ?? []), d]);
    return m;
  }, [devices]);
  const most = useMemo(() => mostOf(devices), [devices]);
  const size = sizeOf(width, halls, high, loose);
  const find = new Map(devices.map((d) => [d.id, d]));

  // What is critical and nobody has said they know of. One that people marked failed is known.
  const urgent = devices.filter((d) => d.health === "critical" && d.status !== "failed").map((d) => d.id);

  const point = (e: React.PointerEvent) => {
    const el = (e.target as Element).closest<SVGElement>("[data-id]");
    const d = el && find.get(Number(el.dataset.id));
    if (!d) return setOver(null);
    const hall = halls.find((h) => h.racks.some((r) => r.id === d.rack_id));
    const rack = hall?.racks.find((r) => r.id === d.rack_id);
    if (!hall || !rack) return;
    const a = el.getBoundingClientRect();
    const b = e.currentTarget.getBoundingClientRect();
    setOver({ d, rack, room: hall.room.name, x: a.left - b.left + a.width / 2, y: a.top - b.top });
  };
  // Where the first rack of each room comes in the wave the racks rise in.
  let nth = 0;
  return (
    <div ref={box} className="relative" onPointerMove={point} onPointerLeave={() => setOver(null)} onClick={() => over && go(`/devices/${over.d.id}`)}>
      {/* The rooms share out what rounding the racks left over, so that the last ends with the pane. In several lines they
          stand as they come: a room would float in the middle of a line, over one that begins at the edge. In one line they
          stay in it while the window gets narrower, until they are drawn for it: the last room went under the others for
          a frame, and the page under it down and up again. */}
      <div className={`flex gap-y-6 ${size.one ? "[&>*]:flex-none" : "flex-wrap"} ${size.one && size.w < (width > 1800 ? LARGEST : WIDEST) ? "justify-between" : ""}`} style={{ columnGap: ROOM_GAP }}>
        {width > 0 &&
          halls.map((h) => {
            const from = nth;
            nth += h.racks.length;
            return <HallOf key={h.room.id} hall={h} byRack={byRack} size={size} from={from} paint={(d) => paintOf(d, by, most, warmth)} over={over?.d.id} />;
          })}
      </div>
      <Sky urgent={urgent} />
      {over && (
        // Over the slat, or under it near the top; its middle on the slat's, inside the wall.
        <div
          className="panel absolute z-20 w-[220px] px-3 py-2.5 text-xs"
          style={{ left: Math.max(0, Math.min(width - 220, over.x - 110)), ...(over.y > 150 ? { bottom: `calc(100% - ${over.y - 8}px)` } : { top: over.y + over.d.h * size.u + 10 }), pointerEvents: "none" }}
        >
          <div className="mb-1.5 flex items-center gap-2 text-[13px]">
            <HealthDot state={over.d.health} />
            <span className="truncate font-semibold">{over.d.name}</span>
          </div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 [&>dd]:text-right [&>dd]:tabular-nums [&>dt]:text-ink-3">
            <dt>{over.room}</dt>
            <dd className="mono">
              {over.rack.name} U{over.d.u}
              {over.d.h > 1 && `-${over.d.u + over.d.h - 1}`}
            </dd>
            {over.d.busy != null && (
              <>
                <dt>{t("wall.busy")}</dt>
                <dd>{Math.round(over.d.busy)}%</dd>
              </>
            )}
            {over.d.watts != null && (
              <>
                <dt>{t("wall.power")}</dt>
                <dd>{withUnit(locale, Math.round(over.d.watts), "watts")}</dd>
              </>
            )}
            {over.d.inlet_c != null && (
              <>
                <dt>{t("wall.inlet")}</dt>
                <dd>{withUnit(locale, over.d.inlet_c, "celsius")}</dd>
              </>
            )}
          </dl>
        </div>
      )}
    </div>
  );
}

// HallOf is the racks of one room, its name over the first of them.
function HallOf({ hall, byRack, size, from, paint, over }: { hall: WallRoom; byRack: Map<number, WallDevice[]>; size: ReturnType<typeof sizeOf>; from: number; paint: (d: WallDevice) => ReturnType<typeof paintOf>; over?: number }) {
  const { t } = useT();
  return (
    <section className="min-w-0">
      <Link to={`/plan/${hall.room.id}`} className="mb-2.5 flex w-fit max-w-full items-baseline gap-2 whitespace-nowrap hover:underline hover:decoration-line-2 hover:underline-offset-4">
        <span className="truncate font-semibold">{hall.room.name}</span>
        <span className="text-xs text-ink-3">{t("overview.room_racks", { n: hall.racks.length })}</span>
      </Link>
      <div className="flex flex-col gap-4">
        {linesOf(hall.racks, size.row).map((line) => (
          <div key={line[0]!.id} className="flex items-end" style={{ columnGap: size.gap }}>
            {line.map((r) => (
              <Column key={r.id} rack={r} devices={byRack.get(r.id) ?? []} size={size} nth={from + hall.racks.indexOf(r)} paint={paint} over={over} />
            ))}
          </div>
        ))}
      </div>
    </section>
  );
}

// Column is one rack: its free units as faint rules, its devices lit, its name a link under it.
function Column({ rack, devices, size, nth, paint, over }: { rack: S["Rack"]; devices: WallDevice[]; size: { w: number; u: number; gap: number }; nth: number; paint: (d: WallDevice) => ReturnType<typeof paintOf>; over?: number }) {
  const { t } = useT();
  const { w, u } = size;
  const h = rack.height_u * u;
  const slat = u > 3 ? u - 1.5 : u - 1;
  const id = `wall-${rack.id}`;
  return (
    <div className="flex flex-col gap-1.5" style={{ width: w }}>
      <svg data-drawing role="img" aria-label={`${rack.name}: ${t("rack.units", { used: rack.used_u, total: rack.height_u })}`} width={w} height={h} data-late={Math.min(nth, 40) * 22} className="in-stand block overflow-visible">
        <defs>
          <pattern id={`${id}-u`} width={w} height={u} patternUnits="userSpaceOnUse">
            <rect width={w} height={slat} style={{ fill: "var(--unlit)" }} />
          </pattern>
          {/* What a device is shows in how its slat is cut: the ports of a switch, the disks of a
              storage machine. */}
          <pattern id={`${id}-switch`} width={4} height={h} patternUnits="userSpaceOnUse">
            <rect x={2.5} width={1.5} height={h} style={{ fill: "var(--wall)" }} />
          </pattern>
          <pattern id={`${id}-storage`} width={8} height={u} patternUnits="userSpaceOnUse">
            <rect x={6.5} width={1.5} height={u} style={{ fill: "var(--wall)" }} />
            <rect y={slat} width={8} height={u - slat} style={{ fill: "var(--wall)" }} />
          </pattern>
        </defs>
        <rect width={w} height={h} fill={`url(#${id}-u)`} />
        {/* What devices of other teams take is not free, and is no device to point at. */}
        {(rack.taken ?? []).map((x, i) => (
          <rect key={`others-${i}`} {...box4(slotOf({ u: x.position_u, h: x.height_u, bays: x.bays, bay: x.bay }, rack.height_u, w, u))} style={{ fill: "var(--line-2)" }}>
            <title>{t("teams.other")}</title>
          </rect>
        ))}
        {devices.map((d) => {
          const s = slotOf(d, rack.height_u, w, u);
          const p = paint(d);
          const cut = d.kind === "switch" || d.kind === "storage" ? d.kind : null;
          return (
            <g key={d.id} data-id={d.id} className="cursor-pointer">
              {/* On the wall's own ground, so that the rules of the units do not show through one
                  that is only an outline. */}
              <rect {...box4(s)} style={{ fill: "var(--wall)" }} />
              {p.hollow ? (
                <rect x={s.x + 0.5} y={s.y + 0.5} width={s.w - 1} height={Math.max(0.5, s.h - 1)} style={{ fill: "var(--unlit)", stroke: p.css }} strokeOpacity={0.75} />
              ) : (
                <>
                  <rect {...box4(s)} className="wall-slat" style={{ fill: p.css, transitionDelay: `${Math.min(nth, 40) * 12}ms` }} />
                  {cut && <rect {...box4(s)} fill={`url(#${id}-${cut})`} />}
                </>
              )}
              {over === d.id && <rect x={s.x - 1.5} y={s.y - 1.5} width={s.w + 3} height={s.h + 3} fill="none" style={{ stroke: "var(--ink)" }} strokeWidth={1.5} />}
            </g>
          );
        })}
      </svg>
      {/* The foot it stands on, and its name. */}
      <Link to={`/racks/${rack.id}`} title={rack.name} className="mono border-t-2 border-[var(--line-2)] pt-1 text-center text-[11px] leading-3 whitespace-nowrap text-ink-2 transition-colors duration-150 hover:border-[var(--ink)] hover:text-ink" onClick={(e) => e.stopPropagation()}>
        <span className="block truncate">{w >= rack.name.length * LETTER ? rack.name : rack.name.slice(-Math.max(2, Math.floor(w / LETTER)))}</span>
      </Link>
    </div>
  );
}

const box4 = (s: { x: number; y: number; w: number; h: number }) => ({ x: s.x, y: s.y, width: s.w, height: s.h });

const stateOf = (d: WallDevice) => (d.health === "critical" || d.health === "warning" || d.health === "ok" ? d.health : "unknown");

// WallKey says what the colours of the wall are: the four states with how many slats are in each
// and the way to their list, or the scale of a measure. room is the only one drawn, if it is.
export function WallKey({ by, devices, room, others }: { by: Measure; devices: WallDevice[]; room?: number; others?: boolean }) {
  const { t, locale } = useT();
  const limits = useHeat();
  const most = mostOf(devices);
  if (by === "health")
    return (
      <ul className="flex flex-wrap items-center gap-x-5 gap-y-1.5">
        {(["critical", "warning", "ok", "unknown"] as const).map((h) => (
          <li key={h}>
            <Link to={`/devices?health=${h}&mounted=1${room ? `&room=${room}` : ""}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
              {h === "ok" ? <span className="h-2.5 w-2.5 flex-none bg-[var(--fine)]" aria-hidden="true" /> : <HealthDot state={h} />}
              {t(`health.${h}`)}
              <span className="font-medium text-ink tabular-nums">{formatNumber(locale, devices.filter((d) => stateOf(d) === h).length)}</span>
            </Link>
          </li>
        ))}
        {others && (
          <li className="flex items-center gap-2 text-ink-2">
            <span className="h-2.5 w-2.5 flex-none bg-[var(--line-2)]" aria-hidden="true" />
            {t("teams.other")}
          </li>
        )}
      </ul>
    );
  if (by === "busy") return <ScaleKey shade={(v) => shadeOf("load", v / 100)} from={0} to={100} text={(v) => `${v}%`} />;
  if (by === "power") return <ScaleKey shade={(v) => shadeOf("watt", v / Math.max(1, most))} from={0} to={most} text={(v) => t("wall.each", { w: numberText(locale, v, 0) })} />;
  return <ScaleKey shade={(v) => heatOf(v, { low: 15, warm: limits.warm, hot: limits.hot })} from={15} to={limits.hot + 5} text={(v) => withUnit(locale, v, "celsius")} limits={[limits.warm, limits.hot]} />;
}
