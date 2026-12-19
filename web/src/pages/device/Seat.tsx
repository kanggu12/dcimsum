// Where a device stands: its rack in small with the device lit in it, its front as it looks from
// the aisle, and what is over and under it.
import { useQuery } from "@tanstack/react-query";
import { useId } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { useWidth } from "../../components/Chart";
import { Front } from "../../components/Front";
import { HealthDot } from "../../components/Health";
import { useT } from "../../i18n";
import { fitRack, plateOf } from "../../lib/rackfit";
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

export function Seat() {
  const { t } = useT();
  const { device: d } = useDevice();
  const mates = useMates(d);
  const rack = useQuery({ queryKey: ["rack", d.rack_id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id: d.rack_id! } } })), enabled: d.rack_id != null }).data;
  if (d.rack_id == null) return null;
  const { above, below } = nextTo(d, mates.data?.items);
  const height = rack?.height_u ?? 42;
  const at = d.position_u;
  const beside = (to: S["Device"] | undefined, label: string) => (
    <li className="flex h-7 min-w-0 items-center gap-2.5">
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
    </li>
  );
  return (
    <section className="panel">
      <div className="flex items-baseline gap-3 px-4 pt-3 pb-2 sm:px-5">
        <h2 className="flex-1">{t("detail.seat")}</h2>
        <Link to={`/racks/${d.rack_id}`} className="mono text-ink-2 hover:text-ink hover:underline">
          {d.rack_name}
        </Link>
      </div>
      <div className="flex items-stretch gap-5 border-t border-line px-4 py-4 sm:px-5">
        <Small height={height} devices={mates.data?.items ?? []} d={d} />
        <div className="flex min-w-0 flex-1 flex-col">
          <Face d={d} />
          <ul className="mt-auto -mb-2 pt-3">
            {at == null ? (
              <li className="text-ink-2">{t("rack.unitless")}</li>
            ) : (
              <>
                {beside(above, t("detail.seat.above"))}
                {beside(below, t("detail.seat.below"))}
              </>
            )}
          </ul>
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
    <div ref={box} className="cabinet w-full">
      {width > 0 && (
        <div className="face flex items-center justify-center rounded-[1px] border border-line-2 px-[10px]" style={{ height: h, boxShadow: "inset 5px 0 0 var(--rail), inset -5px 0 0 var(--rail)" }}>
          <Front kind={d.kind} u={u} w={width - 22} h={h - 2} gpu={d.observed.gpu_busy != null} outlets={d.pdu_outlets} bays={d.bays} still={d.status !== "active" || d.observed.power_state === "off"} />
        </div>
      )}
    </div>
  );
}

// Small is the rack: a line a unit, what stands in it in grey, and the device in ice. One in no
// unit, as a PDU down the side of the frame, is a bar beside the whole of it.
function Small({ height, devices, d }: { height: number; devices: S["Device"][]; d: S["Device"] }) {
  const W = 60;
  const uh = height > 24 ? 3 : 6;
  const side = d.position_u == null ? 8 : 0;
  const id = useId().replaceAll(":", "");
  const fit = fitRack(height, devices);
  const plates = [...fit[d.face === "rear" ? "rear" : "front"]];
  const own = d.position_u != null && d.height_u > 0 ? plateOf(d, d.face, height) : null;
  const at = (p: { x: number; w: number; top: number; bottom: number }) => ({ x: p.x * W, y: (height - p.top) * uh, width: Math.max(1, p.w * W - (p.w < 1 ? 1 : 0)), height: (p.top - p.bottom + 1) * uh - 1 });
  return (
    <svg data-drawing aria-hidden="true" width={W + side} height={height * uh} className="flex-none">
      <pattern id={id} width={W} height={uh} patternUnits="userSpaceOnUse">
        <rect width={W} height={uh - 1} style={{ fill: "var(--unlit)" }} />
      </pattern>
      <rect width={W} height={height * uh} fill={`url(#${id})`} />
      {plates.filter((p) => p.id !== d.id).map((p) => (
        <rect key={p.id} {...at(p)} style={{ fill: "var(--off-dot)" }} opacity={p.mounted ? 0.75 : 0.4} />
      ))}
      {own && <rect {...at(own)} style={{ fill: "var(--load)" }} />}
      {side > 0 && <rect x={W + 4} y={0} width={4} height={height * uh - 1} style={{ fill: "var(--load)" }} />}
    </svg>
  );
}
