// A rack that takes the devices: drawn small with their units in the accent, and beside it what is left of
// its limits after them. The racks stand on one line, so that their heights are compared.
import { useQuery } from "@tanstack/react-query";
import { useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { useManyRooms, useRoomNames } from "../../api/queries";
import { Elevation } from "../../components/Elevation";
import { useKept } from "../../components/kept";
import { useT } from "../../i18n";
import { numberText } from "../../lib/facts";
import { fitRack, othersIn, type Face, type Mount } from "../../lib/rackfit";
import { plannedKept, spanOf, type Found, type Wish } from "../../lib/reserve";
import { tightText } from "../../lib/space";
import { useRackDevices } from "../rack/Place";
import { Levels } from "./Levels";

const none: S["Device"][] = [];

// The height of a unit in the drawing, in pixels, and how high the drawing of the tallest rack may be: a rack of
// 47 units and one of 42 have units of one height beside each other.
const TALL = 252;
export const unitOf = (racks: readonly Pick<Found, "height_u">[]): number => Math.max(4, Math.min(12, Math.floor(TALL / Math.max(20, ...racks.map((r) => r.height_u)))));

export function FoundRack({ found: r, wish, uh, tall, first, spread, children }: { found: Found; wish: Wish; uh: number; tall: number; first: boolean; spread: boolean; children?: ReactNode }) {
  const { t, locale } = useT();
  const rooms = useManyRooms();
  const names = useRoomNames();
  const read = useRackDevices(r.rack_id);
  const there = read.data?.items;
  const reserved = useKept(r.rack_id).all;
  // Units that a work order will fill are taken as well: left out, a gap under the ones found had no reason.
  const kept = useMemo(() => [...reserved, ...plannedKept(r.planned)], [reserved, r.planned]);
  const devices = there ?? none;
  const taken = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) }).data?.items.find((x) => x.id === r.rack_id)?.taken;
  const fit = useMemo(() => fitRack(r.height_u, [...devices, ...othersIn(taken)]), [r.height_u, devices, taken]);
  const byId = useMemo(() => new Map(devices.map((d) => [d.id, d])), [devices]);
  const face: Face = wish.face;
  const ghosts = useMemo((): (Mount & { name: string })[] => r.places.map((p, i) => ({ id: -1 - i, name: p.name ?? "", position_u: p.position_u, height_u: p.height_u, face, full_depth: wish.full_depth, bays: p.bays, bay: p.bay })), [r.places, face, wish.full_depth]);
  const holds = r.one_feed ? "one_feed" : r.holds === true ? "holds" : r.holds === false ? "over" : wish.power_w ? "holds.unknown" : null;
  return (
    <section data-found={r.rack_name} data-lit={first && !spread ? "now" : undefined} className="flex min-w-0 flex-col p-4 sm:p-5" aria-label={r.rack_name}>
      <div className="flex min-w-0 items-baseline gap-2.5">
        <h2 className="min-w-0 truncate">
          <Link to={`/racks/${r.rack_id}`} className="mono hover:underline">
            {r.rack_name}
          </Link>
        </h2>
        {rooms && <span className="min-w-0 truncate text-ink-3">{names.of(r.room_id, r.room_name)}</span>}
        {r.status !== "active" && <span className="tag flex-none">{t(`status.${r.status}`)}</span>}
        <span className="mono ml-auto flex-none text-accent">{r.runs.map((g) => spanOf(g)).join(", ")}</span>
      </div>
      {/* What decides its place in the order, in words: the racks come by it. */}
      <p className="mt-1 text-ink-2">
        {spread ? `${t("plan.racks.devices", { n: r.devices })}, ${tightText(t, r)}` : first ? `${t("space.first")}, ${tightText(t, r)}` : tightText(t, r)}
      </p>
      <div className="mt-3 grid flex-1 grid-cols-[112px_minmax(0,1fr)] gap-x-5">
        <div className="flex flex-col" style={{ minHeight: tall }}>
          {there ? <Elevation height={r.height_u} fit={fit} devices={byId} face={face} uh={uh} compact scale="none" ghosts={ghosts} kept={kept} /> : read.error ? <p className="text-ink-2">{t("rack.row.failed")}</p> : <span aria-hidden="true" className="skeleton block" style={{ height: r.height_u * uh + 2 }} />}
        </div>
        <div className="flex min-w-0 flex-col gap-3">
          <Levels found={r} />
          <div className="mt-auto flex flex-col gap-1">
            {holds && (
              <p className="flex items-start gap-2" data-side={holds}>
                <span className={`dot mt-1.5 ${holds === "holds" ? "dot-ok" : holds === "holds.unknown" ? "dot-off" : "dot-warn"}`} />
                <span className="min-w-0">{t(`space.${holds}`)}</span>
              </p>
            )}
            {r.inlet_c != null && (
              <p className={r.inlet_c > r.inlet_max_c ? "text-warn" : "text-ink-2"}>
                {t("space.inlet")} {numberText(locale, r.inlet_c, 1)} °C
              </p>
            )}
          </div>
        </div>
      </div>
      {children && <div className="mt-4 flex flex-wrap gap-2.5">{children}</div>}
    </section>
  );
}
