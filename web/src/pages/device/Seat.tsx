// Where a device stands: its rack in small with the device lit in it, and its front as it looks from
// the aisle between what is over and under it.
import { useQuery } from "@tanstack/react-query";
import { useLayoutEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { useWidth } from "../../components/Chart";
import { Front } from "../../components/Front";
import { HealthDot } from "../../components/Health";
import { Lamps } from "../../components/Lamps";
import { useT } from "../../i18n";
import { fitRack, othersIn, plateOf } from "../../lib/rackfit";
import { inOrder } from "../../lib/text";
import { useDevice } from "./parts";

// useMates is what else is in the device's rack; the head asks the same for the ways up and down.
export const useMates = (d: S["Device"]) =>
  useQuery({
    queryKey: ["devices", { rack: d.rack_id, beside: true }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: d.rack_id!, limit: 200 } } })),
    enabled: d.rack_id != null,
  });

// nextTo is the device over and under this one, from the top of the rack down; two in one unit
// go by their names.
export function nextTo(d: S["Device"], mates: S["Device"][] | undefined): { above?: S["Device"]; below?: S["Device"] } {
  const list = (mates ?? []).filter((x) => x.position_u != null).sort((a, b) => b.position_u! - a.position_u! || inOrder(a.name, b.name));
  const i = list.findIndex((x) => x.id === d.id);
  return i < 0 ? {} : { above: list[i - 1], below: list[i + 1] };
}

export function Seat({ grows }: { grows?: boolean }) {
  const { t } = useT();
  const { device: d } = useDevice();
  const mates = useMates(d);
  const rack = useQuery({ queryKey: ["rack", d.rack_id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id: d.rack_id! } } })), enabled: d.rack_id != null }).data;
  if (d.rack_id == null) return null;
  const { above, below } = nextTo(d, mates.data?.items);
  const height = rack?.height_u ?? 42;
  const beside = (to: S["Device"] | undefined, label: string) => (
    <p className="flex h-5 min-w-0 items-center gap-2.5">
      <span className="w-11 flex-none text-ink-3">{label}</span>
      {to ? (
        <Link to={`/devices/${to.id}`} className="flex min-w-0 flex-1 items-center gap-2 hover:underline">
          <HealthDot state={to.health} />
          <span className="truncate">{to.name}</span>
          <span className="mono ml-auto flex-none text-xs text-ink-3">
            U{to.position_u}
            {to.bays > 1 && ` ${to.bay}/${to.bays}`}
          </span>
        </Link>
      ) : (
        <span className="text-ink-3">-</span>
      )}
    </p>
  );
  return (
    // Where the column beside it is the longer one the rack is drawn larger, up to its true shape: that
    // pane is the last to end in nothing.
    <section className={`panel flex max-h-[301px] flex-col ${grows ? "lg:grow-[999]" : ""}`}>
      <div className="pane-head">
        <h2 className="flex-1">{t("detail.seat")}</h2>
        <Link to={`/racks/${d.rack_id}`} className="mono text-ink-2 hover:text-ink hover:underline">
          {d.rack_name}
        </Link>
      </div>
      <div className="flex grow items-stretch gap-5 border-t border-line px-4 pt-4 pb-5 sm:px-5">
        <Small height={height} devices={mates.data?.items ?? []} taken={rack?.taken} d={d} />
        {/* From the top of the rack's drawing to its foot. */}
        <div className={`flex min-w-0 flex-1 flex-col gap-3 ${d.position_u == null ? "" : "justify-between"}`}>
          {d.position_u != null && beside(above, t("detail.seat.above"))}
          <Face d={d} />
          {d.position_u != null ? beside(below, t("detail.seat.below")) : <p className="text-ink-2">{t("rack.unitless")}</p>}
        </div>
      </div>
    </section>
  );
}

// Face is the device's front, its height true to its width, up to what the pane has room for.
function Face({ d }: { d: S["Device"] }) {
  const [box, width] = useWidth<HTMLDivElement>();
  const u = Math.max(1, d.height_u);
  // A unit is 44.45 mm of a front 483 mm wide; a node of a chassis is its part of that width.
  const full = width * Math.max(1, d.bays);
  const h = Math.round(Math.min(104, Math.max(26, (full * u * 44.45) / 483)));
  return (
    <div ref={box} className="cabinet relative w-full">
      {width > 0 && (
        <div className="face flex items-center justify-center rounded-[1px] border border-line-2 px-[10px]" style={{ height: h, boxShadow: "inset 5px 0 0 var(--rail), inset -5px 0 0 var(--rail)" }}>
          <Front id={d.id} kind={d.kind} u={u} w={width - 22} h={h - 2} gpu={d.observed.gpu_busy != null} outlets={d.pdu_outlets} bays={d.bays} still={d.status !== "active" || d.observed.power_state === "off"} />
        </div>
      )}
      <Lamps devices={[d]} rack={d.rack_id ?? null} />
    </div>
  );
}

// Small is the rack: a line a unit, what stands in it in grey, and the device in ice. One in no
// unit, as a PDU down the side of the frame, is a bar beside the whole of it. It is as high as its
// pane has room for, and never less than three pixels a unit.
function Small({ height, devices, taken, d }: { height: number; devices: S["Device"][]; taken?: S["Rack"]["taken"]; d: S["Device"] }) {
  const W = 60;
  const least = height * (height > 24 ? 3 : 6);
  const box = useRef<HTMLDivElement>(null);
  const [room, setRoom] = useState(least);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const read = () => setRoom(el.clientHeight || least);
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
  }, [least]);
  const side = d.position_u == null ? 8 : 0;
  const fit = fitRack(height, [...devices, ...othersIn(taken)]);
  const plates = [...fit[d.face === "rear" ? "rear" : "front"]];
  const own = d.position_u != null && d.height_u > 0 ? plateOf(d, d.face, height) : null;
  // Every edge on a whole pixel, whatever a unit comes to: the lines between the units are then all
  // as sharp.
  const y = (u: number) => Math.round(((height - u) * room) / height);
  const at = (p: { x: number; w: number; top: number; bottom: number }) => ({ x: p.x * W, y: y(p.top), width: Math.max(1, p.w * W - (p.w < 1 ? 1 : 0)), height: y(p.bottom - 1) - y(p.top) - 1 });
  return (
    <div ref={box} className="relative flex-none" style={{ width: W + side, minHeight: least }}>
      <svg data-drawing aria-hidden="true" width={W + side} height={room} className="absolute inset-0">
        <path d={Array.from({ length: height }, (_, i) => `M0 ${y(i + 1)}h${W}v${y(i) - y(i + 1) - 1}h${-W}Z`).join("")} style={{ fill: "var(--unlit)" }} />
        {plates.filter((p) => p.id !== d.id).map((p) => (
          <rect key={p.id} {...at(p)} style={{ fill: "var(--off-dot)" }} opacity={p.mounted ? 0.75 : 0.4} />
        ))}
        {own && <rect {...at(own)} style={{ fill: "var(--load)" }} />}
        {side > 0 && <rect x={W + 4} y={0} width={4} height={room - 1} style={{ fill: "var(--load)" }} />}
      </svg>
    </div>
  );
}
